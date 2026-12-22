# 1215 (perf): 本体の checkout で make を打つたびに `tmp/` の中まで YAML を探し、約 12 秒かかる

起票日: 2026-12-22

## 概要

`Makefile` は起動のたびに `scripts/discover_yaml_files.sh` を呼ぶ。`find` が `tmp/` を結果から除くだけで中へは降りるので、作業ファイルの溜まった本体の checkout では、どの target でも待つ。
読めない dir があると `Permission denied` も出る。

## 実測 (2026-12-22、1 回ずつ。見つかる YAML はどちらも 75 本)

| checkout | 所要 |
|---|---|
| 本体 (`tmp/` の直下に 182 dir) | 11.8 秒 |
| worktree | 0.24 秒 |

## 対応方針

`tmp`・`.git`・`vendor`・`node_modules` を、`.claude/worktrees` と同じく prune で中へ降りずに除く。見つかる一覧は変えない。

## 進捗

- [x] 直した。worktree で直す前後の一覧 75 本が一致し、本体の checkout での所要は 11.8 秒 → 0.09 秒 (2026-12-22、1 回ずつ)。中へ降りないことは `tests/selftest/test_enumerations_are_derived.sh` が見る
