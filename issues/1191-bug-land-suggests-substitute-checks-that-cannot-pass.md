# 1191 (bug): bin/land が、通っても検査済みと認めない代わりの組の検査を案内する (差が代わりの組の条件に当たらないとき)

起票日: 2026-12-19

## 概要

`bin/land` の段 1.5 は、push する木が検査の記録と照合できないと rc=1 で止まり、「重いときの代わりの組: make test-lint test-unused-excluding-tests test-dupscan-gate と、変えた Go の module … ごとに make test-module」を案内する。
しかし `scripts/verified_trees.sh` の判定 2 (代わりの組) は、**分岐点からの差に Go の module の変更が 1 つ以上あり、module の外の差が文書 (DOC_RE) だけのとき**だけ、検査済みと認める根拠になる (`alt_ok`)。差に Go の module が無い変更 (`_claude/` の md・shell・hook だけ) や、Go の module と `_claude/` の md・shell が混ざった変更では、案内どおりに代わりの組を緑で回しても、land はまた同じ所で止まる。
案内の文言は差の中身を見ずに固定で出る (`bin/land` の段 1.5 の `die` の文)。

## 詳細

### 起きたこと (2026-12-19)

1. dotfiles の worktree で `_claude/skills/cleanup-tmp-dir/SKILL.md` だけを変えた 5 commit を作り、本体から `bin/land <worktree>` を打った → 段 1.5 で rc=1。差のファイルとして `M _claude/skills/cleanup-tmp-dir/SKILL.md` を出し、上の代わりの組を案内した
2. 案内どおり worktree で `make test-lint test-unused-excluding-tests test-dupscan-gate` を回した → rc=0 (yamllint・karabiner_cli・actionlint が無く飛ばした検査がある)
3. `bin/land` を打ち直した → 同じ所で rc=1、同じ案内
4. `--untested` で push した。後から `make test` を push した木で回した (結果は進捗の節)

### 原因

- `scripts/verified_trees.sh` の冒頭の「判定 (check)」: 2 は「`<base>` からの差に Go の module (src/<m>/go.mod を持つ dir) の変更が 1 つ以上あり、module の外の差が文書だけで、…」のときだけ検査済みにする
- `_claude/` の md は「文書だけとみなすパス (DOC_RE)」に入らない (`make test` の `test_claude_links_complete.sh`・常時読み込みの予算などが中身を読むため。同じ冒頭のコメント)。だから SKILL.md だけの差は判定 3 にも当たらず、`make test` の記録 (判定 1) を要る
- `bin/land` の案内は、この条件を見ずに代わりの組を並べる

案内に従った人は、検査済みと認められない検査を回す時間を使い、land がまた止まった理由を「代わりの組が認められていない」と読み違える (このときは、land 自体の不具合だと読み違えて報告しかけた)。

## 対応方針 (案。着手時に決める)

- 案 A: `verified_trees.sh check` の rc=1 の出力に「この差で検査済みと認められる検査」を出させ、`bin/land` はそれをそのまま案内する。差が判定 2 の条件 (Go の module の差があり、module の外は文書だけ) に当たるときだけ今の代わりの組を案内し、当たらなければ `make test` だけを案内する。判定の条件を持っているのは `verified_trees.sh` なので、land に条件を写さない
- 案 B: land の文言だけを条件付きにする (「代わりの組は、差に Go の module があり、module の外が文書だけのときだけ認められる」と書き足す)。判定の条件を 2 か所に持つことになる
- 受け入れ条件: Go の module の無い差 (`_claude/` の md 1 本) と、Go の module と shell が混ざった差で land が止まったとき、案内に代わりの組が出ないこと。Go の module と文書だけの差では今までどおり出ること。どちらも `tests/bin/test_land.sh` か `verified_trees.sh` のテストで固定する

## 関連

- issue 1187 (done。分岐点からの差が issues/ の md だけなら、記録が無くても通すようにした): 分岐点の木に記録が無いと、issues の md だけの差でも判定 1〜3 のどれにも当たらず止まっていた (分岐点が未検査のときの症状)。DOC_RE は `_claude/` を含まないので、1187 の案 A では今回の形は直らない。こちらは案内の文言の問題
- issue 1146: 段 1.5 の照合を入れた issue

## 関連ファイル

- `bin/land` の段 1.5
- `scripts/verified_trees.sh` の `check` (判定 2) と DOC_RE

## 進捗

- [ ] 方針を決める
- [ ] 実装とテスト
