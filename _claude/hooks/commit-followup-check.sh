#!/usr/bin/env bash
# Stop フック: このセッションの commit で 1 回だけ止めて、skill refresh-on-session (md だけの commit も) と、実装の commit なら skill codex-review (codex が許可されているマシンだけ)・skill domain-review-on-session・skill rule-harvest を促す。
# 判定・数えない commit・検出しない形は lib/commit_followup_check.py の冒頭。
# python3 が無い・本体が読めないときは何もしない (Stop を止めない)。-B: import した lib の __pycache__ を dotfiles の作業ツリーに作らない。
unset CDPATH
command -v python3 >/dev/null 2>&1 || exit 0
exec python3 -I -B "$(dirname "$0")/lib/commit_followup_check.py"
