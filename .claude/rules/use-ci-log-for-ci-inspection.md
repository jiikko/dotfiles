# CI ログの確認は `bin/ci-log` を使う (gh の多段手順を手で組まない)

## ルール

- **この repo で GitHub Actions の失敗を調べるときは `bin/ci-log` を使う**。`gh run list` → 失敗 run の id 特定 → `gh run view <id> --log-failed` を手で叩き分けない
- 引数なしの `ci-log` は **HEAD コミットに紐づく全 run のうち失敗したものすべて**の失敗ログを出す。1 回の push で複数 workflow (Lint / Bench / Tests / src_* 等) が同時に落ちても取りこぼさない
- **赤の原因が自分の変更なら、手元の `make test` が選ばなかった検査かを `scripts/ci_scope_miss.py [<commit>]` で見る** (rc=3 = 漏れ候補、rc=1 = 混在か不明。選ばない commit の差が原因なら選び方に足す。`--help`)
- 主なオプション: `ci-log <run-id>` = 指定 run の失敗ログ / `ci-log -a <run-id>` = 全 job ログ (成功含む) / `ci-log -l` = run 一覧
- **CI の完了を待つときは `ci-log -w <workflow> [<commit>]` で run を名指しして待つ** (その commit の run を headSha で照合して引き、終わるまで待って結論で rc を返す。commit を省くと HEAD)。
  **並行して push する人がいるなら `-f` を付ける** (`ci-log -w -f <workflow> [<commit>]`)。後の push に取り消されたとき (rc=7)、その commit を含む後の run へ移って待つ。
  手で run を探し直さない。移った先の赤は、間に入った他の commit が原因のこともある (issue 1208)。
  rc は 0 = success / 3 = それ以外の結論 / 7 = cancelled / 4 = run が現れない (paths filter で起動しない) / 5 = GitHub に無い (push していない) commit / 6 = 期限切れ / 1 = gh の失敗が続いて判定できない。
  `gh run watch` で待たない: jobs の API を読むので、その API の一時的な 502 で途中で抜ける (retro 1155: 1 本の run の待ちで 4 回)。`-w` は jobs を読まず、gh の失敗を間隔を空けて読み直す。
  `gh run list --limit 1` のように「最新」で選ぶと、別の commit の run を拾うことがある (2026-10-02 に 2026-09-04 の run の success を拾いかけた。issue 634)。
  run の ID だけが要るなら `ci-log -i <workflow> [<commit>]` (rc=4 は「run がまだ無い」、rc=5 は GitHub に無い commit)。
  **複数の commit をまとめて push したら、名指すのは push した範囲の先端の commit**。push の run は先端でしか走らないので、途中の commit を渡すと rc=4 が続き、再試行を使い切る (retro 1118)
  **issues/ だけの commit では Tests / Lint は起動しない** (paths-ignore)。その commit で待つのは `Issues`
  - 🚨 **名指しで待った run が緑でも、CI を待たずに push を重ねたときも、完了の報告の前に最後の commit で引数なしの `ci-log` を 1 回打ち、全 run の失敗を見る**
    (待たない運用は「確認を後回しにする」であって「見ない」ではない。retro 1015: 10 回 push して一度も見ず、赤いまま完了を報告した)。名指しは
    「待つ対象」を決めるためのもので、名指ししなかった workflow (paths 付きの検査など) については何も言わない (retro 689: 3 本を名指しで
    待って緑を見続け、`unused` の赤を 10 本見逃した)
  - Stop hook `ci-pushed-tip-check` (`_claude/hooks/lib/ci_pushed_tip_check.py`) が、このセッションが push した先端の run を引き、赤なら 1 run につき 1 回止める
    (走っている・取り消しはユーザーへの表示だけ)。対象は `.claude/ci-check-on-stop` を commit した repo だけ。hook は打ち忘れの網で、上の 1 回を省いてよい理由にはならない
- 🚨 **HEAD が緑でも「直前までが緑」ではない**。paths filter 付きの workflow は、その paths に触らない
  commit では起動しないので、赤いまま残った 1 つ前の commit が HEAD の緑に隠れる。`ci-log` は
  引数なしのとき「HEAD から辿れる commit における各 workflow の最新 run」も見て、まだ緑になって
  いない workflow を 🚨 付きで報告する (そのあと成功していれば黙る)。**この行が出たら、HEAD が
  緑でも直していない失敗が残っている**
- 🚨 **特定の workflow の結果を根拠にするときは run を名指しで確認する**。「HEAD が緑」は
  「HEAD で起動しなかった workflow」については何も言っていない (`gh run view <id> --json headSha` で
  どの commit を建てたかまで見る)

## なぜ

この repo は push ごとに複数 workflow が並走する (`.github/workflows/` に Lint / Bench / Tests / src_glogx 等)。`gh run list --limit 1` で最新 run を 1 件だけ見ると、**同じ push で落ちた別 workflow を見落とす** footgun がある。`ci-log` は headSha で束ねて失敗 run を全部拾うのでこれを構造的に防ぐ。手順を毎回考え直さない (確認方法の一本化)。

## 保守

- `bin/ci-log` が rename / 削除されたらこのルールも直す (乖離を残さない)。実体は `bin/ci-log` が真の出典で、使い方の詳細はスクリプト冒頭の usage コメントを見る
