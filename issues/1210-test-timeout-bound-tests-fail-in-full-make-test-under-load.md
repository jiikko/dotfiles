# 1210 (test): 負荷の高い Mac の make test で、時間の上限を持つテスト 3 件が落ちる

起票日: 2026-12-22

## 概要

手元の Mac で `make test` を 2 回回し、2 回とも次の 3 件が落ちた。変更は `zshlib/_av1ify*.zsh` と `tests/zshrc/av1ify/` だけで、3 件はどれもこれらを使わない。
同じ変更の木で単独で (2 回目の後は 5 件を並列で) 回すと、どれも rc=0 だった。

| テスト | 2 回目の run で落ちた項目 |
|---|---|
| `tests/claude/test_deny_piped_push_then_destroy.sh` | eval を 201 重ねた長い入力 (割り直しの量の上限) |
| `tests/claude/test_inject_dupscan_candidates_on_commit.sh` | heredoc の本文に git commit の行が並んでも、本物の commit を見る |
| `tests/tmux/test_server_watchdog.sh` | 背景起動: server-busy 行が書かれない (10 秒待っても成立しない) |

同じ 2 回の run では `test_deny_bare_tmux_kill.sh` (issue 422) と `test_ja_textlint_on_edit.sh` (issue 1161) も落ちた。
1 回目だけ `src/lockman` の `TestRenewDetectsLostLease` も落ち、単独では緑だった。

## 詳細

- 1 回目の run の途中で、負荷の平均 (1 分) は 123 だった
- 負荷で上限を超えたという読みは仮説 (未確認)。master の木で `make test` を回した比較はしていない

- 2026-12-23 にも、issue 1225 の変更 (CI の workflow と lint の検査) の木で 1 回回して 4 件が落ちた: `test_deny_piped_push_then_destroy.sh` (9MB の入力)・
  `test_inject_dupscan_candidates_on_commit.sh` (上の表と同じ項目)・`test_ja_textlint_on_edit.sh`・`test_ja_textlint_on_commit.sh` (この issue では初めて)。
  落ちた項目の多くに rc=124 (時間切れ) の記録があった。同じ木で 1 本ずつ回すと 4 件とも rc=0 (上の順に 21・42・68・90 秒)
- 2026-12-23 に issue 1226 の変更 (`make test-unit` と hook) の木で全体を 2 回回し、2 回とも同じ 3 件だけが落ちた: `test_deny_piped_push_then_destroy.sh`・
  `test_ja_textlint_on_commit.sh`・`test_ja_textlint_on_edit.sh` (ログの rc=124 は 8 行と 28 行)。3 件とも、この変更のファイルを読まない。
  1 回目の後に 3 件だけを回すと rc=0 (負荷の平均は回し終えた時点で 31)。run の終わりの負荷の平均 (1 分・5 分・15 分) は 1 回目が 98・78・68、2 回目が 46・66・114
- 同じ日に issue 1187 の変更 (`bin/land`・`scripts/verified_trees.sh`) の木で 1 回回し、5 件が落ちた: 上の 3 件と `test_deny_bare_tmux_kill.sh`・`test_server_watchdog.sh`。
  run の終わりの負荷の平均は 92・109・112。同じ木で 1 本ずつ回すと 5 件とも rc=0 (18・16・99・54・63 秒。回し終えた時点の 1 分の平均は 54・58・107・51・24)
- 影響: 共通の部品を変えた差は `make test` の緑の記録が無いと `bin/land` を通らないので、混んでいる間は `--untested` が要る
- 2027-01-01 に CI でも起きた: Tests の run 53053028298 の rest2 で `test_ja_textlint_on_commit.sh` が落ちた (記録は `textlint rc=124` の 7 秒)。
  CI の組の分け方を変えた (1252) 後の 5 本目の run。`test_ja_textlint_on_edit.sh` と合わせて、hook が使わない規則まで掛けていたのをやめ、hook 1 回の CPU 時間を 0.8〜2.2 秒から 0.3〜0.4 秒に減らした (1161)

## 対応方針

- 各テストの上限が、見たい退行に対してどれだけ余裕を持つかを測ってから決める。上限を広げるだけにしない

## 進捗

- [x] `test_ja_textlint_on_edit.sh`・`test_ja_textlint_on_commit.sh`: hook の仕事を減らした (2027-01-01、1161)。極端に混んだマシン (負荷の平均 43) では、まだ時間切れになることがある
- [ ] 残りのテストの上限の余裕を測る
