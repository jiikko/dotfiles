#!/usr/bin/env bash
# scripts/check_test_scope_decl.sh (repo を走査するテストに test-scope の宣言が無い形を落とす lint) を、使い捨ての repo で固定する。
# 実物では、宣言が無いと選ばれなくなるテスト (issue の本文が指すパスの検査) を走査と読むことを確かめる。
set -uo pipefail
unset CDPATH
ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)" || exit 1
CHECK="$ROOT_DIR/scripts/check_test_scope_decl.sh"
# shellcheck source=tests/lib/cleanup_on_exit.sh
. "$ROOT_DIR/tests/lib/cleanup_on_exit.sh"
WORK="$(mktemp -d "${TMPDIR:-/tmp}/scope-decl.XXXXXX")" || { echo "✗ 一時 dir を作れない"; exit 1; }
tt_cleanup_on_exit "$WORK"
fails=0
ok() { printf '  ✓ %s\n' "$1"; }
ng() { printf '  ✗ %s\n' "$1"; fails=$((fails + 1)); }

F="$WORK/repo"
mkdir -p "$F/tests/a" "$F/tests/selftest" "$F/bin"
: >"$F/bin/tool"
t() { printf '#!/bin/sh\n%s\n' "$2" >"$F/$1"; }
# 走査の語があり、宣言もある (これが無いと「走査の語に当たるテストが 0 本」で落ちる)
t tests/a/test_base.sh '# test-scope: always
git ls-files'
out=""
run() { # run <期待の rc> <説明> [<出力に含む語>]
  local rc=0
  out=$("$CHECK" "$F" 2>&1) || rc=$?
  if [ "$rc" -ne "$1" ]; then ng "$2: rc=$rc (期待 $1)"; printf '%s\n' "$out" | sed 's/^/      /'; return; fi
  if [ -n "${3:-}" ] && ! grep -qF -- "$3" <<<"$out"; then ng "$2: 出力に「$3」が無い"; printf '%s\n' "$out" | sed 's/^/      /'; return; fi
  ok "$2"
}
# with <ファイル> <本文> <期待の rc> <説明> [<語>]: テストを 1 本足して検査し、空のファイルに戻す (名前が test_ でも中身が空なら何にも当たらない)
with() {
  t "$1" "$2"
  run "$3" "$4" "${5:-}"
  mv "$F/$1" "$WORK/used.$fails.$RANDOM"
}

run 0 "宣言のある走査のテストだけなら通る" "テスト 1 本を見た"
# shellcheck disable=SC2016 # テストの本文として書く字面
{
  with tests/a/test_ls.sh 'git ls-files | wc -l' 1 "git ls-files に宣言が無いと落とす" "tests/a/test_ls.sh"
  with tests/a/test_gc.sh 'git -C "$ROOT_DIR" grep -n x' 1 "git -C <dir> grep に宣言が無いと落とす" "tests/a/test_gc.sh"
  with tests/a/test_ar.sh 'git -c core.x=1 archive HEAD | tar -x' 1 "git -c k=v archive に宣言が無いと落とす" "tests/a/test_ar.sh"
  with tests/a/test_gr.sh "grep -rnI 'issues/' . \\
  --exclude-dir=.git" 1 "root (.) への grep -r に宣言が無いと落とす" "tests/a/test_gr.sh"
  with tests/a/test_grv.sh 'grep -rl x "$ROOT_DIR"' 1 "root の変数への grep -r に宣言が無いと落とす" "tests/a/test_grv.sh"
  with tests/a/test_fd.sh 'find "$ROOT_DIR" -name "*.sh"' 1 "root の変数への find に宣言が無いと落とす" "tests/a/test_fd.sh"
  with tests/a/test_fdot.sh 'find . -type f' 1 "root (.) への find に宣言が無いと落とす" "tests/a/test_fdot.sh"
  with tests/a/scan.bats 'git ls-files' 1 "bats も見る" "tests/a/scan.bats"
  with tests/a/test_sub.sh 'find "$ROOT_DIR/bin" -type f; grep -r x "$ROOT_DIR/bin"' 0 "root の下の dir を名指す走査は落とさない"
  with tests/a/test_cm.sh '# git ls-files で数える案は採らない
true' 0 "コメントの行は見ない"
  with tests/selftest/test_self.sh 'git ls-files' 0 "tests/selftest は見ない"
  with tests/a/test_scan_helper.sh 'git ls-files' 0 "テストでないファイル (helper) は見ない"
  with tests/a/test_al.sh '# test-scope: always
git ls-files' 0 "always の宣言があれば通る"
  with tests/a/test_rd.sh '# test-scope: reads bin
git ls-files bin' 0 "reads の宣言があれば通る"
  with tests/a/test_lo.sh '# test-scope: local 一時の repo へ向けた git
git ls-files' 0 "local の宣言があれば通る"
  with tests/a/test_bad.sh '# test-scope: sometimes
true' 1 "知らない形の宣言を落とす" "宣言の形が違う"
  with tests/a/test_lo2.sh '# test-scope: local
git ls-files' 1 "理由の無い local を落とす" "宣言の形が違う"
  with tests/a/test_rd2.sh '# test-scope: reads bin nowhere
true' 1 "reads のパスが repo に無ければ落とす" "reads のパスが repo に無い: nowhere"
}
# 走査の語に当たるテストが 0 本・テストが 0 本は、検査が壊れているので落とす
t tests/a/test_base.sh 'true'
run 1 "走査の語に当たるテストが 0 本なら落とす" "走査の語に当たるテストが 0 本"
mv "$F/tests/a/test_base.sh" "$WORK/base.used"
run 1 "テストが 0 本なら落とす" "1 本も列挙できなかった"
rc=0; "$CHECK" "$WORK/nowhere" >/dev/null 2>&1 || rc=$?
if [ "$rc" -eq 1 ]; then ok "root が無ければ落とす"; else ng "root が無い: rc=$rc"; fi
rc=0; "$CHECK" --help >"$WORK/help" 2>&1 || rc=$?
if [ "$rc" -eq 0 ] && grep -q 'test-scope: local' "$WORK/help"; then ok "--help は宣言の形を出す"; else ng "--help: rc=$rc"; fi

# 実物
rc=0; "$CHECK" --list >"$WORK/real" 2>&1 || rc=$?
if [ "$rc" -eq 0 ]; then ok "この repo は通る"; else ng "この repo で落ちる (rc=$rc)"; sed 's/^/      /' "$WORK/real"; fi
for want in tests/issues/test_issue_path_refs_not_stale.sh tests/tmux/test_confirm_default_gate.sh tests/githooks/test_pre_push.sh; do
  if grep -qx "scan	$want" "$WORK/real"; then ok "走査と読む: $want"; else ng "走査と読んでいない: $want"; fi
done
# 選び方の道具が、lint の受ける宣言を全部読める (local を always と読まない)
rc=0; "$ROOT_DIR/scripts/test_scope.py" --tsv --paths bin/land >"$WORK/scope" 2>&1 || rc=$?
if [ "$rc" -eq 0 ]; then ok "選び方の道具は local の宣言のある木を読める"; else ng "test_scope.py: rc=$rc"; fi
if grep -q "^test	tests/devtool/test_mutate_verify.sh	.*always" "$WORK/scope"; then ng "local の宣言を always と読んだ"; else ok "local の宣言のテストを毎回は選ばない"; fi

# make test-lint が回す (配線が外れると、宣言の無いテストが入っても誰も落とさない)
if grep -qE 'verified_trees\.sh run test-lint -- .* test-test-scope-decl( |$)' "$ROOT_DIR/Makefile" \
  && grep -qF 'scripts/check_test_scope_decl.sh' <<<"$(sed -n '/^test-test-scope-decl:/,/^$/p' "$ROOT_DIR/Makefile")"; then
  ok "make test-lint が test-test-scope-decl を回す"
else
  ng "make test-lint の並びに test-test-scope-decl が無いか、target が検査を呼ばない"
fi

echo
if [ "$fails" -gt 0 ]; then echo "✗ check_test_scope_decl のテスト: $fails 件失敗"; exit 1; fi
echo "check_test_scope_decl のテスト: すべて成功"
tt_reached_end
