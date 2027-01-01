#!/usr/bin/env bash
# scripts/ci_scope_miss.py (CI の赤のうち、手元の make test が選ばなかったものを知らせる) の判定を、使い捨ての repo と偽の gh で固定する。
# 選び方は本物の scripts/test_scope.py を通す。
# test-scope: reads scripts/lib/test_result_line.py
set -uo pipefail
unset CDPATH

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)" || exit 1
TOOL="$ROOT_DIR/scripts/ci_scope_miss.py"
# shellcheck source=tests/lib/cleanup_on_exit.sh
. "$ROOT_DIR/tests/lib/cleanup_on_exit.sh"
WORK="$(mktemp -d "${TMPDIR:-/tmp}/ci-scope-miss-test.XXXXXX")" || { echo "✗ 一時 dir を作れない"; exit 1; }
tt_cleanup_on_exit "$WORK"
export GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1
export GIT_AUTHOR_NAME=t GIT_AUTHOR_EMAIL=t@example.invalid GIT_COMMITTER_NAME=t GIT_COMMITTER_EMAIL=t@example.invalid
fails=0
out="" rc=0
ok() { printf '  ✓ %s\n' "$1"; }
ng() { printf '  ✗ %s\n' "$1"; printf '%s\n' "$out" | sed 's/^/      /'; fails=$((fails + 1)); }

# ---------- 使い捨ての repo: old → green (bin/b) → a (bin/a と src/m1) → b (文書だけ) → c (.github) → mk (Makefile) → late (test_a が bin/a を読まなくなる) → isa (bin/b) → isb (issues/ だけ)。side は old から分かれる ----------
F="$WORK/repo"
mkdir -p "$F"/{bin,docs,src/m1,src/m2,.github/workflows,tests/bin,tests/selftest,tests/issues}
for x in a b; do
  : > "$F/bin/$x"
  # shellcheck disable=SC2016 # fixture の中の変数
  printf '#!/bin/sh\n"$ROOT/bin/%s" x\n' "$x" > "$F/tests/bin/test_$x.sh"
done
printf '#!/bin/sh\n:\n' > "$F/tests/selftest/test_s.sh"
printf '#!/bin/sh\n:\n' > "$F/tests/issues/test_i.sh"
printf '%s:\n\ttrue\n' test-bats test-discovered-rest test-discovered-rest-parallel test-discovered-serial > "$F/Makefile"
: > "$F/docs/d.md"
for m in m1 m2; do
  printf 'module %s\n' "$m" > "$F/src/$m/go.mod"
  : > "$F/src/$m/main.go"
  printf 'on:\n  push:\n    paths:\n      - src/%s/**\n' "$m" > "$F/.github/workflows/src_$m.yml"
done
printf "on:\n  push:\n    paths-ignore:\n      - 'issues/**'\n" > "$F/.github/workflows/tests.yml"
for w in unused dupscan-gate; do
  printf 'on:\n  push:\n    paths:\n      - src/**\n' > "$F/.github/workflows/$w.yml"
done
g() { git -C "$F" "$@"; }
save() { g add -A && g commit -qm "$1" && g rev-parse HEAD; }
g init -q -b master || exit 1
OLD=$(save old) || exit 1
echo 1 > "$F/bin/b"
GREEN=$(save green) || exit 1
echo 1 > "$F/bin/a"
echo 1 > "$F/src/m1/main.go"
A=$(save a) || exit 1
echo 1 > "$F/docs/d.md"
B=$(save b) || exit 1
echo '# x' >> "$F/.github/workflows/src_m1.yml"
C=$(save c) || exit 1
echo '# x' >> "$F/Makefile"
MK=$(save mk) || exit 1
printf '#!/bin/sh\n:\n' > "$F/tests/bin/test_a.sh"
LATE=$(save late) || exit 1
echo 2 > "$F/bin/b"
save isa > /dev/null || exit 1
mkdir -p "$F/issues" && : > "$F/issues/1.md"
ISB=$(save isb) || exit 1
g checkout -q -b side "$OLD" || exit 1
echo 1 > "$F/docs/side.md"
SIDE=$(save side) || exit 1
g checkout -q master || exit 1

# ---------- 偽の gh: $GHD のファイルを返す。無ければ失敗する ----------
export GHD=""
n=0
cat > "$WORK/fake-gh" <<'GH'
#!/usr/bin/env bash
printf '%s\n' "$*" >> "$GHD/calls"
case "$1 $2" in
  "run list")
    case "$3" in --commit) cat "$GHD/list" ;; --workflow) cat "$GHD/green" ;; *) exit 9 ;; esac ;;
  "run view")
    case "$4" in --json) cat "$GHD/$3.jobs" ;; --log-failed) cat "$GHD/$3.log" ;; *) exit 9 ;; esac ;;
  "api "*) cat "$GHD/${2##*/}.run" ;;
  *) exit 9 ;;
esac
GH
chmod +x "$WORK/fake-gh"

green() { # green <sha>...: 緑だった run の commit (新しい順)
  local s sep="" j="["
  for s in "$@"; do j="$j$sep{\"headSha\":\"$s\"}"; sep=,; done
  printf '%s]\n' "$j" > "$GHD/green"
}
fresh() { n=$((n + 1)); GHD="$WORK/gh$n"; mkdir -p "$GHD"; green "$GREEN"; }
run() { # run <id> <workflow のファイル名> <sha> [<status>] [<dir>]
  printf '{"id":%s,"name":"W%s","path":"%s/%s","workflow_id":7,"head_branch":"master","head_sha":"%s","created_at":"2026-01-02T00:00:00Z","status":"%s","conclusion":"failure"}\n' \
    "$1" "$1" "${5:-.github/workflows}" "$2" "$3" "${4:-completed}" > "$GHD/$1.run"
}
jobs_of() { # jobs_of <id> <名前>:<結論>:<手順の結論をカンマ区切りで。空なら手順なし>...
  local id=$1 j="" sep="" spec name concl steps st s2 js
  shift
  for spec in "$@"; do
    IFS=: read -r name concl steps <<<"$spec"
    js="" s2=""
    for st in ${steps//,/ }; do js="$js$s2{\"name\":\"s\",\"conclusion\":\"$st\"}"; s2=,; done
    j="$j$sep{\"name\":\"$name\",\"conclusion\":\"$concl\",\"steps\":[$js]}"; sep=,
  done
  printf '{"jobs":[%s]}\n' "$j" > "$GHD/$id.jobs"
}
log() { # log <id> <job> <行>...: CI のログの形 (job・手順・時刻つきの行) で足す
  local id=$1 job=$2 l
  shift 2
  for l in "$@"; do printf '%s\tstep\t2026-01-02T00:00:01.0000000Z %s\n' "$job" "$l" >> "$GHD/$id.log"; done
}
tests_run() { # tests_run <id> <sha> <落ちたテスト>...
  local id=$1 sha=$2 t
  shift 2
  run "$id" tests.yml "$sha"
  jobs_of "$id" "rest:failure:success,failure"
  log "$id" rest "✗ 失敗したテスト:"
  for t in "$@"; do log "$id" rest "  $t"; done
  log "$id" rest "make: *** [x] Error 1"
}
tool() {
  rc=0
  out=$(cd "$F" && CI_SCOPE_MISS_GH="$WORK/fake-gh" "$TOOL" "$@" 2>&1) || rc=$?
}
want_rc() { if [ "$rc" -eq "$2" ]; then ok "$1 (rc=$2)"; else ng "$1: rc=$rc (期待 $2)"; fi; }
line() { # line <説明> <区分> <名前> [<補足に含む語>]
  if awk -v s="$2" -v n="$3" -v w="${4:-}" 'index($0, s "  ") == 1 && index($0, "  " n) && (w == "" || index($0, w)) { f = 1 } END { exit !f }' <<<"$out"; then
    ok "$1"
  else
    ng "$1: 「$2 $3 ${4:-}」の行が無い"
  fi
}
noline() { if grep -qF -- "$2" <<<"$out"; then ng "$1: 「$2」が在る"; else ok "$1"; fi; }

echo "選び方と突き合わせる"
fresh; tests_run 1 "$A" tests/bin/test_a.sh; tool --run 1
line "範囲のどの commit も選ぶテストは選択済み (選び方は赤い commit の木で引く)" 選択済み tests/bin/test_a.sh "${A:0:9} ← bin/a"
want_rc "選択済みだけ" 0
fresh; tests_run 1 "$B" tests/bin/test_a.sh; tool --run 1
line "範囲の一部の commit だけが選ぶテストは混在" 混在 tests/bin/test_a.sh "選ばない commit: ${B:0:9}"
want_rc "混在は漏れなしに数えない" 1
fresh; green "$LATE"; tests_run 1 "$ISB" tests/bin/test_b.sh; tool --run 1
line "差だけでは起動しない commit は、選ばない側に数えない" 選択済み tests/bin/test_b.sh "起動しない commit が 1 個"
want_rc "起動しない commit が挟まるだけ" 0
fresh; green "$C"; tests_run 1 "$MK" tests/bin/test_b.sh; tool --run 1
line "全部に切り替わる差は選ぶ側に数える" 選択済み tests/bin/test_b.sh "${MK:0:9} ← "
fresh; tests_run 1 "$MK" tests/bin/test_b.sh; tool --run 1
line "全部に切り替わる commit が範囲に 1 つあっても、漏れを選択済みにしない" 混在 tests/bin/test_b.sh "4 個のうち 1 個が選ぶ"
fresh; tests_run 1 "$B" tests/bin/test_a.sh tests/bin/test_b.sh; tool --run 1
line "緑だった commit の差だけが選ぶテストは漏れ候補 (起点は範囲に入れない)" 漏れ候補 tests/bin/test_b.sh "${GREEN:0:9}..${B:0:9} の 2 個"
line "同じ run のほかのテストも判定する" 混在 tests/bin/test_a.sh
want_rc "漏れ候補がある" 3
if grep -q -- '--branch master --status success --created <=2026-01-02T00:00:00Z' "$GHD/calls"; then ok "起点は、赤い run より前の緑から探す"; else ng "緑の run の引き方が違う"; fi
fresh; green "$C" "$SIDE" "$OLD"; tests_run 1 "$B" tests/bin/test_b.sh; tool --run 1
line "祖先でない緑を起点にしない" 混在 tests/bin/test_b.sh "${OLD:0:9}..${B:0:9}"
fresh; green "$SIDE"; tests_run 1 "$B" tests/bin/test_a.sh; tool --run 1
line "緑だった祖先が無ければ不明" 不明 tests/bin/test_a.sh
want_rc "不明は漏れなしに数えない" 1
fresh; green "$B"; tests_run 1 "$C" tests/selftest/test_s.sh; tool --run 1
line "自己テストは make test-self を案内する差なら選択済み" 選択済み tests/selftest/test_s.sh "${C:0:9}"
fresh; tests_run 1 "$B" tests/selftest/test_s.sh; tool --run 1
line "自己テストは案内しない差なら漏れ候補" 漏れ候補 tests/selftest/test_s.sh

echo "落ちた検査の読み方"
fresh; run 1 src_m1.yml "$B"; jobs_of 1 "m1 / lint:failure:failure"; tool --run 1
line "src_<m>.yml の lint と test は module" 選択済み m1 "落ちた手順: s"
fresh; run 1 src_m2.yml "$B"; jobs_of 1 "m2 / test:failure:failure"; tool --run 1
line "変えていない module は漏れ候補" 漏れ候補 m2
fresh; run 1 src_m1.yml "$A"; jobs_of 1 "e2e:failure:failure"; tool --run 1
line "src_<m>.yml のほかの job は不明" 不明 e2e
fresh; run 1 karabiner.yml "$B"; jobs_of 1 "k:failure:failure"; tool --run 1
line "karabiner は毎回回す" 選択済み test-karabiner 毎回回す
fresh; run 1 dependabot-updates "$B" completed dynamic/dependabot; jobs_of 1 "Dependabot:failure:failure"; tool --run 1
line "GitHub が起こす workflow は対象外" 対象外 dependabot-updates
fresh; run 1 unused.yml "$B"; jobs_of 1 "u:failure:failure"; tool --run 1
line "unused は target" 選択済み test-unused-excluding-tests
fresh; run 1 lint.yml "$B"; jobs_of 1 "l:failure:failure"; tool --run 1
line "lint は毎回回す" 選択済み test-lint 毎回回す
fresh; run 1 bench.yml "$B"; jobs_of 1 "bench-x:failure:failure"; tool --run 1
line "Bench は対象外" 対象外 bench.yml
want_rc "対象外だけ" 0
fresh; run 1 bench.yml "$B"; jobs_of 1 "bench-x:cancelled:success,cancelled"; tool --run 1
want_rc "途中で取り消された Bench も対象外" 0
fresh; run 1 brandnew.yml "$B"; jobs_of 1 "n:failure:failure"; tool --run 1
line "知らない workflow は不明" 不明 n brandnew.yml
want_rc "知らない workflow" 1
fresh; run 1 issues.yml "$B"; jobs_of 1 "i:failure:failure"
# shellcheck disable=SC2016 # ログに出る手順の script の表示
log 1 i '  [ -z "$failed" ] || { echo "::error::落ちた検査:$failed"; exit 1; }' "##[error]落ちた検査: test_i"
tool --run 1
line "Issues は 1 行の一覧から読む" 漏れ候補 tests/issues/test_i.sh
# shellcheck disable=SC2016
noline "手順の script の表示は読まない" '$failed'
fresh; run 1 tests.yml "$B"; jobs_of 1 "rest:failure:failure"
log 1 rest "[FAIL] tests/bin/test_a.sh (3s)" "[skip] tests/selftest/test_s.sh (0s)" "✗ 失敗したテスト:" "   95 tests/issues/test_i.sh" "" "[skip] 丸ごと skip したテスト 1 件 (失敗ではない):" \
  "  tests/bin/test_a.sh" "  tests/selftest/test_s.sh" "make[2]: *** [test-discovered-rest-parallel] Error 1"
tool --run 1
line "並列の runner の結果の行から読む (一覧に skip の見出しが混ざっても落とさない)" 混在 tests/bin/test_a.sh
noline "skip したテストは落ちたテストに数えない" "tests/selftest/test_s.sh"
noline "所要の行は落ちたテストに数えない" "tests/issues/test_i.sh"
noline "名前を出した腕は不明にしない" "test-discovered-rest-parallel"
fresh; run 1 tests.yml "$B"; jobs_of 1 "rest:failure:failure"
log 1 rest "✗ 失敗したテスト:" "   95 tests/issues/test_i.sh" "" "  tests/bin/test_b.sh"
tool --run 1
line "直列の runner の一覧は、所要の行と空行が混ざっても続きを読む" 漏れ候補 tests/bin/test_b.sh
fresh; run 1 tests.yml "$B"; jobs_of 1 "rest:failure:failure"
log 1 rest "✗ 全腕合計: 失敗したテスト 2 件:" "  tests/bin/test_a.sh" "[skip] 全腕合計: 丸ごと skip したテスト 1 件 (失敗ではない):" "  tests/bin/test_b.sh"
tool --run 1
line "合計の件数より読めた名前が少なければ不明" 不明 tests/ "2 件のうち 1 件"
fresh; run 1 tests.yml "$A"; jobs_of 1 "rest:failure:failure"
log 1 rest "[FAIL] tests/bin/test_a.sh (3s)" "✗ 結果を報告しなかったテスト 1 件 (走ったかどうか自体が不明):" "  tests/bin/test_b.sh" \
  "✗ 失敗したテスト:" "  tests/bin/test_a.sh" "✗ 全腕合計: 失敗したテスト 2 件:" "  tests/bin/test_a.sh" "  tests/bin/test_b.sh (結果を報告しなかった)"
tool --run 1
line "結果を報告しなかったテストは不明" 不明 tests/ "報告しなかったテストが 1 件"
noline "報告しなかった分は、名前を読めない件数に入れない" "件しか名前を読めない"
want_rc "報告しなかったテストがある" 1
fresh; run 1 tests.yml "$A"; jobs_of 1 "rest:failure:failure"
log 1 rest "[FAIL] tests/bin/test_a.sh (3s)" "✗ 失敗したテスト:" "  tests/bin/test_a.sh" "make[2]: *** [test-discovered-rest-parallel] Error 1" \
  "✗ 使い捨て TMPDIR を作れない" "make[2]: *** [test-discovered-serial] Error 1" \
  "✗ 失敗したターゲット: test-discovered-rest-parallel test-discovered-serial" "make[1]: *** [test-discovered-rest] Error 1" \
  "✗ 失敗したターゲット: test-discovered-rest test-bats" "make: *** [test-runtime-rest] Error 1"
tool --run 1
line "名前を出さずに落ちた腕は不明" 不明 test-discovered-serial
noline "名前を出した腕と、腕を束ねる target は出さない" "test-discovered-rest"
noline "いちばん外の target は出さない" "test-runtime-rest"
line "失敗したターゲットの行の、名前の一覧を出さない target も判定する" 漏れ候補 test-bats
fresh; run 1 tests.yml "$A"; jobs_of 1 "rest:failure:failure"
log 1 rest "[FAIL] tests/bin/test_a.sh (3s)" "✗ 失敗したテスト:" "  tests/bin/test_a.sh" "make[2]: *** [test-discovered-rest-parallel] Error 1" "make[2]: *** [test-discovered-serial] Killed: 9"
tool --run 1
line "signal で死んだ腕は不明" 不明 test-discovered-serial "名前を出さずに"
fresh; run 1 tests.yml "$A"; jobs_of 1 "rest:failure:failure"
log 1 rest "[FAIL] tests/bin/test_a.sh (3s)" "✗ 失敗したテスト:" "  tests/bin/test_a.sh" "✗ 失敗したターゲット: test-discovered-serial"
tool --run 1
line "make の行が読めない腕は不明" 不明 test-discovered-serial "どう終わったか"
fresh; run 1 tests.yml "$A"; jobs_of 1 "rest2:failure:failure"
log 1 rest2 "[FAIL] tests/bin/test_a.sh (3s)" "no newline[FAIL] tests/bin/test_b.sh (0s)" "[並列] 対象 2 件 / 結果を報告 2 件 (並列度 1)"
tool --run 1
line "前の出力の続きに付いた結果の行も読む" 漏れ候補 tests/bin/test_b.sh
noline "結果の行の数が合う" "件しか結果を読めない"
fresh; run 1 tests.yml "$A"; jobs_of 1 "rest2:failure:failure"
log 1 rest2 "[FAIL] tests/bin/test_a.sh (3s)" "[並列] 対象 2 件 / 結果を報告 2 件 (並列度 1)"
tool --run 1
line "結果の行が、報告された数より少なければ不明" 不明 tests/ "2 件のうち 1 件しか結果を"
fresh; run 1 tests.yml "$A"; jobs_of 1 "rest:failure:failure"
log 1 rest "✗ 失敗したテスト:" "  tests/bin/test_a.sh" "  tests/bin/test_b.sh" "✗ 全腕合計: 失敗したテスト 1 件:" "  tests/bin/test_a.sh"
tool --run 1
line "直列の腕で、合計より多く名前を読めたら不明" 不明 tests/bin/test_b.sh "skip の一覧"
fresh; run 1 tests.yml "$A"; jobs_of 1 "self:failure:failure"
log 1 self "[FAIL] tests/bin/test_a.sh (3s)" "✗ 失敗したテスト:" "  tests/fake/test_x.sh" "✗ 失敗したターゲット: arm-a"
tool --run 1
noline "赤い commit の木に無いテスト (fixture の名前) は読まない" "tests/fake/test_x.sh"
noline "Makefile に無い target (fixture の名前) は読まない" "arm-a"
fresh; run 1 tests.yml "$B"; jobs_of 1 "bats:failure:failure"
log 1 bats "✗ 失敗した bats:" "  tests/x.bats"
tool --run 1
line "bats は target" 漏れ候補 test-bats

echo "本物の runner の出力を読む (Makefile の文言を変えて読めなくなったら、ここで分かる)"
runner_repo() { # runner_repo <dir> <テストの dir>... : 本物の Makefile と道具を指す、使い捨ての repo を作る
  local d="$1" x; shift
  for x in "$@"; do mkdir -p "$d/$x"; done
  for x in Makefile make scripts bin devtool; do [ ! -e "$ROOT_DIR/$x" ] || ln -s "$ROOT_DIR/$x" "$d/$x"; done
}
runner_make() { # runner_make <dir> <make の引数>... : わざと落とすテストを、外の make の記録に載せずに回す
  local d="$1"; shift
  (cd "$d" && env -u MAKEFLAGS -u MAKELEVEL -u MFLAGS TEST_FAIL_LEDGER='' TEST_FAILS_SUMMARY='' TEST_SKIPS_SUMMARY='' make "$@")
}
put() { printf '#!/bin/sh\n%s\n' "$2" > "$1"; chmod +x "$1"; }
R="$WORK/runner"
runner_repo "$R" tests/bin tests/issues
put "$R/tests/bin/test_a.sh" 'exit 1'
# shellcheck disable=SC2016 # テストの中の変数
put "$R/tests/bin/test_b.sh" 'kill -9 "$PPID"'
put "$R/tests/bin/test_c.sh" 'exit 0'
put "$R/tests/issues/test_i.sh" 'exit 1'
real_log() { # real_log <id> <runner の repo> <make の引数>... : 本物の Makefile の腕を回し、出力を CI のログの形にする
  local id="$1" d="$2" l; shift 2
  runner_make "$d" "$@" NPROC=1 > "$WORK/real" 2>&1
  while IFS= read -r l; do log "$id" rest "$l"; done < "$WORK/real"
}
fresh; run 1 tests.yml "$A"; jobs_of 1 "rest:failure:failure"; real_log 1 "$R" test-discovered-rest SERIAL_TEST_DIRS=tests/issues; tool --run 1
line "並列の腕で落ちたテスト" 選択済み tests/bin/test_a.sh
line "直列の腕で落ちたテスト" 漏れ候補 tests/issues/test_i.sh
line "結果を報告しなかったテスト" 不明 tests/ "報告しなかったテストが 2 件"
noline "件数が合う" "件しか名前を読めない"
noline "名前を出した腕は不明にしない" "test-discovered"
fresh; run 1 tests.yml "$A"; jobs_of 1 "rest:failure:failure"; real_log 1 "$R" test-discovered-rest SERIAL_TEST_DIRS=tests/none; tool --run 1
line "名前を出さずに止まった腕" 不明 test-discovered-serial
# テストの名前は、赤い commit の木に在るものにする (道具は、木に無い名前の結果を数えない)。
# 読み方の端の形 (行末に字が続く行・4 桁以上の秒・.sh でない名前・同じテストの 2 度目の結果) は固定していない。
# runner が出さない形で、読み方をその 4 つの形で変えても、本物のログ 56 本から読んだ結果は変わらなかった (2027-01-01)。runner がその形を出すようになったら固定する
R3="$WORK/runner-results"
runner_repo "$R3" tests/bin tests/issues
put "$R3/tests/bin/test_a.sh" 'exit 1'
put "$R3/tests/bin/test_b.sh" 'exit 0'
put "$R3/tests/issues/test_i.sh" 'exit 77'
fresh; run 1 tests.yml "$A"; jobs_of 1 "rest:failure:failure"; real_log 1 "$R3" test-discovered-rest-parallel; tool --run 1
line "結果の行から、落ちたテストを読む" 選択済み tests/bin/test_a.sh
noline "FAIL・ok・skip の結果の行を、報告された数に数える" "件しか結果を読めない"
noline "skip したテストを、落ちたテストに数えない" "tests/issues/test_i.sh"
# 対照: 上の「数に数える」は、runner の [並列] の行を読めなくなっても通る。同じ出力から ok の結果の行だけを抜き、数が合わないと言うことを見る
fresh; run 1 tests.yml "$A"; jobs_of 1 "rest:failure:failure"
grep -vF 'tests/bin/test_b.sh (' "$WORK/real" | while IFS= read -r l; do log 1 rest "$l"; done
tool --run 1
line "結果の行が 1 つ欠けると、報告された数と合わないと言う" 不明 tests/ "3 件のうち 2 件しか結果を"

echo "読めない形を漏れなしに数えない"
fresh; tests_run 1 "$B" tests/bin/test_a.sh; jobs_of 1 "rest:failure:failure" "heavy:failure:failure"; log 1 heavy "boom"; tool --run 1
line "一方の job だけ名前を読めないときも不明を出す" 不明 heavy
line "読めた job はそのまま判定する" 混在 tests/bin/test_a.sh
want_rc "一方の job だけ読めない" 1
fresh; run 1 tests.yml "$B"; jobs_of 1 "rest:cancelled:"; tool --run 1
line "始まらなかった job は不明" 不明 rest 始まっていない
want_rc "始まらなかった job だけ" 1
fresh; run 1 tests.yml "$B"; jobs_of 1 "rest:cancelled:success,cancelled"; tool --run 1
line "途中で止まった job は不明" 不明 rest
want_rc "途中で止まった job" 1
fresh; run 1 tests.yml "$B" in_progress; tool --run 1
line "終わっていない run は不明" 不明 "判定できない" in_progress
fresh; tests_run 1 0123456789012345678901234567890123456789 tests/bin/test_a.sh; tool --run 1
line "手元に無い commit は不明" 不明 "判定できない" "git fetch"
fresh; tests_run 2 "$B" tests/bin/test_b.sh; tool --run 1 2
line "gh が失敗した run は不明" 不明 "判定できない" "rc=1"
line "ほかの run の判定は捨てない" 漏れ候補 tests/bin/test_b.sh
want_rc "漏れ候補は不明より先に知らせる" 3

echo "commit で引く"
fresh; tests_run 1 "$B" tests/bin/test_b.sh
printf '[{"databaseId":1,"status":"completed","conclusion":"failure"},{"databaseId":2,"status":"completed","conclusion":"cancelled"},{"databaseId":3,"status":"in_progress","conclusion":""},{"databaseId":4,"status":"completed","conclusion":"success"}]\n' > "$GHD/list"
tool "$B"
line "失敗した run を見る" 漏れ候補 tests/bin/test_b.sh
if grep -qF "run 4 本のうち緑でないもの 3 本 (失敗 1・取り消し 1・未完了 1)" <<<"$out"; then ok "run の数を出す"; else ng "run の数の行が違う"; fi
line "取り消された run も見る" 不明 "run 2"
line "終わっていない run も見る" 不明 "run 3"
fresh; run 1 tests.yml "$B"; jobs_of 1 "rest:cancelled:success,cancelled"
printf '[{"databaseId":1,"status":"completed","conclusion":"cancelled"}]\n' > "$GHD/list"; tool "$B"
want_rc "取り消された run だけの commit を漏れなしに数えない" 1
fresh; echo '[]' > "$GHD/list"; tool "$B"
want_rc "run が 1 本も無ければ失敗" 1

echo "後始末と使い方"
out=$(g worktree list)
if [ "$(grep -c . <<<"$out")" -eq 1 ]; then ok "一時の worktree を残さない"; else ng "worktree が残っている"; fi
tool --run; want_rc "使い方の誤り: --run だけ" 64
tool --run x; want_rc "使い方の誤り: 数字でない ID" 64
tool a b; want_rc "使い方の誤り: commit が 2 つ" 64
tool --nope; want_rc "使い方の誤り: 知らない引数" 64
tool --help; want_rc "--help" 0
[ "$fails" -eq 0 ] || { echo "✗ $fails 件"; exit 1; }
echo "✓ ci_scope_miss"
tt_reached_end
