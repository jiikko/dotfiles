#!/usr/bin/env bash
# 一覧のテストだけを回す入口 (make test-listed) と、runner が出す「結果を出したテスト」の報告 (TEST_RAN_OUT) を確かめる。
# 選んだテストが走らなかったのに緑になる形 (一覧に無いテストを回す・報告が欠ける・環境変数の一覧で狭まる) を止める。
#
# 手段: 本物の Makefile の runner に、一時 dir の偽のテストの一覧を渡す。本物のテストは回さない。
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

# ---------------------------------------------------------------- runner: make test-listed
P="$W/arm_p"; S="$W/arm_s"; SELF="$W/arm_self"
mkdir -p "$P" "$S" "$SELF"
mk() { printf '#!/bin/sh\n%s\n' "$2" >"$1"; chmod +x "$1"; }
mk "$P/test_ok.sh" "echo \"env=\${TEST_RAN_OUT:-none}\" > $W/child_env"
mk "$P/test_skip.sh" 'exit 77'
mk "$P/test_fail.sh" 'exit 1'
mk "$P/test_unlisted.sh" "echo ran > $W/unlisted_p"
mk "$P/not_a_test.sh" "echo ran > $W/not_a_test"
mk "$S/test_s.sh" "echo ran > $W/serial_ran"
mk "$S/test_s_unlisted.sh" "echo ran > $W/unlisted_s"
mk "$SELF/test_self.sh" "echo ran > $W/self_ran"

LIST="$W/list"
printf '%s\n' "$P/test_ok.sh" "$P/test_skip.sh" "$P/test_fail.sh" "$P/not_a_test.sh" "$P/test_gone.sh" "$S/test_s.sh" "$SELF/test_self.sh" >"$LIST"
RAN="$W/ran"; : >"$RAN"
rc=0
TEST_RAN_OUT="$RAN" make test-listed TEST_LIST="$LIST" SERIAL_TEST_DIRS="$S" SELF_TEST_DIRS="$SELF" >"$W/out" 2>&1 || rc=$?
[ "$rc" -ne 0 ] && ok "test-listed: 落ちるテストがあれば失敗を返す" || ng "test-listed: 落ちるテストがあるのに rc=0"
has "並列腕: 緑のテストを rc つきで報告する" "^0 $P/test_ok.sh\$" "$RAN"
has "並列腕: skip のテストを rc=77 で報告する" "^77 $P/test_skip.sh\$" "$RAN"
has "並列腕: 落ちたテストも報告する (走った証拠は成否と別)" "^1 $P/test_fail.sh\$" "$RAN"
has "直列腕: 一覧のテストを報告する" "^0 $S/test_s.sh\$" "$RAN"
[ -f "$W/serial_ran" ] && ok "直列腕: 並列腕が落ちても走る" || ng "直列腕が走っていない"
hasnt "発見の規約に合わない名前は報告に出ない" 'not_a_test' "$RAN"
hasnt "無いファイルは報告に出ない" 'test_gone' "$RAN"
[ ! -e "$W/unlisted_p" ] && [ ! -e "$W/unlisted_s" ] && ok "一覧に無いテストは走らない" || ng "一覧に無いテストが走った"
[ ! -e "$W/not_a_test" ] && ok "発見の規約に合わない名前は走らない" || ng "test_ で始まらないファイルが走った"
[ ! -e "$W/self_ran" ] && ok "自己テストの dir は一覧にあっても回さない" || ng "自己テストの dir のテストが走った"
has "テストへは報告先を渡さない" '^env=none$' "$W/child_env"
[ "$(grep -c . "$RAN")" -eq 4 ] && ok "報告は走った 4 本だけ" || ng "報告が $(grep -c . "$RAN") 行 (期待 4)"

# 報告先が無いとき (全部を回す run) は何も足さず、今までどおり動く
rc=0
printf '%s\n' "$P/test_ok.sh" >"$W/list1"
make test-listed TEST_LIST="$W/list1" SERIAL_TEST_DIRS="$S" SELF_TEST_DIRS="$SELF" >"$W/out" 2>&1 || rc=$?
[ "$rc" -eq 0 ] && ok "報告先が無くても緑のテストは緑" || { ng "報告先なしで rc=$rc"; tail -5 "$W/out"; }
has "腕に当たるテストが無ければ、その腕は何も回さず緑" '直列腕で回すテストは無い' "$W/out"

# 一覧は命令行でだけ渡せる。環境変数の値は読まない
rc=0; : >"$RAN"
TEST_LIST="$LIST" TEST_RAN_OUT="$RAN" make test-listed >"$W/out" 2>&1 || rc=$?
[ "$rc" -ne 0 ] && [ ! -s "$RAN" ] && ok "環境変数の TEST_LIST は受けない (何も回さず失敗)" || ng "環境変数の TEST_LIST で回った (rc=$rc)"
rc=0
: >"$W/empty"
make test-listed TEST_LIST="$W/empty" >"$W/out" 2>&1 || rc=$?
[ "$rc" -ne 0 ] && ok "空の一覧は失敗 (0 本を緑にしない)" || ng "空の一覧で rc=0"

# 全部を回す target は一覧を読まない (漏れた値で狭まらない)
for t in test-discovered-parallel test-discovered-serial test-bats; do
  make -n "$t" TEST_LIST="$W/SENTINEL_LIST" >"$W/out" 2>&1
  if grep -q SENTINEL_LIST "$W/out"; then ng "$t が TEST_LIST を読む"; else ok "$t は TEST_LIST を読まない"; fi
done

# bats: 走らせた .bats を報告する (偽の bats。本物の .bats の本数と突き合わせる)
mkdir -p "$W/bin"
printf '#!/bin/sh\ncase "$1" in *codex*) exit 3 ;; esac\nexit 0\n' >"$W/bin/bats"; chmod +x "$W/bin/bats"
n_bats=$(find tests -type f -name '*.bats' ! -name '*helper*' | grep -c .)
: >"$RAN"; rc=0
PATH="$W/bin:$PATH" TEST_RAN_OUT="$RAN" make test-bats >"$W/out" 2>&1 || rc=$?
if [ "$n_bats" -gt 0 ] && [ "$(grep -c . "$RAN")" -eq "$n_bats" ]; then ok "test-bats: .bats ${n_bats} 本を全部報告する"; else ng "test-bats の報告 $(grep -c . "$RAN") 行 (.bats は ${n_bats} 本)"; fi
if grep -q codex <<<"$(find tests -name '*.bats')"; then
  [ "$rc" -ne 0 ] && grep -qE '^3 tests/.*codex.*\.bats$' "$RAN" && ok "test-bats: 落ちた .bats は失敗を返し、rc つきで報告する" || ng "test-bats: 落ちた .bats の扱い (rc=$rc)"
fi

echo
if [ "$fail" -gt 0 ]; then echo "✗ test_listed のテスト: ${fail} 件失敗 (${pass} 件成功)"; exit 1; fi
echo "test_listed のテスト: すべて成功 (${pass} 件)"
