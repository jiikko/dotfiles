#!/usr/bin/env bash
# Stop フック: 自分の次の行動を言い切って終わろうとしたターンを 1 度だけ差し戻す。判定・差し戻さない場合・検出しない形は lib/next_step_check.py の冒頭。
# python3 が無い・本体が読めないときは何もしない (Stop を止めない)。-B: import した lib の __pycache__ を dotfiles の作業ツリーに作らない。
unset CDPATH
command -v python3 >/dev/null 2>&1 || exit 0
exec python3 -I -B "$(dirname "$0")/lib/next_step_check.py"
