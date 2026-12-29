-- dotfiles.idle_throttle (使っていない間、プラグインの確認の間隔を延ばす) の検証。test_idle_throttle.sh から dofile される。
--
-- 本物の設定の nvim を端末の中で起こし、キーを送って外から見る。headless のままでは UIEnter が来ず、
-- noice と which-key が読み込まれないので、間隔を延ばす相手がいない。
local sandbox = assert(vim.env.TT_NVIM_SANDBOX, "TT_NVIM_SANDBOX が未設定")
local here = vim.fn.fnamemodify(debug.getinfo(1, "S").source:sub(2), ":p:h")
local config = vim.fn.fnamemodify(here .. "/../../_nviminit.lua", ":p")
local load_trace = "luafile " .. here .. "/lib/timer_trace.lua"

local IDLE_MS = 300 -- 子の nvim が休むまでの時間
local nvim = dofile(here .. "/lib/child_nvim.lua") -- 待ちだけを使う (子の起こし方が違う)

local job, channel, screen_buf
local server_pids = {} -- 端末に描く側 (job) が起こした、本体の nvim

-- 本体は pid で止める: エラーの表示が残っていると、終わる途中で「キーを押す」のを待ったまま残る
local function stop_child()
  if job then
    vim.fn.jobstop(job)
    vim.fn.jobwait({ job }, 5000)
  end
  for _, pid in ipairs(server_pids) do vim.uv.kill(pid, "sigkill") end
end

local function fail(msg)
  stop_child()
  io.stderr:write("FAIL: " .. msg .. "\n")
  os.exit(1)
end

local function screen()
  return table.concat(vim.api.nvim_buf_get_lines(screen_buf, 0, -1, false), "\n")
end

local function wait_for(what, condition)
  if not nvim.poll(condition) then fail(what .. "\n画面:\n" .. screen()) end
end

-- 入力待ちで止まっている nvim は nvim_exec_lua に返事をしない (nvim_get_mode だけは返す) ので、先に確かめる
local function child(code, ...)
  wait_for("子の nvim が入力待ちで止まったまま", function()
    return not vim.rpcrequest(channel, "nvim_get_mode").blocking
  end)
  return vim.rpcrequest(channel, "nvim_exec_lua", code, { ... })
end

local function press(keys)
  child("TimerTrace.after_key = nil")
  vim.fn.chansend(job, keys)
  local state
  wait_for(("キー %s が子の nvim に届かない"):format(vim.fn.keytrans(keys)), function()
    state = child("return TimerTrace.after_key")
    return state ~= vim.NIL and state ~= nil
  end)
  return state
end

local function wait_rest(what)
  wait_for(what .. ": 速いタイマーが残ったまま休まない", function()
    local s = child("return TimerTrace.state()")
    return s.fast == 0 and s.noice == ""
  end)
end

-- キー (渡さなければ Esc) を押すと起きる。noice の確認は、することのあるもの (渡さなければ画面の更新) だけが続く。
-- キーの処理に IDLE_MS より長く掛かると、状態を見る前にまた休むので、そのときは押し直す
local function expect_awake(what, key, noice)
  local slowed, state
  for _ = 1, 50 do
    slowed = child("return TimerTrace.state().slowed")
    state = press(key or "\27")
    if not state.rested then break end
  end
  if state.rested then fail(what .. ": キーを押しても、すぐにまた休む") end
  if state.late > 0 then
    fail(("%s: キーを押しても、元の間隔で鳴らないタイマーが %d 本ある"):format(what, state.late))
  end
  if state.fast < slowed then
    fail(("%s: 休んでいる間は鳴っていたタイマーのうち %d 本が、キーを押したら止まった"):format(what, slowed - state.fast))
  end
  if state.noice ~= (noice or "画面") then
    fail(("%s: キーを押した後に続いている noice の確認が「%s」(「%s」のはず)"):format(what, state.noice, noice or "画面"))
  end
end

-- 子の画面へエラーを出していない (uv.walk や uv のタイマーの中のエラーは表示されるだけで、呼んだ側には返らない)
local function expect_no_errors()
  local messages = child("return vim.fn.execute('messages')")
  if messages:find("idle_throttle%.lua:%d+") then fail("idle_throttle が子の nvim でエラーを出した:\n" .. messages) end
end

-- 張り元を問わず、1 秒に 1 回程度まで減っている。起動直後の一時的なタイマーが混ざった区間は測り直すので、
-- 落ちるのは回り続けているものがあるときだけ
local function expect_quiet(what)
  expect_no_errors()
  local function sample()
    -- vim.fn.timer_start のタイマーは uv のタイマーの一覧に出てこない (idle_throttle も延ばせない) ので、在るかを別に見る
    return child([[
      local others = vim.tbl_filter(function(t)
        return t["repeat"] == -1 and t.paused == 0 and t.time <= 200
      end, vim.fn.timer_info())
      return { fires = TimerTrace.fires, at = vim.uv.hrtime(), others = #others }
    ]])
  end
  local busy
  for _ = 1, 10 do
    local before = sample()
    vim.wait(1000, function() return false end)
    local after = sample()
    local seconds = (after.at - before.at) / 1e9
    busy = after.others > 0 and { ("vim.fn.timer_start の速い繰り返しが %d 本"):format(after.others) } or {}
    for where, count in pairs(after.fires) do
      local rate = (count - (before.fires[where] or 0)) / seconds
      if rate > 3 then busy[#busy + 1] = ("%s が 1 秒に %.0f 回"):format(where, rate) end
    end
    if #busy == 0 then return end
  end
  fail(("%s: キーを押していないのに、タイマーが鳴り続けている: %s"):format(what, table.concat(busy, " / ")))
end

-- 子の nvim を起こす。手元のプラグインと設定は読むだけにする: 道具の導入 (mason・treesitter) は止め、
-- lazy_branch_heal は画面つきだとプラグインを更新しうるので空に差し替える
vim.o.columns, vim.o.lines = 140, 45
vim.cmd("enew")
screen_buf = vim.api.nvim_get_current_buf()
local socket = sandbox .. "/nvim.sock"
job = vim.fn.jobstart({
  vim.v.progpath, "-n", "-i", "NONE", "--listen", socket,
  "--cmd", load_trace,
  "--cmd", "lua package.preload['dotfiles.lazy_branch_heal'] = function() return { setup = function() end } end",
  "-u", config,
}, {
  term = true,
  env = {
    DOTFILES_IDLE_THROTTLE_MS = tostring(IDLE_MS),
    DOTFILES_NVIM_DISABLE = "mason-tool-installer.nvim",
    DOTFILES_PLUGIN_LOAD_TRACKER = "0",
    DOTFILES_TS_SKIP_ENSURE = "1",
  },
})
wait_for("子の nvim につながらない", function()
  local ok, id = pcall(vim.fn.sockconnect, "pipe", socket, { rpc = true })
  if ok and id > 0 then channel = id end
  return channel ~= nil
end)
server_pids = vim.api.nvim_get_proc_children(vim.fn.jobpid(job))
wait_for("子の nvim で noice と which-key が読み込まれない", function()
  return child([[
    local router = package.loaded["noice.message.router"]
    return router ~= nil and router._updater ~= nil and package.loaded["which-key.state"] ~= nil
  ]])
end)

-- 前提: 速いタイマーが 1 本も張られていないなら、以下は何も確かめていない
if child("return vim.tbl_count(TimerTrace.fast)") == 0 then
  fail("速い間隔で確認を続けるタイマーが 1 本も無い。idle_throttle がもう要らないか、数え方が外れている")
end

-- 1. キーを押さずにいると、どの確認も減る (init が setup を呼んでいることも兼ねる)
wait_rest("起動した後")
expect_quiet("起動した後")
local slowed_to = child("return TimerTrace.slowed_to")
if slowed_to < 500 or slowed_to > 2000 then
  fail(("休んでいる間の間隔が %dms になっている (表示の遅れは 1〜2 秒までにする)"):format(slowed_to))
end

-- 2. キーを押すと元の間隔に戻り、そのキーも普段どおりに働く (挿入モードに入り、続けて打った字が入る)
expect_awake("ノーマルモード")
press("i")
wait_for("挿入モードの表示が出ない", function() return screen():find("INSERT", 1, true) ~= nil end)
press("abc")
wait_for("打った字がバッファに入らない", function()
  return child("return vim.api.nvim_get_current_line()") == "abc"
end)

-- 3. 休んでいる間も、表示の更新は遅れるだけで止まらない
wait_rest("挿入モードのまま")
child([[
  vim.api.nvim_buf_set_name(0, "renamed-while-resting")
  vim.notify("notified-while-resting")
]])
wait_for("休んでいる間に変えたファイル名が、ステータスラインに出ない", function()
  return child("return vim.api.nvim_eval_statusline(vim.wo.statusline, {}).str")
    :find("renamed-while-resting", 1, true) ~= nil
end)
wait_for("休んでいる間の通知が、画面に出ない", function()
  return screen():find("notified-while-resting", 1, true) ~= nil
end)
expect_awake("挿入モードのまま", "d")

-- 4. 持ち主が決めたことは、起きても変えない: 休んでいる間に止めたタイマーと、別の間隔で張り直したタイマーはそのまま、
--    最初だけ長く待つタイマーの待ちも縮めない。もともと遅いタイマー (steady) は延ばさない。
--    休み始めた後に張られたタイマーも延ばし、起きたら (張り直されていれば新しいほうの) 元の間隔に戻す。
--    用意してからキーを押す (逆の順だと、用意する前にまた休むことがある)。pipe は、タイマーでないハンドルの代表
child([[
  _G.pipe = vim.uv.new_pipe()
  _G.stopped, _G.restarted, _G.closed = vim.uv.new_timer(), vim.uv.new_timer(), vim.uv.new_timer()
  for _, timer in ipairs({ stopped, restarted, closed }) do timer:start(20, 20, function() end) end
  _G.delayed, _G.steady = vim.uv.new_timer(), vim.uv.new_timer()
  delayed:start(600000, 20, function() end)
  steady:start(500, 500, function() end)
]])
press("\27")
wait_rest("タイマーを足した後")
local steady = child("return steady:get_repeat()")
if steady ~= 500 then fail(("500ms ごとのタイマーの間隔まで、%dms に変わった"):format(steady)) end
child([[
  stopped:stop()
  restarted:start(1000, 1000, function() end)
  closed:close()
]])
expect_awake("休んでいる間に持ち主が止めた・張り直した後")
local owned = child([[
  return { stopped = stopped:is_active(), restarted = restarted:get_repeat(), delayed = delayed:get_due_in() }
]])
if owned.stopped then fail("休んでいる間に持ち主が止めたタイマーが、起きたときに動き出した") end
if owned.restarted ~= 1000 then
  fail(("休んでいる間に持ち主が 1000ms で張り直した間隔が、%dms に書き換わった"):format(owned.restarted))
end
if owned.delayed < 60000 then
  fail(("鳴り始めるまで 10 分待つタイマーの待ちが、起きたときに残り %dms まで縮んだ"):format(owned.delayed))
end
wait_rest("持ち主が決めた後")
child([[
  _G.added = vim.uv.new_timer()
  added:start(20, 20, function() end)
]])
wait_rest("休んでいる間にタイマーを張った後")
child("added:start(50, 50, function() end)")
wait_rest("休んでいる間に別の間隔で張り直した後")
expect_awake("休んでいる間にタイマーを張った後")
child("for _, handle in ipairs({ stopped, restarted, delayed, steady, added, pipe }) do handle:close() end")

-- 5. 打ち続けている間は休まない (休むまでの時間は、最初のキーでなく最後のキーから数える)。
--    ここまでの休みも含めて、最後のキーから IDLE_MS より早く休んだことが 1 度も無いことを見る
local typing_since = vim.uv.hrtime()
while (vim.uv.hrtime() - typing_since) / 1e6 < IDLE_MS * 3 do
  press("\27")
end
wait_rest("打ち終えた後")
local shortest = child("return TimerTrace.shortest_idle")
if shortest == vim.NIL or shortest == nil then fail("休んだ記録が無い。数え方が外れている") end
if shortest < IDLE_MS then
  fail(("最後のキーから %dms で休んだ (%dms 経つまでは休まないはず)"):format(shortest, IDLE_MS))
end

-- 6. 次の 1 文字を待つ命令 (f など) の途中で離れても休む。この間の子は、予約した処理を実行せず、外からの問い合わせにも
--    答えないので、間隔を延ばしたことを子から知らせてもらう
child([[
  local parent = ...
  TimerTrace.on_slowed = function()
    if vim.api.nvim_get_mode().blocking then vim.rpcnotify(parent, "nvim_set_var", "rested_while_blocking", true) end
  end
]], vim.rpcrequest(channel, "nvim_get_api_info")[1])
press("\27")
vim.fn.chansend(job, "f")
wait_for("1 文字を待つ命令の途中では休まない", function() return vim.g.rested_while_blocking end)
vim.fn.chansend(job, "x")
expect_awake("1 文字を待った後")

-- 7. noice は、検索のハイライトと LSP の進捗が出ている間、それぞれ別の確認も続ける。どちらも休んでいる間は間隔を延ばし、
--    表示の更新は遅れるだけにする。起きたら、どちらも元に戻し、することが無くなっていれば始めない
local function on_screen(text) return function() return screen():find(text, 1, true) ~= nil end end
child([[
  vim.api.nvim_buf_set_lines(0, 0, -1, false, { "needle", "needle" })
  vim.lsp.start({ name = "fake", cmd = function(dispatchers)
    _G.progress = function(value) dispatchers.notification("$/progress", { token = "t", value = value }) end
    return {
      request = function(method, _, callback)
        if method == "initialize" then vim.schedule(function() callback(nil, { capabilities = {} }) end) end
        return true, 1
      end,
      notify = function() return true end,
      is_closing = function() return false end,
      terminate = function() end,
    }
  end })
]])
press("gg/needle\r")
child([[progress({ kind = "begin", title = "indexing", message = "step-one" })]])
wait_for("検索の件数が、画面に出ない", on_screen("[2/2]"))
wait_for("LSP の進捗が、画面に出ない", on_screen("step-one"))
expect_quiet("検索の後と、LSP の進捗の途中")
-- 休む・起きるを繰り返しても、タイマーのハンドルが増えない (noice の確認が 3 つとも動いている間に数える)。
-- 休んでいる間に setup を呼び直しても同じ
local handles = child("return TimerTrace.state().handles")
for _ = 1, 4 do
  child("for _ = 1, 3 do require('dotfiles.idle_throttle').setup() end")
  expect_awake("繰り返し", "h", "画面 検索 進捗")
  wait_rest("繰り返し")
end
local grown = child("return TimerTrace.state().handles") - handles
if grown > 2 then fail(("休む・起きるを 4 回繰り返したら、タイマーのハンドルが %d 個増えた"):format(grown)) end
child([[progress({ kind = "report", message = "step-two" })]])
wait_for("休んでいる間の LSP の進捗が、画面に出ない", on_screen("step-two"))
press(":nohlsearch\r")
child([[progress({ kind = "end" })]])
wait_for("終わった LSP の進捗が、noice に残ったまま", function()
  return child([[return vim.tbl_isempty(require("noice.lsp.progress")._progress)]])
end)
wait_rest("検索と LSP の進捗が終わった後")
expect_awake("検索と LSP の進捗が終わった後")

-- 8. 休んでいる間に noice が自分で止まったら (エラーが続くと止まる)、起きても動かし直さない。
--    休んでいる間に作り直されたら、それも休ませ、起きたら続ける
wait_rest("noice を止める前")
child([[
  _G.discarded = require("noice.message.router")._updater
  require("noice").disable()
]])
press("\27")
if child("return discarded.running() == true") then
  fail("休んでいる間に自分で止まった noice の確認が、起きたときに動き出した")
end
wait_rest("noice が止まった後")
child([[require("noice").enable()]])
wait_rest("休んでいる間に noice を作り直した後")
expect_awake("休んでいる間に noice を作り直した後")

-- 9. noice の作りが変わったとき・noice の一部が読み込みに失敗したときは、その確認の間隔を延ばせないだけで、
--    ほかのタイマーは休ませる。作りが変わったことは警告で知らせる
child([[
  vim.notify_once = function(msg) _G.warned = msg end
  require("noice.message.router")._updater = { running = function() end }
  package.loaded["noice.lsp.progress"] = nil
  package.preload["noice.lsp.progress"] = function() error("broken") end
  pcall(require, "noice.lsp.progress")
]])
press("\27")
wait_for("noice の作りが変わったのに、警告が出ない", function()
  return child("return _G.warned or ''"):find("noice", 1, true) ~= nil
end)
wait_for("noice の作りが変わったら、ほかのタイマーまで休まなくなった", function()
  return child("return TimerTrace.state().fast") == 0
end)

expect_no_errors()
stop_child()

-- 10. 休むまでの時間は、何も渡さなければ 10 秒、渡せばその値になる。0 なら、タイマーもキーの監視も張らない。
--     渡す値は、読むより先に休まない長さにする (休むと、次の見直しまでの待ちを読むことがある)
local GIVEN_MS = 7000
local function started_with(idle_ms)
  vim.env.DOTFILES_IDLE_THROTTLE_MS = idle_ms
  local out = vim.system({
    vim.v.progpath, "--headless", "--cmd", load_trace, "-u", config,
    "+lua io.stdout:write(vim.json.encode({ listeners = vim.on_key(), waits = TimerTrace.waits }))", "+qa!",
  }, { env = { DOTFILES_PLUGIN_LOAD_TRACKER = "0", DOTFILES_TS_SKIP_ENSURE = "1" } }):wait(nvim.HANG_MS)
  local ok, got = pcall(vim.json.decode, out.stdout)
  if not ok then fail("起動した nvim の状態を読めない: " .. (out.stdout or "") .. (out.stderr or "")) end
  for where, ms in pairs(got.waits) do
    if where:find("idle_throttle.lua", 1, true) then got.idle_ms = ms end
  end
  return got
end
local unset, set, off = started_with(nil), started_with(tostring(GIVEN_MS)), started_with("0")
if unset.idle_ms ~= 10000 then fail("何も渡さないときの、休むまでの時間 (ms) が違う: " .. tostring(unset.idle_ms)) end
if set.idle_ms ~= GIVEN_MS then fail("渡した値が、休むまでの時間 (ms) になっていない: " .. tostring(set.idle_ms)) end
if off.idle_ms or off.listeners ~= set.listeners - 1 then
  fail(("切っても、タイマーかキーの監視が残る: タイマー %s / 監視 %d 個 (入なら %d 個)")
    :format(tostring(off.idle_ms), off.listeners, set.listeners))
end

print("OK idle throttle: 休む・起きる・持ち主の変更・打ち続ける間・1 文字待ち・検索と LSP の進捗・ハンドルの数・noice の停止と変化・渡す値")
