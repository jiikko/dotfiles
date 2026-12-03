#!/usr/bin/env bash
# skill の README / SKILL.md に書いた `git sparse-checkout set` の一覧が、取り出したものをビルドするのに足りるかを見る (make test-skill-sparse-checkout)。
#
# なぜ: 一覧に挙げた src/<m>/ の go.mod が replace (`=> ../<dir>`) で別の dir を使うと、その dir も取り出さないと初回のビルドが
# `replace ... directory does not exist` で落ちる。dotfiles の中では全部の dir が揃っているので、一覧の漏れはどの検査にも出ない。
#
# 見るもの:
#   1. 一覧の各パスが repo に在る (rename・削除で古くなった一覧を止める)
#   2. 一覧の入口 bin/<x> に src/<x>/go.mod があるなら、/src/<x>/ が一覧に在る (入口がビルドする本体)
#   3. 一覧の src/<m>/ のうち go.mod を持つものについて、replace を辿った先の dir (src/<dir>/) が全部一覧に在る
# 🚨 一覧は、行頭 (空白の後) が git のコマンドの `sparse-checkout set` の行と、行末の `\` で続く行だけを読む。
#    `#` の後・`&&` `;` `|` の後は一覧に入れず、引用符は外す。git のコマンドの形 (`git ... sparse-checkout set`) なのに行頭が git でない行
#    (プロンプト付き・`cd … &&` の後・文中のコード) は読めないので失敗にする (git の付かない文中の言及は見ない)。
#    set が 2 つあれば別々の一覧として見る。読んだ一覧が 0 件・src/ の項目が 0 件なら失敗にする (書き方が変わって読めなくなったのを緑にしない)。
# 検出しない形: go.mod 以外の理由で要るファイル (入口のスクリプトが source する bin/lib の別のファイルなど)・一覧に余計に挙げた dir・
#   src/<m>/ の下のサブディレクトリだけを挙げた一覧 (go.mod の検査が掛からない)・名前が src/ の dir と違う入口・
#   別の書き方 (`sparse-checkout add`・cone の一覧・変数に入れた一覧)。
set -uo pipefail
unset CDPATH
export LC_ALL=C

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
root=${1:-$ROOT_DIR}
fail() { printf '✗ %s\n' "$1"; exit 1; }
# shellcheck source=scripts/lib/go_mod_replace.sh
. "$ROOT_DIR/scripts/lib/go_mod_replace.sh" || fail "scripts/lib/go_mod_replace.sh を読めない"

SET_RE='^[[:space:]]*git[[:space:]].*sparse-checkout[[:space:]]+set([[:space:]]|$)'

# sparse_entries <file>: `sparse-checkout set` の一覧のパスを 1 行ずつ出す (--no-cone などの flag は除く)。一覧ごとに先頭へ「--」の行を出す
sparse_entries() {
  awk -v re="$SET_RE" '
    !on && $0 ~ re { on = 1; print "--"; line = $0; sub(/.*sparse-checkout[[:space:]]+set/, "", line) }
    !on { next }
    {
      if (!started) { started = 1 } else { line = $0 }
      sub(/#.*/, "", line)
      cont = (line ~ /\\[[:space:]]*$/)
      sub(/\\[[:space:]]*$/, "", line)
      if (match(line, /&&|\|\||[;|]/)) { line = substr(line, 1, RSTART - 1); cont = 0 }
      gsub(/["\047]/, "", line)
      n = split(line, a, /[[:space:]]+/)
      for (i = 1; i <= n; i++) if (a[i] != "" && a[i] !~ /^-/) print a[i]
      if (!cont) { on = 0; started = 0 }
    }
  ' "$1"
}

# check_block <文書> <一覧 (1 行 1 パス)>: 1 つの set の一覧を見て、見つけた漏れの数を bad に足す
check_block() {
  local rel=$1 e p x dep listed=" " mods=""
  while IFS= read -r e; do
    [ -n "$e" ] || continue
    p=${e#/}; p=${p%/}
    if [ ! -e "$root/$p" ]; then
      printf '✗ %s: sparse の一覧の %s が repo に無い\n' "$rel" "$e"; bad=$((bad + 1))
    fi
    case "$p" in
      src/*/*) ;;
      src/*) listed="$listed${p#src/} "; nsrc=$((nsrc + 1)); [ ! -f "$root/$p/go.mod" ] || mods="$mods ${p#src/}" ;;
    esac
  done <<< "$2"
  while IFS= read -r e; do
    p=${e#/}; p=${p%/}
    case "$p" in bin/*/*|bin/) continue ;; bin/*) ;; *) continue ;; esac
    x=${p#bin/}
    [ -f "$root/src/$x/go.mod" ] || continue
    case "$listed" in *" $x "*) continue ;; esac
    printf '✗ %s: sparse の一覧に /src/%s/ が無い (入口の /bin/%s がビルドする本体)\n' "$rel" "$x" "$x"; bad=$((bad + 1))
    mods="$mods $x"
  done <<< "$2"
  [ -n "$mods" ] || { printf '✗ %s: sparse の一覧に go.mod を持つ src/<m>/ が無い (読み違いを疑う)\n' "$rel"; bad=$((bad + 1)); return; }
  # shellcheck disable=SC2086 # mods は空白区切りの module の dir
  while IFS= read -r dep; do
    [ -n "$dep" ] || continue
    if [ "$dep" = "__OUTSIDE_SRC__" ]; then
      printf '✗ %s: 一覧の module の go.mod が src/ の外を replace で指している\n' "$rel"; bad=$((bad + 1)); continue
    fi
    case "$listed" in *" $dep "*) continue ;; esac
    printf '✗ %s: sparse の一覧に /src/%s/ が無い (一覧の module が go.mod の replace で使う。無いと初回のビルドが落ちる)\n' "$rel" "$dep"
    bad=$((bad + 1))
  done < <(go_mod_replace_closure "$root/src" $mods)
}

# 一覧として読めない書き方 (プロンプト・cd && の後・行内のコード) の set の行も拾い、下で落とす
CMD_RE='git[[:space:]].*sparse-checkout[[:space:]]+set([[:space:]]|$)'
files=$(grep -rlE "$CMD_RE" "$root/_claude/skills" --include=README.md --include=SKILL.md) \
  || fail "_claude/skills の下に sparse-checkout set を書いた文書が 0 件 (読む場所か書き方が変わった)"

bad=0 nfiles=0 nsrc=0
while IFS= read -r f; do
  [ -n "$f" ] || continue
  nfiles=$((nfiles + 1))
  rel=${f#"$root"/}
  unread=$(awk -v re="$SET_RE" -v cmd="$CMD_RE" '$0 ~ cmd && $0 !~ re { print FNR ": " $0 }' "$f")
  if [ -n "$unread" ]; then
    printf '✗ %s: 行頭が git でない set の行は一覧として読めない (コマンドを行頭に置いた別の行にする):\n%s\n' "$rel" "$unread"; bad=$((bad + 1))
  fi
  entries=$(sparse_entries "$f")
  [ -n "$entries" ] || { printf '✗ %s: sparse-checkout set の一覧を読めない\n' "$rel"; bad=$((bad + 1)); continue; }
  # 一覧ごとに見る。最後の行の後にも区切りを足して、最後の一覧を流す
  block=""
  while IFS= read -r e; do
    if [ "$e" = "--" ]; then
      [ -z "$block" ] || check_block "$rel" "$block"
      block=""
    else
      block="$block$e
"
    fi
  done <<< "$entries
--"
done <<< "$files"

[ "$nfiles" -gt 0 ] || fail "検査した文書が 0 件"
[ "$nsrc" -gt 0 ] || fail "sparse の一覧の src/ の項目が 0 件 (読み違いを疑う)"
if [ "$bad" -gt 0 ]; then
  printf '  直し方: 上の行ごとに直す (抜けた dir は sparse-checkout set の一覧に /src/<dir>/ を足す)\n'
  exit 1
fi
printf '✓ skill の sparse checkout の一覧 %d 件は、一覧の module が replace で使う dir を全部含む (src/ の項目 %d 件)\n' "$nfiles" "$nsrc"
