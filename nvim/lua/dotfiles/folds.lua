-- treesitter fold の「計算は expr、保持は manual」化 (FastFold 方式の最小 Lua 実装)。
--
-- なぜ: foldmethod=expr のままだと nvim はバッファを再表示するたびに全行の foldexpr を
-- 再評価する。コストの主因は treesitter でなく per-line 式評価機構 (v:lua ブリッジ +
-- 式評価) で、6000 行の lua ファイルでバッファ切替 1 回 ~3.4ms を実測 (tests/nvim/
-- bench_nvim.sh の buf_switch: 200 切替で expr=690ms / manual 凍結=17ms)。
-- manual fold は閉じ開き状態ごとバッファ切替を跨いで保持される (実測確認済み) ため、
-- expr で計算した直後に manual へ落とすと再表示コストがゼロになる。
--
-- 再計算するタイミング (= fold が stale になりうる編集後だけ):
--   - BufWinEnter: バッファ初表示、または前回計算後に編集があった場合
--   - InsertLeave / TextChanged: debounce (400ms) して再計算。期限がノーマルモード以外の間に来たら、
--     ノーマルモードに戻ってから 400ms を数え直す
-- 再計算の判定は changedtick 比較で行い、無編集の再表示では走らない。
--
-- 表示設定 (foldtext / foldlevel / 開閉 keymap) も setup() が担う (fold 関連の touch 先を
-- このファイル 1 枚にする。2026-07-29 に _nviminit.lua 末尾から移動)。
local M = {}

local FOLDEXPR = "v:lua.vim.treesitter.foldexpr()"
local DEBOUNCE_MS = 400

-- バッファごとの「fold 計算済み changedtick」。nil = 未計算
local computed_tick = {}
local timers = {}
-- 期限がノーマルモード以外の間に来て、再計算を待たせているバッファ
local waiting = {}

-- fold を計算する行数の上限。refresh_win は同期パース + 全行の foldexpr 評価で、コストは行数に比例する
-- (実測: 20,000 行で BufWinEnter 1 回 ~200ms、200,000 行で ~1.8s)。超えたバッファは fold なしで開く
-- (foldmethod は既定の manual のまま)。行数で見るのは foldexpr が行ごとに評価されるため。1 行が巨大な minified
-- ファイルは行数では素通りするが、その形は測っていない
local MAX_LINES = 20000

M.max_lines = MAX_LINES -- テストが境界を読む (tests/nvim/folds_size_limit_check.lua)

local function eligible(buf)
  return vim.api.nvim_buf_is_loaded(buf) and vim.bo[buf].buftype == ""
    and vim.api.nvim_buf_line_count(buf) <= MAX_LINES
end

-- win に表示中のバッファの fold を expr で計算し、manual に凍結する。
-- foldmethod=expr を set した時点で nvim が全行を再計算し、manual へ戻すと
-- その結果が manual fold として保持される (:h fold-methods)。
local function refresh_win(win)
  if not vim.api.nvim_win_is_valid(win) then return end
  local buf = vim.api.nvim_win_get_buf(win)
  if not eligible(buf) then return end
  -- treesitter の foldexpr は非同期パース前提で、未パース時は 0 を返し「後から」
  -- foldupdate で本物に置き換える設計。manual へ凍結するとその後追い更新が効かないため、
  -- 凍結前にツリーを同期パースして foldexpr が初回から実レベルを返せるようにする。
  local ok, parser = pcall(vim.treesitter.get_parser, buf)
  if ok and parser then pcall(parser.parse, parser, true) end
  vim.api.nvim_win_call(win, function()
    vim.wo[win][0].foldexpr = FOLDEXPR
    vim.wo[win][0].foldmethod = "expr"
    -- foldmethod の set だけでは評価は次の再描画まで遅延される。zx で今すぐ全 fold を
    -- 計算させてから manual へ凍結する。副作用として再計算対象の fold の開閉状態は
    -- foldlevel 既定 (=100, 全て開く) に戻る (編集後の再計算時のみ。無編集の再表示では
    -- refresh 自体が走らないため zc した状態は保持される)。
    vim.cmd("silent! normal! zx")
    vim.wo[win][0].foldmethod = "manual"
  end)
  computed_tick[buf] = vim.api.nvim_buf_get_changedtick(buf)
end

local function refresh_buf(buf)
  for _, win in ipairs(vim.fn.win_findbuf(buf)) do
    refresh_win(win)
  end
end

-- 🚨 vim.defer_fn の timer は「自分の callback が走ったとき」にだけ close される
-- (nvim runtime の実装)。debounce で撃ち直すときに stop() だけして捨てると uv handle が
-- 開いたまま残り、TextChanged 連打のたびに 1 個ずつ増える (実測: stop のみ 50 回 → 生存
-- timer 50 個 / stop+close → 1 個)。停止は必ずこの関数を通して close まで行う。
local function cancel_timer(buf)
  local t = timers[buf]
  if not t then return end
  timers[buf] = nil
  t:stop()
  if not t:is_closing() then t:close() end
end

local function schedule_refresh(buf)
  if not eligible(buf) then return end
  cancel_timer(buf)
  -- 🚨 満了と callback 実行の間 (defer_fn は schedule_wrap 越しに走る) に cancel_timer +
  -- 再スケジュールが割り込むことがある。その古い callback は「自分がまだ登録中の timer か」を
  -- 見てから動く: 見ないと (a) 新しい timer の参照を timers[buf]=nil で捨て、(b) キャンセル
  -- したはずの refresh が走って fold の開閉状態が foldlevel 既定へ戻る (refresh_win 参照)。
  local timer
  timer = vim.defer_fn(function()
    if timers[buf] ~= timer then return end -- 撃ち直された古い世代
    timers[buf] = nil
    if not vim.api.nvim_buf_is_loaded(buf)
      or computed_tick[buf] == vim.api.nvim_buf_get_changedtick(buf) then return end
    -- refresh_win の `normal!` を挿入・置換・Select の途中に走らせると、打っている字が壊れる: 行末の右にあるカーソルが
    -- 1 字戻り、Select では選んだ字が zx に置き換わる。待たせるモードを並べる形にはしない: 挿入の途中で入力欄
    -- (input() など) を開いている間はモードがコマンド行になり、挿入の途中だとは分からない。
    if vim.api.nvim_get_mode().mode == "n" then
      refresh_buf(buf)
    else
      waiting[buf] = true
    end
  end, DEBOUNCE_MS)
  timers[buf] = timer
end

-- 折り畳み行の表示 (先頭行 + 畳んだ行数)。foldtext オプションから v:lua 経由で呼ばれる。
function M.foldtext()
  local line = vim.fn.getline(vim.v.foldstart)
  local count = vim.v.foldend - vim.v.foldstart + 1
  return string.format("%s (%d lines folded)", line, count)
end

function M.setup()
  -- 表示設定。foldmethod/foldexpr はここでも set しない (ファイル冒頭コメントの
  -- 「expr で計算 → manual へ凍結」方式の前提)。
  vim.opt.foldlevel = 100
  vim.opt.foldtext = "v:lua.require'dotfiles.folds'.foldtext()"
  vim.opt.fillchars = { fold = " " } -- 折りたたんだ際のあまりの部分をスペースにする
  -- 🚨 <Tab> と <C-i> は端末では同一キーコード (Apple Terminal + tmux は拡張キー報告で
  -- 区別しない) ため、このマップで <C-i> (jumplist 前進) は fold open に化けて失われる。
  -- fold 開閉を <Tab> に置く利便を優先した意図的なトレードオフ。<C-i> が必要になったら
  -- fold を za/zo 系や <leader> 配下へ移して再評価する。
  vim.keymap.set("n", "<Tab>", "zo")
  vim.keymap.set("n", "<S-Tab>", "zc")
  vim.keymap.set("n", "<Leader><Tab>", "zR")
  vim.keymap.set("n", "<Leader><S-Tab>", "zM")

  local group = vim.api.nvim_create_augroup("dotfiles_folds", { clear = true })

  vim.api.nvim_create_autocmd("BufWinEnter", {
    group = group,
    callback = function(args)
      if not eligible(args.buf) then return end
      -- 未計算 or 表示していない間に編集された場合のみ計算 (無編集の再表示はゼロコスト)。
      -- モードは見ない: 挿入モードのまま開かれても、この時点のカーソルは先頭にあり、打つ位置は動かない
      if computed_tick[args.buf] ~= vim.api.nvim_buf_get_changedtick(args.buf) then
        refresh_win(vim.api.nvim_get_current_win())
      end
    end,
  })

  vim.api.nvim_create_autocmd({ "InsertLeave", "TextChanged" }, {
    group = group,
    callback = function(args)
      schedule_refresh(args.buf)
    end,
  })

  -- InsertLeave では代えられない: <C-c> で挿入を抜けたときや、Select・Visual・コマンド行から戻ったときには来ない
  vim.api.nvim_create_autocmd("ModeChanged", {
    group = group,
    pattern = "*:n",
    callback = function()
      for buf in pairs(waiting) do
        waiting[buf] = nil
        schedule_refresh(buf)
      end
    end,
  })

  -- BufWipeout も拾う: :bwipeout や nvim-early-retirement の自動掃除で消えたバッファの
  -- エントリが computed_tick に残り続ける (bufnr は再利用されないため単調増加する)。
  vim.api.nvim_create_autocmd({ "BufDelete", "BufWipeout" }, {
    group = group,
    callback = function(args)
      computed_tick[args.buf] = nil
      cancel_timer(args.buf)
    end,
  })
end

return M
