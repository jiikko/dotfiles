# 1212 (feat): `make test` は変更に関係するテストだけを回し、全部は `make test-full` と CI に任せる

> 🚨 **担当中: kojiM3MBP (glogx)**（2026-12-22〜）

起票日: 2026-12-22

## 概要

`make test` は、1 つのツールを直しただけでも全部のツールのテストを回す。ツールごとにソースは分かれているので、無関係なテストは手元で回さない
(ユーザー決定 2026-12-22)。serial-run の列も 1 本が長いほど延び、軽い検査が 14 分待った例がある (issue 1211)。

## 実測 (2026-12-22 の 1 回。並列で走ったテスト 167 本の所要の合計 2,714 秒の内訳。同時に走る他のテストの負荷を含む)

tests/zshrc 998 / tests/bin 523 / tests/claude 465 / tests/devtool 213 / tests/issues 196 / tests/githooks 146 / ほか 173 (秒)。
別に src/ の Go の module 30 個の lint とテストも毎回通る。通しの段ごとの所要は未計測。

## 決めた形 (ユーザー決定 2026-12-22)

- `make test`: master との差から、変えたツールとそれを使う側のテストだけを選ぶ。repo 全体を見る lint は毎回回す
- `make test-full`: 今の `make test` と同じ全部入り。CI は今までどおり全体を回す
- 共通の部品 (Makefile・tests/lib・bin/lib など) を変えたとき・関係を決められないファイルがあるときは、全部に切り替える
- `bin/land` は、関係する分の `make test` が緑なら通す
- 受け入れる失敗: 関係を拾い損ねた赤が master に載り、push の後の CI で気づくことがある

## 進め方

- [ ] 過去の CI の赤で、この選び方なら何件見逃したかを数える (多ければ対応表を先に直す)
- [ ] 設計 (差の起点・対応表の持ち主・記録と land の照合)
- [ ] 実装・テスト・文書
- [ ] 敵対的レビュー

## 関連

- `scripts/test_changed.sh` (`make test-changed`。パス → 回すテストの対応表)・`scripts/verified_trees.sh`・`bin/land`
- issue 1187・1191 (land の照合の案内)・1211 (軽い lint を列に入れない)・262 (テストの高速化の計画)
