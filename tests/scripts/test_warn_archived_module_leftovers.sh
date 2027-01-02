#!/usr/bin/env bash
# test_warn_archived_module_leftovers.sh — scripts/warn_archived_module_leftovers.sh が、src/archive/ へ移した module の
# 元の dir の残りだけを知らせ、何も消さないことの検査。repo の形は一時 dir に作る。
set -uo pipefail
unset CDPATH
ROOT=$(cd "$(dirname "$0")/../.." && pwd)
SCRIPT="$ROOT/scripts/warn_archived_module_leftovers.sh"
TMP=$(mktemp -d)
trap 'rm -rf "$TMP"' EXIT
fail=0
ran=0

# tree <名前>: src/ だけの repo の形を作り、root を REPLY に入れる
tree() {
	REPLY="$TMP/$1"
	mkdir -p "$REPLY/src"
}

# archived <root> <module>: src/archive/<module>/go.mod を置く
archived() {
	mkdir -p "$1/src/archive/$2"
	: >"$1/src/archive/$2/go.mod"
}

# leftover <root> <module> [<ファイル名>…]: src/<module>/ を作り、ファイルを置く
leftover() {
	local root=$1 m=$2 f
	shift 2
	mkdir -p "$root/src/$m"
	for f in "$@"; do
		: >"$root/src/$m/$f"
	done
}

# expect <名前> <期待する rc> <期待する stdout の行数 (- なら見ない)> <script の引数…> -- [<stdout に含まれるはずの文字列>…]
expect() {
	local name=$1 want_rc=$2 want_lines=$3 out rc lines s
	shift 3
	local -a args=()
	while [ "$#" -gt 0 ] && [ "$1" != "--" ]; do
		args+=("$1")
		shift
	done
	[ "$#" -gt 0 ] && shift
	out=$("$SCRIPT" ${args[@]+"${args[@]}"} 2>"$TMP/stderr")
	rc=$?
	ran=$((ran + 1))
	lines=0
	[ -z "$out" ] || lines=$(grep -c '' <<<"$out")
	[ "$want_lines" != "-" ] || want_lines=$lines
	if [ "$rc" != "$want_rc" ] || [ "$lines" != "$want_lines" ]; then
		echo "✗ $name: rc=$rc (want $want_rc) 行数=$lines (want $want_lines)"
		printf '    stdout: %s\n    stderr: %s\n' "$out" "$(cat "$TMP/stderr")"
		fail=1
		return
	fi
	for s in "$@"; do
		case "$out" in
		*"$s"*) ;;
		*)
			echo "✗ $name: 出力に「${s}」が無い"
			printf '    stdout: %s\n' "$out"
			fail=1
			;;
		esac
	done
}

tree only-artifacts
r=$REPLY
archived "$r" foo
leftover "$r" foo foo .autobuild.built .autobuild.rev
expect "成果物だけが残った dir を、中身と消し方つきで知らせる" 0 1 "$r" -- \
	"WARN: $r/src/foo に" "中身 3 件:" " foo" " .autobuild.built" " .autobuild.rev" "rm -r $r/src/foo"
for f in foo .autobuild.built .autobuild.rev; do
	if [ ! -e "$r/src/foo/$f" ]; then
		echo "✗ 知らせるだけのはずが、$r/src/foo/$f が消えた"
		fail=1
	fi
done

tree only-dotfiles
r=$REPLY
archived "$r" foo
leftover "$r" foo .autobuild.built
expect "ドットで始まるファイルだけの dir も中身に数える" 0 1 "$r" -- "中身 1 件: .autobuild.built)"

tree empty-dir
r=$REPLY
archived "$r" foo
leftover "$r" foo
expect "空の dir も知らせる" 0 1 "$r" -- "中身 0 件:)"

tree restored
r=$REPLY
archived "$r" foo
leftover "$r" foo go.mod foo
expect "元の場所に go.mod が在れば (戻した・作り直した module) 知らせない" 0 0 "$r" --

tree symlinked
r=$REPLY
archived "$r" foo
ln -s archive/foo "$r/src/foo"
expect "元の場所が移した先への symlink なら知らせない" 0 0 "$r" --

tree no-old-dir
r=$REPLY
archived "$r" foo
expect "元の dir が無ければ知らせない" 0 0 "$r" --

tree not-a-module
r=$REPLY
mkdir -p "$r/src/archive/notes"
: >"$r/src/archive/notes/README.md"
leftover "$r" notes notes
expect "src/archive/ の下でも go.mod の無い dir は module に数えない" 0 0 "$r" --

tree other-dir
r=$REPLY
archived "$r" foo
leftover "$r" bar bar .autobuild.built
expect "src/archive/ に無い名前の dir は知らせない" 0 0 "$r" --

tree no-archive
r=$REPLY
leftover "$r" foo foo
expect "src/archive/ の無い repo では何も出さない" 0 0 "$r" --

tree two-modules
r=$REPLY
archived "$r" foo
archived "$r" bar
leftover "$r" foo foo
leftover "$r" bar bar
expect "残りが複数あれば、dir ごとに 1 行ずつ知らせる" 0 2 "$r" -- "WARN: $r/src/foo に" "WARN: $r/src/bar に"

tree many-files
r=$REPLY
archived "$r" foo
leftover "$r" foo f01 f02 f03 f04 f05 f06 f07 f08 f09 f10
expect "中身が多い dir は、件数と先頭の名前だけを出す" 0 1 "$r" -- "中身 10 件: f01 f02 f03 f04 f05 f06 f07 f08 …)"

tree trailing-slash
r=$REPLY
archived "$r" foo
leftover "$r" foo foo
expect "root の末尾の / は出力のパスに残さない" 0 1 "$r/" -- "WARN: $r/src/foo に" "rm -r $r/src/foo"

expect "root を渡さなければ使い方の誤り" 2 0 --
mkdir -p "$TMP/no-src"
expect "src/ の無い dir は使い方の誤り" 2 0 "$TMP/no-src" --
expect "--help は使い方・出力・終了コードを出す" 0 - --help -- "使い方:" "出力 (stdout):" "終了コード:"

# 配線: setup.sh がこの script を ~/dotfiles に向けて呼ぶ (呼ばなくなると、残りを知らせる口が無くなる)。
# 行頭から照合する (setup.sh の案内の文にも同じパスが出るので、部分一致では呼び出しが消えても当たる)
ran=$((ran + 1))
if ! grep -qE '^~/dotfiles/scripts/warn_archived_module_leftovers\.sh ~/dotfiles( |$)' "$ROOT/setup.sh"; then
	echo "✗ setup.sh が scripts/warn_archived_module_leftovers.sh ~/dotfiles を呼んでいない"
	fail=1
fi

if [ "$ran" -lt 16 ]; then
	echo "✗ 走った検査が $ran 件しかない (want 16 件以上)"
	fail=1
fi
if [ "$fail" -ne 0 ]; then
	exit 1
fi
echo "ok: warn_archived_module_leftovers ($ran 件)"
