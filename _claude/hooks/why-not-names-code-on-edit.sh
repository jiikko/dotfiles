#!/usr/bin/env bash
# PostToolUse(Write / Edit) フック: 書いたコメントが識別子を禁じている (「`X` にしない」「`X` を付けないこと」) とき、X をコードで使う他の箇所を注入する。
# 判定・検出しない形・脅威モデルは lib/why_not_sites.py の冒頭。
#
# 🚨 止めない (additionalContext だけ)。どんな失敗も無音で rc=0 (fail-open)。

set -uo pipefail
unset CDPATH

command -v python3 >/dev/null 2>&1 || exit 0
command -v git >/dev/null 2>&1 || exit 0

here="$(cd "$(dirname "$(readlink -f "$0")")" && pwd -P)" || exit 0
# exec しない: lib の読み込み・構文の失敗も rc=0 で黙らせる
python3 -I -B "$here/lib/why_not_sites.py" "$here/lib" || true
exit 0
