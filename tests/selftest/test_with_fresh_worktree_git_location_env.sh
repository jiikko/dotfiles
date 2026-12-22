#!/usr/bin/env bash
# scripts/with_fresh_worktree.sh を直接起動したとき、継承した GIT_DIR / GIT_WORK_TREE が別の repo (B) を指していても、
# cwd の repo (A) の新品の checkout でコマンドを回すことを pin する。外さないと B の HEAD から worktree を作り、B の中身で動く。
# 途中で落ちたとき (/bin/bash 3.2 は展開のエラーで落ちても rc=0 になる) に、コマンドを回さないまま成功にしないことも pin する。
# make test-fresh は Makefile の unexport で外れるので、ここでは make を通さずに起動する。
set -uo pipefail
unset CDPATH
ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
fails=0
fail() { echo "✗ $*" >&2; fails=$((fails + 1)); }
ok() { echo "✓ $*"; }

td=$(mktemp -d) || exit 1
trap 'rm -rf "$td"' EXIT
td=$(cd "$td" && pwd -P) || exit 1
# fixture の init / commit を、継承した GIT_DIR の repo へ向けない。人の global の設定 (署名・hook) からも切り離す
# shellcheck source=bin/lib/git_location_env.sh
. "$ROOT_DIR/bin/lib/git_location_env.sh"
git_location_env_unset || { echo "✗ git の場所の環境変数を外せない"; exit 1; }
export GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_SYSTEM=/dev/null

# A は道具を自分の中から読む (with_fresh_worktree.sh は $root/scripts/lib/worktree_scratch.sh を読む) ので、道具ごと commit する
for r in A B; do
  git init -q "$td/$r" || exit 1
  git -C "$td/$r" config user.email t@t; git -C "$td/$r" config user.name t
  printf '%s\n' "$r" > "$td/$r/who"
done
mkdir -p "$td/A/scripts/lib" "$td/A/bin/lib"
cp "$ROOT_DIR/scripts/with_fresh_worktree.sh" "$td/A/scripts/"
cp "$ROOT_DIR/scripts/lib/worktree_scratch.sh" "$td/A/scripts/lib/"
cp "$ROOT_DIR/bin/lib/git_location_env.sh" "$td/A/bin/lib/"
git -C "$td/A" add -A && git -C "$td/A" commit -qm A || exit 1
git -C "$td/B" add -A && git -C "$td/B" commit -qm B || exit 1
b_head=$(git -C "$td/B" rev-parse HEAD)
b_index=$(cksum < "$td/B/.git/index")

# GIT_INDEX_FILE=.git/index は pre-commit の hook が付ける形
for spec in "GIT_DIR=$td/B/.git" "GIT_WORK_TREE=$td/B" "GIT_INDEX_FILE=.git/index" "GIT_INDEX_FILE=$td/B/.git/index"; do
  rc=0
  out=$(cd "$td/A" && env "$spec" TMPDIR="$td" ./scripts/with_fresh_worktree.sh cat who 2>"$td/err") || rc=$?
  if [ "$rc" -eq 0 ] && [ "$out" = A ]; then
    ok "$spec を継承しても cwd の repo の新品の checkout で動く"
  else
    fail "$spec を継承すると rc=$rc / 出力=$out (期待 rc=0 / A): $(cat "$td/err")"
  fi
done
[ "$(git -C "$td/B" rev-parse HEAD)" = "$b_head" ] || fail "B の HEAD が動いた"
[ "$(cksum < "$td/B/.git/index")" = "$b_index" ] || fail "B の index を書き換えた"
[ "$(git -C "$td/B" worktree list | wc -l | tr -d ' ')" = 1 ] || fail "B に worktree を残した: $(git -C "$td/B" worktree list)"

# コマンドの rc はそのまま返し、コマンドへ届く前に落ちたら失敗にする
rc=0; (cd "$td/A" && TMPDIR="$td" ./scripts/with_fresh_worktree.sh sh -c 'exit 7' >/dev/null 2>"$td/err") || rc=$?
if [ "$rc" -eq 7 ]; then ok "コマンドの rc を返す"; else fail "コマンドの rc が 7 でなく $rc: $(cat "$td/err")"; fi
# shellcheck disable=SC2016
awk '/^"\$@"$/ { print ": \"$no_such_variable\"" } { print }' "$ROOT_DIR/scripts/with_fresh_worktree.sh" > "$td/A/scripts/with_fresh_worktree.sh"
rc=0; out=$(cd "$td/A" && TMPDIR="$td" ./scripts/with_fresh_worktree.sh echo RAN 2>"$td/err") || rc=$?
if [ "$rc" -eq 1 ] && [ -z "$out" ] && grep -q no_such_variable "$td/err"; then
  ok "コマンドへ届く前に落ちたら rc=1"
else
  fail "コマンドへ届く前に落ちたのに rc=$rc / 出力=$out: $(cat "$td/err")"
fi

[ "$fails" -eq 0 ] || exit 1
