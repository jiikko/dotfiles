# shellcheck shell=bash
# go.mod の replace を読む関数。check_go_project_lanes.sh・go_module_consumers.sh・check_skill_sparse_checkout.sh が source する。

# go_mod_replace_dirs <go.mod>: `replace <mod> => ../<dir>` の <dir> を 1 行ずつ出す (単行と括弧ブロックの両方)。
# 🚨 `../` で始まる相対 replace だけを見る。バージョン置換 (`=> example.com/x v1.2.3`) はローカルの dir 依存ではない。
# 多段の ../ (src/ の外) は src/<dir> に写せないので、変な名前を出さず __OUTSIDE_SRC__ を出す (呼び出し側が失敗にする)。
go_mod_replace_dirs() {
  awk '
    /^[[:space:]]*replace[[:space:]]*\(/ { inblk = 1; next }
    inblk && /^[[:space:]]*\)/ { inblk = 0; next }
    {
      line = $0
      sub(/[[:space:]]*\/\/.*$/, "", line)                  # 行末コメントを落とす
      gsub(/["'"'"']/, "", line)                            # go.mod は引用付きの path も許す
      if (!inblk) {
        if (line !~ /^[[:space:]]*replace[[:space:]]/) next
        sub(/^[[:space:]]*replace[[:space:]]+/, "", line)
      }
      if (line !~ /=>[[:space:]]*\.\.\//) next
      sub(/.*=>[[:space:]]*\.\.\//, "", line)
      sub(/[[:space:]].*$/, "", line)
      sub(/\/+$/, "", line)
      if (line ~ /(^|\/)\.\.(\/|$)/) { print "__OUTSIDE_SRC__"; next }
      if (line != "") print line
    }
  ' "$1"
}

# go_mod_replace_closure <src dir> <name...>: src/<name>/go.mod の replace を辿った先の dir を、重なりなく 1 行ずつ出す
# (引数の name は含めない。辿る途中で go.mod の無い dir や __OUTSIDE_SRC__ に当たったら、そのまま出して呼び出し側に任せる)。
go_mod_replace_closure() {
  local src=$1; shift
  local seen=" $* " queue="$*" next="" name dep
  while [ -n "$queue" ]; do
    next=""
    for name in $queue; do
      [ -f "$src/$name/go.mod" ] || continue
      while IFS= read -r dep; do
        [ -n "$dep" ] || continue
        case "$seen" in *" $dep "*) continue ;; esac
        seen="$seen$dep "
        printf '%s\n' "$dep"
        next="$next $dep"
      done < <(go_mod_replace_dirs "$src/$name/go.mod")
    done
    queue=$next
  done
}
