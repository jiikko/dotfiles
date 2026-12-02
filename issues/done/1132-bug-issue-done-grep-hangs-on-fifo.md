# 1132 (bug): issue_done.sh の参照探しの grep -r が、repo の中の名前付きパイプ (FIFO) を開いて止まる

起票日: 2026-12-02

## 概要

`scripts/issue_done.sh` の `scan_candidates` (移す issue を指す参照を repo 全体から探す `grep -rlF`) が、repo の中にある名前付きパイプ (FIFO) を普通のファイルとして開き、書き手が来るまで待ち続けて止まる。エラーも出さず、CPU も使わずに止まったままになる。

## 詳細

- 実例 (2026-12-02、pj_energy_matching): `issue_done.sh 046 062 063 073 075 076 044 045` が 4 時間 10 分止まっていた。ログは空で、どの issue も動いていなかった (1 件目の 046 の参照を探す段で止まっていた)
  - プロセスの木は `issue_done.sh` → `grep -rlF ... -- "# 046 (task): ..." <repo root>` (状態 S、CPU 0%)
  - 止まった相手は `tmp/yomiyasu-2026-11-11/redteam/s.6zyOzS/ff.md` で、`ls -l` の先頭が `p` の FIFO。2026-11-11 の別の検証 (red team) の残骸で、名前は `.md`
- macOS の grep (BSD) は `-D action` の指定が無いと、device・FIFO・socket を普通のファイルとして読む (`man grep` の `-D action, --devices=action`。`skip` で読み飛ばす)
- `-r` は symlink をたどらないので、同じ dir の `z.md -> /dev/zero` は当たらない

## 対応方針

- `-D skip` を付けて、device・FIFO・socket を読み飛ばす。issue の参照が FIFO に書かれていることは無いので、探す対象は減らない
- 失敗の仕組み (repo の木を `grep -r` で歩くと、木の中の FIFO で止まる) で同じ形を探し、同じ手当てをする:
  - `scripts/test_fail_ledger.sh` の `issues_for` (issues/ を歩く)
  - `scripts/test_changed.sh` の `add_test_dirs_referencing` (tests/*/ を歩く)
  - `_claude/hooks/issue-progress-check.sh` (issue dir を歩く。Stop hook なので、止まるとセッションの終わりが固まる)
  - この 3 つは tmp/ を歩かないので今は当たっていない。当たりうる形は 2 通り: `issue-progress-check.sh` と `test_fail_ledger.sh` は `--include='*.md'` が付いているので、`.md` の名前の FIFO (今回の `ff.md` と同じ形) にだけ当たる。`test_changed.sh` は `--include` が無いので、`tests/*/` の中ならどんな名前の FIFO でも止まる
- 手当てしないもの:
  - `scripts/check_workflow_action_pins.sh` の `grep -r` は `.github/` を歩く (`WF_DIR=".github"`)。FIFO を置く経路が無い
  - `src/ja-writing/norace_tests.sh` の `grep -rlE --include='*_test.go' ... .` は src/ja-writing を歩く。src/ja-writing のテストは FIFO を作るが、置き場は作業フォルダの中で、名前も `*_test.go` に合わない

## 進捗

- [x] `tests/issues/test_issue_done.sh` に「repo の中の FIFO で止まらない」ケースを足した (fixture の `tmp/ff.md` を `mkfifo` で作り、`bin/runtimeout 60` の下で流す)
  - 直す前のスクリプトで赤 (`✗ repo の中の FIFO を開いて止まった (60 秒で時間切れ)`) を確かめてから直した
- [x] `issue_done.sh` の `scan_candidates` に `-D skip`。直した後はテスト全体が緑
- [x] 同じ仕組みの 3 か所に `-D skip`。`-D skip` が無いと FIFO のある dir で `grep -rlwE` が止まり (rc=124)、付けると普通のファイルだけを返すことを手で確かめた。`test_issue_progress_check.sh` / `test_test_fail_ledger.sh` / `test_test_changed_mapping.sh` は緑
- [x] 反証レビュー (opus、読み取りのみ): P1・P2 は 0 件、P3 が 3 件 (pins が歩く範囲の書き方 / norace_tests.sh の洗い出し漏れ / 3 か所の当たりうる形の違い)。3 件とも本文に反映した。反証できなかったもの: 実物の FIFO はこの 1 件だけ / `-r` は symlink をたどらない / 変異 empty-scan の sed は今も当たる / 2.10 は `-D skip` を外すと止まる
- [x] `make test-lint` は緑 (rc=0)
- [x] pj_energy_matching の本物の repo で確かめた (2026-12-02)。
  - 8 件は既に移っていた。044・045 は done/、046 は `epic/051/done/`、062・063・073・075・076 は `epic/055/done/`。046〜076 の mtime は 15:40〜17:09 で、修正の commit (15:39) より後。pj_energy_matching の issues/ は git の管理外なので、`issue_done.sh` で移したかは記録から決まらない
  - 流し直す対象が無いので、FIFO (`tmp/yomiyasu-2026-11-11/redteam/s.6zyOzS/ff.md`、`ls -l` の先頭が `p`) を残したまま、`scan_candidates` と同じ grep を 046 の見出しで流した。`-D skip` 付きは rc=0・35 秒・2 件で、外すと 20 秒の上限で止まった (rc=124)。結果は `tmp/1132-rerun-20261202/summary.txt` (dotfiles の本体の checkout)
- スコープ外 (起票しない): 参照探しが repo 全体 (`.gocache`・`node_modules`・バックアップ) を歩くので遅い件。上の実測で、pj_energy_matching では 1 件あたり 35 秒かかった (8 件なら 5 分弱)。遅さが問題になったら、何が時間を食っているかを測ってから起票する
