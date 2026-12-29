-- 子の nvim を起こし、本物のキーを送って外から見る。*_check.lua から dofile して使う。
local M = {}

M.HANG_MS = 30000 -- 待ちの上限。合否の基準ではなく、止まったときにテストを終わらせるためのもの
M.label = nil -- 確かめている場面の名前。失敗の行の先頭に付く

local channel

function M.start(args, env)
  local command = { vim.v.progpath, "--embed", "--headless", "-n", "-i", "NONE" }
  channel = vim.fn.jobstart(vim.list_extend(command, args), { rpc = true, env = env })
end

function M.stop()
  if not channel then return end
  local pid = vim.fn.jobpid(channel)
  vim.fn.jobstop(channel)
  -- 固まった nvim は、終わるように頼んでも終わらない
  if vim.fn.jobwait({ channel }, 2000)[1] == -1 then vim.uv.kill(pid, "sigkill") end
  channel = nil
end

function M.fail(msg)
  M.stop()
  io.stderr:write(("FAIL: %s%s\n"):format(M.label and M.label .. ": " or "", msg))
  os.exit(1)
end

-- condition が真になるまで待つ。上限を過ぎたら false を返す。
-- 🚨 vim.wait に condition を渡さない。condition の中で子に問い合わせると、返事や中の待ちの後始末ですぐ起こされ、間隔が空かない。
-- vim.wait は 1 ms 未満で起こされ続けると残り時間が減らず (nvim 0.11.5)、親の上限も、問い合わせを受ける子の vim.wait も終わらない
-- 上限を見るのは condition から戻った後だけなので、入れ子の待ちは段ごとに上限を数え、子が固まって返事をしないと戻らない
-- (vim.rpcrequest に上限が無い)。子が固まりうる操作の後は、ctrl_e_file_tree_check.lua のように、子からの知らせを条件にする
function M.poll(condition)
  local deadline = vim.uv.hrtime() + M.HANG_MS * 1e6
  while not condition() do
    if vim.uv.hrtime() > deadline then return false end
    vim.wait(5)
  end
  return true
end

function M.wait_for(what, condition)
  if not M.poll(condition) then M.fail(what) end
end

-- 入力待ちで止まっている nvim は nvim_exec_lua に返事をしない (nvim_get_mode だけは返す) ので、先に確かめる
function M.lua(code, ...)
  M.wait_for("子の nvim が入力待ちで止まったまま", function()
    return not vim.rpcrequest(channel, "nvim_get_mode").blocking
  end)
  return vim.rpcrequest(channel, "nvim_exec_lua", code, { ... })
end

function M.press(keys)
  vim.rpcrequest(channel, "nvim_input", keys)
end

return M
