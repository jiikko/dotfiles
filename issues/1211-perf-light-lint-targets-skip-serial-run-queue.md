# 1211 (perf): 数秒で終わる lint を serial-run の順番待ちに入れない

> 🚨 **担当中: kojiM3MBP (glogx)**（2026-12-22〜）

起票日: 2026-12-22

## 概要

`make test-exit-trap-finished` (1 秒もかからない lint) が、別の worktree の `make test` を 14 分 34 秒待った。
serial-run の hook は `make test-…` を全部重いと数え、repo の列に 1 本ずつ並べる。
単独で打つ軽い lint を列から外す (ユーザー指示 2026-12-22)。

## 実測 (2026-12-22、14 コア。別の `make test` が走っている中で 1 回ずつ。秒)

| target | 所要 | CPU (user + sys) | 扱い |
|---|---|---|---|
| test-go-packages-index | 74.2 | 25.9 | 列に残す |
| test-trigger-log-writers | 11.0 | 13.4 | 列に残す |
| ほかの `scripts/check_*.sh` 15 本 | 0.05〜4.7 | 0.03〜4.8 | 列から外す |

shellcheck・zsh の構文検査・`test-lint` のような、ファイルごとにプロセスを起こすもの・束ねるものは測っておらず、列に残す。

## 対応方針

- repo の root に `.serial-run-self-serialized` を置き、15 本を宣言する。仕組みは既にある (2026-12-06 に、自分で列に並べる target のために入れた)。`isHeavy` の判定は変えない
- 宣言の意味を「自分で並べる」に加えて「軽いので並べる必要がない」にも広げ、出す文と README を直す
- 宣言した target が後で重くなる・名前が変わるのを、テストで落とす (Makefile の recipe が `scripts/check_*.sh` 1 本だけで、`test-lint` に入っていること)

## 失うもの

- 列の外で走るので、走っている間に同じ worktree を編集しても edit-guard が止めない。`serial-run status` にも出ない
- 重いテストと同時に走るので、そのテストの所要が少し延びうる

## 進捗

- [x] 宣言 (`.serial-run-self-serialized`)・文言・README・`docs/tools/serial-run.md`・`scripts/CLAUDE.md`
- [x] 宣言が軽い形のままかを見るテスト (`tests/selftest/test_light_lint_targets.sh`)。変異 6 本 (prerequisite を足す・recipe に別の make を足す・`test-lint` から外す・改名・重い target を宣言・宣言を空にする) で赤を確かめた
- [x] 別の `make test` が走っている列で実際に打つ (2026-12-22): `serial-run -- make test-cd-rc` は待たずに 6.7 秒 (serial-run のビルド込み) で終わり、宣言していない `make test-trigger-log-writers` は待ちに入った
- [x] `src/serialrun` の lint と Go のテスト (rc=0)
- [ ] 敵対的レビュー
- [ ] `make test`・`make test-self`・land
