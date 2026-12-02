# 1129 (bug): ja-textlint とテストが $TMPDIR に一時 dir を残す

> 🚨 **担当中: kojiM3MBP (glogx)**（2026-12-03〜）

起票日: 2026-12-02

## 概要

2026-12-01 に cleanup-tmp-dir で `$TMPDIR` の 4,621 件をゴミ箱へ移した。主な内訳は `tmp.*` が 2,935 件、`Test*` (Go の `t.TempDir()`) が約 1,450 件。
移した後も `tmp.*` は増え続け、2026-12-02 の 10 時までに 229 件できた。出元を中身で分けた。

## 詳細 (出元ごとの実測。2026-12-02)

`ls -A` の中身で 2026-12-02 の `tmp.*` 229 件を分けた結果:

| 中身 | 件数 | 出元 | 扱い |
|---|---|---|---|
| `plan` `plan.err` | 198 | `bin/ja-textlint`。`mktemp -d` の後に `trap 'rm -rf "$work"' EXIT` を張るが、textlint だけを掛ける形 (`quiet`: `--version` など / `only`: `-f json`・`--fix`・`-o` など) では `exec "$bin"` でシェルを置き換えるので、EXIT の trap が走らない | この issue で直す |
| `trigger.log` だけ (dir の権限は 755) | 11 | `tests/tmux/test_server_watchdog.sh`。テストが途中で終わる (TERM・途中の `exit 1`) と、後始末が偽のサーバを止めて `rm -rf` した後に、TERM を無視する watchdog がサーバの死を看取り、`tt_trigger_log` (`scripts/lib/tmux_resurrect_guards.sh`) の `mkdir -p` で dir を作り直す (`mktemp -d` の dir は 700) | 直した |
| `tmux/resurrect/last` | 5 | `tests/zshrc/tmux-session/test_tt.sh` が `XDG_DATA_HOME="$(mktemp -d)"` を作り、後始末で消していなかった (通るたびに 1 件。dir は 700 のまま) | 直した |
| `home/.tmux_history`・`home/.cache/tt-restore-trigger.log` | 5 | `tests/tmux/test_tmux.sh`・`test_smooth_scroll.sh` (同じ形の `bench_tmux.sh` も)。`kill-server` の直後に `rm -rf` するが、サーバは抜けるときに history-file を書き、`session-closed` の hook の run-shell がサーバに問い合わせられないまま (`tt_on_default_server` は問い合わせの失敗を default と読む) 隔離した HOME の下へ観測ログを書く | 直した |
| 空 | 5 | `tests/claude/test_next_claim_push.sh`。「git 管理外」の検査が `cd "$(mktemp -d)"` で dir を作り、パスを控えないので後始末から漏れていた (make test のたびに 1 件) | 直した |
| 計 | 224 | 10 時の後に数えた 229 との差 5 は、数える間に増えた分 | |

`home/` の行の出元は、テストを 1 回ずつ回して決めた。回したのは、ビルド済みの `~/dotfiles` で実の `_tmux.conf` を読む 7 本 (`test_fork_scratch` は macOS では skip)。

- `test_tmux`・`test_smooth_scroll`・`test_window_fade_render`・`test_bell_band_passes_keys`
- `test_ctrl_v_paste`・`test_treefiler_popup_cd`・`test_deny_bare_tmux_kill`

残したのは `test_tmux` と `test_smooth_scroll` だけ (smooth_scroll は 3 回中 3 回)。

`Test*` の残骸 (`TestRunStopsChildrenOnSignal*` 545・`TestRunReadsEnvironmentFromEnv` 415・`TestRunKillsChildAfterTimeout` 332・`TestRunStopsWhereUpstreamWouldReadArmedEntries` 163) は、
mtime が全部 2026-11-20 で、`src/ja-writing/check` のテスト。同じ日の `tmp/1077-cont-1120/` に実装をわざと壊してテストを回す手組みの実験 (`x.XXXXXX` の dir) があり、テストのバイナリが途中で止められて
`t.TempDir()` の後始末が走らなかったものと見られる (止めた経路は未特定)。11-20 の後は 1 件も増えていない (2026-12-02 の `$TMPDIR` に 0 件)。テストのコードは直さない。
実験で dir を作る置き場は `~/.claude/rules/subagent-model-tiering.md` の「作業者に実験の dir を作らせるなら」が既に定めている。

## 対応方針

- `bin/ja-textlint`: textlint だけを掛ける 2 か所の `exec` を `exec_textlint_only` に寄せ、exec の前に `$work` を消して trap を外す
- あわせて作業フォルダを `mktemp -d "${TMPDIR:-/tmp}/ja-textlint.XXXXXX"` で作る。引数の無い `mktemp -d` は、この macOS では `TMPDIR` を見なかった
  (`TMPDIR=<dir>/ bash -c 'mktemp -d'` が `/var/folders/…/T/tmp.*` を返した。`man mktemp` のとおり、confstr の `_CS_DARWIN_USER_TEMP_DIR` を TMPDIR より先に使う)。
  このままだとテストが置き場を隔離できず、退行を戻しても緑だった。名前で出元も分かる
- TMPDIR が作れない場所を指すときは、警告を 1 行出して引数の無い `mktemp -d` に戻す (落ちると rc 1 になり、冒頭の表の「指摘あり」と読まれる。hook `ja-textlint-on-edit.sh` は何も知らせずに終わる)
- テストは冒頭で TMPDIR を `$work` の下に隔離し、textlint だけの形と lint の形で作業フォルダが残らないこと・作れない TMPDIR で警告が出ること (置き場を TMPDIR から組んでいることの正の対照) を見る

## 関連ファイル

- `bin/ja-textlint` (`exec_textlint_only`)
- `tests/bin/test_ja_textlint.sh` (末尾の「TMPDIR へ作業フォルダを残さない」)

## 進捗

- [x] ja-textlint の exec の前に作業フォルダを消す (fix(ja-textlint): textlint だけを掛ける exec の前に作業フォルダを消す)
  - 実装をわざと壊して確かめた: `exec_textlint_only` から `rm -rf "$work"` と `trap - EXIT` を外すと、`--version` と `-f json` の 2 件が red (mutate-verify rc=0。ほかの検査は巻き添えで落ちない)
- [x] watchdog のテストの後始末: 偽のサーバを止め、watchdog が抜けてから消す (fix(tests): tmux のテストが後始末の後に一時 dir を作り直さないようにする)
  - 起こす関数 (`wd_env`・`busy_env`・`health_env`) を `exec` にして `$!` を watchdog 自身にし、`track_wd` で控える。10 秒で抜けなければ KILL して 🚨 を出す
  - 確かめた: テストを途中で TERM する probe を当てた。直す前は 6 回中 5 回、`trigger.log` だけの dir が残った (プロセスグループへの TERM では 2 回中 2 回)。直した後はどちらも 0
- [x] 隔離サーバを止める helper `tt_tmux_stop_server` (`tests/tmux/lib/stop_server.sh`。bash / zsh 両用) を足した。`kill-server` の後、プロセスグループが空になるのを待つ。サーバは setsid するので、PGID はサーバの pid になる。hook の run-shell のジョブも同じグループに入る (隔離サーバで実測)。`test_tmux.sh`・`test_smooth_scroll.sh`・`bench_tmux.sh` の後始末をこれに替えた
  - 確かめた: 直した後の `test_tmux` 2 回・`test_smooth_scroll` 2 回で `home/` は 0
  - `tests/tmux/test_stop_server.sh`: hook のジョブが印を書き終えてから返ることを見る。helper から待ちを外すと red になることを、実装をわざと壊して確かめた (mutate-verify-list rc=0。2 つの検査が落ち、ほかは巻き添えなし)
- [x] `test_tt.sh` の `XDG_DATA_HOME` を `$HOME` (= 後始末が消す TMP_HOME) の下に作る。直す前は 1 回で 1 件残り、直した後は 0
- [x] 反証レビュー (opus 1 体) の結果を当てた (fix(tests): 反証レビューの指摘を当てる)。採ったもの:
  - P2: watchdog のテストの後始末が `kill -0` で生死を見ていた。`wait` 済みの pid が OS に使い回されると、無関係なプロセスを KILL しうる。`jobs -pr` で「まだ動いている自分の背景ジョブ」だけを見る形にした
  - P2: `test_window_fade_render.sh` が `tt_tmux_kill_socket` の直後に消していた (probe では残らなかった)。`tt_tmux_stop_server` の後に `tt_tmux_kill_socket` を呼ぶ順にし、`tests/CLAUDE.md` の案内も直した
  - P3: `tt__tmux_pgrp_empty` が pgrep の失敗を「空」と読んでいた。rc 1 だけを空にした
  - P3: helper のコメントの「サーバの pid だけを待つと取り逃がす」は言い過ぎだった。helper をわざと「サーバの pid だけを待つ」形に壊しても、テストは緑のままだった。tmux 3.7c は同期の run-shell が終わるまで抜けず、`-b` のジョブは抜けるときに止める (隔離サーバで実測)。コメントを測った事実に直し、グループで待つ形は残した
- 直さずに記録したもの:
  - `test_fork_scratch.sh` も同じ形 (本物の conf と隔離 HOME で `kill-server` の直後に消す)。CI でしか走らず runner ごと捨てられる。手元で確かめるには本番と同じ素の `kill-server` を打つ形になるので触らない
  - 待ちきれなかったとき (10 秒) は 🚨 を出して消すので、その後に書くジョブがあれば dir は残る。`"$@" display -p` に時間の上限が無い (前の `kill-server` も上限なしだった)
  - `bench_tmux.sh` は `trap cleanup EXIT` だけで、zsh は TERM で死ぬと EXIT の trap を走らせない。この commit より前からの形
  - `test_schedule_keys.sh` の、TERM を無視して最大 30 秒走る stub が後で `mkdir -p` する形は未確認
- [x] 空の `tmp.*` の出元を決めて直した (fix(tests): next/ の claim の hook のテストが空の一時 dir を残さないようにする)
  - 決め方: 空の dir は作られた時刻と更新の時刻が同じで、13〜20 分おきにできていた。launchd・cron・Claude の hook・tmux の周期の処理には出元が無かった。
    serial-run の履歴 (`~/.local/state/serial-run/repo-dotfiles-*/history.log`) と時刻を比べた。
    2026-12-02 の make test 7 回のどれも、始まってから 92〜102 秒で 1 件できていた
  - テストの特定: 調査用の `mktemp` を PATH の先頭に置いて make test を回した。この `mktemp` は、テンプレートなしで呼ばれたときに呼び出し元の祖先を記録する。
    残った空の dir の作り手は `test_next_claim_push.sh` だった。
    単独で回しても、直す前は 1 回で 1 件残り、直した後は 2 回とも 0。直した後の make test (rc=0) でも、空の dir は 0 件だった
  - 同じ形 (`mktemp -d` の結果を控えずに使う) を repo 全体で探した。`cd "$(mktemp -d)"` の後で `pwd` を返さないものは、ほかには無かった
  - 出元を決められなかったもの: 調査用の `mktemp` を置いた make test の最中に、同じ秒 (15:47:25) に 3 件できた。記録に無く、PATH を絞る 9 本のテストを単独で回しても再現しなかった。
    観測つきのもう 1 回の make test でも出なかったので、別のセッションの作業と見ている
- [x] 隔離した HOME の下に go の module cache ができ、一時 dir ごと残る形を直した (fix(tests): HOME を差し替えるテストが go の cache を実の場所に固定する)
  - 測ったこと (2026-12-03。go の道具が未ビルドの新しい worktree。go 1.26.0・goenv):
    - `./tests/tmux/test_tmux.sh` を直接 1 回回すと、`$TMPDIR` に `tmp.*` が 1 件残った (5.7M・266 ファイル。中身は `home/go/1.26.0/pkg/mod/github.com/...`)。後始末の `rm -rf` は `Permission denied` を出していた
    - ビルドされたのは `bin/termwidth` (`src/tuikit/cmd/termwidth`) だけ。経路は、本物の `_tmux.conf` を読んだサーバの hook → `bin/tmux-toast` → `bin/termwidth` → `bin/lib/go_autobuild.zsh` の `go build`
    - HOME を一時 dir に変えると `go env GOMODCACHE` は `<HOME>/go/1.26.0/pkg/mod`、`GOCACHE` は `<HOME>/Library/Caches/go-build` になる。module は取得し直しになる (ネットワークに出る)。build cache も空から始まるが、こちらは書き込めるので消える
    - make の経路: 未ビルドの状態から `make test-dir DIR=tests/tmux` を回しても残らなかった (rc=0、`Permission denied` は 0 件)。名前の順で先に走る `test_ctrl_v_paste.sh` (HOME を差し替えない) が実の cache で termwidth をビルドするので、HOME を隔離するテストが走る時点ではビルド済みになる。先頭 6 本を 1 本ずつ直接回して、ビルドするのがこの 1 本だと確かめた。**順序に依っているだけ**で、HOME を隔離するテストが先に走る絞り方 (1 本だけ回すなど) なら make の経路でも同じことが起きる (runner が配る TMPDIR は、引数の無い `mktemp -d` には届かない。絞った make の実行そのものは回していない)
    - 同じ形の洗い出し: `go_autobuild_exec` の入口に、HOME と祖先のコマンドを記録する一時の計装を入れ、cache を実の場所に固定したうえで `make test-discovered` を回した (636 回の呼び出し)。HOME が実物でない呼び出しは 13 回で、全部 termwidth。出元は `tests/tmux/test_schedule_keys.sh` (自分で HOME を差し替える。9 回) と、本物の conf を読む隔離サーバ (isolate_env.sh を source するテスト。4 回)。計装は commit していない
  - 直したこと: `tests/lib/pin_go_caches.sh` を足した。HOME を差し替える前に source すると、`go env GOMODCACHE GOCACHE` の今の値を環境変数に固定する (親が決めていれば上書きしない。go が無ければ何もしない)。`tests/tmux/lib/isolate_env.sh`・`tests/tmux/test_schedule_keys.sh`・`tests/tmux/test_fork_scratch.sh` (macOS では skip。CI で同じ形になる) が、HOME の差し替えの前に source する。入口は `tests/CLAUDE.md` の「tmux を触るテスト」
    - 採らなかった案: 後始末で `chmod -R u+w` してから消す (残骸は消えるが、テストのたびの取得と空の cache からのビルドが残る)。`go_autobuild.zsh` の側で実の HOME を引く (HOME を変えたのはテストで、本番の道具にテストのための分岐が入る。実の HOME に書けない環境で、今は通るビルドが落ちうる)
    - 確かめた: 直した後、未ビルドの状態から `./tests/tmux/test_tmux.sh` を直接回して rc=0、termwidth はビルドされ、`$TMPDIR` に増えたものは 0 件、`Permission denied` も 0 件
  - テスト `tests/scripts/test_isolated_home_keeps_go_caches.sh`: isolate_env.sh を bash と zsh で source した後の `go env` が実の場所のままであること (固定しなければ動くことを負の対照で先に見る)・親の値を上書きしないこと・go が無くても通ること・3 つのファイルが HOME の差し替えより前に source していること
    - 実装をわざと壊して確かめた (mutate-verify、3 本とも rc=0): isolate_env.sh から source の行を外す → bash / zsh の「cache の場所が動いた」と「source していない」の 3 件が red。`test_schedule_keys.sh` で source を HOME の差し替えの後へ動かす → 順序の 1 件だけが red。helper から GOCACHE の export を外す → bash / zsh の 2 件が red (GOMODCACHE は実の場所のまま)
    - `make test-lint`・`make test-dir DIR=tests/tmux`・`make test-dir DIR=tests/scripts` は rc=0 (`make test` の通しは回していない)
  - 残ったもの:
    - 測るために回した直す前の 1 回分 (`$TMPDIR/tmp.dDrfnCYJtl`。5.7M) が残っている。`$TMPDIR` の直下を直接消す操作は hook が止めるので、cleanup-tmp-dir (`bin/tmpclean`) で片付ける
    - 隔離した HOME では go の設定ファイル (`$HOME/Library/Application Support/go/env`) も読まれず、テストの中でビルドされた termwidth には `GOFLAGS=-trimpath` が付かない (`go env GOFLAGS` が空になることは測った)。成果物は worktree に残ってそのまま使われる。GOENV を固定すると、HOME の隔離を頼りに `go env -w` を打つテストが実のファイルを書き換えるので、固定していない。実害は未確認
    - 未確認: ここに挙げた 3 つ以外のテストが HOME を差し替えて go の道具のビルドに届く形。洗い出しは `make test-discovered` の 1 回で、bats と CI でしか走らないテスト (`test_fork_scratch.sh`) は入っていない。新しく書かれるテストを止める検査も置いていない (届くかは起こすスクリプトの中身に依り、字面では決まらない)
    - 未確認: `make test-dir DIR=tests/scripts` の間に `$TMPDIR` に空のファイル `tmp.Jr1XqImvnn` が 1 件できた。この形 (dir ではなくファイル) の出元は調べていない (別のセッションの分かもしれない)
  - この項で、この issue の進捗の項目は全部済んだ (上の「直さずに記録したもの」と、この項の「残ったもの」は残る)
