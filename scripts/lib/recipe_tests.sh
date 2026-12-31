# shellcheck shell=bash
# scripts/lib/recipe_tests.sh — make のコマンド行から、runner (Makefile の run_tests・run_tests_parallel) が起こすテストの一覧を、
# 走らせずに出す (bash 用。repo の root で呼ぶ)。
#
#   . scripts/lib/recipe_tests.sh
#   make_recipe "<target と VAR=値>" [<Makefile の dir>]   # make が打つ recipe (make -n)。束ねる target は、中で起こし直す make の分も出る
#   recipe_tests < recipe                                  # 起こすテストを 1 行 1 本 (LC_ALL=C の順。2 回起こすものは 2 行)。
#                                                          # rc=1 = runner が始めずに落ちる (発見 0 件・組に振れない)。理由は stderr
#
# 範囲を別に書き写さず、runner の書き出しの tests=$(find … から最初の fails=$(mktemp) の手前まで (発見・0 件の断り・TEST_SHARD の振り分け) を、そのまま評価する。
# 最後の fails=$(mktemp) まで取らない。runner がもう 1 度 fails を作ると (落ちたテストの回し直しなど)、テストを起こす所まで評価して本当に走らせる。
# 別の Makefile は -f で渡さない: 束ねる target は中で make を起こし直し、そちらは dir の Makefile を読む。
# 🚨 make -n は、+ の付いた行と $(MAKE) を含む行を実際に走らせる。束ねる target は中の make も -n になるので走らないが、runner を + で起こすか、
#   $(MAKE) と同じ行 (\ で継いだ行は 1 行) に書くと、テストが走る
make_recipe() {
  local words
  read -ra words <<< "$1"
  env -u MAKEFLAGS -u MFLAGS -u MAKELEVEL -u TEST_SHARD make -C "${2:-.}" --no-print-directory -n "${words[@]}"
}
recipe_tests() {
  # shellcheck disable=SC2016  # make のコマンド行に書いてある字のまま比べる
  local line start='tests=$(find ' stop='fails=$(mktemp)' tests="" found=""
  while IFS= read -r line; do
    [[ "$line" == *"$start"*"$stop"* ]] || continue
    line="${line#*"$start"}"
    found+="$(eval "$start${line%%"$stop"*}"; printf '%s\n' "$tests")"$'\n' || return 1
  done
  [ -z "$found" ] || LC_ALL=C sort <<< "${found%$'\n'}"
}
