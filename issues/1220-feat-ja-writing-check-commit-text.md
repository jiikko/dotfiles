# 1220 (feat): commit したメッセージと Markdown の行も、避ける語の検査に通す

> 🚨 **担当中: kojiM3MBP (glogx)**（2026-12-22〜）

起票日: 2026-12-22

## 概要

避ける語 (ユーザーが使わないと決めた「版」「既定」と、AI が書きがちな比喩) の知らせは、Write / Edit で書いた Markdown にだけ出る
(`_claude/hooks/ja-textlint-on-edit.sh`)。コミットメッセージと、Bash (python・sed・heredoc) で書いた Markdown には何も出ない。
commit は書き方によらず通るので、commit の直後に見る。手で打つ `ja-textlint` の出力も、避ける語が埋もれない順にする。
ユーザー指示 2026-12-22 (改善点 4 つを示し、修正の依頼を受けた)。

## 実測 (2026-12-22。`origin/master` の 2026-12-15 以降、merge を除く)

| 見たもの | 避ける語が残っていた数 |
|---|---|
| コミットメッセージ 309 本 | 35 本・59 件 (「変異」24・「版」22・「既定」7 ほか) |
| Markdown を足した commit 228 本の、足した行だけ | 49 本・139 件 (「版」55・「変異」51・「既定」19 ほか) |

数えたのは textlint の自作の規則 (`ja-ai-vocabulary`・`ja-bold-not-rendered`) だけで、`ja-writing lint` の分は入っていない。当たりを 1 件ずつは読んでいないので、残してよい語 (定義した用語・引用) も含む。
手で打つ `ja-textlint` は、最近の Markdown 25 本で `sentence-length` が 328 件、`ja-ai-vocabulary` が 84 件だった。

## 設計

1. **`_claude/hooks/ja-textlint-on-commit.sh` (新設)**: PostToolUse と PostToolUseFailure の Bash に配線する。いま作った commit のメッセージの全部の行と、
   その commit が足した Markdown の行を検査し、当たりがあれば知らせる。止めない・commit を書き換えない
   - 見る規則は on-edit と同じ (textlint の自作の 2 規則 + `ja-writing lint` の 5 規則)。前からある行は出さない
   - 同じ中身は session に 1 回だけ知らせる (印は中身の hash)。メッセージだけを `--amend` で直したとき、Markdown の同じ知らせを繰り返さない
   - `vendor/`・`third_party/`・`testdata/`・`node_modules/` の下は見ない (他人の文と、検査の入力)
2. **写しを作らない**: 新しい commit の見つけ方は `inject-dupscan-candidates-on-commit.sh` と `lib/dupscan_inject.py` にあるので、`lib/fresh_commit.sh`・`lib/fresh_commit.py` に出して両方が呼ぶ。
   指摘の組み立ては on-edit から `lib/ja_lint.sh` に出して両方が呼ぶ。寄せる commit は挙動を変えずに単独で入れる
3. **手で打つ `ja-textlint`**: 出力の形を指定しないとき、避ける語を先に並べ、`sentence-length` は件数と行番号の 1 行にまとめる。
   `-f stylish` を付ければ今までの出力になる。`-f json` などと rc は変えない
4. **1161 の観測**: hook が検査を終えられずに黙るとき (textlint・jq・`ja-writing lint` の時間切れや異常終了)、理由・rc・所要をログ (`~/.cache/claude-ja-lint.log`) に 1 行残す。
   テストは知らせが空のときにそのログを出す。依存やビルドが無いだけのとき (普段から起きる) は残さない

採らない案:
- commit の前 (PreToolUse) に止める: 当たりには残してよい語が混ざる。message は heredoc・ファイル・エディタのどれでも渡るので、前では中身も確定しない
- git の `commit-msg` hook: 人の commit と全部の repo に入り、Claude に知らせが届かない
- 返答の文の検査: 返答のたびに 1 秒以上待つ

## 受け入れ条件

- [ ] 寄せる変更だけの commit で、既存のテスト 2 本が中身を変えずに通る
- [ ] heredoc のメッセージの当たりと、python で足した Markdown の行の当たりが知らせに出る。前からある行・別の repo・古い commit・merge では出ない
- [ ] 知らせが出ないときは rc 0・出力なし。15 秒の上限に収まる
- [ ] 手で打つ `ja-textlint` の出力の順と、`-f json`・`-f stylish`・rc が変わらないこと
- [ ] 検査を終えられなかった理由がログに残る
- [ ] 実装をわざと壊して、足したテストが落ちることを確かめる
- [ ] 反証レビューと敵対的レビュー

## 関連

- issue 1161 (CI の負荷で知らせが出ない)・1173 (本文の行番号とアンカーの検査。Bash で書くと on-edit が走らない同じ穴)
