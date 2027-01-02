-- Ruby の LSP サーバ選択 (nvim/lua/dotfiles/lsp.lua の M.ruby_server_resolve / servers.*.root_dir /
-- M.mason_packages) の headless 検証。test_lsp_ruby_server_select.sh から dofile される。
-- 守っている不変条件:
--
--   1. 1 つの project root に対し ruby_lsp / solargraph の **ちょうど一方だけ** が on_dir を呼ぶ。
--      両方呼ぶと rubocop 由来の診断が二重に出る。どちらも呼ばないと Ruby の補完・定義ジャンプ・
--      整形が丸ごと消える。どちらも無言で起きるので、人間が気づくのは大抵ずっと後になる。
--   2. ruby_lsp を選ぶのは「Gemfile がある」かつ「その project の ruby で ruby-lsp が起動できる」
--      の両方が成立するときだけ。片方でも欠けたら solargraph へ落ちる (未導入の project で
--      LSP が丸ごと消えるのを防ぐ)。
--   3. 起動判定は rc と stdout の両方を見る。rbenv の shim は未導入でも存在し、その場合
--      rc=127 + stderr にだけメッセージを出す (実測 2026-09-08)。rc だけ / 出力の有無だけでは
--      「未導入の project を ruby_lsp と判定する」形で外れる。
--   4. プローブは root ごとに 1 回だけ走り、nvim はその終了を待たない。root_dir はファイルを開く
--      流れの中で呼ばれるので、待つとその間 (0.13〜0.2 秒) 画面もキーも止まる。結果が出るまでに
--      来た呼び出し (もう一方のサーバ・同じ root の別のバッファ) は、同じプローブの結果を受け取る。
--   6. プローブは判定対象の root を cwd にして `ruby-lsp --version` を走らせる。cwd を渡さないと
--      nvim の cwd の ruby を測ることになり、この判定の存在意義が消える (しかも無言で)。
--   7. ruby_lsp を選ぶのは root が **git repo の root そのもの** のときだけ。vim.fs.root は marker を
--      順に上方向探索するので Gemfile 先頭では「一番近い Gemfile」が勝ち、Gemfile を同梱した gem の
--      ソースへ飛ぶと gem ディレクトリが root になる。ruby-lsp はそこへ .ruby-lsp/ を掘って
--      bundle install を走らせるので、vendor ツリーや rbenv の gems ツリーに書き込みが起きる。
--   5. ruby_lsp は mason の ensure_installed に入らない。mason の ruby で走ると project と
--      ABI がズレて索引が壊れる (issues/332)。ただし enable 対象 (server_packages のキー) には
--      残る — 落とすと attach しなくなる。
--   8. プローブと実サーバは **同じ env** (M.ruby_env) で走る。RBENV_VERSION を空にしないと
--      `rbenv shell` した端末では全 project が同じ ruby で判定され、mason bin を PATH から
--      外さないと mason 版 ruby-lsp が rbenv shim に勝つ。片方だけに渡すと「プローブは通るが
--      server は別の ruby で走る」= 332 の病気に戻る (issues/337 の 3 と 5)。
--   9. ruby_lsp が異常終了したら solargraph へ倒す。プローブ (`--version`) は起動経路を通らない
--      ので「プローブは通るが server は起動しない」が起きうる。倒さないと Ruby の LSP が消える。
--      :LspStop / nvim 終了 (SIGTERM) と正常終了では倒さない (issues/337 の 1)。
--      倒す処理は、終了の callback の中 (fast event context) では走らせず、予約してから走らせる。
--  10. 選択の内訳 (:RubyLspInfo) は判定関数そのものを呼ぶ。表示側が式を写すと、片方だけ変えた
--      ときに「なぜそう選ばれたか」の説明だけが嘘になる。表示は状態を書き換えない (issues/337 の 4)。
--  11. プローブの結果が届いた時点で、バッファが閉じられていた・そのサーバが止められていた
--      (vim.lsp.enable(name, false)) なら attach しない。nvim は on_dir を受けた時点の状態を見ずに
--      サーバを起こすので、確かめないと、開いているバッファの無いサーバや止めたはずのサーバが起動する。
--      見るのは担当のサーバが止められたかで、もう一方だけが止められていても、担当のサーバは起こす。
--  12. プローブが走っている間に判定が書き換わったら (異常終了で solargraph へ倒した / :RubyLspReset)、
--      後から届いた結果は判定を上書きしない。上書きすると倒した root が ruby_lsp へ戻り、二重 attach になる。
--      その結果を待っていた呼び出しも呼ばない。書き換えた経路が、開いているバッファの root_dir を引き直している。
--      呼ぶと、引き直しで attach したサーバを利用者が止めた後に、遅れて届いた古い結果が起こし直す。
--  13. 結果が届かないプローブは上限で打ち切り、起動できないものとして扱う。打ち切らないと、その root では
--      どちらのサーバも attach しない。ただし、上限の時点でプロセスが終わっていたら、その場では決めずに
--      結果を待ち足す。nvim が上限より長く固まっている間 (セッションの復元など) に終わったプローブは、
--      上限の後に結果が届く。その場で決めると、起動できる project が選び直すまで solargraph になる。
--      上限までの時間は、プロセスを起こした時点から数える (起こす手前で nvim が固まっていても、早く打ち切らない)。
--  14. ファイルを開いてから nvim がサーバを起こすまでを通して、担当のサーバだけが起きる
--      (結果が出てから on_dir を呼ぶ形を nvim が受け付けること・設定から root_dir までの配線)。
--  15. :RubyLspReset の後、開いているバッファの root_dir は 1 回だけ引き直される。nvim が引き直すのは
--      VimEnter の後か FileType の autocmd の中だけなので、引き直されなかったら自分で引き直す (引き直さないと、
--      起動の途中の :RubyLspReset の後、開いている Ruby のバッファにどちらのサーバも attach しない)。
--      nvim が引き直したときは重ねない (重ねると、同じバッファで on_dir が 2 回呼ばれる)。
--      自分の引き直しは、開いているバッファの modeline を処理し直さない (処理し直すと、壊れた modeline の
--      バッファが 1 つ開いているだけで、選び直しが error で終わる)。
--
-- 大半は filesystem にも subprocess にも触らない。vim.fs.root と、lsp.lua が公開している
-- 環境問い合わせ (has_gemfile / ruby_lsp_probe) を差し替えて判定だけを固定する。
local function fail(msg)
  io.stderr:write("FAIL: " .. msg .. "\n")
  os.exit(1)
end

local lsp = require("dotfiles.lsp")

-- 差し替えたものを必ず戻してから fail する (戻さないと後続テストへ漏れる)
local orig = {
  root = vim.fs.root,
  system = vim.system,
  has_gemfile = lsp.has_gemfile,
  probe = lsp.ruby_lsp_probe,
  ruby_env = lsp.ruby_env,
  notify = vim.notify,
  notify_once = vim.notify_once,
  cmd = vim.cmd,
  get_client_by_id = vim.lsp.get_client_by_id,
  get_clients = vim.lsp.get_clients,
  is_enabled = vim.lsp.is_enabled,
  schedule = vim.schedule,
  defer_fn = vim.defer_fn,
  wait = vim.wait,
  rpc_start = vim.lsp.rpc.start,
}
local function restore()
  vim.fs.root = orig.root
  vim.system = orig.system
  lsp.has_gemfile = orig.has_gemfile
  lsp.ruby_lsp_probe = orig.probe
  lsp.ruby_env = orig.ruby_env
  vim.notify = orig.notify
  vim.notify_once = orig.notify_once
  vim.cmd = orig.cmd
  vim.lsp.get_client_by_id = orig.get_client_by_id
  vim.lsp.get_clients = orig.get_clients
  vim.lsp.is_enabled = orig.is_enabled
  vim.schedule = orig.schedule
  vim.defer_fn = orig.defer_fn
  vim.wait = orig.wait
  vim.lsp.rpc.start = orig.rpc_start
  lsp.ruby_server_cache = {}
end
local function fail_restoring(msg)
  restore()
  fail(msg)
end

-- root の担当サーバをその場で引く。プローブの差し替えが結果をその場で返すときにだけ使う
local function resolve_now(dir)
  local got
  lsp.ruby_server_resolve(dir, function(server) got = server end)
  if got == nil then
    fail_restoring(("ruby_server_resolve(%q) が結果をその場で渡さなかった"):format(dir))
  end
  return got
end

-- 3. 起動判定が rc と stdout の両方を見ているか (本物の M.ruby_lsp_probe を vim.system 越しに見る)
local system_cases = {
  { rc = 0, stdout = "0.26.11\n", stderr = "", want = true, why = "導入済み" },
  { rc = 127, stdout = "", stderr = "rbenv: ruby-lsp: command not found\n", want = false, why = "shim はあるが gem 未導入" },
  { rc = 0, stdout = "", stderr = "", want = false, why = "rc=0 だがバージョンを名乗らない" },
  { rc = 1, stdout = "0.26.11\n", stderr = "", want = false, why = "出力はあるが異常終了" },
  { at_cutoff = "running", want = false, kills = { 9 },
    why = "打ち切りの時点でまだ走っている。止めて、起動できないものとして扱う" },
  { at_cutoff = "exited", rc = 0, stdout = "0.26.11\n", stderr = "", want = true, kills = {},
    why = "打ち切りの時点でプロセスは終わっていて、結果がその後に届く (nvim が固まっている間に終わった)。届いた結果を使う" },
  { at_cutoff = "exited", want = false, kills = {},
    why = "プロセスは終わったが結果が届かない (出力を握った孫が残る)。待ち足してから、起動できないものとして扱う。終わったプロセスへ kill は送らない (pid が別のプロセスに使い回されていることがある)" },
}
local seen -- スタブが受け取った引数。捨てると「cwd を渡さない」変異が緑で通る
local probe_cutoff_ms -- プローブが打ち切りに渡した時間。3b の「手前で固まった後」のケースが、固める長さをここから決める
-- 8. プローブが M.ruby_env() を通した env で走ることを、値でなく**出所**で固定する。
--    ここで実 PATH を検査すると CI の PATH 次第で意味が変わるので、ruby_env を目印に差し替えて
--    「その戻り値がそのまま vim.system へ渡るか」を見る (env を渡さない変異はここで red)。
lsp.ruby_env = function() return { RBENV_VERSION = "", PATH = "/marker/probe" } end
for _, c in ipairs(system_cases) do
  seen = nil
  local results, killed, timers, exited = {}, {}, {}, false
  local exit_result = c.rc and { code = c.rc, signal = 0, stdout = c.stdout, stderr = c.stderr }
  vim.schedule = function(fn) fn() end
  vim.defer_fn = function(fn, ms) table.insert(timers, { fn = fn, ms = ms }) end
  local function fire(i)
    timers[i].fired = true
    timers[i].fn()
  end
  vim.system = function(cmd, opts, on_exit)
    seen = { cmd = cmd, opts = opts }
    -- 本物は、プロセスが終わると handle を閉じてから終了の callback を呼ぶ
    seen.on_exit = function(res)
      exited = true
      if on_exit then on_exit(res) end
    end
    return {
      wait = function()
        seen.waited = true
        return exit_result
      end,
      is_closing = function() return exited end,
      kill = function(_, sig) table.insert(killed, sig) end,
    }
  end
  lsp.ruby_lsp_probe("/tmp/probe", function(runnable) table.insert(results, runnable) end)
  -- 6. プローブは「その project の ruby」で走らなければ意味がない。cwd を渡さない / nvim の cwd で
  --    走らせる変異は、この assert が無いとスイート全体緑で通る (この変更の唯一の前提)。
  if not seen then
    fail_restoring("vim.system が呼ばれていない。プローブが実行されていない")
  end
  if not vim.deep_equal(seen.cmd, { "ruby-lsp", "--version" }) then
    fail_restoring(("プローブのコマンドが %s。{\"ruby-lsp\", \"--version\"} であること (引数を落とすと実サーバが起動して stdin 待ちになる)"):format(vim.inspect(seen.cmd)))
  end
  if not seen.opts or seen.opts.cwd ~= "/tmp/probe" then
    fail_restoring(("プローブの cwd が %s。判定対象の root であること (nvim の cwd で測ると全 project で同じ答えになる)"):format(
      vim.inspect(seen.opts and seen.opts.cwd)))
  end
  local penv = seen.opts and seen.opts.env
  if not penv or penv.PATH ~= "/marker/probe" or penv.RBENV_VERSION ~= "" then
    fail_restoring(("プローブの env が %s。M.ruby_env() の戻り値をそのまま渡すこと (渡さないと `rbenv shell` した端末で全 project が同じ ruby で判定され、mason 版 ruby-lsp が shim に勝つ)"):format(
      vim.inspect(penv)))
  end
  if seen.waited then
    fail_restoring("プローブの終了を待っている。ファイルを開く流れの中で呼ばれるので、待つとその間 nvim が固まる")
  end
  if #results ~= 0 then
    fail_restoring(("プロセスが終わる前に結果 %s を渡した (%s)"):format(vim.inspect(results), c.why))
  end
  if #timers ~= 1 or type(timers[1].ms) ~= "number" or timers[1].ms <= 0 then
    fail_restoring(("打ち切りまでの時間が %s。上限を置くこと (置かないと、結果が届かない root でどちらのサーバも attach しない)"):format(
      vim.inspect(timers[1] and timers[1].ms)))
  end
  probe_cutoff_ms = timers[1].ms
  if not c.at_cutoff then
    seen.on_exit(exit_result)
  elseif c.at_cutoff == "running" then
    fire(1)
  else
    exited = true
    fire(1)
    if #results ~= 0 then
      fail_restoring(("終わっているプロセスの結果を、打ち切りの時点で %s と決めた。結果が届くのを待ち足すこと (nvim が固まっている間に終わったプローブは、打ち切りの後に結果が届く)"):format(
        vim.inspect(results)))
    end
    if exit_result then
      seen.on_exit(exit_result)
    elseif not timers[2] then
      fail_restoring("終わっているプロセスの結果を待ち足すタイマーが無い。結果が届かないまま、その root ではどちらのサーバも attach しない")
    else
      fire(2)
    end
  end
  if #results ~= 1 or results[1] ~= c.want then
    fail_restoring(("ruby_lsp_probe: rc=%s stdout=%q -> %s, want { %s } (%s)"):format(
      tostring(c.rc), c.stdout or "", vim.inspect(results), tostring(c.want), c.why))
  end
  -- 結果を渡した後に回ってくるもの (遅れて届く終了・残っているタイマー) で、結果をもう一度渡さない
  if not exit_result then seen.on_exit({ code = 0, signal = 0, stdout = "0.26.11\n", stderr = "" }) end
  local nth = 1
  while timers[nth] do
    if not timers[nth].fired then fire(nth) end
    nth = nth + 1
  end
  if #results ~= 1 then
    fail_restoring(("結果を %d 回渡した。1 回であること (%s)"):format(#results, c.why))
  end
  if not vim.deep_equal(killed, c.kills or {}) then
    fail_restoring(("送った kill が %s, want %s (%s)"):format(vim.inspect(killed), vim.inspect(c.kills or {}), c.why))
  end
end
vim.system = orig.system
vim.schedule = orig.schedule
vim.defer_fn = orig.defer_fn

-- 本物のプロセスを使う節では、打ち切りを止めてプローブを走らせる。打ち切りは本物の時計で動くので、
-- 任せるとマシンが重い日に「起動できない」と判定されて落ちる。止めた打ち切りは held_cutoff に残す
local held_cutoff
local function probe_holding_cutoff(dir, cb)
  vim.defer_fn = function(fn) held_cutoff = fn end
  local ok, err = pcall(orig.probe, dir, cb)
  vim.defer_fn = orig.defer_fn
  if not ok then error(err, 0) end
end
-- 止めておいた打ち切りを回す。打ち切りが予約するタイマーも、本物の時計に任せず、続けてその場で回す
local function fire_held_cutoff()
  local reserved = { held_cutoff }
  vim.defer_fn = function(fn) table.insert(reserved, fn) end
  local ok, err = pcall(function()
    for _, fn in ipairs(reserved) do fn() end
  end)
  vim.defer_fn = orig.defer_fn
  return ok, err
end
-- fn の間に、lsp.lua が vim.wait で待った回数を返す (プロセスの :wait() も中で vim.wait を呼ぶ)。
-- 「呼び出しの中で結果が届いたか」では、fast_only の待ちが見えない (予約した結果を回さずに待つ)。
-- ほかのプラグインの vim.wait は数えない (ファイルを開く流れの中で、何が待つかは環境で変わる)
local function lsp_waits(fn)
  local waits = 0
  vim.wait = function(...)
    if debug.traceback():find("dotfiles/lsp.lua", 1, true) then waits = waits + 1 end
    return orig.wait(...)
  end
  local ok, err = pcall(fn)
  vim.wait = orig.wait
  if not ok then error(err, 0) end
  return waits
end

-- 3b. 本物の vim.system とつないで 1 回走らせる (上は vim.system を模しているので、模した形が
--     この nvim の実物と合っていることをここで見る)。ruby-lsp の代わりに、名前だけ同じ script を置く
local probe_tmp = vim.fn.tempname()
vim.fn.mkdir(probe_tmp .. "/bin", "p")
vim.fn.writefile({ "#!/bin/sh", "echo 0.0.0-fake" }, probe_tmp .. "/bin/ruby-lsp")
vim.uv.fs_chmod(probe_tmp .. "/bin/ruby-lsp", 493) -- 0755
local function fail_probe_tmp(msg)
  vim.fn.delete(probe_tmp, "rf")
  fail_restoring(msg)
end
lsp.ruby_env = function() return { RBENV_VERSION = "", PATH = probe_tmp .. "/bin:/usr/bin:/bin" } end
local real_result, real_in_fast, real_count = nil, nil, 0
local real_waits = lsp_waits(function()
  probe_holding_cutoff(probe_tmp, function(runnable)
    real_result, real_in_fast, real_count = runnable, vim.in_fast_event(), real_count + 1
  end)
end)
if real_result ~= nil then
  fail_probe_tmp("本物のプロセスの結果が、プローブを起こした呼び出しの中で届いた。終了を待っている")
end
if real_waits ~= 0 then
  fail_probe_tmp(("プローブを起こす呼び出しの中で vim.wait を %d 回呼んだ。プロセスの終了を待っている"):format(real_waits))
end
if not vim.wait(10000, function() return real_result ~= nil end, 10) then
  fail_probe_tmp("本物のプロセスの結果が 10 秒待っても届かない")
end
if real_result ~= true then
  fail_probe_tmp(("バージョンを名乗って rc=0 で終わる script の結果が %s。true であること"):format(tostring(real_result)))
end
if real_in_fast then
  fail_probe_tmp("本物のプロセスの結果を fast event context の中で渡した。結果を受ける側は nvim の API を呼ぶので、そこでは error になる")
end
-- 終わった本物のプロセスに打ち切りが来ても、error にならず、結果をもう一度渡さない
local cutoff_ok, cutoff_err = fire_held_cutoff()
if not cutoff_ok or real_count ~= 1 then
  fail_probe_tmp(("終わった本物のプロセスへの打ち切りが error=%s、渡した結果が %d 回。error なし・1 回であること"):format(
    tostring(cutoff_err), real_count))
end
-- 3 の模した vim.system は、終了の callback が呼ばれた時点で is_closing() が true を返す形にしてある。本物も同じかを見る
local exited_proc, closing_at_exit
exited_proc = vim.system({ "/bin/sh", "-c", "exit 0" }, {}, function() closing_at_exit = exited_proc:is_closing() end)
if not vim.wait(10000, function() return closing_at_exit ~= nil end, 10) then
  fail_probe_tmp("vim.system の終了の callback が 10 秒待っても呼ばれない")
end
if closing_at_exit ~= true then
  fail_probe_tmp("nvim の vim.system が、終了の callback の時点で is_closing() に true を返さなくなった。打ち切りが終わったプロセスの pid へ kill を送る")
end
real_result = nil
lsp.ruby_env = function() return { RBENV_VERSION = "", PATH = probe_tmp .. "/no-such-dir" } end
local spawn_contained, spawn_err = pcall(probe_holding_cutoff, probe_tmp, function(runnable) real_result = runnable end)
if not spawn_contained then
  fail_probe_tmp(("PATH に ruby-lsp が無いときの error が ruby_lsp_probe の外へ抜けた: %s"):format(tostring(spawn_err)))
end
if real_result ~= false then
  fail_probe_tmp(("PATH に ruby-lsp が無いときの結果が %s。その場で false を渡すこと"):format(tostring(real_result)))
end
-- 13. 打ち切りまでの時間は、プロセスを起こした時点から数える。libuv のタイマーは、ループが周回の頭で控えた時刻を
--     起点にするので、起こす手前で nvim が固まっていると (先に走る autocmd の重い処理)、起点がその分だけ古い。
--     ここだけは本物のタイマーに任せる (模したタイマーには、控えた時刻が無い)。張られたタイマーは、後の節へ残さないよう閉じる
vim.fn.mkdir(probe_tmp .. "/slow", "p")
vim.fn.writefile({ "#!/bin/sh", "sleep 0.3", "echo 0.0.0-fake" }, probe_tmp .. "/slow/ruby-lsp")
vim.uv.fs_chmod(probe_tmp .. "/slow/ruby-lsp", 493) -- 0755
lsp.ruby_env = function() return { RBENV_VERSION = "", PATH = probe_tmp .. "/slow:/usr/bin:/bin" } end
local armed = {}
vim.defer_fn = function(fn, ms)
  local timer = orig.defer_fn(fn, ms)
  table.insert(armed, timer)
  return timer
end
real_result = nil
local stalled_ms = probe_cutoff_ms - 100
vim.uv.sleep(stalled_ms) -- 待ちではなく入力: ループが控えた時刻を、打ち切りの時間の 100ms 手前まで古くする
local stale_ok, stale_err = pcall(orig.probe, probe_tmp, function(runnable) real_result = runnable end)
vim.defer_fn = orig.defer_fn
local stale_arrived = stale_ok and vim.wait(10000, function() return real_result ~= nil end, 10)
for _, timer in ipairs(armed) do
  if not timer:is_closing() then timer:close() end
end
if not stale_arrived then
  fail_probe_tmp(("手前で固まった後に起こしたプローブの結果が届かない (error=%s)"):format(tostring(stale_err)))
end
if real_result ~= true then
  fail_probe_tmp(("起こす手前で nvim が %dms 固まった後の、0.3 秒で終わるプローブの結果が %s。true であること (打ち切りまでの時間を、固まる前の時刻から数えると、起こしてすぐ止めてしまう)"):format(
    stalled_ms, tostring(real_result)))
end
vim.fn.delete(probe_tmp, "rf")
lsp.ruby_env = orig.ruby_env

-- 2. Gemfile の有無 × 起動可否の 4 象限
local cases = {
  { dir = "/tmp/p-both", gemfile = true, runnable = true, want = "ruby_lsp", why = "Gemfile あり + 起動できる" },
  { dir = "/tmp/p-no-gem", gemfile = true, runnable = false, want = "solargraph", why = "Gemfile あるが ruby-lsp 未導入" },
  { dir = "/tmp/p-no-gemfile", gemfile = false, runnable = true, want = "solargraph", why = "Gemfile が無い (.git だけの root)" },
  { dir = "/tmp/p-neither", gemfile = false, runnable = false, want = "solargraph", why = "どちらも無い" },
}

local probe_calls = {}
lsp.has_gemfile = function(dir)
  for _, c in ipairs(cases) do
    if c.dir == dir then return c.gemfile end
  end
  return false
end
lsp.ruby_lsp_probe = function(dir, cb)
  probe_calls[dir] = (probe_calls[dir] or 0) + 1
  for _, c in ipairs(cases) do
    if c.dir == dir then return cb(c.runnable) end
  end
  cb(false)
end

lsp.ruby_server_cache = {}
for _, c in ipairs(cases) do
  local got = resolve_now(c.dir)
  if got ~= c.want then
    fail_restoring(("ruby_server_resolve(%q) = %q, want %q (%s)"):format(c.dir, got, c.want, c.why))
  end
end

-- 4. 同じ root を何度引いてもプローブは 1 回だけ
for _ = 1, 3 do
  for _, c in ipairs(cases) do resolve_now(c.dir) end
end
for _, c in ipairs(cases) do
  if c.gemfile and probe_calls[c.dir] ~= 1 then
    fail_restoring(("root=%q のプローブが %d 回走った。root ごとに 1 回であること"):format(
      c.dir, probe_calls[c.dir] or 0))
  end
  if not c.gemfile and probe_calls[c.dir] then
    fail_restoring(("root=%q は Gemfile が無いのにプローブが走った (先に落とすこと)"):format(c.dir))
  end
end

-- ここから先は root_dir を直接呼ぶ。nvim が root_dir を呼ぶのは enable 済みのサーバだけなので、
-- 同じ前提を作る (11 の「止められていたら attach しない」は下で個別に見る)
vim.lsp.is_enabled = function() return true end

-- 1. root_dir 経由の排他
local buf = vim.api.nvim_create_buf(false, true)
local checked = 0
for _, c in ipairs(cases) do
  vim.fs.root = function() return c.dir end
  local called = {}
  for _, name in ipairs({ "ruby_lsp", "solargraph" }) do
    local cfg = lsp.servers[name]
    if not cfg or type(cfg.root_dir) ~= "function" then
      fail_restoring(("M.servers.%s.root_dir が関数でない。排他は root_dir 経由でしか効かない"):format(name))
    end
    cfg.root_dir(buf, function(d) called[name] = d end)
  end
  local n = (called.ruby_lsp and 1 or 0) + (called.solargraph and 1 or 0)
  if n ~= 1 then
    fail_restoring(("root=%q で on_dir を呼んだサーバが %d 個 (ruby_lsp=%s solargraph=%s)。ちょうど 1 個であること"):format(
      c.dir, n, tostring(called.ruby_lsp), tostring(called.solargraph)))
  end
  if called[c.want] ~= c.dir then
    fail_restoring(("root=%q は %s が %s を受け取るはず (実際: ruby_lsp=%s solargraph=%s)"):format(
      c.dir, c.want, c.dir, tostring(called.ruby_lsp), tostring(called.solargraph)))
  end
  checked = checked + 1
end

-- root が決まらない (Gemfile も .git も無い) ときはどちらも attach しない
vim.fs.root = function() return nil end
local none = {}
for _, name in ipairs({ "ruby_lsp", "solargraph" }) do
  lsp.servers[name].root_dir(buf, function(d) none[name] = d end)
end
if none.ruby_lsp or none.solargraph then
  fail_restoring(("root 未解決なのに on_dir が呼ばれた (ruby_lsp=%s solargraph=%s)"):format(
    tostring(none.ruby_lsp), tostring(none.solargraph)))
end

-- root を決める処理が落ちても、error を root_dir の外へ抜かさず、落ちたことを知らせる
vim.fs.root = function() error("root lookup exploded") end
local warned = {}
vim.notify_once = function(msg, level) table.insert(warned, { msg = msg, level = level }) end
local named_buf = vim.api.nvim_create_buf(false, true)
vim.api.nvim_buf_set_name(named_buf, "/tmp/p-warn/app/x.rb")
local named_path = vim.api.nvim_buf_get_name(named_buf) -- nvim が絶対パスに直した後の名前
local contained = pcall(function()
  for _, b in ipairs({ buf, named_buf }) do
    for _, name in ipairs({ "ruby_lsp", "solargraph" }) do
      lsp.servers[name].root_dir(b, function(d) none[name] = d end)
    end
  end
end)
vim.notify_once = orig.notify_once
vim.api.nvim_buf_delete(named_buf, { force = true })
if not contained then
  fail_restoring("root を決める処理の error が root_dir の外へ抜けた。nvim は root_dir を pcall せずサーバ名順に回すので、後ろに並ぶサーバがまとめて起動しなくなる")
end
if none.ruby_lsp or none.solargraph then
  fail_restoring("root を決める処理が落ちたのに on_dir が呼ばれた")
end
if #warned == 0 then
  fail_restoring("root を決める処理が落ちたのに何も知らせていない (どちらのサーバも attach しないので、知らせないと原因が分からない)")
end
for _, w in ipairs(warned) do
  if w.level ~= vim.log.levels.WARN or not tostring(w.msg):find("root lookup exploded", 1, true) then
    fail_restoring(("root を決める処理が落ちたときの知らせが %s。WARN で、error の文面を含むこと"):format(vim.inspect(w)))
  end
end
-- 知らせは、どのバッファのことかを読める形で名指す (名前の無いバッファを番号だけで出すと、何の数字か分からない)
local warned_text = table.concat(vim.tbl_map(function(w) return tostring(w.msg) end, warned), "\n")
if not named_path:find("p-warn/app/x.rb", 1, true) then
  fail_restoring(("名前を付けたバッファの名前が %q。テストの前提が崩れている"):format(named_path))
end
for _, where in ipairs({ ("名前の無いバッファ %d の"):format(buf), named_path .. " の" }) do
  if not warned_text:find(where, 1, true) then
    fail_restoring(("root を決める処理が落ちたときの知らせが、どのバッファかを名指していない (%q が無い): %s"):format(where, warned_text))
  end
end

-- 4 / 11 / 12. プローブが走っている間。結果はここから手で返す
local probes = {}
lsp.has_gemfile = function() return true end
lsp.ruby_lsp_probe = function(dir, cb) table.insert(probes, { dir = dir, cb = cb }) end
local function new_buf() return vim.api.nvim_create_buf(false, true) end
-- nvim と同じく 2 サーバぶんの root_dir を呼び、on_dir を呼んだサーバを called へ積む
local function call_root_dirs(b, called)
  for _, name in ipairs({ "ruby_lsp", "solargraph" }) do
    lsp.servers[name].root_dir(b, function(d) table.insert(called, { buf = b, server = name, root = d }) end)
  end
end
local function start_waiting(root)
  lsp.ruby_server_cache = {}
  probes = {}
  vim.fs.root = function() return root end
  vim.lsp.is_enabled = function() return true end
end

for _, c in ipairs({
  { root = "/tmp/p-wait-yes", runnable = true, want = "ruby_lsp" },
  { root = "/tmp/p-wait-no", runnable = false, want = "solargraph" },
}) do
  start_waiting(c.root)
  local called, b1, b2 = {}, new_buf(), new_buf()
  call_root_dirs(b1, called)
  call_root_dirs(b2, called)
  if #probes ~= 1 or probes[1].dir ~= c.root then
    fail_restoring(("root=%q の結果を待っている間に走ったプローブが %s。1 回であること (もう一方のサーバと別のバッファは、走っているプローブを待つ)"):format(
      c.root, vim.inspect(vim.tbl_map(function(p) return p.dir end, probes))))
  end
  if #called ~= 0 then
    fail_restoring(("プローブの結果が出る前に on_dir を呼んだ: %s"):format(vim.inspect(called)))
  end
  probes[1].cb(c.runnable)
  local want_called = {
    { buf = b1, server = c.want, root = c.root },
    { buf = b2, server = c.want, root = c.root },
  }
  if not vim.deep_equal(called, want_called) then
    fail_restoring(("結果 (起動できる=%s) が出た後の on_dir が %s, want %s (待っていたバッファごとに、担当のサーバだけが呼ぶ)"):format(
      tostring(c.runnable), vim.inspect(called), vim.inspect(want_called)))
  end
  local b3 = new_buf()
  call_root_dirs(b3, called)
  if #probes ~= 1 or #called ~= 3 or called[3].buf ~= b3 or called[3].server ~= c.want then
    fail_restoring(("判定が済んだ root で開いたバッファ: プローブ %d 回 / on_dir %s。プローブを増やさず、担当のサーバがその場で呼ぶこと"):format(
      #probes, vim.inspect(called[3])))
  end
end

-- 4. 別の root のプローブが同時に走っても、root ごとに 1 本ずつ走り、結果を取り違えない
start_waiting(nil)
do
  local called, a, b = {}, new_buf(), new_buf()
  local root_of = { [a] = "/tmp/p-multi-a", [b] = "/tmp/p-multi-b" }
  vim.fs.root = function(target) return root_of[target] end
  call_root_dirs(a, called)
  call_root_dirs(b, called)
  local probed = vim.tbl_map(function(p) return p.dir end, probes)
  if not vim.deep_equal(probed, { "/tmp/p-multi-a", "/tmp/p-multi-b" }) then
    fail_restoring(("2 つの root のバッファを続けて開いたときのプローブが %s。root ごとに 1 本ずつ走ること (別の root の結果を待つと、その root の ruby で測った結果を使う)"):format(
      vim.inspect(probed)))
  end
  probes[2].cb(false) -- 後から起こした root の結果が先に届く
  probes[1].cb(true)
  local want_called = {
    { buf = b, server = "solargraph", root = "/tmp/p-multi-b" },
    { buf = a, server = "ruby_lsp", root = "/tmp/p-multi-a" },
  }
  if not vim.deep_equal(called, want_called) then
    fail_restoring(("2 つの root の結果が逆の順で届いた後の on_dir が %s, want %s"):format(vim.inspect(called), vim.inspect(want_called)))
  end
end

-- 11. 結果を待っている間に閉じられたバッファには attach しない
start_waiting("/tmp/p-closed")
do
  local called, kept, closed = {}, new_buf(), new_buf()
  call_root_dirs(kept, called)
  call_root_dirs(closed, called)
  vim.api.nvim_buf_delete(closed, { unload = true })
  if not vim.api.nvim_buf_is_valid(closed) or vim.api.nvim_buf_is_loaded(closed) then
    fail_restoring("前提が崩れている: unload したバッファは「在るが読み込まれていない」はず")
  end
  probes[1].cb(true)
  if #called ~= 1 or called[1].buf ~= kept then
    fail_restoring(("結果を待っている間に 1 つを閉じた後の on_dir が %s。開いたままのバッファ (%d) だけで呼ぶこと (閉じたバッファで呼ぶと、開いているバッファの無いサーバが起動する)"):format(
      vim.inspect(called), kept))
  end
end

-- 11. 結果を待っている間に止められたサーバは起こさない。見るのは担当のサーバが止められたかで、
--     もう一方が止められていても、担当のサーバは起こす
for _, c in ipairs({
  { stopped = "ruby_lsp", runnable = true },
  { stopped = "solargraph", runnable = false },
  { stopped = "solargraph", runnable = true, want = "ruby_lsp" },
}) do
  start_waiting("/tmp/p-disabled")
  local called, enabled, b = {}, { ruby_lsp = true, solargraph = true }, new_buf()
  vim.lsp.is_enabled = function(name) return enabled[name] end
  call_root_dirs(b, called)
  enabled[c.stopped] = false
  probes[1].cb(c.runnable)
  local want_called = c.want and { { buf = b, server = c.want, root = "/tmp/p-disabled" } } or {}
  if not vim.deep_equal(called, want_called) then
    fail_restoring(("結果を待っている間に %s を止めた後 (起動できる=%s) の on_dir が %s, want %s"):format(
      c.stopped, tostring(c.runnable), vim.inspect(called), vim.inspect(want_called)))
  end
end

-- 12. 結果を待っている間に solargraph へ倒したら、後から届いた結果で ruby_lsp に戻さない。
--     待っていたバッファは、倒した経路の引き直しで solargraph を受け取る。古い結果では呼ばれない
start_waiting("/tmp/p-fell")
do
  local called, b = {}, new_buf()
  call_root_dirs(b, called)
  local fell = lsp.ruby_lsp_failed("/tmp/p-fell", 78, 0, {
    notify = function() end,
    reattach = function() call_root_dirs(b, called) end,
    solargraph_enabled = function() return true end,
    server_binary_available = function() return true end,
  })
  if fell ~= true then fail_restoring("前提が崩れている: 結果を待っている root の異常終了を倒していない") end
  local want_fell = { { buf = b, server = "solargraph", root = "/tmp/p-fell" } }
  if not vim.deep_equal(called, want_fell) then
    fail_restoring(("solargraph へ倒した経路の引き直しの on_dir が %s, want %s"):format(vim.inspect(called), vim.inspect(want_fell)))
  end
  probes[1].cb(true)
  if not vim.deep_equal(called, want_fell) then
    fail_restoring(("solargraph へ倒した後に届いた結果で、待っていたバッファの on_dir が %s, want %s (古い結果では呼ばない。倒した経路が引き直している)"):format(
      vim.inspect(called), vim.inspect(want_fell)))
  end
  called = {}
  call_root_dirs(b, called)
  if #called == 0 then
    fail_restoring("solargraph へ倒した root で、どのサーバも on_dir を呼ばない")
  end
  for _, c in ipairs(called) do
    if c.server ~= "solargraph" then
      fail_restoring(("solargraph へ倒した root で %s が on_dir を呼んだ (倒した後に届いたプローブの結果を使っている): %s"):format(
        c.server, vim.inspect(called)))
    end
  end
end

-- 12 / 15. :RubyLspReset がサーバを止めている間に届いた結果では起こさない。reset は、サーバを有効に戻して判定を
--          捨てた後に、開いているバッファを引き直して測り直す
start_waiting("/tmp/p-reset")
do
  local called, b, on, reattached = {}, new_buf(), true, 0
  vim.lsp.is_enabled = function() return on end
  call_root_dirs(b, called)
  lsp.ruby_reset({
    enable = function(_, enable) on = enable ~= false end,
    wait = function(_, cond)
      probes[1].cb(true)
      return cond()
    end,
    running = function() return 0 end,
    reattach = function()
      reattached = reattached + 1
      if not on then
        fail_restoring("ruby_reset が、サーバを有効に戻す前に root_dir を引き直した (止めている間は、引き直してもサーバが起きない)")
      end
      if next(lsp.ruby_server_cache) ~= nil then
        fail_restoring(("ruby_reset が、判定を捨てる前に root_dir を引き直した (選び直しにならない): %s"):format(vim.inspect(lsp.ruby_server_cache)))
      end
      call_root_dirs(b, called)
    end,
  })
  if #called ~= 0 then
    fail_restoring(("サーバを止めている間に届いたプローブの結果で on_dir を呼んだ: %s"):format(vim.inspect(called)))
  end
  if reattached ~= 1 then
    fail_restoring(("サーバを有効に戻す呼び出しが root_dir を引き直さなかったときの、ruby_reset の引き直しが %d 回。1 回引き直すこと (VimEnter より前の nvim は引き直さないので、引き直さないとどちらのサーバも attach しない)"):format(
      reattached))
  end
  if #probes ~= 2 then
    fail_restoring(("ruby_reset の後に走ったプローブが %d 回目。測り直すこと"):format(#probes))
  end
  probes[2].cb(false)
  if not vim.deep_equal(called, { { buf = b, server = "solargraph", root = "/tmp/p-reset" } }) then
    fail_restoring(("ruby_reset の後に測り直した結果の on_dir が %s"):format(vim.inspect(called)))
  end
end

-- 12 / 15. :RubyLspReset の前に走り出したプローブの結果は、reset の後に届いても、判定にも起動にも使わない。
--          reset の後の結果で attach が済んだ後に届いても on_dir を呼ばない (その間に利用者が止めたサーバを起こし直す)。
--          引き直すのは 1 回だけ: nvim が引き直したら (VimEnter の後)、ruby_reset は重ねない
for _, c in ipairs({
  { repull = "nvim", order = { 1, 2 }, arrival = "古い結果 → 新しい結果" },
  { repull = "nvim", order = { 2, 1 }, arrival = "新しい結果 → 古い結果" },
  { repull = "ruby_reset", order = { 1, 2 }, arrival = "古い結果 → 新しい結果" },
  { repull = "ruby_reset", order = { 2, 1 }, arrival = "新しい結果 → 古い結果" },
}) do
  start_waiting("/tmp/p-reset-late")
  local called, b, reattached = {}, new_buf(), 0
  call_root_dirs(b, called)
  lsp.ruby_reset({
    enable = function(_, enable)
      if enable ~= false and c.repull == "nvim" then call_root_dirs(b, called) end
    end,
    wait = function(_, cond) return cond() end,
    running = function() return 0 end,
    reattach = function()
      reattached = reattached + 1
      call_root_dirs(b, called)
    end,
  })
  local want_reattached = c.repull == "nvim" and 0 or 1
  if reattached ~= want_reattached then
    fail_restoring(("サーバを有効に戻す呼び出しが root_dir を%sときの、ruby_reset の引き直しが %d 回, want %d"):format(
      c.repull == "nvim" and "引き直した" or "引き直さなかった", reattached, want_reattached))
  end
  if #probes ~= 2 then
    fail_restoring(("ruby_reset の後に走ったプローブが %d 回目。測り直すこと"):format(#probes))
  end
  local results = { true, false } -- reset の前のプローブは「起動できる」、後のプローブは「起動できない」
  for _, i in ipairs(c.order) do probes[i].cb(results[i]) end
  local want_called = { { buf = b, server = "solargraph", root = "/tmp/p-reset-late" } }
  if not vim.deep_equal(called, want_called) then
    fail_restoring(("ruby_reset の前後のプローブの結果が「%s」の順で届いた後の on_dir が %s, want %s (reset の後に測った結果で 1 回だけ呼ぶ。引き直したのは %s)"):format(
      c.arrival, vim.inspect(called), vim.inspect(want_called), c.repull))
  end
end

-- 15. nvim が引き直したかは、root の場所だけで担当が決まるバッファ (root ごとの判定を引かない) の引き直しでも分かる
start_waiting(nil)
do
  local called, b, reattached = {}, new_buf(), 0
  vim.fs.root = function(_, markers) return #markers == 1 and "/tmp/p-outer" or "/tmp/p-outer/vendor/x" end
  lsp.ruby_reset({
    enable = function(_, enable)
      if enable ~= false then call_root_dirs(b, called) end
    end,
    wait = function(_, cond) return cond() end,
    running = function() return 0 end,
    reattach = function() reattached = reattached + 1 end,
  })
  local want_called = { { buf = b, server = "solargraph", root = "/tmp/p-outer/vendor/x" } }
  if #probes ~= 0 or not vim.deep_equal(called, want_called) then
    fail_restoring(("前提が崩れている: git repo の root でない root のバッファの引き直しが、プローブ %d 回 / on_dir %s (プローブ無しで solargraph のはず)"):format(
      #probes, vim.inspect(called)))
  end
  if reattached ~= 0 then
    fail_restoring(("root の場所だけで担当が決まるバッファを nvim が引き直したのに、ruby_reset がもう %d 回引き直した。重ねないこと"):format(reattached))
  end
end

-- 10. 結果を待っている間の :RubyLspInfo は「判定中」と出し、待っている呼び出しを壊さない
start_waiting("/tmp/p-info")
do
  local called, b = {}, new_buf()
  call_root_dirs(b, called)
  local text = table.concat(lsp.ruby_info_lines(b), "\n")
  if not text:find("判定中", 1, true) then
    fail_restoring(("プローブの結果を待っている間の :RubyLspInfo が %q。「判定中」と出すこと"):format(text))
  end
  if #probes ~= 1 then
    fail_restoring(":RubyLspInfo がプローブを走らせた。報告が観測対象を書き換えている")
  end
  probes[1].cb(true)
  if #called ~= 1 or called[1].server ~= "ruby_lsp" then
    fail_restoring((":RubyLspInfo を出した後に届いた結果の on_dir が %s。待っていたバッファで ruby_lsp が呼ぶこと"):format(
      vim.inspect(called)))
  end
end

restore()

-- 7. 実ファイルシステムでの root ゲート。ここだけは vim.fs.root を差し替えない
-- (marker の順序そのものが load-bearing なので、定数関数に置き換えると検査できない)。
local tmp = vim.fn.tempname()
vim.fn.mkdir(tmp, "p")
-- macOS の一時領域は /var -> /private/var の symlink 配下にある。vim.fs.root は実パスを返すので、
-- 期待値も実パスへ揃える (揃えないと「ゲートは効いているのに文字列だけ食い違う」赤になる)
tmp = vim.uv.fs_realpath(tmp) or tmp
local function mk(rel, is_dir)
  local path = tmp .. "/" .. rel
  vim.fn.mkdir(vim.fs.dirname(path), "p")
  if is_dir then vim.fn.mkdir(path, "p") else vim.fn.writefile({ "" }, path) end
  return path
end
local function fail_fs(msg)
  restore()
  vim.fn.delete(tmp, "rf")
  fail(msg)
end

mk("repo/.git", true)
mk("repo/Gemfile")
local in_repo = mk("repo/app/models/x.rb")
-- vendor 配下の gem。gem 自身が Gemfile を同梱している形 (実測: ubiregi-server の vendor に 156 件)
mk("repo/vendor/bundle/ruby/3.1.0/gems/json-1.0/Gemfile")
local in_vendor = mk("repo/vendor/bundle/ruby/3.1.0/gems/json-1.0/lib/json.rb")
-- git repo の外にある gem ツリー (rbenv の gems 相当。実測 152 件が Gemfile 同梱)
mk("loose/gems/foo-1.0/Gemfile")
local outside = mk("loose/gems/foo-1.0/lib/foo.rb")
-- 🚨 bundler の git ソース gem。**自分の .git を持つ** (bundler が clone するため) ので、
--    「root が git repo の root か」だけのゲートは通ってしまう。実測 2026-09-09: rbenv と
--    ubiregi-server の vendor を合わせて bundler/gems 配下の 21/21 件が .git と Gemfile を
--    両方持つ。ここに .git を置いていなかったので、この退行は fixture から見えなかった。
mk("repo/vendor/bundle/ruby/3.1.0/bundler/gems/axlsx-abc123/.git", true)
mk("repo/vendor/bundle/ruby/3.1.0/bundler/gems/axlsx-abc123/Gemfile")
local git_gem = mk("repo/vendor/bundle/ruby/3.1.0/bundler/gems/axlsx-abc123/lib/axlsx.rb")

-- プローブは常に成功させる (ここで見たいのは root ゲートであって起動可否ではない)
lsp.ruby_lsp_probe = function(_, cb) cb(true) end
vim.lsp.is_enabled = function() return true end
lsp.has_gemfile = orig.has_gemfile
lsp.ruby_server_cache = {}

local fs_cases = {
  { file = in_repo, want = "ruby_lsp", root = tmp .. "/repo", why = "repo root (Gemfile と .git が同じ場所)" },
  { file = in_vendor, want = "solargraph", root = tmp .. "/repo/vendor/bundle/ruby/3.1.0/gems/json-1.0",
    why = "vendor 配下の gem。root が repo root でないので ruby_lsp を選ばない" },
  { file = outside, want = "solargraph", root = tmp .. "/loose/gems/foo-1.0",
    why = "git repo の外の gem ツリー。.git が無いので ruby_lsp を選ばない" },
  { file = git_gem, want = "solargraph",
    root = tmp .. "/repo/vendor/bundle/ruby/3.1.0/bundler/gems/axlsx-abc123",
    why = "bundler の git ソース gem。**自分の .git を持つ**ので git-root ゲートは通る。gems セグメントで弾くこと (通すと vendor ツリーに .ruby-lsp/ を掘り、bundle install が走る)" },
}
for _, c in ipairs(fs_cases) do
  local b = vim.api.nvim_create_buf(false, false)
  vim.api.nvim_buf_set_name(b, c.file)
  local called = {}
  for _, name in ipairs({ "ruby_lsp", "solargraph" }) do
    lsp.servers[name].root_dir(b, function(d) called[name] = d end)
  end
  local n = (called.ruby_lsp and 1 or 0) + (called.solargraph and 1 or 0)
  if n ~= 1 then
    fail_fs(("file=%q で on_dir を呼んだサーバが %d 個 (ruby_lsp=%s solargraph=%s)。ちょうど 1 個であること (%s)"):format(
      c.file, n, tostring(called.ruby_lsp), tostring(called.solargraph), c.why))
  end
  if called[c.want] ~= c.root then
    fail_fs(("file=%q は %s が root=%q を受け取るはず (%s)。実際: ruby_lsp=%s solargraph=%s"):format(
      c.file, c.want, c.root, c.why, tostring(called.ruby_lsp), tostring(called.solargraph)))
  end
end
vim.fn.delete(tmp, "rf")
restore()

-- 8. M.ruby_env 本体。PATH は合成値で見る (実 PATH に依存させると CI で意味が変わる)
local mason_bin = lsp.mason_bin()
if type(mason_bin) ~= "string" or mason_bin == "" then
  fail(("mason_bin() = %s。_nviminit.lua が PATH へ入れる文字列と同じ出典であること"):format(vim.inspect(mason_bin)))
end
local env_cases = {
  { path = mason_bin .. ":/usr/bin:/bin", want = "/usr/bin:/bin", why = "先頭の mason bin を落とす" },
  { path = "/usr/bin:" .. mason_bin .. ":/bin", want = "/usr/bin:/bin", why = "途中の mason bin も落とす" },
  { path = "/usr/bin:/bin", want = "/usr/bin:/bin", why = "mason bin が無ければ素通し" },
  { path = "/usr/bin::/bin:", want = "/usr/bin:/bin", why = "空エントリ (= cwd) は落とす" },
  { path = mason_bin .. "/other:/bin", want = mason_bin .. "/other:/bin", why = "前方一致では落とさない" },
}
for _, c in ipairs(env_cases) do
  local got = lsp.ruby_env(c.path, mason_bin)
  if got.PATH ~= c.want then
    fail(("ruby_env(%q).PATH = %q, want %q (%s)"):format(c.path, got.PATH, c.want, c.why))
  end
  if got.RBENV_VERSION ~= "" then
    fail(("ruby_env(%q).RBENV_VERSION = %s。空文字であること (rbenv は空を未設定として扱い project の .ruby-version へ戻る。unset は vim.system の env では表現できない)"):format(
      c.path, vim.inspect(got.RBENV_VERSION)))
  end
end
-- 🚨 production の呼び出しは 3 箇所とも **引数ゼロ** (ruby_lsp_probe / servers.ruby_lsp.cmd /
--    ruby_info_lines)。上の env_cases は必ず 2 引数で呼ぶので、既定値の配線
--    (`mason_bin or M.mason_bin()` / `path or vim.env.PATH`) が丸ごと無検査になる。
--    `or ""` へ変異すると mason 除外が死ぬ / 子プロセスの PATH が空になるのに全部緑。
local real_path = vim.env.PATH
vim.env.PATH = mason_bin .. ":/usr/bin:/bin"
local defaulted = lsp.ruby_env()
vim.env.PATH = real_path
if defaulted.PATH ~= "/usr/bin:/bin" then
  fail(("引数ゼロの ruby_env().PATH = %q, want \"/usr/bin:/bin\" (既定値の配線が切れている: vim.env.PATH を読み、M.mason_bin() を除外すること)"):format(
    tostring(defaulted.PATH)))
end
if defaulted.RBENV_VERSION ~= "" then
  fail("引数ゼロの ruby_env() が RBENV_VERSION を空にしていない")
end

-- _nviminit.lua が mason bin を自前で組み立て直していないこと。組み立て直すと文字列が
-- ズレたときに除外が無言で効かなくなる (2 ファイルに同じ判断が生える)。
-- 🚨 コメント行は落としてから見る。落とさないと (a) 説明コメントの "lsp.mason_bin()" だけで
--    後半の検査が満たされ (vacuous)、(b) どこかのコメントに "mason/bin" と書いた瞬間に
--    前半が偽陽性で落ちる。検査したいのは**コード**であってコメントではない。
local init_code = {}
for _, line in ipairs(vim.fn.readfile(vim.fn.fnamemodify(debug.getinfo(1, "S").source:sub(2), ":p:h:h:h") .. "/_nviminit.lua")) do
  if not line:match("^%s*%-%-") then table.insert(init_code, line) end
end
init_code = table.concat(init_code, "\n")
if init_code:find("mason/bin", 1, true) then
  fail("_nviminit.lua のコードが \"mason/bin\" を直接組み立てている。lsp.mason_bin() を使うこと (ruby_env の除外と文字列が一致しなくなる)")
end
if not init_code:find("mason_bin()", 1, true) then
  fail("_nviminit.lua のコードが lsp.mason_bin() を呼んでいない。PATH へ入れる文字列と除外する文字列の出典が分かれる")
end

-- 8b. 実サーバの cmd も同じ env / cwd で起動する (プローブだけ直しても意味がない)
local ruby_cfg = lsp.servers.ruby_lsp
if type(ruby_cfg.cmd) ~= "function" then
  fail(("servers.ruby_lsp.cmd が %s。関数であること (table にすると nvim は cmd_env を使うが、_nviminit.lua の enable_available が executable() 判定の枝に入る)"):format(type(ruby_cfg.cmd)))
end
lsp.ruby_env = function() return { RBENV_VERSION = "", PATH = "/marker/server" } end
local spawned
vim.lsp.rpc.start = function(cmd, _, extra) spawned = { cmd = cmd, extra = extra } end
ruby_cfg.cmd({}, { root_dir = "/tmp/p-both" })
lsp.ruby_env = orig.ruby_env
vim.lsp.rpc.start = orig.rpc_start
if not spawned then
  fail_restoring("servers.ruby_lsp.cmd が vim.lsp.rpc.start を呼んでいない")
end
if not vim.deep_equal(spawned.cmd, { "ruby-lsp" }) then
  fail_restoring(("cmd が %s。{\"ruby-lsp\"} であること"):format(vim.inspect(spawned.cmd)))
end
if not spawned.extra or spawned.extra.cwd ~= "/tmp/p-both" then
  fail_restoring(("サーバの cwd が %s。root であること (cwd が変わると rbenv が読む .ruby-version が変わる)"):format(
    vim.inspect(spawned.extra and spawned.extra.cwd)))
end
if not spawned.extra.env or spawned.extra.env.PATH ~= "/marker/server"
  or spawned.extra.env.RBENV_VERSION ~= "" then
  fail_restoring(("サーバの env が %s。M.ruby_env() を渡すこと (cmd が関数のとき nvim は cmd_env を使わないので、ここで渡さなければプローブと違う ruby で走る)"):format(
    vim.inspect(spawned.extra.env)))
end
-- cmd_cwd が来たら優先する (lspconfig の reuse_client が書く)
vim.lsp.rpc.start = function(_, _, extra) spawned = { extra = extra } end
ruby_cfg.cmd({}, { root_dir = "/tmp/p-both", cmd_cwd = "/tmp/reused" })
vim.lsp.rpc.start = orig.rpc_start
if spawned.extra.cwd ~= "/tmp/reused" then
  fail_restoring(("cmd_cwd があるのに cwd が %s。cmd_cwd を優先すること (reuse_client が書く)"):format(
    vim.inspect(spawned.extra.cwd)))
end

-- 9. 起動に失敗したら solargraph へ倒す
local reason_cases = {
  { code = 0, signal = 0, want = false, why = "正常終了" },
  { code = 0, signal = 15, want = false, why = "graceful が timeout して terminate された" },
  { code = 143, signal = 15, want = false, why = "SIGTERM で殺されたときの exit code" },
  { code = 78, signal = 0, want = true, why = "Gemfile.lock が無い (exe/ruby-lsp の BundleNotLocked)" },
  { code = 1, signal = 0, want = true, why = "その他の異常終了" },
  { code = 0, signal = 6, want = true, why = "SIGABRT" },
  -- 🚨 これが本命。client:stop() 経由の停止では ruby-lsp は **exit=1 signal=0** で終わる
  --    (実測 2026-09-09)。signal だけを見ていると :LspStop と :RubyLspReset が自分で
  --    フォールバックを焚き、「選び直す」コマンドが root を solargraph に固定してしまう。
  { code = 1, signal = 0, stopping = true, want = false, why = ":LspStop / :RubyLspReset / nvim 終了" },
  { code = 78, signal = 0, stopping = true, want = false, why = "意図した停止は理由によらず倒さない" },
}
for _, c in ipairs(reason_cases) do
  local got = lsp.ruby_lsp_fallback_reason(c.code, c.signal, c.stopping)
  if (got ~= nil) ~= c.want then
    fail_restoring(("ruby_lsp_fallback_reason(%d, %d, stopping=%s) = %s, 倒す=%s であること (%s)"):format(
      c.code, c.signal, tostring(c.stopping), vim.inspect(got), tostring(c.want), c.why))
  end
end
-- nvim の private フィールドに依存しているので、runtime 側が変わったらここで落とす。
-- 落ちなくなると「意図した停止でも倒す」へ無言で戻る (テストが守る対象は挙動でなく前提)。
local client_src = table.concat(vim.fn.readfile(vim.env.VIMRUNTIME .. "/lua/vim/lsp/client.lua"), "\n")
if not client_src:find("self._is_stopping = true", 1, true) then
  fail_restoring("nvim runtime の Client:stop が _is_stopping を立てなくなった。意図した停止の判定 (lsp.lua の on_exit) を見直すこと")
end
if not client_src:find("rpc.is_closing() or self._is_stopping", 1, true) then
  fail_restoring("nvim runtime の is_stopped の実装が変わった。is_stopped() が使えるようになったなら private フィールド依存をやめられる (lsp.lua の 🚨 を再評価)")
end
if not (lsp.ruby_lsp_fallback_reason(78, 0) or ""):find("bundle install", 1, true) then
  fail_restoring("exit 78 の理由に bundle install の案内が無い。プローブが必ず素通りする形なので対処法まで出す")
end

-- 倒したら **ruby_server_resolve が読む鍵と同じ鍵** が書き変わること。鍵がズレると
-- 「誰も読まないキーへ書いて全部緑」になる (プローブも走り直さない = 1 回で確定)
local fb_root = "/tmp/p-both"
lsp.ruby_server_cache = {}
lsp.has_gemfile = function() return true end
local fb_probes = 0
lsp.ruby_lsp_probe = function(_, cb) fb_probes = fb_probes + 1; cb(true) end
if resolve_now(fb_root) ~= "ruby_lsp" then
  fail_restoring("前提が崩れている: 倒す前は ruby_lsp が選ばれているはず")
end
local notes, reattaches
notes, reattaches = {}, 0
local deps = {
  notify = function(msg) table.insert(notes, msg) end,
  reattach = function() reattaches = reattaches + 1 end,
}
if lsp.ruby_lsp_failed(fb_root, 0, 0, deps) ~= false then
  fail_restoring("正常終了で倒している (手で止めたら別サーバが起動することになる)")
end
if resolve_now(fb_root) ~= "ruby_lsp" then
  fail_restoring("正常終了なのにキャッシュが書き変わった")
end
if lsp.ruby_lsp_failed(fb_root, 78, 0, deps) ~= true then
  fail_restoring("exit 78 で倒していない")
end
if resolve_now(fb_root) ~= "solargraph" then
  fail_restoring(("倒した後の ruby_server_resolve(%q) = %q。solargraph であること (書いた鍵を ruby_server_resolve が読んでいない可能性)"):format(
    fb_root, resolve_now(fb_root)))
end
if fb_probes ~= 1 then
  fail_restoring(("倒した後にプローブが %d 回走った。1 回であること (倒した結果が確定していない)"):format(fb_probes))
end
if #notes ~= 1 or not notes[1]:find(fb_root, 1, true) then
  fail_restoring(("通知が %s。root を含めて 1 回出すこと (黙って倒すと、なぜサーバが変わったか分からない)"):format(vim.inspect(notes)))
end
if reattaches ~= 1 then
  fail_restoring(("再 attach を %d 回呼んだ。1 回であること (呼ばないと開いているバッファは LSP 無しのまま)"):format(reattaches))
end
-- solargraph が enable されていない窓 (mason 未導入 / 導入中) では「切り替えます」と言わない。
-- 言うと、何も起動しないのに嘘の説明がついて Ruby の LSP が消える
lsp.ruby_server_cache = {}
if resolve_now("/tmp/p-both") ~= "ruby_lsp" then fail_restoring("前提が崩れている (9c)") end
local msg2 = {}
lsp.ruby_lsp_failed("/tmp/p-both", 78, 0, {
  notify = function(m) table.insert(msg2, m) end,
  reattach = function() end,
  solargraph_enabled = function() return false end,
})
if #msg2 ~= 1 or msg2[1]:find("solargraph に切り替えます", 1, true) then
  fail_restoring(("solargraph が enable されていないのに「切り替えます」と言っている: %s"):format(vim.inspect(msg2)))
end
if not msg2[1]:find("solargraph も使えません", 1, true) then
  fail_restoring(("solargraph 不在のときの案内が出ていない: %s"):format(vim.inspect(msg2)))
end
lsp.ruby_server_cache = {}
if resolve_now(fb_root) ~= "ruby_lsp" then fail_restoring("前提が崩れている (9c-2)") end
notes, reattaches = {}, 0
lsp.ruby_lsp_failed(fb_root, 78, 0, deps)

-- 2 回目は何もしない (別のバッファで同じ root の client が落ちても通知は増えない)
if lsp.ruby_lsp_failed(fb_root, 78, 0, deps) ~= false or #notes ~= 1 or reattaches ~= 1 then
  fail_restoring("同じ root で 2 回倒している (通知と再 attach が積み上がる)")
end

-- 9b. on_exit の配線。client.root_dir を鍵にしていること
lsp.ruby_server_cache = {}
if resolve_now(fb_root) ~= "ruby_lsp" then fail_restoring("前提が崩れている (9b)") end
if type(ruby_cfg.on_exit) ~= "function" then
  fail_restoring("servers.ruby_lsp.on_exit が無い。プローブは起動の証明ではないので、落ちたことを検出する経路が要る")
end
local stub_client = { root_dir = fb_root, _is_stopping = false,
  -- 🚨 実物の is_stopped() は on_exit の時点で **クラッシュでも true** (rpc.is_closing() を
  --    見るため。実測 2026-09-09)。ここを true 固定にしておかないと、「_is_stopping の代わりに
  --    is_stopped() を使う」変異が「メソッドが無い」エラーで落ち、判定の誤りを検出したことに
  --    ならない (nil 呼び出しの赤とすり替わる)。
  is_stopped = function() return true end }
vim.lsp.get_client_by_id = function(id) return id == 7 and stub_client or nil end
-- on_exit は fast event context で呼ばれる。倒す処理は nvim の API を呼ぶので、予約の中で走らなければならない。
-- 予約はここに溜め、回す前には何も起きていないことを見る (その場で呼ぶ差し替えでは、予約を外した実装が通る)
local exit_scheduled = {}
vim.schedule = function(fn) table.insert(exit_scheduled, fn) end
local function run_exit_scheduled()
  local queued = exit_scheduled
  exit_scheduled = {}
  for _, fn in ipairs(queued) do fn() end
end
local notified = 0
vim.notify = function() notified = notified + 1 end
local doautoall, doautoall_arg = 0, nil
-- 引数まで見る。"nvim.lsp.enable FileType" の **group 指定そのもの**が契約で、落とすと
-- 全 FileType autocmd を全バッファで焚くことになる (回数だけ数えると変異が緑で通る)
vim.cmd = setmetatable({ doautoall = function(a) doautoall = doautoall + 1; doautoall_arg = a end }, {})
-- 意図した停止 (:LspStop / :RubyLspReset) では倒さない。ruby-lsp はこの経路でも
-- exit=1 signal=0 を返すので、signal しか見ていないとここが緑にならない
stub_client._is_stopping = true
ruby_cfg.on_exit(1, 0, 7)
run_exit_scheduled()
if lsp.ruby_server_cache[fb_root] ~= "ruby_lsp" or notified ~= 0 or doautoall ~= 0 then
  vim.lsp.get_client_by_id = orig.get_client_by_id; vim.schedule = orig.schedule
  vim.notify = orig.notify; vim.cmd = orig.cmd
  fail_restoring(("意図した停止 (_is_stopping=true) で倒している: cache=%s notify=%d doautoall=%d。:RubyLspReset が自分で root を solargraph に固定してしまう"):format(
    vim.inspect(lsp.ruby_server_cache[fb_root]), notified, doautoall))
end
stub_client._is_stopping = false
ruby_cfg.on_exit(78, 0, 7)
local in_fast = { cache = lsp.ruby_server_cache[fb_root], notified = notified, doautoall = doautoall }
run_exit_scheduled()
vim.lsp.get_client_by_id = orig.get_client_by_id
vim.schedule = orig.schedule
vim.notify = orig.notify
vim.cmd = orig.cmd
if in_fast.cache ~= "ruby_lsp" or in_fast.notified ~= 0 or in_fast.doautoall ~= 0 then
  fail_restoring(("on_exit が、予約した処理を回す前に倒している (cache=%s notify=%d doautoall=%d)。on_exit は fast event context で呼ばれ、そこから nvim の API を呼ぶと error になる"):format(
    vim.inspect(in_fast.cache), in_fast.notified, in_fast.doautoall))
end
if lsp.ruby_server_cache[fb_root] ~= "solargraph" then
  fail_restoring(("on_exit 後のキャッシュが %s。client.root_dir を鍵に solargraph へ倒すこと"):format(
    vim.inspect(lsp.ruby_server_cache[fb_root])))
end
if notified ~= 1 or doautoall ~= 1 then
  fail_restoring(("on_exit の既定の副作用が notify=%d doautoall=%d。通知と再 attach を 1 回ずつ"):format(notified, doautoall))
end
local doautoall_target = "nvim.lsp.enable FileType"
if type(doautoall_arg) ~= "string" or doautoall_arg:sub(-#doautoall_target) ~= doautoall_target then
  fail_restoring(("doautoall の引数が %s。group と event が %q であること (group を落とすと全 FileType autocmd を全バッファで焚く)"):format(
    vim.inspect(doautoall_arg), doautoall_target))
end

-- 10. :RubyLspInfo の内訳は判定関数そのものを呼び、状態を書き換えない
lsp.ruby_server_cache = {}
local info_probes = 0
lsp.ruby_lsp_probe = function(_, cb) info_probes = info_probes + 1; cb(true) end
vim.fs.root = function(_, markers)
  -- Gemfile 先頭でも .git 単独でも同じ dir = repo root そのもの
  return markers and "/tmp/p-both" or "/tmp/p-both"
end
local info_buf = vim.api.nvim_create_buf(false, true)
local lines = table.concat(lsp.ruby_info_lines(info_buf), "\n")
if info_probes ~= 0 then
  fail_restoring("RubyLspInfo がプローブを走らせた。報告が観測対象を書き換えている")
end
if not lines:find("未判定", 1, true) then
  fail_restoring(("未判定の root で %q。「未判定」と出すこと"):format(lines))
end
resolve_now("/tmp/p-both") -- ここで初めて判定させる
lines = table.concat(lsp.ruby_info_lines(info_buf), "\n")
if not lines:find("ruby_lsp", 1, true) or not lines:find("/tmp/p-both", 1, true) then
  fail_restoring(("内訳に選択と root が出ていない: %q"):format(lines))
end
if not lines:find("起動できた", 1, true) then
  fail_restoring(("内訳に理由が出ていない: %q (判定関数から導出すること)"):format(lines))
end
-- 判定が solargraph に倒れたら理由もそちらになる (表示が判定と別実装なら、ここでズレる)
lsp.ruby_server_cache = { ["/tmp/p-both"] = "solargraph" }
lines = table.concat(lsp.ruby_info_lines(info_buf), "\n")
if not lines:find("solargraph", 1, true) or lines:find("起動できた", 1, true) then
  fail_restoring(("倒した後の内訳が古い: %q"):format(lines))
end
-- solargraph に決まった理由は Gemfile の有無で分ける (逆に出すと、gem を入れる案内と Gemfile を置く案内が入れ替わる)
local info_has_gemfile = lsp.has_gemfile
for _, c in ipairs({
  { gemfile = true, want = "起動できなかった", other = "Gemfile が無い" },
  { gemfile = false, want = "Gemfile が無い", other = "起動できなかった" },
}) do
  lsp.has_gemfile = function() return c.gemfile end
  lines = table.concat(lsp.ruby_info_lines(info_buf), "\n")
  if not lines:find(c.want, 1, true) or lines:find(c.other, 1, true) then
    fail_restoring(("solargraph に決まった root (Gemfile %s) の内訳の理由が違う: %q"):format(c.gemfile and "あり" or "なし", lines))
  end
end
lsp.has_gemfile = info_has_gemfile
vim.fs.root = orig.root

-- 10b. :RubyLspReset は「止めてから」選び直す (can_start は root_dir を見ないので、
--      止めずに選び直すと solargraph が残ったまま ruby_lsp が起動して二重 attach になる)
-- この節の差し替えた enable は root_dir を引き直さないので、ruby_reset は自分で引き直そうとする。引き直しは 12 / 15 で見る
local function no_reattach() end
lsp.ruby_server_cache = { ["/tmp/p-both"] = "ruby_lsp" }
local calls, alive, alive2 = {}, 2, 2
local reset_ok = lsp.ruby_reset({
  enable = function(names, on)
    table.insert(calls, { names = names, on = on })
    -- 停止すると on_exit が走る。倒す判定が外れた場合にここで solargraph が書き戻される
    -- (実際に起きた: ruby-lsp は client:stop() でも exit=1 signal=0 を返す)。
    -- キャッシュを捨てるのが停止より**前**だと、この書き戻しが生き残って root が固定される。
    if on == false then alive = 0; lsp.ruby_server_cache["/tmp/p-both"] = "solargraph" end
  end,
  wait = function(_, cond) return cond() end,
  running = function() return alive end,
  reattach = no_reattach,
})
if next(lsp.ruby_server_cache) ~= nil then
  fail_restoring("ruby_reset がキャッシュを捨てていない")
end
if #calls ~= 2 or calls[1].on ~= false or calls[2].on ~= true then
  fail_restoring(("ruby_reset の enable 呼び出しが %s。false (停止) → true (選び直し) の順であること"):format(vim.inspect(calls)))
end
for _, call in ipairs(calls) do
  if not vim.tbl_contains(call.names, "ruby_lsp") or not vim.tbl_contains(call.names, "solargraph") then
    fail_restoring(("ruby_reset が %s を対象にしている。両方止めないと二重 attach が残る"):format(vim.inspect(call.names)))
  end
end
if reset_ok ~= true then
  fail_restoring("ruby_reset が停止を確認できていない (running が 0 になったのに false)")
end
-- 待機の述語そのものを pin する。上の 2 ケースは cond() の戻り値に依存しないので、
-- `running() == 0` を true に置き換える変異が緑で通ってしまう (= 「消えるまで待つ」が無検査)。
local probed = {}
lsp.ruby_reset({
  enable = function() end,
  wait = function(ms, cond, interval)
    probed.ms, probed.interval = ms, interval
    probed.first = cond()            -- まだ 2 本生きている → false であること
    alive2 = 0
    probed.second = cond()           -- 消えた → true であること
    return probed.second
  end,
  running = function() return alive2 end,
  reattach = no_reattach,
})
if probed.first ~= false or probed.second ~= true then
  fail_restoring(("ruby_reset の待機条件が running()==0 を見ていない (生存中=%s / 消滅後=%s)"):format(
    tostring(probed.first), tostring(probed.second)))
end
if type(probed.ms) ~= "number" or probed.ms <= 0 then
  fail_restoring(("ruby_reset の待機に上限が無い (%s)。無制限に待つと :RubyLspReset が固まる"):format(vim.inspect(probed.ms)))
end
-- running を渡さないときに数える式 (ruby_lsp と solargraph の両方) は、上の注入では一度も走らない。
-- 片方のクライアントだけが残っている状態を作り、どちらが残っていても待ちの条件が偽であることを見る
-- (クライアントが 1 本も無い headless のままでは、片方の名前を数え忘れた実装も 0 本になって通る)
for _, left in ipairs({ "ruby_lsp", "solargraph" }) do
  vim.lsp.get_clients = function(filter) return (filter and filter.name == left) and { {} } or {} end
  local still_waiting
  local counted, count_err = pcall(lsp.ruby_reset, {
    enable = function() end,
    wait = function(_, cond) still_waiting = not cond(); return false end,
    reattach = no_reattach,
  })
  if not counted or still_waiting ~= true then
    fail_restoring(("%s のクライアントが 1 本残っているのに、ruby_reset が止まったとみなした (error=%s)。両方のサーバが消えるまで待つこと"):format(
      left, counted and "なし" or tostring(count_err)))
  end
end
vim.lsp.get_clients = orig.get_clients
-- 止まらなかったら false を返す (呼び出し側が「開き直して」と案内するため)
if lsp.ruby_reset({ enable = function() end, wait = function(_, cond) cond() return false end,
                    running = function() return 1 end, reattach = no_reattach }) ~= false then
  fail_restoring("クライアントが止まらないのに ruby_reset が true を返した")
end

restore()

-- 5. mason には渡さない / enable 対象には残る
-- キーの有無を先に見る (後ろに置くと ~= false 側が先に発火して、この行は永久に実行されない)
if lsp.server_packages.ruby_lsp == nil then
  fail("server_packages から ruby_lsp のキーが消えている。enable_available が見るのはキーなので attach しなくなる")
end
if lsp.server_packages.ruby_lsp ~= false then
  fail(("server_packages.ruby_lsp = %s。mason 管理外を表す false であること (mason 版は ABI がズレる)"):format(
    tostring(lsp.server_packages.ruby_lsp)))
end
local mason = lsp.mason_packages()
-- 期待集合はテーブルから導出する (定数で焼くと、2 つ目の mason 管理外サーバを足したときに
-- フィルタが正しいのにテストが落ち、次の人が定数を +1 する方へ誘導される)
local want_pkgs = {}
for _, pkg in pairs(lsp.server_packages) do
  if pkg then table.insert(want_pkgs, pkg) end
end
table.sort(want_pkgs)
if not vim.deep_equal(mason, want_pkgs) then
  fail(("mason_packages() = %s, want %s (false のサーバだけを落とし、昇順で返すこと)"):format(
    vim.inspect(mason), vim.inspect(want_pkgs)))
end
for _, pkg in ipairs(mason) do
  if pkg == "ruby-lsp" then
    fail("mason_packages() に ruby-lsp が入っている。mason の ruby で走ると索引が壊れる (issues/332)")
  end
  if type(pkg) ~= "string" then
    fail(("mason_packages() に文字列でない要素がある: %s"):format(vim.inspect(pkg)))
  end
end
if not vim.tbl_contains(mason, "solargraph") then
  fail("mason_packages() に solargraph が無い。フィルタが落としすぎている")
end

-- --- 「起動しうるか」の述語を 1 か所へ寄せた ------------------------------------
--
-- 🚨 判定が _nviminit.lua にだけ在り、lsp.lua が vim.lsp.is_enabled を「起動しうるか」の
-- proxy として読む形にしない。proxy が成り立つのは **cmd が table のサーバに限る**ので、
-- フォールバック先を関数 cmd のサーバへ変えた日に通知が黙って嘘に戻る形だった。
local binary_cases = {
  -- { 名前, cmd, executable の戻り, 期待 }
  { "table cmd + 実在", { "solargraph" }, 1, true },
  { "table cmd + 不在", { "solargraph" }, 0, false },
  { "関数 cmd は判定できないので true", function() end, 0, true },
  { "config が無いサーバも true", nil, 0, true },
}
for _, c in ipairs(binary_cases) do
  local name, cmd, exe, want = c[1], c[2], c[3], c[4]
  local got = lsp.server_binary_available("solargraph", {
    lsp_config = cmd ~= nil and { solargraph = { cmd = cmd } } or {},
    executable = function() return exe end,
  })
  if got ~= want then
    fail(("server_binary_available: %s → %s (want %s)"):format(name, tostring(got), tostring(want)))
  end
end

-- 🚨 **_nviminit.lua が同じ述語を呼んでいること**を静的に固定する。
-- seam が無い (enable_available は lazy.nvim の config 内のローカル関数で、外から呼べない) ので
-- ここだけはソースを読む。**行頭に固定**するのが要点 — 部分一致だとコメントアウトを素通しする。
local init_path = vim.env.DOTFILES_INIT or (vim.env.HOME .. "/dotfiles/_nviminit.lua")
local init_src = table.concat(vim.fn.readfile(init_path), "\n")
if not init_src:find("\n%s*if lsp%.server_binary_available%(name%) then") then
  fail(("%s の enable_available が lsp.server_binary_available を呼んでいない " ..
    "(判定が 2 実装に戻ると、片方だけ変わって通知が黙って嘘になる)"):format(init_path))
end

-- 🚨 **and で取っていること**。is_enabled だけを見る形へ戻すと、バイナリ不在でも
-- 「solargraph に切り替えます」と言う (= 嘘の説明つきで Ruby の LSP が消える)。
local notices = {}
lsp.ruby_server_cache["/tmp/p341"] = "ruby_lsp"
lsp.ruby_lsp_failed("/tmp/p341", 78, 0, {
  notify = function(msg) table.insert(notices, msg) end,
  reattach = function() end,
  solargraph_enabled = function() return true end,   -- enable はされている
  executable = function() return 0 end,              -- が、バイナリは不在
  lsp_config = { solargraph = { cmd = { "solargraph" } } },
}, false)
if #notices ~= 1 then
  fail(("通知が %d 件 (want 1)"):format(#notices))
elseif not notices[1]:find("solargraph も使えません", 1, true) then
  fail(("enable 済みでもバイナリ不在なら「使えません」と言うこと。実際: %s"):format(notices[1]))
end
lsp.ruby_server_cache["/tmp/p341"] = nil

-- 14. 本物の流れを通す: ファイルを開く → nvim が root_dir を呼ぶ → プローブ (本物のプロセス) → on_dir → nvim が
--     サーバを起こす。ほかの節は root_dir を直接呼ぶので、「結果が出てから on_dir を呼んでも nvim はサーバを
--     起こす」ことと、設定から root_dir までの配線は、ここでしか見ていない。ruby-lsp は名前だけ同じ script、
--     サーバの起動は記録するだけにする (本物のサーバを起こさない)。
--     🚨 この節は最後に置く。ファイルを開くと設定が LSP を有効にするので、後ろに節があると、そこで作った
--        バッファに本物のサーバが起きる。
local flow_tmp = vim.fn.tempname()
vim.fn.mkdir(flow_tmp .. "/bin", "p")
flow_tmp = vim.uv.fs_realpath(flow_tmp) or flow_tmp
-- nvim は cmd が実行できないサーバの root_dir を呼ばない。solargraph の無い環境 (CI) でも両方のサーバが
-- 候補になるよう、名前だけの solargraph を PATH に置く (起動は記録するだけなので、走らない)
vim.fn.writefile({ "#!/bin/sh", "exit 1" }, flow_tmp .. "/bin/solargraph")
vim.uv.fs_chmod(flow_tmp .. "/bin/solargraph", 493) -- 0755
local flow_path = vim.env.PATH
vim.env.PATH = flow_tmp .. "/bin:" .. (flow_path or "")
local flow_started, flow_bufs = {}, {}
local flow_lsp_start = vim.lsp.start
vim.lsp.start = function(cfg, opts)
  table.insert(flow_started, { name = cfg and cfg.name, root = cfg and cfg.root_dir, buf = opts and opts.bufnr })
end
local function flow_cleanup()
  for _, b in ipairs(flow_bufs) do pcall(vim.api.nvim_buf_delete, b, { force = true }) end
  vim.lsp.start = flow_lsp_start
  vim.env.PATH = flow_path
  vim.fn.delete(flow_tmp, "rf")
  restore()
end
local function fail_flow(msg)
  flow_cleanup()
  fail(msg)
end
local function flow_ruby_starts()
  return vim.tbl_filter(function(s) return s.name == "ruby_lsp" or s.name == "solargraph" end, flow_started)
end
local flow_cases = {
  { dir = "runnable", script = { "#!/bin/sh", "echo 0.0.0-fake" }, want = "ruby_lsp", why = "ruby-lsp が起動できる project" },
  { dir = "missing", script = { "#!/bin/sh", "exit 127" }, want = "solargraph", why = "ruby-lsp が起動できない project" },
}
-- PATH には、cwd の bin/ruby-lsp へ回す script を置く。プローブは root を cwd にして走るので、root ごとの script が
-- 結果を決める (選び直しの後は、2 つの root のプローブが続けて走る)
vim.fn.writefile({ "#!/bin/sh", 'exec ./bin/ruby-lsp "$@"' }, flow_tmp .. "/bin/ruby-lsp")
vim.uv.fs_chmod(flow_tmp .. "/bin/ruby-lsp", 493) -- 0755
lsp.ruby_env = function() return { RBENV_VERSION = "", PATH = flow_tmp .. "/bin:/usr/bin:/bin" } end
local flow_probe_results = 0
lsp.ruby_lsp_probe = function(dir, cb)
  probe_holding_cutoff(dir, function(runnable)
    flow_probe_results = flow_probe_results + 1
    cb(runnable)
  end)
end
lsp.ruby_server_cache = {}
for _, c in ipairs(flow_cases) do
  local root = flow_tmp .. "/" .. c.dir
  for _, d in ipairs({ "/.git", "/bin", "/app" }) do vim.fn.mkdir(root .. d, "p") end
  vim.fn.writefile({ "" }, root .. "/Gemfile")
  vim.fn.writefile({ "class X; end" }, root .. "/app/x.rb")
  vim.fn.writefile(c.script, root .. "/bin/ruby-lsp")
  vim.uv.fs_chmod(root .. "/bin/ruby-lsp", 493) -- 0755
  flow_started, flow_probe_results = {}, 0
  local open_waits = lsp_waits(function() vim.cmd.edit(vim.fn.fnameescape(root .. "/app/x.rb")) end)
  local opened = vim.api.nvim_get_current_buf()
  table.insert(flow_bufs, opened)
  if flow_probe_results ~= 0 then
    fail_flow(("%s: ファイルを開く呼び出しの中でプローブの結果が届いた。プロセスの終了を待っている"):format(c.why))
  end
  if open_waits ~= 0 then
    fail_flow(("%s: ファイルを開く呼び出しの中で、lsp.lua が vim.wait を %d 回呼んだ。開く流れの中で待っている"):format(c.why, open_waits))
  end
  if not (vim.lsp.is_enabled("ruby_lsp") and vim.lsp.is_enabled("solargraph")) then
    fail_flow(("ファイルを開いても、設定が Ruby のサーバを有効にしていない (ruby_lsp=%s solargraph=%s)"):format(
      tostring(vim.lsp.is_enabled("ruby_lsp")), tostring(vim.lsp.is_enabled("solargraph"))))
  end
  vim.wait(10000, function() return #flow_ruby_starts() > 0 end, 10)
  if not vim.deep_equal(flow_ruby_starts(), { { name = c.want, root = root, buf = opened } }) then
    fail_flow(("%s: Ruby のファイルを開いた後に nvim が起こした Ruby のサーバが %s。%s だけを root=%q・バッファ %d で 1 回起こすこと"):format(
      c.why, vim.inspect(flow_ruby_starts()), c.want, root, opened))
  end
end
-- 15. 本物の vim.lsp.enable とつないだ選び直し。開いている 2 つのバッファで、担当のサーバがそれぞれ 1 回起きる。
--     この検査は VimEnter より前に走る (起動の引数の +lua)。そのまま呼ぶと nvim が引き直さない場面になり、
--     FileType の autocmd の中から呼ぶと nvim が引き直す場面になる
local flow_want_after_reset = {}
for i, c in ipairs(flow_cases) do
  flow_want_after_reset[i] = { name = c.want, root = flow_tmp .. "/" .. c.dir, buf = flow_bufs[i] }
end
-- 選び直しで走ったプローブの結果が全部届き、その結果で予約された起動が全部走ってから、起きた Ruby のサーバを返す
local function flow_starts_after(reset)
  flow_started, flow_probe_results = {}, 0
  reset()
  vim.wait(10000, function() return flow_probe_results >= #flow_cases end, 10)
  local flushed = false
  vim.schedule(function() flushed = true end)
  vim.wait(10000, function() return flushed end, 10)
  local got = flow_ruby_starts()
  table.sort(got, function(x, y) return x.buf < y.buf end)
  return got
end
if vim.v.vim_did_enter ~= 0 or vim.fn.did_filetype() ~= 0 then
  fail_flow(("前提が崩れている: この検査が、nvim が既存のバッファを引き直す場面で走っている (vim_did_enter=%d did_filetype=%d)"):format(
    vim.v.vim_did_enter, vim.fn.did_filetype()))
end
-- 引き直しは、開いているほかのバッファの modeline を処理し直さない。壊れた modeline のバッファを 1 つ開いておく
-- (処理し直すと E518 が ruby_reset の外へ抜ける)。nvim 自身の引き直しは処理し直すので、次の場面の前に閉じる
local flow_modeline_buf = vim.api.nvim_create_buf(false, true)
table.insert(flow_bufs, flow_modeline_buf)
vim.api.nvim_buf_set_lines(flow_modeline_buf, 0, -1, false, { "# vim: nosuchoption=1" })
vim.bo[flow_modeline_buf].modeline = true
local flow_gone, flow_reset_ok, flow_reset_err
local flow_after_reset = flow_starts_after(function()
  flow_reset_ok, flow_reset_err = pcall(function() flow_gone = lsp.ruby_reset() end)
end)
vim.api.nvim_buf_delete(flow_modeline_buf, { force = true })
if not flow_reset_ok then
  fail_flow(("壊れた modeline のバッファが開いているときの選び直しが error を投げた: %s (引き直しが、開いているバッファの modeline を処理し直している)"):format(
    tostring(flow_reset_err)))
end
if flow_gone ~= true then
  fail_flow("前提が崩れている: クライアントが 1 本も無いのに、ruby_reset が止まるのを待ち切れなかった")
end
if not vim.deep_equal(flow_after_reset, flow_want_after_reset) then
  fail_flow(("VimEnter より前 (nvim が既存のバッファを引き直さない場面) の選び直しの後に起きた Ruby のサーバが %s, want %s (開いているバッファごとに、担当のサーバを 1 回起こす)"):format(
    vim.inspect(flow_after_reset), vim.inspect(flow_want_after_reset)))
end
local flow_chain_buf, flow_in_filetype = vim.api.nvim_create_buf(false, true), nil
table.insert(flow_bufs, flow_chain_buf)
vim.api.nvim_create_autocmd("FileType", { pattern = "dotfiles-reset-check", once = true, callback = function()
  flow_in_filetype = vim.fn.did_filetype()
  lsp.ruby_reset()
end })
-- Ruby でないバッファの FileType を起こす (Ruby のバッファで起こすと、その FileType 自身が root_dir を 1 回引く)
local flow_in_chain = flow_starts_after(function() vim.bo[flow_chain_buf].filetype = "dotfiles-reset-check" end)
if flow_in_filetype ~= 1 then
  fail_flow(("前提が崩れている: FileType の autocmd の中で選び直していない (did_filetype=%s)"):format(tostring(flow_in_filetype)))
end
if not vim.deep_equal(flow_in_chain, flow_want_after_reset) then
  fail_flow(("FileType の autocmd の中 (nvim が既存のバッファを引き直す場面) の選び直しの後に起きた Ruby のサーバが %s, want %s (nvim の引き直しに重ねて引き直すと、同じバッファで 2 回起きる)"):format(
    vim.inspect(flow_in_chain), vim.inspect(flow_want_after_reset)))
end
-- :RubyLspReset は選び直しの本体 (M.ruby_reset) を呼ぶ。コマンドは本物の設定が作ったもの (上でファイルを開いたので、もう在る)
local reset_calls, flow_reset, flow_notify = 0, lsp.ruby_reset, vim.notify
lsp.ruby_reset = function()
  reset_calls = reset_calls + 1
  return true
end
vim.notify = function() end
local reset_ran, reset_err = pcall(vim.cmd, "RubyLspReset")
lsp.ruby_reset, vim.notify = flow_reset, flow_notify
if not reset_ran or reset_calls ~= 1 then
  fail_flow((":RubyLspReset を打ったときの M.ruby_reset の呼び出しが %d 回 (error=%s)。コマンドが選び直しの本体を 1 回呼ぶこと"):format(
    reset_calls, reset_ran and "なし" or tostring(reset_err)))
end
flow_cleanup()

print(("OK ruby lsp server select: %d root で排他を確認 (Gemfile × 起動可否の 4 象限 / 起動判定 %d ケース + 本物のプロセス / プローブの cmd・cwd・env・キャッシュ / 結果を待つ間のバッファ・停止・倒し・reset・別の root / 実 fs の root ゲート %d ケース / mason %d 件から ruby-lsp を除外 / env %d ケース + 実サーバ cmd の env・cwd / 異常終了の判定 %d ケース + 倒す副作用と on_exit 配線 / :RubyLspInfo の内訳と :RubyLspReset の停止順・コマンドの配線 / ファイルを開いてからサーバが起きるまでの通し %d ケース)"):format(
  checked, #system_cases, #fs_cases, #mason, #env_cases, #reason_cases, #flow_cases))
