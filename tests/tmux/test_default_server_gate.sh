#!/usr/bin/env bash
# 「本番 (default socket) のサーバか」の判定の unit テスト。
#
# 判定は 2 か所にある: scripts/lib/tmux_resurrect_guards.sh の tt_on_default_server と、vendor の tmux-continuum の
# on_default_socket_server (plugin は dotfiles の lib を読まない)。片方だけを直すと、-L のテストサーバが保存・復元・観測ログの
# どれかで本番として動くので、同じ表を両方に通す。
set -euo pipefail
unset CDPATH TMUX TMUX_PANE

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
# shellcheck source=scripts/lib/tmux_resurrect_guards.sh
. "$ROOT_DIR/scripts/lib/tmux_resurrect_guards.sh"
# shellcheck source=vendor/tmux-plugins/tmux-continuum/scripts/helpers.sh
. "$ROOT_DIR/vendor/tmux-plugins/tmux-continuum/scripts/helpers.sh"

ANSWER=""
tmux() { [ -n "$ANSWER" ] && printf '%s\n' "$ANSWER"; } # 終わりかけのサーバと、もう無いサーバは、何も出さずに失敗する

default="$(realpath /tmp)/tmux-$(id -u)/default"
lab="/private/tmp/lab/tmux-$(id -u)/default"
checked=0; fail=0
while IFS='|' read -r what answer env want; do
  for gate in tt_on_default_server on_default_socket_server; do
    ANSWER="$answer"; export TMUX="$env"; got=no
    if "$gate"; then got=yes; fi
    checked=$((checked + 1))
    if [ "$got" = "$want" ]; then printf '✓ %s: %s\n' "$gate" "$what"
    else printf '✗ %s: %s (本番か = %s、期待 %s)\n' "$gate" "$what" "$got" "$want"; fail=1; fi
  done
done <<EOF
本番のサーバが答える|$default|$default,1,0|yes
-L のサーバが答える|$lab|$lab,1,0|no
本番のサーバが答え、TMUX は無い|$default||yes
-L のサーバが答え、TMUX は無い|$lab||no
終わりかけの本番のサーバ (答えない)||$default,1,0|yes
終わりかけの -L のサーバ (答えない)||$lab,1,0|no
答えず、TMUX も無い (古い tmux・stub)|||yes
EOF

[ "$checked" = 14 ] || { printf '✗ 見た組が %s (期待 14)\n' "$checked"; exit 1; }
[ "$fail" = 0 ] || exit 1
printf '\nAll default server gate tests passed successfully!\n'
