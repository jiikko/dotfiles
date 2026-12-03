#!/usr/bin/env bash
# go_module_consumers.sh — src/ の共有 module (や その中の package) を使う module・package を、.go の import と go.mod から出す。
#
# 共有 module の README / CLAUDE.md に利用者の一覧を手で書くと、取り込む側が増えても誰も直さずに漏れる。
# 文書には一覧を書かず、この道具を指す。
#
# 🚨 import は go list ではなく .go の import 宣言を字句で読む: go list は今の GOOS と build tag に合うファイルしか見ず
#    (`//go:build norace` などのテストを落とす)、module の依存の解決も要る。
#    コメント (// と /* */。cgo の前文を含む) を落としてから読み、最初の func / type / var / const より後は読まない
#    (テストの中の Go のソースの文字列に書いた import を拾わないため)。
#    検出しない形: import より前に置いた文字列の中の /* や // (Go の文法では import の前に文字列は来ない)・gofmt していないソースの
#    1 行に詰めた import (`import ("x")`・`;` で並べた import)。
set -euo pipefail
unset CDPATH
export LC_ALL=C

usage() {
  cat <<'EOF'
使い方: scripts/go_module_consumers.sh [-p] [--root <repo>] <dir>[/<package のパス>]

  <dir>                 src/<dir>/go.mod の module。例: tuikit・subproc・ctxwait
  <dir>/<package のパス>  その module の中の package。例: tuikit/hintfit・subproc/boundarycheck
  -p                    module ではなく package (src/ からのパス) の単位で出す。同じ module の中の package も出す
                        例: -p doctor/internal/displaycheck
  --root <repo>         repo の root (テスト用。指定しなければこのスクリプトの repo)

出力 (見出しごとに 1 行。無ければ「(なし)」):
  本番コードで import          _test.go 以外のファイルが import する
  テストだけで import          _test.go だけが import する
  go.mod にだけ持つ            import はしないが、go.mod の replace か require に持つ (推移的な依存のため。-p を付けず module 全体を渡したときだけ)
  replace せず require だけ    go.mod に replace が無く、require の版で取る (疑似バージョン。-p を付けず module 全体を渡したときだけ)
import は対象の package と、その下の package を数える。対象の module 自身は数えない (-p のときは数える)。
rc: 0 出せた (0 件を含む) / 2 使い方の誤り・対象が無い
EOF
}

die() { printf '✗ %s\n' "$1" >&2; exit 2; }

per_package=0
root=""
target=""
while [ "$#" -gt 0 ]; do
  case "$1" in
    -h|--help) usage; exit 0 ;;
    -p) per_package=1; shift ;;
    --root) [ "$#" -ge 2 ] || die "--root に値が無い"; root=$2; shift 2 ;;
    -*) usage >&2; die "知らない引数: $1" ;;
    *) [ -z "$target" ] || die "対象は 1 つだけ渡す: $target $1"; target=$1; shift ;;
  esac
done
[ -n "$target" ] || { usage >&2; die "対象が無い"; }
[ -n "$root" ] || root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
src="$root/src"
# shellcheck source=scripts/lib/go_mod_replace.sh
. "$(dirname "${BASH_SOURCE[0]}")/lib/go_mod_replace.sh"

target=${target%/}
dir=${target%%/*}
sub=""
[ "$target" = "$dir" ] || sub=${target#*/}
[ -f "$src/$dir/go.mod" ] || die "src/$dir/go.mod が無い"
[ -z "$sub" ] || [ -d "$src/$dir/$sub" ] || die "src/$dir/$sub が無い"
# 対象を持つ module: src/<dir>/ の中の入れ子の module (third_party の代わりなど) なら、その go.mod の module の名前で探す
moddir=$dir
rest=$sub
probe=$sub
while [ -n "$probe" ]; do
  if [ -f "$src/$dir/$probe/go.mod" ]; then
    moddir="$dir/$probe"
    rest=${sub#"$probe"}; rest=${rest#/}
    break
  fi
  case "$probe" in */*) probe=${probe%/*} ;; *) probe="" ;; esac
done
modpath=$(awk '$1 == "module" { gsub(/"/, "", $2); print $2; exit }' "$src/$moddir/go.mod")
[ -n "$modpath" ] || die "src/$moddir/go.mod から module の名前を読めない"
want=$modpath
[ -z "$rest" ] || want="$modpath/$rest"

# src/*/ の中にある別の module (third_party の代わりの module など) は、その module のファイルとして数えない
nested=$(find "$src" -mindepth 3 -name go.mod -not -path '*/testdata/*' -exec dirname {} \; | sed "s#^$src/##")

# go_files: 数える .go を src/ からの相対で出す。go が読まない dir (testdata・_ と . で始まる dir・vendor) は除く
go_files() {
  (cd "$src" && find . \
      \( -path '*/testdata/*' -o -path '*/vendor/*' -o -path '*/_*' -o -path '*/.*/*' \) -prune -o -name '*.go' -print) |
    sed 's#^\./##' | while IFS= read -r f; do
      local n skip=0
      for n in $nested; do case "$f" in "$n"/*) skip=1; break ;; esac; done
      [ "$skip" -eq 1 ] || [ ! -f "$src/${f%%/*}/go.mod" ] || printf '%s\0' "$f"
    done
}

# 1 行に「ファイル<TAB>import のパス」を出す
# shellcheck disable=SC2016 # awk のプログラム。バッククォートは Go の raw string の import を読むため
imports=$(go_files | (cd "$src" && xargs -0 awk '
  FNR == 1 { inblk = 0; stop = 0; incom = 0 }
  stop { next }
  {
    # コメントを落とした行を作る (/* */ は行をまたぐ)
    raw = $0; line = ""
    while (raw != "") {
      if (incom) {
        i = index(raw, "*/"); if (i == 0) { raw = ""; break }
        raw = substr(raw, i + 2); incom = 0; continue
      }
      b = index(raw, "/*"); l = index(raw, "//")
      if (l > 0 && (b == 0 || l < b)) { line = line substr(raw, 1, l - 1); raw = ""; break }
      if (b == 0) { line = line raw; raw = ""; break }
      line = line substr(raw, 1, b - 1); raw = substr(raw, b + 2); incom = 1
    }
  }
  line ~ /^(func|type|var|const)[[:space:](]/ { stop = 1; next }
  line ~ /^import[[:space:]]*\(/ { inblk = 1; next }
  inblk && line ~ /^[[:space:]]*\)/ { inblk = 0; next }
  inblk || line ~ /^import[[:space:]]/ {
    if (match(line, /"[^"]+"/) || match(line, /`[^`]+`/)) print FILENAME "\t" substr(line, RSTART + 1, RLENGTH - 2)
  }
'))

hits=$(printf '%s\n' "$imports" | awk -F'\t' -v w="$want" '$2 == w || index($2, w "/") == 1 { print $1 }')

# unit_of <file>: 数える単位 (module の dir か、package の dir)
unit_of() {
  if [ "$per_package" -eq 1 ]; then dirname "$1"; else printf '%s\n' "${1%%/*}"; fi
}

prod=" " test=" "
while IFS= read -r f; do
  [ -n "$f" ] || continue
  u=$(unit_of "$f")
  if [ "$per_package" -eq 1 ]; then
    [ "$u" != "$dir${sub:+/$sub}" ] || continue
  else
    [ "$moddir" != "$dir" ] || [ "$u" != "$dir" ] || continue # 入れ子の module は外側の module から使われる
  fi
  case "$f" in
    *_test.go) case "$test" in *" $u "*) ;; *) test="$test$u " ;; esac ;;
    *) case "$prod" in *" $u "*) ;; *) prod="$prod$u " ;; esac ;;
  esac
done <<< "$hits"
test_only=" "
for u in $test; do case "$prod" in *" $u "*) ;; *) test_only="$test_only$u " ;; esac; done

show() { # show <見出し> <空白区切りの一覧>
  local list
  # shellcheck disable=SC2086 # 空白区切りの一覧を語に分ける
  list=$(printf '%s\n' $2 | sort | tr '\n' ' ' | sed 's/ $//')
  printf '%s: %s\n' "$1" "${list:-(なし)}"
}

printf '%s (src/%s) を使う%s\n' "$want" "$dir${sub:+/$sub}" "$([ "$per_package" -eq 1 ] && echo ' package' || echo ' module')"
show '本番コードで import' "$prod"
show 'テストだけで import' "$test_only"

if [ "$per_package" -eq 0 ] && [ -z "$sub" ]; then
  modonly=" " requireonly=" "
  for gm in "$src"/*/go.mod; do
    m=$(basename "$(dirname "$gm")")
    [ "$m" != "$dir" ] || continue
    has_replace=0 has_require=0
    if go_mod_replace_dirs "$gm" | awk -v d="$dir" '$0 == d { f = 1 } END { exit !f }'; then has_replace=1; fi
    if awk -v w="$modpath" '
         /^require[[:space:]]*\(/ { inblk = 1; next }
         inblk && /^[[:space:]]*\)/ { inblk = 0; next }
         { line = $0; gsub(/"/, "", line)
           if (!inblk) { if (line !~ /^require[[:space:]]/) next; sub(/^require[[:space:]]+/, "", line) }
           split(line, a, /[[:space:]]+/); if (a[1] == "") { a[1] = a[2] }
           if (a[1] == w) { f = 1; exit } }
         END { exit !f }' "$gm"; then has_require=1; fi
    [ "$has_replace" -eq 1 ] || [ "$has_require" -eq 1 ] || continue
    case "$prod$test_only" in *" $m "*) ;; *) modonly="$modonly$m " ;; esac
    [ "$has_replace" -eq 1 ] || requireonly="$requireonly$m "
  done
  show 'go.mod にだけ持つ' "$modonly"
  show 'replace せず require だけ' "$requireonly"
fi
