-- 挿入モードとコマンド行の <C-e> でファイルツリーが開くことの検証。test_ctrl_e_file_tree.sh から dofile される。
--
-- blink.cmp は、キーを割り当てるときに元の割り当てを覚えて、自分が使わないキーをそこへ渡す。lazy が読み込みのために置く
-- 仮の割り当てを覚えると、lazy が読み込んでから打ち直したキーを blink がまた仮の割り当てへ渡し、nvim が固まる。
-- 固まるのはそのプラグインを読み込む前だけなので、本物の設定で起こした直後の nvim で、モードごとに見る。
-- コマンド行には仮の割り当てが残っている。blink の割り当てが同じ場所 (global) にあり、lazy が仮の割り当てを消すときに一緒に消えるので固まらない。
local here = vim.fn.fnamemodify(debug.getinfo(1, "S").source:sub(2), ":p:h")
local nvim = dofile(here .. "/lib/child_nvim.lua")

local opened
function _G.on_tree_opened() opened = true end

local function open_nvim(mode, enter)
  nvim.label = mode
  opened = false
  nvim.start({
    "--cmd", "lua package.preload['dotfiles.lazy_branch_heal'] = function() return { setup = function() end } end",
    "-u", vim.fs.normalize(here .. "/../../_nviminit.lua"),
  }, {
    DOTFILES_NVIM_DISABLE = "mason-tool-installer.nvim",
    DOTFILES_PLUGIN_LOAD_TRACKER = "0",
    DOTFILES_TS_SKIP_ENSURE = "1",
  })
  nvim.lua([[
    -- 補完の照合は、配布の実行ファイルを取りに行かない方で足りる
    require("lazy.core.config").plugins["blink.cmp"].opts.fuzzy = { implementation = "lua" }
    vim.api.nvim_create_autocmd("FileType", {
      pattern = "NvimTree",
      callback = function() vim.rpcnotify(1, "nvim_exec_lua", "on_tree_opened()", {}) end,
    })
    vim.api.nvim_buf_set_lines(0, 0, -1, false, { "abc" })
    function Is_blink(map) return vim.startswith(map.desc or "", "blink.cmp: ") end
  ]])
  nvim.press(enter)
  nvim.wait_for("blink が <C-e> を割り当てない", function()
    return nvim.lua("return Is_blink(vim.fn.maparg('<C-e>', vim.api.nvim_get_mode().mode, false, true))")
  end)
  if nvim.lua([[return require("lazy.core.config").plugins["nvim-tree.lua"]._.loaded ~= nil]]) then
    nvim.fail("<C-e> を押す前から nvim-tree が読み込まれている。固まる条件を作れていない")
  end
end

local function press_ctrl_e()
  nvim.press("<C-e>")
  nvim.wait_for("<C-e> を押してもファイルツリーが開かない (nvim が固まったか、割り当てが無い)", function() return opened end)
  local text = nvim.lua("return vim.api.nvim_buf_get_lines(1, 0, -1, false)")
  if not vim.deep_equal(text, { "abc" }) then nvim.fail("<C-e> で本文が変わった: " .. vim.inspect(text)) end
  nvim.stop()
end

open_nvim("挿入モード", "i")
-- <C-e> に限らず、blink が受けるキーに lazy の仮の割り当てがあれば、同じように固まる
local keys = nvim.lua([[
  local function lazy_stubs(mode)
    local found = {}
    for _, map in ipairs(vim.api.nvim_get_keymap(mode)) do
      local source = map.callback and debug.getinfo(map.callback, "S").source or ""
      if source:find("lazy/core/handler/keys.lua", 1, true) then found[map.lhs] = true end
    end
    return found
  end
  local stubs, overlaps = lazy_stubs("i"), {}
  for _, map in ipairs(vim.api.nvim_buf_get_keymap(0, "i")) do
    if Is_blink(map) and stubs[map.lhs] then table.insert(overlaps, map.lhs) end
  end
  return { overlaps = overlaps, normal_stubs = vim.tbl_count(lazy_stubs("n")) }
]])
if keys.normal_stubs == 0 then nvim.fail("ノーマルモードにも lazy の仮の割り当てが見つからない。見分け方が外れている") end
if #keys.overlaps > 0 then
  nvim.fail("blink が受けるキーに、lazy の仮の割り当てがある (押すと nvim が固まる): " .. table.concat(keys.overlaps, " "))
end
press_ctrl_e()

open_nvim("コマンド行", ":")
press_ctrl_e()

print("OK <C-e>: 挿入モードとコマンド行でファイルツリーが開く / 挿入モードで blink が受けるキーに lazy の仮の割り当ては無い")
