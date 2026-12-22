#!/usr/bin/env bash
# `bin/mp` が、make のある環境でも無い環境でも、設定を正規化してから自分の checkout を pull し、同じ checkout の別の fetch と
# 重なっても止まらないことを確かめる。
# 一時の origin と clone の上だけで動かす (本物の ~/dotfiles は触らない)。
set -euo pipefail
unset CDPATH GIT_DIR GIT_WORK_TREE

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
TMP_DIR="$(mktemp -d)"
trap 'rm -rf "$TMP_DIR"' EXIT
export GIT_AUTHOR_NAME=t GIT_AUTHOR_EMAIL=t@t GIT_COMMITTER_NAME=t GIT_COMMITTER_EMAIL=t@t

fail=0
note() { printf '✓ %s\n' "$1"; }
bad() { printf '✗ %s\n' "$1"; fail=1; }

main="$TMP_DIR/main"
git init -q --bare "$TMP_DIR/origin.git"
git clone -q "$TMP_DIR/origin.git" "$main" 2>/dev/null
mkdir -p "$main/bin" "$main/_claude/hooks"
cp "$ROOT_DIR/bin/mp" "$main/bin/mp"
cp "$ROOT_DIR/Makefile" "$main/Makefile"
cp -R "$ROOT_DIR/make" "$ROOT_DIR/scripts" "$main/"
printf '#!/bin/sh\necho "normalize $*" >> "%s/calls"\n' "$TMP_DIR" > "$main/_claude/hooks/normalize-settings.sh"
chmod +x "$main/_claude/hooks/normalize-settings.sh"
git -C "$main" add -A
git -C "$main" commit -q -m first
git -C "$main" push -q origin HEAD 2>/dev/null
git clone -q "$TMP_DIR/origin.git" "$TMP_DIR/other"

# 重なりを時間に頼らずに作る: fetch が ref を更新する直前に、別の fetch が書く行を FETCH_HEAD へ足す
# (`git pull --rebase` はこれで必ず「Cannot rebase onto multiple branches」で止まる)
cat > "$main/.git/hooks/reference-transaction" <<EOF
#!/bin/sh
[ "\$1" = prepared ] && grep -q refs/remotes/ || exit 0
echo raced >> "$TMP_DIR/raced"
printf "%s\\t\\tbranch 'other' of x\\n" "\$(git rev-parse HEAD)" >> "\$(git rev-parse --git-dir)/FETCH_HEAD"
EOF
chmod +x "$main/.git/hooks/reference-transaction"

# make の無い PATH (/usr/bin には make があるので、要るコマンドだけを並べる)
mkdir "$TMP_DIR/nomake"
for c in sh git dirname grep; do
  printf '#!/bin/sh\nexec "%s" "$@"\n' "$(command -v "$c")" > "$TMP_DIR/nomake/$c"
  chmod +x "$TMP_DIR/nomake/$c"
done

# check <名前> <PATH>: origin を 1 commit 進めてから、別の dir で mp を打つ
check() {
  local want rc=0
  git -C "$TMP_DIR/other" commit -q --allow-empty -m "$1"
  git -C "$TMP_DIR/other" push -q origin HEAD 2>/dev/null
  want=$(git -C "$TMP_DIR/other" rev-parse HEAD)
  : > "$TMP_DIR/calls"
  : > "$TMP_DIR/raced"
  (cd "$TMP_DIR" && PATH="$2" "$main/bin/mp") > "$TMP_DIR/out" 2>&1 || rc=$?
  if [ "$rc" -eq 0 ] && [ "$(git -C "$main" rev-parse HEAD)" = "$want" ] \
    && [ "$(cat "$TMP_DIR/calls")" = 'normalize --apply' ] && [ -s "$TMP_DIR/raced" ]; then
    note "$1: 設定を正規化してから自分の checkout を pull し、別の fetch と重なっても止まらない"
  else
    bad "$1: rc=$rc calls=$(tr '\n' ',' < "$TMP_DIR/calls") raced=$(wc -l < "$TMP_DIR/raced") out=$(tail -3 "$TMP_DIR/out")"
  fi
}
check "make あり" "$PATH"
if PATH="$TMP_DIR/nomake" command -v make > /dev/null; then bad "前提: make の無い PATH に make がある"; fi
check "make なし" "$TMP_DIR/nomake"

exit $fail
