# 1169 (bug): test-instruction-budget が master で赤い (他の repo の層が OTHER_REPO_RESERVE を 296 字超える)

> 🚨 **担当中: kojiM3MBP (glogx)**（2026-12-06〜）

起票日: 2026-12-06

## 概要

`make test-instruction-budget` (`scripts/check_instruction_budget.sh`) が master (8de823f76) で rc=2 になる:
`✗ 他の repo の層が定数 OTHER_REPO_RESERVE を 296 字超えている。そのセッションは global 層 110992 字と合わせて 150288 字になる`。
この検査は手元の他の repo の指示ファイルも数えるので、dotfiles の commit と関係なく赤くなる。make test が赤いままになり、bin/land の照合が通らない。

## 対応方針

メッセージの案内どおり、重い repo を縮めるか、定数を上げて global 層を縮める (issue 1044 の続き)。どの repo が超えたかを検査の出力で確かめてから決める。

## 進捗

- 2026-12-06 の実測 (`scripts/measure_repo_instruction_layers.py`): 最大は obaket の macOS で起動したセッションの 39,296 字 (umbrella 15,316 を含む。内訳は obaket の `CLAUDE.md` 8,183・`macOS/CLAUDE.md` 5,739 と常時読み込みの rule)。2 位は dropbox-multi-video-player-electron の 37,309 字
- [x] 方針を決める (ユーザー決定 2026-12-06): **dotfiles で完結させる**。定数 `OTHER_REPO_RESERVE` を 39,000 → 40,500 に上げ、global 層を上限 109,500 以下へ縮める。obaket は触らない
  (このマシンに obaket の checkout も obaket を扱うセッションも無かった。前回 1156 は「重い repo を縮め、定数は変えない」を選んでいた)
- [x] global 層を claude-md-compact で縮める: 110,992 → 109,351 字 (上限 109,500 まで 149 字)。発動したときだけ要る細目を、起動時に読まれない checklist / rationale へ移し、本文には発動点と Read の 1 行を残した
  - verify-execution: 操作の台本を流す道具の 3 項・テストのホストで UI の大きさを測る項 → checklist。GOTMPDIR の実例と bash を使う理由の説明 → rationale
  - subagent-model-tiering: 再開の予約の手順・codex の疎通確認の細目 → 新しい checklist (`_claude/rules-checklists/subagent-model-tiering.md`)。「予約せずに止めない」「通らなければ長い工程を起動しない」は本文に残した
  - survey-receiver-guards: HTTP の fake・stub の header・protocol の extension の実装つきの要件 → 新しい checklist
  - mutation-verify: `mutate-verify` が強制する guard の列挙 (rc=9・rc=10・worktree の扱い) → checklist
  - instrument-before-second-fix: 観測手段の表のうち 3 行 (人の操作を待つ観測・view の使い回し・合図を複数持つ機構) → 新しい checklist
  - 動かさなかったもの: `_claude/CLAUDE.md` の「シンボル検索の使い分け」(ユーザー指示 2026-10-28 で常時読み込みに足した節。issue 941)
  - 関門 (`fidelity.py --base origin/master`): 消えた部品 1 件・読む候補 4 件。全部読み、移したものか変えていない行の照合の揺れで、戻すものは無かった
  - 反証レビュー (opus 1 体): P1 なし。採った指摘 = survey-receiver と verify-execution の Read の行に checklist のパスが無い (P2・P3)、mutation-verify の checklist の「下の節」は上の誤り (P3)、codex の「通らなければ起動しない」を本文に残す (P3)。
    却下 = テストが定数をスクリプトから読むので、定数が小さすぎても検出しない (P3)。理由: 定数が十分かを見るのは手元の実行で他の repo を測る分岐で、このテストは境界の契約を固定するもの (テストのコメントに書いた)
- [x] `scripts/check_instruction_budget.sh` の定数を 40,500 にし、注記の測定値を 2026-12-06 の値にした。`tests/selftest/test_check_instruction_budget.sh` は境界の値をスクリプトの定数から組む形にした (定数を変えるたびにテストを書き換えない)
  - 変異: `global_limit` を 1 字ゆるめると「上限ちょうど」と「上限超え」の 2 件が red (`mutate-verify`)
  - `scripts/check_instruction_budget.sh` (手元・gh で他の repo を測る経路) は rc=0
- 残り: global 層の余裕は 149 字、obaket の macOS の層の余裕は 1,204 字。rule を足すときは同じ変更で縮める
