# tests/

`make test` (差に関係するものだけ) と `make test-full` (全部) の実行対象。規約の正本は Makefile (`run_tests`) と `scripts/lint_test_scripts.sh`。
ここには「読まないと踏む」ものだけ書く。

## 発見規約 (登録不要 = 死蔵しない)

- `tests/**/test_*.sh` (名前に `helper` を含まない) を置くだけで `make test`・`make test-full` と CI の対象になる。Makefile に登録しない (手動列挙は「書いたのに走らない」テストを生む)
- **`tests/selftest/` だけは `make test`・`make test-full` から外れ、`make test-self` と CI の rest の並列腕 (rest・rest2・rest3 の job) が回す**。置くのは検査の仕組みそのもののテスト
  (lint の `check_*.sh`・Makefile の runner・CI の構成・golangci の設定・`verified_trees` などの道具の配線)。
  利用者向けの道具 (`bin/`・`scripts/` で人が打つもの) のテストと、src の規約を pin するテスト (`test_git_calls_hardened.sh` など) は `tests/scripts/` などに置く (`make test` で守るため)。
  仕組みを変えたら `make test-self` も回す (`make test-changed` は、渡したパスを名指す自己テストだけを回し、仕組みのファイルを変えていれば「`make test-self` も回すこと」と出す)
- ヘルパーは `lib/` か `test_` で始まらない名前に置く。`.bats` も自動発見 (bats の無い環境は skip を表示して通る。CI では落ちる)
- lint は shebang で方言判別する: zsh shebang → `zsh -n`、それ以外 → `shellcheck -S warning`。shebang を忘れると zsh 構文のまま shellcheck に回って落ちる
- 手元で回すのは `make test-unit PATHS="<変えたファイル>"` (下の「何をいつ回すか」)。単体実行は `make test-dir DIR=tests/<dir>`、変更に紐づく分を広く回すのは `make test-changed PATHS="..."` (何が選ばれるかは `scripts/test_scope.py --paths <パス>…` で先に読める。規則は `--help`)
- `make test` は作業ツリーの差 (push 先との merge-base から) に関係するものだけを回す (`scripts/test_scoped.sh`。選ぶのは列を抜けた後。差が無い・選んだテストが全部 skip の run は検査の記録に書かない)。
  全部を回すのは `make test-full`。一覧のファイルを渡して回す入口は `make test-listed TEST_LIST=<ファイル>` (tests/selftest と一覧に無いテストは回さない)
- 🚨 **`bash tests/.../test_x.sh` の直接実行はしない**。zsh のテストを bash で回すと
  `source "${0:A:h}/test_helper.sh"` が空パスに潰れて helper が 1 行も走らず、`cd` の失敗を
  見ていない経路が **repo root に fixture を書く** (実測 2026-09-03。残骸 3 件 / issue 204)。
  数字も無効になる (rc=127 で即落ちしたものを「速い」と読む)。ランナー経由なら shebang が尊重される
  - make 経由ならもう 1 つ守られる: Makefile 先頭の `unexport` が継承した GIT_DIR / GIT_WORK_TREE などを外す (issue 744)。
    直接実行ではこれが働かず、テストの `git -C <一時 dir>` が継承した repo の config やブランチを書き換える

## 所要時間 (実測 2026-09-03 / 開発機・macOS)

**`make test` は 433 秒 (約 7 分。2026-09-05 の並列化の前)** — これは**通しで 1 回測った値** (`rc=0`)。並列化の後の通しは下の表の 190 秒。
2 分程度で打ち切ると**一度も完走しない**。

| 内訳 (別 run の個別実測) | 秒 |
|---|---|
| `test-lint` | 20 |
| `test-syntax` | 1 |
| `test-discovered` | **128** (2026-09-05 の並列化後の通し。直列時代は 326) |
| `test-bats` | 14 |
| `test-src` | **15〜71** (3 サンプルで 4.7 倍の幅。Go のキャッシュ状態で動く) |

🚨 **親行と子行は別 run の数字**。個別実測の合計は 414 秒で、通しの 433 秒とは 19 秒ずれる
(make の起動と集約の分 + 測定時の負荷差)。`test-discovered` の 326 と、下の内訳の合計 321 が
合わないのも同じ理由。**どの数字も 1 サンプル**なので、±数十秒は動く前提で読むこと。

`test-discovered` (直列) の内訳: `tests/zshrc` 187 / `tests/tmux` 56 / `tests/bin` 45 /
残り 7 ディレクトリで 33。`tests/zshrc` の中は **`av1ify` 124 + `concat` 56 = 96%**。

**2026-09-05 から `test-discovered` は 2 腕** (Makefile の `SERIAL_TEST_DIRS`): 共有資源に触る
`tests/tmux` / `tests/nvim` / `tests/zshrc/tmux-session` だけ直列、残りは
`run_tests_parallel` で並列 (2026-09-05 時点で直列 41 本 / 並列 70 本。本数は毎回 `[並列] 対象 N 件` の行に出る)。実測 (14 コア機、各 1 サンプル):

| | before (直列) | after (2 腕) |
|---|---|---|
| `make test` | **490 秒 — 内訳の合計** (test-lint 22 + test-runtime 380 + test-src 88)。**通しは未測** | **190 秒 (通し)** |
| `test-discovered` | 367 秒 — テスト 1 本ずつの計測の合計。**通しは未測** | **128 秒 (通し)** |

🚨 **before は合計、after は通しなので、この 2 つを直接引き算しない**
(`_claude/rules/perf-claims-need-measurement.md`)。この repo では過去に合計 414 秒 / 通し 433 秒と
19 秒ずれた実績があり、**before の通しは 490 秒より大きい**と見るのが妥当 = 改善幅は 300 秒より
大きい側にぶれる。正確に比べたいなら並列化前の commit で通しを 1 回測ること。
`test-src` の go test も `src/*/go.mod` の全プロジェクトを並列に回す (`run_go_projects`。lint も同じ関数で並列に回る。golangci-lint の file lock は共通の設定 `src/.golangci.yml` の `allow-parallel-runners: true` で外している。各プロジェクトの差分は `src/<name>/.golangci.local.yml`、lint のたびに `scripts/golangci_lint.sh` が合成する)。

🚨 **待ちの実体はエンコードではない**。av1ify / concat のテストは ffmpeg / ffprobe を
**shell script のモック**に差し替えており (`tests/zshrc/*/test_helper.sh` が `$TEST_TMP/mock_bin` を
PATH 先頭に置く)、時間はモック内の `grep` 連打による **fork のオーバーヘッド**で積まれる
(モック ffprobe は 1 呼び出しで最大 24 本の `grep -q` を回す)。

### CI の heavy / rest 入口

`test-discovered-heavy` (av1ify + concat を並列。**実測 35 秒**、直列なら 180 秒) と
`test-runtime-rest` (heavy を除いた残り。並列腕 + 直列腕) の 2 つ。`make test-full` は
この 2 つから自己テスト (`tests/selftest/`。rest の並列腕が回す) を除いた集合で、差分の正本は Makefile の `CI_HEAVY_TEST_DIRS` / `CI_HEAVY_PRUNE`。
rest の並列腕は `TEST_SHARD=k/n` で 3 job (rest・rest2・rest3) に分けている (3 コアの runner では CPU で縛られ、1 job では上限 20 分に近かった。issue 1107・1252)。
各 job のテストは、3 job の所要が揃うように、CI の所要の一覧 (`tests/ci_test_seconds.tsv`) から決まる。テストを足しても一覧を直す必要は無い (一覧に無いテストは中央の値で数える)。
**3 job の所要が、直近 5 本の run の中央で 2 分以上ずれてきたら、`scripts/ci_test_shard.py refresh` で一覧を作り直して commit する** (所要の見方と使い方は `--help`)。
1 本の run では決めない (runner の速さの差だけで、釣り合った 3 job でも 4 割ほどの run で 2 分以上ずれる)。一覧を作り直す前の run は数えない。
組を足し引きするときは、`tests.yml` の matrix の 1/n〜n/n と、一覧の `@` の行を一緒に揃える (`make test-ci-test-shards` が、回らないテスト・2 回走るテスト・`@` の行の食い違いを落とす)

`tests.yml` と `lint.yml` は **issues/ だけの push では起動しない** (`paths-ignore`)。その push では
`issues.yml` が `githooks/pre-push --list-checks` の検査 (tests/issues/ の repo の状態を見るもの) だけを回す。
`bench.yml` は**測る対象か計測の仕組みを変えた push でだけ起動する** (`paths`)。bench に新しい入力を足したら paths にも足す (漏れは `make test-bench-paths` が落とす。検出しない形は `scripts/check_bench_paths.sh` の冒頭)。
🚨 issues/ の中身を読む検査を tests/issues/ の外に足すなら、issues.yml にも載せる (載せないと issues/ だけの push で走らない)

## 何をいつ回すか

- **手元で回すのは `make test-unit PATHS="<変えたファイル>"`** (ユーザー決定 2026-12-23。`scripts/test_unit.sh --help`)。変えたテスト自身・渡したファイルを直に名指すテスト・`test-scope: reads` でそのファイルか祖先の dir を書いたテスト・`src/<m>/` の下は module の lint と test の全部 (package は選ばない。関係しない package は go test のキャッシュが省く)・
  毎回の `test-lint`・`test-syntax` だけを回す。回さなかったもの (dir ごと丸ごと・数え上げるテスト・利用側の module・unused・dupscan gate・`make test-self`) は `ci` の行に出て、push の後に CI が見る。
  緑なら渡したファイルごとに中身の記録が残り、`bin/land` は文書以外の変えたファイルが全部そろっているかを照合する (変えたファイルは消したもの・rename の旧パスも含めて全部渡す。
  緑の後に編集したファイルは回し直す。PATHS を空で打つと、差から組んだコマンドが出る。共通の部品を変えた差は、この記録では通らず `make test` の記録が要る)
  - Claude の Bash から打つ `make test`・`make test-full`・`make test-self` は serial-run の hook が止める (`.serial-run-local-ban`。CI と人の端末は止めない)。
    差に共通の部品があれば通る (`make test-self` だけは、検査の仕組み = `scripts/test_scope.py` の `SELF_EXACT`・`SELF_PREFIX` を変えた差でも通る)。ほかの理由で回すなら `MAKE_TEST_REASON='<理由>' make test` (理由は hook.log に残る)
- `make test` は、差に関係するテスト・Go の module と、毎回の `test-lint`・`test-syntax` を回し、選んだものと理由を先頭に出す
  (先に読むだけなら `scripts/test_scope.py`)。緑なら `bin/land` の照合に使う木の記録が残る (起点と origin との分岐点の差が文書だけのときに限って数える。ほかの commit へ rebase したら回し直す)
  - 共通の部品 (Makefile・`make/`・`tests/lib/`・`bin/lib/`・`devtool/lib/` など) を変えた差と、名指すテストが 1 本も無い道具を変えた差では、理由を出して全部に切り替わる
  - **全部を回すのは `make test-full`** (上の所要の表の `make test` は、この全部の run の値)。push の後の CI は全部を回す
  - 選び方は近似で、選び漏れは CI の赤で分かる (名指さずに読むファイル・利用側の module の shell のテストなど。読まないものは `scripts/test_scope.py --help`)。
    赤が選び漏れかは `scripts/ci_scope_miss.py [<commit>]` で引く
- **Makefile・`make/`・CI の workflow (`.github/`)・`tests/selftest/`・runner と照合の道具を触ったら、`make test-self` も回す** (`make test` には入っていない。この差では hook が `make test-self` を通す)。
  `scripts/check_*.sh`・`.serial-run-self-serialized` などは、渡した `make test-unit` が、そのファイルを直に名指す自己テストを回す (`make test-self` は hook が止める)。`src/.golangci.yml` は共通の部品なので `make test` を回す
  - CI が skip するテスト (runner に道具が無い等) は、`# test-scope: reads <dir>` を書いて `make test-unit` に必ず選ばせる (例: `tests/claude/test_claude_mods.sh`。書かないと、手元でも CI でも走らない)
- `make test-changed PATHS="<触ったファイル>"` は、差ではなく渡したパスで同じ選び方を使う (共有の作業ツリーで、他のセッションの変更が差に混ざるとき)。
  `bin/land` の記録は残らない。全部に切り替わる条件は `make test` と同じで、選ばれるものと理由は `DRY_RUN=1` で先に読める
- 🚨 テストが repo 全体・dir の中身を走査するのに、ファイル名を本文に書かない形 (変数で組んだパスの `find`・道具の中での走査) は選び方から見えない。
  そういうテストには 2 行目あたりに `# test-scope: always` (毎回回す) か `# test-scope: reads <dir>…` (その dir の下を変えたら回す) を書く。
  走査の語 (`git ls-files`・root への `grep -r` / `find` など) があるのに宣言が無いテストは `make test-test-scope-decl` (`make test-lint` の中) が落とす。
  一時の repo を走査するだけなら `# test-scope: local <理由>` (選び方は変わらない)

## 負荷でだけ落ちるテストは、帰属を確かめる前に記録を数える

- `make test` (と `make test-dir` などの単独の target) が赤のとき、runner は落ちたテスト名を 1 行ずつ
  `${XDG_CACHE_HOME:-~/.cache}/dotfiles-test-fails/log.tsv` へ追記する (日時・commit・load average・種類・名前)。
  sh / bats は repo root からの相対パス、go は `src/<module> <package> Test名` (名前の無い build の失敗などは `… (テスト名なし)`) で残る
  - 書かないもの: 緑の run・CI・中断 (Ctrl-C) した run・並列 runner が結果を報告しなかったテスト・lint の赤・
    `make test-changed` の Go の経路 (`scripts/test_changed.sh` が module の make を直接叩き、runner を通らない)
- 自分の変更で説明できない赤が出たら、経路を辿り直す前に `scripts/test_fail_ledger.sh top` を見る。前にも落ちていれば回数と、
  そのテスト名を書いた done 以外の issue の番号 (waiting の 422 など)・done の issue の本数が並ぶ。初めてなら、その赤は自分の変更を先に疑う
- 記録先は `TEST_FAIL_LEDGER` で変えられ、空にすると書かない。runner は起動する各テストへ空で渡す
  (runner をわざと落とすテストの中の make が、本物の記録に偽の失敗を足さないため。`bin/mutate-verify` の検証コマンドと
  `make test-assert-reaches-exit` の probe にも空で渡す)。runner を外から叩くテストを書くなら、記録を見たいときだけ
  一時ファイルを `TEST_FAIL_LEDGER` に渡し、そうでなければ冒頭で `export TEST_FAIL_LEDGER=` する (`tests/selftest/test_test_fail_ledger.sh`)
  - 自己テストが内側で make を起こすなら、`env -u MAKEFLAGS … TEST_FAIL_LEDGER= …` を手で並べず、`tests/selftest/lib/inner_make.sh` を通す。
    `tt_inner_make_env <コマンド>…` は、外の make のフラグと、runner の集計先・記録先をまとめて落として起こす。
    偽の suite を本物の Makefile に回させるなら、`tt_runner_repo <dir> <テストの dir>…` で使い捨ての repo を作り、`tt_runner_make <dir> <make の引数>…` で起こす

## 「0 件」「skip」「沈黙」の扱い

- 発見 0 件は失敗 (`run_tests` が落とす。issue 063)。find の失敗やディレクトリ改名を「未実行なのに緑」にしない
- 環境依存で走らせないときは**テスト自身の stdout に理由を出す** (`skipped: ...`)。子プロセスのログに書くだけでは、失敗時のみ表示される設計だと沈黙と区別がつかない
- **ファイルを丸ごと skip するときは `exit 77`** (automake の慣例)。0 で抜けると runner が合格と同じ `[ok]` を出し、**何も検査していないことが緑に埋もれる**。実害: 2026-08-29 に `test_deny_bare_tmux_kill.sh` が `timeout(1)` 不在で丸ごと skip し、60 件の assert が消えたのに `[ok]` と集計されていた (issue 139)。runner は 77 を `[skip]` として出し、直列側は件数と一覧も出す。**skip は失敗ではない**ので `make test` は緑のまま。増えていたら理由を確かめる
- 一部の assert だけ落とす「部分 skip」は従来どおり 0 で抜けてよい (77 はファイル全体を検査しなかったときだけ)。
  **強制手段**: `make test-skip-exit-code` (`scripts/check_skip_exit_code.sh`) が「skip を告げた直後の
  `exit 0`」を落とす。部分 skip なら行内に `partial-skip: allow <理由>` を書く (issue 139)
- `~/.claude` や `$HOME` の状態を見るテスト (tests/claude/test_dangling_symlinks.sh / test_claude_links_complete.sh) は CI では対象が無い。「対象 0 件 = skip」を明示して pass する設計で、CI で検査できていないことを隠さない

## アサーションの失敗は exit code に出す

- runner (`run_tests`) は **exit code しか見ない**。出力の `✗` は一切見ていないので、
  `✗` を printf するだけの分岐は**失敗しても `[ok]` に集計される** (issue 327。issue 139 の
  「丸ごと skip が `[ok]`」と同じクラスで、こちらは個別の assert)
- 書き方は 2 つ。どちらでもよいが、**どちらかは必ず持つ**:
  - **fail カウンタ**: 失敗を数える関数で報告し、末尾で `if (( FAIL_COUNT > 0 )); then exit 1; fi`。
    落ちた assert を全部出せるので既定はこちら
    (参照実装: `tests/selftest/test_run_make_targets_parallel.sh` /
    `tests/zshrc/av1ify/test_av1ify_prefetch.sh`)
  - **即 `exit 1`**: そこから先を検査しても意味がない「前提の崩れ」向け
    (参照実装: `tests/bin/test_go_autobuild.sh` の `fail()`)
  - `setopt err_exit` 下で「非 0 を返す関数」を裸で呼ぶ形も rc に出るが、
    `if cond; then ✓ else ✗ fi` の中に置くと **if 自体が 0 を返すので出ない**
- 🚨 **`✗` を grep して runner 側で落とす方向へは逃げない**。正常な出力に `✗` を含むテスト
  (否定の説明・fixture の中身) を誤って落とすうえ、失敗の判定を出力の文言に預ける形になる
- **棚卸し**: `make test-assert-reaches-exit`
  (`scripts/check_assert_reaches_exit.sh`)。各ファイルへその**ファイル自身の失敗報告の形**を
  注入して rc を見る。静的検査では母集合を確定できない (`cd "$X" || exit 1` が
  「`exit 1` がある」に当たって当のファイルが漏れる) ので、判定は実験だけ。
  結果は 3 値 (rc に出る / 出ない / **判定不能**) で、判定不能を合格に丸めない。
  所要時間が長いので `make test` には入れていない。
  🚨 **当面は赤いのが正常** (是正は 1 ファイルずつ)。赤 = 自分が壊した ではないので、
  出力の一覧を issue 327 に記録した母集合と突き合わせる

## pipefail の罠 (落ちた理由が消える)

- `set -euo pipefail` 下の `var=$(… | grep …)` は無マッチの時点で代入ごと死に、直後の FAIL メッセージへ到達しない。抽出は `|| true` で受けて、空を明示的に FAIL にする
- `… | grep -q` は一致していても偽になりうる (grep が先に抜けて producer が SIGPIPE → pipefail が拾う)。`grep -q PAT <<< "$(cmd)"` にする。`make test-pipefail-grep-q` (scripts/check_pipefail_grep_q.sh) が落とす。例外は行内 `pipefail-grep-q: allow` + 理由
- bash のテストで `"…$rc。…"` のように `$var` の直後に全角を置かない (CI の `/bin/bash` 3.2 が `rc` + 全角の先頭バイトを変数名に読み、失敗メッセージの行で死んで落ちた理由がログから消える)。`${rc}` にする。`make test-var-multibyte` (scripts/check_var_before_multibyte.sh) が落とす
- **`cd` は rc を見る** (`cd "$X" || exit 1`)。見ないと、失敗しても CWD (= repo root) のまま先へ進み
  **fixture が repo に書かれる**。実際に踏んだ (issue 204): zsh のテストを `bash` で直接実行すると
  `source "${0:A:h}/test_helper.sh"` が bash で `/test_helper.sh` に潰れて helper が 1 行も走らず、
  `TEST_TMP` が空のまま `cd "/inj2"` が失敗して repo root に fixture 3 件が残った。
  `make test-cd-rc` (scripts/check_cd_rc_in_tests.sh) が落とす。例外は行内 `cd-rc: allow` + 理由。
  🚨 **カウントや所要を手で確かめるときは `/usr/bin/grep`** を使う (Claude Code の Bash の grep は ugrep の関数で、
  `$` を行末アンカーと解釈し、`cd "$TEST_DIR"` を 0 件と返す。速さも違い、スクリプトが 32 秒かける走査を 0.35 秒と測った。retro 1142)
- **`$(cd …)` でパスを取るなら、ファイルの先頭 (`set` の直後) に `unset CDPATH`** (source される helper なら `$(CDPATH='' cd …)`)。
  export された CDPATH の下では相対パスの cd が解決先を stdout に出し、取ったパスが 2 行になる (手元でだけ落ち、CI は緑)。
  `make test-cdpath-capture` (scripts/check_cdpath_before_cd_capture.sh) が落とす。例外は行内 `cdpath: allow` + 理由。

## /bin/sh のテストの後始末

- shebang が `/bin/sh`・`/bin/bash` のテストで一時 dir を消すときは、`trap` を手で書かず `tests/lib/cleanup_on_exit.sh` の
  `tt_cleanup_on_exit <dir>` を呼び、最後の行に `tt_reached_end` を書く。3.2 は展開のエラーで落ちても rc=0 で EXIT trap へ来るので、
  素の `trap` では途中で止まったテストが緑になる。`make test-exit-trap-finished` が落とす

## platform (macOS のみ)

対象は macOS だけ (issue 133)。**CI も `issues.yml` 以外の全 workflow が macOS 27 の runner (`xcode-27` ラベル)** なので、手元と CI の
userland は同じ (`issues.yml` は ubuntu。`githooks/pre-push` の CHECKS に載せる検査だけは、BSD にしか無い書き方をせず mawk でも動く形にする。issue 1225)。GNU 方言を要求する検査・ラッパーは置かない — 正しい macOS の書き方を弾く
(例: 素の `stat -f %m` は macOS では正しいが、GNU フォールバックを要求する検査はこれを落とす)。

- BSD の書き方で構わない。「GNU でも動くように」だけを理由に分岐を足さない
- 🚨 **残っているのはバージョンの差**。CI の `/bin/bash` は 3.2、開発機は Homebrew の 5 系。
  workflow が brew の bash を PATH 先頭に出して揃えている (下の節)
- 🚨 **PATH の差**: 開発機の PATH には `~/dotfiles/bin` があり、CI には無い。テストから bin の道具を呼ぶときはパスで呼ぶ
  (`"$ROOT_DIR/bin/<名前>"`。`runtimeout` は `bin/lib/runtimeout.sh` の `runtimeout_resolve` が入れる `"$RUNTIMEOUT"`)。
  make の runner は、bin にしか無い道具を素の名前で呼ぶと案内を出して rc=127 で落とす stub を PATH の先頭に置く
  (`scripts/test_bare_bin_guard.sh`。検出しない形はその冒頭)。runner を通さない直接実行では落ちない

## 新品チェックアウトとの差 (`make test-fresh`)

platform の差が消えた今も残るのが **「手元には在るが git に載っていないもの」への依存**。
`make test-fresh` が使い捨て worktree (= 追跡されているものだけがある状態) で
`test-discovered` + `test-bats` を回すので、**push 前に自分で叩く** (`make test` からは
呼ばない。所要時間を倍にしないための opt-in)。

- 判定は「ignore されているか」ではなく **「git に載っているか」**。ignore (`tmp/` は
  `~/.gitignore_global` 由来で repo の `.gitignore` に無い) だけでなく、**空ディレクトリ**
  (`issues/next/` は git がディレクトリごと載せない) と untracked でも同じ形で壊れる
- HEAD で回るので**未コミットの変更は検査しない**。これは「新品チェックアウト」の定義そのもの
- 後始末の正本は `scripts/with_fresh_worktree.sh` (起動時に前回の残骸も掃除する。
  `trap` は SIGKILL では走らないため)

## tmux を触るテスト

- 冒頭で `unset TMUX TMUX_PANE` し、`-L <一意名>` か `TMUX_TMPDIR` で socket を隔離する。`$TMUX` が生きていると `TMUX_TMPDIR` は無視されて本番サーバへ向く (2026-07-07 に `make test` が本番を kill した。tests/tmux/test_fork_scratch.sh 冒頭が正本)
- `tests/tmux/lib/isolate_env.sh` は HOME / XDG / **TMPDIR** / ロケールの隔離で、socket は対象外
  (TMPDIR は issue 325 で足した。`make test` の runner も各テストへ使い捨ての TMPDIR を配るので、
  これは「isolate_env を source する tmux テストが単体実行されたとき」の受け皿)
- **テストが自分で HOME を差し替えるなら、差し替える前に `tests/lib/pin_go_caches.sh` を source する** (isolate_env.sh は source 済み)。本物の conf を読むサーバや scripts/ の道具は `bin/tmux-toast` → `bin/termwidth` を起こし、未ビルドの checkout ではその場で go build が走る。固定しないと、差し替えた HOME の下に module cache (読み取り専用で `rm -rf` が消せない) と build cache ができ、一時 dir ごと `$TMPDIR` に残る。順序は `tests/selftest/test_isolated_home_keeps_go_caches.sh` が見る (新しく HOME を差し替えるテストは、その一覧にも足す)
- 実サーバを止めてから隔離 dir を消すときは、`kill-server` の直後に `rm -rf` せず `tests/tmux/lib/stop_server.sh` の `tt_tmux_stop_server` で止める (bash / zsh 両用)。サーバは抜けるときに history-file を書き、hook のジョブも後から観測ログを書くので、消した dir が `$TMPDIR` に作り直される。socket ファイルも片付けるなら、その後に `tests/tmux/lib/kill_socket.sh` の `tt_tmux_kill_socket` を呼ぶ (bash だけ。これ単独ではサーバの hook のジョブを待たない)
- scripts/ の unit テストは stub 方式 (PATH 先頭に偽 tmux / gum / fzf を置いて呼び出しを記録。共有アサートは tests/tmux/lib/stub_assert_helper.sh、date (`STUB_NOW`) と fzf の stub は tests/tmux/lib/stub_bins.sh の `tt_stub_date` / `tt_stub_fzf`。テストへ写さない)。実サーバが要るテストだけ Darwin skip
- shim を PATH 先頭に置くときは実体を絶対パスで解決してから exec する (相対名は自分自身に解決して無音で無限再帰。`~/.claude/rules/path-shim-must-resolve-real-binary.md`)

## nvim を起こすテスト

- `*_check.lua` を 1 本走らせるなら `tests/nvim/lib/check_log.sh` の `tt_nvim_run_check` で起こす。自分で起こすなら、その前に `tests/nvim/lib/sandbox.sh` の
  `tt_nvim_enter_sandbox <一時 dir>` を 1 回呼ぶ。どちらも、手元の undo・shada・キャッシュ・`_lazy-lock.json` に書かせず、この checkout の設定を読ませる
  (通っているかは `test_sandbox.sh` が見る。見ない起こし方はその冒頭)
- 本物のキーを送って外から見るなら、check.lua から `tests/nvim/lib/child_nvim.lua` を使う。子への問い合わせを条件にして待つときは、`vim.wait` に条件を渡さず、
  その `wait_for` / `poll` を使う (`vim.wait` だと、間隔が空かず、上限を過ぎても終わらない。`make test` ごと止まる)

## 並列実行と CI の分割

- `run_tests_parallel` に入れられるのは tempdir 独立で共有資源に触らないテストだけ。`test-discovered` は tests/ 全体をこれで回し、共有資源 (tmux サーバ / nvim) に触る `SERIAL_TEST_DIRS` (tests/tmux / tests/nvim / tests/zshrc/tmux-session) だけを直列の `run_tests` に回す。新ディレクトリは並列側に入るので、共有資源に触るテストを書いたら `SERIAL_TEST_DIRS` へ足す
- CI は heavy / rest / rest2 / rest3 の 4 job (rest の 3 つは並列腕を `TEST_SHARD` で分けて持つ。直列腕・構文・bats は rest だけ)。分割の整合は、heavy のパッケージ依存を `make test-ci-group-deps`、どの job も回さないテスト・2 回走るテストを `make test-ci-test-shards` が検査する
- **並列度は Makefile の `NPROC`** (既定 = `getconf _NPROCESSORS_ONLN`)。`run_tests_parallel` の `xargs -P` に渡る。**コマンドラインでのみ上書きできる**: `make test NPROC=4` は反映されるが `NPROC=4 make test` は反映されない (makefile の `:=` は環境変数より強い、という make の変数優先順位そのもの)
  - 🚨 **`make -j` はテストの並列度に影響しない**。あれは make の target 並列で、テストの並列度は `xargs -P` 側が持つ。2 つは独立
  - 🚨 **性能 knob としては期待外れ**。テストの大半は CPU ではなく待ち (プロセス spawn / tmux サーバ起動 / 条件ポーリング) で、`real` に対する `user+sys` は 9〜43% (実測 2026-09-05。ffmpeg を回す av1ify だけが 82〜86%)。下げても大して遅くならず、上げても速くならない。速くなるのは直列腕を減らしたとき (issue 262)
  - 🚨 **CI の runner (3 コア) では待ちより CPU で縛られる**。rest の並列度をコア数の 2 倍 (6) にしても並列腕は縮まず、時間の上限を持つテストが 3 本落ちた (2026-11-24、issue 1107)。
    手元 (14 コア) の「大半が待ち」を CI の並列度を上げる根拠にしない。runner はテストごとの所要 (`[ok] <名前> (Ns)`) と腕ごとの上位 10 件 (`[時間]`) を出すので、CI の伸びはそのログで読む

## bench

- `tests/<area>/bench_*.sh` は `metric=<name> ms=<value>` 行を出し、同ディレクトリの `bench_budgets.ci` と `tests/check_bench_budgets.sh` で照合する (CI の bench.yml が tests/run_bench.sh で複数回実行 → min 集約)。`make test` の対象ではない。予算値の決め方は各 `bench_budgets.ci` のコメントが一次情報

## 検査が git の外に残したもの

- テストは、一時 dir か差し替えた HOME の中にだけ書く。手元のキャッシュ・設定・記録と一時領域に残したものは、`git status` にも `make test` の前後の指紋にも出ない。
  CI は、テスト・Go の検査・lint・計測の前後で git の外の一覧を比べ、増えた・変わった・消えたファイルの path を出す
  (step は `.github/actions/outside-files`、本体は `scripts/outside_files.py`。見る置き場と検出しない形は `--help`)。検査しか書かない置き場 (ホームの直下・`~/.cache` など) に残すと job が赤になる。
  `~/Library` と一時領域は macOS の常駐も書くので、ログに出すだけにしている
- 名指しされたら、書いているテストを直す。書いてよいもの (Go のビルドのキャッシュなど) だけを、理由を添えて `scripts/outside_files_allow.txt` に足す
- 手元で 1 本のテストが書く所を見るときは、前後に打つ: `scripts/outside_files.py before <一覧のファイル>` → テスト → `scripts/outside_files.py after <一覧のファイル>`
- CI は path だけを出し、どのテストが書いたかは出せない (並べて走るため)。探すときは、置き場を決める環境変数 (`HOME`・`TMUX_TMPDIR`・`TMPDIR`) を
  テストごとに空の dir へ替えて 1 本ずつ回し、残ったものを見る。手元の置き場のままだと、前からある本人のファイルや本番の tmux サーバに隠れて、書いても見えない。
  回す一覧には、直列の組 (Makefile の `SERIAL_TEST_DIRS`) も入れる
- `TestMain` が一時 dir を作って defer で消す package では、自分のバイナリを子として起こす役 (`os.Args[0] -test.run=…`) も `TestMain` を通る。
  役が `os.Exit`・`syscall.Exec`・kill で抜けると片付けは走らないので、役の印があれば dir を作らずに `m.Run` へ進む (例: `src/treefiler/filer/main_test.go`)

## 新しいテストを書いたら

- 壊す変更を 1 つ当てて red を見るまで commit しない (`~/.claude/rules/mutation-verify-new-tests.md`)。変異は使い捨て worktree で当てる (共有 tree では並行セッションの変異と混ざる)
