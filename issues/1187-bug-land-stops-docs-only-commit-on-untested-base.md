# 1187 (bug): bin/land が、検査の記録の無い origin の上に issues の md だけを足した commit を止める

起票日: 2026-12-17

## 概要

bin/land の段 1.5 (issue 1146) は、自分の commit の差が issues/ の md だけでも、その commit の木全体がこのマシンの検査の記録と照合できなければ止まる (rc=1)。
他のセッション・他のマシンが origin へ commit を入れた直後は、ほぼ毎回この形になり、issue を 1 本動かすだけの land が `--untested` を要する。
`--untested` は「検査そのものが壊れていて直すための push」のための口なので、日常で使うほど、照合が本来止めたいコードの push でも同じ口で通す癖が付く。

## 詳細

### 再現 (2026-12-17)

1. origin/master (0b9e65a09) を detached の worktree に出し、issue 1165 を `scripts/issue_done.sh 1165` で done へ移して commit する (差は `issues/` の md 1 本の rename と 12 行の追記)
2. 本体から `bin/land <worktree>` を打つと、段 1.5 で rc=1 で止まる。出力は、最後に `make test` が緑だった木 (e4f5e704f) との差として、他のセッションが入れた `Makefile`・`_claude/settings.json`・`bin/video-health-blockdetect` など 30 本を並べる
3. `--untested '<理由>'` を付けると通る。同じ日の 1187 の骨組みの push も同じ理由で `--untested` を使った

### 原因

`scripts/verified_trees.sh check <tree> <base>` の判定 (同ファイル冒頭の「判定 (check)」) は、どれも push する木 `<tree>` 全体と記録の木を比べる。

- 1: `<tree>` そのものに `test` の記録がある
- 2: 代わりの組が `<tree>` に揃っている (`<base>` は差に Go の module が含まれるかを見るためだけに使う)
- 3: 記録の木 R と `<tree>` の差が文書だけ

自分の commit の差 (`<base>` = 分岐点から `<tree>` まで) が文書だけでも、分岐点の木が記録の木と文書以外で違えば、どれにも当たらない。
記録は git の共通 dir の `verified-trees` に置かれ、このマシンで `verified_trees.sh run` を通した検査しか入らない。他のマシンのセッションが入れた commit はこのマシンの記録に入らず、
このマシンの他のセッションも `--untested` で通した commit や、`make test` を回さずに入れた commit は記録に残らない。

1146 の受け入れ条件「issues/ の md だけを足して land しても通る」は、検査済みの木の上に md を足す形でだけ確かめていて、未検査の origin の上に足す形を試していない。

## 対応方針 (案。着手時に決める)

- 案 A: 判定に「分岐点から `<tree>` までの差が文書だけなら通す」を足す。文書だけの差は `make test` の結果を変えない (DOC_RE を決めたときの前提) ので、
  分岐点の木が赤くても緑でも、自分の commit で増える赤は無い。分岐点の木を誰も検査していないことは、照合の対象 (自分が入れる変更の検査) の外になる
  - 失うもの: 分岐点の木が赤いまま、その上に issue を足して push できる (今は `--untested` を打つ手間が 1 回挟まる)。CI は origin の commit ごとに走るので、赤は CI 側で見える
- 案 B: 案 A に、分岐点の commit の CI (Tests) が success であることを条件に足す。CI の結果を引くので遅く、paths filter で Tests が起動しない commit (issues/ だけ) では引けない
- 却下: 他のマシンの記録を共有する (記録は手元の作業ツリーの木を指し、共有の置き場が要る。1146 の「記録の手書き・写しは検出しない」と衝突する)

## 関連ファイル

- `bin/land` の段 1.5
- `scripts/verified_trees.sh` の `check` と `doc_only`
- issue 1146 (照合を入れた issue)

## 進捗

- [ ] 方針を決める
- [ ] 実装し、未検査の origin の上に issues の md だけを足した land が通ること、同じ状況で `.sh` を 1 行変えた land が止まることをテストで確かめる
