-- 使っていない間 (最後のキー入力から IDLE_MS の後)、プラグインがタイマーで続けている確認の間隔を SLOW_MS に延ばす。
-- 以下、延ばしている間を「休む」、次のキーで元の間隔に戻すことを「起きる」と呼ぶ。
--
-- なぜ: lualine・noice・which-key は、することが無くても 16〜50ms ごとに確認を続ける。開いたまま放置した
-- nvim 1 本が CPU を 0.3〜0.9% 使い、本数の分だけ積み上がる。
--
-- 各プラグインの設定で間隔を常に延ばさないのは、打っている間のモード表示やメッセージまでその分遅れるため。
-- 使っているかを端末のフォーカス通知で判定しないのは、tmux の focus-events を切っているため (理由は _tmux.conf)。
--
-- 失うもの: 触らずに眺めている間 (LSP の索引の進み具合など) は、表示が 1〜2 秒遅れる。
-- off は DOTFILES_IDLE_THROTTLE_MS=0 (値を渡すと、休むまでの時間がその ms になる)。
local M = {}

local uv = vim.uv

local IDLE_MS = tonumber(vim.env.DOTFILES_IDLE_THROTTLE_MS) or 10000
-- 切りのよい値にしない: 休んでいる間に持ち主が同じ値で張り直すと、自分が延ばしたものと見分けられない
local SLOW_MS = 1009
-- lualine と which-key のタイマーは local 変数にあって名指しできないので、間隔の短さで拾う。
-- 入っているプラグインでこの間隔で回り続けるのはこの 2 つだけ。ほかに当たるのは読み込み中の表示のような
-- 一時的なもので、遅れても困らない。
local FAST_MS = 200

-- noice の確認。繰り返しのタイマーでなく defer_fn の連鎖なので、間隔を変えられない。休んでいる間は keep を偽にして
-- 連鎖を終わらせ、代わりに 1 回分の処理 (fn) を SLOW_MS ごとに呼ぶ。画面へ出すのは _updater なので、最後に置く。
-- 🚨 stop() で止めない: 鳴る前の defer_fn のタイマーは誰も close しない。ハンドルが残るうえ、noice はそれを
-- まだ続いているとみなすので、起きても再開しない。
local NOICE_LOOPS = {
  { "noice.util.hacks", "fix_nohlsearch" }, -- 検索のハイライトが出ている間だけ続く
  { "noice.lsp.progress", "update" }, -- LSP の進捗が出ている間だけ続く
  { "noice.message.router", "_updater" },
}

local last_key = 0
local resting = false
local slowed = {} -- 間隔を延ばしたタイマー → 元の間隔
local wrapped = setmetatable({}, { __mode = "k" }) -- keep を差し替え済みの noice の確認
local timer

-- 今ある noice の確認。どれも、休んでいる間は続かないようにして返す
local function noice_loops()
  local loops = {}
  for _, at in ipairs(NOICE_LOOPS) do
    local mod = package.loaded[at[1]] -- 読み込みに失敗した module には、テーブルでない目印が残っている
    local loop = type(mod) == "table" and mod[at[2]]
    if type(loop) == "table" and vim.is_callable(loop) and vim.is_callable(loop.fn)
      and vim.is_callable(loop.keep) and vim.is_callable(loop.running) then
      if not wrapped[loop] then
        wrapped[loop] = true
        local keep = loop.keep
        loop.keep = function() return not resting and keep() end
      end
      loops[#loops + 1] = loop
    elseif loop and type(loop) ~= "function" then -- 初めて使われるまでは、ただの関数が入っている
      vim.schedule(function()
        vim.notify_once(("idle_throttle: noice の %s の %s の形が変わったため、使っていない間も確認の間隔を延ばせません")
          :format(at[1], at[2]), vim.log.levels.WARN)
      end)
    end
  end
  return loops
end

-- 休んでいる間も SLOW_MS ごとに呼び直す。後から張られるものがある (lualine は配色が変わると張り直す)
local function rest()
  resting = true
  uv.walk(function(handle)
    local interval = handle:get_type() == "timer" and handle:get_repeat() or 0
    if interval > 0 and interval <= FAST_MS then
      slowed[handle] = interval
      handle:set_repeat(SLOW_MS)
    end
  end)
end

local function wake()
  resting = false
  for slow, interval in pairs(slowed) do
    -- 休んでいる間に持ち主が別の間隔で張り直したものには触らない
    if slow:get_repeat() == SLOW_MS then
      slow:set_repeat(interval)
      -- 間隔を戻すだけでは、次に鳴るのは SLOW_MS で決まった時刻のまま。again で今から数え直す。
      -- again は止まっているタイマーも動かすので、持ち主が止めたもの・閉じたものには打たない。
      -- 最初だけ長く待つもの (start(5000, 100) など) にも打たない。残っている待ちを縮めてしまう
      if slow:is_active() and slow:get_due_in() <= SLOW_MS then slow:again() end
    end
  end
  slowed = {}
  -- wrapped でなく今あるものを見る: noice はエラーが続くと自分で止まって _updater を捨てる。それは動かし直さない
  for _, loop in ipairs(noice_loops()) do loop() end
end

-- 休む時刻になったら休み、まだなら残りの時間だけ待つ。キーのたびにタイマーを張り直さないのは、マクロの再生などで
-- キーごとの費用を増やさないため。
-- 🚨 タイマーから直接呼ぶ (vim.schedule を挟まない): f や r が次の 1 文字を待っている間、nvim は予約した処理を
-- 実行しないので、挟むとその途中で離れたときに休めない。noice の処理は逆に、予約しないと呼べない
local function watch()
  local left = IDLE_MS - (uv.now() - last_key)
  if left > 0 then
    timer:start(left, 0, watch)
    return
  end
  rest()
  timer:start(SLOW_MS, 0, vim.schedule_wrap(function()
    if not resting then return end
    for _, loop in ipairs(noice_loops()) do
      -- 連鎖がまだ終わっていないうちに fn を呼ぶと、noice は次のタイマーを stop() する (上の 🚨 と同じことになる)
      if not loop.running() then loop.fn() end
    end
    watch()
  end))
end

function M.setup()
  if IDLE_MS <= 0 or timer then return end
  timer = assert(uv.new_timer())
  last_key = uv.now()
  vim.on_key(function()
    last_key = uv.now()
    if resting then
      wake()
      watch()
    end
  end, vim.api.nvim_create_namespace("dotfiles.idle_throttle"))
  watch()
end

return M
