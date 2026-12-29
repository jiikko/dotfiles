# 1150 (research): tmux の設定と tmux から呼ぶスクリプトの全観点の監査 (2026-12-03。直接実行) — 全数勘定と、直さないと決めたもの

起票日: 2026-12-03

## 概要

audit skill の全監査タイプを、tmux の設定 (`_tmux.conf`) と、tmux から呼ぶスクリプト (bind・hook・run-shell・command-alias の呼び先と、それらが source / 呼ぶもの) に直列で回す。前回の同じ範囲の監査は 011 (2026-07-10)。
本文 (観点ごとの結果) はタイプを回すたびに足す。

## 走査した母集合

- 本番 43 ファイル・6,561 行: `_tmux.conf`、`scripts/tmux_*.sh` (29)、`scripts/lib/tmux_*.sh` (4)、`bin/tmux`、`bin/tmux-toast`、`_claude/hooks/tmux-*.sh` (3)、`zshlib/_tmux_*.zsh` (2)・`zshlib/tmux-window-name.yaml`、`.tmux-version`。
  数え方: `_tmux.conf` から `grep -oE '(scripts|bin|zshlib|_claude)/…'` で呼び先を抜き、各スクリプトの呼び出し元を `git grep -l -F <名前>` で辿った (conf から直接呼ばれない `tmux_reap_orphan_servers.sh`・`tmux_restore_runner.sh`・`tmux_snapshot_health.sh`・`tmux_scratch_popup_log.sh` は呼び出し元のスクリプト経由)
- テスト 54 ファイル・11,549 行 (`tests/tmux/`・`tests/zshrc/tmux-session/`・`tests/zshrc/tmux-window-name/`・`tests/claude/test_*tmux*`)
- 仕様: `docs/tmux-*.md`・`docs/tools/tmux.md`・`docs/claude-fork-popup.md`・`docs/theme-colors.md`・`scripts/CLAUDE.md`
- 範囲外: `vendor/tmux-plugins` (第三者。conf が渡す値と上書きの順序だけ見る)、src/ の Go アプリ (glogx は 1148 で同日に監査済み)
- 回し方: タイプ群ごとに、読み取りだけのサブエージェント 1 体が本番の全ファイルを読み (ファイルごとに「候補あり / 候補なし」を返させた。未読 0)、発見 1 件ごとに別の 1 体が反証し、main が残ったものをコードで確かめた。群は直列

## 観点ごとの結果

| 観点 | 結果 | 攻めた所・報告しなかった理由 |
|---|---|---|
| duplication | 2 (D-2・D-3) | D-2: `tmux_resurrect_save.sh` の `tt_save_lock_older_than` が `find -mmin -N` で lock の古さを判定する。guards.sh の `tt_lock_dir_older_than` が禁じている形 (mtime が未来にずれた取り残しを「新しい」と答え続ける)。届くのは owner の pid が空のときと起動時刻で同定できないときの 2 経路だけで、ずれた mtime と重なる必要がある (稀)。guards.sh の「寄せていない」は奪取の方針の話で、判定の式は含まない。D-3: `tmux_schedule_keys.sh` の job file (5 行) を、書き手と読み手 5 か所が行番号で別々に読む。今は壊れていない (形式を変えたときに読み違える)。`read_job` へは寄せられない (`refresh_pane_indicator` と `cancel_job` の 🚨: 呼び出し側の `REPLY_*` を上書きする) |
| entry-parity | 1 (D-6)・却下 1 (D-4) | D-6: `tmux_fzf_pane_move.sh get` と `tmux_fzf_jump.sh` は入口が無い (bind g / f の撤去はユーザー決定で、`_tmux.conf` と `docs/tmux-as-platform.md` に記録)。スクリプトを残すか消すかは決めた記録が無い。`tmux_fzf_pane_move.sh` 冒頭の「bind g / bind G から呼ばれる」は古い。D-4 却下: 復元 (`tmux_restore_runner.sh`) は archive を `gzip -t` だけで見て、健診 (`tmux_snapshot_health.sh`) は pane-* の数まで照合する。復元は壊れていても続ける仕様 (runner のコメント「layout だけでも戻す価値がある」) で、欠けは健診が知らせるので、復元の側で数えても結果は変わらない |
| design | 却下 1 (D-1) | `@claude_state` の状態語を読み手 4 か所 (conf・agent panel・agent jump・mark-seen) が別々に解釈する。071 で記録済み (未着手・trigger 待ち)。mark-seen の完全一致は仕様 (`tmux-pane-state.sh` 冒頭の bg-stuck の項)。今ある変種 (bg 停滞) は部分一致で吸収され、どの照合にも当たらない新しい語を足したときだけ灰に落ちる。再提起するなら、どの読み手にも当たらない状態語を足す変更を添える |
| duplication (却下) | 却下 1 (D-5) | `tmux_reap_orphan_servers.sh` が trigger log へ手で追記する (`#!/bin/sh` で guards.sh を source できない)。書式は `tests/tmux/test_reap_orphan_servers.sh` が正規表現で、書き手の増加は `make test-trigger-log-writers` が止める。watchdog はこの行を読まない。079・776 で決着済み |
| responsibility / polymorphism / leaky-abstraction / encapsulation / ui-components | 0 | `tmux_server_watchdog.sh`・`tmux_resurrect_save.sh`・`_tt_impl` の責務の混在はコメントで意図が書かれ、分割で 3 問のどれも良くならない (`_tt_impl` は復元の待ちと attach が 1 つの状態機械で、分けると排他の境界を割る)。`TT_POPUP_SESSION_RE` は registry が 1 か所。`bin/tmux` は実体を絶対パスで解決して自己参照を検出する。trigger log への書き込みは `tt_trigger_log` 経由 (例外は D-5 だけ)。保存の入口 (C-s・hook・periodic・kill の直前保存・continuum) は wrapper 1 本に集まる。t / tt の入口はどちらも `_tt_sanitize_session_name` と `_tt_require_tty` を通る。panel の列は glyph 1 種で幅が揃う |
| broken-code | 1 (B-1) | `tmux_schedule_keys.sh` の `refresh_session_status` が予約の件数を `grep -cx -- "$sess"` (基本正規表現) で数える。tt の名前の整え方は `.` `:` `#` しか置き換えないので、`[ ] * ^ $ \` を含む dir 名のセッションで予約の件数を取り違え、status の 2 行目が出ない・別のセッションの件数を数える。conf の引数の数と順・shebang と構文・書き出しと読み戻しの対 (owner 行・trigger log・job file) は食い違いなし |
| security | 1 (B-2) | `_claude/hooks/tmux-pane-state.sh` の `say_if_hidden` が、セッション名で始まる文を `--` 無しで `say` に渡す。`-` で始まるセッション名 (自分で付けたものだけ。外から制御する経路は無い) で、見えていない window の通知が say のオプションとして読まれる。conf の format をシェルへ埋め込む箇所は全部 `#{q:}` か単一引用符の中の環境変数で、注入は見つからなかった (bind C-v の `#{client_name}` が引用符なしなのは、クライアント名 (`/dev/ttys…`) をユーザー以外が決められないので数えない)。`tmux_extract_popup.sh` は貼るだけで Enter を送らない |
| resource-leaks | 0 | watchdog の capture と pslog の世代の上限、背景の subshell は `runtimeout` で上限あり、lock は EXIT trap で解放、`tmux_periodic_save.sh` は SIGTERM の後に眠ったままの sleep が残るだけ。未確認: 予約入力の取り消し (`cancel_job`) とサーバ終了で、発火待ちの bash の子の `sleep` (最長 30 日) が残るか (CPU は使わない。実測していない) |
| dead-code | 2 (Q-3・Q-4)・D-6 と同じ 2 | Q-3: `bin/tmux` の kill の判定の速い経路で、`*' kill-s'*` が `*'kill-s'*` に包含され冗長 (挙動は同じ)。Q-4: `tmux_schedule_keys.sh` の `new_reservation` が受け取る `label` を使わない (job の書式に label が無い)。`tmux_fzf_jump.sh` と `tmux_fzf_pane_move.sh get` の入口が無いのは D-6 と同じ (17f048111 で bind g の撤去はユーザー指示・スクリプト本体は残置と記録)。conf の `set -g @…` は全部読み手がある、hook の index・command-alias[100..109] も使われている。`tmux_fork_popup.sh` は bind b を A/B 観測のために止めている (`docs/claude-fork-popup.md`) |
| error-handling | 2 (Q-1・Q-2)・却下 1 | Q-1: `tmux_resurrect_save.sh` の `tt_save_main` が lock 待ちの時間切れ (15 秒) で理由を残さずに rc=1 で抜ける。debounce の経路では何も残らず、periodic では理由の無い `periodic-save rc=1` だけ。Q-2: `tmux_resurrect_debounced_save.sh` が token の書き込み・mv の失敗と `tt_run_resurrect_save` の rc=2 (保存の wrapper が未設定か実行不可) を記録せずに捨てる。出力を捨てるのは scripts/CLAUDE.md の無音の契約どおりだが、同じ節の「失敗の観測はログが担う」が守られていない。却下: watchdog の `[ -x "$TT_HEALTH_SCRIPT" ] \|\| return 0` は本番では指定しないときのパス (追跡された +x のファイル) しか取らず、checkout が壊れたときだけ起きる。sample の失敗は server-busy の行に sample= のファイルが無いことで見える設計。gum が無いときの確認の popup が rc=127 で閉じるのは scripts/CLAUDE.md の決定 |
| false-green | 0 (本番の検査だけ) | `tmux_verify_restore.sh`・`tmux_snapshot_health.sh`・`tmux_version_gte.sh` は 0 件・判定不能を失敗にする。テスト側 (skip・0 件・Makefile への配線) は、この群では読み切れなかったのでテストの群で見る |
| concurrency | 4 (K-1・K-6・K-7・K-8)・却下 4 | K-1: `tmux_snapshot_health.sh` が `pane_contents.tar.gz` を lock も読み直しも無く `gzip -t`・`tar tzf` で見る。vendor の保存は同じファイルへ `tar \| gzip >` で上書きするので、watchdog の 300 秒ごとの検査が書き込み中に当たると、壊れている・pane 0 件と誤報の toast が 1 回出る (復元は止めない)。K-6: `tt_prune_log_lines` (guards.sh) の `tail > tmp; mv` は、tail の後・mv の前に `>>` で足された行を捨てる (刈る回だけ。コメントの「取りこぼさない」は誤り)。watchdog の判定はこのログを読む。K-7: `tmux_schedule_keys.sh` の `refresh_pane_indicator` が job を数えてから `@schedkeys-at` を書くので、同じ pane の作成と取り消し・発火が数十 ms で重なると表示が古い件数で上書きされる (予約そのものは正しい)。K-8: `tmux_agent_panel.sh` の `cmd_follow` の lock の奪取 (5 秒より古ければ rmdir → mkdir) が 2 手で、同時に 2 本が奪うと panel を二重に作る (guards.sh の `tt_lock_acquire` は `.steal` で直列化している)。却下: 保存の lock の mkdir 直後に奪われる (owner が空なら mtime の TTL で判定する。残る数 ms の窓はコメントで許容済み)。手動復元が自動復元と重なって作業 pane を消す (`@resurrect-never-overwrite on` で塞いである)。`@treefiler_pane`・`@glogx_client` を global option で渡す (popup の `-e` は format を展開しない。1106・1148 と glogx の `scratchClientOption` に実測と許容)。toast の記憶の trim の競合 (コメントで許容。ただし「多めに覚える方向にしか壊れない」は不正確で、1 件落ちて偽の閉じ通知が出うる) |
| performance | 0 | ignite の 1 回の費用は `tests/tmux/bench_budgets.ci` に予算がある。status の format と hook の fork の数は 1087・1126・547 (open) と docs で扱い済み。未確認: `tmux_agent_panel.sh unfocus` が panel を出していないときも `list-panes -a` を毎回走らせる (発火の頻度と所要は測っていない)。`_tt_gc_stale_holds` の hold ごとの `list-panes` は起動時だけで件数は少ない見込み |
| false-green (テスト) | 13 (T-1・T-3・TC-1・TC-2・TC-4・TP-2・TP-3・TD-1・TD-3・TD-4・TD-6・TD-7・TC-7 は却下) | T-1: `tests/zshrc/tmux-window-name/test_tmux_window_name.sh` の Test 7 は何が起きても通り、Test 14 は判定の式をテストの中に写して検査し、`run_zsh` が `TMUX` を立てないので本物の `_tmux_preexec`・`_tmux_precmd`・`_tmux_stamp_window_touched` が一度も走らない。T-3: `tests/tmux/bench_tmux.sh` が `draw_once` と mark-seen の rc を見ずに時間を測る (失敗した描画の短い所要が予算に入る)。TC-1: `test_schedule_keys.sh` の「別サーバの予約は同じ pane id でも数えない」の fixture (別 socket + pid 7777) は、wizard の冒頭の `prune_stale` が先に消すので、`refresh_pane_indicator` のサーバの照合を外しても緑 (同じ罠への注記は foreign2 にだけある)。TC-2: `test_resurrect_save_lock.sh` は `tt_proc_starttime` が空を返すと期待値を縮退側へ切り替える (macOS では lstart は必ず取れる。issue 133 の後は不要な枝)。TC-4: 同 `read_job` の漏れの検査が、一覧が作られたことを確かめない。TP-2: `test_tmux_toast.sh` の pane を作れないケースが「無音」を掲げながら stderr を捨てて rc だけを見る。TP-3: `test_resurrect_save_archive.sh` 5b・6 が行の周辺 8 行に関数名があるかだけを見る (コメントアウトでも通る)。TD-1: `test_snapshot_health.sh` が watchdog の不在を一度も NG にしない。TD-3: `test_restore_runner.sh` が `set-option -gu @tt-restore-complete` (前回の成功の印を降ろす) を検査しない。TD-4: 同、TERM / INT の後始末 (lock の解放・reason=interrupted) のケースが無い。TD-6: `test_bell_band_passes_keys.sh` の「帯が出たことを確かめる」は、テストが足した run-shell の印を待つだけ (帯そのものは見ていない)。TD-7: `tests/tmux/lib/kill_socket.sh` の `tt__pid_of_socket` はコメントで「曖昧なら撃たない・消さない」と言うが、複数ヒット・lsof の失敗を空 + rc=0 で返し、呼び出し側は持ち主が居ないと読んで socket を消す。却下 TC-7: `test_schedule_keys.sh` の `ps -ww` の静的な grep は macOS では守る対象が無いが、外しても壊れるのは `-ww` を消したときだけで害は無い (消すならテストの削除の手続きが要り、得るものが無い) |
| test-cleanup / test-helpers | 9 (T-4・T-6・TC-3・TC-6・TP-1・TD-2・TD-5・TD-8・TC-5)・却下 1 (TH-1) | T-4: `test_socket_cleanup.sh` の ⑤ の WIRED の一覧に 3 本 (`test_bell_band_passes_keys.sh`・`test_treefiler_popup_cd.sh`・`test_window_fade_render.sh`) が無い (今は全部配線済み)。T-6: `test_tmux.sh` の zsh の `print -u2 "…"` の中のバッククォートがコマンド置換になる。TC-3: `test_tt.sh` の Part 2 (ラッパーの再評価) は tmux の stub も `unset TMUX` も無く、検出したい退行が起きると本物の `_tt_impl` が本番のサーバへ new-session を打つ。TC-6: `test_schedule_keys.sh` の `backdate`・`fmt_hm` が GNU の `date -d` の枝を持つ (issue 133 の後は不要)。TP-1: `test_periodic_save.sh` の lock 取得失敗のケースの `assert_not_called "save ran"` は、fake が書く行 (`save quiet`) と文字列が違い、何が起きても通る。TD-2: `test_snapshot_health.sh` が `stub_env.sh` の契約 (`FAKE_PIDS` を宣言して cleanup で回す) を守らず、watchdog 役の `sleep 300` が残る。TD-5: `test_restore_runner.sh` の (1)(2)(3)(6) が実 HOME の `~/.cache/tt-restore-run/lock` を取りに行く。TD-8: date の stub (`STUB_NOW`) が 3 本、fzf の stub が 2 本に逐語で写されている。TC-5: hook の判定のハーネス (`decision()`) が `tests/claude` の 4 本に写されている (tmux のものは 1 本だけで、範囲の外へ広がる)。却下 TH-1: `ok`/`ng`/`bad` の定義が tests/ の 91 本で割れている。壊れる経路が無い整理の提案で、tmux の範囲を超える |
| ux / dependency / ci / general | 0 | ux: キー割当の衝突・popup の閉じ方・確認の gum・toast・全角半角の桁を見た。決めた記録 (conf の 🚨・scripts/CLAUDE.md) を超えるものは無い。dependency: vendor の resurrect / continuum / smooth-scroll の局所パッチは `VERSIONS.txt` に記録済み、tpm は未使用で `docs/tmux-plugins.md` に決定済み。ci: `bench.yml`・`tests.yml` の paths-ignore は tmux のファイルを落とさず、`tests/tmux` は `SERIAL_TEST_DIRS` から make test と CI に届く。general: `tmux_extract_popup.sh`・`tmux_reap_orphan_servers.sh`・`tmux_fzf_window_picker.sh` に Linux / GNU / CI の Linux を前提にした古いコメントが残る (挙動は変わらない。直すときに一緒に消す)。未確認: 予約の発火の `sleep` が Mac のスリープをまたいだときの遅れ、`say -v Kyoko` の音声が無い機械での振る舞い、`bin/tmux` の `REAL=/opt/homebrew/bin/tmux` が Intel の Homebrew で外れること (macOS 専用・Apple Silicon の前提) |
| lint-from-done | 0 (再発 1 は K-8 で数え済み) | 母集合: `issues/done` と `issues/epic/*/done` の bug / ux のうち本文に tmux を含む 61 件 (題名で分類。tmux の本番の不具合は 068・069・096・103・1090・189・schedkeys の一時ファイル 2 件・テストの隔離 socket の残骸・floating pane のハング・500・783 の 12 件)。096 (`\| grep -q`) は `make test-pipefail-grep-q`、テストの TMPDIR の撒き散らしは各テストの隔離、189 は fixture (TC-1 で穴を塞いだ) が止める。103 (奪取が非アトミックで二重に走る) と同じ形が `tmux_agent_panel.sh` の `cmd_follow` に残っていた (K-8)。字句の検査にはまだ落としていない。guards.sh をファイルごと外し、`tmux_resurrect_save.sh` の自前の `mkdir` と `rmdir` の 2 行に allow の印を付ければ、今の木で誤検出 0 の検査にできる見込み (`scripts/check_trigger_log_writers.sh` と同じ形。rule-harvest の反証レビューの指摘。作るかはユーザーに諮った)。K-8 を直すと、lock の奪取を自前で書くのは guards.sh の `tt_lock_acquire` だけになる |
未確認 (発見にしていない): `_tmux_window_name.zsh` のスタンプの間引き 3 秒と `@fade-step-secs` の大小は、コメントと `docs/tmux-window-fade.md` の約束だけで機械の検査が無い (違反は再現していない)。

未確認 (テストの群。発火条件を示せなかったもの): `test_deny_bare_tmux_kill.sh` に語頭のバックスラッシュ 1 つ (`\tmux kill-server`) の fixture が無い (二重の形と語の途中の形だけ。hook を実行して確かめていない)。`test_tt.sh` の `assert_line_has` は部分一致で、kill が 1 回だけであることを固定しない。`test_tmux_pane_state_bell.sh` の「ベルを鳴らさない」に、鳴らしたら 1 になる対照が無い。`test_tmux.sh` の conf の警告の検査は閉じた文言の一覧を grep する (別の文言の警告を素通りしうるが、発火する conf の行を実測していない)。`tests/tmux/lib/stop_server.sh` は時間の上限なしに display / kill-server を打つ (無応答のサーバが要り、該当のテストは client を attach しない)。

## 対応

直した (commit の subject):

- D-2・TC-2: `fix(tmux): save の lock の古さを guards.sh の tt_lock_dir_older_than で判定する`
- B-1・Q-3・Q-4・TC-1・TC-4・TC-6: `fix(tmux): 予約入力の件数を固定文字列で数え、テストの素通りを塞ぐ`
- B-2: `fix(tmux): 見えていない pane の読み上げで、文の前に -- を置く`
- Q-1・Q-2: `fix(tmux): 保存しなかった理由を trigger log に残す`
- K-8: `fix(tmux): agent panel の follow の lock を tt_lock_acquire で取る`
  - 776 の「寄せないもの」(経路ごとに lock の方針を分ける。078 と `tt_lock_acquire` の注記) を覆した。旧い方針 (5 秒より古ければ生きている owner からも奪う) は意図した政策ではなく、103 と同じ二重取得の欠陥だった。follow は tmux を数回呼ぶだけで長く握る正当な経路が無い。776 にも 1150 への参照を足した
  - 旧い 5 秒の奪取が隠していた形: follow が生きたまま固まると lock を放さない。tmux が応答しないときは panel の追従そのものが意味を持たず、プロセスが死ねば `tt_lock_acquire` が回収するので受け入れた
  - rc=2 (取得できない) を rc=1 と同じ無音で退くのは変更前と同じ。hook の無音契約で stderr を出せず、観測ログの書き手でもない (理由を `cmd_follow` に書いた)
- K-6: `fix(tmux): 観測ログを上限の 1 割増しまで刈らず、刈る回に行を落とす窓をコメントに書く`
- K-1・TD-1・TD-2: `fix(tmux): 保存の途中の archive を壊れていると報告せず、その回は判定を見送る`
- D-5・D-6・K-5 (コメント): `docs(tmux): 実体と食い違うコメントを直す (toast の切り詰めの競合・入口・Linux 前提)`
- TP-1・TP-2・TP-3: `test(tmux): 何が起きても通っていた 3 つの検査を、守る対象を見る形に直す`
- T-4・T-6: `test(tmux): socket の後始末の配線の一覧に漏れていた 3 本を足し、zsh の失敗文のコマンド置換を外す`
- T-3: `test(tmux): bench が失敗した描画と、サーバに繋がらない mark-seen の回を測らないようにする`
- T-1: `test(tmux): window 名のテストで本物の preexec / precmd の hook を通す`
- TC-3: `test(tmux): tt の再評価の検証を本物の tmux から切り離す`
- TD-3・TD-4・TD-5: `fix(tmux): 復元の runner が TERM / INT の後始末の後に本体へ戻らないようにし、テストで後始末を見る`
- TD-7: `test(tmux): socket の持ち主を判定できないときに、持ち主なしと読んで socket を消さない`
- TD-6: `docs(tmux): bell の帯のテストが確かめる範囲をコメントに正しく書く`
- TD-8: `test(tmux): date と fzf の stub を tests/tmux/lib/stub_bins.sh に寄せる`
- K-1 (敵対的レビュー P2)・未来の mtime (P3): `fix(tmux): layout が進み archive が古いままの保存の途中も見送り、未来の mtime を「書いたばかり」に数えない`
- K-6 の上限の検査 (P3): `fix(tmux): 観測ログの上限が先頭 0・整数でない値のときに、周期保存のループを打ち切らない`
- Q-1 の default socket ゲート・Q-2 のコメント (P3): `fix(tmux): 第 2 サーバの保存は lock を待たず、本番の観測ログにも書かずに最初に退く`
- テストの書き直し (変異で緑のまま・理由を出さずに落ちた 3 本): `test(tmux): 刈らない側の境界と、後始末の順序の検査を、壊したときに理由つきで落ちる形にする`・`test(tmux): tt の再評価の検証で、退行したときに理由を出して落ちるようにする`
- 文書: `docs(tmux): 観測ログの表に保存を見送った理由の行を足し、stub の共有 lib を案内する`
- 2 周目の敵対的レビュー P2-1・P2-2・P3-2 (鮮度)・P3-4: `fix(tmux): 健診の見送りを exit 3 で返し、archive の書き込みに失敗して戻された世代は見送らない`
- 2 周目の P3-1・P3-2 (間隔の引数): `fix(tmux): 観測ログの上限と保存の間隔の引数が 10 桁以上・数字でないときに、算術で回り込ませない`
- 2 周目の P3-3: `docs(tmux): 予約入力の表示が重なる条件と job の行の読み手、debounce の失敗の記録をコメントに正しく書く`
- 回り込む桁の説明 (rule-harvest の反証レビューで見つかった。10 桁からではなく 19 桁から): `docs(tmux): 算術の回り込みは 19 桁からと書き、10 桁で切る理由を上限の大きさに置く`

直さない (理由を該当のコードに書いた。`docs(tmux): 直さないと決めた窓の理由を書く (runner の終わりの印・予約入力の表示と job の行)`):

- D-3: job ファイルの行を位置で読む読み手は 5 つ (`read_job`・`refresh_pane_indicator`・`refresh_session_status`・`prune_stale` の `sed -n 5p` と `head -n 1`・`cancel_job` の `head -n 1`。`prune_stale` は 2 周目のレビューで足した)。今は壊れていない。`read_job` に寄せると呼び出し側の `REPLY_*` を上書きする (各読み手の 🚨)。書き手の `new_reservation` の直前に読み手の一覧を書いた
- K-7: 表示 (`@schedkeys-at`) だけの窓で、予約そのもの (.job) は正しい。同じ pane に同じ HH:MM の予約が 2 件あると、2 つの発火が重なって予約の無い pane に時刻が残りうる (2 周目のレビュー。読んだだけで、再現していない)。`refresh_pane_indicator` の直前に、再現した手順が出たら書いた後に数え直す形で直すと書いた
- TC-5: hook の判定のハーネス (`decision()`) の写しは `tests/claude` の 4 本で、tmux の範囲の外 (ぼやきとして報告した)

## 変異の確認

`bin/mutate-verify-list` で 1 本ずつ当てた。36 本すべて、狙った assert で red (rc=0):
tc2・tc1・tc4・b1・b2・q1・q1b・q2a・q2b・k8・k6・k1・t1・tc3・td3・td4・td7・tp1・tp2・tp3 と、敵対的レビューの後の k1d (SKEW の条件を外す)・k1e (a_age>=0 を外す)・k6u (上限を max*2)・k6i (旧い式に戻す)・k6t (tail に元の値)・q1g (default socket の判定を元の位置へ)、2 周目の敵対的レビューの後の hdir (集める dir の条件を外す)・hrc3 (見送りを exit 0 に戻す)・hfut (鮮度で未来の mtime を採る)・hhave (have_last を l_age>=0 に戻す)・wrc3 (watchdog の 3 を外す)・hlt (a_m < last_mtime を外す)・k6d (prune の 10 桁の上限を外す)・iv / iv0 / ivc (間隔の引数の検査・引数の 0・option の値の 10 桁の上限を外す)。

最初の回で狙いどおりにならなかったもの (テストを直してから当て直した):

- k6: 刈らない側の境界のテストが 9 行で始めていて、刈る式を `> max` に戻しても緑だった → 10 行で始める (判定のときにちょうど 11 行)
- td3・tc3: `set -e` と `pipefail` の下で、検査の前のパイプ・コマンド置換が非 0 で抜け、理由を出さずに落ちた → `|| true` で抜けないようにして、狙った ✗ の行で落ちることを確かめた
- k6i: 最初は stderr を見るテストを書いたが、`tmux_periodic_save.sh` は `exec 2>/dev/null` で stderr を捨てるので緑のまま (検査が vacuous) → 保存が走ったか・刈ったかで見る形に書き直した。旧い式の 08 は bash を終わらせるのではなく、最上位のコマンド (周期保存の while ループ) ごと打ち切る (ループの後の `periodic-save-end` は書かれる)。bash 3.2 と 5 系の両方で、算術の失敗の後に同じ行の後続が走らないことを確かめた
- k1d: 変異の置換が行継続の `\` を残して構文エラー (第 3 の結果) → 置換の範囲を直して当て直した
- ivc: -1 に回り込む 20 桁 (18446744073709551615) だけで当てると、`-gt 0` が先に止めて緑のまま → 1 に回り込む 18446744073709551617 のケースを足した

## 敵対的レビュー

### 1 周目 (修正の全体。opus 1 体)

P1 0・P2 1・P3 10。K-8 (agent panel の lock) と D-2 (save の lock の古さ) は壊せなかった。

- 直した: P2 (layout が進み archive が古いままの保存の途中を壊れていると誤報)・P3 a (archive の未来の mtime を「書いたばかり」と数え、壊れた archive を見送り続ける)・f (上限が整数でない・先頭 0 で算術が失敗する)・g (1 割増しの上側の境界がテストに無い)・h (保存を見送った理由の行と lock 待ちが default socket ゲートの前にある)・i (debounced_save の「rc=1 の理由は wrapper が書く」が不正確)
- 直さない: d (runner の `finished=1` を abort の行の前に置くと、その間の TERM で行が 1 行も残らない。後に置く今の形の窓では行が 2 行になる。行が無いより読めるので今の順のまま。理由を runner に書いた)
- 未検証として残す: b (健診の「archive の指紋が判定の間に変わった」の枝はテストが無い。指紋の前後の読みの間に書き込みを挟む fixture が要り、stub の date / stat を割り込ませる仕掛けが無い)
- 前からあるもの (今回の修正で変わらない): c (restore.sh が終わった後、restore-end の行の前の TERM で restore-end と突合が両方抜ける。窓は数 ms)・e (runner の trap を張る前の TERM で rc=143 のまま落ちる)・j (`tests/tmux/lib/kill_socket.sh` の `tt__pid_of_socket` で socket のパスが無いと「持ち主なし」に数える。TMUX_TMPDIR の fallback の経路。テストの隔離 socket だけが対象)

### 2 周目 (1 周目の指摘を直した差分。opus 1 体)

P1 0・P2 2・P3 4 (中の項目 11)。default socket ゲートを先頭へ動かした変更 (q1g) は壊せなかった。

- 直した:
  - P2-1: 健診の「last を進めた後で archive が前の世代のまま」の見送りが、archive の書き込みに失敗して退避コピーが戻された保存 (`tt_archive_finalize` の修復) と区別できず、pane の出入りが多い使い方では報告が一度も出ない → 時間の窓に加えて、vendor が pane の中身を集める dir (`$rdir/save/pane_contents/`) が空でないことも条件にした (保存が途中で殺されると dir は空にならないので、時間の上限は残す)
  - P2-2: 見送りが exit 0 (= ok) に畳まれ、watchdog が ok と ng を往復して同じ toast を出し直す → 健診は見送りを exit 3 で返し、watchdog の `check_health` は 3 を ok にも ng にも数えない
  - P3-1: 観測ログの上限が 19 桁以上だと 64 bit の算術で回り込み (20 桁の 18446744073709551615 が -1)、ログを 1 行まで刈る → 上限に 10 桁は要らないので、10 桁以上は刈らない (空白入りの値も刈らない。前は `tail -n ' 2'` で刈れていたが、誰も設定しない値なので受け入れた)
  - P3-2: `tt_save_interval_minutes` が引数 (`TT_PERIODIC_DEFAULT_MINUTES`) を検査せず算術に通す → 引数も option の値と同じ検査 (数字だけ・10 桁未満・0 でない) を先に通し、外れたら 15 分。鮮度の判定 (1 節) も未来の archive の mtime を採らない
  - P3-3: コメントの食い違い 3 件 (予約入力の .job を行の位置で読む読み手に `prune_stale` が抜けていた・表示の重なりを「人の操作 2 つ」と書いていた・debounced_save の「保存スクリプト自身の失敗は書かない」)
  - P3-4: テストの穴 (5d が 2 つの窓の取り違えを見ない・last の mtime が未来のケースが無い・archive が last より新しいのに pane が欠けた状態を窓の中で見るケースが無い・20 桁の上限) → 5d を 2 つの窓の間に置き直し、2b・5f・5g・5h・20 桁のケースを足した。last の mtime が未来だと pane の照合ごと飛ばしていたのは前からの穴で、同時に直した (`have_last`)
- 未確認のリスクとして残す: 同じ pane に同じ HH:MM の予約が 2 件あると、2 つの fire が表示の書き直しで重なり、予約の無い pane に時刻の表示が残りうる (`tmux_schedule_keys.sh` の `refresh_pane_indicator`)。読んだだけで、再現していない。再提起するなら、同時刻の予約 2 件で表示が残ることを実測し、書いた後に件数を数え直す形で直す (コメントに書いた)
- 直さない: 時計を戻した直後の保存の途中 (archive が前の世代で mtime が未来) は、WRITING でも SKEW でも見送られず、capture の数十秒だけ誤報が出る。変更前は見送られていた。未来の mtime を「書いたばかり」に数えると壊れた archive を見送り続ける (1 周目の P3 a) ので、時計の巻き戻しの直後の一時的な誤報の方を受け入れる

## 残り (機械化の案。作るかはユーザーに諮った)

rule-harvest の反証レビュー (観点 3) が、文で足した 2 項 (scripts/CLAUDE.md の mkdir の lock・default socket ゲート) を機械に移せる見込みを示した。どれも新しい安全機構で範囲が広がるので、このセッションでは作っていない。

- [ ] `-p` の無い `mkdir` の字句の検査 (`scripts/check_trigger_log_writers.sh` と同じ形。guards.sh をファイルごと外し、`tmux_resurrect_save.sh` の自前の 1 行に allow の印)。今の木で誤検出 0 (観点 3 が全行を列挙)。範囲を bin・zshlib まで広げると、`bin/lib/go_autobuild.zsh` の `_go_autobuild_take_lock` の奪取 (時間切れで `rm -rf` → `mkdir`。103 と同じ形の窓。再現はしていない) も拾う。見ない形: 変数に入れた mkdir・`ln -s`・`set -C`・`mv` での奪取・`tt_lock_acquire` の前に自前で消す形
- [x] `$TMUX` の socket の字面の比較を `tt_on_default_server` の中へ移し、サーバに届かないと通す穴を構造で閉じる。移したら `tmux_scratch_popup_log.sh` の比較と scripts/CLAUDE.md の同じ句を消す → 1241 で解消 (run-shell・hook・popup の子には、サーバ自身の socket を指す `$TMUX` が入る。tmux 3.7c で実測、2026-12-29)
- [ ] ゲートを試すテストが無い観測ログの書き手 3 本 (`tmux_restore_runner.sh`・`tmux_verify_restore.sh`・`tmux_log_conf_source.sh`) と、書き手全体を非 default の stub から起こして本番のログが増えないことを見るテスト

## 決定

- D-6: `tmux_fzf_jump.sh` と `tmux_fzf_pane_move.sh get` は残し、冒頭の古い呼び出し元の記述だけを直す (ユーザー決定 2026-12-03)

## 進捗

- 2026-12-03: 全タイプの監査を終えた。修正のうち D-2・TC-2 (save の lock)、B-1・Q-3・Q-4・TC-1・TC-4・TC-6 (予約入力・bin/tmux) を commit。5h 枠が尽きかけたため、残り (B-2・Q-1・Q-2・K-1・K-5・K-6・K-8・D-5・D-6 のコメント・T-1・T-3・T-4・T-6・TC-3・TP-1〜3・TD-1〜8 と変異の確認・敵対的レビュー・make test・push) は 23:10 のリセットの後に続ける
- 2026-12-04: 残りの修正・変異の確認・1 周目の敵対的レビューと、その指摘の対応を commit。2 周目の敵対的レビュー (P2 2・P3 4) の指摘を直し、変異 10 本を当てて commit。残りは rule-harvest・make test・push
- 2026-12-04: rule-harvest で scripts/CLAUDE.md に 2 項 (mkdir の lock は guards.sh の関数を通す・default socket ゲートは lock を待つ・書くより前に通す) を足した (5 観点の反証レビューを通した。`docs(scripts): mkdir の lock は guards.sh の関数を通し、default socket ゲートは lock を待つ・書くより前に通す`)。機械化の案 3 つは「残り」に書いてユーザーに諮る。残りは make test・push
- 2026-12-04: root の make test (origin/master に rebase した木)。1 回目は test-test-sleeps (今回足したテストの sleep の印の分類 `poll` が語彙の外) が赤 → 直した。2 回目の赤は test-instruction-budget だけで、他の repo の層 (my-products の apps/dropbox-multi-video-player-electron の CLAUDE.md) が定数 OTHER_REPO_RESERVE を 7 字超えたもの (この作業の差分は global 層・dotfiles の層に触れない。1044 は done)。この push の検証はその検査を含まない。watchdog の見送りのテストが「No such file」を 4 行出していたのも直した
