-- ネイティブ LSP (vim.lsp) のキーマップ・診断・サーバ設定。
-- plugin spec (nvim-lspconfig の config、_nviminit.lua) から setup(capabilities) を呼ぶ。
--   - capabilities: blink.cmp が広告する補完 capability (nil 可)
--   - サーバの有効化 (vim.lsp.enable) は _nviminit.lua の enable_available() が
--     server_packages を見て行う。ここは "全サーバ共通の設定 (capabilities / on_attach) と、
--     サーバ固有 settings" だけを持つ。
-- キー割り当ては coc 時代の muscle memory を踏襲する (gd / gD / <C-j> / <C-k> / t / [g / ]g など)。
local M = {}

-- サーバ固有の設定 (settings / on_attach)。空テーブルのサーバは共通設定のみで足りるので列挙しない。
-- inlay hints は既定 off で、<leader>ih トグル (M.setup) で有効化する。サーバ側で hint 種別を
-- 明示 on にしないと出ないためここで settings を渡す。仮想テキスト描画なので termguicolors=off の
-- 256色端末でも表示できる (色は淡くなる)。
-- TS/JS は同一の inlay hint 設定なので共通 table を1つ参照する (片方だけ変えて drift する事故を防ぐ)。
-- lspconfig は settings を読むだけで mutate しないため table 共有で挙動不変。
local ts_js_inlay_hints = {
  includeInlayParameterNameHints = "all",
  includeInlayVariableTypeHints = true,
  includeInlayFunctionParameterTypeHints = true,
  includeInlayFunctionLikeReturnTypeHints = true,
}

-- Ruby は project ごとに 1 サーバだけ attach する (ruby_lsp と solargraph を両方 attach すると
-- rubocop 由来の診断が二重に出る)。どちらを使うかは project root ごとに実測して決める:
-- root に Gemfile があり、かつ **その project の ruby** で ruby-lsp が起動できるなら ruby_lsp、
-- それ以外は solargraph (= 従来の挙動へ落ちる)。
--
-- 🚨 vim.fn.executable("ruby-lsp") では判定できない。rbenv の shim は「どれか 1 つの ruby に
--    gem が入っていれば」存在するので、未導入の project でも常に 1 を返す (実測 2026-09-08)。
--    起動できるかは、その project の cwd で実際に走らせる以外に確かめようがない。
-- 🚨 ruby-lsp を mason で入れてはいけない。mason の ruby で走るため、solargraph が
--    ubiregi-server で壊れていたのと同じ ABI ミスマッチ (project 3.1.6 / server 3.2.2 →
--    GEM_PATH が存在しない vendor/bundle/ruby/3.2.0 を指し bundle の gem が全滅 → 索引が
--    汚染されて自前コードの定義解決まで外す) を再生産する。加えて mason bin は PATH 先頭に
--    入る (_nviminit.lua) ので、mason 版が入った瞬間に下のプローブごと mason 版へ倒れる。
--    導入は rbenv 側で人が行う: RBENV_VERSION=<v> gem install ruby-lsp
--    (required_ruby_version >= 3.0 なので 2.x の project は solargraph のまま)。

-- 環境への問い合わせ。テストが差し替えられるよう M のフィールドに出す (root ごとに 1 回しか
-- 呼ばれないので、production 側の複雑さはこの 2 関数に収まる)。
function M.has_gemfile(dir)
  return vim.uv.fs_stat(dir .. "/Gemfile") ~= nil
end

-- mason が入れたバイナリの置き場。_nviminit.lua が PATH 先頭へ prepend し、M.ruby_env が
-- Ruby のサーバ向けに**その 1 エントリだけ**を外す。両者の文字列が 1 文字でも違うと外れないので、
-- 出典をここ 1 か所にする (参照側が stdpath から組み直すと、片方を変えたときに無言でズレる)。
function M.mason_bin()
  return vim.fn.stdpath("data") .. "/mason/bin"
end

-- プローブと実サーバの**両方**へ渡す環境。同じ関数を両方が使うことが不変条件で、片方だけに
-- 渡すと「プローブは通るが server は別の ruby / 別のバイナリで走る」= 332 の病気に戻る。
--
-- 🚨 RBENV_VERSION="" : `rbenv shell 3.1.6` した端末から nvim を開くと、rbenv は project の
--    .ruby-version より RBENV_VERSION を優先するため、**全 project がその ruby で判定される**。
--    実測 2026-09-09 (.ruby-version=2.6.6 の dir で `ruby-lsp --version`):
--      素                     → rc=127 (shim が「3.1.6 にはある」と言うだけ) → solargraph ✅
--      RBENV_VERSION=3.1.6    → rc=0 / stdout "0.26.11"                      → ruby_lsp ❌
--      RBENV_VERSION=""       → rc=127 (.ruby-version へ戻る)                → solargraph ✅
--    rbenv は空文字を未設定として扱う (`[ -z "$RBENV_VERSION" ]`。rbenv 1.3.2 で
--    `env RBENV_VERSION= rbenv version-name` → 2.6.6 を実測)。**unset はできない**:
--    vim.system の env は base_env への上書き (_system.lua の setup_env が
--    tbl_extend("force", base_env(), env)) なので、キーを消す手段が無い。
-- 🚨 PATH から mason bin を外す : mason は ensure_installed から外してもアンインストールしない。
--    既に mason/bin/ruby-lsp が入っているマシンでは、_nviminit.lua が PATH 先頭へ入れる mason bin が
--    rbenv shim に勝ち、mason の ruby で走って ABI がズレる (332 の再生産)。**検出して警告する**の
--    ではなく PATH から外すのは、警告は人が対処するまで壊れたままだが、外せば発生しないため。
--    このマシンには mason/bin/ruby-lsp は無い (実測 2026-09-09。solargraph 等 16 本のみ)。
--: (string?, string?) -> table<string,string>
function M.ruby_env(path, mason_bin)
  path = path or vim.env.PATH or ""
  mason_bin = mason_bin or M.mason_bin()
  local kept = {}
  for entry in vim.gsplit(path, ":", { plain = true }) do
    -- 空エントリ (":" の連続 / 先頭末尾の ":") は POSIX 上 cwd を意味する。project の cwd で
    -- 走らせる判定なので、拾うと project 直下の実行ファイルに解決されうる。ここで落とす。
    if entry ~= "" and entry ~= mason_bin then table.insert(kept, entry) end
  end
  return { RBENV_VERSION = "", PATH = table.concat(kept, ":") }
end

-- まだ走っているプローブを打ち切るまでの時間。rbenv の shim と ruby の起動で 0.13〜0.2 秒かかる
-- (実測 2026-09-08 / 2027-01-01)
local RUBY_PROBE_TIMEOUT_MS = 2000
-- 打ち切りの時点でプロセスが終わっていたときに、結果が届くのを待ち足す時間 (M.ruby_lsp_probe の最後の 🚨)
local RUBY_PROBE_GRACE_MS = 500

-- その project の ruby で ruby-lsp が起動できるかを確かめ、結果を cb(boolean) へ 1 回だけ渡す。
-- 🚨 終わるのを待たない (SystemObj:wait にしない)。root_dir はファイルを開く流れの中で呼ばれるので、
--    待つと nvim はその間なにも描かず、キーも受け付けない (実測 2027-01-02: Gemfile と .git のある
--    project のファイルを開く起動が、交互に 10 回ずつ測った中央値で、待つ形 302ms・待たない形 131ms。
--    その project の ruby に ruby-lsp が無く、プローブが失敗で終わる場合の値。成功で終わる project では
--    265ms・125ms)。
-- 🚨 spawn の失敗 (PATH に無い・cwd が無い) で vim.system は error を投げる。pcall で受けて
--    「起動できない」と渡す。外へ抜けると root_dir の呼び出し元まで届き、nvim の lsp_enable_callback は
--    root_dir を pcall せずサーバ名順に回すので、後ろに並ぶサーバ (solargraph 以下) がまとめて
--    起動しなくなる。
-- 🚨 打ち切りを vim.system の timeout と on_exit に任せない。on_exit は出力の pipe が閉じるまで
--    来ないので、子が先に終わっても、出力を握った孫が残っている間は呼ばれない (実測 2027-01-01:
--    `sh -c 'sleep 3 & exit 0'` で 3 秒後)。cb を呼ばないままだと、その root ではどちらのサーバも
--    attach せず、何も表示されない。
-- 🚨 打ち切りの時点で終わっているプロセスを、その場で「起動できない」と決めない。nvim が打ち切りの
--    時間より長く固まっていると (セッションの復元・大きなファイルの読み込み)、プロセスはとうに
--    終わっているのに、打ち切りが on_exit より先に回ってくる (実測 2027-01-01: 2.3 秒固めると、
--    打ち切り → 次のイベントループで on_exit の順になり、バージョンを名乗って rc=0 で終わったプローブが
--    「起動できない」になった。その root は選び直すまで solargraph に決まる)。終わっていたら、
--    結果が届くのを待ち足してから決める。vim.schedule では足りない (同じ実測で on_exit より先に回った)。
--: (string, fun(runnable: boolean))
function M.ruby_lsp_probe(dir, cb)
  local settled = false
  local function settle(runnable)
    if settled then return end
    settled = true
    cb(runnable)
  end
  local ok, proc = pcall(function()
    return vim.system({ "ruby-lsp", "--version" }, { cwd = dir, text = true, env = M.ruby_env() }, function(res)
      -- ここは fast event context。cb の先は nvim の API を呼ぶので、予約してから渡す
      vim.schedule(function()
        -- rc だけでは足りない: rbenv shim は未導入だと rc=127 + stderr "command not found" を返すが、
        -- バージョン文字列は stdout にしか出ない。逆に出力だけでも足りない (異常終了しても途中まで
        -- 出ることがある)。両方を見る (実測 2026-09-08)。
        settle(res.code == 0 and (res.stdout or ""):match("%d") ~= nil)
      end)
    end)
  end)
  if not ok then return settle(false) end
  -- 🚨 タイマーを張る前に、ループが控えている時刻を今に合わせる。libuv のタイマーは、ループが周回の頭で
  --    控えた時刻から数える。ファイルの読み込みからここまでの間に nvim が固まっていると (先に走る
  --    autocmd の重い処理)、その分だけ早く鳴り、起こしたばかりのプローブを止める (実測 2027-01-01:
  --    手前で 1.9 秒固めると、0.3 秒で終わるプローブが 0.1 秒で止められ、「起動できない」になった)。
  local function after(ms, fn)
    vim.uv.update_time()
    vim.defer_fn(fn, ms)
  end
  after(RUBY_PROBE_TIMEOUT_MS, function()
    if not proc:is_closing() then
      proc:kill(9)
      return settle(false)
    end
    after(RUBY_PROBE_GRACE_MS, function() settle(false) end)
  end)
end

-- 🚨 この判定が証明するのは「その cwd で rbenv が選ぶ ruby に ruby-lsp gem が load できる」まで。
--    exe/ruby-lsp の --version は OptionParser のブロックで即 exit(0) するので、実際の起動経路
--    (BUNDLE_GEMFILE 未設定 → SetupBundler → composed bundle → bundle exec ruby-lsp) を通らない
--    (実測 2026-09-08 / 追試 2026-09-09: ruby-lsp 0.26.11 の exe/ruby-lsp:13 が exit(0)、
--    起動経路は同ファイル 55-85 行の `if ENV["BUNDLE_GEMFILE"].nil?` ブロック)。
--    **起動経路まで通すプローブは作らない**: そこを通る唯一のフラグは --doctor で、これは
--    SetupBundler → composed bundle の bundle install を実際に走らせる。初回は分単位かかり、
--    root へ .ruby-lsp/ を書く。ファイルを開いただけで走る判定には使えない。
--    → 近似で選び、**外したら倒す** (下の M.ruby_lsp_failed)。

-- root ごとの判定。値はサーバ名 ("ruby_lsp" / "solargraph") か、プローブが走っている間だけ
-- 「結果を待っている呼び出しの配列」。プローブは root ごとに 1 回だけ走らせる (同じ root の 2 つ目
-- 以降のバッファと、もう一方のサーバの root_dir は、判定を引くか、走っているプローブの結果を待つ)。
-- 🚨 待っている呼び出しを別のテーブルに分けない。判定を書き換える経路 (M.ruby_lsp_failed /
--    M.ruby_reset) はこのテーブルだけを書くので、分けると、書き換えの前に走り出したプローブの
--    結果が後から届いて判定を上書きする。
-- 🚨 判定を書き換える経路を足すなら、書き換えた後に、開いているバッファを repull_root_dirs で引き直す。
--    結果を待っていた呼び出しは M.ruby_server_resolve が捨てるので、引き直さないと、開いているバッファに
--    どちらのサーバも attach しない。書き換えと引き直しを 1 つの関数にまとめないのは、2 つの経路で
--    引き直す条件が違うため (M.ruby_reset は、nvim が引き直したときは重ねない)。
M.ruby_server_cache = {}

-- ruby_lsp のプロセスが落ちたとき、solargraph へ倒すべきか。倒すなら人へ見せる理由を返す。
-- 純関数にしているのは on_exit が fast event context だから (ここで notify も autocmd も呼べない)。
--
-- 🚨 **「意図した停止か」を code / signal から推測しない。** `Client:stop()` は LSP の
--    shutdown → exit を送るので、サーバは自分で終了する。実測 2026-09-09 (ruby-lsp 0.26.11):
--    `:LspStop` 相当の停止で **exit=1 signal=0**。SIGTERM が飛ぶのは graceful shutdown が
--    timeout して `rpc.terminate()` へ落ちたときだけ。つまり signal だけを見ると
--    **`:LspStop` と `:RubyLspReset` が自分でフォールバックを焚く** (reset は cache を空にした
--    直後に solargraph を書き戻され、「選び直す」コマンドがその root を固定してしまう)。
--    判定には呼び出し側が渡す stopping (= Client._is_stopping) を使う。
-- 🚨 `client:is_stopped()` は使えない。`rpc.is_closing() or _is_stopping` なので**どんな終了でも
--    真**になる (実測 2026-09-09: クラッシュ側 `_is_stopping=false / is_stopped()=true`、
--    意図した停止 `_is_stopping=true / is_stopped()=true`)。
--    signal 15 のガードは残す (graceful が timeout して terminate された場合と、外から殺された場合)。
--: (integer, integer, boolean?) -> string?
function M.ruby_lsp_fallback_reason(code, signal, stopping)
  if stopping then return nil end
  if signal == 15 then return nil end
  if code == 0 and signal == 0 then return nil end
  -- 78 は exe/ruby-lsp の SetupBundler::BundleNotLocked (Gemfile はあるが Gemfile.lock が無い)。
  -- プローブが必ず素通りする形なので、名指しで対処方法を出す。
  if code == 78 then return "Gemfile.lock がありません (bundle install が必要です)" end
  return ("異常終了しました (exit=%d signal=%d)"):format(code, signal)
end

-- 開いているバッファの root_dir を全部引き直す。判定を書き換えた経路 (M.ruby_lsp_failed / M.ruby_reset) が呼ぶ。
-- nvim 自身の経路を借りる: vim.lsp.enable が、既に開いているバッファへ設定を当てるのに使っている autocmd がこれで、
-- 判定 (root_dir) を全バッファで引き直す。自前でバッファを走査して vim.lsp.start を呼ぶと、同じ判定の 2 実装目になる。
-- 🚨 <nomodeline> を外さない。外すと doautoall は、開いている全部のバッファの modeline も処理し直す。壊れた modeline の
--    バッファが 1 つ開いているだけで E518 が呼び出し元へ抜け、利用者が開いた後に変えた option も modeline の値へ戻る
--    (実測 2027-01-02: VimEnter より前の選び直しが error で終わった。tabstop を 7 に変えたバッファが modeline の 3 へ戻った)。
-- 'eventignore' が FileType を止めている間 (:noautocmd RubyLspReset など) は、この引き直しも空振りし、開いている
-- バッファにどちらのサーバも attach しない (:e で attach する)。補わない: vim.lsp.enable 自身の引き直しも同じ autocmd で、
-- 同じく止まる。補うには 'eventignore' を書き換えることになり、autocmd を止めた側の指定を上書きする。
-- :noautocmd を付けない操作でこの並びになる実例が出たら見直す。
local function repull_root_dirs()
  vim.cmd.doautoall("<nomodeline> nvim.lsp.enable FileType")
end

-- 倒す本体。root ごとに 1 回だけ効く (2 回目以降はキャッシュが既に solargraph なので何もしない)。
--: (string?, integer, integer, table?) -> boolean
function M.ruby_lsp_failed(root, code, signal, deps, stopping)
  local reason = M.ruby_lsp_fallback_reason(code, signal, stopping)
  if not reason then return false end
  if not root or M.ruby_server_cache[root] == "solargraph" then return false end
  M.ruby_server_cache[root] = "solargraph"
  deps = deps or {}
  local notify = deps.notify or vim.notify
  local reattach = deps.reattach or repull_root_dirs
  -- 🚨 「solargraph に切り替えます」と言う前に、solargraph が本当に起動しうるか見る。
  --    その窓で倒すと「切り替えます」と言いながら何も起動せず、**嘘の説明つきで
  --    Ruby の LSP が消える**。
  --
  -- 🚨 **`is_enabled` だけに預けない**。`is_enabled` が「起動しうる」を意味するのは
  --    `_nviminit.lua` の `enable_available` が **cmd が table のサーバをバイナリ実在で絞る**
  --    副作用があるからで、`cmd` が関数のサーバ (ruby_lsp / ts_ls 等) では常に true になる。
  --    フォールバック先を関数 cmd のサーバへ変えた日に**この通知が黙って嘘に戻る**ので、
  --    判定を `enable_available` と同じ述語 (`M.server_binary_available`) と **and** で取る。
  local binary_ok = deps.server_binary_available or M.server_binary_available
  local fallback_ok = (deps.solargraph_enabled or vim.lsp.is_enabled)("solargraph")
    and binary_ok("solargraph", deps)
  notify(("ruby-lsp が%s\n%s は %s"):format(reason, root, fallback_ok
      and "solargraph に切り替えます (:RubyLspInfo で内訳 / :RubyLspReset で選び直し)"
      or "solargraph も使えません (:Mason で solargraph を入れるか、bundle を直して :RubyLspReset)"),
    vim.log.levels.WARN)
  reattach()
  return true
end

-- project root を担当するサーバ名を cb へ渡す。待たずに決まるとき (判定済み・Gemfile が無い) は
-- その場で呼び、プローブが要るときは結果が出てから呼ぶ。1 つの root に渡す名前が常に 1 つであることが
-- ruby_lsp / solargraph の排他の担保で、判定点をここ 1 か所に閉じている (root_dir 側に条件を 2 本
-- 書くと、片方の更新漏れがそのまま二重 attach = 診断の二重表示になる)。
--: (string, fun(server: string))
function M.ruby_server_resolve(dir, cb)
  local known = M.ruby_server_cache[dir]
  if type(known) == "string" then return cb(known) end
  if known then
    table.insert(known, cb)
    return
  end
  if not M.has_gemfile(dir) then
    M.ruby_server_cache[dir] = "solargraph"
    return cb("solargraph")
  end
  local waiting = { cb }
  M.ruby_server_cache[dir] = waiting
  M.ruby_lsp_probe(dir, function(runnable)
    -- 🚨 待っている間に判定が書き換わっていたら、この結果も、待っていた呼び出しも捨てる (結果を使わない理由は
    --    M.ruby_server_cache の 🚨)。待っていた呼び出しを今の判定で呼び直さない。書き換えた経路が開いている
    --    バッファを全部引き直しているので (repull_root_dirs)、二度目になる。しかも固まったプローブの結果は
    --    打ち切りまで遅れて届くので、引き直しで attach したサーバを利用者がその間に止めていると、起こし直す
    --    (実測 2027-01-01: 固まったプローブ → :RubyLspReset → ruby_lsp が attach → 手で停止 → 0.8 秒後に起き直した)。
    if M.ruby_server_cache[dir] ~= waiting then return end
    local server = runnable and "ruby_lsp" or "solargraph"
    M.ruby_server_cache[dir] = server
    for _, waiter in ipairs(waiting) do waiter(server) end
  end)
end

-- want が担当サーバのときだけ on_dir を呼ぶ (呼ばなければ attach しない)。root は lspconfig
-- 既定の root_markers と同じ { Gemfile, .git } で決めるが、**ruby_lsp を選ぶのは root が git repo
-- の root そのものであるときだけ**。
--
-- 🚨 vim.fs.root は marker を順に、それぞれ上方向へ全探索する (runtime の fs.lua)。Gemfile が
--    先頭なので「一番近い Gemfile」が勝ち、近い .git は見られない。gem は自分の Gemfile を
--    同梱していることがあり (実測 2026-09-08: ubiregi-server の vendor/bundle 配下に 156 件、
--    rbenv 3.1.6 の gems 配下に 152 件)、そのソースへ gd で飛ぶと **その gem のディレクトリが
--    root** になる (実測: vendor/.../gems/json-2.3.1/lib/json.rb → root=json-2.3.1)。
--    ruby-lsp は root へ composed bundle (.ruby-lsp/) を掘って bundle install を走らせるので、
--    vendor ツリーや rbenv の gems ツリーへの書き込みとネットワークが発生する。
--    solargraph は PATH のバイナリ 1 本で何も書かないので、repo の外はそちらに任せる。
--    (monorepo のサブ project は **その Gemfile のディレクトリが root のまま solargraph** になる。
--     repo root へ丸めているのではない。allowlist 時代も全 project が solargraph だったので退行ではない)
--
-- root が gem のチェックアウトか。**「root が git repo の root か」だけでは gem を弾けない**。
-- 🚨 bundler は `git:` 指定の gem を **clone** するので、チェックアウト先に `.git` が実在し、
--    Gemfile も同梱している → `dir == git_root` が成立してゲートを通る。
--    実測 2026-09-09: `~/.rbenv/versions/*/lib/ruby/gems/*/bundler/gems/*` と
--    `~/src/ubiregi-server/vendor/bundle/ruby/*/bundler/gems/*` の **21/21 件**が
--    `.git` と `Gemfile` を両方持つ。うち axlsx-d6a4a9cd21a2 は上位の .ruby-version (3.1.6) に
--    解決されるためプローブも rc=0 で通り、ruby_lsp が gem ディレクトリを root に選んでいた。
--    そこは Gemfile.lock が無いので ruby-lsp は exit 78 で死に、フォールバックの通知が
--    **「vendor ツリーで bundle install しろ」という嘘**を出す。Gemfile.lock を持つ git gem なら
--    今度は .ruby-lsp/ を掘って bundle install が走る (setup_bundler.rb の raise が mkpath より
--    前にあるおかげで助かっているだけで、ゲートが止めているのではない)。
-- パスに `gems` セグメントがあるものを外す。gem のツリーは rubygems も bundler も必ず
-- `.../gems/<name>-<version>/` の形を通るので、この 1 条件で両方に効く。
-- 誤って弾いた場合の劣化は solargraph (従来の挙動) で、壊れるより安い。
--: (string) -> boolean
function M.is_gem_checkout(dir)
  for seg in vim.gsplit(dir or "", "/", { plain = true }) do
    if seg == "gems" then return true end
  end
  return false
end

-- root と、root の場所だけで決まる分の判定 (gem のチェックアウト・git root の外は solargraph)。
-- server を入れずに返したら、担当は root ごとの判定 (M.ruby_server_resolve) が決める。
-- :RubyLspInfo も同じ関数を呼んで内訳を出す。表示側が式を写すと、片方だけ変えたときに
-- **「なぜそう選ばれたか」の説明だけが嘘になる** ため。
-- ここではプローブを起こさず、判定も書かない (報告が観測対象を変えるのを避ける)。
--   opts.explain : 表示用の内訳 (root ごとの判定の今の値 / gemfile / reason) も詰める。
--                  ファイルを開く経路では渡さない (その経路は M.ruby_server_resolve で判定を引く)
--: (string|integer, table?) -> table
function M.ruby_root_decision(target, opts)
  opts = opts or {}
  local dir = vim.fs.root(target, { "Gemfile", ".git" })
  if not dir then
    return { reason = "root が決まらない (上方向に Gemfile も .git も無い)" }
  end
  local git_root = vim.fs.root(target, { ".git" })
  local d = { root = dir, git_root = git_root }
  if M.is_gem_checkout(dir) then
    d.server = "solargraph"
    d.reason = "root が gem のチェックアウト (パスに gems セグメントがある)"
    return d
  end
  if dir ~= git_root then
    d.server = "solargraph"
    d.reason = "root が git repo の root ではない (Gemfile 同梱の gem など)"
    return d
  end
  if not opts.explain then return d end
  local known = M.ruby_server_cache[dir]
  d.cached = type(known) == "string"
  if not d.cached then
    d.reason = known and "判定中 (ruby-lsp が起動できるかを確かめている)"
      or "未判定 (この root のバッファをまだ開いていない)"
    return d
  end
  d.server = known
  d.gemfile = M.has_gemfile(dir)
  if d.server == "ruby_lsp" then
    d.reason = "Gemfile があり、この project の ruby で ruby-lsp が起動できた"
  elseif d.gemfile then
    d.reason = "Gemfile はあるが、この project の ruby で ruby-lsp を起動できなかった"
  else
    d.reason = "root に Gemfile が無い"
  end
  return d
end

-- Ruby の 2 サーバの root_dir が呼ばれた回数。M.ruby_reset が、nvim が開いているバッファを引き直したかを見る
local ruby_root_dir_calls = 0

local function ruby_root_dir(want)
  return function(bufnr, on_dir)
    ruby_root_dir_calls = ruby_root_dir_calls + 1
    local name = vim.api.nvim_buf_get_name(bufnr)
    local target = name ~= "" and name or bufnr
    local ok, d = pcall(M.ruby_root_decision, target)
    if not ok then
      -- error を上へ抜かさない (理由は M.ruby_lsp_probe の 🚨)。どちらのサーバも attach しなくなるので知らせる
      local where = name ~= "" and name or ("名前の無いバッファ %d"):format(bufnr)
      vim.notify_once(("Ruby の LSP サーバを選べませんでした。%s の root を決める処理が失敗しました: %s"):format(where, d),
        vim.log.levels.WARN)
      return
    end
    if not d.root then return end
    local function attach(server)
      if server ~= want then return end
      -- プローブの結果を待ってから呼ばれることがある。その間にバッファが閉じられた・このサーバが
      -- 止められた (vim.lsp.enable(name, false)) なら起こさない。nvim は on_dir を受けた時点の
      -- 状態を見ずにサーバを起こす (runtime lsp.lua の lsp_enable_callback)。
      if not vim.api.nvim_buf_is_loaded(bufnr) or not vim.lsp.is_enabled(want) then return end
      on_dir(d.root)
    end
    if d.server then return attach(d.server) end
    M.ruby_server_resolve(d.root, attach)
  end
end

-- :RubyLspInfo が出す行。**表示の組み立てだけ**を持ち、判定は M.ruby_root_decision に任せる
-- (テストがこの返り値を読めるよう、print でなく行の配列を返す)。
--: (integer) -> string[]
function M.ruby_info_lines(bufnr)
  local name = vim.api.nvim_buf_get_name(bufnr)
  local d = M.ruby_root_decision(name ~= "" and name or bufnr, { explain = true })
  local attached = {}
  for _, n in ipairs({ "ruby_lsp", "solargraph" }) do
    for _, c in ipairs(vim.lsp.get_clients({ bufnr = bufnr, name = n })) do
      table.insert(attached, ("%s (id=%d)"):format(c.name, c.id))
    end
  end
  local env = M.ruby_env()
  return {
    "Ruby の LSP サーバ選択 (root ごとに 1 回判定してキャッシュ)",
    "  root      : " .. tostring(d.root),
    "  git root  : " .. tostring(d.git_root),
    "  Gemfile   : " .. (d.gemfile == nil and "-" or (d.gemfile and "あり" or "なし")),
    "  選択      : " .. tostring(d.server),
    "  理由      : " .. tostring(d.reason),
    "  キャッシュ: " .. (d.cached and "済み (:RubyLspReset で捨てる)" or "未"),
    "  attach 中 : " .. (#attached > 0 and table.concat(attached, ", ") or "なし"),
    "  RBENV_VERSION : " .. ("%q (project の .ruby-version を優先させるため空にする)"):format(env.RBENV_VERSION),
    "  mason bin : PATH から除外済み (" .. M.mason_bin() .. ")",
  }
end

-- gem を入れた / bundle を直した後に選び直す。
-- 🚨 キャッシュを捨てて attach し直すだけでは足りない。nvim の can_start は **root_dir を評価
--    しない** (runtime lsp.lua の can_start は filetypes と config の妥当性しか見ない) ので、
--    既に attach 済みの solargraph は「もう選ばれない」ことを検出できずに残り、新しく起動する
--    ruby_lsp と二重 attach = rubocop の診断が二重に出る。**先に止めてから**選び直す。
--    止め方は :help lsp-restart の作法 (vim.lsp.enable(name, false) → true)。
-- 🚨 止まるのを壁時計で待たない。「Ruby のクライアントが 0 になったか」を上限つきでポーリングする。
--: (table?) -> boolean
function M.ruby_reset(deps)
  deps = deps or {}
  local enable = deps.enable or vim.lsp.enable
  local wait = deps.wait or vim.wait
  local running = deps.running or function()
    return #vim.lsp.get_clients({ name = "ruby_lsp" }) + #vim.lsp.get_clients({ name = "solargraph" })
  end
  local reattach = deps.reattach or repull_root_dirs
  local names = { "ruby_lsp", "solargraph" }
  enable(names, false)
  local gone = wait(2000, function() return running() == 0 end, 50) and true or false
  -- 🚨 キャッシュを捨てるのは**止め終わった後**。先に捨てると、停止で走る on_exit が
  --    「空にしたばかりのキャッシュ」へ solargraph を書き戻し、選び直すコマンドがその root を
  --    固定してしまう。stopping の判定 (M.ruby_lsp_fallback_reason) と二重の守りにする
  --    — あちらが nvim の private フィールドに依存しているため、順序でも塞いでおく。
  M.ruby_server_cache = {}
  local pulled = ruby_root_dir_calls
  enable(names, true)
  -- 🚨 開いているバッファの root_dir を、ここで必ず引き直す。vim.lsp.enable(names, true) が既存のバッファを
  --    引き直すのは、VimEnter の後か、FileType の autocmd の中から呼ばれたときだけ (runtime lsp.lua の
  --    lsp.enable)。起動の途中 (`-c`・起動時に回る予約) の :RubyLspReset では引き直されず、開いている Ruby の
  --    バッファにどちらのサーバも attach しない (実測 2027-01-01)。reset の前から結果を待っていた呼び出しにも
  --    頼れない (M.ruby_server_resolve が捨てる)。
  -- 🚨 nvim が引き直したかは、上の条件を写さず、root_dir が呼ばれたかで見る。条件は nvim の内部のもので、
  --    写すと、変わったときに引き直しが無くなるか二重になる。Ruby のバッファが 1 つも無いと root_dir は
  --    呼ばれないので、VimEnter の後でももう 1 回引き直す。ほかの filetype のバッファが判定を引き直すだけで、
  --    起きているクライアントはそのまま使われる。
  if ruby_root_dir_calls == pulled then reattach() end
  return gone
end

-- gopls は通常 nvim-lspconfig の root_dir をそのまま使う。dotfiles の module 内だけは
-- git common dir が ~/dotfiles と同じ場合に限り checkout / worktree の toplevel へ丸め、
-- before_init で client ごとの workspace folders と GOWORK を渡す。
local gopls_root_markers = { "go.work", "go.mod", ".git" }
M.gopls_default_root_dir = nil
M.gopls_workspace_requests = {}

local function path_is_within(path, dir)
  if type(path) ~= "string" or type(dir) ~= "string" or path == "" or dir == "" then return false end
  if path == dir then return true end
  local prefix = dir:sub(-1) == "/" and dir or dir .. "/"
  return path:sub(1, #prefix) == prefix
end

local function is_direct_child(path, parent)
  if not path_is_within(path, parent) or path == parent then return false end
  local relative = path:sub(#parent + 2)
  return relative ~= "" and not relative:find("/", 1, true)
end

-- 純関数: src 直下の module directory だけを重複なし・安定順で返す。
-- module_dirs はファイルシステム層が go.mod を確認した候補を渡す。
function M.gopls_module_folders(root, module_dirs)
  if type(root) ~= "string" or root == "" or type(module_dirs) ~= "table" then return {} end
  local src = root:gsub("/+$", "") .. "/src"
  local seen, folders = {}, {}
  for _, dir in ipairs(module_dirs) do
    if type(dir) == "string" and is_direct_child(dir, src) and not seen[dir] then
      seen[dir] = true
      table.insert(folders, dir)
    end
  end
  table.sort(folders)
  return folders
end

-- 純関数: 同じ git common dir の dotfiles module 内でだけ workspace を有効にする。
-- root / file / common dir / module_dirs はすべて実パス化済みの入力。
function M.gopls_workspace_decision(root, file, common_dir, dotfiles_common_dir, module_dirs)
  if type(common_dir) ~= "string" or common_dir == "" or common_dir ~= dotfiles_common_dir then return nil end
  local folders = M.gopls_module_folders(root, module_dirs)
  if #folders == 0 then return nil end
  local in_module = false
  for _, folder in ipairs(folders) do
    if path_is_within(file, folder) then
      in_module = true
      break
    end
  end
  if not in_module then return nil end
  return { root_dir = root, folders = folders }
end

local function canonical_existing_dir(path)
  if type(path) ~= "string" or path == "" then return nil end
  return vim.uv.fs_realpath(path)
end

local function canonical_file_path(path)
  if type(path) ~= "string" or path == "" then return nil end
  local absolute = vim.fn.fnamemodify(path, ":p")
  local real = vim.uv.fs_realpath(absolute)
  if real then return real end
  local parent = canonical_existing_dir(vim.fs.dirname(absolute))
  if parent then return vim.fs.normalize(parent .. "/" .. vim.fs.basename(absolute)) end
  return vim.fs.normalize(absolute)
end

local function read_git_common_dir(root)
  local result = vim.system({ "git", "rev-parse", "--git-common-dir" }, { cwd = root, text = true }):wait(250)
  if not result or result.code ~= 0 then error("git rev-parse --git-common-dir failed") end
  local path = (result.stdout or ""):gsub("%s+$", "")
  if path == "" then error("git rev-parse --git-common-dir returned no path") end
  if path:sub(1, 1) ~= "/" then path = root .. "/" .. path end
  local real = canonical_existing_dir(path)
  if not real then error("git common dir could not be resolved") end
  return real
end

function M.gopls_workspace_modules_for_root(root)
  local src = root .. "/src"
  local src_stat = vim.uv.fs_stat(src)
  if not src_stat then return {} end
  if src_stat.type ~= "directory" then error("src is not a directory") end
  local scan, scan_err = vim.uv.fs_scandir(src)
  if not scan then error(scan_err or "could not enumerate src") end
  local modules = {}
  while true do
    local name, kind = vim.uv.fs_scandir_next(scan)
    if not name then break end
    if kind == "directory" and name:sub(1, 1) ~= "." then
      local dir = src .. "/" .. name
      local go_mod = vim.uv.fs_stat(dir .. "/go.mod")
      if go_mod and go_mod.type == "file" then
        local real = canonical_existing_dir(dir)
        if not real then error("module directory could not be resolved") end
        table.insert(modules, real)
      end
    end
  end
  table.sort(modules)
  return modules
end

-- ファイルシステム / subprocess 層。root_dir callback から pcall され、失敗時は既定 root に戻る。
function M.gopls_workspace_for_buffer(bufnr)
  local file = canonical_file_path(vim.api.nvim_buf_get_name(bufnr))
  if not file then return nil end
  local git_root = vim.fs.root(file, ".git")
  if not git_root then return nil end
  git_root = canonical_existing_dir(git_root)
  if not git_root then error("git root could not be resolved") end
  local modules = M.gopls_workspace_modules_for_root(git_root)
  local candidate = false
  for _, dir in ipairs(modules) do
    if path_is_within(file, dir) then candidate = true; break end
  end
  if not candidate then return nil end

  local dotfiles = canonical_existing_dir(vim.fn.expand("~/dotfiles"))
  if not dotfiles then return nil end
  local common_dir = read_git_common_dir(git_root)
  local dotfiles_common_dir = read_git_common_dir(dotfiles)
  return M.gopls_workspace_decision(git_root, file, common_dir, dotfiles_common_dir, modules)
end

local function queue_gopls_request(root, decision)
  local request = { decision = decision }
  local queue = M.gopls_workspace_requests[root]
  if not queue then
    queue = {}
    M.gopls_workspace_requests[root] = queue
  end
  table.insert(queue, request)
  return request
end

local function peek_gopls_request(root)
  local queue = root and M.gopls_workspace_requests[root]
  return queue and queue[1] or nil
end

local function consume_gopls_request(root, request)
  local queue = root and M.gopls_workspace_requests[root]
  if not queue then return end
  if request then
    for index, queued in ipairs(queue) do
      if queued == request then table.remove(queue, index); break end
    end
  else
    table.remove(queue, 1)
  end
  if #queue == 0 then M.gopls_workspace_requests[root] = nil end
end

-- root_dir callback は nvim が config を複製する前に呼ばれる。ここでは root だけを返し、
-- M.servers.gopls / vim.lsp.config.gopls の共有 settings は書き換えない。
function M.gopls_root_dir(bufnr, on_dir)
  local fallback
  local default_root = M.gopls_default_root_dir
  local fallback_ok = pcall(function()
    if type(default_root) == "function" then
      default_root(bufnr, function(root) fallback = root end)
    else
      fallback = vim.fs.root(bufnr, gopls_root_markers)
    end
  end)
  if not fallback_ok or not fallback then
    local marker_ok, marker_root = pcall(vim.fs.root, bufnr, gopls_root_markers)
    fallback = marker_ok and marker_root or nil
  end

  local decision
  local decision_ok, found = pcall(M.gopls_workspace_for_buffer, bufnr)
  if decision_ok and type(found) == "table" and type(found.root_dir) == "string"
    and type(found.folders) == "table" and #found.folders > 0 then
    decision = found
  end
  local root = decision and decision.root_dir or fallback
  if not root then on_dir(nil); return end

  local request = queue_gopls_request(root, decision)
  on_dir(root)
  -- on_dir は先に start_config を予約する。再利用された client で使われなかった request が、後の
  -- バッファの before_init に漏れないよう後片付けする (起動する client は同期的に消費する)。
  vim.schedule(function() consume_gopls_request(root, request) end)
end

local function lsp_workspace_folders(paths)
  local folders = {}
  for _, path in ipairs(paths) do
    table.insert(folders, { uri = vim.uri_from_fname(path), name = vim.fs.basename(path) })
  end
  return folders
end

-- init params と config は client ごとの複製。workspaceFolders の配列は client.workspace_folders
-- と共有されるため、配列自体を置き換えず中身を差し替える。
function M.gopls_before_init(params, config)
  if type(config) ~= "table" then return end
  local root = config and config.root_dir
  local request = peek_gopls_request(root)
  local folders
  if request then
    consume_gopls_request(root, request)
    local decision = request.decision
    if not decision then return end
    local ok
    ok, folders = pcall(lsp_workspace_folders, decision.folders)
    if not ok or type(params) ~= "table" or type(config.settings) ~= "table" then return end
    config._dotfiles_gopls_workspace = true
  elseif config._dotfiles_gopls_workspace then
    if type(params) ~= "table" then return end
    local ok, discovered = pcall(function()
      local modules = M.gopls_workspace_modules_for_root(root)
      local paths = M.gopls_module_folders(root, modules)
      if #paths == 0 then error("dotfiles workspace has no module folders") end
      return lsp_workspace_folders(paths)
    end)
    if ok then
      folders = discovered
    else
      folders = type(config.workspace_folders) == "table" and vim.deepcopy(config.workspace_folders) or {}
    end
  else
    return
  end
  if type(folders) ~= "table" then return end

  local current = params.workspaceFolders
  if type(current) ~= "table" then current = {} end

  if request then
    local gopls_settings = config.settings.gopls
    if type(gopls_settings) ~= "table" then
      gopls_settings = {}
      config.settings.gopls = gopls_settings
    end
    local env = gopls_settings.env
    if type(env) ~= "table" then
      env = {}
      gopls_settings.env = env
    end
    env.GOWORK = "off"
  end

  for index = #current, 1, -1 do current[index] = nil end
  for index, folder in ipairs(folders) do current[index] = folder end
  params.workspaceFolders = current
  -- Client:_restart() は root_dir を通らずに lsp.start(self.config) を呼ぶ。client 固有の印で
  -- dotfiles workspace と判定して module を再列挙し、実効 folders を次回の再起動にも残す。
  config.workspace_folders = current
end

local function workspace_folders_contain(config_folders, client_folders)
  for _, config_folder in ipairs(config_folders) do
    local found = false
    for _, client_folder in ipairs(client_folders or {}) do
      if config_folder.uri == client_folder.uri then
        found = true
        break
      end
    end
    if not found then return false end
  end
  return true
end

-- nvim 0.12.0 の reuse_client_default は vim/lsp.lua の local で呼べないので、dotfiles の判定が無い
-- バッファ用に同じ条件 (workspace folder の包含) をここに写す。内部 API (_get_workspace_folders) が
-- 版の更新で消えたら、呼び出し元の pcall で「再利用しない」に倒れる (client が増えるだけで壊れない)。
local function gopls_reuse_client_default(client, config)
  local get_folders = vim.lsp._get_workspace_folders
  local config_folders = get_folders(config.workspace_folders or config.root_dir)
  if not config_folders or not next(config_folders) then
    local client_config_folders = get_folders(client.config.workspace_folders or client.config.root_dir)
    return not client_config_folders or not next(client_config_folders)
  end
  return workspace_folders_contain(config_folders, client.workspace_folders)
end

-- dotfiles の workspace folders は src/<module> 群で root_dir (toplevel) を含まないので、判定がある
-- バッファはその folders の包含で比べる。それ以外の Go ファイルは nvim の既定と同じ判定に従う。
function M.gopls_reuse_client(client, config)
  local ok, reusable = pcall(function()
    if client.name ~= config.name or (client.is_stopped and client:is_stopped()) then return false end
    local request = peek_gopls_request(config.root_dir)
    local decision = request and request.decision
    local can_reuse
    if decision then
      local expected = lsp_workspace_folders(decision.folders)
      can_reuse = #expected > 0 and workspace_folders_contain(expected, client.workspace_folders)
    else
      can_reuse = gopls_reuse_client_default(client, config)
    end
    if can_reuse and request then consume_gopls_request(config.root_dir, request) end
    return can_reuse
  end)
  return ok and reusable or false
end

M.servers = {
  -- ruby-lsp / solargraph とも rbenv に gem install したものを PATH 経由で使う。
  -- 整形は ruby-lsp 内蔵の formatter (lspconfig 既定 init_options.formatter = "auto" が bundle の
  -- rubocop を検出) が担うので、solargraph と同じく <leader>F の lsp_format="fallback" で効く。
  ruby_lsp = {
    root_dir = ruby_root_dir("ruby_lsp"),
    -- lspconfig の lsp/ruby_lsp.lua と同形 (cmd は関数のまま) だが、**env を渡すために上書きする**。
    -- 🚨 cmd が関数のとき nvim は cmd_env / cmd_cwd を使わない。runtime client.lua は
    --    `if type(config.cmd) == 'function' then self.rpc = config_cmd(dispatchers, config)` と
    --    分岐し、spawn params (cwd / env / detached) を渡すのは table の枝だけ。関数の枝では
    --    それらは関数側の責任になる。実測 2026-09-09 (nvim 0.11.5、偽 ruby-lsp に env を吐かせた):
    --    この形で子プロセスに RBENV_VERSION="" と mason を除いた PATH が届き、cwd も root になる。
    -- 🚨 cmd_cwd を先に見るのは lspconfig の reuse_client が config.cmd_cwd を書くため。落とすと
    --    cwd が変わり → rbenv が読む .ruby-version が変わり → 走る ruby が無言で変わる。
    -- 🚨 cmd を table 形式にしない。_nviminit.lua の enable_available は
    --    `type(cmd) ~= "table" or executable(cmd[1]) == 1` で enable 対象を決めており、table に
    --    すると「PATH に shim があるか」の判定に入る (shim はどれか 1 つの ruby にあれば存在する
    --    ので、この判定は Ruby では意味を持たない)。
    cmd = function(dispatchers, config)
      return vim.lsp.rpc.start({ "ruby-lsp" }, dispatchers, {
        cwd = config and (config.cmd_cwd or config.root_dir),
        env = M.ruby_env(),
      })
    end,
    -- プローブは起動の証明にならないので (上の 🚨)、落ちたら solargraph へ倒す。
    -- ここは fast event context なので判断も通知も vim.schedule の中でやる。
    on_exit = function(code, signal, client_id)
      local c = vim.lsp.get_client_by_id(client_id)
      -- root_dir は on_dir が渡した文字列そのもの (runtime client.lua が `root_dir =
      -- config.root_dir` で素通しする) なので、M.ruby_server_cache の鍵と一致する。
      local root = c and c.root_dir
      -- 意図した停止 (:LspStop / :RubyLspReset / nvim 終了) かは Client._is_stopping で見る。
      -- private だが、code / signal からは区別できない (上の 🚨)。nvim を上げたときに
      -- 消えていないかは tests/nvim/lsp_ruby_server_select_check.lua が runtime を静的に pin する。
      local stopping = (c and c._is_stopping) and true or false
      vim.schedule(function() M.ruby_lsp_failed(root, code, signal, nil, stopping) end)
    end,
    -- 索引から外すパス。ruby-lsp の server.rb (process_indexing_configuration) が
    -- initializationOptions.indexing を camelCase → snake_case に直して
    -- RubyIndexer::Configuration#apply_config へ渡す。
    -- 既定で外れているものはここに書かない: vendor/bundle (Bundler.settings["path"] から自動生成)、
    -- トップレベルの tmp / node_modules / sorbet、dotdir 全般 (include が Dir.glob("*") 起点なので
    -- .claude/worktrees 等は最初から入らない)、`*_test.rb` / `*_spec.rb` / fixtures。
    -- ここに書くのは **入れ子** と **BUNDLE_PATH を設定していない repo** のための保険で、
    -- 実測 2026-09-08 (ubiregi-server): 既定で 18468/18478 件が既に外れており、
    -- 追加で外れるのは 10 件 (vendor/embedded_gem)。索引時間の主因は project でなく gem 側。
    init_options = {
      indexing = {
        excludedPatterns = {
          "**/vendor/**/*.rb",
          "**/node_modules/**/*.rb",
          "**/tmp/**/*.rb",
          "**/coverage/**/*.rb",
        },
      },
    },
  },
  -- solargraph は PATH のバイナリを直接使う (useBundler=false)。project の Gemfile 側
  -- solargraph を bundle exec で使いたい場合のみ true にする (Gemfile に無い project では起動失敗)。
  -- formatting=true は coc-settings の solargraph.formatting: true を踏襲 (これが無いと Ruby の
  -- <leader>F/:Format が lsp_format fallback 先の solargraph 既定 off で no-op になる)。
  -- 🚨 PATH 側が >= 0.56 で project の bundle が < 0.54.2 を pin していると無限ループする:
  --   0.56 は gem doc のキャッシュを `solargraph cache <gem>` の子プロセスへ投げる際 (library.rb の
  --   cache_next_gemspec) GEM_HOME を project の bundle へ書き換えるため、子は bundle 側の古い
  --   solargraph を起動する。0.52 に cache サブコマンドは無く即死するが親は exit status を見ず、
  --   同じ gem を選び直して毎秒 spawn し続ける (CPU 60% と "Caching gem" 通知が出っぱなし)。
  --   回避はその project の bundle の solargraph を >= 0.54.2 に上げること。
  -- 🚨 filetypes に eruby を足さない (lspconfig 既定は { "ruby" }、ruby_lsp は { "ruby", "eruby" })。
  --   つまり solargraph を選んだ project の .erb には**どのサーバも attach しない**。
  --   受け入れる判断であって見落としではない: solargraph に ERB のパーサは無く (0.60.2 の lib/ を
  --   走査しても ERB を使っているのは自分のドキュメント HTML 生成 page.rb だけ)、.erb を Ruby として
  --   渡すと先頭の `<` で構文エラーになる (実測 2026-09-09: `ruby -c` が rc=1 /
  --   "syntax error, unexpected '<'")。足すと補完も定義ジャンプも増えないまま、ファイル全体に
  --   偽の診断が出る。
  --   再評価の trigger: solargraph が ERB を受けるようになったとき、または .erb で補完が要ると
  --   言われたとき (そのときの解は「その project の ruby に ruby-lsp を入れる」= ruby_lsp を選ばせる
  --   ことで、eruby を solargraph へ渡すことではない)。issues/337 の 2。
  solargraph = {
    settings = { solargraph = { useBundler = false, diagnostics = true, formatting = true } },
    root_dir = ruby_root_dir("solargraph"),
  },
  ts_ls = {
    settings = {
      typescript = { inlayHints = ts_js_inlay_hints },
      javascript = { inlayHints = ts_js_inlay_hints },
    },
  },
  gopls = {
    -- PATH 先頭の bin/gopls は Claude Code 用。nvim は mason の実体を絶対パスで起動し、
    -- server_binary_available() も同じパスで有無を見る (shim が未導入を隠さないように)。
    cmd = { M.mason_bin() .. "/gopls" },
    root_dir = M.gopls_root_dir,
    before_init = M.gopls_before_init,
    reuse_client = M.gopls_reuse_client,
    settings = { gopls = { hints = {
      parameterNames = true,
      assignVariableTypes = true,
      constantValues = true,
      functionTypeParameters = true,
      rangeVariableTypes = true,
      compositeLiteralTypes = true,
      compositeLiteralFields = true,
    } } },
  },
  pyright = {
    settings = { python = { analysis = { inlayHints = {
      variableTypes = true,
      functionReturnTypes = true,
      callArgumentNames = true,
    } } } },
  },
  -- nvim-lspconfig (rolling) の terraformls.lua on_attach は nvim 0.12 専用の
  -- vim.lsp.codelens.enable を無条件呼びし、0.11 では ON_ATTACH_ERROR が出るため、存在ガード付き
  -- on_attach で丸ごと上書きする (元の on_attach は該当 1 行のみなので機能欠落なし)。
  -- nvim 0.12+ へ上げたら削除してよい。
  terraformls = {
    on_attach = function(_, bufnr)
      if vim.lsp.codelens.enable then
        vim.lsp.codelens.enable(true, { bufnr = bufnr })
      end
    end,
  },
}

-- 使用サーバの単一真実源: lspconfig 名 → mason パッケージ名。
--   - enable (_nviminit.lua の vim.lsp.enable) は key (lspconfig 名) を使う
--   - バイナリ導入 (mason-tool-installer) は value (mason パッケージ名) を使う
-- 新サーバはここへ 1 行足せば enable と導入の両方に効く。
-- coc の LSP 系 extension (tsserver/eslint/pyright/go/solargraph/html/css/json/yaml/sh/docker/tailwind/sql) を踏襲。
-- Ruby だけは project ごとに ruby_lsp / solargraph を出し分ける (両方ここに載せ、M.servers の root_dir で排他)。
-- 意図的に移行しなかった coc 機能 (欠落ではなく意図した縮退。パリティ台帳としてここに明記):
--   - spell-checker / 色プレビュー / markdownlint / swagger (ユーザー確認済み。必要時に cspell(nvim-lint) / nvim-colorizer / markdownlint(nvim-lint) を足す)
--   - coc-html-css-support (HTML 内の CSS クラス名補完): ネイティブに直等価なし。html/cssls で部分カバー
--   - <C-s> range-select (coc-range-select): treesitter incremental_selection 等で代替可 (未設定)
--   - <C-f>/<C-b> の float スクロール: 0.11 は hover 窓を再フォーカスしてスクロールできるため未マップ
-- 値が false のサーバは mason で入れない (enable はする)。ruby_lsp がそれで、実体は rbenv 側の
-- gem を PATH 経由で使う (理由は上の 🚨 を参照)。mason へ渡すのは M.mason_packages()。
-- 注意: このテーブルの参照元は _nviminit.lua の enable_available (キー) と、
-- mason-tool-installer の ensure_installed (M.mason_packages())。
M.server_packages = {
  ts_ls = "typescript-language-server",
  eslint = "eslint-lsp",
  pyright = "pyright",
  gopls = "gopls",
  ruby_lsp = false, -- mason では入れない (rbenv の gem を使う)
  solargraph = "solargraph",
  html = "html-lsp",
  cssls = "css-lsp",
  jsonls = "json-lsp",
  yamlls = "yaml-language-server",
  bashls = "bash-language-server",
  dockerls = "dockerfile-language-server",
  tailwindcss = "tailwindcss-language-server",
  sqlls = "sqlls",
  terraformls = "terraform-ls", -- vim-terraform 置換 (2026-07): 補完/診断/hover を terraform-ls に委譲
}

-- server_binary_available は「そのサーバの実行ファイルが在るか」を返す。
--
-- 🚨 **`enable_available` (_nviminit.lua) と同じ述語を使う**。
-- 判定を `_nviminit.lua` にだけ置き、`lsp.lua` が `vim.lsp.is_enabled` を
-- 「起動しうるか」の proxy として読むと、proxy が成り立つのは
-- **cmd が table のサーバに限る**ので、依存が 2 ファイルに跨ったまま暗黙になる。
--
-- 🚨 **cmd が関数のサーバは判定できないので true を返す** (ruby_lsp / ts_ls / eslint /
-- html / cssls / jsonls / yamlls / tailwindcss)。呼び出し側はこれを「起動する」ではなく
-- 「**起動しないとは言えない**」として扱うこと。
function M.server_binary_available(name, deps)
  deps = deps or {}
  local configs = deps.lsp_config or vim.lsp.config
  local executable = deps.executable or vim.fn.executable
  -- configs[name] は 1 回だけ引く。enable する前の vim.lsp.config は引くたびに設定を解決し直す
  -- (rtp の lsp/<name>.lua を探して読み込み、上書きと合成する。結果を持つのは enable した後だけ)
  local config = configs and configs[name]
  local cmd = config and config.cmd
  if type(cmd) ~= "table" then return true end
  -- gopls の config.cmd[1] は M.mason_bin() .. "/gopls"。PATH 上の Claude shim だけでは
  -- Mason の gopls が未導入という判定を通さない。
  return executable(cmd[1]) == 1
end

-- mason-tool-installer へ渡すパッケージ名。false のサーバ (mason 管理外) を落とす。
-- フィルタをテーブルの隣に置くのは、_nviminit.lua 側で書くと「false を渡さない」規則が
-- 参照側へ散り、サーバを足すときに片方だけ更新される形になるため。
function M.mason_packages()
  local pkgs = {}
  for _, pkg in pairs(M.server_packages) do
    if pkg then table.insert(pkgs, pkg) end
  end
  table.sort(pkgs) -- pairs の順は不定。ensure_installed の並びを安定させる
  return pkgs
end

-- 索引などの進捗 (LSP の $/progress)。ruby-lsp は大きな Rails project で数分かかることがあり、
-- 表示が無いと「押しても無反応」に見える (実測 2026-09-08: ubiregi-server の初回索引で
-- ruby-lsp が CPU 100% のまま 10 分以上、その間 gd の応答が返らなかった)。
-- 🚨 vim.lsp.status() は client.progress (vim.ringbuf) を **pop しながら** 読むので、
--    1 回の再描画で 2 回呼ぶと 2 回目は必ず空になる。呼ぶのはこの autocmd の中だけにして、
--    結果を保持する。statusline 側は M.progress_status() で保持した文字列を読むこと。
local progress_text = ""
-- 実際に statusline へ出している文字列。変わったときだけ再描画する (下記 refresh)

-- 実行中の要求 (LspRequest)。索引と違い $/progress は飛ばないので、こちらは自分で組む。
-- ruby-lsp の references は毎回ワークスペース全体を Prism で再パースするため、大きな Rails
-- project では 10 秒級かかる (実測 2026-09-08 ubiregi-server: references 11.2s。うち parse が
-- 7.0s で、その 88% が vendor/bundle の 18468 ファイル)。速くはできないので、せめて
-- 「押したのに何も起きない」に見えないようにする。
local pending = {} -- "client_id:request_id" -> ラベル
local shown = ""   -- いま statusline に出ている文字列

-- 索引 (progress) を優先する: 索引中はどのみち要求が返らないので、原因の方を出す。
local function compute()
  if progress_text ~= "" then return progress_text end
  local label
  for _, l in pairs(pending) do
    label = label or l
  end
  return label and ("LSP: " .. label) or ""
end

-- 🚨 表示が変わったときだけ redrawstatus を呼ぶ。lualine の statusline は関数評価なので、
--    再描画のたびに lualine_c の relative_path_from_git_root が走り、その中の vim.fs.root が
--    上方向へ fs_stat を撃つ。索引中の $/progress は高頻度で飛ぶので、無条件に呼ぶと
--    「通知 1 本 = 全ウィンドウの statusline 再評価」になる。
local function refresh()
  local text = compute()
  if text == shown then return end
  shown = text
  vim.cmd.redrawstatus()
end

-- statusline から読む。vim.lsp.status() を直接呼ばせないための入口。
function M.progress_status()
  return shown
end

-- <C-k> (参照一覧) の振り分け。Ruby の **メソッド / ローカル**だけ ripgrep へ回し、
-- 定数・クラスと Ruby 以外は LSP の references を使う。
--
-- 🚨 ruby-lsp の references は索引を使わない。requests/references.rb:63 が索引の除外設定を
--    無視した生の `Dir.glob(workspace/**/*.rb)` で全ファイルを毎回 Prism で再パースする。
--    索引 (ruby_indexer の Entry) が持っているのは**宣言だけ**で、呼び出し側の逆引きが無いため。
--    しかもメソッドの一致条件は reference_finder.rb:285 の
--    `node.name.to_s == @target.method_name` で **名前一致だけ** (レシーバの型解析は無い) なので、
--    11 秒かけて得られる精度は単語一致の grep とほぼ変わらない。
--    実測 2026-09-08 (ubiregi-server, base_loader.rb の wrap_error):
--      LSP references 11.2s (2 回とも。キャッシュ無し) / rg -w 0.17s = 約 65 倍
--      🚨 rg の 0.17s は 2026-09-09 の追試値 (production と同条件 = ファイルタイプを絞らない)。
--      当初書いた 0.104s は再現せず、`--type ruby` で絞った条件 (0.03s) の測り残しと思われる
--      Dir.glob の対象 21148 件のうち 18468 件 (88%) が vendor/bundle
--    上流も既知 (Shopify/ruby-lsp#3051 "Find references in nvim takes about 35 seconds") で
--    **closed as not planned**。直る見込みが無いので client 側で回避する。
-- 定数・クラスを LSP に残すのは、collect_constant_references が index.resolve で名前空間を
-- 解決しており、grep より正確なため (同名の定数を別 namespace から区別できる)。
-- rg 側の欠点はコメント・文字列・シンボル (:wrap_error) も拾うこと。
-- vendor/bundle は rg が .gitignore を尊重するので自動的に外れる (~/.gitignore_global:14)。
M.ripgrep_reference_filetypes = { ruby = true, eruby = true }

-- rg の検索対象を Ruby 系のファイルに絞る。絞らないと README.md / *.yml / *.js の単純一致まで
-- 候補に出る (既定のタイプ無指定では `.md` に書かれたメソッド名が参照として並ぶ)。
-- 🚨 telescope の grep_string は **type_filter も glob_pattern も見ない** (それらを読むのは
--    live_grep 側。builtin/__files.lua の grep_string が見るのは additional_args /
--    file_encoding / hidden / word_match だけ)。type_filter を渡しても無音で無視されるので、
--    絞り込みは additional_args 経由でしか効かない。
-- rg の ruby タイプは *.rb / *.rbw / *.gemspec / .irbrc / Gemfile / Rakefile / config.ru
-- (rg 14.1.0 の --type-list)。lib/tasks/*.rake と *.jbuilder はそこに無いので足す。
-- 🚨 拡張子の無い実行スクリプト (bin/* / exe/*) は type では拾えないので**落ちる**。
--    rg に shebang で選ばせる手段が無いため。足りないときは <leader>K で LSP に引き直す。
M.ripgrep_reference_args = {
  "--type-add=ruby:*.rake",
  "--type-add=ruby:*.jbuilder",
  "--type=ruby",
  "--type=erb",
  "--type=haml",
  "--type=slim",
}

-- ripgrep へ回すべきカーソル下の語かを判定する。公開しているのはテストが真の出典として
-- 読めるようにするため (判定を写すと、片方だけ変えたときにテストが古い前提で緑になる)。
function M.use_ripgrep_references(filetype, word)
  if not M.ripgrep_reference_filetypes[filetype] then return false end
  if word == nil or word == "" then return false end
  -- 大文字始まり = 定数 / クラス。
  -- `::` を含む形は判定しない: Ruby バッファの iskeyword は `@,48-57,_,192-255` で `:` を含まず、
  -- <cword> は `Loaders::BaseLoader` の上でも `BaseLoader` しか返さない (実測 2026-09-08)。
  -- 判定を足しても到達せず、変異で外しても緑のままだった (= 何も守らない分岐)。
  if word:match("^%u") then return false end
  return true
end

-- 参照検索の検索範囲。**on_attach が受け取った client をそのまま使わない**:
-- キーマップは LspAttach のたびに貼り直されるので、後から attach した client の root を
-- 掴んでしまう。実例: lspconfig の solargraph の filetypes は { "ruby" } で eruby を含まず、
-- tailwindcss は { ... "erb", "eruby" ... } を含むため、.erb では **tailwind の root**
-- (postcss.config.* / tailwind.config.* の場所) が入りうる。
-- Ruby のサーバを名前で選び、無ければ repo 境界へ落とす。
--: (integer) -> string
function M.ruby_root_for(bufnr)
  for _, name in ipairs({ "ruby_lsp", "solargraph" }) do
    local c = vim.lsp.get_clients({ bufnr = bufnr, name = name })[1]
    local root = c and (c.root_dir or (c.config and c.config.root_dir))
    if root then return root end
  end
  local file = vim.api.nvim_buf_get_name(bufnr)
  return vim.fs.root(file ~= "" and file or bufnr, { ".git", "Gemfile" }) or vim.fn.getcwd()
end

-- <C-k> の行き先を **返り値で表明する**純関数。テストはこの返り値を見る。
-- 🚨 分岐をマッピングの中に埋めない: 「文字列が在るか」の静的 pin では、rg と LSP を
--    入れ替える / word_match を落とす / cwd を nvim の cwd に固定する、といった変異が
--    すべて緑で通ってしまう。
--: (string, string, string) -> table
function M.references_action(filetype, word, root)
  if not M.use_ripgrep_references(filetype, word) then
    return { route = "lsp" }
  end
  return {
    route = "ripgrep",
    search = word,
    word_match = "-w", -- 部分一致にすると別メソッドを大量に拾う
    cwd = root,
    -- 呼び出し側が持ち回るテーブルへ telescope が追記しうる (hidden / file_encoding を
    -- 渡すと additional_args に push される) ので、共有せずコピーを渡す。
    additional_args = vim.deepcopy(M.ripgrep_reference_args),
    prompt_title = ("参照 (ripgrep): %s"):format(word),
  }
end

-- 実行中を表示する要求。**ユーザーが明示的に起こす操作に限る**。
-- CursorHold ごとに飛ぶ documentHighlight や、編集のたびに飛ぶ semanticTokens / codeLens を
-- 入れると、ステータスラインが点滅するだけで情報にならない。
M.request_labels = {
  ["textDocument/definition"] = "定義を検索中…",
  ["textDocument/references"] = "参照を検索中…",
  ["textDocument/implementation"] = "実装を検索中…",
  ["textDocument/typeDefinition"] = "型定義を検索中…",
  ["textDocument/hover"] = "ホバー取得中…",
  ["textDocument/rename"] = "リネーム中…",
  ["textDocument/formatting"] = "整形中…",
  ["textDocument/codeAction"] = "コードアクション取得中…",
  ["workspace/symbol"] = "シンボルを検索中…",
}

-- documentHighlight 用の単一 augroup。バッファ毎に augroup を作ると空グループ名が
-- 累積する (バッファ削除後も名前が残る) ため 1 グループに集約し、attach 毎に当該バッファの
-- autocmd を貼り直す (再 attach / LSP 再起動時の重複登録を回避)。
local hl_augroup = vim.api.nvim_create_augroup("dotfiles_lsp_document_highlight", { clear = true })

-- documentHighlight 用の autocmd をバッファへ貼り直す (attach / detach 後の再登録で共用)。
local function register_document_highlight(bufnr)
  -- 再 attach でも重複しないよう、このバッファ分の既存 autocmd を消してから貼り直す
  vim.api.nvim_clear_autocmds({ group = hl_augroup, buffer = bufnr })
  vim.api.nvim_create_autocmd({ "CursorHold", "CursorHoldI" }, {
    group = hl_augroup,
    buffer = bufnr,
    callback = vim.lsp.buf.document_highlight,
  })
  vim.api.nvim_create_autocmd({ "CursorMoved", "CursorMovedI" }, {
    group = hl_augroup,
    buffer = bufnr,
    callback = vim.lsp.buf.clear_references,
  })
end

local function has_highlight_client(bufnr, exclude_id)
  for _, c in ipairs(vim.lsp.get_clients({ bufnr = bufnr, method = "textDocument/documentHighlight" })) do
    if c.id ~= exclude_id then
      return true
    end
  end
  return false
end

-- LspAttach 時にバッファローカルで張るキーマップ (coc 時代の割り当てを踏襲)
local function on_attach(client, bufnr)
  if not client then return end
  local function map(mode, lhs, rhs, desc)
    vim.keymap.set(mode, lhs, rhs, { buffer = bufnr, silent = true, desc = desc })
  end
  -- telescope は遅延ロード。attach 時に require すると全コードバッファで telescope が
  -- 先読みされ起動が重くなるため、キー押下時に取得する (coc 時代も jump 押下で初めて載っていた)。
  local function tb() return require("telescope.builtin") end

  -- ジャンプ (coc: gd=定義 / gD=実装 / <C-k>=参照)
  map("n", "gd", function() tb().lsp_definitions() end, "定義へジャンプ (LSP definitions)")
  map("n", "gD", function() tb().lsp_implementations() end, "interface の実装一覧へ (LSP implementations)")
  -- <leader>K: rg 経路を迂回して LSP の references を引く (rg の結果で足りなかったときの逃げ道)。
  map("n", "<leader>K", function()
    tb().lsp_references()
  end, "参照元一覧を LSP で引き直す (rg の結果で足りないとき)")

  map("n", "<C-k>", function()
    local ft = vim.bo[bufnr].filetype
    local word = vim.fn.expand("<cword>")
    local action = M.references_action(ft, word, M.ruby_root_for(bufnr))
    if action.route == "lsp" then return tb().lsp_references() end
    tb().grep_string({
      search = action.search,
      word_match = action.word_match,
      cwd = action.cwd,
      additional_args = action.additional_args,
      prompt_title = action.prompt_title,
    })
  end, "参照元一覧 (Ruby のメソッドは ripgrep、定数と他言語は LSP)")

  -- <C-j>: interface 上なら実装へ、無ければ定義へフォールバック。
  -- coc 時代の <C-j> の意図 (実装優先 → 無ければ従来の定義ジャンプ) をネイティブで再現する。
  -- telescope の lsp_implementations 単体では「無ければ定義」の分岐が無いため、
  -- 先に implementation を probe して結果の有無で picker を切り替える。
  map("n", "<C-j>", function()
    -- implementation 対応 client だけを対象にする。0 件なら probe せず定義へ
    -- (非対応 method だと buf_request_all の handler が呼ばれずフォールバックが漏れるため)。
    -- offset_encoding も implementation 対応 client のものを使う。
    local impl_clients = vim.lsp.get_clients({ bufnr = bufnr, method = "textDocument/implementation" })
    if vim.tbl_isempty(impl_clients) then
      return tb().lsp_definitions()
    end
    local params = vim.lsp.util.make_position_params(0, impl_clients[1].offset_encoding)
    vim.lsp.buf_request_all(bufnr, "textDocument/implementation", params, function(results)
      for _, res in pairs(results) do
        if res.result and not vim.tbl_isempty(res.result) then
          return tb().lsp_implementations()
        end
      end
      tb().lsp_definitions()
    end)
  end, "実装へ、無ければ定義へ (impl or definition)")

  -- K: nvim 0.11 が LspAttach で張る既定の hover (desc が "vim.lsp.buf.hover()" のまま) を
  -- 説明付きで張り直す。t (global) と同じ動作で、チートシートに意図が出るようにするため
  map("n", "K", vim.lsp.buf.hover, "ホバー: 型とドキュメントを表示 (hover)")

  -- コードアクション (coc: <leader>ac=cursor / <leader>as=source / <leader>qf=quickfix)
  map("n", "<leader>ac", vim.lsp.buf.code_action, "カーソル位置のコードアクション (code action)")
  map("n", "<leader>as", function()
    vim.lsp.buf.code_action({ context = { only = { "source" } } })
  end, "import 整理など (source action)")
  map("n", "<leader>qf", function()
    vim.lsp.buf.code_action({ context = { only = { "quickfix" } }, apply = true })
  end, "quickfix を即適用 (quickfix)")

  -- インポート整理 (coc: :OR)
  vim.api.nvim_buf_create_user_command(bufnr, "OR", function()
    vim.lsp.buf.code_action({ context = { only = { "source.organizeImports" } }, apply = true })
  end, { desc = "Organize imports" })

  -- カーソル下シンボルのハイライト (coc: CursorHold で highlight)。
  -- サーバが documentHighlight を持つときだけ張り、CursorMoved で消す。
  if client:supports_method("textDocument/documentHighlight") then
    register_document_highlight(bufnr)
  end
end

-- 診断表示 (サイン・仮想テキスト・移動)。coc の CocErrorSign / CocWarningSign の色を踏襲。
local function setup_diagnostics()
  vim.diagnostic.config({
    severity_sort = true,
    update_in_insert = false,
    float = { border = "rounded", source = true },
    virtual_text = { spacing = 2, prefix = "●" },
    signs = {
      text = {
        [vim.diagnostic.severity.ERROR] = "E",
        [vim.diagnostic.severity.WARN] = "W",
        [vim.diagnostic.severity.INFO] = "I",
        [vim.diagnostic.severity.HINT] = "H",
      },
    },
  })

  -- coc 時代のサイン配色 (エラー=白字/赤地・警告=黒字/橙地) を踏襲。色は palette.diag が出典。
  -- hl.set = ColorScheme 再適用 + cterm 併記 (256色環境) の規律 (dotfiles/hl.lua 参照)
  local hl = require("dotfiles.hl")
  local diag = require("dotfiles.palette").diag
  hl.set("DiagnosticSignError", { fg = diag.error_fg.hex, bg = diag.error_bg.hex, ctermfg = diag.error_fg.cterm, ctermbg = diag.error_bg.cterm })
  hl.set("DiagnosticSignWarn", { fg = diag.warn_fg.hex, bg = diag.warn_bg.hex, ctermfg = diag.warn_fg.cterm, ctermbg = diag.warn_bg.cterm })

  -- 診断の前後移動 (coc: [g / ]g)。0.11 で goto_prev/goto_next は jump に統合された。
  vim.keymap.set("n", "[g", function()
    vim.diagnostic.jump({ count = -1, float = true })
  end, { silent = true, desc = "Prev diagnostic" })
  vim.keymap.set("n", "]g", function()
    vim.diagnostic.jump({ count = 1, float = true })
  end, { silent = true, desc = "Next diagnostic" })
end

-- plugin spec (nvim-lspconfig の config、_nviminit.lua) から呼ぶ。
-- 呼び出し順の契約: _nviminit.lua の enable_available() (vim.lsp.enable) より前に呼ぶこと。
--   enable 済みサーバに後から vim.lsp.config("*") を変えても既起動クライアントには
--   効かないため、共通 capabilities を先に確定させておく必要がある。
function M.setup(capabilities)
  setup_diagnostics()

  -- lspconfig の root_dir を保存してから gopls の callback を上書きする。root_dir は dotfiles
  -- 外で lspconfig と同じ検出 (module cache / stdlib の共有 client を含む) へ戻す。
  if not M.gopls_default_root_dir then
    local default = vim.lsp.config.gopls and vim.lsp.config.gopls.root_dir
    if type(default) == "function" and default ~= M.gopls_root_dir then
      M.gopls_default_root_dir = default
    end
  end

  -- 全サーバ共通の capabilities (blink.cmp)。nil なら素の capability。
  vim.lsp.config("*", { capabilities = capabilities or vim.lsp.protocol.make_client_capabilities() })

  for name, cfg in pairs(M.servers) do
    vim.lsp.config(name, cfg)
  end

  -- ホバー (coc の t は global マップだった)。vim/help は :help、それ以外は LSP hover。
  -- global にすることで help/vim バッファでも :help が効く (coc 時代の挙動を踏襲)。
  vim.keymap.set("n", "t", function()
    local ft = vim.bo.filetype
    if ft == "vim" or ft == "help" then
      vim.cmd("help " .. vim.fn.expand("<cword>"))
    else
      vim.lsp.buf.hover()
    end
  end, { silent = true, desc = "Hover / help" })

  -- inlay hints の opt-in トグル (既定 off)。現在バッファに対して有効/無効を切り替える。
  -- inlayHint 対応クライアントが無いバッファでは何も起きない (no-op)。
  vim.keymap.set("n", "<leader>ih", function()
    local on = vim.lsp.inlay_hint.is_enabled({ bufnr = 0 })
    vim.lsp.inlay_hint.enable(not on, { bufnr = 0 })
    vim.notify("Inlay hints: " .. (on and "off" or "on"))
  end, { silent = true, desc = "Toggle inlay hints" })

  -- Ruby のサーバ選択は無言で決まり (root ごとに 1 回)、gem を入れても再起動まで反映されない。
  -- 「どちらがなぜ選ばれたか」と「選び直す手段」を出す入口。docs/nvim-ruby-lsp.md に記載。
  vim.api.nvim_create_user_command("RubyLspInfo", function()
    vim.notify(table.concat(M.ruby_info_lines(vim.api.nvim_get_current_buf()), "\n"))
  end, { desc = "Ruby の LSP サーバ選択の内訳 (root / 理由 / attach 中) を表示" })
  vim.api.nvim_create_user_command("RubyLspReset", function()
    local gone = M.ruby_reset()
    vim.notify(gone
      and "Ruby の LSP 選択キャッシュを破棄しました。開いているバッファを判定し直します (結果は :RubyLspInfo)"
      or "既存の Ruby クライアントが 2 秒で止まりませんでした。二重 attach していたら :e で開き直してください",
      gone and vim.log.levels.INFO or vim.log.levels.WARN)
  end, { desc = "Ruby の LSP サーバ選択を捨てて選び直す (gem 導入後 / bundle 修復後)" })

  -- 進捗をステータスラインへ出すために保持する。end が来たら空へ戻す
  -- (複数サーバが同時に走っているときは、片方の end で一旦空になり、もう片方の次の
  --  通知で戻る。頻度が高いので実用上は瞬きしない)。
  local pgrp = vim.api.nvim_create_augroup("dotfiles_lsp_progress", { clear = true })
  vim.api.nvim_create_autocmd("LspProgress", {
    group = pgrp,
    callback = function(args)
      local value = args.data and args.data.params and args.data.params.value
      progress_text = (value and value.kind == "end") and "" or vim.lsp.status()
      refresh()
    end,
  })

  -- 実行中の要求を出す。LspRequest は 1 要求につき pending → complete (または cancel) の
  -- 順で飛ぶ (doc/lsp.txt の LspRequest。payload は { client_id, request_id, request } で
  -- request = { type, bufnr, method })。id は client ごとなので鍵は client_id と両方で作る。
  vim.api.nvim_create_autocmd("LspRequest", {
    group = pgrp,
    callback = function(args)
      local data = args.data
      local req = data and data.request
      if not req then return end
      local key = tostring(data.client_id) .. ":" .. tostring(data.request_id)
      -- ラベルの無いメソッド (documentHighlight 等) は nil になり、表示にも pending にも残らない。
      -- 再描画の抑止は refresh() が持つ (表示が変わらないなら呼ばない)
      pending[key] = (req.type == "pending") and M.request_labels[req.method] or nil
      refresh()
    end,
  })

  -- 🚨 client が死ぬと in-flight の要求は **complete が飛ばないまま**消える (nvim は client 終了時に
  --    残った要求へ complete を投げない)。索引の $/progress も end が来ない。掃除しないと
  --    「LSP: 参照を検索中…」や「indexing NN%」が永久に残る。
  --    progress_text も落とす: その進捗は今出ていった client のもので、別 client が索引中なら
  --    次の通知で戻る (kind == "end" のときと同じ扱い)。
  vim.api.nvim_create_autocmd("LspDetach", {
    group = pgrp,
    callback = function(args)
      local prefix = tostring(args.data and args.data.client_id) .. ":"
      for key in pairs(pending) do
        if key:sub(1, #prefix) == prefix then pending[key] = nil end
      end
      progress_text = ""
      refresh()
    end,
  })

  -- キーマップは attach したサーバ種別に依らずバッファへ張る
  local grp = vim.api.nvim_create_augroup("dotfiles_lsp_attach", { clear = true })
  vim.api.nvim_create_autocmd("LspAttach", {
    group = grp,
    callback = function(args)
      on_attach(vim.lsp.get_client_by_id(args.data.client_id), args.buf)
    end,
  })
  -- client が detach したら、そのバッファに残った highlight autocmd を止める
  -- (server 再起動等でバッファは開いたまま detach しても CursorHold が空振りし続けないように)。
  -- ただし他に documentHighlight 対応 client が残っていれば貼り直す: JS/TS は ts_ls (対応) と
  -- eslint (非対応) が同時 attach するため、無条件 clear だと eslint 側の detach だけで
  -- 生きている ts_ls のハイライトまで無言で消えていた。
  vim.api.nvim_create_autocmd("LspDetach", {
    group = grp,
    callback = function(args)
      if has_highlight_client(args.buf, args.data.client_id) then
        register_document_highlight(args.buf)
      else
        vim.api.nvim_clear_autocmds({ group = hl_augroup, buffer = args.buf })
      end
    end,
  })
end

return M
