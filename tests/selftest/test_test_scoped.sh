#!/usr/bin/env bash
# 差に関係するテストだけを回す本体 (scripts/test_scoped.sh) が、選んだものを全部回し、
# 結果の無いテストを緑にせず、記録してよい run だけ label を書くことを確かめる。
#
# 手段: test_scoped.sh を一時の repo に写し、選び方の道具と make を偽物にして、呼ばれ方と記録を見る。本物のテストは回さない。
set -uo pipefail
unset CDPATH
# runner をわざと落とすので、落ちたテストの記録を切る
export TEST_FAIL_LEDGER=

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
cd "$ROOT_DIR" || exit 1
W="$(mktemp -d)"
trap 'rm -rf "$W"' EXIT

pass=0
fail=0
ok() { printf '✓ %s\n' "$1"; pass=$((pass + 1)); }
ng() { printf '✗ %s\n' "$1"; fail=$((fail + 1)); }
# has <説明> <ERE> <ファイル>
has() { if grep -qE -- "$2" "$3"; then ok "$1"; else ng "$1 (無い: $2)"; sed 's/^/    | /' "$3" | tail -15; fi; }
hasnt() { if grep -qE -- "$2" "$3"; then ng "$1 (在る: $2)"; else ok "$1"; fi; }

# ---------------------------------------------------------------- scripts/test_scoped.sh
R="$W/repo"
mkdir -p "$R/scripts" "$R/tests" "$R/src/m1"
cp "$ROOT_DIR/scripts/test_scoped.sh" "$R/scripts/test_scoped.sh"
# 偽の選び方の道具: PLAN のファイルをそのまま出す。PLAN_RC があればその rc で落ちる
cat >"$R/scripts/test_scope.py" <<'PY'
import os, sys
if os.environ.get("PLAN_RC"):
    sys.exit(int(os.environ["PLAN_RC"]))
sys.stdout.write(open(os.environ["PLAN"]).read())
PY
: >"$R/tests/a.bats"
(
  cd "$R" || exit 1
  export GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1
  git init -q . && git -c user.name=t -c user.email=t@example.com commit -q --allow-empty -m base
) || { echo "✗ 一時の repo を作れない"; exit 1; }
BASE=$(git -C "$R" rev-parse HEAD)
BASE_TREE=$(git -C "$R" rev-parse 'HEAD^{tree}')
TREE=1111111111111111111111111111111111111111

# 偽の make: 呼ばれ方を記録し、test-listed と test-bats は報告先へ書く。
#   FAKE_DROP=<名前> その 1 本を報告しない / FAKE_RC=<n> 報告する rc / FAKE_NO_BATS=1 bats を報告しない / FAKE_FAIL=<target> その target は rc=1
cat >"$W/fakemake" <<EOF
#!/bin/sh
echo "\$*" >> "$W/calls"
echo "ran_out=\${TEST_RAN_OUT:-none}" >> "$W/calls"
for a in "\$@"; do
  case "\$a" in
    TEST_LIST=*) cp "\${a#TEST_LIST=}" "$W/seen_list"
      while IFS= read -r t; do [ "\$t" = "\${FAKE_DROP:-}" ] || echo "\${FAKE_RC:-0} \$t" >> "\$TEST_RAN_OUT"; done < "\${a#TEST_LIST=}" ;;
    test-bats) [ -n "\${FAKE_NO_BATS:-}" ] || echo "\${FAKE_RC:-0} tests/a.bats" >> "\$TEST_RAN_OUT" ;;
  esac
  [ "\$a" != "\${FAKE_FAIL:-}" ] || exit 1
done
exit 0
EOF
chmod +x "$W/fakemake"

PLAN="$W/plan"
plan_normal() {
  printf '%s\t%s\t%s\n' base "$BASE" x tree "$TREE" x always test-lint 毎回 always test-syntax 毎回 \
    test tests/x/test_b.sh "bin/b: 名指す" test tests/x/test_a.sh "bin/a: 名指す" target test-bats x module m1 x \
    selftest tests/selftest/test_s.sh x self "make test-self" x notest docs/x.md x >"$PLAN"
}
# scoped [env…]: 一時の repo の test_scoped.sh を偽の make で回す。結果は $rc・$W/out・$W/calls・$W/record
scoped() {
  : >"$W/calls"; rm -f "$W/record" "$W/seen_list"
  rc=0
  env PLAN="$PLAN" MAKE="$W/fakemake" VERIFIED_TREES_RECORD="$W/record" "$@" "$R/scripts/test_scoped.sh" >"$W/out" 2>&1 || rc=$?
}
record_is() { # record_is <説明> <期待する行。空なら「書かない」>
  local got=""
  [ ! -f "$W/record" ] || got=$(cat "$W/record")
  if [ "$got" = "$2" ]; then ok "$1"; else ng "$1 (記録: '${got}' / 期待: '$2')"; fi
}

plan_normal
scoped
[ "$rc" -eq 0 ] && ok "選んだものが全部緑なら rc=0" || { ng "緑の plan で rc=$rc"; cat "$W/out"; }
for want in '^test-lint$' '^test-syntax$' '^test-bats$' '^test-listed TEST_LIST=' '^test-go-lint GO_PROJECT_DIRS=src/m1 ?$' '^test-go GO_PROJECT_DIRS=src/m1 ?$'; do
  has "呼ぶ: $want" "$want" "$W/calls"
done
hasnt "全部の target は呼ばない" '^test-all' "$W/calls"
hasnt "自己テストは回さない" 'test-self|selftest' "$W/calls"
[ "$(tr '\n' ' ' <"$W/seen_list")" = "tests/x/test_a.sh tests/x/test_b.sh " ] && ok "一覧は選んだテストだけ (自己テスト・bats を入れない)" || ng "渡した一覧: $(tr '\n' ' ' <"$W/seen_list")"
record_is "緑なら、起点の木の label と選んだときの木を書く" "test-scope:$BASE_TREE	$TREE"
has "仕組みを変えた差では make test-self も回すと出す" 'make test-self も回す' "$W/out"
has "全部は make test-full と出す" '全部は make test-full' "$W/out"
has "選んだ理由を出す" '名指す' "$W/out"

scoped FAKE_DROP=tests/x/test_a.sh
[ "$rc" -ne 0 ] && ok "選んだのに結果の無いテストがあれば失敗" || ng "結果の無いテストがあるのに rc=0"
has "結果の無いテストを名前で出す" '^  tests/x/test_a.sh$' "$W/out"
record_is "結果の無いテストがあれば書かない" ""

scoped FAKE_NO_BATS=1
[ "$rc" -ne 0 ] && grep -q '^  tests/a.bats$' "$W/out" && ok "test-bats を選んだのに .bats の結果が無ければ失敗" || ng "bats の結果が無いのに rc=$rc"

scoped FAKE_RC=77
[ "$rc" -eq 0 ] && ok "全部 skip でも失敗にはしない" || ng "全部 skip で rc=$rc"
record_is "選んだテストが全部 skip なら書かない" ""
has "全部 skip と出す" '全部 skip' "$W/out"

scoped FAKE_FAIL=test-lint
[ "$rc" -ne 0 ] && ok "target が落ちたら失敗" || ng "target が落ちたのに rc=0"
has "1 本目が落ちても残りを回す (テスト)" '^test-listed ' "$W/calls"
has "1 本目が落ちても残りを回す (Go)" '^test-go ' "$W/calls"
has "落ちたものをまとめて出す" '失敗:.*test-lint' "$W/out"
record_is "失敗した run は書かない" ""

scoped FAKE_FAIL=test-go-lint
[ "$rc" -ne 0 ] && grep -q '^test-go GO_PROJECT_DIRS' "$W/calls" && ok "Go の lint が落ちても test を回す" || ng "Go の lint が落ちた後の扱い (rc=$rc)"

# テストだけの plan で 1 本だけ skip: 記録する
printf '%s\t%s\t%s\n' base "$BASE" x tree "$TREE" x always test-lint x always test-syntax x test tests/x/test_a.sh x >"$PLAN"
scoped
record_is "テストだけの差でも書く" "test-scope:$BASE_TREE	$TREE"
hasnt "module が無ければ Go の target を呼ばない" 'test-go' "$W/calls"
hasnt "bats を選んでいなければ呼ばない" 'test-bats' "$W/calls"
hasnt "仕組みを変えていなければ test-self の案内を出さない" 'test-self' "$W/out"

# 起点の木を読めなければ書かない
printf '%s\t%s\t%s\n' base 0000000000000000000000000000000000000000 x tree "$TREE" x always test-lint x test tests/x/test_a.sh x >"$PLAN"
scoped
[ "$rc" -eq 0 ] && ok "起点を読めなくても、回したものが緑なら rc=0" || ng "起点を読めない plan で rc=$rc"
record_is "起点の木を読めなければ書かない" ""

# 差が空: 毎回のものだけ。書かない
printf '%s\t%s\t%s\n' base "$BASE" x tree "$TREE" x empty 差が無い x always test-lint x always test-syntax x >"$PLAN"
scoped
[ "$rc" -eq 0 ] && ok "差が空なら rc=0" || ng "差が空で rc=$rc"
has "差が空でも毎回の検査は回す" '^test-lint$' "$W/calls"
hasnt "差が空ならテストを回さない" 'test-listed|test-all' "$W/calls"
record_is "差が空の run は書かない" ""
has "差が無いと出す" '差が無い。.*make test-full' "$W/out"

# 全部に切り替える: test-all だけ。label は test
printf '%s\t%s\t%s\n' base "$BASE" x tree "$TREE" x full "make test" "共通の部品: Makefile" always test-lint x always test-syntax x self "make test-self" x >"$PLAN"
scoped
[ "$rc" -eq 0 ] && ok "全部に切り替えた run が緑なら rc=0" || ng "全部の plan で rc=$rc"
has "全部に切り替えたら test-all を呼ぶ" '^test-all$' "$W/calls"
hasnt "全部に切り替えたら部分の target を呼ばない" '^test-lint$|test-listed' "$W/calls"
hasnt "全部の run には報告先を渡さない" 'ran_out=/' "$W/calls"
record_is "全部の run は label test で書く" "test	$TREE"
has "切り替えた理由を出す" '共通の部品: Makefile' "$W/out"
scoped FAKE_FAIL=test-all
[ "$rc" -ne 0 ] && ok "全部の run が落ちたら失敗" || ng "test-all が落ちたのに rc=0"
record_is "落ちた全部の run は書かない" ""

# 選び方の道具が落ちたら何も回さない
plan_normal
scoped PLAN_RC=1
[ "$rc" -ne 0 ] && [ ! -s "$W/calls" ] && ok "選べなければ何も回さず失敗" || ng "選べないのに回した (rc=$rc)"
has "選べないときは make test-full を案内する" 'make test-full' "$W/out"

# 記録先が無くても動く
: >"$W/calls"; rc=0
env PLAN="$PLAN" MAKE="$W/fakemake" "$R/scripts/test_scoped.sh" >"$W/out" 2>&1 || rc=$?
[ "$rc" -eq 0 ] && ok "記録先が無くても緑" || ng "記録先なしで rc=$rc"

# ---------------------------------------------------------------- Makefile の配線
rule() { sed -n "/^$1:/,/^\$/p" "$ROOT_DIR/Makefile"; }
grep -q 'serial_run) \$(MAKE) --no-print-directory test-scoped-guarded' <<<"$(rule test)" && ok "make test は順番待ちの後に、差に関係するものだけを回す本体を呼ぶ" || ng "make test の入口が違う"
g=$(rule test-scoped-guarded)
grep -q 'with_tree_guard' <<<"$g" && grep -q 'scripts/test_scoped.sh' <<<"$g" && ok "test-scoped-guarded は指紋の比べの中で test_scoped.sh を呼ぶ (選ぶのは待ちの後)" || ng "test-scoped-guarded の本体が違う"
grep -q 'serial_run) \$(MAKE) --no-print-directory test-guarded' <<<"$(rule test-full)" && ok "test-full は全部の本体 (test-guarded) を呼ぶ" || ng "test-full の入口が違う"

echo
if [ "$fail" -gt 0 ]; then echo "✗ test_scoped のテスト: ${fail} 件失敗 (${pass} 件成功)"; exit 1; fi
echo "test_scoped のテスト: すべて成功 (${pass} 件)"
