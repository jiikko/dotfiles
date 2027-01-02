#!/usr/bin/env bash
# githooks/pre-push が回す検査 (`--list-checks` の check と link の行) が、一時のものを TMPDIR の下の根 1 つにまとめ、その根を EXIT の trap で消すことを字面で固定する。
# test-scope: reads githooks tests/issues
#
# 固定する形 (検査 1 本につき 1 組。一時のものを持たない検査は、どちらの行も持たない):
#   <変数>=$(mktemp -d "${TMPDIR:-/tmp}/<名前>.XXXXXX")
#   trap 'rm -rf "$<変数>"' EXIT
#
# TMPDIR の下に作る理由: hook を途中で止めると、検査の作った一時 dir が残ることがある (mktemp が dir を作ってから次の行の trap が張られるまでに止まる・
# 親の検査が死んだ後に mktemp の子が dir を作る)。どちらも検査の中の行の順では塞げない。make の runner はテストごとに使い捨ての TMPDIR を配って
# 最後に消すので、TMPDIR の下に作っていれば、残った分も消える。引数の無い mktemp と `-t` は macOS で TMPDIR を見ず、/tmp を直に書いた template は
# runner の配る置き場の外に作る。
# 根を 1 つにする理由: 根の外に作ったもの (2 つ目の mktemp) は、trap に入れ忘れると、途中で止められたときに必ず残る。mktemp の回数だけ、上の 2 つの残り方も増える。
# trap をこの 1 行だけにする理由: exit しない handler を TERM などへ張ると、hook に止められた検査が死なずに続きを走る (EXIT の trap は、bash が
# TERM・INT・HUP で死ぬ前にも走る)。EXIT の trap は 1 つしか持てないので、後ろに別の trap の行を書くと、根を消す行が置き換わる。
# 在ない TMPDIR を /tmp へ読み替える形にしない: 検査は mktemp の失敗で落ち、hook がその文を出して push を止める。知らせずに別の場所へ作ると、
# 壊れた TMPDIR に気づく機会が無くなる。
#
# 止めるのは、よくある書き方 (`$(mktemp -d)`・`/tmp/x.XXXXXX`・2 つ目の mktemp・合図への trap) をうっかり足す形。わざと抜ける書き方は相手にしない。
# 見ないもの: mktemp を通さずに根の外へ作るもの (mkdir・リダイレクト)・検査が起こす (読み込む) 別のスクリプトの中・検査が自分で TMPDIR を書き換える形・
# コメントの行・行の途中から始まる trap。
# 厳しく落とすもの: コードの行に `mktemp` の字があれば、呼び出しとして数える (メッセージや heredoc の中の字でも。字面では見分けられない)。
set -euo pipefail
unset CDPATH

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
HOOK="$ROOT_DIR/githooks/pre-push"

fails=0
pass() { printf '✓ %s\n' "$1"; }
fail() { printf '✗ %s\n' "$1" >&2; fails=$((fails + 1)); }

ROOT_LINE='^([A-Za-z_][A-Za-z0-9_]*)=[$][(]mktemp -d "[$][{]TMPDIR:-/tmp[}]/[A-Za-z0-9_-]+[.]X{6,}"[)]$'

# root_form <行>: 根を作る行なら 0 を返し、変数の名前を REPLY に入れる
root_form() {
  REPLY=""
  [[ $1 =~ $ROOT_LINE ]] || return 1
  REPLY=${BASH_REMATCH[1]}
}
# trap_form <変数> <行>: その変数の根を消す EXIT の trap の行なら 0
trap_form() { [ "$2" = "trap 'rm -rf \"\$$1\"' EXIT" ] || [ "$2" = "trap 'rm -rf -- \"\$$1\"' EXIT" ]; }

# scan_lines: 標準入力の検査の本文を読み、1 行に 1 件ずつ出す。合った組は `ok <trap の行番号> <変数>`、合わない行は `bad <行番号> <種類>`
scan_lines() {
  local line code n=0 root_var="" want_trap=0
  while IFS= read -r line || [ -n "$line" ]; do
    n=$((n + 1))
    code="${line#"${line%%[![:space:]]*}"}"
    code="${code%"${code##*[![:space:]]}"}"
    case "$code" in
      '' | '#'*) continue ;;
    esac
    if [ "$want_trap" -eq 1 ]; then
      want_trap=0
      if trap_form "$root_var" "$code"; then printf 'ok %s %s\n' "$n" "$root_var"; else printf 'bad %s no-trap\n' "$n"; fi
      continue
    fi
    case "$code" in
      *mktemp*)
        if [ -n "$root_var" ]; then
          printf 'bad %s second\n' "$n"
        elif root_form "$code"; then
          root_var=$REPLY
          want_trap=1
        else
          printf 'bad %s form\n' "$n"
          root_var='?' # 形の違う 1 つ目の後ろの mktemp も、2 つ目として数える
        fi
        ;;
      'trap '*) printf 'bad %s extra-trap\n' "$n" ;;
    esac
  done
  [ "$want_trap" -eq 0 ] || printf 'bad %s no-trap\n' "$n"
}
why() {
  # shellcheck disable=SC2016 # form の文は形の見本なので、展開させずにそのまま出す
  case "$1" in
    form) printf '%s' 'mktemp の行が `<変数>=$(mktemp -d "${TMPDIR:-/tmp}/<名前>.XXXXXX")` の形でない' ;;
    second) printf '%s' 'mktemp の行が 2 つ目 (一時のものは、1 つ目の根の下に作る)' ;;
    no-trap) printf '%s' '根を作った次の行が、その根を消す EXIT の trap でない' ;;
    extra-trap) printf '%s' '根を消す行のほかに trap の行がある' ;;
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
    trap) ! trap_form d "$sample" || got=ok ;;
  esac
  [ "$got" = "$want" ] || fail "${kind}_form の判定が期待と違う (want ${want}, got ${got}): $sample"
done <<'SAMPLES'
root|ok|d=$(mktemp -d "${TMPDIR:-/tmp}/a-b_c.XXXXXX")
root|ok|tmp_root=$(mktemp -d "${TMPDIR:-/tmp}/x.XXXXXXXX")
root|bad|d=$(mktemp -d)
root|bad|f=$(mktemp)
root|bad|d=$(mktemp -d /tmp/ttdl.XXXXXX)
root|bad|d=$(mktemp -d -t ttdl)
root|bad|d=$(mktemp -d "$TMPDIR/a.XXXXXX")
root|bad|d=$(mktemp -d "${TMPDIR:-/var/tmp}/a.XXXXXX")
root|bad|d=$(mktemp -d "${TMPDIR:-/tmp}/sub/a.XXXXXX")
root|bad|d=$(mktemp -d "${TMPDIR:-/tmp}/a.XXXXXX" /tmp/b.XXXXXX)
root|bad|d=$(mktemp -d "${TMPDIR:-/tmp}/a.XXXXXX"); e=$(mktemp -d)
root|bad|d=$(mktemp -d "${TMPDIR:-/tmp}/a.XXXXXX") || true
root|bad|f=$(mktemp "${TMPDIR:-/tmp}/a.XXXXXX")
root|bad|local d=$(mktemp -d "${TMPDIR:-/tmp}/a.XXXXXX")
trap|ok|trap 'rm -rf "$d"' EXIT
trap|ok|trap 'rm -rf -- "$d"' EXIT
trap|bad|trap 'rm -rf "$d"' EXIT INT TERM HUP
trap|bad|trap 'rm -rf "$d"' TERM
trap|bad|trap 'rm -rf "$other"' EXIT
trap|bad|trap 'rm -rf "$d" "$e"' EXIT
trap|bad|trap "rm -rf '$d'" EXIT
trap|bad|trap cleanup EXIT
trap|bad|trap - EXIT
trap|bad|trap 'rm -rf "$d"' EXIT; trap 'exit 1' TERM
SAMPLES

# 行の並びの判定を、答えの分かっている本文へ通す (本走査と同じ scan_lines)
expect_scan() { # <期待の出力 (行を ; でつなぐ)>。本文は標準入力
  local got
  got=$(scan_lines | tr '\n' ';')
  [ "$got" = "$1" ] || fail "scan_lines の判定が期待と違う (want ${1:-(何も出さない)}, got ${got:-(何も出さない)})"
}
expect_scan 'ok 5 d;' <<'BODY'
x=1
d=$(mktemp -d "${TMPDIR:-/tmp}/a.XXXXXX")
  # コメントと空行は、組の間に挟まってよい

trap 'rm -rf "$d"' EXIT
BODY
expect_scan 'ok 2 d;bad 3 second;' <<'BODY'
d=$(mktemp -d "${TMPDIR:-/tmp}/a.XXXXXX")
trap 'rm -rf "$d"' EXIT
e=$(mktemp -d "${TMPDIR:-/tmp}/b.XXXXXX")
BODY
expect_scan 'bad 2 no-trap;bad 3 extra-trap;' <<'BODY'
d=$(mktemp -d "${TMPDIR:-/tmp}/a.XXXXXX")
mkdir "$d/x"
trap 'rm -rf "$d"' EXIT
BODY
expect_scan 'ok 2 d;bad 3 extra-trap;' <<'BODY'
d=$(mktemp -d "${TMPDIR:-/tmp}/a.XXXXXX")
trap 'rm -rf "$d"' EXIT
trap 'exit 1' TERM
BODY
expect_scan 'bad 1 no-trap;' <<'BODY'
d=$(mktemp -d "${TMPDIR:-/tmp}/a.XXXXXX")
BODY
expect_scan 'bad 1 form;bad 2 extra-trap;bad 3 second;' <<'BODY'
d=$(mktemp -d)
trap 'rm -rf "$d"' EXIT
e=$(mktemp -d "${TMPDIR:-/tmp}/b.XXXXXX")
BODY
expect_scan '' <<'BODY'
echo '一時のものを持たない検査'
BODY

if [ "$fails" -eq 0 ]; then
  pass "hook の検査 ${files} 本: 一時の根 ${roots} 組が TMPDIR の下に作られ、次の行の EXIT の trap で消える (ほかに mktemp と trap の行は無い)"
  exit 0
fi
# shellcheck disable=SC2016 # 直し方の見本として、展開させずにそのまま出す
printf '直し方: 一時のものは根 1 つの下に作る。根は `<変数>=$(mktemp -d "${TMPDIR:-/tmp}/<名前>.XXXXXX")`、その次の行は `trap '\''rm -rf "$<変数>"'\'' EXIT` (理由はこのファイルの冒頭)\n' >&2
exit 1
