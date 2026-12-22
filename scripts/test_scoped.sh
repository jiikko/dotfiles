#!/usr/bin/env bash
# test_scoped.sh — 作業ツリーの差に関係するテストだけを回す (make test-scoped の本体)。
#
#   MAKE=<make> scripts/test_scoped.sh
#
# いつ使う: 直接打たない。root の Makefile の test-scoped-guarded が、serial-run の列を抜けて作業ツリーの指紋を取った後に呼ぶ
#   (列で待っている間の編集も選び方に入れるため、選ぶのはここ)。全部を回すのは make test-full。
#
# 回すもの: scripts/test_scope.py が選んだもの (規則と理由の読み方は `scripts/test_scope.py --help`)。
#   - 毎回: test-lint と test-syntax
#   - 選ばれたテスト: make test-listed (並列腕と直列腕)。bats は test-bats を丸ごと
#   - 選ばれた Go の module: test-go-lint と test-go を、その module だけに絞って
#   - 全部に切り替えると出たとき: make test-all (make test-full と同じ中身)
#   - 差が空のとき: 毎回の 2 つだけ
#   tests/selftest は回さない。検査の仕組みを変えた差では「make test-self も回す」と出す。
#
# 走った証拠: 選んだテストの一覧と、runner が結果を出したテストの一覧 (TEST_RAN_OUT) を集合で比べ、
#   選んだのに結果が無いテストが 1 本でもあれば rc=1 にする (名前の合わないパス・bats が無い・途中で打ち切った runner)。
#
# 記録: VERIFIED_TREES_RECORD (scripts/verified_trees.sh run-scoped が渡すファイル) があれば、緑のときに
#   「<label><TAB><選んだときの木>」を 1 行書く。label は test-scope:<起点の木> (全部に切り替えた run は test)。
#   書かない run: 差が空・選んだテストが全部 skip (exit 77)・起点の木を読めない。
#
# rc: 0 = 選んだものが全部緑 / 1 = 失敗・選べない・結果の無いテストがある
set -uo pipefail
unset CDPATH

case "${1:-}" in
  -h | --help)
    sed -n '2,/^set -uo/p' "${BASH_SOURCE[0]}" | sed '$d; s/^# \{0,1\}//'
    exit 0
    ;;
esac

root=$(cd "$(dirname "$(readlink -f "${BASH_SOURCE[0]}")")/.." && pwd -P) || exit 1
cd "$root" || exit 1
# shellcheck disable=SC2206 # MAKE は「make --no-print-directory」のように引数つきで渡る
mk=(${MAKE:-make})
# 外から残った報告先へは書かない (全部を回す run では渡さない)
unset TEST_RAN_OUT
tag='[test]'

command -v python3 >/dev/null 2>&1 || { echo "✗ $tag python3 が無い (選び方の道具 scripts/test_scope.py が使う)。全部を回すなら make test-full" >&2; exit 1; }
work=$(mktemp -d) || exit 1
trap 'rm -rf "$work"' EXIT

plan="$work/plan.tsv"
if ! python3 scripts/test_scope.py --tsv >"$plan"; then
  echo "✗ $tag 回すテストを選べなかった (scripts/test_scope.py)。何も回していない。全部を回すなら make test-full" >&2
  exit 1
fi

# names <種類>: その種類の行の名前を 1 行ずつ出す
names() { awk -F'\t' -v k="$1" '$1 == k { print $2 }' "$plan"; }

while IFS=$'\t' read -r kind name why; do
  case "$kind" in
    test) ;;
    *) printf '%s %-8s %s  ← %s\n' "$tag" "$kind" "$name" "$why" ;;
  esac
done <"$plan"
n_tests=$(names test | grep -c . || true)
if [ "$n_tests" -gt 0 ]; then
  echo "$tag テスト ${n_tests} 本を選んだ (理由ごとの本数。1 本ずつの理由は scripts/test_scope.py):"
  awk -F'\t' '$1 == "test" { w = $3; sub(/^[^:]*: /, "", w); c[w]++ } END { for (w in c) printf "  %4d  %s\n", c[w], w }' "$plan" | LC_ALL=C sort -k1,1nr -k2
fi

failed=""
# run <名前> <cmd...>: 1 本目の失敗で止めない (残りの赤が隠れると、直すたびに次の赤が出る)
run() {
  local what=$1
  shift
  "$@" || failed="$failed $what"
}

label=""
full=$(names full)
empty=$(names empty)
if [ -n "$full" ]; then
  run test-all "${mk[@]}" test-all
  label="test"
else
  ran="$work/ran"
  : >"$ran"
  export TEST_RAN_OUT="$ran"
  targets=$(names always; names target)
  for t in $targets; do
    run "$t" "${mk[@]}" "$t"
  done
  list="$work/list"
  names test | LC_ALL=C sort -u >"$list"
  if [ -s "$list" ]; then
    run test-listed "${mk[@]}" test-listed TEST_LIST="$list"
  fi
  mods=$(names module | sed 's|^|src/|' | tr '\n' ' ')
  if [ -n "${mods// /}" ]; then
    # lint が落ちても test を回す (CI は 2 つを別の job で回す)
    run test-go-lint "${mk[@]}" test-go-lint GO_PROJECT_DIRS="$mods"
    run test-go "${mk[@]}" test-go GO_PROJECT_DIRS="$mods"
  fi
  unset TEST_RAN_OUT

  want="$work/want"
  cp "$list" "$want"
  if grep -qx test-bats <<<"$targets"; then
    find tests -type f -name '*.bats' ! -name '*helper*' >>"$want"
  fi
  LC_ALL=C sort -u "$want" -o "$want"
  cut -d' ' -f2- "$ran" | LC_ALL=C sort -u >"$work/got"
  LC_ALL=C comm -23 "$want" "$work/got" >"$work/miss"
  if [ -s "$work/miss" ]; then
    {
      echo ""
      echo "✗ $tag 選んだのに結果が出なかったテスト $(grep -c . "$work/miss") 本 (走っていない。名前が発見の規約に合わない・bats が無い・runner が途中で止まった):"
      sed 's/^/  /' "$work/miss"
    } >&2
    failed="$failed 結果の無いテスト"
  fi

  if [ -n "$empty" ]; then
    echo "$tag 差が無い。回したのは毎回の検査だけ。全部は make test-full (この run は検査の記録に書かない)"
  elif [ -s "$want" ] && ! grep -qv '^77 ' "$ran"; then
    echo "$tag 選んだテストが全部 skip した。検査の記録に書かない"
  else
    base=$(names base | head -1)
    bt=""
    [ -z "$base" ] || bt=$(git rev-parse -q --verify "$base^{tree}" 2>/dev/null) || bt=""
    if [ -n "$bt" ]; then label="test-scope:$bt"; else echo "$tag 起点の木を読めないので、検査の記録に書かない"; fi
  fi
fi

if [ -n "$(names self)" ]; then
  echo "$tag 🚨 検査の仕組み (Makefile・lint・runner・CI など) か、自己テストが名指すファイルを変えている。make test-self も回すこと (make test は tests/selftest を回さない)"
fi
if [ -n "$failed" ]; then
  printf '\n✗ %s 失敗:%s\n' "$tag" "$failed" >&2
  exit 1
fi
if [ -n "$label" ] && [ -n "${VERIFIED_TREES_RECORD:-}" ]; then
  printf '%s\t%s\n' "$label" "$(names tree | head -1)" >"$VERIFIED_TREES_RECORD"
fi
if [ -z "$full" ]; then
  echo "$tag 差に関係するものだけを回した。全部は make test-full"
fi
exit 0
