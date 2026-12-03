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
| error-handling | 2 (Q-1・Q-2)・却下 1 | Q-1: `tmux_resurrect_save.sh` の `tt_save_main` が lock 待ちの時間切れ (15 秒) で理由を残さずに rc=1 で抜ける。debounce の経路では何も残らず、periodic では理由の無い `periodic-save rc=1` だけ。Q-2: `tmux_resurrect_debounced_save.sh` が token の書き込み・mv の失敗と `tt_run_resurrect_save` の rc=2 (保存の wrapper が未設定か実行不可) を記録せずに捨てる。出力を捨てるのは scripts/CLAUDE.md の無音の契約どおりだが、同じ節の「失敗の観測はログが担う」が守られていない。却下: watchdog の `[ -x "$TT_HEALTH_SCRIPT" ] \|\| return 0` は本番では既定のパス (追跡された +x のファイル) しか取らず、checkout が壊れたときだけ起きる。sample の失敗は server-busy の行に sample= のファイルが無いことで見える設計。gum が無いときの確認の popup が rc=127 で閉じるのは scripts/CLAUDE.md の決定 |
| false-green | 0 (本番の検査だけ) | `tmux_verify_restore.sh`・`tmux_snapshot_health.sh`・`tmux_version_gte.sh` は 0 件・判定不能を失敗にする。テスト側 (skip・0 件・Makefile への配線) は、この群では読み切れなかったのでテストの群で見る |
| concurrency | 4 (K-1・K-6・K-7・K-8)・却下 4 | K-1: `tmux_snapshot_health.sh` が `pane_contents.tar.gz` を lock も読み直しも無く `gzip -t`・`tar tzf` で見る。vendor の保存は同じファイルへ `tar \| gzip >` で上書きするので、watchdog の 300 秒ごとの検査が書き込み中に当たると、壊れている・pane 0 件と誤報の toast が 1 回出る (復元は止めない)。K-6: `tt_prune_log_lines` (guards.sh) の `tail > tmp; mv` は、tail の後・mv の前に `>>` で足された行を捨てる (刈る回だけ。コメントの「取りこぼさない」は誤り)。watchdog の判定はこのログを読む。K-7: `tmux_schedule_keys.sh` の `refresh_pane_indicator` が job を数えてから `@schedkeys-at` を書くので、同じ pane の作成と取り消し・発火が数十 ms で重なると表示が古い件数で上書きされる (予約そのものは正しい)。K-8: `tmux_agent_panel.sh` の `cmd_follow` の lock の奪取 (5 秒より古ければ rmdir → mkdir) が 2 手で、同時に 2 本が奪うと panel を二重に作る (guards.sh の `tt_lock_acquire` は `.steal` で直列化している)。却下: 保存の lock の mkdir 直後に奪われる (owner が空なら mtime の TTL で判定する。残る数 ms の窓はコメントで許容済み)。手動復元が自動復元と重なって作業 pane を消す (`@resurrect-never-overwrite on` で塞いである)。`@treefiler_pane`・`@glogx_client` を global option で渡す (popup の `-e` は format を展開しない。1106・1148 と glogx の `scratchClientOption` に実測と許容)。toast の記憶の trim の競合 (コメントで許容。ただし「多めに覚える方向にしか壊れない」は不正確で、1 件落ちて偽の閉じ通知が出うる) |
| performance | 0 | ignite の 1 回の費用は `tests/tmux/bench_budgets.ci` に予算がある。status の format と hook の fork の数は 1087・1126・547 (open) と docs で扱い済み。未確認: `tmux_agent_panel.sh unfocus` が panel を出していないときも `list-panes -a` を毎回走らせる (発火の頻度と所要は測っていない)。`_tt_gc_stale_holds` の hold ごとの `list-panes` は起動時だけで件数は少ない見込み |
未確認 (発見にしていない): `_tmux_window_name.zsh` のスタンプの間引き 3 秒と `@fade-step-secs` の大小は、コメントと `docs/tmux-window-fade.md` の約束だけで機械の検査が無い (違反は再現していない)。
