# 1170 (bug): treefiler の TestWalkResultsDropRemovedDirsOnLiveUpdate が make test の負荷で落ちる

> 🚨 **担当中: kojiM3MBP (glogx)**（2026-12-06〜）

起票日: 2026-12-06

## 概要

`make test` の `test-go` で `src/treefiler/filer` の `TestWalkResultsDropRemovedDirsOnLiveUpdate` が落ちた (2026-12-06):
`leak_test.go:173: 消したフォルダの記録が残る: recs=1 walker.results=2 walker.last=2`。
落ちたテストの記録 (`scripts/test_fail_ledger.sh top`) には前に 2 回ある。単独で `go test -race -count=3 -run TestWalkResultsDropRemovedDirsOnLiveUpdate ./filer` は 3 回とも緑。

## 対応方針

負荷の下でだけ落ちる形。テストが待っている事象 (消したフォルダの記録が落ちる) を、時間ではなく条件で待っているかを leak_test.go で確かめる。
