# 1177 (docs): 動いている側に揃えて直すときは写さず共有する、を check-other-platform-reference に足す

> 🚨 **担当中: air5 (glogx)**（2026-12-10〜）

起票日: 2026-12-10

## 概要

`_claude/rules/check-other-platform-reference.md` は「同じ機能の別の入口で片方だけ動くとき、修正方針の第 1 候補は動いている方の構造に揃える」と言う。
ところが、揃え方は書いていない。そのため「動いている方の設定を、壊れている方へ写す」形で揃えて終わりやすい。写すと同じ知識が 2 か所目になり、3 か所目を足すときにまた忘れる。
この rule の該当の項に、次の 1 行を足す。「揃えるときは写さず、動いている側の処理を共有の関数・型にして両方から呼ぶ」

## 詳細

- 起きたこと (obaket 2026-12-10)
  - 右ペインのサムネイルは正しい向きで、プレビューだけが横倒しになっていた
  - 直し方: サムネイルの ImageIO の設定 (`kCGImageSourceCreateThumbnailWithTransform`) を、プレビューへ写した (obaket 2ca9f400a)
  - 持ち主の target (ObaketContentDecoding) に寄せたのは、利用者に「ドメインとして抽出できているか」と聞かれてからだった (obaket d0f7e5043)
- 既にある規範は文のまま守られなかった。どれも「写して直す」瞬間を発動点にしていない
  - `~/.claude/CLAUDE.md` の「重複コード」は、変更の前にヘルパーへ抽出することを言う
  - 同じ CLAUDE.md の「直したバグは同じ間違いが別の場所にもある前提で grep」は、直した後の grep を言う
- 機械の手当ては、同じ日に dotfiles の hook として実装した (起票の時点では worktree の commit で、master に統合する前)
  - 禁止のコメントを書いた時点: `why-not-names-code-on-edit.sh`
  - fix / ux の commit の時点: `inject-dupscan-candidates-on-commit.sh` の `lib/copied_knowledge.py`
  - この issue の文は、その hook が知らせた後に「どう揃えるか」を決める規範になる

## 対応方針

- `check-other-platform-reference.md` の「修正方針の第 1 候補は動いている方の構造に揃える」の項に 1 文足す
  (常時読み込みの global 層の残りが 58 字だったので、子の項は立てず、同じ項の後ろに続けた)
  - 新しい rule は立てない。発動点が既存の項と同じなので、追記で足りる
- 起源の実例 (上の obaket の 2 commit) は `_claude/rules-rationale/check-other-platform-reference.md` に書く

## 受け入れ条件

- [x] rule に 1 行、rationale に実例がある
- [x] 足した行が、hook の注入文 (`lib/copied_knowledge.py` の HEADER) と食い違わない (確かめるのは hook を master へ統合した後)

## 進捗

- 2026-12-10: 起票した。obaket d0f7e5043 の振り返りの提案 3 (提案 1・2 の hook は同じ日に実装)
- 2026-12-10: 対応した。rule の項の後ろに「揃えるときは写さず、動いている側の処理を共有の関数・型にして両方から呼ぶ」を足し、rationale に「揃えるときは写さない」の節 (obaket 2ca9f400a / d0f7e5043 と hook 2 本) を足した。global 層は 109479 字 (上限 109500。make test-instruction-budget)。hook の HEADER (「持ち主を 1 つに決めて両方から呼び」) と同じことを言っていることを読んで確かめた
