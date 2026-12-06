# 1171 (bug): treefiler で同じ名前のままフォルダがファイルに変わると、フォルダだった頃の走査の記録が残る

起票日: 2026-12-06

## 概要

同じ名前のままフォルダがファイルに変わったとき、`treeIndex.gone` (src/treefiler/filer/model.go) が名前を辿った先のファイルの node を「在る」と読んで false を返す。
そのため `dropGoneRecs` / `takeBackground` が、フォルダだった頃の `m.recs` と `walker.results` / `walker.last` (と配下の記録) を捨てない。入れ替えるたびに 1 件ずつ残る。
issue 1170 の敵対的レビューで見つかった (修正前から)。表示は `heatAge` などが `n.dir` で守るので出ない。

## 再現 (2026-12-06)

回帰テスト `TestWalkRecsDroppedWhenDirBecomesFile` (leak_test.go): kind/sub を作って走査させ、kind を消して同じ名前のファイルを書き、ライブ更新を当てて裏の走査が止まるのを待つ。
修正前は kind と kind/sub の `m.recs`・`walker.results`・`walker.last` がどれも残って赤。

## 対応 (fix(treefiler): 同じ名前のままファイルに変わったフォルダの走査の記録を捨てる)

`treeIndex.gone` は辿った先がファイルの node でも「消えた」と判定する。走査の結果のキーはフォルダだけで、走査は lstat で symlink を辿らないので、
ファイルの node の下に走査の記録のキーは来ない。変異 (`|| !next.dir` を外す) で回帰テストが赤になるのを mutate-verify で確認した。

## 敵対的レビュー (opus、2026-12-06) — P1/P2 なし、P3 3 件

- 壊せなかった: 生きているフォルダの記録を誤って捨てる経路 (木・ライブ更新・走査は同じ `readEntries` の `entryAttr.dir` を使う。root が symlink でも
  `gone` は root を扱わない。種別の変わった古い node は reload で detach されて byName に混ざらない。頼む集合 (木の dir の node) と捨てる集合は重ならない)
- 採用 (P3): `gone` のコメントの「symlink を辿らない」は潜る先の話なので、「木と同じ readEntries の種別で潜る先を決める」と書き直した
- 試して外した (P3): 兄弟の生きているフォルダの記録が残ることを足したが、`dropGoneRecs` で全部を捨てる変異でも緑だった
  (止まるのを待つ間に数え直して記録が戻る)。`takeBackground` で広く捨てる変異 (判定の反転) は、記録が届かず `waitWalked` の時間切れで赤になる
- 記録 (P3): 親の木がまだ古く X をファイルと思っている間に、ディスク上でフォルダになった X とその配下の結果が届くと捨てる (修正前は捨てなかった)。
  X は木の上でファイルなので頼まれず、繰り返しにはならない。親が開いていればライブ更新が種別の差を拾い、読み直した後に X を 1 回数え直す。
  親を畳んで見張りから外れている間は、古い状態が続く
