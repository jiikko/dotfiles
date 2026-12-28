---
paths:
  - "**/Makefile"
  - "**/*.mk"
  - "**/.github/workflows/**"
  - "**/githooks/**"
  - "**/.githooks/**"
  - "**/.husky/**"
  - "**/lefthook.yml"
  - "**/.pre-commit-config.yaml"
  - "tests/**"
  - "**/tests/**"
  - "scripts/check_*"
  - "**/package.json"
---
<!-- paths: push の前の gate (make test・pre-push・land の照合) を組む・テストを足す場面でしか発火しない規律なので、gate とテストのファイルに触ったときだけ読み込む -->

# 自己テストは push の gate で走らせない

> **トリガー型ルール。** push の前に回す gate (`make test`・pre-push の hook・push 前の照合) にテストを足す・組み替えるとき、
> **検査の仕組みそのもの**を検査するテストを書くときに発動する。

## ルール

- **自己テスト (lint の検査スクリプト・テストの runner・CI の構成・lint の設定・gate の配線そのものを検査するテスト) を、push の前の gate に入れない** (ユーザー指示 2026-12-06)。
  gate が遅くなり、仕組みを変えていない push でも毎回走る。製品や道具のテストと置き場を分け (dotfiles は `tests/selftest/`)、手元では別の target (`make test-self`) で回す
- **gate から外しても、どこでも走らない状態にはしない**。CI で毎 push 回し (CI の赤は知らせるだけでよい)、CI の job が消えたら落ちる検査を gate 側の lint に置く
- **仕組み (Makefile・`check_*.sh`・CI の workflow・lint の設定・hook) を変えた変更では、自分で自己テストの target も回してから push する**
  - dotfiles では、`make test-self` を回すのは検査の仕組み (Makefile・`make/`・`.github/`・`tests/selftest/` など。全部は `scripts/test_scope.py` の `SELF_EXACT`・`SELF_PREFIX`) を変えたとき。
    `check_*.sh`・hook だけなら `make test-unit PATHS="<変えたファイル>"` を回す。そのファイルを直に名指す自己テストがあれば一緒に走り、残りは CI が見る (この差の `make test-self` は hook が止める)。
    `src/.golangci.yml` のような共通の部品は `make test` を回す。正本は `tests/CLAUDE.md`
- **人が使う道具のテストと、製品のコードの規約を固定するテストは、自己テストに数えず gate に残す**。検査の道具を hook・skill・別の repo も使うなら、
  その道具のテストは自己テスト側に置いたうえで、退行は CI で見ると割り切る

## なぜ

根拠・起源・実例は `~/dotfiles/_claude/rules-rationale/self-tests-not-in-push-gate.md`。
