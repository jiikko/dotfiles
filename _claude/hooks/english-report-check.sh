#!/usr/bin/env bash
# Stop フック: 最後の応答が英語に崩れていたら止めて、日本語で書き直させる。判定・閾値・検出しない形は lib/english_report_check.py の冒頭。
# python3 が無い・本体が読めないときは何もしない (Stop を止めない)。-B: import した lib の __pycache__ を dotfiles の作業ツリーに作らない。
unset CDPATH
command -v python3 >/dev/null 2>&1 || exit 0
exec python3 -I -B "$(dirname "$0")/lib/english_report_check.py"
