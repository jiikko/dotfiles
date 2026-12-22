#!/usr/bin/env bash
# tests/lib/cleanup_on_exit.sh の契約を、本物の /bin/sh と /bin/bash (3.2) で固定する。
# 守るもの: 最後まで来たら rc=0 / 展開のエラーや途中の exit 0 は rc=1 / 失敗と skip (77) の rc はそのまま / どの終わり方でも dir を消す。
# shellcheck disable=SC2016
set -uo pipefail
unset CDPATH
ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
fails=0
WORK="$(mktemp -d "${TMPDIR:-/tmp}/test-cleanup-on-exit.XXXXXX")"
trap 'rm -rf "$WORK"' EXIT

check() { # $1=説明 $2=期待する rc $3=本文
  local sh rc
  printf 'set -eu\n. "$1"\ntt_cleanup_on_exit "$2"\n%s\n' "$3" > "$WORK/case.sh"
  for sh in /bin/sh /bin/bash; do
    mkdir "$WORK/a b"
    rc=0; "$sh" "$WORK/case.sh" "$ROOT_DIR/tests/lib/cleanup_on_exit.sh" "$WORK/a b" >/dev/null 2>"$WORK/err" || rc=$?
    if [ "$rc" -eq "$2" ] && [ ! -e "$WORK/a b" ]; then
      printf '  ✓ %s: %s\n' "$sh" "$1"
    else
      printf '  ✗ %s: %s: rc=%s (期待 %s): %s\n' "$sh" "$1" "$rc" "$2" "$(cat "$WORK/err")"
      fails=$((fails + 1)); rm -rf "$WORK/a b"
    fi
  done
}
check "最後まで来たら成功" 0 'tt_reached_end'
check "未設定の変数で落ちたら失敗" 1 ': "$no_such_variable"; tt_reached_end'
check "途中の exit 0 は失敗" 1 'exit 0'
check "コマンドの失敗はその rc" 3 'sh -c "exit 3"; tt_reached_end'
check "skip の 77 は変えない" 77 'exit 77'

if [ "$fails" -gt 0 ]; then printf '✗ %d 件失敗\n' "$fails"; exit 1; fi
printf '✓ cleanup_on_exit.sh の契約\n'
