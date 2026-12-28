-- dotfiles.folds の再計算が、打っている途中の字を壊さないことの検証。test_folds_typing.sh から dofile される。
--
-- 子の nvim に本物のキーを送り、再計算の期限はテストが来させる (子の vim.defer_fn を差し替える)。
-- 実時間で待つと、期限がどのキーの間に来るかがマシンの空き具合で変わる。
local repo = vim.fn.fnamemodify(debug.getinfo(1, "S").source:sub(2), ":p:h:h:h")
local HANG_MS = 30000 -- 待ちの上限。合否の基準ではなく、止まったときにテストを終わらせるためのもの

local channel, label

local function fail(msg)
  if channel then vim.fn.jobstop(channel) end
  io.stderr:write(("FAIL: %s: %s\n"):format(label, msg))
  os.exit(1)
end

-- 入力待ちで止まっている nvim は nvim_exec_lua に返事をしない (nvim_get_mode だけは返す) ので、先に確かめる
local function child(code, ...)
  local ready = vim.wait(HANG_MS, function()
    return not vim.rpcrequest(channel, "nvim_get_mode").blocking
  end, 5)
  if not ready then fail("子の nvim が入力待ちで止まったまま") end
  return vim.rpcrequest(channel, "nvim_exec_lua", code, { ... })
end

local function press(keys)
  vim.rpcrequest(channel, "nvim_input", keys)
end

-- 予約されている再計算の期限が来たことにする
local function expire(when)
  local ran = child([[
    local due, ran = Due, 0
    Due = {}
    for _, timer in ipairs(due) do
      if not timer.closed then
        timer.closed = true
        timer.callback()
        ran = ran + 1
      end
    end
    return ran
  ]])
  if ran == 0 then fail(when .. "、再計算が予約されていない") end
end

local function fold_level(buf, line)
  return child([[
    local buf, line = ...
    return vim.api.nvim_win_call(vim.fn.bufwinid(buf), function() return vim.fn.foldlevel(line) end)
  ]], buf, line)
end

-- 足した関数 g の中の行の深さ。計算し直すまでは 0
local function new_fold_level()
  return fold_level(1, 5)
end

-- 打っている人に見えるもの: 行・カーソル・モード
local function screen()
  return child([[
    local cursor = vim.api.nvim_win_get_cursor(0)
    return ("行 [%s] カーソル %d,%d モード %s"):format(
      vim.api.nvim_get_current_line(), cursor[1], cursor[2], vim.fn.keytrans(vim.api.nvim_get_mode().mode))
  ]])
end

local function expect_line(want, when)
  local got = child("return vim.api.nvim_get_current_line()")
  if got ~= want then fail(("%s、行が [%s] になった ([%s] のはず)"):format(when, got, want)) end
end

-- 関数 f を持つバッファを開き、その後ろに関数 g とコメントを打ってノーマルモードに戻った nvim を用意する
local function edited(name)
  label = name
  channel = vim.fn.jobstart({
    vim.v.progpath, "--embed", "--headless", "-n", "-i", "NONE", "-u", "NONE",
    "--cmd", "set runtimepath^=" .. repo .. "/nvim",
  }, { rpc = true })
  child([[
    Due = {}
    vim.defer_fn = function(callback)
      local timer = { callback = callback, closed = false }
      function timer:stop() end
      function timer:close() self.closed = true end
      function timer:is_closing() return self.closed end
      table.insert(Due, timer)
      return timer
    end
    require("dotfiles.folds").setup()
    vim.api.nvim_buf_set_lines(0, 0, -1, false, { "local function f()", "  return 1", "end" })
    vim.bo.filetype = "lua"
    vim.cmd("doautocmd BufWinEnter")
  ]])
  if child("return vim.fn.foldlevel(2)") ~= 1 then fail("開いたファイルの fold が計算されない") end
  press("Golocal function g()<CR>return 2<CR>end<CR>-- abc<Esc>")
  expect_line("-- abc", "用意の途中で")
end

local function done()
  local err = child("return vim.v.errmsg")
  if err ~= "" then fail("子の nvim でエラーが出た: " .. err) end
  vim.fn.jobstop(channel)
  channel = nil
end

edited("ノーマルモード")
if new_fold_level() ~= 0 then fail("計算し直す前から、足した関数に fold がある") end
expire("編集した後")
if new_fold_level() ~= 1 then fail("期限が来ても、足した関数の fold が計算されない") end
done()

-- 打ち始め → 期限が来る → 続きを打つ → ノーマルモードへ戻る → 期限が来る
local cases = {
  { "挿入", "o-- sec", "ond line", "<Esc>", "-- second line" },
  { "挿入 (補完の候補を選んだところ)", "o-- ab<C-n>", "d", "<Esc>", "-- abcd" },
  { "挿入の途中の入力欄", "o-- sec<Cmd>call input('')<CR>", "<CR>ond line", "<Esc>", "-- second line" },
  { "置換", "$Rxy", "z", "<Esc>", "-- abxyz" },
  { "Select", "0wve<C-g>", "xyz", "<Esc>", "-- xyz" },
  { "Select (行)", "V<C-g>", "--xyz", "<Esc>", "--xyz" },
  { "Select (矩形)", "0w<C-v>l<C-g>", "xy", "<Esc>", "-- xyc" },
  { "Select 中の <C-o>", "0wv<C-g><C-o>", "exyz", "<Esc>", "-- xyz" },
  { "Select から打たずに抜ける", "0wve<C-g>", "", "<Esc>", "-- abc" },
  { "別の窓のバッファに打つ", ":new<CR>iab", "cd", "<Esc>", "abcd" },
  { "別の窓のバッファに打ち、<C-c> で抜ける", ":new<CR>iab", "cd", "<C-c>", "abcd" },
}
for _, case in ipairs(cases) do
  local name, enter, rest, leave, want = unpack(case)
  edited(name)
  press(enter)
  local before = screen()
  expire("打っている途中")
  local after = screen()
  if after ~= before then fail(("打っている途中に期限が来たら、%s が %s になった"):format(before, after)) end
  press(rest)
  expect_line(want, "期限が来た後に続きを打ったら")
  press(leave) -- rest と一緒には送れない: <C-c> は、まだ読まれていないキーを捨てる
  expire("ノーマルモードに戻った後")
  if new_fold_level() ~= 1 then fail("ノーマルモードに戻っても、足した関数の fold が計算されない") end
  done()
end

edited("待たせるバッファが 2 つ")
press(":new<CR>:set filetype=lua<CR>ilocal function h()<CR>return 3<CR>end<CR>-- ab<Esc>A")
expire("打っている途中")
press("c<Esc>")
expect_line("-- abc", "期限が来た後に続きを打ったら")
expire("ノーマルモードに戻った後")
if new_fold_level() ~= 1 then fail("先に待たせたバッファの fold が計算されない") end
if fold_level(2, 2) ~= 1 then fail("後から待たせたバッファの fold が計算されない") end
done()

edited("待たせている間に消えたバッファ")
press(":new<CR>iab")
expire("打っている途中")
press("<Cmd>bwipeout! 1<CR><Esc>")
expect_line("ab", "待たせたバッファを消したら")
done()

print(("OK folds typing: ノーマルモード・打っている途中 %d 通り・待たせるバッファが 2 つと、消えたバッファ"):format(#cases))
