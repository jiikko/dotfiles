# 1126 (bug): scratch の popup を開いた client が描き直され続け、tmux サーバが CPU 100% になった

> 🚨 **担当中: kojiM3MBP (glogx)**（2026-12-01〜）

起票日: 2026-12-01

## 概要

2026-12-01 22:48 頃から、本番の tmux サーバ (tmux 3.7c・pid 61035・51 日稼働) が CPU 81〜100% を使い続けた。
負荷は 1 本の client (ttys002) への描き直しに集中していた。その client の上には、9 分前に開いた scratch の popup があった。
その popup の中の client を detach すると (popup も閉じる)、CPU は 2% に戻った。描き直しが止まらなかった仕組みは分かっていない。

## 詳細 (観測。2026-12-01 に採った値)

時系列 (`~/.cache/tt-restore-trigger.log` と、watchdog が 22:48:38 に撮った `.ps` の経過時間):

- 22:39:28 `scratch-popup-start client=/dev/ttys002 session=ubiregi-server size=241x77 tty=/dev/ttys036` (10 秒前に同じ client で閉じて開き直し)。中の client は 190x55
- 22:48:23 頃 ttys009 (301x87) で scratch の popup が開き、中の client (pid 95348) が scratch に attach した。
  ログの start の行は 22:48:45 だが、`.ps` では popup (95343) と attach (95348) が経過 00:15。ログの書き手の `tmux list-clients` (95367) も経過 00:15 のまま返っていなかったので、ログの時刻は詰まったサーバを待って書いた時刻
- 22:48:26 頃以前 busy の始まり。watchdog は 85% 以上の窓 (6 秒) が 2 つ続いたときに撮る (`server-busy ... windows=2 window=6s` が 22:48:38)
- 22:48:45〜47 ttys009 の popup を閉じて開き直し、ttys000 でも開いた
- 22:52:58 `scratch-popup-end client=/dev/ttys002` (この session で `detach-client -t /dev/ttys036` を打った)

client ごとの書き込みの増え方 (`list-clients -F '#{client_tty} #{client_written}'`。22:51:45 と 22:51:50 の 2 回の差。`tmp/tmux-cpu-2026-12-01/w1`・`w2`):

| client | 何か | 書き込み |
|---|---|---|
| ttys002 | ubiregi-server の client (popup の外側。client_activity は 22:39:28 のまま) | 約 1.95MB/s |
| ttys036 | その popup の中の `tmux attach -t scratch` (190x55) | 5 秒で 38 バイト (累計 4,297,127,437。2³² = 4,294,967,296 をわずかに超えた所。偶然かは不明) |
| ttys000・ttys009 | 22:48 に popup を開いた外側の client | 約 54KB/s |
| ttys091・ttys048 | その popup の中の scratch の client (238x63) | 約 18KB/s |

この後 2 秒おきに 3 回測り直した値 (この session の端末の出力だけで、ファイルには残していない): ttys002 は 1.92〜1.97MB/s、ttys036 は 0KB/s。

- detach の後 (22:53:02 と 22:53:04 の 2 回): ttys002 は 0。サーバの CPU は 2.1〜2.2% (`top -l 3 -s 1 -pid 61035`。端末の出力だけ)
- detach の時点で、scratch の client 3 本はどれも scratch session の window 7 (Claude Code が 2 本動いている window) を表示していた。window 7 は 238x62 で、ttys036 の client (190x55) より大きい。
  window-size は latest。ttys009 の大きい client の attach で window が大きくなったかは記録が無く、未確認
- floating pane は 0 本、`@agent_panel_on` は未設定 (どちらも端末の出力だけ)。`_tmux.conf` のエージェントパネルの節にある 3.7b の CPU 100% のバグ (右寄せの floating pane) の条件には当たらない

スタック:

- 検知の時点 (watchdog の `tt-server-busy-20261201T224838-61035.sample`): 全 4244 サンプルが `server_client_loop` → `screen_redraw_screen` → `tty_draw_line` (pane の中身の描画)
- 22:49:33 (手で採った `sample 61035 3`。`tmp/tmux-cpu-2026-12-01/sample.txt`): 2237 サンプル中 1199 が `screen_redraw_screen` → `status_redraw` → `format_expand_time`
  (ステータス行の展開。入れ子の条件ごとに `strftime` → `tzset` がタイムゾーンのファイルを開き直す)。249 が `popup_draw_cb`
- ステータス行の展開 1 回は約 2ms (`display -p -c <client> '#{E:status-format[0]}'` 5 回の平均 12.7ms から、client の起動分 10.9ms を引いた値。端末の出力だけ)。
  単独では重くないので、負荷の正体は回数 (描き直しが止まらないこと)

## 分かっていないこと

- ttys002 を描き直し続けた理由。中の client への書き込みはほぼ止まっていたので、popup の中身の変化が引き金だとは言えない
- 始まりの引き金。記録から出る候補は、22:48:23 頃の 2 本目の scratch の client (ttys009 の popup の中。ttys036 より大きい) の attach。
  window-size latest で window 7 が ttys036 の client より大きくなり、小さい client の描き直しが止まらなくなった、という仮説は未検証
- 中の client が 4.3GB を受け取ってから止まった理由 (popup の pty が詰まったか)
- detach で中の client と popup の両方が消えたので、どちらが消えたことで負荷が止まったかは分けられない

## 対応方針

1. 次に起きたとき、どの client かを名指せるように、watchdog が busy を検知したら `list-clients` の `client_written`・大きさ・session・window と popup の有無も撮る
   - 🚨 `scripts/tmux_server_watchdog.sh` は「判定に tmux への問い合わせを使わない」(固まったサーバに並ぶと返らない) を守っている。
     今回、busy の最中の `list-clients` (ログの書き手) は 15 秒以上返らなかった。TT_HEALTH_TIMEOUT (5 秒) の上限では撮れない公算が大きい。
     撮るなら背景で起こし、撮れなかった回を「時間切れ」として記録に残す形にする (空のファイルを「client 0 本」と読ませない)
   - `HEALTH_RUNTIMEOUT` は runtimeout が無い・壊れているときに空になり、上限なしで走る。空のときは撮らない
   - 新しく撮るファイルも、`capture_busy` の世代の整理 (`.ps` と `.sample` を TT_BUSY_KEEP 組だけ残す) に入れる
   - 安全機構の変更なので、敵対的レビューを通す
2. 再現を試すなら隔離サーバ (`-L`) で。条件: tmux 3.7c・status-interval 1 と今の status-format・window-size latest。
   - 外側の client は pty の driver で起こす (display-popup には端末に付いた client が要る)
   - popup の中では `tmux -L <名前> attach -t <session>` を打つ。`scripts/tmux_scratch_popup.sh` の `--inner` は `unset TMUX TMUX_TMPDIR` してから素の `tmux attach` を打つので、そのまま使うと本番のサーバに繋がる
   - 小さい popup の client が見ている window を、画面を書き換え続けるプロセスで動かし、後から大きい client を同じ session に attach して、外側の client の `client_written` の増え方を見る
3. 仕組みが分かるまで、scratch の popup の作りは変えない (同じサーバへの入れ子の attach は意図した作り。`scripts/tmux_scratch_popup.sh` の冒頭)

起きたときの止め方: `list-clients -F '#{client_tty} #{client_written}'` を数秒あけて 2 回撮り、増え方の大きい client を探す。その上の popup の中の client を `detach-client -t <中の tty>` で閉じる (サーバも session も殺さない)。

watchdog が撮った表は、trigger log の `server-busy` の行の `clients=` のファイル (`~/.cache/tt-server-busy-*.clients`)。タブ区切りで、2 回分 (3 秒あけ) がそのまま入っている。
同じ client の `client_written` (7 列目) の 2 回目 - 1 回目が大きい client が描き直されている。`client_discarded` (8 列目) の増えは遅い端末で捨てた量。最後の列 `server_pid` が見出しの `pid=` と違う行は、撮っている間に同じ socket へ立った別のサーバのもの。`client_size` と `window_size` (5・6 列目) の組と `window_index` で、小さい client が大きい window を見ていないかを見る。
`# sample=N ... status=timeout` はその回の list-clients が上限 (30 秒) で返らなかったこと、`# skipped reason=...` は runtimeout が使えず撮らなかったこと (client 0 本ではない)。`# done` が無いファイルは撮影が途中で止まった (背景の撮影が外から kill された等。`status=failed rc=137` は KILL の残り) ので、行が無くても client 0 本と読まない。

## 関連ファイル

- `scripts/tmux_server_watchdog.sh` (busy の検知と撮影。`capture_busy`)
- `scripts/tmux_scratch_popup.sh` (scratch の popup)
- 証拠: `~/.cache/tt-server-busy-20261201T224838-61035.sample` / `.ps` (watchdog は新しい 10 組だけ残す。`TT_BUSY_KEEP`)。
  `tmp/tmux-cpu-2026-12-01/` (本体 checkout の tmp。ignore されているので、片付けると消える)

## 進捗

- [x] 2026-12-01 ttys002 の popup の中の client を detach して負荷を止めた
- [x] 2026-12-01 反証レビュー (1 体): P1 1 件 (ttys009 の popup が開いた時刻の誤り。ログの時刻ではなく `.ps` の経過時間で直した)・P2 3 件・P3 を本文に反映
- [x] 1. watchdog の撮影に client の表 (`.clients`) を足した。2026-12-01 実装・テスト・変異検証済み。敵対的レビューは main agent が通す
- [ ] 2. 隔離サーバでの再現 (未着手)
