# 1171 (bug): treefiler で同じ名前のままフォルダがファイルに変わると、フォルダだった頃の走査の記録が残る

> 🚨 **担当中: kojiM3MBP (glogx)**（2026-12-06〜）

起票日: 2026-12-06

## 概要

同じ名前のままフォルダがファイルに変わったとき、`treeIndex.gone` (src/treefiler/filer/model.go) が名前を辿った先のファイルの node を「在る」と読んで false を返す。
そのため `dropGoneRecs` / `takeBackground` が、フォルダだった頃の `m.recs` と `walker.results` / `walker.last` (と配下の記録) を捨てない。入れ替えるたびに 1 件ずつ残る。
issue 1170 の敵対的レビューで見つかった (修正前から)。表示は `heatAge` などが `n.dir` で守るので出ない。
