# 1222 (chore): 1 台の Mac で、消した skill の壊れたリンクと staticcheck の不足のため make test が通らない

起票日: 2026-12-23

## 概要

ある Mac で `make test` が、変えた内容に関係なく赤になる。`bin/land` が案内する代わりの組も回せない。どちらもその Mac の環境の問題で、CI では起きない。

## 詳細 (2026-12-23 に実測)

- `tests/claude/test_dangling_symlinks.sh` が rc 1。`~/.claude/skills/review-loop` が、消した skill (`49e306e9c`) を指したまま残っている
- `make test-unused-excluding-tests` が rc 2。いまの Go に `staticcheck` が入っていない

## 対応方針

その Mac の持ち主が次を行う。

- [x] `~/dotfiles` を最新にして `./setup.sh` を打つ (壊れたリンクは setup.sh が消す)
- [x] `go install honnef.co/go/tools/cmd/staticcheck@v0.7.0`
- [ ] `make test` と `make test-unused-excluding-tests` が緑になる

## 関連ファイル

- `tests/claude/test_dangling_symlinks.sh`・`scripts/lib/dotfiles_links.sh`・`setup.sh`

## 結果 (2026-12-31、kojiM3MacBook-Pro で実測)

対象はこの Mac (ユーザーに確認した)。

- `review-loop` のリンクは既に無かった。同じ形で `~/.claude/skills/pro-con` (2026-12-29 に消した skill) が壊れて残っていたが、
  ユーザーが `./setup.sh` を打って消えた。`test_dangling_symlinks.sh` は rc 0
- `staticcheck` は v0.7.0 が入っていて、`make test-unused-excluding-tests` は rc 0
- `make test` 全体は回していない。この issue とは別の原因 (1250 の予算検査) で赤になるため、残りは 1250 で扱う
