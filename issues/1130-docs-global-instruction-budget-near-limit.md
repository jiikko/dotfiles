# 1130 (docs): 常時読み込みの global 層が上限まで残り 21 字しかない

> 🚨 **担当中: kojiM3MBP (glogx)**（2026-12-02〜）

起票日: 2026-12-02

## 概要

`scripts/check_instruction_budget.sh` の global 層が 110,979 / 111,000 字。rule を 1 行足すと CI が赤くなるので、claude-md-compact で縮めて余裕を作る。

## 詳細

- 測った値 (2026-12-02、`scripts/check_instruction_budget.sh`): global 層 110,979 字 / 上限 111,000 (= 150,000 − 他の repo 層の分 39,000)。dotfiles のセッション 125,287 / 150,000
- 同じ日、rule の矛盾を直す変更で 509 字を足したら上限を超え、文言を詰めて戻した。rule を足す・直すたびに字数の取り合いになる

## 対応方針

- 規範の文は残し、同じ規範を何本もの rule が繰り返している所を 1 か所にまとめる (claude-md-compact の「別のファイルと同じ規範」)
- 過去に「残す」と決めたものは動かさない: issue 916 の表で ③ 残す とした節 (`parallel-write-agents-need-worktree-isolation.md` の worktree の作り方・`claude-md-layer-prompt.md` の問いかけの形式 ほか)。
  `adversarial-review-own-safeguards.md` の「やらないこと」も残す (checklist へ切り出した各節の規範が常時読まれる唯一の場所)

## 関連ファイル

- `_claude/CLAUDE.md` の冒頭 (rationale を読む時機の 1 行)
- `_claude/rules/*.md` の「なぜ」節
- `scripts/check_instruction_budget.sh`

## 進捗

- [x] 各 rule の「なぜ」節が rationale を指すたびに書いていた括弧書き「(起動時には読まれない。改訂するときに読む)」(言い回し違いを含め 35 件 / 35 本) を外し、`_claude/CLAUDE.md` の冒頭に 1 行で置いた
  - checklist を指す「(起動時には読まれない)」は、発動したら読む案内なので残した
  - 関門 `fidelity.py`: 消えた部品 0 件。読む候補 43 件はどれも外した括弧書き (41 件。35 件のうち行をまたぐものが、関門の文の切り出しで括弧の後半だけの断片 7 件に分かれた) か、文の切り出しの都合で出た変わっていない行 (2 件)
  - global 層 110,979 → 110,404 字 (残り 21 → 596)。35 件のうち一部は `paths:` で条件付きに読まれる rule にあり、常時読み込みの字数には効かない
- [x] 却下: `parallel-write-agents-need-worktree-isolation.md` の「やること」を checklist へ移す案 (一度 commit した)。反証レビュー (opus 1 体) の P1 のとおり、worktree の作り方は issue 916 で「残す」と決まっていた。
  決定に沿って作り方と、作る前に要る項 (`-C`・共有部分を先に確定・sandbox の実装者の依存取得) を本文に戻すと、移せるのは 4 項で、減るのは 186 字 (案内の 1 行がほぼ同じ字数を食う)。ファイルを増やし手順を 2 か所に割る割に効かないので取り消した
- [x] `comment-no-restate-enforced.md` に「コメントを書く前に、テストで表せないかを先に問う」を足した (ユーザー指示 2026-12-02。この issue の余裕を使った)。global 層 110,404 → 110,592 字
- [x] 反証レビュー (opus 1 体ずつ 2 回)
  - 1 回目: P1 (checklist への移動が issue 916 の決定に反する) を採って取り消した (上の却下)。P3 2 件 (案内の文言の「後始末」が subagent-model-tiering の参照と取り違えられる・要約の項目の欠け) は取り消しで消えた
  - 2 回目: P2 (新しい項が同じファイルの「過去事故の再現条件はコメントに残す」と食い違う) を採り、再現条件に「回帰テストにできないもの」の限定を付け、新しい項は一覧を写さず前の項を指す形にした。P3 (残りの字数が古い) を直した。外した 35 件・checklist を指す 9 件の保持・parallel-write が元と同じに戻ったことは壊せなかった
- 残り: 408 字 (110,592 / 111,000) の余裕は rule 1〜2 項分しかない。次に縮めるなら、`_claude/CLAUDE.md` の節ごとの大きさ (16.6k 字で最大) から見る
