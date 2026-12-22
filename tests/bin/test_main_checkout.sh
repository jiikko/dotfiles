#!/usr/bin/env bash
# bin/main-checkout が、repo の形ごとに本体の checkout を返すこと・決められない形では何も出さずに rc で伝えることを固定する。
set -euo pipefail
unset CDPATH
unset GIT_DIR GIT_WORK_TREE GIT_INDEX_FILE

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
SUT="$ROOT_DIR/bin/main-checkout"
fails=0
passes=0
ok()   { printf '✓ %s\n' "$1"; passes=$((passes + 1)); }
fail() { printf '✗ %s\n' "$1" >&2; fails=$((fails + 1)); }

WORK="$(cd "$(mktemp -d "${TMPDIR:-/tmp}/test-main-checkout.XXXXXX")" && pwd -P)"
trap 'rm -rf "$WORK"' EXIT
export GIT_CONFIG_GLOBAL=/dev/null GIT_CEILING_DIRECTORIES="$WORK"
export GIT_AUTHOR_NAME=t GIT_AUTHOR_EMAIL=t@example.com GIT_COMMITTER_NAME=t GIT_COMMITTER_EMAIL=t@example.com

commit() { git -C "$1" commit -q --allow-empty -m init; }
add_wt() { git -C "$1" worktree add -q --detach "$2" HEAD; }

# expect_main <打つ dir> <期待するパス> <説明>: cwd から打っても <dir> で渡しても同じ答えになること
expect_main() {
	local got rc=0
	got=$(cd "$1" && "$SUT" 2>"$WORK/err") || rc=$?
	if [ "$rc" -eq 0 ] && [ "$got" = "$2" ] && [ ! -s "$WORK/err" ]; then ok "$3"; else fail "$3: rc=$rc '$got' $(cat "$WORK/err")"; fi
	rc=0
	got=$(cd "$WORK" && "$SUT" "$1" 2>/dev/null) || rc=$?
	if [ "$rc" -eq 0 ] && [ "$got" = "$2" ]; then ok "$3 (<dir> で渡す)"; else fail "$3 (<dir> で渡す): rc=$rc '$got'"; fi
}

# expect_none <打つ dir> <期待する rc> <説明>: stdout は空で、理由を stderr に出すこと
expect_none() {
	local rc=0
	(cd "$1" && "$SUT" >"$WORK/out" 2>"$WORK/err") || rc=$?
	if [ "$rc" -eq "$2" ] && [ ! -s "$WORK/out" ] && [ -s "$WORK/err" ]; then ok "$3"; else fail "$3: rc=$rc '$(cat "$WORK/out")' $(cat "$WORK/err")"; fi
}

git init -q "$WORK/src" && commit "$WORK/src"

# 普通の clone
git init -q "$WORK/n" && commit "$WORK/n"
git -C "$WORK/n" -c protocol.file.allow=always submodule add -q "$WORK/src" libs/sm 2>/dev/null
git -C "$WORK/n" commit -q -m sm
mkdir "$WORK/n/deep"
add_wt "$WORK/n" "$WORK/n-wt"
mkdir "$WORK/n-wt/deep"
expect_main "$WORK/n" "$WORK/n" "普通の clone"
expect_main "$WORK/n/deep" "$WORK/n" "普通の clone の下の dir"
expect_main "$WORK/n-wt/deep" "$WORK/n" "worktree の下の dir からは元の checkout"
expect_main "$WORK/n/.git" "$WORK/n" "普通の clone の git の dir の中"
ln -s "$WORK/n-wt" "$WORK/n-wt-link"
expect_main "$WORK/n-wt-link" "$WORK/n" "worktree を指す symlink からも元の checkout"

# submodule
add_wt "$WORK/n/libs/sm" "$WORK/sm-wt"
expect_main "$WORK/n/libs/sm" "$WORK/n/libs/sm" "submodule は親の repo ではなく自分"
expect_main "$WORK/sm-wt" "$WORK/n/libs/sm" "submodule の worktree からは submodule の本体"

# 親の worktree の中で取得した submodule
git -C "$WORK/n-wt" -c protocol.file.allow=always submodule update --init -q 2>/dev/null
add_wt "$WORK/n-wt/libs/sm" "$WORK/smwt-wt"
expect_main "$WORK/n-wt/libs/sm" "$WORK/n-wt/libs/sm" "親の worktree の中の submodule はその場の submodule"
expect_main "$WORK/smwt-wt" "$WORK/n-wt/libs/sm" "その submodule に足した worktree からも、その場の submodule"

# core.worktree が config.worktree へ移った submodule (sparse-checkout を使うとこの形になる)
git -C "$WORK/n/libs/sm" sparse-checkout init >/dev/null 2>&1
if git --git-dir="$WORK/n/.git/modules/libs/sm" config --file "$WORK/n/.git/modules/libs/sm/config" core.worktree >/dev/null; then
	fail "前提が崩れた: core.worktree が config に残っている"
fi
expect_main "$WORK/sm-wt" "$WORK/n/libs/sm" "core.worktree が config.worktree にある submodule の worktree"

# core.worktree の指す checkout が消えている
mv "$WORK/n-wt/libs/sm" "$WORK/moved-sm"
expect_none "$WORK/smwt-wt" 1 "submodule の本体が消えていれば rc=1"
if grep -q "消えたか動いた" "$WORK/err"; then ok "本体が消えていることを理由に書く"; else fail "本体が消えた理由が無い: $(cat "$WORK/err")"; fi

# git の dir を別の場所に置いた repo
git init -q --separate-git-dir "$WORK/sep.gitdir" "$WORK/sep" && commit "$WORK/sep"
add_wt "$WORK/sep" "$WORK/sep-wt"
expect_main "$WORK/sep" "$WORK/sep" "--separate-git-dir の checkout"
expect_none "$WORK/sep-wt" 1 "--separate-git-dir の worktree からは決められない"
mkdir "$WORK/X"
git init -q --separate-git-dir "$WORK/X/.git" "$WORK/dot" && commit "$WORK/dot"
expect_main "$WORK/dot" "$WORK/dot" "git の dir の名前が .git でも、その親ではなく checkout を返す"
git -C "$WORK/dot" config core.worktree "$WORK/dot"
add_wt "$WORK/dot" "$WORK/dot-wt"
expect_main "$WORK/dot-wt" "$WORK/dot" "core.worktree があれば、git の dir の名前が .git の worktree からも checkout を返す"
mv "$WORK/dot" "$WORK/dot-moved"
expect_none "$WORK/dot-wt" 1 "core.worktree の先が消えていれば、git の dir の親を本体と読まない"
if grep -q "消えたか動いた" "$WORK/err"; then ok "core.worktree が絶対パスでも、消えていることを理由に書く"; else fail "絶対パスの core.worktree の先が消えた理由が無い: $(cat "$WORK/err")"; fi

# bare
git clone -q --bare "$WORK/src" "$WORK/bare.git"
add_wt "$WORK/bare.git" "$WORK/bare-wt"
expect_none "$WORK/bare-wt" 1 "bare の repo の worktree からは決められない"
expect_none "$WORK/bare.git" 3 "bare の repo そのものは checkout ではない"
mkdir "$WORK/hub"
git clone -q --bare "$WORK/src" "$WORK/hub/.git"
add_wt "$WORK/hub/.git" "$WORK/hub/wt"
expect_none "$WORK/hub/wt" 1 "名前が .git の bare の repo でも、その親を本体と読まない"

# repo の外・引数
mkdir "$WORK/plain"
expect_none "$WORK/plain" 3 "repo の外"
for bad in "" "--no-such-option" "$WORK/no-such-dir"; do
	rc=0; got=$(cd "$WORK/n" && "$SUT" "$bad" 2>/dev/null) || rc=$?
	if [ "$rc" -eq 2 ] && [ -z "$got" ]; then ok "引数 '$bad' は rc=2"; else fail "引数 '$bad': rc=$rc '$got'"; fi
done
rc=0; got=$(cd "$WORK/n" && "$SUT" . . 2>/dev/null) || rc=$?
if [ "$rc" -eq 2 ] && [ -z "$got" ]; then ok "引数が 2 つなら rc=2"; else fail "引数が 2 つ: rc=$rc '$got'"; fi

# 環境変数・symlink 越しの起動
got=$(cd "$WORK/n" && GIT_DIR="$WORK/sep.gitdir" GIT_WORK_TREE="$WORK/sep" "$SUT")
if [ "$got" = "$WORK/n" ]; then ok "継承した GIT_DIR に引きずられない"; else fail "継承した GIT_DIR: $got"; fi
ln -s "$SUT" "$WORK/link"
got=$(cd "$WORK/n-wt" && "$WORK/link") || got="rc=$?"
if [ "$got" = "$WORK/n" ]; then ok "symlink 越しに起動できる"; else fail "symlink 越し: $got"; fi
if "$SUT" --help | grep -c '終了コード' >/dev/null; then ok "--help に終了コードを出す"; else fail "--help に終了コードが無い"; fi

printf '%d passed, %d failed\n' "$passes" "$fails"
[ "$fails" -eq 0 ]
