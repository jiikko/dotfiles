# 1128 (refactor): Stop hook `rule-harvest-check` の名前を、見直しも促す今の役目に合わせる

> **再開の条件**: 2026-12-16 以降。前の名前の入口 `_claude/hooks/rule-harvest-check.sh` (新しい入口へ exec するだけ) を消す。
> 消す前に、改名の前に起動して settings を読んだ session が残っていないかを見る (残っていれば待つ)。改名そのものは済んだ。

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

- [x] 名前を決める: `commit-followup-check` (2026-12-02 ユーザー決定。候補は post-commit-review-check・commit-reflect-check)
- [x] 改名 (hook・lib・テスト・settings・CLAUDE.md・2 つの skill の description。テストのファイル名と mktemp の接頭辞も) — refactor(hooks): Stop hook rule-harvest-check を commit-followup-check へ改名する
- [x] 環境変数: `CLAUDE_COMMIT_FOLLOWUP=off` を足し、前の `CLAUDE_RULE_HARVEST=off` も読む (どちらかが off なら止める)。
  repo の外の起動元は ~/pro-con・~/my-products に前の名前が 0 件 (敵対的レビューで確認)。前の名前を読むのをやめる時期は決めていない
- [x] 印のファイル `claude-rule-harvest.marks` は名前を据え置いた (理由は `MARKS` の直上のコメント)
- [x] 前のパスに、新しい入口へ exec するだけの `rule-harvest-check.sh` を残した。session の途中で settings を読み直すかは未実測のまま
- 確かめたこと: 変異 3 本がそれぞれ狙った検査で red (新しい環境変数の判定を外す / 前の環境変数の判定を外す / 前の入口の exec を消す)。
  make test-lint・make test rc=0。常時読み込みは global 層 110988 字 (上限 111000)
- 敵対的レビュー (opus): P1 はコメントの issue 番号 (test-comment-provenance が落とす) で、直した。shim の起動・テストの素通り・参照の取り残しは壊せなかった
- [ ] 2026-12-16 以降に前の名前の入口を消す (冒頭の再開の条件)
