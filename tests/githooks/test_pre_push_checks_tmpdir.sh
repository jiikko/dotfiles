#!/usr/bin/env bash
# githooks/pre-push が回す検査 (`--list-checks` の check と link の行) が、一時 dir・ファイルを TMPDIR の下に作り、trap を EXIT だけに張ることを字面で固定する。
# test-scope: reads githooks tests/issues
#
# なぜ: hook を途中で止めると、検査の作った一時 dir が残ることがある (mktemp が dir を作ってから次の行の trap が張られるまでに止まる・
# 親の検査が死んだ後に mktemp の子が dir を作る)。どちらも検査の中の行の順では塞げない。
# make の runner はテストごとに使い捨ての TMPDIR を配って最後に消すので、検査が TMPDIR の下に作っていれば、残った分も消える。
# 引数の無い mktemp と `-t` は macOS で TMPDIR を見ず、/tmp を直に書いた template は runner の配る置き場の外に作る。
# trap に exit しない handler を TERM などへ張ると、hook に止められた検査が死なずに続きを走る。EXIT の trap は、bash が
# TERM・INT・HUP で死ぬ前にも走る。
#
# 止めるのは、よくある書き方 (`$(mktemp -d)`・`/tmp/x.XXXXXX`) をうっかり足す形。わざと抜ける書き方は相手にしない。
# 見ないもの: mktemp を通さずに作る一時ファイル・検査が起こす (読み込む) 別のスクリプトの中・検査が自分で TMPDIR を書き換える形・
# コメントの行・行の途中から始まる trap。
# 厳しく落とすもの: `mktemp` の字が 2 回以上ある行 (2 つ目が呼び出しか、メッセージの中の字かを、字面では決められない)。
set -euo pipefail
unset CDPATH

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
HOOK="$ROOT_DIR/githooks/pre-push"

fails=0
pass() { printf '✓ %s\n' "$1"; }
fail() { printf '✗ %s\n' "$1" >&2; fails=$((fails + 1)); }

MKTEMP_OK='mktemp( -d)? "[$][{]TMPDIR:-/tmp[}]/[A-Za-z0-9_-]+[.]X{6,}"[)]'
TRAP_OK="^trap ('[^']*'|\"[^\"]*\"|-|[A-Za-z_][A-Za-z0-9_]*) EXIT( +#.*)?\$"

mktemp_templated() { [[ $1 =~ $MKTEMP_OK ]]; }
mktemp_once() {
  local rest=${1//mktemp/}
  [ $(((${#1} - ${#rest}) / 6)) -eq 1 ]
}
mktemp_form() { mktemp_templated "$1" && mktemp_once "$1"; }
trap_form() { [[ $1 =~ $TRAP_OK ]]; }

list_rc=0
list_out=$("$HOOK" --list-checks) || list_rc=$?
checks=$(awk '$1 == "check" || $1 == "link" {print $2}' <<<"$list_out" | sort -u)
if [ "$list_rc" -ne 0 ] || [ -z "$checks" ]; then
  printf '✗ hook の検査の一覧を読めない (rc=%s)\n' "$list_rc" >&2
  exit 1
fi

files=0
mktemp_sites=0
trap_sites=0
while IFS= read -r c; do
  rel="tests/issues/$c.sh"
  # 読めるかを先に見る: /bin/bash 3.2 は、読めないファイルからの `while … done <file` を、止まらずに 0 行で終える
  if [ ! -r "$ROOT_DIR/$rel" ] || [ ! -s "$ROOT_DIR/$rel" ]; then
    fail "検査のファイルが無い・読めない・空: $rel"
    continue
  fi
  files=$((files + 1))
  n=0
  while IFS= read -r line || [ -n "$line" ]; do
    n=$((n + 1))
    code="${line#"${line%%[![:space:]]*}"}"
    code="${code%"${code##*[![:space:]]}"}"
    case "$code" in
      '#'*) continue ;;
    esac
    case "$code" in
      *mktemp*)
        mktemp_sites=$((mktemp_sites + 1))
        if ! mktemp_templated "$code"; then
          fail "$rel:$n: mktemp の引数が、TMPDIR の下の template 1 つだけでない: $code"
        elif ! mktemp_once "$code"; then
          fail "$rel:$n: mktemp の字が 1 行に 2 回以上ある (メッセージやコメントの中の字なら言い換え、呼び出しなら行を分ける): $code"
        fi
        ;;
    esac
    case "$code" in
      'trap '*)
        trap_sites=$((trap_sites + 1))
        trap_form "$code" || fail "$rel:$n: trap の相手が EXIT だけでない: $code"
        ;;
    esac
  done <"$ROOT_DIR/$rel"
done <<<"$checks"

if [ "$mktemp_sites" -eq 0 ] || [ "$trap_sites" -eq 0 ]; then
  fail "mktemp の行が ${mktemp_sites} 件・trap の行が ${trap_sites} 件 (検査が mktemp と trap をやめたのでなければ、行の拾い方が壊れている)"
fi

# 判定の関数を、答えの分かっている行へ通す (形の判定が緩むと、上の走査は違反 0 件の緑になる)
while IFS='|' read -r kind want sample; do
  got=ok
  "${kind}_form" "$sample" || got=bad
  [ "$got" = "$want" ] || fail "${kind}_form の判定が期待と違う (want ${want}, got ${got}): $sample"
done <<'SAMPLES'
mktemp|ok|d=$(mktemp -d "${TMPDIR:-/tmp}/a-b_c.XXXXXX")
mktemp|ok|f="$(mktemp "${TMPDIR:-/tmp}/list.XXXXXXXX")" || exit 1
mktemp|bad|d=$(mktemp -d)
mktemp|bad|f=$(mktemp)
mktemp|bad|d=$(mktemp -d /tmp/ttdl.XXXXXX)
mktemp|bad|d=$(mktemp -d -t ttdl)
mktemp|bad|d=$(mktemp -d "$TMPDIR/a.XXXXXX")
mktemp|bad|d=$(mktemp -d "${TMPDIR:-/var/tmp}/a.XXXXXX")
mktemp|bad|d=$(mktemp -d "${TMPDIR:-/tmp}/sub/a.XXXXXX")
mktemp|bad|d=$(mktemp -d "${TMPDIR:-/tmp}/a.XXXXXX" /tmp/b.XXXXXX)
mktemp|bad|d=$(mktemp -d "${TMPDIR:-/tmp}/a.XXXXXX"); e=$(mktemp -d)
mktemp|bad|d=$(mktemp -d "${TMPDIR:-/tmp}/a.XXXXXX") || { echo "mktemp -d 失敗"; exit 1; }
trap|ok|trap 'rm -rf "$d" ${f:+"$f"}' EXIT
trap|ok|trap "rm -rf '$d'" EXIT
trap|ok|trap cleanup EXIT
trap|ok|trap - EXIT
trap|ok|trap 'rm -rf "$d"' EXIT  # 後片付け
trap|bad|trap 'rm -rf "$d"' EXIT INT TERM HUP
trap|bad|trap 'rm -rf "$d"' TERM
trap|bad|trap cleanup INT EXIT
trap|bad|trap 'rm -rf "$d"' EXIT; trap 'exit 1' TERM
trap|bad|trap "rm -rf '$d'" TERM; trap "rm -rf '$d'" EXIT
SAMPLES

if [ "$fails" -eq 0 ]; then
  pass "hook の検査 ${files} 本: mktemp の行 ${mktemp_sites} 件が TMPDIR の下の template を持ち、trap の行 ${trap_sites} 件が EXIT だけに張る"
  exit 0
fi
# shellcheck disable=SC2016 # 直し方の見本として、展開させずにそのまま出す
printf '直し方: mktemp は `mktemp [-d] "${TMPDIR:-/tmp}/<名前>.XXXXXX"` と書く。trap は EXIT だけに張る (理由はこのファイルの冒頭)\n' >&2
exit 1
