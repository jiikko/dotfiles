# 1136 (research): retro で繰り返し破られた rule の項を数え、文の追記ではなく機械 (hook・道具・検査) に移す候補を出す

> 🚨 **担当中: kojiM3MBP (glogx)**（2026-12-03〜）

起票日: 2026-12-02

## 概要

retro の提案は、rule の文への追記になることが多い。番号 700 以上の retro (`*-retro-*.md`、60 本) の本文に、置き場のパスが出てくる本数を数えると (2026-12-02):

| 本文に出てくる置き場 | retro の本数 (60 本中) |
|---|---|
| `_claude/rules/` か `.claude/rules/` | 46 |
| `_claude/rules-checklists/` | 19 |
| `bin/` | 13 |
| `scripts/` | 8 |
| `_claude/hooks/` | 4 |

これは粗い数で、切り出し先として書いた行と、根拠として引いただけの行を分けていない (retro の書式に「決着」の節が無いものが多く、節で切れない)。
それでも、rule の文を指す retro は hook・道具を指す retro より桁が 1 つ多い。

文が止めるのは「思い出せば守れる」形だけ。同じ rule が何本もの retro に出るのは、文を読んでも作業の最中には思い出せない形が残っているということ。
その形は hook・道具・検査に移した方が止まる。前例: 454 (retro 266 と 450 の 2 回の事故を、PreToolUse の hook で止めた)。

番号 700 以上の retro で、名前の出た rule (2026-12-02。本数は名前が出た retro の数、出現数は延べの数。`rules-checklists/` の同名ファイルへの言及も含む):

| rule | retro の本数 | 出現数 |
|---|---|---|
| `verify-execution-not-just-exit-code.md` | 42 | 83 |
| `mutation-verify-new-tests.md` | 27 | 47 |
| `survey-receiver-guards-before-passing-new-values.md` | 18 | 37 |
| `adversarial-review-own-safeguards.md` | 16 | 23 |
| `commit-with-pathspec.md` | 9 | 14 |
| `measure-external-cli-streams-separately.md` | 9 | 13 |
| `worktree-per-session.md` | 7 | 11 |
| `use-ci-log-for-ci-inspection.md` | 4 | 7 |

## 対応方針 (調べること)

1. 上の rule ごとに、retro が「破った」と書いた項を数える (rule 単位ではなく項の単位。引用と違反を分ける)
2. 2 回以上破られた項ごとに、機械で止められるかを 3 つに分ける: 道具にまとめられる (手順の順序の誤り) / hook で止められる (字句で決まる) / 文のまま (判断が要る)
3. 「道具」「hook」に分けた項を issue に起こす。この調べの前に見えている候補は 1133 (worktree を届ける手順)・1134 (完了前の CI)・1135 (本体の書き込み)
4. retro の書式 (`_claude/issue-rules.md` の retro 節) に「この提案は機械で止められるか」を 1 行書く欄を足すかを提案する (足すかはユーザーが決める)

## 受け入れ条件

- [ ] 1 の数え方 (母集合: retro の番号の範囲と本数、「破った」と数える文の条件) と結果の表を本文に書く
- [ ] 2 の分類の結果、機械に移す候補ごとに issue が起きているか、却下の理由が書いてある

## 関連ファイル

- `_claude/issue-rules.md` (retro の節) / `_claude/skills/rule-harvest/SKILL.md` / `_claude/skills/claude-assets-health/SKILL.md`
- 1133 / 1134 / 1135

## 進捗

- 起票のみ
