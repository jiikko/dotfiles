# 1184 (feat): codex (luna) を使う機会を増やす (codex-review の反証を 5 段に・opus のレビューを luna に・commit の後の自動レビュー)

起票日: 2026-12-13

## 概要

codex の枠が余っている (2026-12-13 の `ratelimit -source codex`: 5h 0% / weekly 2%、残り 6 日 13 時間)。luna を使う機会を増やす (ユーザー要望 2026-12-13)。

## 決めたこと (ユーザー決定 2026-12-13)

- codex-review の反証を、観点の違う 5 周にして毎回全部回す (R2 指摘の精度 / R3 見落とし / R4 回帰と仕様 / R5 状態・順序・環境 / R6 使い捨ての worktree での実験)。
  2026-12-10 の「反証 1〜2 周・3 周で打ち切り」を置き換えた。「同じ観点の run を並べない」は保つ
- このマシン (koji の開発機) では、codex はユーザーの指示があるときだけ使う (2026-12-02 の全面禁止を緩めた)
- luna の使用回数を増やして出力の品質を上げられる所があれば、ほかにも当てる

## 設計

- **codex を使ってよい環境の判定を 1 か所にする**: 環境変数 `CLAUDE_CODEX` が `on-request` / `off` でないマシン。指示があるときだけ使うマシンは
  `~/.claude/settings.local.json` の env に置く (マシンごとの設定。dotfiles の settings.json には書かない)。正本は `_claude/CLAUDE.md`「レビュー方針」
- **Stop hook commit-followup-check**: 実装の commit なら、最初の段で codex-review を背景で起こす (`_claude/hooks/lib/commit_followup_check.py` の `codex_on_its_own`)。
  最初に置くのは、6 周の長い run を先に走らせ、その間に見直し・振り返り・rule-harvest を進めるため。md だけの commit では起こさない
- **R6 (実験の周)**: codex-run は read-only と review だけを扱うので、使い捨ての worktree (`<work>/exp`) で `codex exec -s workspace-write` を直接起こす。
  書いたものは `exp.patch` に残し、手順 6 で worktree ごと消して `git worktree prune` する
- **台帳**: 周ごとの結果を `ledger.md` に合わせ、次の周に貼る (前の周の本文だけを貼ると、それより前の周の却下の根拠が落ちる)
- **ほかに luna を当てた所**: rule-harvest の 5 観点の反証レビュー (観点ごとに `codex-run ro`)、skill を改修した後の 3 回の整合チェック (観点ごとに `codex-run ro`)

## 関連ファイル

- `_claude/skills/codex-review/SKILL.md` (手順 4〜6)
- `_claude/hooks/lib/commit_followup_check.py` / `tests/claude/test_commit_followup_check.sh`
- `_claude/CLAUDE.md`「レビュー方針」 / `_claude/skills/rule-harvest/SKILL.md` の 5 節 / `_claude/skills/codex-lead/SKILL.md` (周の数の参照)

## 進捗

- [x] Stop hook に codex-review の段 (wip(commit-followup-check): 実装の commit の最初の段で codex-review を背景で起こす)。
  `on-request` の判定を外す変異で、`CLAUDE_CODEX=on-request では codex-review の段を出さない` が落ちることを mutate-verify で確認 (rc=0)
- [x] このマシンの `~/.claude/settings.local.json` に `CLAUDE_CODEX=on-request` (repo の外。他の鍵は変えていないことを jq で比べた)
- [ ] codex-review の 5 段の反証・rule-harvest・CLAUDE.md の判定の commit
- [ ] skill-eval・整合チェック 3 回・反証レビュー (このマシンでは codex を指示なしで使わないので opus のサブエージェント)
