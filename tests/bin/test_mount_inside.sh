#!/usr/bin/env bash
# bin/lib/mount_inside.sh の答えを、本物のマウントで固定する (消す前の検査なので、見落とすとマウント先の中身が消える)。
set -uo pipefail
unset CDPATH

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
LIB="$ROOT_DIR/bin/lib/mount_inside.sh"
# shellcheck source=tests/lib/mount_image.sh
. "$ROOT_DIR/tests/lib/mount_image.sh"
WORK="$(mktemp -d "${TMPDIR:-/tmp}/test-mount-inside.XXXXXX")" || exit 1
trap 'if tt_unmount_images; then rm -rf "$WORK"; fi' EXIT
fails=0
ok() { printf '✓ %s\n' "$1"; }
fail() { printf '✗ %s\n' "$1" >&2; fails=$((fails + 1)); }

mkdir -p "$WORK/a (1) 日本ガ/deep" "$WORK/a (1) 日" "$WORK/a" "$WORK/nomount" "$WORK/empty"
tt_mount_image "$WORK" "$WORK/a (1) 日本ガ/deep/mnt" || { fail "テストのイメージをマウントできない"; exit 1; }
ln -s "$WORK/a (1) 日本ガ" "$WORK/link"
printf '#!/bin/sh\nexit 1\n' >"$WORK/nomount/mount"
printf '#!/bin/sh\nexit 0\n' >"$WORK/empty/mount"
chmod +x "$WORK/nomount/mount" "$WORK/empty/mount"

shells=(/bin/bash)
[ "$(command -v bash)" = /bin/bash ] || shells+=("$(command -v bash)")
seen=0
# expect <期待の rc> <説明> <dir> [PATH の先頭に足す dir] [any = MOUNT_INSIDE が 1 行の形でなくてよい]
expect() {
  local sh lc rc
  for sh in "${shells[@]}"; do
    for lc in C ja_JP.UTF-8; do
      rc=0
      # shellcheck disable=SC2016
      LC_ALL=$lc PATH="${4:+$4:}$PATH" "$sh" -c '. "$1"; mount_inside "$2"; r=$?; case $r:$3$MOUNT_INSIDE in 0:*"/deep/mnt ("* | [12]: | 0:any?*) exit $r ;; esac; exit 9' _ "$LIB" "$3" "${5:-}" || rc=$?
      seen=$((seen + 1))
      [ "$rc" -eq "$1" ] || fail "$2: rc=$rc (期待 $1。$sh / $lc)"
    done
  done
}
expect 0 "中に在る" "$WORK/a (1) 日本ガ"
expect 0 "マウント先そのもの" "$WORK/a (1) 日本ガ/deep/mnt"
expect 0 "symlink 越し" "$WORK/link"
[ ! -d "$WORK/A (1) 日本ガ" ] || expect 0 "大小の違う綴り" "$WORK/A (1) 日本ガ"
expect 1 "名前の先頭が同じだけの隣" "$WORK/a (1) 日"
expect 2 "無い dir" "$WORK/none"
expect 2 "mount が失敗する" "$WORK/a" "$WORK/nomount"
expect 2 "mount が何も出さない" "$WORK/a" "$WORK/empty"
mv "$WORK/a (1) 日本ガ" "$WORK/renamed"
expect 0 "マウントの後に親を改名" "$WORK/renamed"
mkdir -p "$WORK/nl"$'\n'"b/deep"
mv "$WORK/renamed" "$WORK/nl"$'\n'"b/renamed"
expect 0 "名前に改行" "$WORK/nl"$'\n'"b" "" any
mv "$WORK/nl"$'\n'"b/renamed" "$WORK/end"$'\n'
expect 0 "名前の終わりが改行" "$WORK/end"$'\n' "" any

# 外せなかったものを忘れると、2 回目の tt_unmount_images が 0 を返し、EXIT の rm -rf がマウント先の中身を消す
umount() { return 1; }
tt_unmount_images 2>/dev/null && fail "外せないのに 0 を返した"
tt_unmount_images 2>/dev/null && fail "外せないまま、2 回目に 0 を返した"
unset -f umount
[ "$seen" -ge 16 ] || fail "試した組が少ない ($seen)"

[ "$fails" -eq 0 ] || exit 1
ok "mount_inside: $seen 組"
