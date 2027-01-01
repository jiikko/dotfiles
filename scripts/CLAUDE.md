# scripts/

tmux バインド (_tmux.conf) から display-popup / run-shell 経由で呼ばれるヘルパー (`tmux_*.sh`) と、`make test-lint` の検査 (`check_*.sh`)・issue の運用 (`issue_done.sh` など)・CI と make の補助の置き場。
新しい .sh は登録不要で自動的に shellcheck 対象になる (discover_shell_scripts.sh が発見)。

## popup ヘルパーの罠

- popup 内の shell-command では `#{...}` format が展開されない (TMUX_PANE も無い。tmux 3.6a 実測)。
  対象 pane はスクリプト側で `tmux display-message -p` で解決し、冒頭で変数に固定してから
  confirm する (「確認した相手」と「操作する相手」を一致させる。tmux_kill_confirm.sh 参照)
- **対話 UI が要るものは Go の TUI (src/schedkeys) に出す選択肢がある**。gum は入力欄で
  IME の未確定文字が入力位置に出ない (bubbletea v1 が本物のカーソルを隠すため。pty 実測 2026-08-27)。
  日本語を打つ欄がある popup は bubbletea v2 の `tea.View.Cursor` を使う (src/schedkeys/README.md)。
  そのとき**破壊的な操作 (削除・取消) は UI 側で実行せず、シェルの gum confirm --default=false に残す**
  (tmux_schedule_keys.sh が実例)
- bind から引数を渡すときは `#{q:...}` でエスケープする (素の `#{...}` 埋めは値の `"` で
  sh 構文エラーになる穴があった。tmux_scratch_popup.sh 冒頭参照)

## 確認系 (tmux_*_confirm.sh) の fail-safe 規約

- `set -e` を使わない。fail-safe は `gum confirm && アクション` の && 短絡に依存する
  (gum 未導入なら exit 127 で何も起きない)。-e を足すと gum の非 0 終了でスクリプト自体が
  落ち、確認拒否と異常終了の挙動差が消える
- gum confirm は `--default=false` (Enter 素通しでは実行されない) に統一する。
  **強制手段**: `tests/tmux/test_confirm_default_gate.sh` が `scripts/*.sh` と `_tmux.conf` の
  `gum confirm` を発見式に列挙し、`--default=false` を伴わないものがあれば落とす (発見 0 件も
  失敗扱い)。個別の呼び出し検査は `tests/tmux/test_confirm_scripts.sh` 側

## hook (set-hook) から呼ばれるスクリプトの無音契約

- **hook の run-shell (-b 含む) 経由で呼ばれるスクリプトは、縮退時 (表示先クライアント不在・
  依存コマンド不在・保存失敗等) に「無音で exit 0」すること**。非 0 や stdout/stderr を返すと
  tmux がエラーをアクティブ pane の view-mode として積み、tmux 3.4 ではモードスタックが
  copy-mode スクロールを無反応にする実害まで連鎖する (bin/tmux-toast と debounce 保存で実測
  2026-07-29。経緯は docs/feedback-nvim-tmux-2026-07-29.md パターン1)
- 失敗の観測はログ (~/.cache/tt-*.log 等) が担う。pane はエラーの排出先ではない
- 対話 bind (C-s 等、ユーザーがキーを押した文脈) はこの契約の対象外 (エラーが見えるのが正)

## サーバ状態に触るスクリプトの不変条件

- tmux_reap_orphan_servers.sh: 生存 socket を持つプロセス (実サーバ・接続中 client) には
  絶対に触れない (zshlib/_tmux_session.zsh の bootstrap がこの前提で呼ぶ)
- resurrect の保存は全経路 tmux_resurrect_save.sh (単一 lock wrapper) を経由する。wrapper を
  迂回する保存経路を作らない (壊し合いの経緯は docs/tmux-plugins.md「保存経路の直列化」)
- resurrect の restore.sh パスはハードコードせず `@resurrect-restore-script-path` から解決する
  (vendor 移動で silent に壊れるため。tmux_restore_confirm.sh / _tt_wait_for_restore と同じ出典)
- 手動復元を display-popup -E 内で同期実行しない (popup close = 復元プロセスの kill になり
  silent な部分復元を生む。2026-07-30 実発 22/29 で停止)。confirm は popup、実行は
  tmux_restore_runner.sh (run-shell -b detach + 途中死の観測) に分離する
- tmux_server_watchdog.sh は `trap '' TERM` が生命線 (サーバは終了時に run-shell 子プロセスへ
  SIGTERM を送る。3.7b 実測 2026-07-30)。外すと肝心の死亡瞬間に watchdog ごと死ぬ
- 共有の観測ログ (~/.cache/tt-restore-trigger.log) に書くスクリプトは default socket ゲート
  (lib/tmux_resurrect_guards.sh の tt_on_default_server) を、本番の lock を待つ・観測ログに書くより前に通す。
  -L テストサーバも conf を source して同じ hook を
  持つため、ゲート無しだとテストのイベントが本番の死因分類 (watchdog の verdict) を汚す。
  **書き手は lib/tmux_resurrect_guards.sh の `tt_trigger_log` だけ**にする (行書式の正本を 1 箇所に保つため)。
  直接 append する箇所は `make test-trigger-log-writers` (`scripts/check_trigger_log_writers.sh`)
  が落とす。`#!/bin/sh` で lib/tmux_resurrect_guards.sh を source できない等の例外は行内に
  `trigger-log-writer: allow` と理由を書く
- kill-server / kill-session の command-alias shim (tmux_log_kill_command.sh) は kill の実行
  経路上にある。どんな失敗でも kill 自体を止めない (無音 exit 0) こと。行の書式は
  docs/tmux-plugins.md「観測ログの読み方」の表が読者側の正本

## repo 横断の検査スクリプト (check_*.sh)

`make test-lint` から回る発見式の検査。新設したら **Makefile の `.PHONY` と集約 target の両方**へ
配線し、**集約経路から実際に出力が出ること**を確認する (`~/.claude/rules/verify-execution-not-just-exit-code.md`)。
単独で測って 5 秒以内なら、root の `.serial-run-self-serialized` にも target を 1 行足す (足さないと、単独で打ったときに他のセッションの `make test` の後ろに並ぶ)。
足したら `make test-unit PATHS=".serial-run-self-serialized"` を回す (宣言の形を見る自己テストが選ばれる。`make test-self` は hook が止める)。待たずに走るのは repo の root で打った `make <target>` だけで、`make -C <dir>` は並ぶ。
どれも「0 件 = 対象が見つからない」を失敗にし、例外は行内マーカーで理由つきに逃がす。

| スクリプト | 落とすもの | 例外マーカー |
|---|---|---|
| `check_handrolled_timeout.sh` | 時間の上限付き実行を `bin/runtimeout` 以外で手で組む (`timeout` / `gtimeout` / `( sleep; kill ) &`。issue 643) | `handrolled-timeout: allow` |
| `check_test_sleeps.sh` | テストに、理由の印の無い `sleep` / `time.Sleep` を足す (issue 615。待つなら shell は `tests/lib/wait_until.sh`、Go は `src/testwait`) | `sleep-ok: <分類>: <理由>` |
| `check_pipefail_grep_q.sh` | pipefail 下の `… \| grep -q` (一致しても非 0 になる。issue 096) | `pipefail-grep-q: allow` |
| `check_trigger_log_writers.sh` | 共有観測ログの書き手が `tt_trigger_log` 以外に増える (issue 079) | `trigger-log-writer: allow` |
| `check_ci_group_deps.sh` | CI の heavy/rest 分割と Makefile の値の食い違い (issue 073 §3) | — |
| `check_ci_test_shards.sh` | `tests.yml` の job を合わせても回らないテスト・2 回走るテストがある (自己テストを含む)、構文の検査と bats を回す job が 1 つずつでない、`TEST_SHARD` の組の job どうしで設定が違う、make を打つ行がほかにもある (issue 1107・1252) | — |
| `check_skip_exit_code.sh` | 丸ごと skip なのに `exit 0` (runner が `[ok]` と数える。issue 139) | `partial-skip: allow` |
| `check_workflow_action_pins.sh` | 同じ Action が workflow 間で違うバージョン (issue 073 §1) | `action-pin: allow` |
| `check_go_project_lanes.sh` | 新しい Go プロジェクトが CI レーン無しで入る (`src/*/go.mod` があるのに lint/test target・`src_<name>.yml`・paths filter (replace で取り込む共有 module の `src/<dir>/` も含めて)・`go.sum` (依存が無ければ空。無いと CI のキャッシュが毎回使われない) が欠ける / lint が `go_module_graph.sh` (replace の抜け。issue 787) を呼ばない / caller が `_go-project.yml` に渡す `dir` が `src/<name>` でない / paths が make lint の呼ぶ共有の script と設定 (`scripts/golangci_lint.sh`・`scripts/golangci_config.rb`・`scripts/golangci_ruleguard_key.rb`・`src/.golangci.yml`・`scripts/go_module_graph.sh`) を含まない。issue 203 / 出典 080・087) | — |
| `check_go_test_outside_refs.sh` | `src/<module>/` の `*_test.go` が module の外の実在するファイル・dir を `..` で読む (`"../../x"`・`filepath.Join("..", "..", "x")`) のに、`src_<module>.yml` の push / pull_request の paths が覆っていない (外のファイルだけを変えた push で、そのテストが CI のどこでも走らない)。dir は `<dir>/**` の形で丸ごと覆うことを求める。`*_test.go` と外への参照が 0 件も落とす。検出しない形は script の冒頭 | `outside-ref: allow <理由>` (同じ行のコメント) |
| `check_bench_paths.sh` | bench が読むファイル (入口・ビルドする Go の module・paths に入っているファイルの参照先) が `bench.yml` の paths から漏れる (そのファイルだけを変えた push で Bench が起動しない)。`bench-watch-after-push.md` の対象が paths に無い形・push と pull_request の食い違いも落とす | 所要に関わらない参照先は `scripts/lib/bench_paths.py` の `EXEMPT` に理由を書く |
| `check_test_scope_decl.sh` | `tests/` (selftest を除く) のテストが repo を走査する語 (`git ls-files`・`git grep`・`git archive`・root そのものへの `grep -r` / `find`) を持つのに、`# test-scope:` の宣言が無い (`make test` の選び方がそのテストをどの変更でも選ばない)。宣言の形の誤りと、`reads` のパスが repo に無い形も落とす。変数で組んだパスの走査・道具の中での走査は見ない | `# test-scope: local <理由>` |
| `check_cd_rc_in_tests.sh` | `cd` の rc を見ていない行 (失敗すると別の場所で続行し、テストを 0 件発見したまま緑になる。tests/ だけでなく scripts/ と bin/ も見る) | `cd-rc: allow` |
| `check_comment_provenance.sh` | コードコメントの変更の経緯・出所の語 (issue / retro の番号・以前は・旧実装・レビューの指摘) がファイルごとの一覧 (`comment_provenance_allowlist.txt`) より増える。規範は CLAUDE.md の「何をどこに書くか」。`--list <path>` で該当行、書き直したら `--update`。`--file <path>` は 1 ファイルだけ (add 前も) を一覧と比べる (編集の直後の hook `comment-provenance-on-edit.sh` が使う) | 印は無い (一覧の件数で受ける。増やすなら `--update --allow-increase` でレビューに見せる) |
| `check_cdpath_before_cd_capture.sh` | `$(cd …)` でパスを取る前に CDPATH を外していない (`unset CDPATH` か lib なら `$(CDPATH='' cd …)`。export された CDPATH の下で相対パスの cd が解決先を stdout に出し、取ったパスが 2 行になる。zsh も対象) | `cdpath: allow` |
| `check_var_before_multibyte.sh` | bash / sh で `$var` の直後に ASCII 以外の文字 (bash 3.2 が UTF-8 で全角の先頭バイトまで変数名に読む。`set -u` で死ぬか値が消える。zsh のファイルは除く。末尾で字句の状態が閉じないファイルも落とす。issue 633) | `var-multibyte: allow` |
| `check_exit_trap_finished.sh` | shebang が `/bin/bash`・`/bin/sh` で `set -e` と EXIT trap を持ち、最後まで来た目印 (`finished`) を見ないスクリプト (bash 3.2 は展開のエラーで落ちても rc=0 で終わる。`env bash` のものは見ない。issue 1209) | `exit-trap: allow <理由>` |
| `check_devtool_boundary.sh` | `devtool/` (別の repo へ切り出す前提の道具) の中から外を参照する書き方 (コードの行の `..`・`shellcheck source=` の `..`・`~/dotfiles` などの直書き・外を指す / リンク先の無い symlink)。0 件も落とす。止めない形は script の冒頭 (`make test-devtool-boundary`) | `devtool-boundary: allow <理由>` |
| `check_instruction_budget.sh` | 毎セッション全文読まれる指示ファイル (CLAUDE.md と `paths:` の無い rule) の合計が Claude Code の上限 150k 字を超える (`make test-instruction-budget`) | — |
| `check_skill_sparse_checkout.sh` | skill の文書の `sparse-checkout set` の一覧が、repo に無いパスを持つ / 入口 `/bin/<x>` の本体 `/src/<x>/` を欠く / 一覧の module の go.mod が replace (`=> ../<dir>`) で使う dir (辿った先も) を欠く (取り出した側の初回のビルドが落ちる)。set が 2 つあれば一覧ごとに見る。行頭が git でない set の行 (プロンプト付き・`cd … &&` の後)・文書・src/ の項目が 0 件も落とす (`make test-skill-sparse-checkout`) | — |

`make test-lint` の外から回る check_*.sh が 2 本ある。`check_unused_excluding_tests.sh` は `make test-unused-excluding-tests`
(`test-src` に含まれ、CI は `unused.yml`。全 push の lint.yml で Go 解析を回さないため test-lint に入れない)。
`check_assert_reaches_exit.sh` は `make test-assert-reaches-exit` を棚卸しのときに手で叩く (所要が長く、当面は赤いのが正常。tests/CLAUDE.md)。

## 変えたファイルから回すテストを選ぶ道具 (`test_scope.py`)

- `scripts/test_scope.py` が、差 (引数なしは push 先との merge-base から作業ツリーまで。`--base <commit>`・`--paths <パス>…` でも渡せる) から
  回すテスト・Go の module・make の target と、選んだ理由を出す。全部に切り替えるときも理由を出す。規則・出力の読み方・rc は `--help`
- いつ使う: 変更がどのテストに掛かるかを先に読みたいとき (`scripts/test_scope.py --paths <パス>…`)。実行までするのは `make test-changed PATHS="…"` (`test_changed.sh`)
- **手元の入口は `scripts/test_unit.sh` (`make test-unit PATHS="<変えたファイル>"`)**。`test_scope.py --unit` (渡したファイルに対応するものだけを選ぶ別のモード) が選んだものを回し、
  緑だったファイルを `verified_trees.sh unit-record` で中身つきで記録する (`bin/land` が照合する)。使い方・結果の読み方・rc は `scripts/test_unit.sh --help`、選び方は `test_scope.py --help` の「--unit の選び方」。
  規則を変えたら `tests/selftest/test_test_scope.sh` と `tests/selftest/test_test_unit.sh` に足す
- Claude の Bash から打つ `make test` を止める hook は、通す差かを `test_scope.py --local-gate` に聞く (共通の部品の表を 1 か所に保つ。hook の側は `src/serialrun/localban.go`)
- 差に関係するものを広く選んで回す本体は `scripts/test_scoped.sh` (`make test`。使い方と記録しない run は `--help`)。テストは `make test-listed TEST_LIST=<一覧のファイル>` で回し、
  runner が結果を出したテストの報告 (`TEST_RAN_OUT`) と選んだ一覧を突き合わせて、欠けがあれば赤にする。全部を回すのは `make test-full`
- **選び方の規則はこの 1 本だけに置く** (`test_changed.sh` などの実行する側に対応表を写さない)。規則を変えたら `tests/selftest/test_test_scope.sh` に入力と期待する選択を足す
- 新しい Go の module・workflow の paths・`tests/` の dir を足しても登録は要らない (workflow の paths とテストの本文から導く)。
  導けない依存 (repo 全体の走査など) はテストの中の `# test-scope:` の宣言で持つ (tests/CLAUDE.md)
- **CI が赤いとき、`make test` の選び方でも選ばない検査かどうかは `scripts/ci_scope_miss.py [<commit>]`** (`--run <id>` で run を名指し) が知らせる。
  「漏れ候補」と「混在」(範囲の一部の commit だけが選ぶ) のうち、ログを読んで選ばない commit の差が原因だったものだけ、規則か宣言を足す (flaky なら足さない)。区分の意味と rc は `--help`

## 検査が git の外に書いたものを数える道具 (`outside_files.py`)

- 検査の前後に打ち、`~/.cache`・`~/.config`・`~/.local`・`~/Library` の一部・ホームの直下・一時領域で増えた・変わった・消えたものを名指しする。
  CI のテスト・Go の検査・lint・計測が毎回打ち (`.github/actions/outside-files`)、検査しか書かない置き場に残ったものがあれば赤にする。
  いつ使う: 自分のテストや道具が、手元のキャッシュ・記録・設定へ書いていないかを見たいとき。使い方・rc・検出しない形は `--help`
- 作業ツリーの中の変化は `tree_fingerprint.sh` (`make test` が前後で打つ) が見る。使い分けは、git の中か外か
- 書いてよいものは `outside_files_allow.txt` に、1 行に 1 つ、理由を添えて書く

## Ruby のスクリプト (golangci_ruleguard_key.rb・nvim/ruby-refs-index/measure.rb ほか)

- 日本語を含む入力を JSON.parse するスクリプトは、冒頭で `Encoding.default_external = Encoding::UTF_8` にする (golangci_config.rb は YAML を読むだけで、落ちないので付けていない)。LANG・LC_ALL が空のシェル
  (Claude Code の Bash など) では読み込みが US-ASCII になり、json 2.13.2 (rbenv の Ruby 3.2.2) は Encoding::InvalidByteSequenceError で落ちる
  (json 2.7.2 は落ちない。issue 1059)。テストに直接書く `ruby -rjson -e` も `-E UTF-8` を付ける
- `ruby -e` の中身に日本語を書くときは `-Ku` を付ける。`-E UTF-8` は読み込む相手の文字コードしか変えないので、LANG・LC_ALL が空のシェルでは
  `-e` の中身が構文エラーになる (3.2.2 と 2.6.10 で実測、2026-12-31)
- 🚨 試すときは、再現のスクリプトも dotfiles の下に置く。rbenv は `ruby <スクリプトのパス>` では cwd ではなくスクリプトの置き場所から
  `.ruby-version` を探す (dotfiles には無く、global のバージョンになる)。別の repo の下に置いた再現は別の Ruby と json で走り、落ちない

## テスト

- このディレクトリのスクリプトの unit テストは tests/tmux/ に stub 方式 (PATH 先頭に偽
  tmux/gum/fzf を置き呼び出しを記録) で置く。実 tmux サーバには触れないため macOS でも
  スキップ不要。共有アサーションは tests/tmux/lib/stub_assert_helper.sh
- 例外的に実サーバが要るテスト (test_fork_scratch.sh) は Darwin skip + unset TMUX が必須
  (2026-07-07 の実サーバ誤 kill 事故。同ファイル冒頭参照)

## lib/

- lib/tmux_resurrect_guards.sh は zshlib からも source される共有実装。POSIX 互換関数のみで
  書く (bash / zsh 両対応。判定式・TTL をスクリプト側と zsh 側で二重定義しないための集約点)
- lib/tmux_float_geometry.sh (`tt_float_geom`) は floating pane (`new-pane -x/-y/-X/-Y`) を作る
  すべての経路が通す。**自前で幅・高さ・座標を計算しないこと**: tmux は「幅 == window 幅」も
  「高さ == window 高さ」も受理せず (実測)、失敗は呼び出し側で無音になるため、2 箇所に
  分かれていた間は panel 側だけが境界を許して幅 150 以下の window で出なくなっていた
  (issue 377)。現在の利用者は bin/tmux-toast と tmux_agent_panel.sh
- scripts/ の下で mkdir の lock を取るスクリプトは lib/tmux_resurrect_guards.sh の `tt_lock_acquire`・`tt_lock_release_if_owner`・
  `tt_lock_dir_older_than`・`tt_lock_sweep_stale` を通し、奪取と古さの判定を自前で書かない (消す → 作るの 2 手は、同時に来た 2 本が
  両方取る。issue 103)。戻り値 (0/1/2) の受け方と、stale の政策を呼び出し側に残す理由は `tt_lock_acquire` の冒頭。stale の政策が違う lock は
  先に bin/lockman (`with --wait --ttl`) を見る
- lib/test_result_line.py は、Makefile の `run_tests_parallel` がテスト 1 本ごとに出す結果の行 (`[ok] tests/x.sh (3s)`) の読み方を 1 か所に持つ。
  ログからこの行を読む道具 (`ci_test_shard.py` の refresh・`ci_scope_miss.py`) はここを import し、同じ正規表現を自分で書かない
