-- 子の nvim を動かす道具 (lib/child_nvim.lua) の待ちの検証。test_child_nvim.sh から dofile される。
-- 待ちが終わらなくなる退行を見るので、時間では判定せず、条件を見た回数で打ち切る
local here = vim.fn.fnamemodify(debug.getinfo(1, "S").source:sub(2), ":p:h")
local nvim = dofile(here .. "/lib/child_nvim.lua")

local function start(name)
  nvim.label = name
  nvim.start({ "-u", "NONE" })
end

start("条件の中で子に問い合わせる待ちの上限")
local hang_ms, tries = nvim.HANG_MS, 0
nvim.HANG_MS = 200
local met = nvim.poll(function()
  tries = tries + 1
  nvim.lua("return 1")
  return tries == 2000 -- 5 ms おきに見るなら、上限までに 40 回しか見ない
end)
nvim.HANG_MS = hang_ms
if met then nvim.fail("条件が真にならないのに、上限で終わらない") end
nvim.stop()

start("子の vim.wait")
nvim.press(":lua vim.wait(15) Waited = true<CR>")
tries = 0
nvim.wait_for("子の vim.wait が終わらない", function()
  tries = tries + 1
  if tries == 2000 then nvim.fail("問い合わせている間、子の vim.wait が終わらない") end
  return nvim.lua("return Waited == true")
end)
nvim.stop()

print("OK child nvim: 条件の中で問い合わせる待ちの上限・問い合わせている間の子の vim.wait")
