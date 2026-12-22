# shellcheck shell=bash
# issue の番号を数える・引く関数 (issue_next_number.sh・issue_number_drafts.sh・repo_issue_tools.sh が source する)。cwd は repo の root。
#
# 番号はファイル名の先頭の「3 桁以上の数字 + - + 英字 (種別)」。既存の 3 桁も引き続き数える。
# 🚨 「-」の後の英字まで見る: 日付で始まる記録 (`2026-02-20-….md`。issues/ の下に置く repo がある) を番号 2026 と読まない。
# 🚨 3 桁を決め打たない (`^[0-9]{3}-`・`cut -c1-3`・`[0-9][0-9][0-9]-*.md`) / 文字列で並べ替えない (`sort` は `999-` を `1000-` より後に置く)。
# どちらも 1000 番以降を数えず、次の採番が既にある番号を取り直す。

# issue_format_new_number <10 進の番号>: 新規採番は最低 4 桁にゼロ埋めする。
issue_format_new_number() {
  printf '%04d\n' "$1"
}

# issue_find_by_number <dir> <NNN>: <dir> の下 (深さを切らない) で、番号が <NNN> と同じ数の issue (`<番号>-*.md`) のパスを 1 行ずつ出す。
# 新規は 4 桁にゼロ埋めし既存の 3 桁は変えないので、316 と 0316 を同じ番号として扱う。数に直さず先頭の 0 を除いた字面で比べる (桁が多くても折り返さない)。
# Go の glogx/issues の HasNumber と同じ規則で、src/glogx/issues/testdata/number_match.tsv を両方のテストが読む
issue_find_by_number() {
  local want="${2#"${2%%[!0]*}"}" m lead
  while IFS= read -r -d '' m; do
    lead="${m##*/}"
    lead="${lead%%-*}"
    case "$lead" in '' | ? | *[!0123456789]*) continue ;; esac
    lead="${lead#"${lead%%[!0]*}"}"
    if [ "$lead" = "$want" ]; then printf '%s\n' "$m"; fi
  done < <(find "$1" -type f -name '[0123456789]*-*.md' -print0)
}

# issue_default_ref: ref を渡さないときに数える ref (origin/HEAD が指すブランチ。無い・指す先が消えているなら origin/master)。
issue_default_ref() {
  local r
  if r="$(git symbolic-ref -q --short refs/remotes/origin/HEAD)" && git rev-parse --verify -q "$r^{commit}" >/dev/null; then
    echo "$r"
  else
    echo origin/master
  fi
}

# issue_max_number <ref>: 作業ツリーの issues/ と <ref> の issues/ にある番号の最大を 10 進で出す (無ければ 0)。
# 深さを切らずに数える (epic/<name>/next/ のような深い所も番号の空間は同じ)。
issue_max_number() {
  local max
  max="$({ find issues -type f -name '[0-9][0-9][0-9]*-*.md' | sed 's|.*/||'
           git -c core.quotePath=false ls-tree -r --name-only "$1" -- issues | sed 's|.*/||'; } |
         sed -n 's/^\([0-9]\{3,\}\)-[A-Za-z].*\.md$/\1/p' | sort -n | tail -1)"
  echo $((10#${max:-0}))
}
