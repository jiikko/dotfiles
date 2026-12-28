-- smooth_scroll (dotfiles.smooth_scroll) の headless 検証。test_smooth_scroll.sh から dofile される。検証項目:
--   1. 本物の設定で、<C-u> と <C-d> に割り当たっている
--   2. 単発の <C-u>/<C-d> は、途中の位置を描きながら動く。押しっぱなし (短い間隔の 2 回目) は描かない
--   3. 次のキーは、動き終わった位置に掛かる (続けて届いたとき・アニメの途中で届いたとき・マクロ)。
--      行き先は、どの経路でも素の <C-u>/<C-d> と同じ (折り返した行・閉じた fold でも)
--   4. 選択したまま動く・回数を付けた <C-d>・端で動けない <C-d> の入ったマクロも、素と同じ
--   5. いつ <C-c> が届いても、行き先と 'scroll' は変わらず、一緒に届いたキーは素と同じように捨てる。
--      <C-c> でないエラーは、動き終わってから呼び出し元へ渡す
--   6. アニメの途中に別の処理が窓を切り替えた・閉じた・カーソルを動かしたとき、それを上書きしない
local here = vim.fn.fnamemodify(debug.getinfo(1, "S").source:sub(2), ":p:h")
local nvim = dofile(here .. "/lib/child_nvim.lua")
local fail = nvim.fail

-- 1. この nvim (本物の設定を読んでいる) で見る
for _, mode in ipairs({ "n", "x" }) do
  for _, key in ipairs({ "<C-u>", "<C-d>" }) do
    local callback = vim.fn.maparg(key, mode, false, true).callback
    if not callback or not debug.getinfo(callback, "S").source:find("dotfiles/smooth_scroll.lua", 1, true) then
      fail(("%s の %s が smooth_scroll に割り当たっていない"):format(mode, key))
    end
  end
end

-- 2 から先は、smooth_scroll だけを読み込んだ子の nvim に、本物のキーを送って見る (feedkeys の x の中では、次のキーが常に
-- あることになり、アニメをしない)
local function open(name, text, setup)
  nvim.label = name
  nvim.start({
    "-u", "NONE", "--cmd", "set runtimepath^=" .. vim.fs.normalize(here .. "/../../nvim") .. " lines=30 columns=60 scrolloff=5",
  })
  nvim.lua([[
    local text, setup = ...
    vim.api.nvim_buf_set_lines(0, 0, -1, false, text)
    vim.cmd(setup)
    vim.cmd("normal! 100Gzz")
    Win, Start, Goal = vim.api.nvim_get_current_win(), vim.fn.winsaveview(), {}
    function Where(win)
      return ("行 %d (先頭 %d)"):format(vim.fn.line(".", win or Win), vim.fn.line("w0", win or Win))
    end
    for _, key in ipairs({ "<C-d>", "<C-u>" }) do
      vim.cmd("normal! " .. vim.keycode(key))
      Goal[key] = { line = vim.fn.line("."), where = Where() }
      vim.fn.winrestview(Start)
    end

    -- 押した間隔を見分ける時計。実時間で押し分けると、マシンの空き具合で結果が変わる
    local clock = 0
    vim.uv.hrtime = function() return clock * 1e6 end
    local smooth_scroll = require("dotfiles.smooth_scroll")
    smooth_scroll.setup()
    local animate = smooth_scroll.animate
    smooth_scroll.animate = function(...)
      animate(...)
      Animated = true
    end

    -- 途中の位置を描いた回数 (Frames) を数え、最初の 1 回で on_frame を呼ぶ
    local on_frame, ends
    vim.api.nvim_set_decoration_provider(vim.api.nvim_create_namespace("smooth_scroll_check"), {
      on_win = function(_, win, _, row)
        if win ~= Win or not ends or ends[row + 1] then return end
        Frames = Frames + 1
        if Frames == 1 and on_frame then on_frame() end
      end,
    })
    function Ready(key, wait, frame)
      vim.fn.winrestview(Start)
      vim.cmd("delmarks q | redraw")
      clock, Frames, Animated, on_frame = clock + wait, 0, false, frame
      ends = { [Start.topline] = true, [tonumber(Goal[key].where:match("先頭 (%d+)"))] = true }
    end
  ]], text, setup or "")
end

local function close()
  local err = nvim.lua("return vim.v.errmsg")
  if err ~= "" then fail("子の nvim でエラーが出た: " .. err) end
  nvim.stop()
end

local function wait_animated()
  nvim.wait_for("アニメが終わらない", function() return nvim.lua("return Animated") end)
end

local function expect(what, want, got)
  if got ~= want then fail(("%s: %s になった (%s のはず)"):format(what, got, want)) end
end

local lines = {}
for i = 1, 200 do lines[i] = ("line %d"):format(i) end

-- 2
open("短い行", lines)
nvim.lua([[Ready("<C-d>", 1000)]])
nvim.press("<C-d>")
wait_animated()
local frames = nvim.lua("return Frames")
if frames < 3 then fail(("間隔を空けて押したのに、途中の位置を %d 回しか描いていない"):format(frames)) end
nvim.lua([[Ready("<C-d>", 50)]])
nvim.press("<C-d>")
nvim.wait_for("短い間隔の 2 回目が、素の <C-d> と同じ位置へ動かない", function()
  return nvim.lua([[return Where() == Goal["<C-d>"].where]])
end)
expect("短い間隔の 2 回目で、途中の位置を描いた回数", 0, nvim.lua("vim.cmd('redraw') return Frames"))
close()

-- 3. 次のキーとして、カーソルの行に印を付ける mq を打つ
local long, nested = {}, {}
for i = 1, 200 do
  long[i] = ("line %d"):format(i) .. (" word"):rep(i * 7 % 40)
  nested[i] = (i % 6 < 2 and "" or "  ") .. ("line %d"):format(i)
end
local texts = {
  { "短い行", lines },
  { "折り返した行", long },
  { "閉じた fold", nested, "set foldmethod=indent foldlevel=0 shiftwidth=2" },
}
local arrivals = {
  ["続けて届いた mq"] = function(key) nvim.press(key .. "mq") end,
  ["マクロの中の mq"] = function(key)
    nvim.lua([[vim.fn.setreg("x", vim.keycode(... .. "mq"))]], key)
    nvim.press("@x")
  end,
  ["アニメの途中で届いた mq"] = function(key)
    nvim.lua([[Ready(..., 1000, function() vim.api.nvim_input("mq") end)]], key)
    nvim.press(key)
  end,
  ["動き終わってから打った mq"] = function(key)
    nvim.press(key)
    wait_animated()
    nvim.press("mq")
  end,
}
for _, text in ipairs(texts) do
  open(unpack(text))
  for _, key in ipairs({ "<C-d>", "<C-u>" }) do
    for arrival, send in pairs(arrivals) do
      nvim.lua("Ready(..., 1000)", key)
      send(key)
      local what = ("%s の後、%s"):format(key, arrival)
      nvim.wait_for(what .. "の印が付かない", function() return nvim.lua([[return vim.fn.line("'q")]]) > 0 end)
      local goal, mark, where, frames = unpack(nvim.lua([[return { Goal[...], vim.fn.line("'q"), Where(), Frames }]], key))
      expect(what .. "の行", goal.line, mark)
      expect(what .. "の後の位置", goal.where, where)
      if arrival:find("途中") then expect(what .. "までに描いた途中の位置の数", 1, frames) end
    end
  end
  close()
end

-- 4
open("選択したまま", lines)
nvim.lua([[Ready("<C-d>", 1000)]])
nvim.press("V<C-d>")
wait_animated()
nvim.press("<Esc>")
nvim.wait_for("選択が終わらない", function() return nvim.lua([[return vim.fn.line("'>")]]) > 0 end)
expect("選択の範囲", unpack(nvim.lua([[return {
  ("%d〜%d"):format(Start.lnum, Goal["<C-d>"].line), ("%d〜%d"):format(vim.fn.line("'<"), vim.fn.line("'>")),
}]])))
close()

open("回数", lines)
nvim.lua([[Ready("<C-d>", 1000)]])
nvim.press("3<C-d>")
nvim.wait_for("3<C-d> で動かない", function() return nvim.lua("return vim.fn.line('.') ~= Start.lnum") end)
nvim.press("mq")
nvim.wait_for("3<C-d> の後の印が付かない", function() return nvim.lua([[return vim.fn.line("'q")]]) > 0 end)
expect("3<C-d> の後の行", 103, nvim.lua([[return vim.fn.line("'q")]]))
close()

-- 素の <C-d> は、端で動けないと失敗してマクロを止める。止まらないと、続きの dd が端の行を消す
open("端のマクロ", lines)
nvim.lua([[
  vim.fn.setreg("x", vim.keycode("<C-d>dd"))
  Ready("<C-d>", 1000)
  vim.cmd("normal! G")
]])
nvim.press("@x")
nvim.press("mq")
nvim.wait_for("印が付かない", function() return nvim.lua([[return vim.fn.line("'q")]]) > 0 end)
expect("残った行の数", #lines, nvim.lua("return vim.fn.line('$')"))
close()

-- 5. 選択したままのスクロールに、所を変えて <C-c>x を当てる (選択が終わるので、<C-c> が届いたことも分かる)
open("途中の <C-c>", lines)
nvim.lua([[
  Scroll = vim.wo.scroll
  local cmd, getchar = vim.cmd, vim.fn.getchar
  -- 今の呼び出しの中で <C-c> が届く。その呼び出しは、最後まで走ってから例外になる
  function Now()
    Interrupted = true
    vim.api.nvim_input("<C-c>x")
  end
  -- nvim が次に入力を見に行ったときに <C-c> が届く。見に行った呼び出しは、そこで例外になる
  function Later()
    local timer = vim.uv.new_timer()
    timer:start(0, 0, function()
      timer:close()
      Now()
    end)
  end
  function Cut()
    Later()
    getchar(1)
  end
  vim.cmd = setmetatable({}, { __index = cmd, __call = function(_, command)
    if AtMove == Frames and command:find("^normal!") then
      AtMove = nil
      OnMove()
    end
    return cmd(command)
  end })
  vim.fn.getchar = function(expr)
    if AtKey == expr then
      AtKey = nil
      Later()
    end
    return getchar(expr)
  end
  function Edited()
    for i, line in ipairs(vim.api.nvim_buf_get_lines(0, 0, -1, false)) do
      if line ~= "line " .. i then return ("%d 行目が %s"):format(i, line) end
    end
    return "なし"
  end
]])
for where, arm in pairs({
  ["キーを受けた直後"] = "Ready('<C-d>', 1000) AtKey = 1",
  ["待っている間"] = "Ready('<C-d>', 1000, Later)",
  ["描いている間"] = "Ready('<C-d>', 1000, Now)",
  ["途中まで動かす前"] = "Ready('<C-d>', 1000) AtMove, OnMove = 1, Cut",
  ["途中まで動かした後"] = "Ready('<C-d>', 1000) AtMove, OnMove = 1, Now",
  ["最後に動かす前"] = ("Ready('<C-d>', 1000) AtMove, OnMove = %d, Cut"):format(frames),
  ["最後に動かした後"] = ("Ready('<C-d>', 1000) AtMove, OnMove = %d, Now"):format(frames),
  ["待っている間と、渡し直す前"] = "Ready('<C-d>', 1000, Later) AtKey = 0",
}) do
  nvim.lua("Interrupted = false " .. arm)
  nvim.press("V<C-d>")
  nvim.wait_for(where .. "に <C-c> を当てられない", function() return nvim.lua("return Interrupted") end)
  nvim.wait_for(where .. "の <C-c> で選択が終わらない", function()
    return nvim.lua("return vim.api.nvim_get_mode().mode") == "n"
  end)
  expect(where .. "に <C-c>x を押した後の、本文の変更", "なし", nvim.lua("return Edited()"))
  expect(where .. "に <C-c> を押した後の位置", unpack(nvim.lua([[return { Goal["<C-d>"].where, Where() }]])))
  expect(where .. "に <C-c> を押した後の 'scroll'", unpack(nvim.lua("return { Scroll, vim.wo.scroll }")))
  expect(where .. "に <C-c> を押した後のメッセージ", "", nvim.lua("return vim.fn.execute('messages')"))
end
nvim.lua("Ready('<C-d>', 1000)")
nvim.press("V<C-d>")
wait_animated()
nvim.press("mq")
nvim.wait_for("印が付かない", function() return nvim.lua([[return vim.fn.line("'q")]]) > 0 end)
expect("次に押したときの、選択のモード", "V", nvim.lua("return vim.api.nvim_get_mode().mode"))
close()

open("途中のエラー", lines)
nvim.lua([[
  local cmd = vim.cmd
  vim.cmd = setmetatable({}, { __index = cmd, __call = function(_, command)
    if Broken and command:find(Broken) then error("壊れた " .. Broken, 0) end
    return cmd(command)
  end })
  function Raised()
    local _, err = pcall(require("dotfiles.smooth_scroll").animate, "down")
    Broken = nil
    return tostring(err):match("壊れた [%a!]+") or tostring(err)
  end
]])
local raised, goal, where = unpack(nvim.lua([[
  Ready("<C-d>", 1000)
  Broken = "redraw"
  return { Raised(), Goal["<C-d>"].where, Where() }
]]))
expect("呼び出し元に届いたエラー", "壊れた redraw", raised)
expect("エラーの後の位置", goal, where)
-- <C-c> を受け止めた後に別のエラーが出ても、<C-c> は渡す
nvim.press("V")
expect("呼び出し元に届いたエラー", "壊れた normal!", nvim.lua([[
  Ready("<C-d>", 1000, function()
    Broken = "normal!"
    vim.api.nvim_input("<C-c>")
  end)
  return Raised()
]]))
nvim.wait_for("エラーの前に届いた <C-c> で選択が終わらない", function()
  return nvim.lua("return vim.api.nvim_get_mode().mode") == "n"
end)
close()

-- 6. アニメの途中に、別の処理 (LSP の返事など) が割り込む。Other は、同じ本文の別のバッファを開いた隣の窓
local function interrupted(name, code)
  open(name, lines)
  nvim.lua([[
    vim.cmd("vsplit | enew")
    vim.api.nvim_buf_set_lines(0, 0, -1, false, vim.api.nvim_buf_get_lines(1, 0, -1, false))
    vim.cmd("normal! 150Gzz")
    Other = vim.api.nvim_get_current_win()
    vim.api.nvim_set_current_win(Win)
    local interrupt = load(...)
    Ready("<C-d>", 1000, function() vim.schedule(function() interrupt() Interrupted = true end) end)
    OtherWas = Where(Other)
  ]], code)
  nvim.press("<C-d>")
  wait_animated()
  if not nvim.lua("return Interrupted") then fail("アニメの途中に割り込めていない") end
  expect("隣の窓の位置", unpack(nvim.lua("return { OtherWas, Where(Other) }")))
end
interrupted("隣の窓へ切り替わる", "vim.api.nvim_set_current_win(Other)")
expect("押した窓の位置", unpack(nvim.lua([[return { Goal["<C-d>"].where, Where() }]])))
close()
interrupted("押した窓が閉じる", "vim.api.nvim_win_close(Win, true)")
close()
interrupted("カーソルが動く", "vim.api.nvim_win_set_cursor(Win, { 5, 0 })")
expect("カーソルの行", 5, nvim.lua("return vim.fn.line('.', Win)"))
close()
interrupted("別のバッファが開く", "vim.api.nvim_win_set_buf(Win, vim.api.nvim_create_buf(true, false))")
expect("開いたバッファの行", 1, nvim.lua("return vim.fn.line('.', Win)"))
close()

print(("OK smooth scroll: 途中の位置 %d 回・押しっぱなし・次のキーと行き先 %d 通り・選択・回数・端のマクロ・<C-c>・途中のエラー・割り込み 4 通り"):format(frames, #texts * 2 * vim.tbl_count(arrivals)))
