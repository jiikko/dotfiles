# 1185 (feat): codex の run が止まって見えるときに、マシンのスリープ・進んでいない run を検出して知らせる

起票日: 2026-12-13

- 由来: ある Electron アプリ (private repo) で codex-review を回したセッション (2026-12-13)。ユーザーの依頼「codex レビューのプロセスが止まることがたまにあるので、検出できる仕組み・基盤を作っていい。まずは issue に留める」

## 概要

codex-review の反証の周 (R2) が、上限 `-t 2400` (40 分) を過ぎても本文を出さずに 1 時間 31 分走り続け、止まって見えた。
調べると codex は止まっておらず、**マシンが約 76 分スリープしていた**。`runtimeout` の上限はスリープ中に数えないので、壁時計で 40 分を過ぎても止めなかった。
codex-review が codex を起こす経路 (`codex-run` → `codex-fanout` → `runtimeout`、R6 の `runtimeout` の直接起動) には「スリープした」「進んでいない」のどちらも知らせる手段が無く、見ている側 (Claude・人) は「codex が止まった」と区別できない。
(pro-con の dispatcher には transcript の新しい出力で停滞を判定する watchdog がある (`src/pro-con/dispatcher/dispatcher.go` の `watch`) が、codex-run の log は見ない。pro-con は 2026-12-29 に repo から消したので、読むなら git の履歴 (`977beecda` の木))

## 起きたこと (2026-12-13 の実測)

- R1 (`codex-run -t 2400 ro`) は 20:21〜20:40 に起きている間に走り、1140 秒で終わった
- R2 を 20:40 に起こした。`pmset -g log` では、20:55:54 にアイドルスリープ (`Entering Sleep state due to 'Idle Sleep'`) に入り、
  22:11:53 のキー入力 (`Wake from Deep Idle … UserActivity`) まで眠っていた。その間は 10〜60 秒の DarkWake (Maintenance Sleep) が 15 回ほど挟まるだけ
- `pmset -g log` の要の行 (抜粋。時刻はローカル):

  ```
  2026-12-13 20:55:54 +0900 Sleep   Entering Sleep state due to 'Idle Sleep'
  … (21:02〜22:02 に短い DarkWake と Maintenance Sleep の組が続く)
  2026-12-13 22:11:53 +0900 Wake    Wake from Deep Idle … due to … UserActivity
  ```

- 22:12 に `ps` で見ると、`runtimeout 2400 codex exec …` の etime は 01:31:23。`review.out.md` は 0 バイト、`review.log` は 1 MB で、末尾は起きた直後の `ERROR: Reconnecting... 2/5`
  (スリープで切れた通信の張り直し)。log は 22:12:17 まで伸びていた = 起きた後は進んでいた
- 私 (Claude) が `pid` を指定して止めた。起きていた時間は 20:40〜20:55 の約 16 分と DarkWake の合計で、2400 秒には届いていない

## 原因

- `runtimeout` (`src/runtimeout/main.go`) は `time.NewTimer(opt.limit)` で上限を数える。Go の timer は monotonic clock で、darwin では `mach_absolute_time` を使う
  (go1.26.0 の `runtime/sys_darwin.go` の `nanotime1` が `nanotime_trampoline` (`runtime/sys_darwin_arm64.s`) を通して `libc_mach_absolute_time` を呼ぶ)。`mach_absolute_time` はスリープ中に進まない (Apple の文書)。
  timer の期限は「起動時の monotonic + 上限」なので、起きた時点で上限を過ぎた扱いにはならず、残りの起きている時間がたってから発火する
  → **上限は「起きていた時間」で数える**。壁時計で何時間たっても、起きていた時間が上限に届くまで止めない
- `codex-fanout` の `runs.tsv` の `elapsed_s` は `date +%s` の差 (壁時計) なので、スリープを挟んだ run は所要が長く見えるが、スリープを挟んだことは記録しない
- スリープ中は codex も API への通信も止まる。止めた時点では進んでいたので、今回は待てば終わっていた可能性が高い (確かめていない)

## 何が困るか

- 見ている側が「codex が止まった (hang)」と「マシンが寝ていた」を区別できず、run を止めて回し直す・周を省く判断をする (今回は R2 を止め、残りの周を省く方向に変えた)
- 上限が壁時計でないことを、`runtimeout` の usage・`codex-run` の `-t`・`codex-fanout` の `CODEX_FANOUT_TIMEOUT` / manifest の `timeout_s` の説明・codex-review / codex-drive の「1 本の上限」の記述のどれも書いていない
  (`codex-fanout` の usage は `elapsed_s` が起動から終了までの秒と書くが、上限の時計とスリープには触れない)
- 本当に進んでいない run (通信の張り直しを繰り返す・応答を待ち続ける) が起きたときも、今は上限まで待つしかなく、途中で気づく合図が無い (今回の観測の範囲では、この形は起きていない)

## 対応方針 (案。どれを採るかは着手の前に決める)

1. **スリープを知らせる**: run の起動と終了で、壁時計の経過と起きていた時間 (monotonic) の両方を取り、差があれば「この run の間に N 分スリープした」を
   `runs.tsv` (列を足すか、要約の行) と `codex-run` の要約に出す。`runtimeout` が両方を取って stderr に 1 行出せば、全部の呼び出し元 (codex-fanout・codex-review の R6・mutate-verify など) の log に載る
2. **進んでいない run を知らせる**: log (`-J` なら events.jsonl) が N 分伸びていないことを、走っている間に見張って知らせる (止めはしない)。
   N は通常の run の「無出力の最長」を測ってから決める (測る前に決めない)。スリープ中は伸びないのが正常なので、1 のスリープの判定と組にする
3. **スリープさせない**: 長い run の間だけ `caffeinate -i` (アイドルスリープを止める) の下で走らせる。蓋を閉じたときのスリープは止まらない。電源・利用者の設定に関わるので、採るならユーザーの判断で
4. **文書**: 上限は起きていた時間で数えること・スリープを挟むと壁時計では上限より長く走ることを、`runtimeout` の usage と codex-review / codex-drive の上限の記述に書く (1〜3 のどれを採っても要る)

- 上限そのものを壁時計に変える案は採らない方向: スリープ中に上限を使い切り、起きた直後に進んでいる run を止めることになる。採るなら理由を書いてから

## ついでの観測 (別の原因。この issue の範囲外)

- 同じセッションで、R2 の 1 回目は起動の直後に `error: invalid UTF-8 was detected in one or more arguments` (rc=2) で落ちた。原因は私が手で書いた周のプロンプトを組むスクリプトの
  `"$todo。"` で、bash が「。」の先頭のバイトを変数名の続きと読み、`$todo` を空にして残りの 2 バイトだけを残した (`${todo}` と括って直った)。
  `codex-run` は「本文が空」と rc で失敗を知らせたので、検出は働いていた。codex-review の周のプロンプトを手で連結する手順そのものを道具にするかは、別に考える

## 関連ファイル

- 同じ「Mac のスリープで時間の判定がずれる」既知の記録: `issues/epic/415/done/460-research-pro-con-fragility-audit-2026-09-25.md` (スリープ明けの最初の Tick で待ちが一斉に過ぎる)、`issues/epic/415/done/550-feat-pro-con-scheduler-with-visible-jobs.md` (長いスリープの後の誤った知らせ)。どちらも壁時計で比べる側の話で、この issue は monotonic で数える側の話

- `src/runtimeout/main.go` (上限の timer)
- `bin/codex-fanout` (`runs.tsv` の `elapsed_s`・`<label>.time`)
- `bin/codex-run`
- `src/codexreview/review/round.go` の `roundLimit` と `launch` (codex-review の周の上限。2026-12-29 から、周は `codex-run` を通さず、道具 `codex-review` が `runtimeout` で起こす)
- `_claude/skills/codex-drive/SKILL.md` (1 本の上限の記述)
- `issues/waiting/1110-feat-codex-fanout-show-unclassified-failure-cause.md` (失敗の原因の候補を要約に出す。スリープの知らせを要約に足すなら同じ場所)

## 進捗

- [ ] 1〜4 のどれを採るかを決める
- [ ] 2 を採るなら、通常の run の無出力の最長を測る
- 2026-12-13 反証レビュー (codex、read-only): P3 3 件を全部採った (pro-con の watchdog があるので「手段が無い」を codex-review の経路に限った / `codex-fanout` に `-t` は無い / Go の関数名の参照を直した)。原因の断定と実測は反証されなかった (実測の原記録は repo に無いので、pmset の要の行を本文に貼った)
- 2026-12-27: 1235 で、背景で起こした run を待って 20 分動きが無ければ、Claude が 1 度だけ出力とプロセスを確かめるようになった。1〜4 はどれも済んでいない (スリープしていた時間も 20 分に数えるかは、確かめていない)
- 2026-12-29: 「ついでの観測」の、周のプロンプトを手で連結する手順は、1200 で道具 `codex-review` に置き換えた。1〜4 は済んでいない
