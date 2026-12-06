# 1170 (bug): treefiler の TestWalkResultsDropRemovedDirsOnLiveUpdate が make test の負荷で落ちる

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

## 敵対的レビュー (opus、2026-12-06) — 採用 3 / 記録 1

- 採用 (P2): 消える前に読み始めた走査の結果は drop の後に store され、次の取り込みまで walker に残る。leak の 2 本は 5 フレームの直後に数えていたので、
  この窓でも落ちうる → `settleBackground` で裏の走査が止まり取り込み終えるのを待ってから数える (test(treefiler): 裏の走査が止まってから数え、…)。
  droppedLog を戻す案は採らない: 残る記録は次の取り込みの `treeIndex.gone` で捨てられ、不変条件は「止まった後に残らない」で足りる
- 採用 (P2): 回帰テストが開いていないフォルダしか消していなかった → 開いたフォルダの子フォルダ (`detach` の再帰) と、同じ名前でファイルに変わったフォルダを足した。
  変異 2 本で赤を確認: ③`detach` の再帰を外す ④`reload` の `delete(old, k.raw)` を種別の判定の外へ出す
- 採用 (P3): `node.detached` のコメントが印の付く集合を広く書いていた (root の差し替えで捨てる node には付かない。どれも `m.order` に入らない) → 直した
- 記録 (P3、修正前から・この issue の外): 同じ名前でフォルダからファイルに変わったとき、`treeIndex.gone` は辿った先がファイルの node でも false を返すので、
  `dropGoneRecs` がフォルダだった頃の `m.recs` / `walker.results` を捨てない (名前ごとに 1 件残る)。表示への影響は未確認 → issue 1171 で解消
- 壊せなかった観点: detached の node が木に戻る経路 (kids を書き換える全経路を grep)、reload 以外で木から外れて m.order に入る経路、inTree・ghost との二重化

## 敵対的レビュー 2 周目 (opus、2026-12-06) — 採用 2 / 記録 2

- 採用 (P2): forget / drop は queue を刈らないので、waitWalked が別のフォルダの走査の結果で返ると消すフォルダ自身の依頼が queue に残り、
  回帰テストの前提の assert が負荷の下で落ちうる → 消す前に `settleBackground` で止め切る (test(treefiler): 頼み直しの回帰テストは消す前に裏の走査を止め切る)
- 採用 (P3): 消す前に読み始めた root の走査の store が `deferred` を消し、種別の変わったフォルダの頼み直しを見落とす筋 → 同じ変更で塞がる
- 記録 (P3): leak の 2 本 (`TestWalkResultsDropRemovedDirs` / `...OnLiveUpdate`) は止まるまで待つので、消えたフォルダの頼み直し (この issue の退行) は
  次の取り込みで消えて緑になる。頼み直しを見張るのは `TestRemovedDirNotRequestedBeforeGhost` だけ
- 記録 (P3): queue に残った依頼が消えたフォルダを読んで記録を書き戻す経路は残る (後始末は `takeBackground` の `treeIndex.gone`)。一時的な窓で、止まった後には残らない
- 最終のテストで変異 4 本 (①〜④) が赤なのを mutate-verify で確認した
