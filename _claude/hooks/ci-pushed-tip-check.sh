#!/usr/bin/env bash
# Stop フック: このセッションが push した先端の commit の CI を引き、赤なら 1 run につき 1 回だけ止めて完了の報告に書かせる。
# 走っている・取り消しは systemMessage でユーザーにだけ出す。対象は .claude/ci-check-on-stop を commit した repo だけ。
# 判定・検出しない形は lib/ci_pushed_tip_check.py の冒頭。
# python3 が無い・本体が読めないときは何もしない (Stop を止めない)。-B: import した lib の __pycache__ を dotfiles の作業ツリーに作らない。
unset CDPATH
command -v python3 >/dev/null 2>&1 || exit 0
exec python3 -I -B "$(dirname "$0")/lib/ci_pushed_tip_check.py"
