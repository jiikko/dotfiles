#!/usr/bin/env bash
# verified_trees.sh — 検査が緑で終わったときに、その run が見ていた作業ツリー全体の木を記録し、bin/land が push する木と照合する。
#
#   verified_trees.sh run <label> -- <cmd...>   # cmd を回す。rc=0 で、走っている間に作業ツリーが変わっていなければ木を記録する。rc は cmd の rc
#   verified_trees.sh tree                      # 今の作業ツリー全体の木 (tracked と untracked。tmp/ と ignored を除く) を出す
#   verified_trees.sh check <tree> <base>       # <tree> が検査済みかを判定する (bin/land が使う。下の「判定」)。rc=0 = 検査済み / 1 = 未検査 / 2 = 判定できない
#
# いつ使う: 直接打つことは無い。root の Makefile (test・test-lint・test-unused-excluding-tests・test-module) が run で包み、bin/land が check を呼ぶ。
#
# 記録の置き場: git の共通 dir の verified-trees (worktree をまたいで読む)。1 行 = <tree>\t<label>\t<epoch>\t<worktree>。
#   古い行は 4000 行を超えたら後ろの 2000 行に詰める。記録を書けなくても cmd の rc は変えない (warn を出す)。
#
# 木の取り方: 本物の index を写した一時の index に `git add -A` (tmp/ を除く) して write-tree する。本物の index と HEAD は動かさない。
#   検査の時点で未 commit でも、その後に全部を commit すれば HEAD^{tree} と同じ木になる。
#   tmp/ と ignored を除くのは scripts/tree_fingerprint.sh と同じ (検査の出力の置き場)。
#
# 判定 (check):
#   1. <tree> に label `test` の記録がある → 検査済み
#   2. 代わりの組: <tree> に `test-lint` と `test-unused-excluding-tests` と、<base>..<tree> で変わった Go の module (src/<m>/go.mod を持つ dir) ごとの
#      `module:src/<m>` が全部ある → 検査済み (memory の「root の make test が重いときの組」。module は make test-module M=src/<m> で回す)
#   3. 1 か 2 を満たす記録の木 R のどれかと <tree> の差が、文書だけ (DOC_RE) → 検査済み
#   どれも無ければ、最後に 1 を満たした木との差のファイルを出して rc=1。
#
# 文書だけとみなすパス (DOC_RE): issues/ の下 (pre-push と CI の Issues が見る)・docs/ の .md・root の README.md。
#   `_claude/` の md・agents の md・各 dir の README.md / CLAUDE.md は入れない (make test の検査 test_agents_index.sh・
#   test_claude_md_compact_fidelity.sh・test_claude_links_complete.sh・常時読み込みの予算などが読む)。
#
# 検出しないもの: 記録の手書き・別の木の記録の写し (意図的な迂回) / 緑の検査が CI の検査を全部含んでいるか (paths filter の workflow) /
#   `run` を通さずに回した検査 (`make -C src/x test` を直に打った等。記録が無いので land は止まる。偽の赤の向き)
set -uo pipefail
unset CDPATH

DOC_RE='^(issues/.*|docs/.*\.md|README\.md)$'
MAX_LINES=4000
KEEP_LINES=2000

die() { printf 'verified_trees: %s\n' "$1" >&2; exit "${2:-2}"; }

orig=$PWD
self_dir=$(cd "$(dirname "$(readlink -f "${BASH_SOURCE[0]}")")" && pwd -P)
# 継承した GIT_DIR / GIT_WORK_TREE は cwd より優先され、別の repo の木を記録する。検査のコマンドにも渡さない (渡すと検査も別の repo を見る)
# shellcheck source=bin/lib/git_location_env.sh
. "$self_dir/../bin/lib/git_location_env.sh" || die "bin/lib/git_location_env.sh を読めない"
git_location_env_unset || die "継承した git の場所の環境変数を外せない"
top=$(git rev-parse --show-toplevel 2>/dev/null) || die "git の作業ツリーの外 ($(pwd))"
cd "$top" || die "repo の root へ移れない: $top"
common=$(git rev-parse --path-format=absolute --git-common-dir) || die "git の共通 dir を読めない"
log="$common/verified-trees"

# worktree_tree: 一時の index で作業ツリー全体の木を作って出す
worktree_tree() {
  local idx real rc=0 t
  idx=$(mktemp "${TMPDIR:-/tmp}/verified-trees-index.XXXXXX") || return 1
  real=$(git rev-parse --path-format=absolute --git-path index) || { rm -f "$idx"; return 1; }
  if [ -f "$real" ]; then cp "$real" "$idx" || rc=1; else rm -f "$idx"; fi
  if [ "$rc" -eq 0 ]; then
    # tmp/ は add の pathspec で除かず、足した後で HEAD に戻す (ignored の tmp/ を除外の pathspec で名指すと add が rc=1 になる)
    GIT_INDEX_FILE=$idx git add -A >/dev/null 2>&1 || rc=1
    [ "$rc" -ne 0 ] || GIT_INDEX_FILE=$idx git reset -q HEAD -- tmp >/dev/null 2>&1 || rc=1
  fi
  if [ "$rc" -eq 0 ]; then t=$(GIT_INDEX_FILE=$idx git write-tree) || rc=1; fi
  rm -f "$idx"
  [ "$rc" -eq 0 ] || return 1
  printf '%s\n' "$t"
}

append() { # append <tree> <label>
  local n
  printf '%s\t%s\t%s\t%s\n' "$1" "$2" "$(date +%s)" "$top" >>"$log" || return 1
  n=$(wc -l <"$log" | tr -d ' ')
  if [ "${n:-0}" -gt "$MAX_LINES" ]; then
    tail -n "$KEEP_LINES" "$log" >"$log.tmp.$$" && mv "$log.tmp.$$" "$log"
  fi
  return 0
}

# trees_with <label>: その label の記録の木を新しい順に重複なく出す
trees_with() {
  [ -f "$log" ] || return 0
  awk -F'\t' -v l="$1" '$2 == l { print $1 }' "$log" | tail -r | awk '!seen[$0]++'
}
has() { [ -f "$log" ] && awk -F'\t' -v t="$1" -v l="$2" '$1 == t && $2 == l { f = 1 } END { exit !f }' "$log"; }

# go_modules_changed <from> <to>: 2 つの木の差で変わった Go の module の dir (src/<m>) を出す
go_modules_changed() {
  git diff --name-only --no-renames "$1" "$2" -- src/ | awk -F/ 'NF >= 3 { print $1 "/" $2 }' | sort -u | while IFS= read -r m; do
    if git cat-file -e "$2:$m/go.mod" 2>/dev/null || git cat-file -e "$1:$m/go.mod" 2>/dev/null; then printf '%s\n' "$m"; fi
  done
}

# alt_ok <tree> <base>: 代わりの組が <tree> に揃っているか
alt_ok() {
  local m
  has "$1" test-lint && has "$1" test-unused-excluding-tests || return 1
  for m in $(go_modules_changed "$2" "$1"); do has "$1" "module:$m" || return 1; done
  return 0
}

# doc_only <from> <to>: 差が文書だけか (差が空でも真)
doc_only() {
  local files
  files=$(git diff --name-only --no-renames "$1" "$2" 2>/dev/null) || return 1
  [ -z "$files" ] && return 0
  ! printf '%s\n' "$files" | grep -qvE "$DOC_RE"
}

case "${1:-}" in
  run)
    label=${2:-}
    [ -n "$label" ] && [ "${3:-}" = -- ] && [ $# -ge 4 ] || die "使い方: verified_trees.sh run <label> -- <cmd...>" 64
    shift 3
    before=$("$self_dir/tree_fingerprint.sh" print 2>/dev/null) || before=""
    rc=0
    (cd "$orig" && "$@") || rc=$?
    [ "$rc" -eq 0 ] || exit "$rc"
    if [ -z "$before" ] || ! "$self_dir/tree_fingerprint.sh" check "$before" >/dev/null 2>&1; then
      printf '⚠ verified_trees: %s は緑だが、走っている間に作業ツリーが変わったか指紋を取れなかったので、木を記録しない\n' "$label" >&2
      exit 0
    fi
    if ! t=$(worktree_tree) || ! append "$t" "$label"; then
      printf '⚠ verified_trees: %s は緑だが、木を記録できなかった (%s)。bin/land はこの木を未検査とみなす\n' "$label" "$log" >&2
    fi
    exit 0
    ;;
  tree)
    worktree_tree || die "作業ツリーの木を作れない"
    ;;
  check)
    tree=${2:-}
    base=${3:-}
    [ -n "$tree" ] && [ -n "$base" ] || die "使い方: verified_trees.sh check <tree> <base>" 64
    git cat-file -e "$tree^{tree}" 2>/dev/null || die "木が無い: $tree"
    git cat-file -e "$base^{tree}" 2>/dev/null || die "基点が無い: $base"
    if has "$tree" test; then echo "検査済み: make test が緑だった木"; exit 0; fi
    if alt_ok "$tree" "$base"; then echo "検査済み: 代わりの組 (test-lint・test-unused-excluding-tests・変えた module) が緑だった木"; exit 0; fi
    # 緑の記録のある木との差が文書だけか。新しい順に 50 本まで見る (記録の木は gc で消えうるので、読めないものは飛ばす)
    n=0
    while IFS= read -r r; do
      [ -n "$r" ] || continue
      n=$((n + 1)); [ "$n" -le 50 ] || break
      git cat-file -e "$r^{tree}" 2>/dev/null || continue
      if { has "$r" test || alt_ok "$r" "$base"; } && doc_only "$r" "$tree"; then
        echo "検査済み: 緑だった木 (${r:0:9}) との差が文書だけ"
        exit 0
      fi
    done < <({ trees_with test; trees_with test-lint; } | awk '!seen[$0]++')
    last=$(trees_with test | while IFS= read -r r; do git cat-file -e "$r^{tree}" 2>/dev/null && { echo "$r"; break; }; done)
    if [ -n "$last" ]; then
      echo "未検査: 最後に make test が緑だった木 (${last:0:9}) との差 (文書だけではない):"
      git diff --name-status --no-renames "$last" "$tree" | sed 's/^/  /' | head -30
    else
      echo "未検査: make test が緑だった木の記録が無い ($log)"
    fi
    exit 1
    ;;
  -h | --help)
    sed -n '2,/^set -uo/p' "${BASH_SOURCE[0]}" | sed '$d; s/^# \{0,1\}//'
    ;;
  *)
    die "使い方: verified_trees.sh run <label> -- <cmd...> | tree | check <tree> <base> (--help)" 64
    ;;
esac
