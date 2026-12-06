# 新規 issue を作成したら codex に通すこと

## ルール

- **issue を新規作成 / 大幅改訂したら、コミット前に必ず codex review を通す**
- **依頼は「妥当性の確認」ではなく「反証」で投げる**。「この issue の主張は誤りだという前提で、事実と食い違う箇所を挙げて」と敵対側に立たせる (肯定形で聞くと追認が返ってくる)
- codex 指摘 (P1/P2/P3) は無視せず、根拠の弱い断定 / カウント / 関連 issue 参照を訂正する
- 本文の commit 前にレビューした訂正は、本文と同じ commit に入れてよい。**commit 済みの issue を後からレビューしたときの訂正は別 commit として残す** (事実誤認の修正履歴を後追いできる形)
- 流れ: **ぼやき / audit 出力 → issue 化 → codex review → 訂正 commit** を 1 セットとする
- **codex を使わない環境では、観点を分けたサブエージェント (read-only) の反証レビューで代替する** (作法は
  `~/.claude/CLAUDE.md`「レビュー方針」。実績: dotfiles 2026-08-22 は 3 体・重複除去 14 件 → 対応 11 / 記録 3、
  2026-08-27 は P1 3 件がいずれも本物)。**「外部レビューを通せない環境だから省略する」は採らない**
  (省略するなら、その旨を issue に明記して「反証されていない仕様」として扱う)

## なぜ

根拠・起源・実例は `~/dotfiles/_claude/rules-rationale/issue-creation-codex-review.md` に置く（起動時には読まれない。ルールを疑う・改訂するときに読む）。

## 採用パターン

### A. ぼやき → issue 化

```bash
# 1. issue を書く (まだ commit しない)
# 2. codex に通す
cat > tmp/issue-NNN-review-YYYYMMDD/prompt.md <<EOF
issue のレビュー依頼。この issue の記述は間違っているという前提で、現コードと突き合わせて反証してほしい。

## 聞きたいこと
- 事実誤認 (file:line / カウント / 関連 issue 参照)
- 対応方針の見落とし / 断定が現コードと一致しているか / 重要度判断の妥当性
- この issue が「既に修正済み」「そもそも再現しない」可能性はないか (根拠つきで)
- 本文が「未決」「方針が無い」と書く事柄ごとに、決めた記録 (issues/ 全体・todo・docs) が既に無いか

問題のあるものだけ重要度順 (P1/P2/P3) に。反証できなかった主張は「反証できなかった」と明記して。
---
EOF
cat issues/NNN-*.md >> tmp/issue-NNN-review-YYYYMMDD/prompt.md   # 必要なら関連コードも
cat tmp/issue-NNN-review-YYYYMMDD/prompt.md | codex exec -m gpt-6-luna -c model_reasoning_effort="max" -s read-only --skip-git-repo-check --color never -

# 3. 指摘を反映して issue を訂正してから commit
```

### B. audit 出力 → issue 化 (一括作成時)

1 件ずつ通すとコストが高いので、以下に該当する**主要 issue だけ**通す:

- `bug` / `perf` カテゴリの高 priority
- 関連 issue を 2 つ以上参照している (参照の事実誤認リスク)
- ファイル名 / 行番号を断定している

`refactor` / `ux` の low priority は自己レビューで OK。

### C. 既存 issue の大幅改訂

priority 変更 / 対応方針の根本見直し / 関連 issue 追加をしたら改訂後に通す。

## 対象外 (codex 不要)

- skeleton (本文は後で) / typo・リンク切れ修正 / 進捗チェックボックスの更新
- 完了済み issue の `done/` 移動 / 機械的ログファイル / 5 行以下の chore 系 issue

## 関連

- [`pending-issue-rationale-in-code.md`](../rules/pending-issue-rationale-in-code.md) — 併用すると issue / コード両側で誤った前提が残らない
- codex-review はスキル経由で起動する (`~/.claude/skills/codex-review/SKILL.md`)。`make review` がある app では review-loop skill (`~/.claude/skills/review-loop/SKILL.md`) 経由で叩く
