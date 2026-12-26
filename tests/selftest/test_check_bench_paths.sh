#!/usr/bin/env bash
# scripts/check_bench_paths.sh が、bench の読むファイルが bench.yml の paths から漏れた形を落とすことを固定する。
# 今の repo の写しを 1 か所ずつ崩して確かめる
set -uo pipefail
unset CDPATH

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)" || exit 1
CHECK="$ROOT_DIR/scripts/check_bench_paths.sh"
# shellcheck source=tests/lib/cleanup_on_exit.sh
. "$ROOT_DIR/tests/lib/cleanup_on_exit.sh"
# shellcheck source=bin/lib/git_location_env.sh
. "$ROOT_DIR/bin/lib/git_location_env.sh" || exit 1
git_location_env_unset || exit 1
WORK="$(mktemp -d "${TMPDIR:-/tmp}/test-bench-paths.XXXXXX")" || { echo "✗ 一時 dir を作れない"; exit 1; }
tt_cleanup_on_exit "$WORK"
fails=0
ok() { printf '  ✓ %s\n' "$1"; }
ng() { printf '  ✗ %s\n' "$1"; fails=$((fails + 1)); }

BASE="$WORK/base"
mkdir -p "$BASE"
# 作業ツリーの中身を写す (消したが commit していないファイルは飛ばす)
(
  cd "$ROOT_DIR" || exit 1
  git ls-files -z -- . ':!issues' ':!docs' ':!keyboards' ':!src/ja-writing' |
    while IFS= read -r -d '' f; do if [ -f "$f" ]; then printf '%s\0' "$f"; fi; done |
    tar -c --null -T - -f -
) | tar -x -C "$BASE" || { echo "✗ 写しを作れない"; exit 1; }
{ git -C "$BASE" init -q && git -C "$BASE" add -A -f; } || { echo "✗ 写しの repo を作れない"; exit 1; }

TREE=$(git -C "$BASE" write-tree) || { echo "✗ 写しの木を控えられない"; exit 1; }

WF=.github/workflows/bench.yml
RULE=.claude/rules/bench-watch-after-push.md
# edit <ファイル> <awk の引数...>: awk の出力でファイルを置き換える
edit() {
  local f=$1
  shift
  awk "$@" "$f" > "$WORK/edited" && cat "$WORK/edited" > "$f"
}
# drop <項目>: paths の項目の行を消す (push と pull_request の両方)
drop() { edit "$WF" -v want="- $1" 'index($0, want) == 0'; }
# shellcheck disable=SC2016 # awk の本文
pr_drop() { edit "$WF" -v want="- $1" '/^  pull_request:/ { pr = 1 } !(pr && index($0, want))'; }
add_line() { printf '%s\n' "$2" >> "$1"; }
add_file() { printf '%s\n' "$2" > "$1" && git add -N -f "$1"; }
swap() { edit "$1" -v a="$2" -v b="$3" '{ i = index($0, a); if (i) $0 = substr($0, 1, i - 1) b substr($0, i + length(a)); print }'; }

# run <名前> <期待の rc> <出力に含む文字列> <崩すコマンド...>
run() {
  local name=$1 want=$2 text=$3 out rc
  shift 3
  (cd "$BASE" && "$@") || { ng "$name: 崩せない"; return; }
  if [ "$1" != true ] && git -C "$BASE" diff --quiet; then ng "$name: 何も崩れていない"; return; fi
  out=$("$CHECK" --root "$BASE" 2>&1); rc=$?
  if [ "$rc" -eq "$want" ] && case "$out" in *"$text"*) true ;; *) false ;; esac; then
    ok "$name"
  else
    ng "$name: rc=$rc (期待 $want)、[$text] を含まない。出力:"
    printf '%s\n' "$out" | sed 's/^/      /'
  fi
  git -C "$BASE" read-tree "$TREE" && git -C "$BASE" checkout -q -- . && git -C "$BASE" clean -qfdx || ng "$name: 写しを戻せない"
}

run intact 0 "✓ Bench の paths" true
run entry-missing 1 "bench が読む _tmux.conf が paths に無い" drop _tmux.conf
run module-missing 1 "足す項目: src/safefs/**" drop "'src/safefs/**'"
run hook-missing 1 "_tmux.conf が参照する _claude/hooks/tmux-mark-seen.sh が paths に無い" drop _claude/hooks/tmux-mark-seen.sh
# conf → scripts/tmux_* → bin/lib と、2 段辿った先
run nested-missing 1 "scripts/tmux_server_watchdog.sh が参照する bin/lib/uint.sh が paths に無い" drop bin/lib/uint.sh
# shellcheck disable=SC2016 # 書き込む行の中身
{
  run new-ref 1 "_zshrc が参照する bin/land が paths に無い" add_line _zshrc 'source $HOME/dotfiles/bin/land'
  run root-file 1 "_zshrc が参照する _pryrc が paths に無い" add_line _zshrc 'source $HOME/dotfiles/_pryrc'
  run other-top-dir 1 "_nviminit.lua が参照する theme/colors.yml が paths に無い" add_line _nviminit.lua 'dofile(config_dir .. "/theme/colors.yml")'
  run lua-ref 1 "nvim/lua/dotfiles/basic.lua が参照する scripts/issue_done.sh が paths に無い" add_line nvim/lua/dotfiles/basic.lua 'vim.fn.system("~/dotfiles/scripts/issue_done.sh")'
  run action-ref 1 "setup-nvim/action.yml が参照する scripts/issue_done.sh が paths に無い" add_line .github/actions/setup-nvim/action.yml '      run: scripts/issue_done.sh'
  run sibling-dirname 1 "bin/tmux-toast が参照する bin/lockman が paths に無い" add_line bin/tmux-toast '"$(dirname "$0")/lockman" x'
  run sibling-expansion 1 "bin/tmux-toast が参照する bin/lockman が paths に無い" add_line bin/tmux-toast '"${BASH_SOURCE[0]%/*}/lockman" x'
  run braced-root 1 "_tmux.conf が参照する bin/land が paths に無い" add_line _tmux.conf "run-shell '\${DOTFILES_DIR:-\$HOME/dotfiles}/bin/land'"
  run quoted-root 1 "_zshrc が参照する bin/land が paths に無い" add_line _zshrc '"$ROOT_DIR"/bin/land'
  run lua-concat 1 "nvim/lua/dotfiles/basic.lua が参照する bin/land が paths に無い" add_line nvim/lua/dotfiles/basic.lua 'vim.fn.system(root .. "/bin/land")'
  run awk-ref 1 "scripts/lib/tmux_x.awk が参照する scripts/issue_done.sh が paths に無い" add_file scripts/lib/tmux_x.awk 'BEGIN { system("scripts/issue_done.sh") }'
  run hash-in-quotes 1 "_zshrc が参照する bin/land が paths に無い" add_line _zshrc 'print "a # b"; source $HOME/dotfiles/bin/land'
  run dot-slash 1 "bin/tmux-toast が参照する bin/lockman が paths に無い" add_line bin/tmux-toast 'cd "$HERE" && ./lockman'
  run outside 0 "✓ Bench の paths" add_line _zshrc 'a="$(brew --prefix)/bin/tmux" b="${HOMEBREW_PREFIX}/bin/tmux" c="$HOME/.local/bin/tmux" d=~/src/x/docs/README.md e=https://github.com/x/y/docs/README.md f=$GOPATH/bin/gopls'
  run tight-comment 0 "✓ Bench の paths" add_line _zshrc 'alias x=y #bin/land'
  run system-path 0 "✓ Bench の paths" add_line _zshrc 'alias tm=/opt/homebrew/bin/tmux sw="/usr/bin/swift" t2=$HOMEBREW_PREFIX/bin/tmux'
  run trailing-comment 0 "✓ Bench の paths" add_line _zshrc 'setopt no_beep # 理由は scripts/issue_done.sh を見る'
  run comment-ref 0 "✓ Bench の paths" add_line _zshrc '# bin/land を呼ばない'
}
run new-replace 1 "足す項目: src/slack-bbs/**" add_line src/glogx/go.mod 'replace slack-bbs => ../slack-bbs'
run stale-exempt 1 "例外の bin/mp3toaac は" swap zshlib/_mp3toaac.zsh /bin/mp3toaac /bin/none
run rule-wider 1 "README.md は $RULE が Bench を待てと言うのに" swap "$RULE" '"_zshrc"' '"README.md"'
run rule-single-quote 1 "README.md は $RULE が Bench を待てと言うのに" swap "$RULE" '"_zshrc"' "'README.md'"
run rule-no-quote 1 "README.md は $RULE が Bench を待てと言うのに" swap "$RULE" '"_zshrc"' README.md
run rule-unreadable 1 "読めない項目がある" swap "$RULE" '"_zshrc"' '"_zshrc'
run triggers-differ 1 "push と pull_request の paths が違う: _tmux.conf" pr_drop _tmux.conf

[ "$fails" -eq 0 ] || { echo "✗ $fails 件失敗"; exit 1; }
echo "✓ check_bench_paths"
tt_reached_end
