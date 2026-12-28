-- tests/nvim/lib/timer_trace.lua — nvim に --cmd で読ませ、uv のタイマーを張った場所ごとに数える。
-- プラグインより先に start を包む必要があるので、init より後に読ませても意味が無い。読み出しは _G.TimerTrace。
local uv = vim.uv

-- これ以下の間隔で繰り返すタイマーを「速い」と数える。idle_throttle の値は読まない: あちらの範囲を狭めたときに、
-- 数える範囲まで一緒に狭まって気づけなくなる
local FAST_MS = 200

local T = {
  fires = {}, -- 張った場所 → 鳴った回数
  waits = {}, -- 張った場所 → 最初に張ったときの、鳴るまでの時間
  fast = {}, -- 速い間隔で張られたタイマー → 張られたときの間隔 (interval) と、次に鳴るまでの最長 (wait)
  last_key = uv.now(),
  rested = false, -- 最後のキーの後に、速いタイマーの間隔が延ばされたか
  slowed_to = nil, -- 延ばされた後の間隔
  shortest_idle = nil, -- 速いタイマーの間隔が延ばされた時点の、最後のキーからの時間の最小
  on_slowed = function() end, -- 速いタイマーの間隔が延ばされたときに呼ぶ
}
_G.TimerTrace = T

-- vim.defer_fn のような nvim 本体の関数は飛ばし、それを呼んだ側を張った場所とみなす
local function caller()
  for level = 3, 24 do
    local info = debug.getinfo(level, "Sl")
    if not info then break end
    local file = info.source
    if info.what ~= "C" and not file:find("vim/_", 1, true) and not file:find("timer_trace.lua", 1, true) then
      return ("%s:%d"):format((file:gsub("^@", ""):gsub("^.*/lazy/", "")), info.currentline)
    end
  end
  return "?"
end

local function counted(timer, timeout, interval, callback)
  local where = caller()
  T.waits[where] = T.waits[where] or timeout
  T.fast[timer] = interval > 0 and interval <= FAST_MS
    and { interval = interval, wait = math.max(interval, timeout) } or nil
  return function(...)
    T.fires[where] = (T.fires[where] or 0) + 1
    return callback(...)
  end
end

local probe = assert(uv.new_timer())
local methods = getmetatable(probe).__index
probe:close()

local start, timer_start, set_repeat = methods.start, uv.timer_start, methods.set_repeat
methods.start = function(timer, timeout, interval, callback)
  return start(timer, timeout, interval, counted(timer, timeout, interval, callback))
end
uv.timer_start = function(timer, timeout, interval, callback)
  return timer_start(timer, timeout, interval, counted(timer, timeout, interval, callback))
end
methods.set_repeat = function(timer, interval)
  if T.fast[timer] and interval > FAST_MS then
    T.rested, T.slowed_to = true, interval
    local idle = uv.now() - T.last_key
    T.shortest_idle = math.min(T.shortest_idle or idle, idle)
    T.on_slowed()
  end
  return set_repeat(timer, interval)
end

-- idle_throttle の一覧は読まない (FAST_MS と同じ理由)
local NOICE_LOOPS = {
  { "画面", "noice.message.router", "_updater" },
  { "検索", "noice.util.hacks", "fix_nohlsearch" },
  { "進捗", "noice.lsp.progress", "update" },
}
local function noice_running()
  local names = {}
  for _, loop in ipairs(NOICE_LOOPS) do
    local mod = package.loaded[loop[2]]
    local at = type(mod) == "table" and mod[loop[3]]
    if type(at) == "table" and at.running() then names[#names + 1] = loop[1] end
  end
  return table.concat(names, " ")
end

-- fast: 今も速い間隔で動いているタイマーの数
-- slowed: 間隔を延ばされて動いているタイマーの数
-- late: 張られたときの間隔では鳴らないタイマーの数 (間隔か、次に鳴るまでの時間が違う)。止まっているものも、間隔は見る
-- noice: 今も続いている noice の確認 (NOICE_LOOPS の名前を並べたもの)
function T.state()
  local s = { fast = 0, slowed = 0, late = 0, handles = 0, noice = noice_running(), rested = T.rested }
  uv.walk(function(handle)
    if handle:get_type() ~= "timer" or handle:is_closing() then return end
    s.handles = s.handles + 1
    local interval, active, original = handle:get_repeat(), handle:is_active(), T.fast[handle]
    local changed = original and interval ~= original.interval
    if active and interval > 0 and interval <= FAST_MS then s.fast = s.fast + 1 end
    if active and changed then s.slowed = s.slowed + 1 end
    if changed or (original and active and handle:get_due_in() > original.wait) then s.late = s.late + 1 end
  end)
  return s
end

-- キーが処理された直後の状態を控える。外から問い合わせると、返事までの間にまた休むことがある
vim.on_key(function()
  T.last_key, T.rested = uv.now(), false
  vim.schedule(function() T.after_key = T.state() end)
end, vim.api.nvim_create_namespace("timer_trace"))
