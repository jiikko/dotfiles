#!/usr/bin/env bash
# 並列の runner の TEST_SHARD=k/n が、発見したテストを n 組に欠けなく重ならずに振り、k 組目だけを走らせることを固定する。
# CI は 1 つの腕をこの組で複数の job に分けるので、組が欠ける・重なると、どの job でも走らないテストや 2 度走るテストができる。
# どのテストをどの組に入れるかの計算 (scripts/ci_test_shard.py) は test_ci_test_shard.sh が見る。
# CI の job を合わせると全部のテストを 1 回ずつ回すかの検査 (scripts/check_ci_test_shards.sh) にも、壊した workflow と Makefile を読ませる。
set -uo pipefail
unset CDPATH

ROOT_DIR=$(cd "$(dirname "$0")/../.." && pwd)
# shellcheck source=tests/selftest/lib/inner_make.sh
. "$ROOT_DIR/tests/selftest/lib/inner_make.sh"
work=$(mktemp -d "${TMPDIR:-/tmp}/test-shard.XXXXXX") || { echo "✗ mktemp -d 失敗"; exit 1; }
trap 'rm -rf "$work"' EXIT
work=$(cd "$work" && pwd -P) || exit 1

fails=0
ok() { printf '✓ %s\n' "$1"; }
bad() { printf '✗ %s\n' "$1"; fails=$((fails + 1)); }

# 外側の runner の集計先・記録先を外し、偽の suite の結果が本物に混ざらないようにする
run_make() {
  tt_inner_make_env env -u CI HOME="$work/home" XDG_CACHE_HOME="$work/xdg" make -C "$ROOT_DIR" --no-print-directory "$@"
}

# 走ったテストが自分の名前を ran に書く偽の suite と、その所要の一覧 (2 組。test_e だけは載せない)
mkdir -p "$work/suite/sub"
ran="$work/ran"
names="test_a.sh test_B.sh test_c.sh sub/test_d.sh test_e.sh"
for n in $names; do
  printf '#!/bin/sh\necho "%s" >> "%s"\n' "$work/suite/$n" "$ran" > "$work/suite/$n"
  chmod +x "$work/suite/$n"
done
all=$(for n in $names; do echo "$work/suite/$n"; done | LC_ALL=C sort)
{
  printf '0\t@1\n0\t@2\n'
  for x in '60 test_a.sh' '50 test_B.sh' '20 test_c.sh' '10 sub/test_d.sh'; do
    printf '%s\t%s\n' "${x%% *}" "$work/suite/${x#* }"
  done
} > "$work/seconds"

run_shard() {  # $1=TEST_SHARD の値 ("" なら渡さない)。走った名前を整列して返す。rc は make の rc
  : > "$ran"
  if [ -n "$1" ]; then
    run_make test-discovered-heavy CI_HEAVY_TEST_DIRS="$work/suite" TEST_SHARD_SECONDS="$work/seconds" NPROC=1 TEST_SHARD="$1" > "$work/out" 2>&1
  else
    run_make test-discovered-heavy CI_HEAVY_TEST_DIRS="$work/suite" > "$work/out" 2>&1
  fi
}

run_shard ""; rc=$?
got=$(LC_ALL=C sort "$ran")
[ "$rc" -eq 0 ] && [ "$got" = "$all" ] && ok "TEST_SHARD を渡さなければ全部を走らせる" \
  || { bad "TEST_SHARD なし: rc=$rc 走ったもの [$got]"; cat "$work/out"; }

run_shard 1/2; rc1=$?; s1=$(LC_ALL=C sort "$ran"); order1=$(sed 's|.*/||' "$ran" | tr '\n' ' ')
grep -qF "(並列度" "$work/out" && grep -qF "組 1/2" "$work/out" || bad "1/2: [並列] の行に組が出ない"
run_shard 2/2; rc2=$?; s2=$(LC_ALL=C sort "$ran")
union=$(printf '%s\n%s\n' "$s1" "$s2" | grep . | LC_ALL=C sort)
dup=$(printf '%s\n' "$union" | uniq -d)
if [ "$rc1" -eq 0 ] && [ "$rc2" -eq 0 ] && [ -n "$s1" ] && [ -n "$s2" ] && [ "$union" = "$all" ] && [ -z "$dup" ]; then
  ok "1/2 と 2/2 は空でなく、重ならず、合わせると全部になる"
else
  bad "1/2 と 2/2 の振り分けが違う: rc=$rc1/$rc2 1/2=[$s1] 2/2=[$s2]"
fi
# a (60) → 1 組目、B (50) → 2 組目、一覧に無い e (中央の 35) → 2 組目、c (20) → 1 組目、d (10) → 1 組目
[ "$order1" = "test_a.sh test_c.sh test_d.sh " ] \
  && ok "所要の一覧で振り、長い順に走らせる (1/2 は a・c・d)" || bad "1/2 が走らせたものと順番が違う: [$order1]"
grep -qF 'scripts/ci_test_shard.py pick "2/3" "tests/ci_test_seconds.tsv"' <<< "$(run_make -n test-discovered-rest-parallel TEST_SHARD=2/3 2>/dev/null)" \
  && ok "一覧を渡さなければ tests/ci_test_seconds.tsv で振る" || bad "rest の並列腕が tests/ci_test_seconds.tsv で振っていない"

# 落ちた理由 (書き方の誤りか、組が空か) を文言で言う。runner の件数の突き合わせも空の組を落とすが、理由を言わない
for case in '3/2|組が 0 件' 'x|k/n (1 桁の数) で渡す'; do
  bad_shard=${case%%|*}; want=${case#*|}
  run_shard "$bad_shard"; rc=$?
  if [ "$rc" -ne 0 ] && [ ! -s "$ran" ] && grep -qF "$want" "$work/out" && ! grep -qF '[並列]' "$work/out"; then
    ok "TEST_SHARD=${bad_shard} は並列の runner を始めずに「${want}」で落とす"
  else
    bad "TEST_SHARD=$bad_shard: rc=$rc 走ったもの [$(cat "$ran")] 理由の文言 ($want) $(grep -qF "$want" "$work/out" && echo あり || echo なし) runner $(grep -cF '[並列]' "$work/out") 回"
  fi
done

# --- CI の job を合わせると全部のテストを 1 回ずつ回すかの検査 (scripts/check_ci_test_shards.sh) ---
# 本物の tests.yml か Makefile を 1 か所だけ書き換えて読ませる。書き換えが当たらなければ、検査できないので落とす。
# 検査は locale の無い環境で起こす (UTF-8 の locale では make test-lint が毎回起こす)
check() { env -u LANG LC_ALL=C "${check_root:-$ROOT_DIR}/scripts/check_ci_test_shards.sh" "$@" > "$work/check.out" 2>&1; }
wf="$ROOT_DIR/.github/workflows/tests.yml"
mk="$work/mk"
mkdir -p "$mk"
ln -s "$ROOT_DIR/make" "$mk/make"  # Makefile は自分の隣の make/ を include する
edit_wf() {  # $1=書き換える ruby の式 (doc = workflow・job・matrix・e = matrix の entry の一覧・step = テストを回す step)
  ruby -E UTF-8 -ryaml -e '
    doc = YAML.safe_load(File.read(ARGV[0]), aliases: true)
    before = doc.to_yaml
    job = doc["jobs"].values.find { |j| j["strategy"] }
    matrix = job["strategy"]["matrix"]
    e = matrix["include"]
    step = job["steps"].find { |s| s["run"].to_s.include?("matrix.make-target") }
    eval(ARGV[1])
    File.write(ARGV[2], doc.to_yaml)
    exit(doc.to_yaml != before)' "$wf" "$1" "$work/wf.yml"
}
edit_mk() {  # $1=書き換える sed の式
  sed "$1" "$ROOT_DIR/Makefile" > "$mk/Makefile"
  ! cmp -s "$ROOT_DIR/Makefile" "$mk/Makefile"
}
passes() {  # $1=説明 $2=workflow
  if check "$2"; then
    ok "CI の job: $1 は通す"
  else
    bad "CI の job: $1 を落とした: $(tail -1 "$work/check.out")"
  fi
}
refuses() {  # $1=説明 $2=理由 (ERE) $3=workflow [$4=Makefile の dir]。別の理由で落ちたものを「落とした」に数えない
  if check "$3" "${4:-.}"; then
    bad "CI の job: $1 を通した"
  elif grep -qE "$2" "$work/check.out"; then
    ok "CI の job: $1 を落とす"
  else
    bad "CI の job: $1 を別の理由で落とした: $(grep '✗' "$work/check.out" | head -1)"
  fi
}
bad_wf() { if edit_wf "$3"; then refuses "$1" "$2" "$work/wf.yml"; else bad "${1}: tests.yml を書き換えられない (検査できない)"; fi; }
bad_mk() { if edit_mk "$3"; then refuses "$1" "$2" "$wf" "$mk"; else bad "${1}: Makefile を書き換えられない (検査できない)"; fi; }

lost='どの job も回さないテストが [0-9]+ 本: '
twice='2 回走る \(か、test_\*\.sh でない\) テストが [0-9]+ 本: '
edit_wf 'e << e.pop.to_a.reverse.to_h' || bad "tests.yml の key を並べ替えられない (検査できない)"
passes "組の job の key の順番だけが違う workflow" "$work/wf.yml"
bad_wf "組が 1 つ欠けた workflow" "$lost" 'e.pop'
bad_wf "組を減らしたのに、所要の一覧の @ の行が残っている workflow" '@ の行が 1〜2 と合わない' 'e.pop; e.each { |x| x["make-target"].sub!("/3", "/2") }'
bad_wf "直列腕だけの job を足した workflow" "${twice}tests/nvim/" 'e << e.last.merge("make-target" => "test-discovered-serial")'
bad_wf "構文の検査と bats を回す job が無い workflow" '構文の検査を回す job は 1 つにする \(今は 0\)' 'e[1]["make-target"].sub!("test-runtime-rest", "test-discovered-rest")'
bad_wf "構文の検査を、名前の近い test-zsh-syntax と取り違えた workflow" '構文の検査を回す job は 1 つにする \(今は 0\)' 'e[1]["make-target"].sub!("test-runtime-rest", "test-zsh-syntax test-discovered-rest test-bats")'
bad_wf "構文の検査を 2 つの job で回す workflow" '構文の検査を回す job は 1 つにする \(今は 2\)' 'e.last["make-target"].sub!("test-discovered-rest-parallel", "test-runtime-rest")'
bad_wf "組を matrix の変数で渡す workflow" 'を make -n で読めない' 'e.last["make-target"].sub!("3/3", "${{ matrix.shard }}")'
bad_wf "matrix に軸を足した workflow" 'key は include だけにする .*今は include os$' 'matrix["os"] = %w[a b]'
bad_wf "テストを回す step に if: を付けた workflow" 'job か step に if: がある' 'step["if"] = "${{ matrix.needs-nvim }}"'
bad_wf "テストを回す job に if: を付けた workflow" 'job か step に if: がある' 'job["if"] = "github.event_name == \"pull_request\""'
bad_wf "step が make-target を打たない workflow" '1 つだけにする .*今は 1 個: make test-self$' 'step["run"] = "make test-self"'
bad_wf "別の step の 2 行目でも make を打つ workflow" '1 つだけにする .*今は 2 個: ' 'job["steps"] << { "run" => "set -e\n  make test-nvim" }'
edit_wf 'job["steps"] << { "run" => "# make test-nvim は打たない\necho \"make test-nvim\"" }' || bad "tests.yml に step を足せない (検査できない)"
passes "make と書いたコメントと文言のある workflow" "$work/wf.yml"
bad_wf "別の job でも make を打つ workflow" '1 つだけにする .*今は 2 個: ' 'doc["jobs"]["serial"] = { "steps" => [{ "run" => "make test-discovered-serial" }] }'
for key in deps-group needs-nvim needs-go; do
  bad_wf "組の job の 1 つだけ $key が違う workflow" '設定が揃っていない' "e.last[\"$key\"] = \"x\""
done
bad_wf "組の job の 1 つにだけ新しい道具の key (値が一覧) がある workflow" '設定が揃っていない' 'e.last["brew"] = ["jq"]'
refuses "workflow のパスが dir" 'Is a directory' "$work/suite"

bad_mk "rest の入口が bats を回さない Makefile" 'bats を回す job は 1 つにする \(今は 0\)' 's/test-discovered-rest test-bats)/test-discovered-rest)/'
bad_mk "直列腕の dir の書き方が違い、並列腕から外れない Makefile" "${twice}\\./tests/tmux/" 's|:= tests/tmux |:= ./tests/tmux |'

# どの job も回さないテストが、漏れとして出ることを小さな repo で見る。runner が回さないもの (名前に helper を含む・symlink の先にある) は 1 本ずつ足す
tiny="$work/tiny"
mkdir -p "$tiny/tests/bin" "$tiny/tests/selftest" "$tiny/tests/tmux" "$tiny/tests/zshrc/av1ify"
ln -s "$ROOT_DIR/scripts" "$ROOT_DIR/make" "$ROOT_DIR/Makefile" "$tiny/"
sed -E 's/^[0-9.]+(.@)/0\1/' "$ROOT_DIR/tests/ci_test_seconds.tsv" > "$tiny/tests/ci_test_seconds.tsv"
for n in bin/test_a bin/test_b bin/test_c bin/test_d selftest/test_s tmux/test_e zshrc/av1ify/test_f; do : > "$tiny/tests/$n.sh"; done
check_root=$tiny
# 本物の repo で見ない: 自己テストを外すと残りの所要が減り、一覧の値しだいで 1 組目が空になって、漏れを数える前に落ちる
bad_mk "rest の並列腕が自己テストを回さない Makefile" 'どの job も回さないテストが 1 本: tests/selftest/test_s\.sh' 's/tests \$(CI_HEAVY_PRUNE) \$(SERIAL_PRUNE)/& $(SELF_PRUNE)/'
# 1/3 にしない: 小さな repo の heavy は 1 本だけで 1 組目に入り、漏れても一覧が変わらない
MAKEFLAGS=' -- TEST_SHARD=2/3' TEST_SHARD=2/3 passes "外側の make がコマンド行で受けた TEST_SHARD を受け継いだ検査" "$wf"
: > "$tiny/tests/bin/test_fs_helpers.sh"
refuses "名前に helper を含むテストのある repo" 'どの job も回さないテストが 1 本: tests/bin/test_fs_helpers\.sh' "$wf"
rm "$tiny/tests/bin/test_fs_helpers.sh"
mkdir "$work/moved"
: > "$work/moved/test_g.sh"
ln -s "$work/moved" "$tiny/tests/moved"
refuses "テストの dir が symlink の先にある repo" 'どの job も回さないテストが 1 本: tests/moved/test_g\.sh' "$wf"

# bats の無い環境で test-bats は skip する。CI で skip すると、bats を入れない job へ移したときに .bats がどこでも走らないまま緑になる
for case in 'CI=true|2|✗ CI なのに bats が無く' '-uCI|0|bats not found, skipping'; do
  IFS='|' read -r env_arg want_rc want <<< "$case"
  rc=0
  env -u MAKEFLAGS -u MAKELEVEL -u MFLAGS "$env_arg" PATH=/usr/bin:/bin make -C "$ROOT_DIR" --no-print-directory test-bats > "$work/bats.out" 2>&1 || rc=$?
  if [ "$rc" -eq "$want_rc" ] && grep -qF "$want" "$work/bats.out"; then
    ok "bats の無い環境の test-bats (${env_arg}) は rc=$want_rc"
  else
    bad "bats の無い環境の test-bats (${env_arg}): rc=$rc (期待 $want_rc)"; cat "$work/bats.out"
  fi
done

# shellcheck source=scripts/lib/recipe_tests.sh
. "$ROOT_DIR/scripts/lib/recipe_tests.sh"
# 検査は make test-lint のたびに走る。runner の書き方が変わっても (前に何か足す・もう 1 度 fails を作る・fails の書き方を変える)、一覧を決める所のほかは評価しない
found=$(recipe_tests <<EOF
: > $work/before; tests=\$(find $tiny/tests/tmux -type f); fails=\$(mktemp) || exit 1; : > $work/after; fails=\$(mktemp); :
tests=\$(find $tiny/tests/bin -type f); fails="\$(mktemp)"; : > $work/unknown-form
EOF
)
evaluated=$(cd "$work" && ls before after unknown-form 2>/dev/null | tr '\n' ' ')
if [ "$found" = "$tiny/tests/tmux/test_e.sh" ] && [ -z "$evaluated" ]; then
  ok "recipe_tests はテストの一覧だけを出し、テストを起こさない"
else
  bad "recipe_tests の一覧 [$found] 評価してはいけない所 [$evaluated]"
fi

# make test の並列腕が自己テストを回すと、手元の所要が戻る
found=$(cd "$ROOT_DIR" && make_recipe test-discovered-parallel | recipe_tests)
if [ -z "$found" ]; then
  bad "make test の並列腕の範囲を読めない"
elif grep -q '^tests/selftest/' <<< "$found"; then
  bad "make test の並列腕が自己テストを回す: $(grep -m1 '^tests/selftest/' <<< "$found")"
else
  ok "make test の並列腕は自己テストを回さない ($(grep -c . <<< "$found") 件を発見)"
fi

# --- runner はテストへ MAKEFLAGS を渡さない ---
# 外側の make がコマンド行で受けた TEST_SHARD は MAKEFLAGS に乗る。テストの中の make に届くと、そのテストの偽の suite まで組で割る
mkdir -p "$work/envsuite"
printf '#!/bin/sh\nprintf "%%s|%%s|%%s|%%s" "${MAKEFLAGS-unset}" "${MFLAGS-unset}" "${MAKELEVEL-unset}" "${TEST_SHARD-unset}" > "%s"\n' "$work/child-env" > "$work/envsuite/test_env.sh"
chmod +x "$work/envsuite/test_env.sh"
printf '0\t@1\n1\ttests/x\n' > "$work/seconds1"
run_make test-discovered-heavy CI_HEAVY_TEST_DIRS="$work/envsuite" TEST_SHARD_SECONDS="$work/seconds1" TEST_SHARD=1/1 > "$work/env.out" 2>&1
seen=$(cat "$work/child-env" 2>/dev/null)
if [ -n "$seen" ] && [ "$seen" = "|||" ]; then
  ok "runner はテストへ MAKEFLAGS・MFLAGS・MAKELEVEL・TEST_SHARD を空で渡す (コマンド行の TEST_SHARD が漏れない)"
else
  bad "runner の子が見た MAKEFLAGS|MFLAGS|MAKELEVEL|TEST_SHARD が [${seen:-走っていない}] (期待 |||)"; cat "$work/env.out"
fi

[ "$fails" -eq 0 ] || exit 1
