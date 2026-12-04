#!/usr/bin/env bash
# PreToolUse(Bash): ファイルを書き換えるスクリプトの後ろに、その成否を見ずに git commit / push を並べた Bash を deny する。
# 判定・脅威モデル・検出しない形は lib/deny_edit_script_then_commit.py の冒頭。
# python3 が無いときは何もしない (fail-open)。-B: import した lib の __pycache__ を dotfiles の作業ツリーに作らない。
unset CDPATH
command -v python3 >/dev/null 2>&1 || exit 0
exec python3 -I -B "$(dirname "$0")/lib/deny_edit_script_then_commit.py"
