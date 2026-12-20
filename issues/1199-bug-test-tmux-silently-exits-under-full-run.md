# 1199 (bug): test_tmux.sh が全体の run でだけ terminal-features の検査で黙って落ちる

> 🚨 **担当中: M4Pro-MacBook-Pro (glogx)**（2026-12-20〜）

起票日: 2026-12-20

## 概要

`tests/tmux/test_tmux.sh` が `make test` の全体の run でだけ、terminal-features の検査で理由を出さずに落ちる。本文は後で書く。
