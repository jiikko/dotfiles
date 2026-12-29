# shellcheck shell=bash
# 本物のディスクイメージをマウントするテストの部品。source して使う。
#
#   tt_mount_image <作業 dir> <mount する dir>   # 書き込める 2MB のイメージを作って mount し、中に inside.txt を置く。rc≠0 = できなかった
#   tt_unmount_images                            # 自分が mount したものを全部外す (rc≠0 = 外せないものが残った)
#
# 🚨 作業 dir を消す EXIT の処理の先頭で tt_unmount_images を呼ぶ: 外す前に rm -rf すると、マウント先の中身を消してから止まる。
# 装置の名前で今の場所を引いて外すので、mount の後に親が改名・移動されていてもよい。
TT_MOUNT_DEVS=()
tt_mount_image() {
  local img="$1/tt-image-${#TT_MOUNT_DEVS[@]}-$RANDOM.dmg" out dev i
  mkdir -p "$2" || return 1
  for i in 1 2 3; do # CI の runner では Resource busy で落ちることがある
    hdiutil create -size 2m -fs HFS+ -layout NONE -volname tt-image -ov "$img" >"$1/hdiutil.log" 2>&1 && break
    [ "$i" -lt 3 ] || { cat "$1/hdiutil.log" >&2; return 1; }
  done
  out=$(hdiutil attach -nobrowse -noverify -mountpoint "$2" "$img" 2>"$1/hdiutil.log") || { cat "$1/hdiutil.log" >&2; return 1; }
  dev=$(printf '%s\n' "$out" | awk '$1 ~ /^\/dev\// { print $1; exit }')
  [ -n "$dev" ] || return 1
  TT_MOUNT_DEVS+=("$dev")
  printf 'inside\n' >"$2/inside.txt"
}
tt_unmount_images() {
  local dev rc=0 stuck=()
  [ "${#TT_MOUNT_DEVS[@]}" -gt 0 ] || return 0
  for dev in "${TT_MOUNT_DEVS[@]}"; do
    # umount は装置の名前でも受ける
    if mount | grep -q "^$dev on "; then umount -f "$dev" || { echo "✗ テストのイメージ $dev を外せない (umount -f $dev を手で打つ)" >&2; rc=1; stuck+=("$dev"); continue; }; fi
    hdiutil detach "$dev" >/dev/null 2>&1 || { echo "✗ hdiutil detach $dev に失敗した" >&2; rc=1; }
  done
  TT_MOUNT_DEVS=(${stuck[@]+"${stuck[@]}"}) # 外せなかったものは残す: 空にすると、次の呼び出しが 0 を返し、呼ぶ側が中身を消しに行く
  return "$rc"
}
