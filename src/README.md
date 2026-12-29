# src/ — 自作ツールのソースコード

各サブディレクトリが 1 つの独立したプロジェクト（現在はすべて Go）。使い方・設計は各プロジェクトの README を参照。シェルからの入口は `bin/` のラッパが担う。

## プロジェクトの一覧

各プロジェクトの使い方はそれぞれの README。`src/*/go.mod` を持つディレクトリが 1 プロジェクトで、足したらこの表にも 1 行足す。
共有 module を使う module は `scripts/go_module_consumers.sh <dir>` で出す (この表には書かない)。

| プロジェクト | 何か |
|---|---|
| [`glogx`](glogx/README.md) | git log の TUI (tmux の `C-g` の popup)。stage / push・CI・issues viewer・ratelimit・doctor の画面 |
| [`pro-con`](pro-con/README.md) | PM と PG を分けて Claude Code を並列に回すカンバンの TUI |
| [`schedkeys`](schedkeys/README.md) | 「いつ・何を pane へ打つか」を決める予約入力の popup の UI |
| [`ratelimit`](ratelimit/README.md) | Claude / codex の利用枠 (5h / weekly) を取って整形する module と `bin/ratelimit` |
| [`doctor`](doctor/README.md) | 消してよさそうなもの・壊れて残っている常駐を見つけるライブラリと `diskdoctor` / `svcdoctor`、Mac 全体の健康診断 `mac-healthcheck`・アプリと formula の片付け `mac-uninstall` (それぞれ同名の skill の本体) |
| [`lockman`](lockman/README.md) | ディレクトリ単位の排他を取る CLI (SMB 越しも) |
| [`runtimeout`](runtimeout/README.md) | 時間の上限付きで実行し、子孫ごと止める CLI (`timeout` の代わり) |
| [`serialrun`](serialrun/README.md) | 重いコマンド (make test / xcodebuild 等) をマシン全体で順番待ちにする CLI `bin/serial-run` と、Claude Code の hook の本体 |
| [`tmpclean`](tmpclean/README.md) | 一時領域 (Claude Code の scratchpad・`$TMPDIR`)・持ち主の消えた DerivedData・テストの plist・元のファイルが消えたキャッシュと履歴を数え、承認された古いものだけをゴミ箱へ移す CLI `bin/tmpclean` (skill `cleanup-tmp-dir` の本体) |
| [`ja-writing`](ja-writing/README.md) | 日本語の文章の読みやすさを点検する CLI `bin/ja-writing` (lint / diff / check / hook)。本家 yomiyasu (Python) の Go の写しで、skill `ja-writing` の本体。本家の出力を正解にする記録と突き合わせる (epic 1072) |
| [`codexevents`](codexevents/README.md) | codex exec --json の run が最後まで終わったかを判定して記録する CLI (`bin/codex-fanout` の `-J` / `-S`) |
| [`codexreview`](codexreview/README.md) | codex のレビューを通しで回し、全部の周の出力を 1 つの台帳にまとめる CLI `bin/codex-review` (skill `codex-review` の本体) |
| [`dupscan`](dupscan/README.md) | repo の中で本体が同じ形のメソッドを構文木で見つけて組にする CLI `bin/dupscan` (Swift と Go。epic 890) |
| [`mp4box`](mp4box/README.md) | MP4 のトップレベルの box のうち壊れていないものの合計 (実効サイズ) を出す CLI (concat の出力サイズの診断) |
| [`restartable`](restartable/README.md) | コマンドを前面で起動し、キーか socket から再起動できる runner |
| [`process_supervisor`](process_supervisor/README.md) | 呼んだプロセスが生きている間だけ子を見張って起こし直す module |
| [`zundamon-kaisetsu`](zundamon-kaisetsu/README.md) | VOICEVOX の掛け合い解説動画 (HTML / mp4) を作る CLI (skill `zundamon-kaisetsu` の本体) |
| [`chromecookie`](chromecookie/README.md) | Chrome のプロファイルから Cookie を復号して読むライブラリ |
| [`treefiler`](treefiler/README.md) | 横に育つ木のファイラー `bin/treefiler`。glogx の `F` も同じ画面 (filer パッケージ) を取り込む |
| [`slack-bbs`](slack-bbs/README.md) | 購読した Slack のチャンネルの会話を、話題ごとに組み直して掲示板風に読む CLI `bin/slack-bbs` (取得は slack-cli、分類は `claude -p`。issue 706) |
| [`mac-lan-manager`](mac-lan-manager/README.md) | 手元の Mac 同士を内部の網で繋いで管理する道具 `bin/mac-lan-manager` (一覧・台帳・ssh / 画面共有・固定 IP と有線の名前の初期設定。glogx の `L` も同じ画面。issue 747) |
| [`tuikit`](tuikit/README.md) | TUI の部品 (画面遷移・演出・幅計算・確認・入力欄) |
| [`termsafe`](termsafe/README.md) | 外から来た文字列を端末へ安全に出す無害化 |
| [`subproc`](subproc/README.md) | 外部プロセス実行の安全弁 (WaitDelay と git の timeout) |
| [`atomicfile`](atomicfile/README.md) | 途中の状態を残さないファイル書き込み (temp + rename) |
| [`safefs`](safefs/README.md) | 上書きしない作成・名前の変更・ゴミ箱への移動 |
| [`proctree`](proctree/README.md) | プロセスの子孫を集めて止める。ps と lsof の出力の読み取り (日本語の名前・経過時間) も持つ。`proctree/childrun` は子を 1 本起こして待つ道具の共通部 (秒の引数・rc・死に直し) |
| [`oplog`](oplog/README.md) | 画面を占有する道具 (glogx・treefiler など) の運用のログを `~/Library/Logs/<道具>.log` へ書く |
| [`userdirs`](userdirs/README.md) | 道具ごとの設定の置き場 (`~/.config/<app>`) を 1 か所で決め、置き場を変えたときに 1 回だけ引っ越す |
| [`ctxwait`](ctxwait/README.md) | 取り消しで抜けられる待ち: ctx 付きの sleep (`ctxwait.Sleep`) と、他のプロセスが持つ flock を取れるまで待つ (`ctxwait.Flock`) |
| [`testwait`](testwait/README.md) | Go のテストで条件が成り立つまで上限つきで待つ (`testwait.Until` / `Poll`)。時間切れで待った時間・子孫のプロセス・goroutine を出す。各 module のテストが replace で取り込む |

package 単位の一覧は [PACKAGES.md](PACKAGES.md) (生成物)。道具を知らなくても grep で見つけられるよう commit しておき、`scripts/go_packages_index.sh --check` (`make test-lint`) が生成し直した結果との差分を検査する。

## module をまたぐ Go の検索

`src/go.work` は置かない。2026-10-08 の実測では、全 module を workspace にすると第三者依存などの解決に 18 行の差が出た。たとえば chromecookie の `golang.org/x/sys` が v0.9.0 から v0.47.0 に上がり、restartable の termsafe / tuikit が GitHub の pseudo-version からローカル module に変わる。go.work はビルドと解析の依存解決を変えるため、module ごとのビルドを保つ。

nvim は dotfiles の git common dir に属する checkout / worktree で `src/*/go.mod` を持つ module 内の Go ファイルを開いたとき、同じ checkout の全 module を gopls の workspace folders にする。gopls の `GOWORK=off` を client ごとに設定するので、各 module は自身の go.mod で解析される。別 repo や module 外のファイルは既定の root 検出を使う。

Claude Code で package を探すときは [PACKAGES.md](PACKAGES.md) を引く。gopls を起動する plugin は PATH 上の `gopls` を使い、`bin/gopls` が Mason の実体を優先して起動する。Mason に無ければ shim 自身を除いた PATH から実体を探し、見つからなければ案内を出して失敗する。

## 新規プロジェクトのガイドライン

プロジェクトを追加するときは、以下の **3 点セット** (1〜3) と package の doc comment (4) を必ず揃える。どれか欠けると lint / test がローカルまたは CI から漏れる（これが無かったためテスト 6 ファイルが死蔵していた実例あり）。

1. **プロジェクト直下に Makefile（`lint` / `test` ターゲット必須）**
   root の `make test-go-lint` / `make test-go` と CI が `make -C src/<name> lint|test` として呼ぶ契約。実装言語が Go 以外になっても、この 2 ターゲットの契約だけは維持する
   `lint` は先に `scripts/go_module_graph.sh` (`go mod tidy -diff` / `go list -m all`) を呼ぶ。依存先が require する module の replace の抜けは
   go build / go test / golangci-lint では落ちず、ここでだけ落ちる (replace は依存元へ伝わらない。issue 787)。呼び忘れは `test-go-project-lanes` が落とす
2. **`go.mod` と `go.sum` をプロジェクト直下に置く** (登録作業は無い。依存が無くても `go.sum` は空のファイルを置く)
   root [Makefile](../Makefile) の `GO_PROJECT_DIRS` は `src/*/go.mod` の存在で自動発見する
   (issue 080)。ローカルの `make test-full` と、そのプロジェクトを変えた差の `make test`、そのプロジェクトのファイルを渡した `make test-unit`（コミット前検証。module の lint と test の全部）に自動で組み込まれる。`go.sum` は CI のキャッシュの復元に使うので、
   無いと CI の Lint (`test-go-project-lanes`) が落ちる (issue 641 で漏らした)
3. **`.github/workflows/src_<name>.yml` を作成**
   paths filter 付きの専用 workflow で lint / test を回す（プロジェクトに触れた push だけで起動）。
   paths には `src/<name>/**` に加えて、go.mod が replace で取り込む共有 module (`src/testwait` 等) の `src/<dir>/**` も入れる (無いと共有 module だけを直した push で起動しない。`test-go-project-lanes` = `scripts/check_go_project_lanes.sh` が落とす)
   テストが module の外のファイルを `..` で読むなら、そのファイルも paths に入れる (`test-go-test-outside-refs` = `scripts/check_go_test_outside_refs.sh` が落とす。replace で取り込まない別の module を build するテストも同じ)
   テストの中で `go build` した実行ファイルを起こすなら、実行ファイルの側だけを壊しても `go test` が前回の緑 (cached) を返さない形にする。同じ package の `main` は `var _ = fmt.Sprintf("%T", main)` を置き (例: `runtimeout/main_test.go`)、
   別の module と、テストに付けない tag でビルドするものは、`make test` の中で `-count=1` で回す (例: `codexreview/Makefile`)。止める検査は無い (issue 1245)
   🚨 paths filter 付き check を branch protection の **required check に登録しないこと**（非接触 PR では run が生成されず、check が永遠に pending になる）
4. **すべての Go package に doc comment を置く**。非 `main` package は `Package <package 名> ...` で始め、先頭段落を 1 文にする。`main` package もコマンドの説明を 1 文で書く。`scripts/go_packages_index.sh` が doc comment を検査し、`src/PACKAGES.md` を生成する (package を足したら生成し直す)。

この一覧は `GOOS` / `GOARCH` を実行機の既定値 (macOS arm64) にして列挙する。

揃えたら、プロジェクトの `make lint` / `make test` だけでなく **root の `make test-lint`** も回す (CI の Lint と同じ集約 target。
3 点セットと go.sum・CI レーンの有無は `test-go-project-lanes` が検査する)。

補足:

- **1 つの module に複数の CLI (main) を置くとき** は `src/<mod>/cmd/<name>/main.go` に置き、bin ラッパーは
  `go_autobuild_exec --pkg cmd/<name> "$src/<mod>" <name> -- "$@"` と書く (実例: `src/doctor` の
  `bin/svcdoctor` / `bin/diskdoctor`)。指紋は module root 全体、成果物と `.autobuild.*` は `cmd/<name>/` に置かれる。
  `.gitignore` は `cmd/<name>/<name>` と `cmd/*/.autobuild.*` を除外する。別 module から取り込むときは
  go.mod の `replace <mod> => ../<mod>` (実例: glogx → doctor)

- **`bin/` のラッパーを zsh で書いたら root [Makefile](../Makefile) の `ZSH_SYNTAX_FILES` に登録する**。
  `scripts/discover_shell_scripts.sh` が shebang で拾い、登録漏れは **shellcheck の SC1071 で
  `make test` 全体が落ちる** (bin/schedkeys 追加時に実際に落とした 2026-08-27)
- **golangci-lint の設定は、共通の塊 `src/.golangci.yml` と、モジュールごとの差分 `src/<module>/.golangci.local.yml` (無くてよい) の 2 つ**。
  `scripts/golangci_lint.sh` が run のたびに `scripts/golangci_config.rb` で合成して `-c` で渡す (CI も同じ入口。合成した設定は commit しない)。
  ruleguard の規則のファイル (`gorules/rules.go`) の中身は `scripts/golangci_ruleguard_key.rb` が設定に入れる (入れないと結果キャッシュの鍵に入らず、
  規則を変えても手元で反映されない。`rules` は相対パスか glob で書き、`${base-path}` などの変数は使わない)。
  linter を足す・バージョンを上げるときは `src/.golangci.yml` を 1 回直す。モジュールに `.golangci.local.yml` 以外の `.golangci.*` を置かない。
  **差分は足すだけ**: 共通の塊の値を書き換える・型の違う値で上書きする・`linters.default` / `linters.disable` を書くと合成が rc=2 で止まる
  (golangci-lint 自身はどれもエラーにせず、共通の linter が気づかないうちに消える)。lint は `make -C src/<module> lint` (モジュールの根) から起動する。
  🚨 素の `golangci-lint run` やエディタの連携は合成を通らず、親の `src/.golangci.yml` (共通の塊) だけを読む (差分の除外も depguard も適用されない)。
  合成の規則 (map は再帰的に合わせる・一覧はベースの後に差分の新しい要素・鍵の並びは固定) は script の冒頭、
  規則のテストは `tests/selftest/test_golangci_config.sh`。`allow-parallel-runners: true` (root の `make test-full` が全プロジェクトの lint を並列に回すため) と
  `relative-path-mode: gomod` (設定をモジュールの外のファイルで渡すと除外のパスの基準がずれるため) は共通の塊が持ち、`tests/selftest/test_golangci_parallel_runners.sh` が
  合成した結果で見る。カスタム lint は任意で、実例は glogx
- **tuikit を使う module (go.mod に `src/tuikit` を持つもの) は、x/ansi と bubbletea を tuikit と同じバージョンにし、`.golangci.local.yml` の forbidigo に折り返しの禁止 `^ansi\.(Hardwrap|Wrap|Wordwrap)$` を入れる**（`tests/scripts/test_tuikit_consumers_aligned.sh` がずれを落とす。issue 603）。新しく tuikit を使う module を切るときも同じ
- golangci-lint はインストール不要（Makefile が `scripts/golangci_lint.sh` 経由でバージョンを固定して実行。初回にバージョンごとの決まった場所へビルドし、以後はそれを起動する）
- テストが「重い / 環境依存」に思えても、CI から除外する前に**実測**すること（parallel-each は「TUI 依存で重い」とされていたが実測 8.7s で CI 投入できた。
  この repo からは 2026-09-08 に出たが、判断の作法として残す）

## Template

下のテンプレは実物（[glogx/Makefile](glogx/Makefile)・[src_glogx.yml](../.github/workflows/src_glogx.yml) 等）の写し。乖離していたら実物を正としてこちらを直す。

### src/&lt;name&gt;/Makefile

```make
# <name> (Go) の静的解析とテスト。root Makefile の test-go-lint / test-go と CI
# (.github/workflows/src_<name>.yml) から `make -C src/<name> lint|test` として呼ばれる
# 自己完結ターゲット。golangci-lint はインストール不要で、scripts/golangci_lint.sh が版を固定して一度だけビルドし起動する。
GOLANGCI_LINT_VERSION := v2.15.0

.PHONY: lint test

lint:
	../../scripts/go_module_graph.sh
	../../scripts/golangci_lint.sh $(GOLANGCI_LINT_VERSION) run ./...

test:
	go test -race ./...
```

### .github/workflows/src_&lt;name&gt;.yml

```yaml
---
# src/<name> の CI。lint + test の本体は再利用 workflow _go-project.yml にあり、ここは
# paths filter (触れた変更のときだけ起動) と対象 dir の指定だけを持つ薄い caller。
name: src/<name>

on:
  push:
    branches: [master]
    paths:
      - 'src/<name>/**'
      - .github/workflows/src_<name>.yml
      - .github/workflows/_go-project.yml
      - scripts/golangci_lint.sh   # 全プロジェクトの make lint が通る共有の入口
      - src/.golangci.yml          # lint の設定の共通の塊 (golangci_lint.sh が差分と合成する)
      - scripts/golangci_config.rb # その合成
      - scripts/golangci_ruleguard_key.rb # ruleguard の規則の中身を設定の鍵に入れる
      - scripts/go_module_graph.sh # make lint が先に回す module グラフの検査
      - .github/go-version         # CI の Go の版の正本
  pull_request:
    paths:
      - 'src/<name>/**'
      - .github/workflows/src_<name>.yml
      - .github/workflows/_go-project.yml
      - scripts/golangci_lint.sh
      - src/.golangci.yml
      - scripts/golangci_config.rb
      - scripts/golangci_ruleguard_key.rb
      - scripts/go_module_graph.sh
      - .github/go-version
  workflow_dispatch:  # GitHub UI からの手動再実行用

permissions:
  contents: read

# 同一 ref の連続 push では古い run を打ち切る (旧コミットの結果に価値が無いため)
concurrency:
  group: ${{ github.workflow }}-${{ github.ref }}
  cancel-in-progress: true

jobs:
  # job id はチェック名の識別子 (check 名が "<id> / lint" になる)。全 caller で同じだと区別できないのでプロジェクト名にする
  <name>:
    uses: ./.github/workflows/_go-project.yml
    with:
      dir: src/<name>
```
