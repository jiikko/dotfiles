#!/usr/bin/env bash
# root の Makefile が、bin/land の照合する木を記録する検査 (test・test-lint・test-unused-excluding-tests・test-dupscan-gate・test-module) を
# scripts/verified_trees.sh の run で包み、包んだ先のコマンドが実在することを確かめる。
# なぜ: tests/bin/test_land.sh は verified_trees.sh を直に呼ぶので、Makefile の label の取り違えや、包んだコマンドの名前の崩れ
# (空白が落ちて次の target と繋がる等) が緑のまま通る。崩れると make test が常に赤になり、記録が書かれず land が止まる。
set -uo pipefail
unset CDPATH
ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
MK="$ROOT_DIR/Makefile"
fail=0
checked=0
# expect_wrap <target> <label の字面 (scripts/verified_trees.sh の check が照合する名前)> <包んだ先の最初の語 (Makefile の字面)>
expect_wrap() {
  local recipe line first
  checked=$((checked + 1))
  recipe=$(sed -n "/^$1:/,/^\$/p" "$MK")
  line=$(printf '%s\n' "$recipe" | grep -F "verified_trees.sh run $2 -- " | head -1)
  if [ -z "$line" ]; then
    printf '✗ %s: verified_trees.sh run %s -- で包んでいない\n' "$1" "$2"; fail=1; return
  fi
  first=$(printf '%s\n' "$line" | sed -E 's/^[^-]*verified_trees\.sh run .* -- ([^ ]+).*/\1/')
  if [ "$first" != "$3" ]; then
    printf '✗ %s: 包んだ先が %s (期待 %s)\n' "$1" "$first" "$3"; fail=1; return
  fi
  case "$first" in
    '$(MAKE)') ;;
    *) [ -x "$ROOT_DIR/$first" ] || { printf '✗ %s: 包んだ先 %s が実行できない\n' "$1" "$first"; fail=1; return; } ;;
  esac
  printf '✓ %s: run %s -- %s\n' "$1" "$2" "$first"
}
expect_wrap test-guarded test '$(MAKE)'
expect_wrap test-lint test-lint scripts/run_make_targets_parallel.sh
expect_wrap test-unused-excluding-tests test-unused-excluding-tests scripts/check_unused_excluding_tests.sh
expect_wrap test-dupscan-gate test-dupscan-gate '$(MAKE)'
grep -qE '^test-dupscan-gate-run:' "$MK" || { printf '✗ test-dupscan-gate が包む test-dupscan-gate-run が Makefile に無い\n'; fail=1; }
expect_wrap test-module 'module:$(patsubst ./%,%,$(patsubst %/,%,$(M)))' '$(MAKE)'
# 差に関係するテストだけを回す本体は、label を自分で決めるので run-scoped で包む
checked=$((checked + 1))
if grep -qF 'verified_trees.sh run-scoped -- env MAKE="$(MAKE) --no-print-directory" ./scripts/test_scoped.sh' <<<"$(sed -n '/^test-scoped-guarded:/,/^$/p' "$MK")"; then
  printf '✓ test-scoped-guarded: run-scoped -- scripts/test_scoped.sh\n'
else
  printf '✗ test-scoped-guarded: verified_trees.sh run-scoped -- で scripts/test_scoped.sh を包んでいない\n'; fail=1
fi
# test-lint の並べた target が 1 つ以上あり、どれも Makefile の target であること (語が繋がると存在しない target になる)
targets=$(sed -n '/^test-lint:/,/^$/p' "$MK" | grep -F 'run_make_targets_parallel.sh' | sed -E 's/.*run_make_targets_parallel\.sh //')
n=0
for t in $targets; do
  n=$((n + 1))
  grep -qE "^$t:" "$MK" || { printf '✗ test-lint の並べた target %s が Makefile に無い\n' "$t"; fail=1; }
done
[ "$n" -gt 0 ] || { printf '✗ test-lint が並べた target を 1 つも読めない\n'; fail=1; }
printf '検査した包み: %d 件 / test-lint の target: %d 件\n' "$checked" "$n"
exit "$fail"
