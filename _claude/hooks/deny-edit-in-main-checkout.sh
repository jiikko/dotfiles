#!/usr/bin/env bash
#
# PreToolUse(Write / Edit) フック: dotfiles の本体の checkout (~/dotfiles。DOTFILES_DIR があればそこ) の中のファイルを書くのを deny し、
# worktree を作ってそこで書くよう案内する。
#
# なぜ: .claude/rules/worktree-per-session.md は「本体に留まってよいのはファイルを書かない作業だけ」と決めているが、文だけでは止まらない。
# 本体は並行セッションの WIP で dirty になり、pull --rebase が止まる・他人の未 push の commit が自分の push に乗る (同じ rule の「なぜ」)。
#
# 判定:
#   - file_path が相対なら入力の cwd に繋ぎ、~/ は HOME に展開する (cwd が無い・HOME が無いなら判定しない)
#   - file_path を実体で解く (在れば symlink を辿る。無ければ在る一番近い祖先の dir を実体で解いて残りを繋ぐ)。
#     ~/.claude/CLAUDE.md・~/.claude/settings.json・~/.claude/rules/<既にある rule> などは本体の _claude/ への symlink なので、
#     別の repo のセッションからの書き込みも止める (dotfiles を書く skill は worktree で書くと決めている: skill rule-harvest /
#     claude-assets-health / claude-md-compact)
#   - 実体で解いたパスが本体に入らなくても、. と .. を字面で畳んだパスが本体に入るなら止める (まだ無い dir の後ろの .. は実体で解けず、
#     書く側が字面で畳むと本体のファイルになる)
#   - その実体のパスが属する作業ツリーの root (git rev-parse --show-toplevel) が本体の実体と同じなら deny。
#     worktree はパスの包含でなく root で見るので、本体の中にある worktree (.claude/worktrees/<name>/。claude -w) と、
#     名前の前方が同じ兄弟 (~/dotfiles-x) は通す
#   - 本体の tmp/ の下と、本体の .gitignore に当たるファイル (.claude/settings.local.json など checkout ごとのもの) は通す。
#     worktree で書き直しても別のファイルになり、本体の pull も止めない
#   - CLAUDE_MAIN_CHECKOUT_EDIT=allow なら何もしない (その場で本体を書くと決めたときの逃げ道。settings の env か起動時の環境で渡す)
#
# 検出しないもの: Bash の書き込み (リダイレクト・sed -i・スクリプトの中で書く形。相対パスで書くスクリプトを本体の cwd で走らせる形は
#   字面の判定では拾えない。Bash は本体で git・grep・ログの書き出しを日常に打つので、字面で止めると偽陽性が多い)・
#   NotebookEdit と MultiEdit (matcher に入れていない)・.git の中 (show-toplevel が失敗するので通す)・本体の中の submodule
#   (show-toplevel が submodule の root を返す)・~/.claude/rules/ や ~/.claude/skills/ のように実 dir の中に新しく作るファイル
#   (中の既にあるファイルと dir だけが本体への symlink なので、新しいファイルは HOME に作られ、本体を書かない)・
#   まだ無い dir の後ろの .. と symlink が混ざり、書く側が字面で畳まずに実体で辿る形 (書く側が字面で畳む前提で判定している)。
#
# 未確認の前提: Write / Edit が symlink を辿ってリンク先を書くこと (symlink の判定はこれに立つ)。一時ファイルへ書いて rename する実装なら、
#   symlink 越しの deny は偽陽性になる (本体は書かれない)。偽陽性の報告が出たら、Write の後に symlink が普通のファイルに変わったかで確かめる。
#
# 入力: PreToolUse の hook JSON (stdin)。出力: 違反時のみ permissionDecision=deny の JSON。判定できないとき (jq が無い・本体が無い・
# git が失敗する) は無出力 exit 0 (fail-open。止め損ねても、本体が dirty になるだけで消えるものは無い)。
set -uo pipefail
unset CDPATH

[ "${CLAUDE_MAIN_CHECKOUT_EDIT:-}" = allow ] && exit 0

here=$(dirname "$0")
# shellcheck source=_claude/hooks/lib/hook_io.sh
. "$here/lib/hook_io.sh" 2>/dev/null || exit 0
hook_read_bash_command || exit 0
# shellcheck source=bin/lib/git_location_env.sh
. "$here/../../bin/lib/git_location_env.sh" 2>/dev/null && git_location_env_unset 2>/dev/null

case $(printf '%s' "$HOOK_INPUT" | jq -r '.tool_name // ""' 2>/dev/null) in
  Write | Edit) ;;
  *) exit 0 ;;
esac
path=$(printf '%s' "$HOOK_INPUT" | jq -r '.tool_input.file_path // ""' 2>/dev/null) || exit 0
case $path in
  '') exit 0 ;;
  /*) ;;
  \~/*) [ -n "${HOME:-}" ] || exit 0; path=$HOME/${path#\~/} ;;
  *)
    cwd=$(printf '%s' "$HOOK_INPUT" | jq -r '.cwd // ""' 2>/dev/null) || exit 0
    case $cwd in /*) path=$cwd/$path ;; *) exit 0 ;; esac
    ;;
esac

main=$(cd "${DOTFILES_DIR:-${HOME:-}/dotfiles}" 2>/dev/null && pwd -P) || exit 0

# lexical <絶対パス>: . と .. と // を字面で畳む (symlink を辿らない)。まだ無い dir の後ろの .. は実体で解けないので、
# 書く側が字面で畳む場合に備えて、この形でも判定する
lexical() {
  printf '%s\n' "$1" | awk -F/ '{
    n = 0
    for (i = 1; i <= NF; i++) {
      s = $i
      if (s == "" || s == ".") continue
      if (s == "..") { if (n > 0) n--; continue }
      st[++n] = s
    }
    out = ""
    for (i = 1; i <= n; i++) out = out "/" st[i]
    print (out == "" ? "/" : out)
  }'
}

# real_path <絶対パス>: 実体のパスを出す。在るファイルは symlink を辿り、無ければ在る一番近い祖先の dir を実体で解いて残りを繋ぐ
real_path() {
  local p=$1 rest="" d
  # リンク先の無い symlink: [ -e ] は偽だが、書くとリンク先にファイルができる。readlink -f は rc=1 でも行き先を出す
  if [ -L "$p" ] && [ ! -e "$p" ]; then
    d=$(readlink -f "$p")
    [ -n "$d" ] && { printf '%s\n' "$d"; return; }
  fi
  if [ -e "$p" ]; then
    if [ -d "$p" ]; then (cd "$p" 2>/dev/null && pwd -P); else readlink -f "$p"; fi
    return
  fi
  while [ ! -d "$p" ]; do
    [ "$p" = / ] && return 1
    rest=/$(basename "$p")$rest
    p=$(dirname "$p")
  done
  d=$(cd "$p" 2>/dev/null && pwd -P) || return 1
  printf '%s%s\n' "${d%/}" "$rest"
}

# in_main <絶対パス>: 実体が本体の作業ツリーの追跡しうるファイルなら 0 を返し、実体を REAL に入れる。
# tmp/ の下と、本体の .gitignore に当たるもの (settings.local.json などの checkout ごとのファイル。worktree で書き直しても別のファイルになる) は 1
in_main() {
  local real dir top
  real=$(real_path "$1") || return 1
  [ -n "$real" ] || return 1
  case $real in "$main"/tmp/*) return 1 ;; esac
  dir=$(dirname "$real")
  while [ ! -d "$dir" ]; do dir=$(dirname "$dir"); done
  top=$(git -C "$dir" rev-parse --show-toplevel 2>/dev/null) || return 1
  top=$(cd "$top" 2>/dev/null && pwd -P) || return 1
  [ "$top" = "$main" ] || return 1
  git -C "$main" check-ignore -q -- "$real" 2>/dev/null && return 1
  REAL=$real
}

REAL=""
in_main "$path" || { lex=$(lexical "$path") && [ "$lex" != "$path" ] && in_main "$lex"; } || exit 0
real=$REAL

shown=$path
[ "$real" = "$path" ] || shown="$path (実体は $real)"
hook_deny "dotfiles の本体の checkout (${main}) のファイルを書くのは止めています: ${shown}。.claude/rules/worktree-per-session.md のとおり、worktree を作ってそこで同じ編集をやり直してください (例: git -C ${main} worktree add --detach ${main}-wt-<作業名> origin/master。ハーネスの EnterWorktree でもよい)。commit したら git push origin HEAD:master → scripts/pull_main_checkout.sh → git -C ${main} worktree remove の順で戻します。本体の tmp/ の下は書けます。その場で本体を書くと決めたときは CLAUDE_MAIN_CHECKOUT_EDIT=allow を環境に渡します (issue 1135)"
