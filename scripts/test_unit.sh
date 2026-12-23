#!/usr/bin/env bash
# test_unit.sh — 渡したファイルに対応するテストだけを回す (make test-unit PATHS="..." の本体)。
#
#   make test-unit PATHS="<path> <path>..." [DRY_RUN=1]
#   scripts/test_unit.sh [--dry-run] <path>...
#
# いつ使う: 手元でファイルを変えた後 (Claude の Bash から打つ make test は serial-run の hook が止める。全部を回すのは CI)。
#   パスは repo の root からの相対で、変えたファイルを全部渡す (bin/land は、文書以外の変えたファイルが全部ここで緑だったかを照合する)。
#   消したファイル・rename の旧パスも渡す。空白を含むファイル名は渡せない (make の $(PATHS) の展開で分かれる)。
#
# 回すもの: scripts/test_scope.py --unit が選んだもの (規則は `scripts/test_scope.py --help` の「--unit の選び方」)。
#   - 毎回: test-lint と test-syntax
#   - 変えたテスト自身と、渡したファイルを直に名指すテスト (自己テストも)
#   - `test-scope: reads` で、渡したファイルか祖先の dir を書いたテスト
#   - src/<m>/ の下のファイル: その module の lint と test の全部 (`make -C src/<m> lint`・`test`)。関係しない package は go test のキャッシュが省く
#   回さないもの (dir ごと丸ごと・数え上げるテスト・利用側の module・unused・dupscan gate・make test-self) は、
#   「CI に任せた」の行に種類と件数を出す。push の後に CI で分かる。
#
# 結果の読み方:
#   - `[test-unit] notest <path>`: 対応するテストが 1 本も無い。lint だけで通している (テストを足すか、CI に任せる)
#   - `[test-unit] ci <種類と件数>`: 回さずに CI に任せたもの。Go の共有の module を変えたときは、利用側の module の名前が出る
#   - 最後の `記録した` の行: bin/land が照合する、ファイルごとの緑の記録 (scripts/verified_trees.sh unit-record)。
#     記録しないファイル: 走っている間に中身が変わった・選んだテストが全部 skip (exit 77) した
#   - 記録しない run: PATHS・DRY_RUN 以外の変数を make の命令行で上書きした (`GOFLAGS=-run=X` など。範囲を絞りうる)・`make -i`・`make -e`
#   - `make -n`・`-t`・`-q` では、選んだものを出すだけで何も回さず、記録もしない (--dry-run と同じ)
#
# rc: 0 = 選んだものが全部緑 / 1 = 失敗・選べない・選んだのに結果の無いテストがある / 64 = パスが無い・パスの誤り (何も回していない)
set -uo pipefail
unset CDPATH

usage() { sed -n '2,/^set -uo/p' "${BASH_SOURCE[0]}" | sed '$d; s/^# \{0,1\}//'; }

dry_run=0
case "${1:-}" in
  -h | --help) usage; exit 0 ;;
  --dry-run) dry_run=1; shift ;;
esac

root=$(cd "$(dirname "$(readlink -f "${BASH_SOURCE[0]}")")/.." && pwd -P) || exit 1
cd "$root" || exit 1
tag='[test-unit]'
command -v python3 >/dev/null 2>&1 || { echo "✗ $tag python3 が無い (選び方の道具 scripts/test_scope.py が使う)" >&2; exit 1; }

if [ $# -eq 0 ]; then
  {
    echo "✗ $tag PATHS が空。変えたファイルを渡す: make test-unit PATHS=\"<path> <path>...\" (説明は scripts/test_unit.sh --help)"
    hint=$(python3 scripts/test_scope.py --suggest 2>/dev/null) || hint=""
    if [ -n "$hint" ]; then
      echo "  今の差 (push 先との分岐点から作業ツリーまで) から組んだコマンド:"
      echo "    $hint"
    else
      echo "  今の差 (push 先との分岐点から作業ツリーまで) は空か、読めなかった"
    fi
  } >&2
  exit 64
fi

# 中の make には、外の make のフラグと命令行の変数の上書きを渡さない (-n・-i や TEST_LIST=… が届くと、検査を回さないか範囲を絞ったまま緑になる)
# shellcheck disable=SC2206 # MAKE は「make --no-print-directory」のように引数つきで渡る
mk=(env -u MAKEFLAGS -u MFLAGS -u MAKELEVEL ${MAKE:-make})
unset TEST_RAN_OUT
work=$(mktemp -d) || exit 1
trap 'rm -rf "$work"' EXIT

norun=$(scripts/verified_trees.sh narrowed --norun) || norun=""
if [ -n "$norun" ]; then
  echo "$tag make のフラグ ($norun) はレシピを走らせない呼び方なので、何も回さない"
  dry_run=1
fi

plan="$work/plan.tsv"
rc=0
python3 scripts/test_scope.py --unit --tsv --paths "$@" >"$plan" || rc=$?
if [ "$rc" -ne 0 ]; then
  echo "✗ $tag 回すテストを選べなかった (rc=$rc)。何も回していない" >&2
  [ "$rc" -eq 64 ] && exit 64
  exit 1
fi

# names <種類>: その種類の行の名前を 1 行ずつ出す
names() { awk -F'\t' -v k="$1" '$1 == k { print $2 }' "$plan"; }

while IFS=$'\t' read -r kind name why; do
  case "$kind" in
    for) ;;
    *) printf '%s %-8s %s  ← %s\n' "$tag" "$kind" "$name" "$why" ;;
  esac
done <"$plan"

if [ "$dry_run" -eq 1 ]; then
  echo "$tag dry-run: 何も実行していない"
  exit 0
fi

# 鍵のパスは、選び方の道具が揃えたもの (for の行) を使う。渡されたままの綴り (`./a`) で控えると、bin/land の差のパスと合わない
paths=()
while IFS= read -r p; do paths+=("$p"); done < <(names for)
keys="$work/keys"
if ! scripts/verified_trees.sh unit-keys "${paths[@]}" >"$keys" 2>"$work/keys.err"; then
  # 記録できないだけで、検査は回す
  echo "⚠ $tag 検査の前のファイルの中身を控えられなかった (緑でも記録しない): $(head -1 "$work/keys.err")" >&2
  : >"$keys"
fi

failed=""
# run <名前> <cmd...>: 1 本目の失敗で止めない (残りの赤が隠れると、直すたびに次の赤が出る)
run() {
  local what=$1
  shift
  "$@" || failed="$failed $what"
}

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
selflist="$work/selflist"
names selftest | LC_ALL=C sort -u >"$selflist"
if [ -s "$selflist" ]; then
  run "test-dir (自己テスト)" "${mk[@]}" test-dir DIR="$(tr '\n' ' ' <"$selflist")"
fi
unset TEST_RAN_OUT

gomods=$(names module)
if [ -n "$gomods" ] && ! command -v go >/dev/null 2>&1; then
  echo "✗ $tag go が無いので、Go の lint と test を回せない" >&2
  failed="$failed go"
  gomods=""
fi
for m in $gomods; do
  # lint が落ちても test を回す (CI は 2 つを別の job で回す)
  run "src/$m:lint" "${mk[@]}" -C "src/$m" lint
  run "src/$m:test" "${mk[@]}" -C "src/$m" test
done

want="$work/want"
cat "$list" "$selflist" >"$want"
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

if [ -n "$failed" ]; then
  printf '\n✗ %s 失敗:%s\n' "$tag" "$failed" >&2
  exit 1
fi

# 選んだテストが全部 skip したファイルは、何も確かめていないので記録しない (Go の検査は skip に数えない)
keep="$work/keep"
: >"$keep"
while IFS=$'\t' read -r key mode path; do
  tests=$(awk -F'\t' -v p="$path" '$1 == "for" && $2 == p { print $3 }' "$plan")
  skipped=1
  [ -n "$tests" ] || skipped=0
  for t in $tests; do
    case "$t" in go:*) skipped=0 ;; esac
    if awk -v t="$t" '$1 != 77 { n = $0; sub(/^[^ ]* /, "", n); if (n == t) f = 1 } END { exit !f }' "$ran"; then skipped=0; fi
  done
  if [ "$skipped" -eq 1 ]; then
    echo "$tag $path: 選んだテストが全部 skip した。記録しない"
  else
    printf '%s\t%s\t%s\n' "$key" "$mode" "$path" >>"$keep"
  fi
done <"$keys"
over=$(scripts/verified_trees.sh narrowed PATHS DRY_RUN) || over="(判定できない)"
if [ -n "$over" ]; then
  echo "⚠ $tag 緑だが、make のフラグか命令行の変数の上書き ($over) で範囲を絞りうるので、記録しない" >&2
elif [ -s "$keep" ]; then
  scripts/verified_trees.sh unit-record "$keep" || echo "⚠ $tag 緑だが、記録を書けなかった (bin/land はこのファイルを未検査とみなす)" >&2
fi
echo "$tag 渡したファイルに対応するものだけを回した。回していないものは上の ci の行 (push の後に CI で分かる)"
exit 0
