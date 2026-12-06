# 1170 (bug): treefiler の TestWalkResultsDropRemovedDirsOnLiveUpdate が make test の負荷で落ちる

> 🚨 **担当中: kojiM3MBP (glogx)**（2026-12-06〜）

起票日: 2026-12-06

## 概要

`make test` の `test-go` で `src/treefiler/filer` の `TestWalkResultsDropRemovedDirsOnLiveUpdate` が落ちた (2026-12-06):
`leak_test.go:173: 消したフォルダの記録が残る: recs=1 walker.results=2 walker.last=2`。
落ちたテストの記録 (`scripts/test_fail_ledger.sh top`) には前に 2 回ある。単独で `go test -race -count=3 -run TestWalkResultsDropRemovedDirsOnLiveUpdate ./filer` は 3 回とも緑。

## 対応方針

負荷の下でだけ落ちる形。テストが待っている事象 (消したフォルダの記録が落ちる) を、時間ではなく条件で待っているかを leak_test.go で確かめる。

## 原因 (2026-12-06 に観測で特定)

テストの待ち方ではなく製品の不具合。ライブ更新で消えたフォルダを、消えた次のフレームで走査に頼み直していた。

- `Model.applyChange` → `reloadDir` → `dropGoneRecs` が消えたフォルダを `walker.drop` する (`asked` も消える)
- 次の `Model.Advance` は `takeBackground` を `step` より先に呼ぶ。`takeBackground` は `m.order` の項目のうち ghost でないものを `walker.request` する。
  ghost は `step` の `sync` で付くので、このフレームではまだ付いておらず、消えたフォルダを頼み直す
- `walker.queue` は新しい依頼から取る (LIFO)。頼み直しは底に残って後回しになり、最後に消えたフォルダを読んで記録を書き戻す (次の取り込みまで残る)

観測: probe (走査の後に 30ms 待つ遅延を足し、tmp0 の request / pop / store / drop を印字し、request で stack を出す) で、
drop の直後に `takeBackground` (model.go) から tmp0 が頼み直され、20 個目の後に pop されて store されるのを見た。
同じ probe の筋書きで修正前は 10 回中 10 回赤、修正後は 10 回中 10 回緑。

## 対応 (fix(treefiler): 読み直しで木から外れたフォルダを走査に頼み直さない)

- `node.detached` を足し、`node.reload` で使い直さなかった古い node (と読み込み済みの配下) に `detach` で印を付ける
- `takeBackground` は `detached` の項目を頼まない。`inTree` は親の kids を舐めるので毎フレーム全項目には当てない
- 回帰テスト `TestRemovedDirNotRequestedBeforeGhost` (leak_test.go): 消した直後の `takeBackground` で `walker.asked` に戻らないこと。
  変異 2 本で赤を確認: ①`takeBackground` の `!n.detached` を外す ②`reload` の `detach` の呼び出しを外す

### 採らなかった修正

最初の仮説で `walker.drop` が queue の依頼も捨てる・走査中に drop したフォルダを `store` で書かない (droppedLog) を入れたが、
probe の筋書きで赤のままだった (頼み直しが drop の後に来るため)。どちらも残る記録は次の `takeBackground` の `treeIndex.gone` の判定で捨てられる
自己回復の範囲なので、外した。
