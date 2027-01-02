#!/usr/bin/env bash
# githooks/pre-push が回す検査 (`--list-checks` の check と link の行) が、一時のものを TMPDIR の下の根 1 つにまとめ、その根を EXIT の trap で消すことを字面で固定する。
# test-scope: reads githooks tests/issues
#
# 固定する形 (検査 1 本につき 1 組。どちらの行も字下げしない。一時のものを持たない検査は、どちらの行も持たない):
#   tmp_root=$(mktemp -d "${TMPDIR:-/tmp}/<名前>.XXXXXX")
#   trap 'rm -rf "$tmp_root"' EXIT
# 組を持つ検査は、根の行より前に `set -e` の行 (`set -euo pipefail` など) を持ち、tmp_root をほかの行で書かない。
#
# TMPDIR の下に作る理由: hook を途中で止めると、検査の作った一時 dir が残ることがある (mktemp が dir を作ってから次の行の trap が張られるまでに止まる・
# 親の検査が死んだ後に mktemp の子が dir を作る)。どちらも検査の中の行の順では塞げない。make の runner はテストごとに使い捨ての TMPDIR を配って
# 最後に消すので、TMPDIR の下に作っていれば、残った分も消える。引数の無い mktemp と `-t` は macOS で TMPDIR を見ず、/tmp を直に書いた template は
# runner の配る置き場の外に作る。
# 根を 1 つにする理由: 根の外に作ったもの (2 つ目の mktemp) は、trap に入れ忘れると、途中で止められたときに必ず残る。mktemp の回数だけ、上の 2 つの残り方も増える。
# trap をこの 1 行だけにする理由: exit しない handler を TERM などへ張ると、hook に止められた検査が死なずに続きを走る (EXIT の trap は、bash が
# TERM・INT・HUP で死ぬ前にも走る)。EXIT の trap は 1 つしか持てないので、後ろに別の trap の行を書くと、根を消す行が置き換わる。
# 字下げしない理由: 関数・loop・条件の中に置くと、通るたびに根ができ、trap は最後の 1 つしか消さない。`$( )` で受ける関数の中なら、置換の終わりで trap が走って
# 根が消え、後ろの `mkdir -p` が trap の無い所に作り直す。
# tmp_root をほかの行で書かない理由: trap は終了時の値を消す。`for tmp_root in …` や `read … tmp_root` で書き換えると、根が残り、書き換えた先の名前のものを消す。
# `set -e` を求める理由: 無いと、mktemp が失敗しても空の根のまま進み、`/canary` のような TMPDIR の外へ作りにいく。
# 在ない TMPDIR を /tmp へ読み替える形にしない: 検査は mktemp の失敗で落ち、hook がその文を出して push を止める。知らせずに別の場所へ作ると、
# 壊れた TMPDIR に気づく機会が無くなる。
#
# 止めるのは、よくある書き方 (`$(mktemp -d)`・`/tmp/x.XXXXXX`・2 つ目の mktemp・合図への trap・根を作る関数・`set -e` の無い頭の写し) をうっかり足す形。
# わざと抜ける書き方は相手にしない。
# 見ないもの: mktemp を通さずに根の外へ作るもの (mkdir・リダイレクト)・検査が起こす (読み込む) 別のスクリプトの中・検査が自分で TMPDIR を書き換える形・
# コメントの行・行の途中から始まる trap・trap の後で `exec <コマンド>` に替わる形 (EXIT の trap が走らない)・字下げせずに書いた関数や loop の中の組・
# `set +e` で後から外す形・eval や別名を通した tmp_root の書き換え。
# 厳しく落とすもの: コードの行に `mktemp` の字があれば、呼び出しとして数える (メッセージや heredoc の中の字でも。字面では見分けられない)。
# 組のほかの行の `tmp_root` の字は、`$tmp_root`・`${tmp_root` の形のほかは書き換えとして数える (同じ字を含む別の名前でも)。
set -euo pipefail
unset CDPATH

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
HOOK="$ROOT_DIR/githooks/pre-push"

fails=0
pass() { printf '✓ %s\n' "$1"; }
fail() { printf '✗ %s\n' "$1" >&2; fails=$((fails + 1)); }

ROOT_LINE='^tmp_root=[$][(]mktemp -d "[$][{]TMPDIR:-/tmp[}]/[A-Za-z0-9_-]+[.]X{6,}"[)]$'
ERREXIT_LINE='^set -[A-Za-z]*e[A-Za-z]*( |$)'
# shellcheck disable=SC2016 # 探す字そのもの。展開させない
ROOT_USE='$tmp_root' ROOT_USE_BRACE='${tmp_root'

# root_form <行>: 根を作る行なら 0
root_form() { [[ $1 =~ $ROOT_LINE ]]; }
# trap_form <行>: 根を消す EXIT の trap の行なら 0
trap_form() { [ "$1" = "trap 'rm -rf \"\$tmp_root\"' EXIT" ] || [ "$1" = "trap 'rm -rf -- \"\$tmp_root\"' EXIT" ]; }

# scan_lines: 標準入力の検査の本文を読み、1 行に 1 件ずつ出す。合った組は `ok <trap の行番号>`、合わない行は `bad <行番号> <種類>`
scan_lines() {
  local line code rest n=0 indented errexit=0 root_seen=0 want_trap=0
  while IFS= read -r line || [ -n "$line" ]; do
    n=$((n + 1))
    code="${line#"${line%%[![:space:]]*}"}"
    code="${code%"${code##*[![:space:]]}"}"
    case "$code" in
      '' | '#'*) continue ;;
    esac
    indented=0
    [ -z "${line%%[![:space:]]*}" ] || indented=1
    if [[ $line =~ $ERREXIT_LINE ]]; then errexit=1; fi
    if [ "$want_trap" -eq 1 ]; then
      want_trap=0
      if ! trap_form "$code"; then
        printf 'bad %s no-trap\n' "$n"
      elif [ "$indented" -eq 1 ]; then
        printf 'bad %s indent\n' "$n"
      else
        printf 'ok %s\n' "$n"
      fi
      continue
    fi
    case "$code" in
      *mktemp*)
        if [ "$root_seen" -eq 1 ]; then
          printf 'bad %s second\n' "$n"
        elif ! root_form "$code"; then
          printf 'bad %s form\n' "$n"
        else
          want_trap=1
          if [ "$indented" -eq 1 ]; then
            printf 'bad %s indent\n' "$n"
          elif [ "$errexit" -eq 0 ]; then
            printf 'bad %s no-errexit\n' "$n"
          fi
        fi
        root_seen=1 # 形の違う 1 つ目の後ろの mktemp も、2 つ目として数える
        ;;
      trap | trap[[:space:]]*) printf 'bad %s extra-trap\n' "$n" ;;
      *)
        rest=${code//"$ROOT_USE"/}
        rest=${rest//"$ROOT_USE_BRACE"/}
        case "$rest" in
          *tmp_root*) printf 'bad %s reassign\n' "$n" ;;
        esac
        ;;
    esac
  done
  [ "$want_trap" -eq 0 ] || printf 'bad %s no-trap\n' "$n"
}
why() {
  # shellcheck disable=SC2016 # 形の見本なので、展開させずにそのまま出す
  case "$1" in
    form) printf '%s' 'mktemp の行が `tmp_root=$(mktemp -d "${TMPDIR:-/tmp}/<名前>.XXXXXX")` の形でない' ;;
    second) printf '%s' 'mktemp の行が 2 つ目 (一時のものは、1 つ目の根の下に作る)' ;;
    no-trap) printf '%s' '根を作った次の行が、その根を消す EXIT の trap でない' ;;
    extra-trap) printf '%s' '根を消す行のほかに trap の行がある' ;;
    indent) printf '%s' '根を作る行か、その trap の行が字下げされている (関数・loop・条件の中に置かない)' ;;
    reassign) printf '%s' '根を作る行と trap の行のほかで、tmp_root を書いている (trap は終了時の値を消す)' ;;
    no-errexit) printf '%s' '根を作る行より前に `set -e` の行が無い (mktemp が失敗しても、空の根のまま進む)' ;;
    *) printf '%s' "scan_lines が知らない種類を出した ($1)" ;;
  esac
}

list_rc=0
list_out=$("$HOOK" --list-checks) || list_rc=$?
checks=$(awk '$1 == "check" || $1 == "link" {print $2}' <<<"$list_out" | sort -u)
if [ "$list_rc" -ne 0 ] || [ -z "$checks" ]; then
  printf '✗ hook の検査の一覧を読めない (rc=%s)\n' "$list_rc" >&2
  exit 1
fi

files=0
roots=0
while IFS= read -r c; do
  rel="tests/issues/$c.sh"
  # 読めるかを先に見る: /bin/bash 3.2 は、読めないファイルからの `while … done <file` を、止まらずに 0 行で終える
  if [ ! -r "$ROOT_DIR/$rel" ] || [ ! -s "$ROOT_DIR/$rel" ]; then
    fail "検査のファイルが無い・読めない・空: $rel"
    continue
  fi
  files=$((files + 1))
  found=$(scan_lines <"$ROOT_DIR/$rel")
  [ -n "$found" ] || continue
  while read -r verdict n what; do
    case "$verdict" in
      ok) roots=$((roots + 1)) ;;
      *) fail "$rel:$n: $(why "$what"): $(sed -n "${n}p" "$ROOT_DIR/$rel")" ;;
    esac
  done <<<"$found"
done <<<"$checks"

if [ "$roots" -eq 0 ]; then
  fail "根を作る行と trap の組が 0 件 (検査が一時のものをやめたのでなければ、行の拾い方が壊れている)"
fi

# 行の形の判定を、答えの分かっている行へ通す (判定が緩むと、上の走査は違反 0 件の緑になる)
while IFS='|' read -r kind want sample; do
  got=bad
  case "$kind" in
    root) ! root_form "$sample" || got=ok ;;
    trap) ! trap_form "$sample" || got=ok ;;
  esac
  [ "$got" = "$want" ] || fail "${kind}_form の判定が期待と違う (want ${want}, got ${got}): $sample"
done <<'SAMPLES'
root|ok|tmp_root=$(mktemp -d "${TMPDIR:-/tmp}/a-b_c.XXXXXX")
root|ok|tmp_root=$(mktemp -d "${TMPDIR:-/tmp}/x.XXXXXXXX")
root|bad|d=$(mktemp -d "${TMPDIR:-/tmp}/a.XXXXXX")
root|bad|tmp_root2=$(mktemp -d "${TMPDIR:-/tmp}/a.XXXXXX")
root|bad|tmp_root=$(mktemp -d)
root|bad|tmp_root=$(mktemp)
root|bad|tmp_root=$(mktemp -d /tmp/ttdl.XXXXXX)
root|bad|tmp_root=$(mktemp -d -t ttdl)
root|bad|tmp_root=$(mktemp -d "$TMPDIR/a.XXXXXX")
root|bad|tmp_root=$(mktemp -d "${TMPDIR:-/var/tmp}/a.XXXXXX")
root|bad|tmp_root=$(mktemp -d "${TMPDIR:-/tmp}/sub/a.XXXXXX")
root|bad|tmp_root=$(mktemp -d "${TMPDIR:-/tmp}/a.XXXXXX" /tmp/b.XXXXXX)
root|bad|tmp_root=$(mktemp -d "${TMPDIR:-/tmp}/a.XXXXXX"); e=$(mktemp -d)
root|bad|tmp_root=$(mktemp -d "${TMPDIR:-/tmp}/a.XXXXXX") || true
root|bad|tmp_root=$(mktemp "${TMPDIR:-/tmp}/a.XXXXXX")
root|bad|local tmp_root=$(mktemp -d "${TMPDIR:-/tmp}/a.XXXXXX")
trap|ok|trap 'rm -rf "$tmp_root"' EXIT
trap|ok|trap 'rm -rf -- "$tmp_root"' EXIT
trap|bad|trap 'rm -rf "$tmp_root"' EXIT INT TERM HUP
trap|bad|trap 'rm -rf "$tmp_root"' TERM
trap|bad|trap 'rm -rf "$other"' EXIT
trap|bad|trap 'rm -rf "$tmp_root" "$e"' EXIT
trap|bad|trap "rm -rf '$tmp_root'" EXIT
trap|bad|trap cleanup EXIT
trap|bad|trap - EXIT
trap|bad|trap 'rm -rf "$tmp_root"' EXIT; trap 'exit 1' TERM
SAMPLES

# 行の並びの判定を、答えの分かっている本文へ通す (本走査と同じ scan_lines)
expect_scan() { # <期待の出力 (行を ; でつなぐ)>。本文は標準入力
  local got
  got=$(scan_lines | tr '\n' ';')
  [ "$got" = "$1" ] || fail "scan_lines の判定が期待と違う (want ${1:-(何も出さない)}, got ${got:-(何も出さない)})"
}
expect_scan 'ok 6;' <<'BODY'
set -euo pipefail
x=1
tmp_root=$(mktemp -d "${TMPDIR:-/tmp}/a.XXXXXX")
  # コメントと空行は、組の間に挟まってよい

trap 'rm -rf "$tmp_root"' EXIT
mkdir "$tmp_root/x" "${tmp_root}/y"
BODY
expect_scan 'ok 3;bad 4 second;' <<'BODY'
set -euo pipefail
tmp_root=$(mktemp -d "${TMPDIR:-/tmp}/a.XXXXXX")
trap 'rm -rf "$tmp_root"' EXIT
e=$(mktemp -d "${TMPDIR:-/tmp}/b.XXXXXX")
BODY
expect_scan 'bad 3 no-trap;bad 4 extra-trap;' <<'BODY'
set -euo pipefail
tmp_root=$(mktemp -d "${TMPDIR:-/tmp}/a.XXXXXX")
mkdir "$tmp_root/x"
trap 'rm -rf "$tmp_root"' EXIT
BODY
expect_scan 'ok 3;bad 4 extra-trap;' <<'BODY'
set -euo pipefail
tmp_root=$(mktemp -d "${TMPDIR:-/tmp}/a.XXXXXX")
trap 'rm -rf "$tmp_root"' EXIT
trap 'exit 1' TERM
BODY
# trap の後ろがタブでも、別の trap として数える
expect_scan 'ok 3;bad 4 extra-trap;' <<<$'set -euo pipefail\ntmp_root=$(mktemp -d "${TMPDIR:-/tmp}/a.XXXXXX")\ntrap \'rm -rf "$tmp_root"\' EXIT\ntrap\t\'exit 1\' TERM'
expect_scan 'bad 2 no-trap;' <<'BODY'
set -euo pipefail
tmp_root=$(mktemp -d "${TMPDIR:-/tmp}/a.XXXXXX")
BODY
expect_scan 'bad 2 form;bad 3 extra-trap;bad 4 second;' <<'BODY'
set -euo pipefail
tmp_root=$(mktemp -d)
trap 'rm -rf "$tmp_root"' EXIT
e=$(mktemp -d "${TMPDIR:-/tmp}/b.XXXXXX")
BODY
expect_scan 'bad 3 indent;bad 4 indent;' <<'BODY'
set -euo pipefail
new_root() {
  tmp_root=$(mktemp -d "${TMPDIR:-/tmp}/a.XXXXXX")
  trap 'rm -rf "$tmp_root"' EXIT
}
new_root
BODY
expect_scan 'ok 3;bad 4 reassign;bad 6 reassign;' <<'BODY'
set -euo pipefail
tmp_root=$(mktemp -d "${TMPDIR:-/tmp}/a.XXXXXX")
trap 'rm -rf "$tmp_root"' EXIT
for tmp_root in done pending; do
  mkdir "$tmp_root"
  read -r tmp_root
done
BODY
expect_scan 'bad 2 no-errexit;ok 3;' <<'BODY'
set -uo pipefail
tmp_root=$(mktemp -d "${TMPDIR:-/tmp}/a.XXXXXX")
trap 'rm -rf "$tmp_root"' EXIT
BODY
# 関数の中の `set -e` は、検査の頭の `set -e` に数えない
expect_scan 'bad 4 no-errexit;ok 5;' <<'BODY'
strict() {
  set -e
}
tmp_root=$(mktemp -d "${TMPDIR:-/tmp}/a.XXXXXX")
trap 'rm -rf "$tmp_root"' EXIT
BODY
expect_scan '' <<'BODY'
echo '一時のものを持たない検査'
BODY

if [ "$fails" -eq 0 ]; then
  pass "hook の検査 ${files} 本: 一時の根 ${roots} 組が TMPDIR の下に作られ、次の行の EXIT の trap で消える (ほかに mktemp と trap の行は無い)"
  exit 0
fi
# shellcheck disable=SC2016 # 直し方の見本として、展開させずにそのまま出す
printf '直し方: 一時のものは根 1 つの下に作る。根は `tmp_root=$(mktemp -d "${TMPDIR:-/tmp}/<名前>.XXXXXX")`、その次の行は `trap '\''rm -rf "$tmp_root"'\'' EXIT`。どちらも字下げしない (理由はこのファイルの冒頭)\n' >&2
exit 1
