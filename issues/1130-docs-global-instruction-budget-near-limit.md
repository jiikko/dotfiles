# 1130 (docs): 常時読み込みの global 層が上限まで残り 21 字しかない

> 🚨 **担当中: kojiM3MBP (glogx)**（2026-12-02〜）

起票日: 2026-12-02

## 概要

`scripts/check_instruction_budget.sh` の global 層が 110,979 / 111,000 字。rule を 1 行足すと CI が赤くなるので、claude-md-compact で縮めて余裕を作る。

## 詳細

- 測った値 (2026-12-02、`scripts/check_instruction_budget.sh`): global 層 110,979 字 / 上限 111,000 (= 150,000 − 他の repo 層の分 39,000)。dotfiles のセッション 125,287 / 150,000
- 同じ日、rule の矛盾を直す変更で 509 字を足したら上限を超え、文言を詰めて戻した。rule を足す・直すたびに字数の取り合いになる

## 対応方針

- 規範の文は残し、発動したときだけ要る手順を `_claude/rules-checklists/` へ移す (issue 414 の方針)
- 過去に「残す」と決めたものは動かさない: `claude-md-layer-prompt.md` の「問いかけの形式」(issue 916 で ③ 残す)、`adversarial-review-own-safeguards.md` の「やらないこと」(checklist へ切り出した各節の規範が常時読まれる唯一の場所)

## 関連ファイル

- `_claude/rules/parallel-write-agents-need-worktree-isolation.md` の「やること」
- `_claude/rules-checklists/parallel-write-agents-need-worktree-isolation.md` (新設)
- `scripts/check_instruction_budget.sh`

## 進捗

- [x] `parallel-write-agents-need-worktree-isolation.md` の「やること」の手順 (worktree の作り方・依存の揃え方・sandbox の実装者・統合と後始末・共有部分を先に確定) を checklist へ移した。本文には発動点 (作る・build / test・戻す・消す) と、成果を `cp` で戻さない規範を残した
  - 関門 `fidelity.py`: 消えた部品 0 件 / 読む候補 0 件
  - global 層 110,979 → 109,956 字 (残り 21 → 1,044)
- [ ] 反証レビュー (消えた規範・言い換えで落ちた対象)
- 残り: 1,044 字の余裕は rule 数本分しかない。次に上限へ近づいたら、各 rule の「なぜ」節の定型文 (「起動時には読まれない。改訂するときに読む」が約 28 本) をまとめる案がある (未着手。検査・hook がその文を読んでいないかを先に確かめる)
