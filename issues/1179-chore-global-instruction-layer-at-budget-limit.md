# 1179 (chore): 常時読み込みの global 層が上限まで残り 1 字で、rule に 1 行足すと make test-lint が落ちる

> 🚨 **担当中: kojiM3MBP (glogx)**（2026-12-12〜）

起票日: 2026-12-10

## 概要

2026-12-10 の実測 (`make test-instruction-budget`) では、global 層 (`_claude/CLAUDE.md` と常時読み込みの rule 30 本) が 109499 字だった。
上限は 109500 字 (150000 から他の repo の層の分 40500 を引いた値。`scripts/check_instruction_budget.sh`) で、残りは 1 字しかない。
他の repo の層の最大は obaket (macOS で起動したとき) の 40473 字で (同じ実行が gh で他の repo を読んで測った値)、定数 40500 との差も 27 字しかない。

このままだと、global の rule・CLAUDE.md に 1 行足すだけで `make test-lint` の `test-instruction-budget` が落ちる。
issue 1178 では、rule に足した例外の一文 (約 110 字) で上限を超えた。一文を括弧書きに縮め、理由を rationale へ移して、ようやく収まった。
同じことが rule を足すたびに起きるので、そのたびに目の前の 1 文を削る作業になる。

## 対応方針

- skill `claude-md-compact` で global 層を縮め、上限までの余裕を取り戻す。規範は落とさず、実例・起源・言い換え・手順の詳細を `_claude/rules-rationale/` と `_claude/rules-checklists/` へ移す (issue 414 と同じ方法)
- 大きい順 (2026-12-10): `_claude/CLAUDE.md` 16975 / `verify-execution-not-just-exit-code.md` 11750 / `survey-receiver-guards-before-passing-new-values.md` 7715 /
  `mutation-verify-new-tests.md` 5908 / `subagent-model-tiering.md` 5429 / `commit-with-pathspec.md` 5376 (字。`.claude/rules/worktree-per-session.md` と root の `CLAUDE.md` は dotfiles の repo 層で、global 層ではない)
- どこまで余裕を取るかは着手時に決める。rule 1 本ぶん (数千字) を目安にする
- 定数 `OTHER_REPO_RESERVE` (40500) も同時に決める。他の repo の層は定数を 3 回超え、そのたびに定数を上げて global を縮めてきた (1044・1156・1169)。
  global だけを縮めても、obaket の rule が 28 字増えると定数の検査で再び赤になる。定数を据え置くか、測り直して余裕を込めた値にするかを書く

## 受け入れ条件

- [ ] global 層が上限より十分下になる。他の repo の層と定数の差にも余裕がある (目標の値は着手時に決めて、ここに書く)
- [ ] 移した規範が落ちていないことを、claude-md-compact の関門 (本体は `_claude/skills/claude-md-compact/fidelity.py`、契約の固定は `tests/claude/test_claude_md_compact_fidelity.sh`) で確かめた
- [ ] `make test-lint` が緑

## 関連ファイル

- `scripts/check_instruction_budget.sh` (上限と他の repo の層の定数) / `_claude/CLAUDE.md` / `_claude/rules/`
- issue 414・1130 (前に同じ形で global を縮めた) / 1044・1156・1169 (他の repo の層の定数を上げ直した) / 1178 (上限を超えたきっかけ)

## 進捗

- 2026-12-10: 起票した。反証レビュー (sonnet) で、rule の字数 (縮める前の 5540 → 5429)・関連の done issue・定数の扱い・関門の本体を直した。
  却下: 「40473 字は手元で再現できない」→ 同じ日の `make test-instruction-budget` が gh で他の repo を読んで出した値で、レビュアーの環境で gh が使えなかっただけ
- 2026-12-11: issue 1181 の skill `domain-review-on-session` を、予算の都合で `_claude/CLAUDE.md` のキーワード表に載せず `tests/claude/test_skill_trigger_table.sh` の `EXEMPT_SKILLS` に入れた。空きができたら表に 1 行足して EXEMPT から外す
