# issues/ — dotfiles 固有の issue 運用

**共通規約（命名・type 語彙・状態ディレクトリ・`期限:`・`human`・`retro`・本文の書き方）は
[`_claude/issue-rules.md`](../_claude/issue-rules.md) が正本**で、issues/ を持つ repo のセッションに
SessionStart hook（`_claude/hooks/issue-rules-inject.sh`）が注入する（issue 401）。
ここには dotfiles でだけ使う道具・検査・経緯を書く。共通規約をここへ写さない。

## 採番

次の番号（作業ツリーと origin の issues/ を深さを切らずに数え、最大 + 1 を出す）:

```sh
git fetch origin
scripts/issue_next_number.sh
```

- 番号は 999 までは 3 桁、1000 からは 4 桁以上。手で数えるときも `^[0-9]{3}-`・`cut -c1-3`・文字列の `sort` を使わない
  (どれも 1000 番以降を数えず、次の採番が既にある番号を取り直す。issue 1001)。数え方の正本は `scripts/lib/issue_numbers.sh`
- `ls` でディレクトリを列挙しない: `epic/<name>/` の 2 段を数え漏らす

- **push しない書き手 (pro-con の PG) は番号を取らず `new-<type>-<slug>.md` で起票し、取り込む側が push の直前に
  `scripts/issue_number_drafts.sh` で番号を付ける**（issue 530。手順は `src/pro-con/integrator-guide.md` の役目 2）
- **番号の一意性は `tests/issues/test_issue_numbers_unique.sh` が検査する**（`make test` に自動発見で含まれる）。
  2026-08-28 に 127 と 133 が同時に衝突していたのを人手で見つけたのが起点
- **`issues/` を触る push では `githooks/pre-push` が同じ検査 (と相対リンクの検査など) を回し、落ちたら止める**（issue 572）。
  web など hook を通らない入口は止まらないので、CI の赤は「無関係」として積み増さずに直す
- 並行セッションと同時に採番するときは、番号を取る前に一声かける。衝突したら**参照の少ない側を空き番号へ寄せる**
  （`grep -rn '<番号>'` と `git log --grep='issue <番号>'` の両方を数え、commit message から参照されている側は
  動かさない）。改番したファイルの冒頭に「旧番号の話ならこの issue」と注記を残す（実例: 135 と 136）

## 着手: `scripts/issue_claim.sh <NNN>`

claim (`next/` の目印 + 本文冒頭の担当者バナー + その 2 つだけの commit + 即 push) を 1 コマンドで行う (issue 764)。
`origin/HEAD` が指すブランチから一時 worktree を切って行い、手元の checkout は触らない (作業の前に rebase / pull で取り込む)。
目印とバナーは glogx の viewer の `n` と同じ本体 (`bin/issue-claim` = `src/glogx/cmd/issue-claim`) が置く。規約の正本は
`_claude/issue-rules.d/claim-issue-in-next-and-push.md`。

## 完了: `scripts/issue_done.sh <NNN>`

🚨 **done への移動は手でやらない**。`scripts/issue_done.sh <NNN>` が ①`done/`（group issue は
`epic/<name>/done/`）へ移動 ②`next/` の claim symlink を削除 ③本文の相対リンクを張り直し、冒頭の担当者バナーを外す（issue 763）
④他 issue からの参照を張り直し、を 1 コマンドで行い、リンク検査（`tests/issues/test_issue_links_valid.sh` /
`test_next_links_valid.sh`）が落ちたら移動を戻す。手作業では 2026-09-09 に 12 件中 4 回落とした（issue 313）。
issues/ の外から markdown リンク `[issue 012](../issues/done/012-….md)` で書いた参照も張り直しの対象になる。

## 検査と表示

- `期限:` の書式は `tests/issues/test_human_issues_have_deadline.sh` が検査する（箇条書き・全角コロン・日付不正で落ちる。
  issue 375 が `- 期限:` で hook と `issue-sync` からエラーを出さずに漏れていた）
- `next/` の symlink の有効性（`../<同名>` の形に固定）は `tests/issues/test_next_links_valid.sh`、claim された issue に
  担当者バナーがあることは `tests/issues/test_next_claims_have_banner.sh`（fixture は `…_fixtures.sh`。issue 403）
- glogx の issues viewer（`i` キー）: `human` タブは件数 0 でも All の右に固定で出る。`n` で `next/` の claim を
  付け外しする。viewer は期限を表示しない。`epic/<name>/` は `▸ <name> (N ✓done)` の親行に折り畳まれ、
  group 名と同じ番号の issue だけが親行に統合される。**契約の一次情報は
  [`docs/issues-viewer-spec.md`](../docs/issues-viewer-spec.md)**
- 🚨 group 内の `waiting/`（`epic/<name>/waiting/`）は viewer 未対応（迷子 `?` になる）。`closed/` のような綴りの揺れも迷子
- 関わった issue の本文更新漏れは Stop hook `_claude/hooks/issue-progress-check.sh` が差し戻す（開始時 HEAD は
  `issue-progress-start.sh` が記録）。human / retro の催促は `human-tasks-due.sh` / `retro-open.sh`（共通処理は
  `_claude/hooks/lib/issue-hooks.sh`）

## 番号なしファイル

- `audit-log` — audit 実行の記録（TSV）。**issue ファイルをパスで参照しているため、既存ファイルを rename するとここの参照が切れる**

## 経緯

- 番号付け規約は 2026-07-16 導入。それ以前のファイルは同日に一括 rename 済み（作成日順に 001〜017。audit-log・
  コード内コメント・docs・issue 間リンクも同時更新。commit message 内の旧パスは immutable なため対象外）
