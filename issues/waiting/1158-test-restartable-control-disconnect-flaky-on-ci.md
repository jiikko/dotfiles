# 1158 (test): restartable の TestControlDisconnectAfterCommitContinuesRestart が CI で 1 回落ちた

起票日: 2026-12-04

> **waiting: 再発を待つ。** 次に落ちたら、失敗の出力の「最後に読んだ status=…」を読む。最初の待ちで `statusErr` が nil でなければ status の読みの失敗、
> nil で `State` が `running` のままなら restart の命令が runner に届いていない (か Stopping へ移る前で止まっている)。出たら open に戻して直す

## 概要

`src/restartable/internal/runner/integration_test.go` の `TestControlDisconnectAfterCommitContinuesRestart` が、CI の run 47091808050 (commit 512847f9d、2026-12-03) で
`restart commit が 10s 待っても成り立たない` で落ちた。512847f9d は文書 (`src/*/README.md`・`CLAUDE.md`) だけの commit で、Go のコードに触れていない。
src_restartable の直近 30 run (2026-10-12〜12-03) で失敗はこの 1 回だけ (`gh run list --workflow src_restartable.yml --limit 30`)。

## 詳細

- 落ちたのは最初の待ち (restart の命令を送った後、状態が `Stopping` かつ `RestartPending` になるのを 10 秒待つ所)。release を置く前なので、子は TERM を受けても終わらない作りで、
  その窓を取り逃がす形ではない (テストのコメントに、以前その形で落ちたので窓を開けたままにした、とある)
- 失敗の出力に出た子孫の一覧では、run の子 (`/bin/sh -c trap ... while :; do /bin/sleep 0.01; done`) が生きていて、`(sleep)` が走っていた。
  TERM が届いたか (trap の待ちに入ったか) と、runner が命令を受け取ったかは出力から分からない (`(sleep)` は fork から exec までの間の名前)
- その子の経過 (etime 00:10) は runner の helper (00:10) と同じで、世代 1 の子のまま。release が無ければ子は終わらないので、一度 `Stopping` + `RestartPending` に入れば窓は 10 秒の間ずっと開いていた。
  よって「窓を取り逃がした」は出力から否定でき、残る仮説は「命令が runner に届いていない (または Stopping へ移る前で止まっている)」と「status の読みが失敗し続けた」
- `testwait.Until` に `Diag` を渡していないので、10 秒の間に最後に読んだ status (State・RestartPending・Generation) が出ていない。
  上の 2 つの仮説を出力で分けられない

## 対応方針

- 原因を当て推量で直さない。まず `testwait.Within(...)` に `testwait.Diag` を足し、最後に読んだ status と `r.status()` の err、runner の stderr (`readFile(r.stderr)`) を出す
  (同じファイルの `TestChildExitWinsOverLaterControlRestart` が `testwait.Recv` に `Diag` を渡して status を出している。`Until` も同じ `Option` を受ける)
- 次に落ちたら、その出力で仮説を 1 つに絞ってから直す。回数を回して再現を狙うなら、打ち切る回数を始める前に決める

## 関連ファイル

- `src/restartable/internal/runner/integration_test.go` (`TestControlDisconnectAfterCommitContinuesRestart`・`startTestRunner`)

## 進捗

- [x] 2 つの待ちに、cond の中で控えた最後の status・読みの誤り・runner の stderr を出す Diag を足した。同じファイルの 2 つの Diag の書式を `describeStatus` に寄せた
  (commit「test(restartable): 再起動の待ちの時間切れに最後に読んだ status を出す (issue 1158)」)。条件を壊す変異で、出力に
  `最後に読んだ status={… State:stopping … RestartPending:true …} statusErr=<nil>` が出ることを確かめた。`src/testwait/README.md` に Diag は控えた値を出す注意を足した
- 敵対レビュー (opus 1 体、1157 と同じ回): last / lastErr は cond と diag が同じ goroutine で読み書きするので -race で data race にならない。寄せた 2 か所の前置きの文は Recv の what に同じ文があり、失われていない
- [ ] 次の失敗の出力で原因を絞る

## 反証レビュー (2026-12-04、opus 1 体)

P1・P2 なし。採ったもの: 子の etime から「窓の取り逃がし」を否定できる (P3)。反証できなかった主張: run と commit の対応・512847f9d が Go に触れていない・直近 30 run で失敗 1 回 (30 run より前の 10-03 の失敗は別のテスト `TestGroupStopWaitsForDescendantAfterLeaderExit`)・
窓を開けたままにした経緯 (commit ad948f7fe)・重複する issue が無い (`ControlDisconnect` / `restart commit` で issues/ 全体を grep して 0 件。flaky の台帳 873 は別のテスト)。
