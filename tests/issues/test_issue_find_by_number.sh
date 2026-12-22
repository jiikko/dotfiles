#!/usr/bin/env bash
# scripts/lib/issue_numbers.sh の issue_find_by_number を、Go の HasNumber と同じ表 (src/glogx/issues/testdata/number_match.tsv) で検査する。
# 表の 1 行ごとに、そのファイル 1 つだけを置いた dir で引き、引いた / 引かないが表と一致するかを見る。
set -euo pipefail
unset CDPATH

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
TABLE="$ROOT_DIR/src/glogx/issues/testdata/number_match.tsv"
# shellcheck source=scripts/lib/issue_numbers.sh
. "$ROOT_DIR/scripts/lib/issue_numbers.sh"

work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT

rows=0 fails=0
while IFS=$'\t' read -r name num want; do
  case "$name" in '' | '#'*) continue ;; esac
  rows=$((rows + 1))
  d="$work/$rows"
  mkdir -p "$d/done"
  : > "$d/done/$name"
  got="$(issue_find_by_number "$d" "$num" | wc -l | tr -d ' ')"
  if [ "$got" != "$want" ]; then
    printf '✗ %s を %s で引いた件数 %s (表は %s)\n' "$name" "$num" "$got" "$want" >&2
    fails=$((fails + 1))
  fi
done < "$TABLE"

[ "$rows" -gt 0 ] || { printf '✗ 表 %s から 1 行も読めない\n' "$TABLE" >&2; exit 1; }
[ "$fails" -eq 0 ] || exit 1
printf '✓ issue_find_by_number: 表の %d 行が Go の HasNumber と同じ結果\n' "$rows"
