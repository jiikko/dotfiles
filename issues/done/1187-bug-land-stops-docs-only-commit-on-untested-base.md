# 1187 (bug): bin/land が、検査の記録の無い origin の上に issues の md だけを足した commit を止める

起票日: 2026-12-17

## 概要

bin/land の段 1.5 (issue 1146) は、自分の commit の差が issues/ の md だけでも、その commit の木全体がこのマシンの検査の記録と照合できなければ止まる (rc=1)。
他のセッション・他のマシンが origin へ commit を入れた直後は、ほぼ毎回この形になり、issue を 1 本動かすだけの land が `--untested` を要する。
`--untested` は「検査そのものが壊れていて直すための push」のための口なので、日常で使うほど、照合が本来止めたいコードの push でも同じ口で通す癖が付く。

## 詳細

### 再現 (2026-12-17)

1. origin/master (0b9e65a09) を detached の worktree に出し、issue 1165 を `scripts/issue_done.sh 1165` で done へ移して commit する (差は `issues/` の md 1 本の rename と 12 行の追記)
2. 本体から `bin/land <worktree>` を打つと、段 1.5 で rc=1 で止まる。出力は、最後に `make test` が緑だった木 (e4f5e704f) との差として、他のセッションが入れた `Makefile`・`_claude/settings.json`・`bin/video-health-blockdetect` などを並べる (表示は `verified_trees.sh` の `head -30` で 30 行に切れるので、実際の本数はそれ以上ありうる)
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

- 案 A: 判定に「分岐点から `<tree>` までの差が文書だけなら通す」を足す。issues/ の md は make test の結果を変えうる (tests/issues/ の `test_issue_links_valid.sh`・
  `test_issue_numbers_unique.sh` などが中身を読む) が、それらの検査は、issues/ を触る push で githooks/pre-push の CHECKS が回し、CI の Issues も回す
  (DOC_RE を決めたときの前提。`scripts/verified_trees.sh` の「文書だけとみなすパス」)。だから段 1.5 で通しても、文書だけの差が作る赤は push の前に pre-push が止める。
  分岐点の木を誰も検査していないことは、照合の対象 (自分が入れる変更の検査) の外になる
  - 失うもの: 分岐点の木が赤いまま、その上に issue を足して push できる (今は `--untested` を打つ手間が 1 回挟まる)。その赤が見えるのは、赤を入れた commit の CI の run だけ
    (tests.yml は `paths-ignore: issues/**` なので、issues だけの commit では Tests が走らない)
  - `worktree-per-session.md` の「`--untested` の理由が master の赤なら issue の番号を書く」は、issues だけの push では発動しなくなる (意図どおり。コードの push では今までどおり)
  - 受け入れ条件に足す: issues/ の md でリンク切れを作った land が、段 1.5 を通った後に pre-push の CHECKS で止まること (前提を守っているのは pre-push なので、テストで固定する)
- 案 B: 案 A に、分岐点の commit の CI (Tests) が success であることを条件に足す。CI の結果を引くので遅く、paths filter で Tests が起動しない commit (issues/ だけ) では引けない
- 却下: 他のマシンの記録を共有する (記録は手元の作業ツリーの木を指し、共有の置き場が要る。1146 の「記録の手書き・写しは検出しない」と衝突する)

## 反証レビュー (opus のサブエージェント、2026-12-17)

- P2 案 A が「文書だけの差は make test の結果を変えない」を前提にしていた → 誤り (tests/issues/ が md を読む)。前提を「pre-push と CI の Issues が同じ検査を回す」に直した
- P3 再現の「30 本」は表示の上限 (`head -30`) → 本数を書かない形に直した
- P3 「赤は CI 側で見える」は issues だけの commit では成り立たない → 条件を書いた
- P3 案 A で `worktree-per-session.md` の `--untested` の規範が issues だけの push で発動しなくなる → 失うものに書いた
- 反証できなかった: 判定 1〜3 が `<tree>` 全体と記録を比べること、記録がこのマシンの run だけであること、1146 の受け入れ条件を記録の木の上の 1 場面 (`tests/bin/test_land.sh` の 21d) でしか試していないこと、
  案 A で 1146 の背景の 786・822・846・872・1004・908・947 の形が素通りしないこと、分岐点の取り方で他人の文書でない差が紛れないこと (古い origin は偽の赤の向き。merge の commit は `require_no_merges` が止める)、同じ症状の既存の issue が無いこと

## 関連ファイル

- `bin/land` の段 1.5
- `scripts/verified_trees.sh` の `check` と `doc_only`
- issue 1146 (照合を入れた issue)

## 進捗

- [x] 方針: 案 A。`make test-unit` (1226) は木の記録を残さず、手元の `make test` は hook が止めるので、記録の無い origin が普通になった。そのままだと issue だけの land が毎回止まる
  (2026-12-23 に、1226 を done へ移すだけの land が止まった)
- [x] 実装し (`scripts/verified_trees.sh` の判定 1.7)、未検査の origin の上に issues の md だけを足した land が通ること、同じ状況で `.sh` を 1 行変えた land が止まることをテストで確かめる。どちらも `tests/bin/test_land.sh` の `vu_docs` の場面。
  issue のリンク切れを pre-push が止めることは、`tests/githooks/test_pre_push.sh` の 3 番の場面が前から確かめている
