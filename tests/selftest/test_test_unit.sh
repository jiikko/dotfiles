#!/usr/bin/env bash
# 渡したファイルに対応するテストだけを回す本体 (scripts/test_unit.sh) が、選んだものを全部回し、
# 結果の無いテストを緑にせず、緑だったファイルだけを中身つきで記録することを確かめる。
#
# 手段: test_unit.sh と記録の道具を一時の repo に写し、選び方の道具と make を偽物にして、呼ばれ方と記録を見る。本物のテストは回さない。
set -uo pipefail
unset CDPATH
export TEST_FAIL_LEDGER=

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
cd "$ROOT_DIR" || exit 1
W="$(cd "$(mktemp -d)" && pwd -P)" || exit 1
trap 'rm -rf "$W"' EXIT

pass=0
fail=0
ok() { printf '✓ %s\n' "$1"; pass=$((pass + 1)); }
ng() { printf '✗ %s\n' "$1"; fail=$((fail + 1)); }
# has <説明> <ERE> <ファイル>
has() { if grep -qE -- "$2" "$3"; then ok "$1"; else ng "$1 (無い: $2)"; sed 's/^/    | /' "$3" | tail -15; fi; }
hasnt() { if grep -qE -- "$2" "$3"; then ng "$1 (在る: $2)"; else ok "$1"; fi; }

R="$W/repo"
mkdir -p "$R/scripts" "$R/bin/lib" "$R/tests/selftest" "$R/src/m1/p" "$R/src/m2"
cp "$ROOT_DIR/scripts/test_unit.sh" "$ROOT_DIR/scripts/verified_trees.sh" "$R/scripts/"
cp "$ROOT_DIR/bin/lib/git_location_env.sh" "$ROOT_DIR/bin/lib/origin_push.sh" "$R/bin/lib/"
# 偽の選び方の道具: --suggest は SUGGEST を、ほかは PLAN のファイルを出す。PLAN_RC があればその rc で落ちる。受けた引数は scope.args に残す
cat >"$R/scripts/test_scope.py" <<PY
import os, sys
open("$W/scope.args", "a").write(" ".join(sys.argv[1:]) + "\n")
if "--suggest" in sys.argv:
    print(os.environ.get("SUGGEST", ""))
    sys.exit(0)
if os.environ.get("PLAN_RC"):
    sys.exit(int(os.environ["PLAN_RC"]))
sys.stdout.write(open(os.environ["PLAN"]).read())
PY
: >"$R/tests/a.bats"
printf 'a\n' >"$R/a.sh"
printf 'b\n' >"$R/b.sh"
printf 'n\n' >"$R/none.sh"
printf 'package p\n' >"$R/src/m1/p/x.go"
(
  cd "$R" || exit 1
  export GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1
  git init -q . && git add -A && git -c user.name=t -c user.email=t@example.com commit -q -m base
) || { echo "✗ 一時の repo を作れない"; exit 1; }
UNITS="$R/.git/verified-units"

# 偽の make: 呼ばれ方を記録し、test-listed・test-dir・test-bats は報告先へ書く。
#   FAKE_DROP=<名前> その 1 本を報告しない / FAKE_SKIP=<名前> その 1 本は rc 77 / FAKE_FAIL=<target> その target は rc=1 / FAKE_EDIT=<ファイル> 走っている間に書き換える
cat >"$W/fakemake" <<EOF
#!/bin/sh
echo "\$*" >> "$W/calls"
echo "makeflags=[\${MAKEFLAGS:-}] ran_out=\${TEST_RAN_OUT:-none}" >> "$W/calls"
[ -z "\${FAKE_EDIT:-}" ] || echo edited >> "\$FAKE_EDIT"
report() { [ "\$1" = "\${FAKE_DROP:-}" ] && return; if [ "\$1" = "\${FAKE_SKIP:-}" ]; then echo "77 \$1"; else echo "0 \$1"; fi >> "\$TEST_RAN_OUT"; }
for a in "\$@"; do
  case "\$a" in
    TEST_LIST=*) while IFS= read -r t; do report "\$t"; done < "\${a#TEST_LIST=}" ;;
    DIR=*) for t in \${a#DIR=}; do report "\$t"; done ;;
    test-bats) report tests/a.bats ;;
  esac
  [ "\$a" != "\${FAKE_FAIL:-}" ] || exit 1
done
exit 0
EOF
mkdir -p "$W/fakebin"
# go は在るかだけを見られる (module の lint と test は make が回す)
printf '#!/bin/sh\nexit 0\n' >"$W/fakebin/go"
chmod +x "$W/fakemake" "$W/fakebin/go"

plan() { printf '%s\n' "$@" | tr '|' '\t' >"$W/plan"; }
# run <名前> [VAR=値...] -- <test_unit.sh の引数...>: rc を RC に、出力を $W/<名前>.log に置く
run() {
  local n=$1 e=()
  shift
  while [ "$1" != "--" ]; do e+=("$1"); shift; done
  shift
  : >"$W/calls"
  : >"$W/scope.args"
  RC=0
  env GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1 MAKE="$W/fakemake" PLAN="$W/plan" PATH="$W/fakebin:$PATH" ${e[@]+"${e[@]}"} \
    "$R/scripts/test_unit.sh" "$@" >"$W/$n.log" 2>&1 || RC=$?
}
rc_is() { if [ "$RC" -eq "$2" ]; then ok "$1 (rc=$RC)"; else ng "$1: rc=$RC (期待 $2)"; sed 's/^/    | /' "$W/$3.log" | tail -15; fi; }
recorded() { [ -f "$UNITS" ] && awk -F'\t' -v p="$1" '$3 == p { f = 1 } END { exit !f }' "$UNITS"; }
reset_units() { rm -f "$UNITS"; }

FULL=(
  'always|test-lint|毎回回す' 'always|test-syntax|毎回回す'
  'test|tests/x.sh|a.sh を直に名指すテスト' 'selftest|tests/selftest/s.sh|a.sh を直に名指すテスト' 'target|test-bats|tests/a.bats'
  'module|m1|src/m1/p/x.go: module 全体の lint と test'
  'notest|none.sh|対応するテストが 0 本 (lint だけ)' 'ci|テスト 12 本|bin/ を数え上げるテスト' 'ci|Go の module 2 個|利用側など (lint と test): glogx doctor'
  'for|a.sh|tests/x.sh tests/selftest/s.sh' 'for|b.sh|tests/x.sh' 'for|none.sh|' 'for|src/m1/p/x.go|go:m1'
)
ALL=(a.sh b.sh none.sh src/m1/p/x.go)

echo "[PATHS が無い・選べない]"
run empty SUGGEST='make test-unit PATHS="a.sh"' --
rc_is "PATHS が空なら rc=64" 64 empty
has "使い方を出す" 'PATHS が空' "$W/empty.log"
has "差から組んだコマンドを出す" 'make test-unit PATHS="a\.sh"' "$W/empty.log"
[ ! -s "$W/calls" ] && ok "PATHS が空なら何も回さない" || ng "PATHS が空で make を呼んだ"
plan "${FULL[@]}"
run bad PLAN_RC=64 -- nosuch.sh
rc_is "パスの誤りは rc=64" 64 bad
[ ! -s "$W/calls" ] && ok "パスの誤りでは何も回さない" || ng "パスの誤りで make を呼んだ"
run broken PLAN_RC=1 -- a.sh
rc_is "選び方の道具が落ちたら rc=1" 1 broken
[ ! -s "$W/calls" ] && ok "選べなければ何も回さない" || ng "選べないのに make を呼んだ"
run help -- --help
rc_is "--help は rc=0" 0 help
has "--help は結果の読み方と rc を出す" '^rc: 0 = ' "$W/help.log"

echo "[選んだものを全部回す]"
reset_units
run full MAKEFLAGS='k -- PATHS=a.sh\ b.sh DRY_RUN=0' -- "${ALL[@]}"
rc_is "全部緑なら rc=0" 0 full
has "選び方の道具に --unit とパスを渡す" '^--unit --tsv --paths a\.sh b\.sh none\.sh src/m1/p/x\.go$' "$W/scope.args"
has "毎回の target" '^test-lint$' "$W/calls"
has "毎回の target (2)" '^test-syntax$' "$W/calls"
has "テストは一覧で渡す" '^test-listed TEST_LIST=' "$W/calls"
has "自己テストは test-dir で回す" '^test-dir DIR=tests/selftest/s\.sh ?$' "$W/calls"
has "target を回す" '^test-bats$' "$W/calls"
has "module 全体の lint" '^-C src/m1 lint$' "$W/calls"
has "module 全体の test" '^-C src/m1 test$' "$W/calls"
hasnt "全部を回す入口は呼ばない" '^(test|test-full|test-self|test-all)$' "$W/calls"
hasnt "外の make のフラグを中の make に渡さない" 'makeflags=\[.+\]' "$W/calls"
has "CI に任せたものを出す" 'ci +テスト 12 本' "$W/full.log"
has "利用側の module の名前を出す" 'glogx doctor' "$W/full.log"
has "テストの無いファイルを出す" 'notest +none\.sh' "$W/full.log"
for p in "${ALL[@]}"; do
  if recorded "$p"; then ok "緑なら記録する: $p"; else ng "記録が無い: $p"; fi
done
want=$(cd "$R" && git hash-object a.sh)
if grep -q "^$want	100644	a.sh	" "$UNITS"; then ok "記録は中身 (blob) とモードとパス"; else ng "記録の形が違う: $(cat "$UNITS")"; fi
[ ! -e "$R/.git/verified-trees" ] && ok "木の記録 (make test の記録) は書かない" || ng "verified-trees を書いた"

echo "[赤・結果の無いテスト]"
reset_units
run drop FAKE_DROP=tests/x.sh -- "${ALL[@]}"
rc_is "結果の無いテストがあれば rc=1" 1 drop
has "結果の無いテストの名前を出す" '^  tests/x\.sh$' "$W/drop.log"
[ ! -e "$UNITS" ] && ok "赤なら記録しない" || ng "赤なのに記録した"
run dropself FAKE_DROP=tests/selftest/s.sh -- "${ALL[@]}"
rc_is "結果の無い自己テストがあれば rc=1" 1 dropself
run dropbats FAKE_DROP=tests/a.bats -- "${ALL[@]}"
rc_is "結果の無い bats があれば rc=1" 1 dropbats
run red FAKE_FAIL=test-lint -- "${ALL[@]}"
rc_is "target が落ちたら rc=1" 1 red
has "1 本目の失敗で止めない" '^-C src/m1 test$' "$W/calls"
has "失敗した名前を出す" '失敗: test-lint' "$W/red.log"
run gored FAKE_FAIL=test -- "${ALL[@]}"
rc_is "module の test が落ちたら rc=1" 1 gored
run lintred FAKE_FAIL=lint -- "${ALL[@]}"
rc_is "module の lint が落ちたら rc=1" 1 lintred
has "lint が落ちても test を回す" '^-C src/m1 test$' "$W/calls"
[ ! -e "$UNITS" ] && ok "どの赤でも記録しない" || ng "赤なのに記録した"

echo "[記録しないファイル]"
reset_units
run skip FAKE_SKIP=tests/x.sh -- "${ALL[@]}"
rc_is "skip は赤にしない" 0 skip
if recorded b.sh; then ng "選んだテストが全部 skip したファイルを記録した"; else ok "選んだテストが全部 skip したファイルは記録しない"; fi
has "記録しないファイルを知らせる" 'b\.sh: 選んだテストが全部 skip' "$W/skip.log"
if recorded a.sh && recorded none.sh && recorded src/m1/p/x.go; then ok "1 本でも走ったファイル・テストの無いファイル・Go は記録する"; else ng "記録が足りない: $(cat "$UNITS" 2>/dev/null)"; fi
reset_units
run edit FAKE_EDIT="$R/b.sh" -- "${ALL[@]}"
rc_is "走っている間に編集しても検査の rc は変えない" 0 edit
if recorded b.sh; then ng "走っている間に変わったファイルを記録した"; else ok "走っている間に変わったファイルは記録しない"; fi
if recorded a.sh; then ok "変わっていないファイルは記録する"; else ng "変わっていないファイルの記録が無い"; fi
reset_units
run dry -- --dry-run "${ALL[@]}"
rc_is "--dry-run は rc=0" 0 dry
[ ! -s "$W/calls" ] && [ ! -e "$UNITS" ] && ok "--dry-run は何も回さず、記録しない" || ng "--dry-run が make を呼んだか記録した"
has "--dry-run でも選んだものを出す" 'test +tests/x\.sh' "$W/dry.log"

echo "[make のフラグと変数の上書き]"
for flags in n ' -t' 'kq -- PATHS=a.sh' ' --dry-run' ' --just'; do
  reset_units
  run norun MAKEFLAGS="$flags" -- "${ALL[@]}"
  rc_is "レシピを走らせない make のフラグ [$flags] は rc=0" 0 norun
  if [ ! -s "$W/calls" ] && [ ! -e "$UNITS" ]; then ok "[$flags] は何も回さず、記録しない"; else ng "[$flags] で make を呼んだか記録した"; fi
  has "[$flags] でも選んだものを出す" 'test +tests/x\.sh' "$W/norun.log"
done
for flags in 'PATHS=a.sh\ b.sh GOFLAGS=-run=X' 'i' ' -e -- PATHS=a.sh' 'TEST_LIST=/x PATHS=a.sh'; do
  reset_units
  run over MAKEFLAGS="$flags" -- "${ALL[@]}"
  rc_is "範囲を絞りうる上書き [$flags] でも検査は回す" 0 over
  has "[$flags] でも検査は回す" '^test-lint$' "$W/calls"
  [ ! -e "$UNITS" ] && ok "[$flags] の緑は記録しない" || ng "[$flags] の緑を記録した"
  has "[$flags] は記録しないと知らせる" '範囲を絞りうるので、記録しない' "$W/over.log"
done

# 本物の Makefile の recipe: $(MAKE) を含む行は make -n でも走るので、止めるのは test_unit.sh の側
# 止まらなくなった退行では本物の検査が走り出すので、時間の上限を付ける
# shellcheck source=bin/lib/runtimeout.sh
. "$ROOT_DIR/bin/lib/runtimeout.sh"
runtimeout_resolve "$ROOT_DIR"
RC=0
env -u MAKEFLAGS -u MFLAGS -u MAKELEVEL -u TEST_RAN_OUT "$RUNTIMEOUT" 60 make -n -C "$ROOT_DIR" test-unit PATHS=scripts/test_unit.sh >"$W/realn.log" 2>&1 || RC=$?
rc_is "本物の make -n test-unit は rc=0" 0 realn
has "本物の make -n test-unit は何も回さないと知らせる" 'dry-run: 何も実行していない' "$W/realn.log"
hasnt "本物の make -n test-unit は記録しない" '記録した' "$W/realn.log"

echo "[鍵: 綴りを揃えたパス・消したファイル・submodule の参照]"
reset_units
run spell -- ./a.sh b.sh none.sh src/m1/p/x.go
rc_is "./ つきで渡しても rc=0" 0 spell
if recorded a.sh && ! recorded ./a.sh; then ok "記録のパスは、選び方の道具が揃えたもの"; else ng "記録のパスが渡した綴りのまま: $(cut -f3 "$UNITS" 2>/dev/null | tr '\n' ' ')"; fi
reset_units
old=$(git -C "$R" rev-parse HEAD:b.sh)
rm "$R/b.sh"
run del -- "${ALL[@]}"
rc_is "消したファイルを渡しても rc=0" 0 del
if grep -q "^deleted:$old	000000	b.sh	" "$UNITS"; then ok "消したファイルの鍵は、消す前の中身を含む"; else ng "消したファイルの鍵: $(grep '	b.sh	' "$UNITS")"; fi
git -C "$R" show HEAD:b.sh >"$R/b.sh"
reset_units
git init -q "$W/subsrc" && git -C "$W/subsrc" -c user.name=t -c user.email=t@example.com commit -q --allow-empty -m s
subsha=$(git -C "$W/subsrc" rev-parse HEAD)
if (cd "$R" && GIT_CONFIG_GLOBAL=/dev/null git -c protocol.file.allow=always submodule add -q "$W/subsrc" sub) >/dev/null 2>&1; then
  plan 'always|test-lint|毎回回す' 'notest|sub|対応するテストが 0 本 (lint だけ)' 'for|sub|'
  run gitlink -- sub
  rc_is "submodule の参照を渡しても rc=0" 0 gitlink
  if grep -q "^$subsha	160000	sub	" "$UNITS"; then ok "submodule の参照の鍵は、指す commit と mode 160000"; else ng "submodule の鍵: $(cat "$UNITS" 2>/dev/null)"; fi
  git -C "$R/sub" -c user.name=t -c user.email=t@example.com commit -q --allow-empty -m s2
  moved=$(git -C "$R/sub" rev-parse HEAD)
  got=$(cd "$R" && scripts/verified_trees.sh unit-keys sub 2>&1) || true
  if [ "$got" = "$moved	160000	sub" ]; then ok "submodule の鍵は、index でなく取り出している commit"; else ng "submodule の中で進めた commit が鍵に出ない: $got"; fi
else
  ng "一時の repo に submodule を足せない"
fi

echo ""
if [ "$fail" -ne 0 ]; then
  printf '✗ test_unit のテスト: %d 件失敗 (成功 %d)\n' "$fail" "$pass"
  exit 1
fi
printf '=== test_unit のテスト: %d 件すべて成功 ===\n' "$pass"
