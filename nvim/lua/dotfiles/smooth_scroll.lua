-- <C-u>/<C-d> のスムーズスクロール (neoscroll.nvim の置換)。
--
-- 置換理由の詳細 (A/B 検証・既製アニメ系プラグインの限界): docs/nvim-plugins.md の karb94/neoscroll.nvim 行を参照。
--
-- 挙動:
--   単発押下   → ease-out のアニメで半ページスクロール (現在位置を見失わない)
--   アニメの途中で次のキーが来た → 残りを一度に動かしてから、そのキーを受け付ける
--   押しっぱなし → アニメを諦めて素の <C-u>/<C-d> に素通し (乱れゼロ)。前回押下からの間隔 < REPEAT_MS で見分ける
--   次のキーがもう来ている (マクロなど) → 素通し。端で動けないときに、素と同じようにマクロが止まる
--
-- 行き先は、どの経路でも素の <C-u>/<C-d> と同じにする。違うと、続けて打ったキー (<C-d>dd など) の結果が、打つ速さで変わる。
--
-- 制約 (意図的な非対応):
--   count (5<C-u> 等) はアニメせず素通し扱いにする。本モジュールは n/x のみ触る。
--   CursorMoved と WinScrolled は、途中のフレームでは出ず、動き終わってから出る。これらで追従する表示 (上部の見出し・スクロールバー)
--   は、動いている間は前の位置のまま。
local M = {}

local REPEAT_MS = 150 -- これ未満の押下間隔はキーリピートとみなす
local FRAME_MS = 15
-- ease-out で、各フレームまでに動く割合 (半ページを 1 とする。最後の 1 は、フレームを描き終えてから動かす)
local FRAMES = { 0.30, 0.54, 0.72, 0.85, 0.94 }

local KEYS = { down = "\4", up = "\21" } -- <C-d> / <C-u>

local last_press = 0
local interrupted = false -- 受け止めた <C-c> を、まだ渡し直していない

-- f を呼んで戻り値を返す。<C-c> は、届いた時点で走っていた呼び出しを例外 (Keyboard interrupt) にするので、受け止めて nil を返す
local function shield(f, ...)
  local ok, result = pcall(f, ...)
  if ok then return result end
  if not tostring(result):find("Keyboard interrupt", 1, true) then error(result, 0) end
  interrupted = true
end

-- 次に読まれるキーを、読まずに返す。まだ無ければ 0、<C-c> を受け止めたら nil
local function next_key()
  return shield(vim.fn.getchar, 1)
end

-- 受け止めた <C-c> を渡し直す。<C-c> と同時に届いたキーは、素の nvim と同じように捨てる (残すと、x などが本文を書き換える)
local function give_back_interrupt()
  if not interrupted then return end
  while shield(vim.fn.getchar, 0) ~= 0 do end
  interrupted = false
  vim.api.nvim_feedkeys("\3", "n", false)
end

-- 半ページをアニメで動かし、動き終わってから返す
function M.animate(direction)
  local win = vim.api.nvim_get_current_win()
  local from = vim.fn.winsaveview()
  local cursor = vim.api.nvim_win_get_cursor(win)

  -- 押した位置から、半ページの ratio だけ動いた所へ移る。前のフレームからの差を積み重ねない: 折り返した行や閉じた fold で、
  -- 行き先が素の動きからずれる。フレームの間に別の処理 (LSP の返事など) が窓を閉じるかカーソルを動かしていたら (上に行が足されて
  -- 番号がずれたときも)、動かさずに false を返す
  local function move(ratio)
    if not vim.api.nvim_win_is_valid(win) or not vim.deep_equal(vim.api.nvim_win_get_cursor(win), cursor) then
      return false
    end
    local half_page = vim.wo[win].scroll
    local rows = math.max(1, math.floor(half_page * ratio + 0.5))
    local ok, err = pcall(vim.api.nvim_win_call, win, function()
      vim.fn.winrestview(from)
      vim.cmd("normal! " .. rows .. KEYS[direction])
    end)
    vim.wo[win].scroll = half_page -- 回数を付けた <C-d> は 'scroll' を書き換える
    cursor = vim.api.nvim_win_get_cursor(win)
    if not ok then error(err, 0) end
    return true
  end

  local function draw_frames()
    for _, ratio in ipairs(FRAMES) do
      if next_key() ~= 0 or not move(ratio) then return end
      vim.cmd("redraw")
      local _, reason = vim.wait(FRAME_MS)
      if reason == -2 then error("Keyboard interrupt", 0) end -- vim.wait だけは <C-c> を例外にせず -2 で返す。ほかと揃える
    end
  end

  local function finish()
    while shield(move, 1) == nil do end -- <C-c> で止まったら、押した位置から動かし直す
  end

  -- エラーが出ても残りの段は行い、最後に渡す。やめると、途中の位置で止まるか、受け止めた <C-c> が次に押したときに渡る
  local first_error
  for _, step in ipairs({ draw_frames, finish, give_back_interrupt }) do
    local ok, err = pcall(shield, step)
    if not ok then first_error = first_error or err end
  end
  if first_error then error(first_error, 0) end
end

local function handler(direction)
  return function()
    local now = vim.uv.hrtime() / 1e6
    local held = (now - last_press) < REPEAT_MS
    last_press = now
    if held or vim.v.count > 0 or next_key() ~= 0 then
      give_back_interrupt()
      return KEYS[direction]
    end
    -- expr の評価中は画面を動かせない (textlock) ので、<Cmd> にして返す。vim.schedule で後から動かす形にはしない:
    -- 次に打ったキーが、動き終わる前のカーソルに掛かる (<C-d>dd が別の行を消す)
    return ("<Cmd>lua require('dotfiles.smooth_scroll').animate('%s')<CR>"):format(direction)
  end
end

function M.setup()
  local opts = { expr = true, silent = true, desc = "Smooth scroll (hold = instant)" }
  vim.keymap.set({ "n", "x" }, "<C-u>", handler("up"), opts)
  vim.keymap.set({ "n", "x" }, "<C-d>", handler("down"), opts)
end

return M
