# shellcheck shell=sh
# tests/lib/cleanup_on_exit.sh — 使い捨ての dir を EXIT で消し、途中で終わったテストを失敗にする (sh / bash 用)。
#
#   . "$ROOT_DIR/tests/lib/cleanup_on_exit.sh"
#   TMP=$(mktemp -d); tt_cleanup_on_exit "$TMP"
#   …
#   tt_reached_end        # 最後の行に書く。rc=0 で途中から抜ける所があれば、その直前にも書く
#
# `trap 'rm -rf …' EXIT` だけにしない: /bin/sh と /bin/bash (3.2) は、set -e の下で展開のエラーで落ちても rc=0 で EXIT trap へ来るので、
# 途中で止まったテストが緑になる (scripts/check_exit_trap_finished.sh)。
# EXIT trap は 1 本しか持てない。別の後始末が要るテストは、これを使わず自分で trap を書く。

tt_cleanup_on_exit() { # $1=消す dir
  _tt_cleanup_dir=$1
  _tt_reached_end=0
  trap _tt_on_exit EXIT
}

tt_reached_end() { _tt_reached_end=1; }

# shellcheck disable=SC2329  # EXIT trap から呼ばれる
_tt_on_exit() {
  _tt_rc=$?
  rm -rf "$_tt_cleanup_dir"
  if [ "$_tt_rc" -eq 0 ] && [ "$_tt_reached_end" -ne 1 ]; then echo "✗ 最後まで走らずに終わった" >&2; _tt_rc=1; fi
  exit "$_tt_rc"
}
