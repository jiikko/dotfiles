# mount_inside.sh — フォルダを丸ごと消す前に、中 (フォルダ自身を含む) に何かがマウントされていないかを見る。Go の同じ検査は safefs.RefuseMountInside
# shellcheck shell=bash  # shebang を持たない source 専用ファイル
#
# mount_inside <dir>: rc 0 = 在る (MOUNT_INSIDE に mount の出力のその行。改行を含む path は途中で切れることがある) / 1 = 無い / 2 = 確かめられない (消さない側に読む)
#
# 🚨 mount の行から path を切り出さない: 名前が空白や " (" を含むと、区切りを字面で決められない。探す path の方を行の中で探す
#    (同じ字の並びを装置の名前に持つマウントや、隣の「<dir の名前> (…」の中のマウントも「在る」と読むが、残す向き)
# 🚨 dir の綴りは /bin/pwd -P で取る: mount が出すのと同じ、ディスク上の実体の綴りになる。builtin の pwd -P は、打たれた大小のまま返す
mount_inside() {
  local dir list line
  MOUNT_INSIDE=''
  dir=$(CDPATH='' cd -- "$1" 2>/dev/null && /bin/pwd -P && printf x) || return 2 # x は、名前の終わりの改行を $() に落とさせないため
  dir=${dir%$'\n'x}
  [ -n "$dir" ] || return 2
  list=$(mount 2>/dev/null) && [ -n "$list" ] || return 2
  case $list in # 1 行ずつでなく全体で見る: 名前に改行があると、path が行をまたぐ
    *" on $dir/"* | *" on $dir ("*) MOUNT_INSIDE=$dir ;;
    *) return 1 ;;
  esac
  while IFS= read -r line; do
    case $line in
      *" on $dir/"* | *" on $dir ("*)
        # shellcheck disable=SC2034 # 呼ぶ側が読む
        MOUNT_INSIDE=$line
        break
        ;;
    esac
  done < <(printf '%s\n' "$list")
  return 0
}
