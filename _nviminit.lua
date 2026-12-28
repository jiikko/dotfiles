-- Bootstrap lazy.nvim
local lazypath = vim.fn.stdpath("data") .. "/lazy/lazy.nvim"
if not (vim.uv or vim.loop).fs_stat(lazypath) then
  local lazyrepo = "https://github.com/folke/lazy.nvim.git"
  local out = vim.fn.system({ "git", "clone", "--filter=blob:none", "--branch=stable", lazyrepo, lazypath })
  if vim.v.shell_error ~= 0 then
    vim.api.nvim_echo({
      { "Failed to clone lazy.nvim:\n", "ErrorMsg" },
      { out, "WarningMsg" },
      { "\nPress any key to exit..." },
    }, true, {})
    vim.fn.getchar()
    os.exit(1)
  end
end
vim.opt.rtp:prepend(lazypath)

-- config_dir (dotfiles repo ルート) は vendor プラグインの dir= 解決にのみ使う。
-- rtp へは載せない: repo ルートに nvim が走査する dir (lua/ftplugin/plugin/colors 等) は
-- 一つも無く登録が不活性だった (rtp の実体は nvim_dir=repo/nvim/ のみ。2026-07-16 に除去)。
local config_dir = vim.fn.fnamemodify(vim.fn.resolve(vim.env.MYVIMRC or ""), ":p:h")
local nvim_dir = config_dir ~= "" and (config_dir .. "/nvim") or ""
if nvim_dir ~= "" and vim.fn.isdirectory(nvim_dir) == 1 then
  vim.opt.rtp:prepend(nvim_dir)
end

-- Make sure to setup `mapleader` and `maplocalleader` before
-- loading lazy.nvim so that mappings are correct.
-- This is also a good place to setup other settings (vim.opt)
vim.g.mapleader = " "
vim.g.maplocalleader = " "

-- ============================================================================
-- [WORKAROUND] truecolor 非対応端末 (macOS 標準 Terminal.app 等) でもハイライトを出す
-- ----------------------------------------------------------------------------
-- 問題: Terminal.app は truecolor (24bit色) 非対応 (256色まで)。本構成の colorscheme
--   gruvbox.nvim は GUI色しか持たない (cterm 色ゼロ) ため、truecolor の無い端末では
--   termguicolors=on でも off でもシンタックスが出ない (on=24bit が化ける / off=256色が無い)。
-- さらに tmux 内では truecolor 対応かの「自動判定」が当てにならない:
--   _tmux.conf が ",tmux*:RGB" で RGB を無条件広告し、COLORTERM は伝わらず、TERM_PROGRAM も
--   "tmux" になる。よって env からの自動検出だけでは非対応端末を見分けられない。
-- 対策: truecolor 非対応と判定したら、cterm(256色)を完備する nvim 同梱 colorscheme
--   "retrobox" (gruvbox 風) へ切り替え、termguicolors=off にして 256色でハイライトを出す。
-- 判定の優先順 (上ほど優先):
--   1. SUPPORT_TRUECOLOR=false/0 — 非対応マシンで ~/.zshenv 等に export する。シェルが
--      export するため tmux 内でも nvim へ確実に届く「唯一信頼できる」信号。
--   2. SUPPORT_TRUECOLOR=true/1  — 強制 truecolor。
--   3. COLORTERM=truecolor/24bit → 対応 / TERM_PROGRAM=Apple_Terminal → 非対応 (best-effort)。
--   4. 不明 → 対応とみなす (gruvbox 維持。新しめの端末を壊さない安全側)。
-- → 非対応マシンでは ~/.zshenv に `export SUPPORT_TRUECOLOR=false` の 1 行が必要。
-- ============================================================================
-- 注: 実際の colorscheme 分岐は下の gruvbox spec の config で行う (truecolor_supported を参照)。
-- ColorScheme autocmd 内での colorscheme 切替は再入ガードで効かないため、適用時に直接分岐する。
local function dotfiles_truecolor_supported()
  local flag = vim.env.SUPPORT_TRUECOLOR
  if flag == "false" or flag == "0" then return false end
  if flag == "true" or flag == "1" then return true end
  if vim.env.COLORTERM == "truecolor" or vim.env.COLORTERM == "24bit" then return true end
  if vim.env.TERM_PROGRAM == "Apple_Terminal" then return false end
  return true
end

require("dotfiles.basic").setup()

-- カーソルホバーした画像 URL を Quick Look でプレビュー (macOS 専用・1 window 契約。
-- なぜインライン表示でないかはモジュール冒頭コメント)
require("dotfiles.image_hover").setup()

-- gruvbox 色の hex↔cterm ペアは palette が唯一の出典 (下の plugin spec 群の closure が参照)。
local pal = require("dotfiles.palette")

-- ============================================================================
-- [SELF-HEAL] vim.loader (luac バイトコードキャッシュ) の stale 自己修復
-- ----------------------------------------------------------------------------
-- プラグイン構成を大きく変えた直後の初回起動で、vim.loader のディスクキャッシュ
-- (~/.cache/nvim/luac) が stale になり、実在するモジュールを "module ... not found" と
-- 誤判定することがある (coc→ネイティブ LSP 移行時に nvim-treesitter.configs で実際に発生)。
-- 対策: require が "not found" で失敗し、かつ当該 .lua が rtp に実在するときだけ、luac を
-- 消して loader をリセットし一度だけ retry する (同一起動で自己修復)。
-- 真に存在しないモジュール・構文エラーは握り潰さずそのまま投げる (誤検出でエラーを隠さない)。
local function require_resilient(mod)
  local ok, m = pcall(require, mod)
  if ok then return m end
  local base = mod:gsub("%.", "/")
  local on_rtp = #vim.api.nvim_get_runtime_file("lua/" .. base .. ".lua", false) > 0
    or #vim.api.nvim_get_runtime_file("lua/" .. base .. "/init.lua", false) > 0
  if type(m) == "string" and m:find("not found", 1, true) and on_rtp then
    vim.fn.delete(vim.fn.stdpath("cache") .. "/luac", "rf")
    if vim.loader and vim.loader.reset then vim.loader.reset() end
    package.loaded[mod] = nil
    vim.schedule(function()
      vim.notify(
        ("stale module cache を検出: %s。~/.cache/nvim/luac を消去して復旧しました。"):format(mod),
        vim.log.levels.WARN
      )
    end)
    return require(mod)
  end
  error(m)
end

-- 整形の入口 (<leader>F / <leader>p / :Format) が呼ぶ本体。同じ引数を 3 箇所に書き写さないためにまとめる。
local function format_buffer()
  require("conform").format({ async = true, lsp_format = "fallback" })
end

-- Setup lazy.nvim
require("lazy").setup({
  { "ellisonleao/gruvbox.nvim",
    priority = 1000,
    config = function()
      if dotfiles_truecolor_supported() then
        vim.cmd("colorscheme gruvbox")
      else
        -- truecolor 非対応端末 (上の WORKAROUND 参照): cterm を完備する retrobox へ差し替える。
        vim.opt.termguicolors = false
        vim.cmd("colorscheme retrobox")
      end
      -- 選択範囲は dark2 (gruvbox 公式の選択地。hl.set = ColorScheme 再適用 + cterm 併記規律)。
      -- 🚨 **明るい地を選ばないこと**。2026-07-16〜2026-09-03 は暖ベージュ Kraft (#D4A27F/180)
      -- だったが、前景色が暗地向けに設計されているため選択すると文字が地に溶けた
      -- (実測: 最悪 1.10:1。String 142 と Type 214 がほぼ不可視)。暗地なら同じ実測で 2.40:1 まで
      -- 戻る (最悪は Comment 102。地の明度を上げるほどここが先に潰れる)。
      -- 分岐の外に置き truecolor (gruvbox) / 256色 (retrobox) の両環境で効かせる。
      -- colorscheme 適用後に呼ぶこと (ColorScheme の全クリアより後に乗せる必要がある)。
      require("dotfiles.hl").set("Visual", { bg = pal.dark2.hex, ctermbg = pal.dark2.cterm })
      -- 🚨 罠: LspReferenceText は nvim 既定で Visual に link しているため、上の Visual 上書きが
      -- LSP 参照ハイライト (lsp.lua の CursorHold → documentHighlight) へ漏れる。Kraft 地 (旧) の上では
      -- keyword (bright_red) が 1.5:1、他の前景も 1.1〜1.4:1 まで落ちて読めない (Go は func に
      -- カーソルを置くと gopls が func + 全 return を返すため面積が大きい)。前景色を殺さない
      -- 暗地で明示定義して link を切る。dark2 相当 + bold + underline の MatchParen (matchup の
      -- 対応ハイライト) とは地色で区別する。
      -- LspReferenceTarget (hover の対象範囲) も別途必要: retrobox は LspReferenceText へ link
      -- するが gruvbox は Visual へ直接 link するため、Text だけ定義しても truecolor 側で漏る。
      -- Read/Write は gruvbox が前景色 (Yellow/OrangeBold) で描く方式を持つので上書きしない
      -- (retrobox 側は LspReferenceText への link で追従する)。検査は
      -- tests/nvim/lsp_reference_hl_check.lua が両分岐で行う。
      local lsp_ref = { bg = pal.dark1.hex, ctermbg = pal.dark1.cterm }
      require("dotfiles.hl").set("LspReferenceText", lsp_ref)
      require("dotfiles.hl").set("LspReferenceTarget", lsp_ref)

      -- 同じ Visual 漏れが SnippetTabstop と LspSignatureActiveParameter にもあった。
      -- 実測 2026-09-03 (nvim 0.11.5): SnippetTabstop は**両 colorscheme 分岐**で `link=Visual`、
      -- LspSignatureActiveParameter は 256色 (retrobox) だけ `link=Visual` で truecolor (gruvbox) は
      -- `link=Search` (reverse)。前者は vim.snippet が**バッファ内**の tabstop に塗るので、
      -- 前景は通常のシンタックス色 = LspReference と同じ条件で 1.10:1 (Type 214) まで落ちる。
      --
      -- 🚨 **2 つで違う方式を採る**。同じ「Visual 漏れ」でも意味が違うため:
      --   SnippetTabstop = 下線 + dark1。地色だけだと LspReference (dark1) と見分けが付かない。
      --     下線を足して「次に <Tab> で飛ぶ先」を示す。
      --     最悪コントラスト 3.16:1 (Comment 102 on dark1)、検査の基準 3.0:1 を超える。
      --     🚨 **MatchParen との区別は弱い**: 256色分岐の MatchParen は bg=239 + bold + **underline**
      --     で、下線を両方が持ち地色差は 237 と 239 (1.37:1) しかない。区別要素は実質 bold だけ
      --     (truecolor 分岐の MatchParen は underline を持たないので、そちらでは下線で区別できる)。
      --     括弧が tabstop になる snippet では重なりうるが、どちらも「今ここ」を示すので実害は薄い
      --   LspSignatureActiveParameter = reverse。**truecolor 側の gruvbox が既に採っている方式**に
      --     256色側を揃える (`link=Search` の実体が reverse)。分岐ごとに違う見え方にしない方が、
      --     後から読む人が驚かない。
      --     🚨 reverse は前景色を「殺さない」のではなく**前景と背景を入れ替える**。float の中では
      --     NormalFloat の地 (237) が文字色に、前景 (187) が地になる。比は保存されるので
      --     コントラストは 7.70:1 で可読。256色の Search は反転後オリーブ地 (ctermfg=100) なので
      --     見分けは付く (実測)
      -- VisualNOS は Visual と同義 (非アクティブウィンドウの選択範囲) なので Visual と同色が正しい。
      require("dotfiles.hl").set("SnippetTabstop", {
        bg = pal.dark1.hex, ctermbg = pal.dark1.cterm, underline = true,
      })
      require("dotfiles.hl").set("LspSignatureActiveParameter", { reverse = true })

      -- blink.cmp のドキュメント窓のカーソル行も `link = Visual` (blink/cmp/highlights.lua)。
      -- 🚨 **全 group を走査して調べる**。名前を 2 つ足しただけでは
      -- 見えていなかった: blink は InsertEnter の lazy なので、headless 起動しただけでは
      -- その 53 group が存在せず、検査の外にいた。検査は blink の highlight を明示的に
      -- 読み込んでから走査する形に直してある (tests/nvim/lsp_reference_hl_check.lua)。
      -- 地色は LspReference と同じ dark1 でよい: doc 窓の中の「今いる行」であって、
      -- 参照ハイライトと同じ画面に同時に出ることは無い (別ウィンドウ)。
      require("dotfiles.hl").set("BlinkCmpDocCursorLine", {
        bg = pal.dark1.hex, ctermbg = pal.dark1.cterm,
      })
    end,
  },
  -- toggle.nvim は repo 内に vendor 済み (vendor/nvim-plugins/toggle.nvim、VENDOR.md 参照)。
  -- GitHub 取得でなくローカルコピーを dir で読む (トグル語彙を自分で保守するため)。
  { dir = config_dir .. "/vendor/nvim-plugins/toggle.nvim", name = "toggle.nvim",
    event = "VeryLazy",
    init = function()
      vim.g.toggle_map = '+'
      vim.g.toggle_words_on = {
        "and", "if", "unless", "elsif", "it", "specify", "describe",
        "true", "yes", "on", "public", "protected", "&&", "ある", "はい", "とき", "なし", "する"
      }
      vim.g.toggle_words_off = {
        "or", "unless", "if", "else", "specify", "it", "context",
        "false", "no", "off", "protected", "private", "||", "ない", "いいえ", "時", "あり", "しない"
      }
      -- 既知の制限 (意図的に現状維持、2026-07-12): "protected" が on/off 両リストに載っており、
      -- toggle_cursor は off 側優先のため protected→private には到達しない (public↔protected の
      -- 往復に収束。private→protected は片道)。実用上この往復で足りるため対応しない。
      -- 3 値サイクルが必要になったら「off=遷移元 / on=遷移先」の 3 ペアへの組み替えで表現可能。
    end,
  },
  -- Terraform: ft 検出は nvim 標準、構文/fold は treesitter (terraform/hcl、下の ensure_installed)、
  -- 補完/診断/hover は terraform-ls (lsp.lua)、保存時整形は conform の terraform_fmt (下の
  -- format_on_save。align も担う)。旧 vim-terraform からの移行経緯は docs/nvim-plugins.md 参照。
  -- Go: 構文/ハイライトは treesitter (go/gomod/gosum、下の ensure_installed)、定義/実装/参照/hover は
  -- native LSP + gopls (lsp.lua)、保存時整形は conform goimports (下の conform、module-aware
  -- -srcdir)、関数ジャンプ ]] [[ とテキストオブジェクト af/if/ac/ic は treesitter-textobjects
  -- (nvim/ftplugin/go.lua で Go 限定 buffer-local)、GoDecls 相当は telescope の
  -- lsp_document/workspace_symbols (同ファイル)。:Go* コマンド群は未使用のため引き継がない
  -- (必要なら go.nvim/nvim-dap-go)。旧 vim-go からの移行経緯は docs/nvim-plugins.md 参照。
  { "andymass/vim-matchup",
    -- event を付けず eager でロードする (意図的): 作者が README で event 遅延ロードを
    -- 非推奨と明言している (起動時ロードは元々最小限で、遅延は不具合時の切り分け対象に
    -- なるだけ)。BufReadPre/BufNewFile 規約 (gitsigns 等) の対象外。
    config = function()
      vim.g.loaded_matchit = 1
      vim.g.matchup_matchparen_stopline = 400
      vim.g.matchup_matchparen_deferred = 1
      vim.g.matchup_matchparen_offscreen = { method = "popup" }
      vim.g.matchup_surround_enabled = 1
    end,
  },
  { "nvim-treesitter/nvim-treesitter",
    -- main (rewrite) 系に載る。上流 master は archive 済み・凍結で「Nvim 0.11 の後方互換用」と
    -- 明言されており、Nvim 0.12 では 0.12 の treesitter API 変更 (iter_matches のキャプチャが
    -- ノード配列になる) と非互換 → injection の directive 評価が
    -- "attempt to call method 'range' (a nil value)" で死ぬ (render-markdown の md 描画で実発生)。
    -- 0.12 へ上げた時点が移行トリガー。
    -- main は完全な別プラグイン扱いで API 互換なし: configs.setup / ensure_installed /
    -- highlight モジュールは存在せず、install() と vim.treesitter.start() を自分で呼ぶ。
    -- branch を変えたら :Lazy update nvim-treesitter + :TSUpdate で parser を再同期すること
    -- (parser の実体は install_dir 側。旧 master の lazy/nvim-treesitter/parser/*.so が残ると
    -- 新 query と食い違うので、branch 切替時は同ディレクトリを消す)。
    -- event は付けず eager のまま (意図的): main README も「This plugin does not support
    -- lazy-loading」と明言しており、BufReadPre/BufNewFile 規約の対象外。dependencies の
    -- textobjects と下の endwise も config 実行時に rtp に載っている必要があり同様。
    branch = "main",
    build = ":TSUpdate",
    -- textobjects も main に揃える (require パスが master 系 `nvim-treesitter.textobjects.*` から
    -- `nvim-treesitter-textobjects.*` へ変わるため、片方だけ動かすと無言で壊れる。
    -- 実 require は nvim/ftplugin/go.lua と tests/nvim/test_ftplugins.sh)。
    dependencies = { { "nvim-treesitter/nvim-treesitter-textobjects", branch = "main" } },
    config = function()
      -- stale luac cache で "nvim-treesitter not found" になっても自己修復する
      local ts = require_resilient("nvim-treesitter")
      ts.setup()

      -- gomod/gosum は go.mod/go.sum のハイライト用 (vim-go 廃止で syntax 供給元を treesitter に
      -- 一本化)。DOTFILES_TS_SKIP_ENSURE=1 は CI 用の抜け穴 (.github/actions/setup-nvim が設定):
      -- parser 不在の環境では install() が毎起動 31 個の非同期 DL+コンパイルジョブを撒き、
      -- headless テストの +qall! が中途 kill する不安定要因になる (2026-07-10 の CI flake 対策)。
      -- CI のテストは parser 非依存に設計されている (go の挙動 assert は parser 不在なら skip)
      -- ため、CI ではインストール自体を止める。人間の fresh install では従来どおり自動導入される。
      if vim.env.DOTFILES_TS_SKIP_ENSURE ~= "1" then
        ts.install({ "diff", "awk", "bash", "c", "cmake", "css", "dockerfile", "elixir", "go", "gomod", "gosum", "graphql", "hcl", "html", "http", "javascript", "json", "lua", "make", "markdown", "markdown_inline", "python", "ruby", "rust", "scala", "scss", "sql", "terraform", "typescript", "vim", "yaml" })
      end

      -- main には highlight モジュールが無く、highlight は Neovim 本体の機能を自分で有効化する
      -- (master の configs.setup{highlight={enable=true}} 相当)。parser 未導入の filetype では
      -- start() が error を投げるだけなので pcall で握る (導入済みの言語だけ色が付く = 旧挙動)。
      vim.api.nvim_create_autocmd("FileType", {
        group = vim.api.nvim_create_augroup("dotfiles_treesitter_start", { clear = true }),
        callback = function() pcall(vim.treesitter.start) end,
      })

      -- textobjects の keymap はここで global に張らず (]] [[ は組み込み section motion を
      -- 上書きするため)、挙動オプションだけ設定する。実際の keymap は
      -- nvim/ftplugin/go.lua が Go 限定 buffer-local で張る (vim-go の scope を踏襲)。
      require_resilient("nvim-treesitter-textobjects").setup({
        -- @function.inner を linewise(V) にする (旧 vim-go inner 関数は linewise で、dif が
        -- body を行ごと消した)。select は keymap を持たない (実 keymap は ftplugin/go.lua) ため
        -- この selection_modes は af/if を張る Go でのみ実質作用する。af(outer) は vim-go 同様
        -- charwise のまま。
        select = { lookahead = true, selection_modes = { ["@function.inner"] = "V" } },
        move = { set_jumps = true },
      })
    end,
  },
  { "RRethy/nvim-treesitter-endwise",
    -- nvim-treesitter 本体の設定側に endwise の項目は無い (master の configs.setup{endwise=...}
    -- モジュール登録は廃止)。endwise 自身が nvim-0.9+ では FileType autocmd で attach する
    -- 実装 (plugin/nvim-treesitter-endwise.lua → init()) になっており、本体には parser の
    -- 供給元として依存しているだけ。
    dependencies = { "nvim-treesitter/nvim-treesitter" }
  },
  { "folke/which-key.nvim",
    event = "VeryLazy",
    keys = {
      -- チートシート: このバッファにだけ張られたキー (go.lua の ]] [[ af if <leader>gd と
      -- LSP attach の gd gD <C-j> <C-k> t 等) を一覧する。言語固有キーは全て buffer-local に
      -- 寄せているので、global を除くだけで「今の言語で使えるキー」になる
      { "<leader>?", function() require("which-key").show({ global = false }) end, desc = "Buffer local keymaps (cheatsheet)" },
      { "<leader>/", function() require("which-key").show() end, desc = "All keymaps" },
    },
    -- popup に出すプレフィックスの見出し (group)。個々のキーの説明は各 keymap の
    -- desc が出典で、ここは「束の意味」だけを与える。ruby/go の ftplugin 由来の
    -- buffer-local マッピング (r/y/b 等) は該当 buffer でだけ popup に現れる
    opts = {
      spec = {
        { "<leader>f", group = "find (telescope)" },
        { "<leader>a", group = "code action / 診断" },
        { "<leader>g", group = "git blame / go 定義" },
        { "<leader>c", group = "code reading (trouble: 呼び出し階層 / LSP 一覧)" },
        { "<leader>n", group = "filer (nvim-tree)" },
        { "<leader>s", group = "split" },
        { "<leader>r", group = "ruby refactor" },
        { "<leader>y", group = "ruby yard" },
      },
    },
  },
  { "nvim-lualine/lualine.nvim",
    dependencies = { "nvim-tree/nvim-web-devicons" },
    config = function()
      -- git root 相対でファイルパスを表示する。vim-fugitive 由来の vim.b.git_dir は使わない:
      -- 本構成に設定主体が無く、常に cwd 相対へフォールバックする dead branch
      -- だった (cwd ≠ git root のとき意図と食い違う)。vim.fs.root で自前解決する。
      local function relative_path_from_git_root()
        local file = vim.api.nvim_buf_get_name(0)
        local root = file ~= "" and vim.fs.root(0, ".git")
        if not root then
          return vim.fn.expand("%")
        end
        return file:gsub("^" .. vim.pesc(root) .. "/", "")
      end

      require("lualine").setup({
        options = {
          theme = "auto",
          section_separators = "",
          component_separators = "",
          icons_enabled = true,
        },
        sections = {
          lualine_a = { "mode" },
          lualine_b = { "diagnostics", "branch" },
          lualine_c = { { relative_path_from_git_root } },
          -- LSP の索引などの進捗 (dotfiles/lsp.lua が LspProgress で保持したもの)。
          -- vim.lsp.status() をここで直接呼ばないこと: ring buffer を pop するので、
          -- lualine が 1 描画で複数回評価すると 2 回目以降が空になる。
          lualine_x = {
            { function() return require("dotfiles.lsp").progress_status() end },
            "encoding", "fileformat", "filetype",
          },
          lualine_y = { "progress" },
          lualine_z = { "location" },
        },
      })
    end,
  },
  -- ============================================================================
  -- LSP スタック (2026-07 に coc.nvim から移行)
  --   mason        : language server / formatter / linter のバイナリ管理
  --   nvim-lspconfig: 各サーバの既定設定 (nvim 0.11 の vim.lsp.config に載る)
  --   blink.cmp    : 補完 (プリビルドバイナリ。cargo 不要 → version="*" 固定)
  --   conform.nvim : 整形 (:Format / <leader>F)   nvim-lint : sh の shellcheck
  -- キー割り当て・診断・on_attach の本体は nvim/lua/dotfiles/lsp.lua。
  --
  -- mason-lspconfig は廃止 (installed 検出のオーバーヘッドの割に vim.lsp.enable() 呼び出し以上の
  -- 価値が無かったため)。enable はここで直接呼び、導入は mason-tool-installer に一本化した
  -- (経緯は docs/nvim-plugins.md 参照)。新サーバは lsp.server_packages への 1 行追加で
  -- enable+導入の両方に効く (mason で入れても自動 enable はされない点がトレードオフ)。
  -- ============================================================================
  { "mason-org/mason.nvim", cmd = "Mason", opts = {} },
  { "neovim/nvim-lspconfig",
    event = { "BufReadPre", "BufNewFile" },
    dependencies = { "saghen/blink.cmp" },
    config = function()
      local lsp = require("dotfiles.lsp")
      -- mason bin を PATH に通す (mason.setup と同じ先頭 prepend)。mason 本体は cmd=Mason の
      -- 遅延ロードで、初回ファイルオープン時点では未ロードのため自前で通す必要がある。
      -- 🚨 パスは lsp.mason_bin() から取る。Ruby のサーバだけはこの 1 エントリを PATH から
      --    外して起動する (lsp.ruby_env)。ここで stdpath から組み直すと、片方を変えたときに
      --    文字列が一致しなくなり、除外が無言で効かなくなる。
      local mason_bin = lsp.mason_bin()
      if not string.find(vim.env.PATH or "", mason_bin, 1, true) then
        vim.env.PATH = mason_bin .. ":" .. (vim.env.PATH or "")
      end
      -- blink の capabilities を先に確定させてから (契約: lsp.setup 内で vim.lsp.config("*"))、
      -- サーバを enable する (lsp/*.lua の既定設定は nvim-lspconfig が rtp 提供)。
      local ok, blink = pcall(require, "blink.cmp")
      lsp.setup(ok and blink.get_lsp_capabilities() or nil)
      -- バイナリが実在するサーバだけ enable する (~4ms)。fresh install ではまだ mason が
      -- 入れていないサーバがあり、無条件 enable だと spawn 失敗の通知が出るうえ、導入完了後も
      -- 再起動まで attach しない。導入完了イベントで再 enable して同一
      -- セッション内でも拾う。
      local function enable_available()
        local ready = {}
        for name in pairs(lsp.server_packages) do
          -- cmd が関数のサーバ (ruby_lsp / ts_ls / eslint / html / cssls / jsonls / yamlls /
          -- tailwindcss) は実在判定できないため無条件に enable に含める。この場合バイナリ不在は
          -- 通知されず :LspLog にだけ残る (ruby_lsp は lsp.lua の root_dir が「git repo の root
          -- かつ ruby-lsp が起動できる」project にだけ on_dir を呼ぶので、gem 未導入の ruby
          -- version では attach 自体が起きない)。
          -- 🚨 判定の実体は lsp.server_binary_available。lsp.lua の
          -- ruby_lsp_failed も同じ述語でフォールバック先を見るので、ここに式を書き直さない
          -- (2 実装になると片方だけ変わり、通知が黙って嘘になる)。
          -- gopls の config.cmd は Mason の絶対パスなので、PATH 先頭の bin/gopls shim では
          -- Neovim の起動可能判定を通らない。
          if lsp.server_binary_available(name) then
            table.insert(ready, name)
          end
        end
        if #ready > 0 then vim.lsp.enable(ready) end
      end
      enable_available()
      vim.api.nvim_create_autocmd("User", {
        pattern = "MasonToolsUpdateCompleted",
        group = vim.api.nvim_create_augroup("dotfiles_lsp_enable_on_install", { clear = true }),
        callback = enable_available,
      })
    end,
  },
  { "WhoIsSethDaniel/mason-tool-installer.nvim",
    event = "VeryLazy",
    dependencies = { "mason-org/mason.nvim" },
    config = function()
      -- formatter / linter に加え、LSP サーバ実体の導入もここに一本化
      -- (mason-lspconfig 廃止に伴い ensure_installed の受け皿がここになった)。
      local lsp = require("dotfiles.lsp")
      require("mason-tool-installer").setup({
        -- goimports は vim-go 廃止に伴う Go 保存時整形 (conform formatters_by_ft.go) の実体。
        -- mason_packages() は mason 管理外のサーバ (ruby_lsp) を落とす。ruby-lsp を mason で
        -- 入れると mason の ruby で走り、project と ABI がズレて索引が壊れる (lsp.lua の 🚨)。
        ensure_installed = vim.list_extend(
          { "prettierd", "shfmt", "shellcheck", "goimports" },
          lsp.mason_packages()
        ),
      })
    end,
  },
  { "saghen/blink.cmp",
    version = "*", -- プリビルドバイナリを使う。main/build=cargo は cargo 非搭載機で起動時に死ぬ
    event = { "InsertEnter", "CmdlineEnter" },
    opts = {
      -- <CR> で確定 (coc#pum#confirm の踏襲)。preset "enter" の実体は
      -- ['<CR>'] = { 'accept', 'fallback' }（blink/cmp/keymap/presets.lua:76）で、
      -- **選択中の候補が無いときだけ** 改行へフォールバックする。
      keymap = { preset = "enter" },
      appearance = { nerd_font_variant = "mono" },
      sources = { default = { "lsp", "path", "snippets", "buffer" } },
      signature = { enabled = true },
      completion = {
        -- 🚨 preselect を切る。blink の既定は `selection = { preselect = true, auto_insert = true }`
        --    (config/completion/list.lua) で、**メニューが開いた瞬間に先頭候補が選択済み**になる。
        --    そのため上の fallback には決して落ちず、`<CR>` が常に accept へ食われる。
        --    Ruby は補完の trigger characters に `:` を含む (solargraph は [".", ":", "@"]) ので、
        --    `key:` と打った直後の Enter が必ず候補確定になり、改行が入らない。
        --    実測 2026-09-08 (pty で打鍵): `def baz<CR>` が候補 `bar` に置換され、改行も入らなかった。
        --    preselect=false なら「明示的に選んだときだけ確定、それ以外は素の改行」になる。
        --    候補の選択は <C-n>/<C-p>/<Up>/<Down>、確定はそのあとの <CR>。
        list = { selection = { preselect = false } },
        -- 候補選択で説明/型を自動表示 (blink 既定は auto_show=false)
        documentation = { auto_show = true, auto_show_delay_ms = 500 },
      },
      -- プリビルドバイナリが無い環境では Lua 実装へ自動フォールバック
      fuzzy = { implementation = "prefer_rust_with_warning" },
    },
  },
  { "stevearc/conform.nvim",
    -- BufWritePre で load する: format_on_save は conform.setup 内で BufWritePre autocmd を
    -- 張るため、conform が「最初の保存より前」に load されていないと初回保存で整形されない。
    -- cmd/keys だけの lazy だと :Format / <leader>F を一度も押さないセッションで go/terraform の
    -- 保存時整形が無言で発火しなかった (実測で判明)。lazy は load 後に発火元イベントを再送する
    -- ので、その回の保存から効く。
    event = { "BufWritePre" },
    cmd = "Format",
    keys = {
      -- <leader>F (大文字): <leader>f は telescope の prefix (ff/fg/..) で、単独押しに Format を
      -- 置くと which-key popup + timeoutlen 待ちでしか発火しなかった (2026-07-29 に f から移動)
      { "<leader>F", format_buffer, desc = "Format buffer" },
      -- <leader>p: Shift なしで押せる別名。<leader>= は JIS 配列だと Shift が要るので p にした。
      -- <leader>p で始まる割り当てを足すと、上の f と同じ which-key + timeoutlen 待ちが起きる
      { "<leader>p", format_buffer, desc = "Format buffer" },
    },
    config = function()
      local conform = require("conform")
      conform.setup({
        -- 列挙が無い ft (ruby 等) は lsp_format="fallback" でサーバ整形に委ねる
        -- (ruby は lsp.lua の ruby_lsp / solargraph どちらかが整形を提供する前提。
        --  ruby_lsp は init_options.formatter="auto"、solargraph は settings の formatting=true)。
        formatters_by_ft = {
          javascript = { "prettierd" },
          javascriptreact = { "prettierd" },
          typescript = { "prettierd" },
          typescriptreact = { "prettierd" },
          json = { "prettierd" },
          yaml = { "prettierd" },
          html = { "prettierd" },
          css = { "prettierd" },
          scss = { "prettierd" },
          markdown = { "prettierd" },
          sh = { "shfmt" },
          terraform = { "terraform_fmt" }, -- vim-terraform 置換: terraform fmt (align も担う)
          hcl = { "terraform_fmt" },
          go = { "goimports" }, -- vim-go 置換: 旧 go_fmt_autosave+go_imports_autosave 相当 (gofmt整形+import増減)
        },
        -- terraform 系と go だけ保存時に整形する。他の ft は従来どおり <leader>F / :Format の
        -- 手動整形のまま (nil を返すと保存時整形なし)。
        format_on_save = function(bufnr)
          local ft = vim.bo[bufnr].filetype
          if ft == "go" then
            -- 初回 goimports は module-aware (-srcdir) で cold cache 時 1s を超えうるため長めに。
            return { timeout_ms = 3000 }
          elseif ft == "terraform" or ft == "hcl" then
            return { timeout_ms = 1000 }
          end
        end,
        formatters = {
          -- coc-settings.json の diagnostic-languageserver.formatters.shfmt を踏襲
          shfmt = { prepend_args = { "-i", "2", "-bn", "-ci", "-sr" } },
        },
      })
      vim.api.nvim_create_user_command("Format", format_buffer, {})
    end,
  },
  { "mfussenegger/nvim-lint",
    event = { "BufReadPost", "BufNewFile" },
    config = function()
      -- coc-diagnostic が sh に対して行っていた shellcheck を踏襲 (それ以外の言語は LSP 診断)
      require("lint").linters_by_ft = { sh = { "shellcheck" }, bash = { "shellcheck" } }
      vim.api.nvim_create_autocmd({ "BufWritePost", "BufReadPost", "InsertLeave" }, {
        group = vim.api.nvim_create_augroup("dotfiles_nvim_lint", { clear = true }),
        callback = function() require("lint").try_lint() end,
      })
    end,
  },
  { "nvim-telescope/telescope.nvim",
    cmd = "Telescope",
    keys = {
      { "<leader>ff", function() require("telescope.builtin").find_files() end, desc = "Find files" },
      { "<leader>fg", function() require("telescope.builtin").live_grep() end, desc = "Live grep" },
      { "<leader>fb", function() require("telescope.builtin").buffers() end, desc = "List buffers" },
      { "<leader>fn", function() require("telescope").extensions.notify.notify() end, desc = "Notify history" },
      -- 診断一覧 (coc: <leader>a=CocList diagnostics / <leader>fd=CocDiagnostics の踏襲)。
      -- lazy load の入口なので config 内ではなく keys に置く (config は初回ロードまで走らない)。
      { "<leader>a", function() require("telescope.builtin").diagnostics() end, desc = "Diagnostics (all)" },
      { "<leader>fd", function() require("telescope.builtin").diagnostics({ bufnr = 0 }) end, desc = "Diagnostics (buffer)" },
    },
    dependencies = {
      "nvim-lua/plenary.nvim",
      "nvim-telescope/telescope-ui-select.nvim",
      -- config 末尾の load_extension("notify") の供給元。現状は top-level spec (start plugin)
      -- として必ずロード済みだが、そちらを外す改修をしたときに壊れないよう依存を局所化しておく
      "rcarriga/nvim-notify",
    },
    config = function()
      local telescope = require("telescope")
      local actions = require("telescope.actions")
      telescope.setup({
        defaults = {
          sorting_strategy = "ascending",
          layout_strategy = "vertical",
          layout_config = { height = 0.9 },
          -- Lua パターンで評価される (telescope 内部で string.find(file, pattern))。glob ではない。
          -- `-` は量指定子・`.` は任意 1 文字なので %- %. でエスケープしないと文字どおりに
          -- マッチしない (未エスケープの package-lock.json が一切除外されない実バグがあった)。
          -- node_modules は cwd 直下 (^) と monorepo のネスト (/) の両方を除外する。
          file_ignore_patterns = {
            "^%.git/", "^node_modules/", "/node_modules/",
            "package%-lock%.json", "yarn%.lock", "yarn%-error%.log",
          },
          border = true,
          prompt_prefix = "🔍 ",
          -- ファイル名を先頭・ディレクトリを淡色で後置 (find_files / live_grep / lsp_* 全てに効く)
          path_display = { "filename_first" },
          mappings = {
            -- 既定は insert の <esc> が「閉じる」でなく picker 内 normal へ移行するだけで
            -- 「閉じ方が分からない」状態になる。insert の <esc> を即クローズに割り当てる。
            -- (<C-c> でも閉じられるのは既定のまま)
            -- <C-u>: 既定は preview_scrolling_up。false を渡すと telescope がマップを張らず、
            -- 挿入モード既定の <C-u> (カーソル前を削除 = 入力クリア) が効く。
            -- 上スクロールは未使用の <C-b> へ退避し、<C-d> の下スクロールと対で残す。
            i = {
              ["<esc>"] = actions.close,
              ["<C-u>"] = false,
              ["<C-b>"] = actions.preview_scrolling_up,
            },
          },
        },
        extensions = {
          ["ui-select"] = {
            require("telescope.themes").get_dropdown({}),
          },
        },
      })
      telescope.load_extension("ui-select")
      telescope.load_extension("notify")
    end,
  },
  -- ============================================================================
  -- ソースリーディング支援 (2026-09 導入。定義/参照ジャンプの先にある「読む」工程を支える層)
  --   treesitter-context : 画面上部に囲んでいる func/if/for の行を固定表示 (深いネストで迷子にならない)
  --   aerial             : 宣言アウトライン (サイドバー / パンくず float)。<leader>gd の picker を
  --                        常駐化したもの。lualine へのパンくず組み込みは aerial が起動時ロードに
  --                        なるので見送り (代わりに <leader>O の nav float)
  --   trouble            : 呼び出し階層 (incoming/outgoing) と LSP 一覧を 1 ペインで行き来する。
  --                        参照一覧 (<C-k>=telescope) は「飛ぶ」用、trouble は「開いたまま辿る」用
  --   glance             : 定義/参照をジャンプせずフロートで覗く (読みの文脈を失わない)
  -- 全て keys/cmd ゲート (treesitter-context のみ BufReadPost) で、起動コストには載せない。
  -- ============================================================================
  { "nvim-treesitter/nvim-treesitter-context",
    -- vim.treesitter 直叩きで nvim-treesitter のモジュール API に依存しないため、
    -- treesitter main ブランチ (上の spec) と併用できる
    event = { "BufReadPost", "BufNewFile" },
    opts = {
      max_lines = 3,           -- 固定表示は最大 3 行 (関数 + 分岐 2 段程度)。それ以上は本文を圧迫する
      min_window_height = 20,  -- 小さい split では出さない (本文が見えなくなる)
      mode = "cursor",
      trim_scope = "outer",
    },
    keys = {
      -- [c は組み込みの diff hunk 移動なので上書きしない (大文字で退避)
      { "[C", function() require("treesitter-context").go_to_context(vim.v.count1) end,
        desc = "Jump to context (outer scope)" },
    },
  },
  { "stevearc/aerial.nvim",
    -- main は nvim 0.12 専用 (0.11 でロードすると deprecated の ERROR 通知が出て test_nvim.sh が
    -- 落ちる。実測 2026-09-03)。nvim 0.12+ へ上げたら branch 指定を外す
    branch = "nvim-0.11",
    cmd = { "AerialToggle", "AerialNavToggle", "AerialOpen" },
    keys = {
      { "<leader>o", "<cmd>AerialToggle! right<cr>", desc = "Outline (aerial)" },
      { "<leader>O", "<cmd>AerialNavToggle<cr>", desc = "Outline nav float (aerial)" },
    },
    dependencies = { "nvim-treesitter/nvim-treesitter", "nvim-tree/nvim-web-devicons" },
    opts = {
      -- LSP があれば LSP (gopls の SymbolKind が正確)、無ければ treesitter に落ちる
      backends = { "lsp", "treesitter", "markdown", "man" },
      layout = { default_direction = "right", min_width = 30 },
      attach_mode = "global",   -- どの window から開いても 1 つのアウトラインを共有する
      show_guides = true,
      -- 宣言だけを出す。go.lua の decl_kinds と同じ絞り方 (変数・フィールドは出さない)
      filter_kind = { "Class", "Constructor", "Enum", "Function", "Interface", "Method", "Module", "Struct" },
      highlight_on_hover = true,
      autojump = false,
      nav = { preview = true, keymaps = { ["q"] = "actions.close", ["<esc>"] = "actions.close" } },
    },
  },
  { "folke/trouble.nvim",
    cmd = "Trouble",
    dependencies = { "nvim-tree/nvim-web-devicons" },
    keys = {
      -- 呼び出し階層 (誰が呼ぶか / 何を呼ぶか)。gopls が callHierarchy を返す
      { "<leader>ci", "<cmd>Trouble lsp_incoming_calls toggle focus=true<cr>", desc = "Incoming calls (誰が呼ぶか)" },
      { "<leader>co", "<cmd>Trouble lsp_outgoing_calls toggle focus=true<cr>", desc = "Outgoing calls (何を呼ぶか)" },
      -- 定義/参照/実装/呼び出しを 1 ペインにまとめた LSP 一覧 (カーソル移動に追従する)
      { "<leader>cl", "<cmd>Trouble lsp toggle focus=false win.position=right<cr>", desc = "LSP 一覧 (定義/参照/実装/呼び出し)" },
      { "<leader>cd", "<cmd>Trouble diagnostics toggle<cr>", desc = "Diagnostics (trouble)" },
      { "<leader>cq", "<cmd>Trouble qflist toggle<cr>", desc = "Quickfix (trouble)" },
    },
    opts = {
      focus = false,
      auto_preview = true,
      -- 呼び出し階層は右に縦長で開く (左右で「本文 | 呼び出し元」を並べて読む)
      modes = {
        lsp_incoming_calls = { win = { position = "right", size = 0.35 } },
        lsp_outgoing_calls = { win = { position = "right", size = 0.35 } },
      },
    },
  },
  { "dnlhc/glance.nvim",
    cmd = "Glance",
    keys = {
      { "gp", "<cmd>Glance definitions<cr>", desc = "Peek definitions (glance)" },
      { "gP", "<cmd>Glance references<cr>", desc = "Peek references (glance)" },
      { "gI", "<cmd>Glance implementations<cr>", desc = "Peek implementations (glance)" },
    },
    opts = {
      -- 1 件だけなら picker を挟まず直接開く (gd と同じ体感)。複数のときだけ一覧+プレビュー
      hooks = {
        before_open = function(results, open, jump, _method)
          if #results == 1 then jump(results[1]) else open(results) end
        end,
      },
      border = { enable = true },
    },
  },
  -- ambiwidth.nvim (旧 rbtnn/vim-ambiwidth を Lua 移植) は repo 内に vendor 済み
  -- (vendor/nvim-plugins/ambiwidth.nvim、VENDOR.md 参照)。
  -- 起動時に setcellwidths を張るため遅延トリガは付けず eager ロード。
  { dir = config_dir .. "/vendor/nvim-plugins/ambiwidth.nvim", name = "ambiwidth.nvim" },
  { "akinsho/bufferline.nvim",
    -- BufAdd は起動処理中の最初のバッファでは発火しない (:h BufAdd) ため、単一バッファの
    -- セッションでは一切ロードされず always_show_bufferline と gt/gT 等の keymap が死んでいた。
    -- UI 常駐プラグインなので VeryLazy (起動完了直後) でロードする。
    event = "VeryLazy",
    dependencies = { "nvim-tree/nvim-web-devicons" },
    config = function()
      local ok, bufferline = pcall(require, "bufferline")
      if not ok then
        return
      end

      -- pill (丸カプセル) 化: タブ両端に「タブ自身の地色のキャップ」を描ける機構は
      -- slant 系 4 スタイル (ui.lua is_slant) にハードコードされていて、公開 API では
      -- 任意グリフを渡せない。そこで padded_slope の字形テーブルを丸グリフへ差し替えて
      -- slant 系の per-tab 描画機構を借りる。内部テーブルの構造が変わったら pcall が
      -- 外れ、素の padded_slope (緩い斜面) に degrade するだけで機能は壊れない
      pcall(function()
        require("bufferline.constants").sep_chars.padded_slope = { "\u{e0b4} ", " \u{e0b6}" }
      end)

      bufferline.setup({
        options = {
          show_close_icon = false,
          show_buffer_close_icons = false,
          always_show_bufferline = true,
          -- slant 系スタイルではインジケータバー (▎) は描画されない (pill のキャップが
          -- 選択の強調を担う)。icon 指定は非 slant へ戻したときのための既定を維持
          indicator = { style = "icon", icon = "▎" },
          -- タブ境界: 上の sep_chars 差し替えとセットで pill (丸カプセル)。
          -- 変遷: slant (三角) → うるさいので thin (縦線) → pill (2026-07-17 ユーザー選定)
          separator_style = "padded_slope",
          -- ordinal 番号を表示 (<leader>1..9 のジャンプ先が見た目から分かる)
          numbers = "ordinal",
          color_icons = true,
        },
        -- アクティブ/非アクティブの差を強く付ける。
        --   選択 = 明るい pink 地 × 黒の太字 + 橙のインジケータバー (最も目立たせる)
        --   非選択 = 暗い地に沈んだ灰字 (存在感を弱める。地色は fill と同じ dark0_hard =
        --   タブは地に溶け、文字色とセパレータ縦線だけで区切るフラットデザイン)
        -- gui(truecolor)/cterm(256色) を両方指定する (bufferline は hl.set を経由できないため
        -- 手動併記。dotfiles/hl.lua 参照)。hex↔cterm の組は pal (dotfiles/palette) が唯一の出典。
        highlights = {
          fill = { bg = pal.dark0_hard.hex, ctermbg = pal.dark0_hard.cterm },
          -- 非選択バッファ。pill 化に伴い地色を fill (dark0_hard) から dark0 へ一段浮かせる
          -- (fill と同色だと両端のキャップが背景に溶けて pill として見えない)
          background = { fg = pal.dark3.hex, bg = pal.dark0.hex, ctermfg = pal.dark3.cterm, ctermbg = pal.dark0.cterm },
          modified = { fg = pal.dark3.hex, bg = pal.dark0.hex, ctermfg = pal.dark3.cterm, ctermbg = pal.dark0.cterm },
          -- 別ウィンドウで可視だが非アクティブ (中間トーン)
          buffer_visible = { fg = pal.light4.hex, bg = pal.dark0.hex, ctermfg = pal.light4.cterm, ctermbg = pal.dark0.cterm },
          modified_visible = { fg = pal.light4.hex, bg = pal.dark0.hex, ctermfg = pal.light4.cterm, ctermbg = pal.dark0.cterm },
          -- アクティブ (tmux の current window 島と同じ地色 + 黒の太字。
          -- 「いまここ」の色言語を tmux バーと統一。palette.accent.current_accent 参照。)
          buffer_selected = { fg = pal.dark0_hard.hex, bg = pal.accent.current_accent.hex, ctermfg = pal.dark0_hard.cterm, ctermbg = pal.accent.current_accent.cterm, bold = true, italic = false },
          modified_selected = { fg = pal.dark0_hard.hex, bg = pal.accent.current_accent.hex, ctermfg = pal.dark0_hard.cterm, ctermbg = pal.accent.current_accent.cterm, bold = true },
          indicator_selected = { fg = pal.light1.hex, bg = pal.accent.current_accent.hex, ctermfg = pal.light1.cterm, ctermbg = pal.accent.current_accent.cterm }, -- クリームのバー (旧橙208は蛍光橙地202と d=40 でほぼ不可視のため変更 2026-07-16)
          -- 同名バッファの区別用ディレクトリ接頭辞 (duplicate)。ここを上書きしないと
          -- bufferline 既定の「暗地 + cterm 指定なし」のままになり、選択タブでは
          -- オレンジ地の中で接頭辞だけ地色が沈んで読めない (実測: macOS/docs/ 接頭辞)。
          -- 接頭辞はファイル名より一段引いた fg + italic (bufferline 既定の視覚言語を踏襲)
          duplicate = { fg = pal.dark3.hex, bg = pal.dark0.hex, ctermfg = pal.dark3.cterm, ctermbg = pal.dark0.cterm, italic = true },
          duplicate_visible = { fg = pal.light4.hex, bg = pal.dark0.hex, ctermfg = pal.light4.cterm, ctermbg = pal.dark0.cterm, italic = true },
          duplicate_selected = { fg = pal.dark1.hex, bg = pal.accent.current_accent.hex, ctermfg = pal.dark1.cterm, ctermbg = pal.accent.current_accent.cterm, italic = true },
          -- ordinal 番号 (タブ本体と同じ地色に合わせる)
          numbers = { fg = pal.dark3.hex, bg = pal.dark0.hex, ctermfg = pal.dark3.cterm, ctermbg = pal.dark0.cterm },
          numbers_visible = { fg = pal.light4.hex, bg = pal.dark0.hex, ctermfg = pal.light4.cterm, ctermbg = pal.dark0.cterm },
          numbers_selected = { fg = pal.dark0_hard.hex, bg = pal.accent.current_accent.hex, ctermfg = pal.dark0_hard.cterm, ctermbg = pal.accent.current_accent.cterm, bold = true, italic = false },
          -- pill のキャップ: slant 系では separator がタブ両端の丸グリフに使われる。
          -- fg = そのタブの地色 / bg = fill (キャップは「タブ色で fill を塗る」半円)
          separator = { fg = pal.dark0.hex, bg = pal.dark0_hard.hex, ctermfg = pal.dark0.cterm, ctermbg = pal.dark0_hard.cterm },
          separator_visible = { fg = pal.dark0.hex, bg = pal.dark0_hard.hex, ctermfg = pal.dark0.cterm, ctermbg = pal.dark0_hard.cterm },
          separator_selected = { fg = pal.accent.current_accent.hex, bg = pal.dark0_hard.hex, ctermfg = pal.accent.current_accent.cterm, ctermbg = pal.dark0_hard.cterm },
        },
      })

      local map = vim.keymap.set
      local silent = { silent = true }
      map({ "n", "v", "o" }, "<Right>", "<Cmd>BufferLineCycleNext<CR>", silent)
      map({ "n", "v", "o" }, "<Left>", "<Cmd>BufferLineCyclePrev<CR>", silent)
      map("n", "gt", "<Cmd>BufferLineCycleNext<CR>", silent)
      map("n", "gT", "<Cmd>BufferLineCyclePrev<CR>", silent)
      map("n", "<C-a><C-a>", "<Cmd>bdelete<CR>", silent)
      -- ordinal 番号 (numbers = "ordinal") へ直接ジャンプ
      for i = 1, 9 do
        map("n", "<leader>" .. i, ("<Cmd>BufferLineGoToBuffer %d<CR>"):format(i), silent)
      end
    end,
  },
  {
    "nvim-tree/nvim-tree.lua",
    cmd = { "NvimTreeToggle", "NvimTreeFocus", "NvimTreeFindFile", "NvimTreeFindFileToggle" },
    -- 挿入モードの <C-e> は keys に置かない: blink の <C-e> は、挿入モードに入った時点の割り当てを覚えて呼ぶ。lazy が読み込みのために
    -- 置く仮の割り当てを覚えると、lazy が打ち直した <C-e> でまた同じものを呼び、nvim が固まる。読み込みは上の cmd に任せる
    init = function()
      vim.keymap.set("i", "<C-e>", "<Esc>:NvimTreeToggle<CR>", { desc = "Toggle file tree" })
    end,
    keys = {
      { "<C-e>", "<cmd>NvimTreeToggle<CR>", desc = "Toggle file tree", mode = { "n" } },
      { "<C-e>", "<Esc>:NvimTreeToggle<CR>", desc = "Toggle file tree", mode = "v" },
      { "<C-e>", ":NvimTreeToggle<CR>", desc = "Toggle file tree", mode = "o" },
      { "<C-e>", "<C-u>:NvimTreeToggle<CR>", desc = "Toggle file tree", mode = "c" },
      { "<leader>nt", "<cmd>NvimTreeToggle<CR>", desc = "Toggle file tree" },
      { "<leader>nf", "<cmd>NvimTreeFindFile!<CR>", desc = "Reveal file" },
    },
    config = function()
      -- https://github.com/nvim-tree/nvim-tree.lua/blob/70825f23db61ecd900c4cfea169bffe931926a9d/doc/nvim-tree-lua.txt#L158
      local function my_on_attach(bufnr)
        local api = require("nvim-tree.api")
        local function opts(desc)
          -- 上流ドキュメントの雛形から noremap=true を除去 (vim.keymap.set は remap 指定が
          -- 無ければ noremap で、渡した noremap キーは内部で上書きされる死にパラメータ)
          return { desc = "nvim-tree: " .. desc, buffer = bufnr, silent = true, nowait = true }
        end
        api.config.mappings.default_on_attach(bufnr)
        vim.keymap.del("n", "<C-E>", { buffer = bufnr })
        vim.keymap.set("n", "i", api.node.open.horizontal, opts("Open in horizontal split"))
        vim.keymap.set("n", "s", api.node.open.vertical, opts("Open in vertical split"))
      end

      require("nvim-tree").setup({
        view = {
          -- float 有効時に効く寸法は open_win_config のみ (view.width/side は非 float 用で、
          -- ここでは dead になるため置かない。float をやめる時に改めて設定する)
          float = {
            enable = true,
            open_win_config = {
              width = 50,
              height = 60,
            }
          },
        },
        renderer = {
          indent_markers = {
            enable = true,
          },
        },
        git = {
          -- 初回オープンの git status は同期実行でここまでブロックする (default 400ms)。
          -- timeout 超過時は git バッジなしで表示され、以降の更新は非同期で反映される
          timeout = 200,
        },
        on_attach = my_on_attach,
      })

    end,
  },
  { "lukas-reineke/indent-blankline.nvim",
    event = { "BufReadPost", "BufNewFile" },
    config = function()
      require("ibl").setup({ exclude = { filetypes = { "NvimTree", "help", "lazy" } } })
    end
  },
  { "rcarriga/nvim-notify",
    init = function()
      local default_notify = vim.notify
      vim.notify = function(...)
        vim.notify = default_notify
        require("lazy").load({ plugins = { "nvim-notify" } })
        return vim.notify(...)
      end
    end,
    config = function()
      local notify = require('notify')
      local stages_util = require("notify.stages.util")

      notify.setup({
        render = "minimal",
        timeout = 3000,
        max_width = 80,
        max_height = 10,
        background_colour = "#000000",
        stages = {
          function(state)
            local next_row = stages_util.available_slot(state.open_windows, state.message.height + 2, stages_util.DIRECTION.BOTTOM_UP)
            if not next_row then return nil end
            return {
              relative = "editor",
              anchor = "SW",
              width = state.message.width,
              height = state.message.height,
              col = 0,
              row = next_row,
              border = "rounded",
              style = "minimal",
              focusable = false,
            }
          end,
          function() return { time = true } end,
        },
      })

      -- VeryLazy より前の通知だけがここを通る (その後は noice が vim.notify を差し替える)
      vim.notify = notify
    end
  },
  {
    "folke/noice.nvim",
    event = "VeryLazy",
    dependencies = {
      "MunifTanjim/nui.nvim",
      "rcarriga/nvim-notify",
    },
    opts = {
      lsp = {
        override = {
          ["vim.lsp.util.convert_input_to_markdown_lines"] = true,
          ["vim.lsp.util.stylize_markdown"] = true,
        },
      },
      presets = {
        bottom_search = false,         -- 検索もフロート表示（trueなら画面下部）
        command_palette = true,        -- コマンドパレットスタイル
        long_message_to_split = true,  -- 長いメッセージは分割表示
        inc_rename = false,
        lsp_doc_border = false,
      },
    },
    config = function(_, opts)
      -- cmdline popup (/ 検索・: コマンド) の色を明示する。noice の既定は default link で
      -- popup=Normal (本文と同じ背景 = 抜けて見える)、枠とアイコン=DiagnosticSignInfo/Warn
      -- (lsp.lua が診断サイン用に定義した黒字/橙地のブロック) に落ちる。gruvbox.nvim は
      -- Noice 用の色を持つが 256 色運用の retrobox には無いため、両環境で効く色をここで持つ。
      -- default link なので後から noice.setup が走っても上書きされない。
      -- hl.set = ColorScheme 再適用 + cterm 併記 (256色環境) の規律 (dotfiles/hl.lua 参照)
      local hl = require("dotfiles.hl")
      local popup_bg = { bg = pal.dark1.hex, ctermbg = pal.dark1.cterm }
      hl.set("NoiceCmdlinePopup", vim.tbl_extend("force", popup_bg, { fg = pal.light1.hex, ctermfg = pal.light1.cterm }))
      hl.set("NoiceCmdlinePopupBorder", vim.tbl_extend("force", popup_bg, { fg = pal.light4.hex, ctermfg = pal.light4.cterm }))
      hl.set("NoiceCmdlinePopupTitle", vim.tbl_extend("force", popup_bg, { fg = pal.light4.hex, ctermfg = pal.light4.cterm, bold = true }))
      hl.set("NoiceCmdlineIcon", vim.tbl_extend("force", popup_bg, { fg = pal.light4.hex, ctermfg = pal.light4.cterm }))
      -- 検索 (/ ?) だけ黄で区別する (gruvbox.nvim の配色と同じ意味づけ)
      hl.set("NoiceCmdlinePopupBorderSearch", vim.tbl_extend("force", popup_bg, { fg = pal.bright_yellow.hex, ctermfg = pal.bright_yellow.cterm }))
      hl.set("NoiceCmdlineIconSearch", vim.tbl_extend("force", popup_bg, { fg = pal.bright_yellow.hex, ctermfg = pal.bright_yellow.cterm }))
      require("noice").setup(opts)
    end,
  },
  { "lewis6991/gitsigns.nvim",
    event = { "BufReadPre", "BufNewFile" },
    config = function()
      local gitsigns = require("gitsigns")
      gitsigns.setup({
        current_line_blame = false,
        current_line_blame_opts = {
          virt_text = true,
          virt_text_pos = "eol",
          delay = 500,
        },
        current_line_blame_formatter = "<abbrev_sha> <author_time:%Y/%m/%d> <author>: <summary>",
        signs = {
          add = { text = "▎" },
          change = { text = "▎" },
          delete = { text = "" },
          topdelete = { text = "" },
          changedelete = { text = "▎" },
          untracked = { text = "▎" },
        },
      })

      -- hl.set = ColorScheme 再適用 + cterm 併記 (256色環境) の規律 (dotfiles/hl.lua 参照)
      require("dotfiles.hl").set("GitSignsCurrentLineBlame", {
        fg = pal.dark0_hard.hex,
        bg = pal.bright_yellow.hex,
        ctermfg = pal.dark0_hard.cterm,
        ctermbg = pal.bright_yellow.cterm,
        bold = true,
        italic = false,
      })

      local map = vim.keymap.set
      local opts = { silent = true, desc = "Toggle git blame" }
      map({ "n", "v" }, "<leader>gb", gitsigns.toggle_current_line_blame, opts)
    end,
  },
  { "dstein64/nvim-scrollview",
    -- BufReadPost は未存在ファイルでは発火しない。新規ファイル起点のセッションでも
    -- 有効になるよう BufNewFile を併記 (gitsigns/ibl/nvim-lint と同じ規律)
    event = { "BufReadPost", "BufNewFile" },
    config = function()
      require("scrollview").setup()
    end,
  },
  { 'echasnovski/mini.trailspace', version = '*', event = "VeryLazy",
    config = function()
      require("mini.trailspace").setup()
      -- hl.set = ColorScheme 再適用 + cterm 併記 (256色環境) の規律 (dotfiles/hl.lua 参照)。
      -- cterm が無いと主環境 (termguicolors=off) で末尾空白ハイライトが完全不可視だった。
      require("dotfiles.hl").set("MiniTrailspace", {
        fg = "NONE",
        bg = pal.bright_red.hex,
        ctermbg = pal.bright_red.cterm,
      })

      local map = vim.keymap.set
      local trim_opts = { silent = true, desc = "Trim trailing whitespace" }
      map("n", "<leader>lr", function()
        require("mini.trailspace").trim()
        vim.cmd.nohlsearch()
      end, trim_opts)
    end,
  },
  {
    "MeanderingProgrammer/render-markdown.nvim",
    -- 🚨 ft = { "markdown" } にしないこと: lazy.nvim は ft ゲートのプラグインをロードした後
    -- FileType を再発火し、その再実行がレガシー Vimscript syntax 一式 (markdown.vim →
    -- html.vim → css.vim, ~16ms) を treesitter highlight と二重にロードする実バグがあった
    -- (A/B 実測で特定)。
    -- BufReadPre (FileType より前) でロードすれば再発火が起きず legacy source はゼロになる。
    -- 拡張子ゲートの限界: 変わり種拡張子 (.mkd 等) や modeline で ft=markdown になるファイル
    -- では render-markdown がロードされない (実運用は .md/.markdown のみで許容)。
    event = { "BufReadPre *.md", "BufNewFile *.md", "BufReadPre *.markdown", "BufNewFile *.markdown" },
    dependencies = {
      "nvim-treesitter/nvim-treesitter",
      "nvim-tree/nvim-web-devicons",
    },
    -- 🚨 insert でも装飾を維持する。{ "n", "c" } にすると insert に入った瞬間に
    -- バッファ全体の装飾が剥がれ、conceal されていた `` ` `` / ** / リンクが一斉に戻って
    -- 折り返しが変わり、画面が飛ぶ。
    opts = {
      render_modes = true,
      -- カーソル行を生に戻すのは insert だけにする。既定はカーソルが乗るだけで ** / `` ` `` /
      -- リンク URL が現れ、行が右へずれる。戻す手段は 2 系統あり、両方を揃えないと片方が残る:
      -- treesitter の conceal は 'concealcursor' (既定の rendered = "")、プラグイン自身の
      -- アイコン類は anti_conceal が剥がす。
      anti_conceal = { disabled_modes = { "n", "c" } },
      win_options = { concealcursor = { rendered = "nc" } },
      -- 見出しアイコンは差し込み ('#' を conceal) にして、全レベルで左端を揃える。
      -- 既定の overlay は「'#' の数 + 1 - アイコン幅」ぶんの空白を前に詰めるため
      -- (render/markdown/heading.lua の Render:marker)、深い見出しほど右にずれて見える。
      -- 帯 (backgrounds) は持たず、階層は下の heading_fg の文字色だけで出す。
      -- プラグインの帯は Diff 系から取るが (colors.lua の H1Bg=DiffText 等)、retrobox は
      -- DiffText/DiffAdd/DiffChange/DiffDelete が全部 bg=#1c1c1c = Normal と同色なので、
      -- 256色運用では H1〜H4 の帯が丸ごと消え、H5/H6 だけ見える逆転になる (実測 2026-09-12)。
      heading = { position = "inline", backgrounds = {} },
      -- 🚨 border は "thin" にする。nvim 0.11 の既定 "hide" は ``` の行を conceal_lines で
      -- 丸ごと消すため、装飾が外れるたびに code block 1 個につき 2 行ぶん画面が動く。
      code = { style = "full", border = "thin" },
      -- 上下の枠線は虚行なので、出すとテーブル 1 個につき 2 行ぶん高さが動く。
      -- 実測 2026-09-15: docs/README.md (テーブル 6 個) を幅 120 で開くと 119 行 → 98 行。
      pipe_table = { style = "normal", border_enabled = false },
      sign = { enabled = false },
    },
    config = function(_, opts)
      require("render-markdown").setup(opts)
      -- 🚨 見出しの文字色は colorscheme が空けた穴を埋めるためにここで持つ。
      -- gruvbox / retrobox はどちらも `@markup.heading.N.markdown` を定義せず
      -- `@markup.heading` → `Title` に落ちるため、**H1〜H6 の文字色が全部同じ**になる。
      -- 実測 2026-09-12 (nvim_get_hl)。colorscheme 側が定義を足したらここは不要になる。
      local hl = require("dotfiles.hl")
      -- 文字色: 上位ほど暖色・強く、下位ほど寒色・低彩度 (色だけで階層を拾えるように)。
      -- 🚨 H3 に「元の色」(bright_green = colorscheme が全階層へ与えていた色) を据えないこと。
      -- 実測 2026-09-12: README.md は H1=3 / H2=5 / H3=12 で H3 が過半数のため、H3 を
      -- 据え置くと画面内の見出しが 1 つも変わらないスクロール位置ができる
      -- (185..257 行では 6 見出し中 4 つが H3 だった)。全階層が元の色と違う必要がある。
      local heading_fg = { pal.bright_orange, pal.bright_yellow, pal.bright_aqua,
        pal.bright_blue, pal.bright_purple, pal.light4 }
      -- hl.set を通すのは ColorScheme 再適用のため: :colorscheme は link ごと全クリアする。
      for i = 1, 6 do
        local fg = heading_fg[i]
        hl.set("@markup.heading." .. i .. ".markdown",
          { fg = fg.hex, ctermfg = fg.cterm, bold = i <= 4 })
      end
    end,
    keys = {
      { "<leader>mm", "<cmd>RenderMarkdown toggle<cr>", desc = "Toggle render-markdown" },
    },
  },
  {
    "TaDaa/vimade",
    event = "WinEnter",
    opts = {
      fadelevel = 0.4,
      -- アニメーションなしで軽量化
      recipe = { "default", { animate = false } },
    },
  },
  {
    "chrisgrieser/nvim-early-retirement",
    event = "VeryLazy",
    opts = {
      retirementAgeMins = 20,  -- 20分間使わなかったら自動削除
      minimumBufferNum = 4,    -- バッファが4個未満の時は削除しない
      notificationOnAutoClose = true, -- 削除時に通知（nvim-notifyが必要）
    },
  },
  {
    "b0o/incline.nvim",
    -- BufReadPre は未存在ファイルでは発火しない。新規ファイル起点のセッションでも
    -- 有効になるよう BufNewFile を併記 (gitsigns/ibl/nvim-lint と同じ規律)
    event = { "BufReadPre", "BufNewFile" },
    config = function()
      local incline = require("incline")
      -- 「一般的なファイル名」= 親ディレクトリも表示する対象 (set)。render は再描画のたびに
      -- 呼ばれるため、render 内で毎回配列を作って線形走査しない (定数はここで 1 回だけ組む)
      local common_names = {}
      for _, name in ipairs({
        "index.tsx", "index.ts", "index.jsx", "index.js",
        "page.tsx", "page.ts", "layout.tsx", "layout.ts",
        "main.go", "main.rs", "main.py", "main.rb",
        "test.rb", "test.py", "test.js", "test.ts",
        "spec.rb", "spec.ts", "spec.js",
        "config.rb", "config.ts", "config.js",
        "README.md", "package.json", "tsconfig.json",
      }) do
        common_names[name] = true
      end
      incline.setup({
        hide = {
          cursorline = false,
        },
        render = function(props)
          local bufname = vim.api.nvim_buf_get_name(props.buf)
          local filename = vim.fn.fnamemodify(bufname, ":t")
          if filename == "" then
            filename = "[No Name]"
          end

          local show_parent = common_names[filename] or false

          local display_name = filename
          if show_parent and bufname ~= "" then
            local parent = vim.fn.fnamemodify(bufname, ":h:t")
            if parent ~= "" and parent ~= "." then
              display_name = parent .. "/" .. filename
            end
          end

          local modified = vim.bo[props.buf].modified

          -- 色の設定（inactive時は薄く）。incline は render の戻り値を :highlight コマンドに
          -- 素通しするため、gui* と cterm* の併記が必要 (256色環境の規律は dotfiles/hl.lua 参照)
          local fg_color, cterm_fg = pal.light1.hex, pal.light1.cterm
          local bg_color, cterm_bg = pal.dark1.hex, pal.dark1.cterm

          if not props.focused then
            -- inactive時は存在感を弱める
            fg_color, cterm_fg = pal.dark3.hex, pal.dark3.cterm
            bg_color, cterm_bg = pal.dark0.hex, pal.dark0.cterm
          end

          local res = {
            { display_name, guifg = fg_color, guibg = bg_color, ctermfg = cterm_fg, ctermbg = cterm_bg },
          }

          if modified then
            table.insert(res, { " ●", guifg = pal.bright_orange.hex, guibg = bg_color, ctermfg = pal.bright_orange.cterm, ctermbg = cterm_bg })
          end

          return res
        end,
      })

    end,
  },
}, {
  -- ベンチマーク用 seam: DOTFILES_NVIM_DISABLE=plugin1,plugin2 で指定プラグインを無効化して
  -- 起動できる (tests/nvim/bench_nvim.sh の A/B 比較が使う)。通常運用では未設定 = 全て有効。
  defaults = {
    cond = function(plugin)
      local disabled = vim.env.DOTFILES_NVIM_DISABLE
      if not disabled or disabled == "" then return true end
      for name in string.gmatch(disabled, "[^,]+") do
        if plugin.name == name then return false end
      end
      return true
    end,
  },
  -- lazy.nvim は既定 (performance.rtp.reset=true) で runtimepath をリセットし、
  -- 上で prepend した dotfiles のパスを消してしまう (nvim/ftplugin が丸ごと死んだ実バグ)。
  -- reset は維持しつつ、残すべきパスを明示する。
  performance = {
    rtp = {
      paths = vim.tbl_filter(function(p) return p ~= "" end, { nvim_dir }),
      -- 使っていない標準 plugin を起動から外す。zip/tar/gz をエディタで直接開きたく
      -- なったら該当行を外して再有効化する (netrwPlugin は nvim <dir> の挙動が変わるため外していない)
      disabled_plugins = { "gzip", "tarPlugin", "zipPlugin", "tutor" },
    },
  },
  install = { colorscheme = { "gruvbox" } },
  -- notify = false: 更新がある間 lazy は起動のたびに "# Plugin Updates" を出し続ける
  -- (checker.lua の既報告リストはセッション内でしか効かない)。更新の有無は :Lazy で見る。
  checker = { enabled = true, frequency = 86400, notify = false },  -- 起動毎チェックはローカル fs のみ。定期 git fetch を 1時間→1日に間引き、更新通知ノイズと background 通信を抑制
})

-- lock の branch が spec と食い違っていたら自動で揃える (理由はモジュール冒頭コメント)
require("dotfiles.lazy_branch_heal").setup()

-- プラグインロードトラッカー (:PluginLoadStats で棚卸し。off は DOTFILES_PLUGIN_LOAD_TRACKER=0。
-- docs/nvim-plugin-load-tracker.md 参照)
require("dotfiles.plugin_load_tracker").setup()

-- <C-u>/<C-d> スムーズスクロール (neoscroll.nvim の自作置換。単発=アニメ /
-- 押しっぱなし=素通しで、リピート時のカーソル乱れを構造的に回避。モジュール冒頭コメント参照)
require("dotfiles.smooth_scroll").setup()

-- 折り畳み (計算 = FastFold 方式の expr→manual 凍結、表示 = foldtext/開閉 keymap とも
-- dotfiles/folds.lua に集約。foldmethod をここで set しない理由も同ファイル冒頭参照)
require("dotfiles.folds").setup()

-- 常駐チートシート (右下 float に buffer-local キーを出し続ける。<leader>k / :Cheatsheet でトグル。
-- 中身は desc 付き buffer-local keymap から動的生成。モジュール冒頭コメント参照)
-- telescope (<leader>f の束と <leader>a の診断一覧) は global なので、prefix を渡して常に出す
require("dotfiles.cheatsheet").setup({ global_prefixes = { "<leader>f", "<leader>a" } })

-- 使っていない間、lualine・noice・which-key の確認の間隔を延ばして CPU を使わないようにする
-- (off は DOTFILES_IDLE_THROTTLE_MS=0。モジュール冒頭コメント参照)
require("dotfiles.idle_throttle").setup()
