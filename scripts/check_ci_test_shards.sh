#!/usr/bin/env bash
# CI (.github/workflows/tests.yml) の job を合わせると、repo のテストをちょうど 1 回ずつ回すかを検査する。
# job の間の分け方 (heavy / rest・TEST_SHARD の組) を書き換えて、どの job も回さないテストができても、残りの job は緑のまま終わる。
#   - make で始まる行は matrix の make-target を打つ 1 つだけで、その job にも step にも if: が無いか (次の一覧は、その行がいつも走るものとして取る)
#   - 各 job が打つ make (matrix の make-target) を make -n に渡し、runner が起こすテストを取る。合わせると tests/ の test_*.sh に一致するか
#     (自己テストは make test から外してあり、全部を回すのは CI だけ。自己テストの中で見ると、外れたときにこの検査も走らない)
#   - 構文の検査 (test-syntax) と bats (test-bats) を回す job が 1 つずつあるか
#   - TEST_SHARD の組の job の設定 (deps-group・needs-* など) が揃っているか。
#     所要の一覧を作り直すとテストは組の間を移り、道具の足りない job に来たテストは skip して緑になる
#
# 使い方: scripts/check_ci_test_shards.sh [WORKFLOW [MAKE_DIR]]
#         (省くと .github/workflows/tests.yml と、repo の root の Makefile。make test-ci-test-shards が呼ぶ)
# rc: 0 = 1 回ずつ回す / 1 = 漏れ・重なり・設定の違いがある、または読めない
#
# 止めるのは、tests.yml・Makefile・所要の一覧を書き換えたときの書き漏らし。わざとすり抜ける書き方は対象にしない。
# 検出しない形: 道具を入れる step の if: を matrix.group で絞り、組の片方にだけ道具を入れる workflow / needs の先の job が if: で飛び、つられて job が全部飛ぶ workflow /
#   行の途中で打つ make・make を通さずに起こすテスト・別の workflow / runner が起こし始めた後で飛ばすテスト / test-bats が見つける .bats の本数 (bats の無い job で回す形は、CI で test-bats が落とす)。
# 組の job の 1 つにだけ道具と関わらない key (timeout など) を足しても落ちる。要るなら、下で比べない key (group・make-target) に足す。
set -uo pipefail
unset CDPATH

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT_DIR" || { printf '✗ repo root へ移動できない\n'; exit 1; }
fail() { printf '✗ %s\n' "$1"; exit 1; }

# shellcheck source=scripts/lib/recipe_tests.sh
. scripts/lib/recipe_tests.sh

workflow="${1:-.github/workflows/tests.yml}"
make_dir="${2:-.}"

# job が打つ make の引数を 1 行ずつ出す。-Ku は、locale の無い環境でもここの日本語と workflow を UTF-8 で読むため (-E だけだと -e の中身を読めない)
# shellcheck disable=SC2016  # ${{ }} は workflow に書いてある字のまま比べる
targets="$(ruby -Ku -ryaml -e '
  run = "make ${{ matrix.make-target }}"
  begin
    jobs = YAML.safe_load(File.read(ARGV[0]), aliases: true)["jobs"].values
    makes = jobs.flat_map do |j|
      (j["steps"] || []).flat_map { |s| s["run"].to_s.lines.grep(/\A\s*make\b/).map { |line| [line.strip, j, s] } }
    end
    unless makes.map(&:first) == [run]
      raise "make で始まる行は「#{run}」の 1 つだけにする (ほかの行が回すテストを、この検査は数えない)。今は #{makes.size} 個: #{makes.map(&:first).join(" / ")}"
    end
    _, job, step = makes[0]
    if [job, step].any? { |x| x.key?("if") }
      raise "テストを回す job か step に if: がある (条件に合わないと、テストを回さずに緑になる)"
    end
    matrix = job["strategy"]["matrix"]
    unless matrix.keys == ["include"]
      raise "matrix の key は include だけにする (軸を足すと、include の entry は上書きし合って最後の 1 つだけになる)。今は #{matrix.keys.join(" ")}"
    end
    shards = matrix["include"].select { |e| e["make-target"].include?("TEST_SHARD=") }
    settings = shards.map { |e| e.reject { |key, _| ["group", "make-target"].include?(key) } }.uniq
    raise "TEST_SHARD の組の job の設定が揃っていない: #{settings.join(" / ")}" if settings.size > 1
    puts matrix["include"].map { |e| e["make-target"] }
  rescue StandardError => e
    abort "✗ #{ARGV[0]}: #{e.message}"
  end
' "$workflow")" || exit 1

recipes="" ran=""
while IFS= read -r target; do
  recipe="$(make_recipe "$target" "$make_dir")" || fail "job の「make ${target}」を make -n で読めない"
  tests="$(recipe_tests <<< "$recipe" 2> /dev/null)" \
    || fail "job の「make ${target}」は、テストを始めずに落ちる: $(recipe_tests <<< "$recipe" 2>&1 > /dev/null | tail -1)"
  recipes+="$recipe"$'\n'
  ran+="$tests"$'\n'
done <<< "$targets"

# 探す字を短くしない: scripts/check_syntax.zsh だと、それを引数に取る test-zsh-syntax も構文の検査に数える
for what in "構文の検査|./scripts/check_syntax.zsh" "bats |-name '*.bats'"; do
  n="$(grep -cF -- "${what#*|}" <<< "$recipes")"
  [ "$n" -eq 1 ] || fail "${what%%|*}を回す job は 1 つにする (今は $n)"
done

# 全部の一覧を Makefile から取らない: 除外の誤りが両方に入り、漏れたテストが一覧からも消える。
# -L を外さない: runner の find は symlink の先を見ないので、tests/ の下の dir を外へ移して symlink を置くと、中のテストがどこでも走らなくなる。
# runner は名前に helper を含むものを回さない。test_helper.sh のほかにそういう名前があれば、漏れとして出す
all="$(find -L tests -type f -name 'test_*.sh' ! -name test_helper.sh | LC_ALL=C sort)"
ran="$(grep . <<< "$ran" | LC_ALL=C sort)"
brief() { printf '%s 本: %s' "$(grep -c . <<< "$1")" "$(tr '\n' ' ' <<< "$1" | cut -c1-200)"; }
lost="$(LC_ALL=C comm -23 <(printf '%s\n' "$all") <(printf '%s\n' "$ran"))"
[ -z "$lost" ] || fail "CI のどの job も回さないテストが $(brief "$lost")"
extra="$(LC_ALL=C comm -13 <(printf '%s\n' "$all") <(printf '%s\n' "$ran"))"
[ -z "$extra" ] || fail "CI で 2 回走る (か、test_*.sh でない) テストが $(brief "$extra")"

printf '✓ CI の %s 個の job を合わせると、tests/ の %s 本を 1 回ずつ回す\n' "$(grep -c . <<< "$targets")" "$(grep -c . <<< "$all")"
