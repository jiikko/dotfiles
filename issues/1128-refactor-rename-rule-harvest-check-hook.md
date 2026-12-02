# 1128 (refactor): Stop hook `rule-harvest-check` の名前を、見直しも促す今の役目に合わせる

> 🚨 **担当中: kojiM3MBP (glogx)**（2026-12-02〜）

起票日: 2026-12-02

## 概要

Stop hook `rule-harvest-check` は、commit の後に 2 つの skill を促す: refresh-on-session (session。差分の見直し) と rule-harvest。
md だけの commit では見直しだけを促し、rule-harvest は促さない (issues/・issue/ の md・root の tmp/ だけの commit では何も促さない。`is_review_doc_path`)。名前は rule-harvest だけを言っているので、
hook の文・settings・ログに出る名前から「見直しも促す」が読めない。名前を役目 (commit の後の振り返りを促す) に合わせる。

## 詳細

今の名前が出ている場所 (2026-12-02 に `git grep -n -c 'rule-harvest-check\|rule_harvest_check'` で数えた。issues/done は除く):

| 場所 | 件数 | 中身 |
|---|---|---|
| `_claude/hooks/rule-harvest-check.sh` | 2 | 入口のシェル (冒頭のコメントと `exec` する lib のパス) |
| `_claude/hooks/lib/rule_harvest_check.py` | 3 | 本体。block の文の先頭 `(Stop hook rule-harvest-check)` と warn の接頭辞 2 か所 |
| `tests/claude/test_rule_harvest_check.sh` | 4 | テスト |
| `_claude/settings.json` | 1 | Stop の `command` |
| `_claude/CLAUDE.md` | 1 | 「Stop hook `rule-harvest-check` が止めたら、その指示 (skill の順) に従う」 |
| `_claude/skills/rule-harvest/SKILL.md` | 1 | description の発動点 |
| `_claude/skills/refresh-on-session/SKILL.md` | 1 | description の発動点 |

名前に付いた他の識別子 (変えるかを同じ issue で決める):

- 環境変数 `CLAUDE_RULE_HARVEST=off` は、見直しを含めて hook 全体を止める (`rule_harvest_check.py` の `main`)。見直しだけを外すのは `CLAUDE_REFRESH_ON_SESSION=off`。
  repo の中で `CLAUDE_RULE_HARVEST` を渡す起動元は 0 件 (skill rule-harvest の案内とテストだけ)。repo の外 (pro-con などが無人の `claude -p` に渡しているか) は未確認
- 印のファイル `claude-rule-harvest.marks` (`MARKS`)。hook・lib の改名だけなら影響しない。`MARKS` の名前を変えると、走っている session の `seen` が空になり、
  `main` は transcript を頭から読み直すので、その session で報告済みの sha が全部もう 1 回 block に並ぶ。変えるなら古い名前も読む
- 改名で揃えるなら、テストのファイル名 `tests/claude/test_rule_harvest_check.sh` と `mktemp` の接頭辞 `rule-harvest.XXXXXX` も対象 (上の grep には出ない)

## 対応方針

- 新しい名前の候補: `post-commit-review-check` / `commit-reflect-check`。決めるのは着手時 (ユーザーに候補を見せる)
- 実体パスから動く hook なので、`settings.json` の `command` と入口のシェルを同じ commit で改名し、push の後に `~/dotfiles` へ pull する。
  `~/.claude/settings.json` は `~/dotfiles/_claude/settings.json` への symlink なので、pull の前は settings と入口が古いまま揃っていて壊れない。
  壊れうるのは pull の後で、稼働中の session が起動時に読んだ hook の設定を使い続けるなら、消えた古いパスを Stop のたびに呼ぶ
  (session 中に settings を読み直すかは未実測)。着手時に測るか、古いパスに新しい入口へ `exec` するだけのシェルを一定期間残す
- 環境変数は、改名するなら古い名前も一定期間読む (外の起動元が未確認のため)。読まなくなる時期を issue に書く
- `_claude/CLAUDE.md` の行は常時読み込みの上限 (global 層) の残りが少ない (2026-12-02 の簡易な数え方で約 15 字。上限は `scripts/check_instruction_budget.sh`)。改名で字数が増えないようにする

## 関連ファイル

- `_claude/hooks/rule-harvest-check.sh`
- `_claude/hooks/lib/rule_harvest_check.py`
- `tests/claude/test_rule_harvest_check.sh`
- `_claude/settings.json`

## 進捗

- [ ] 名前を決める
- [ ] 改名 (hook・lib・テスト・settings・CLAUDE.md・2 つの skill の description)
- [ ] 環境変数・印のファイルの扱いを決めて実装する
