#!/usr/bin/env bash
# scripts/lib/dotfiles_links.sh の判定 (dotfiles_link_state) が、setup.sh に消させてよい形だけを dangling と言うこと。
# setup.sh の掃除はこの判定を見て rm するので、dangling の誤りは利用者のリンクを消す。
# HOME を一時 dir に差し替え、$HOME/dotfiles を実ディレクトリにして、辿れないディレクトリの形も作る。

set -euo pipefail
unset CDPATH

ROOT_DIR=$(cd "$(dirname "$0")/../.." && pwd)
work=$(mktemp -d)
cleanup() { chmod -R u+rwx "$work" 2>/dev/null; rm -rf "$work"; }
trap cleanup EXIT

export HOME="$work/home"
# shellcheck source=scripts/lib/dotfiles_links.sh
. "$ROOT_DIR/scripts/lib/dotfiles_links.sh"

d="$HOME/dotfiles"
mkdir -p "$d/sub" "$d/locked/inner" "$HOME/.config/a/b/c" "$HOME/.claude" "$work/outside"
touch "$d/file"
ln -s "$d/sub" "$d/subalias"

fail=0
expect() {
  local want=$1 link=$2 got
  got=$(dotfiles_link_state "$link")
  if [ "$got" != "$want" ]; then
    echo "FAIL: $link -> $(readlink "$link" 2>/dev/null || echo '(not a link)'): want $want, got $got" >&2
    fail=1
  else
    echo "ok: $want  ${link#"$work"/}"
  fi
}

l="$HOME/.config/a/b/c"
ln -s "$d/gone" "$l/dangling_top"
ln -s "$d/sub/gone" "$l/dangling_sub"
ln -s "$d/nope1/nope2/gone" "$l/dangling_deep"   # 上へ辿ると $d/sub でなく $d 自身に当たる
ln -s "$d/file" "$l/alive"
ln -s "$d/sub" "$l/alive_dir"
ln -s "/__not_dotfiles__" "$l/other_abs"
ln -s "../../gone" "$l/other_rel"
ln -s "$d/../gone" "$l/dotdot"
ln -s "$d/./gone" "$l/dot"
ln -s "$d/sub/../gone" "$l/dotdot_mid"
ln -s "$d" "$l/dotfiles_itself"                  # $HOME/dotfiles/ で始まらない (前方の一致を / で区切る)
ln -s "${d}x/gone" "$l/prefix_lookalike"         # $HOME/dotfilesx は dotfiles ではない
ln -s "$d/file/child" "$l/under_file"            # 途中がファイル (ENOTDIR)
ln -s "$d/subalias/gone" "$l/via_symlink"        # 途中が symlink: 辿った先で消せるか言い切らない
ln -s "$d/locked/inner/gone" "$l/under_locked"   # 途中を辿れない
mkdir -p "$work/outside/real"
ln -s "$work/outside" "$d/ext"                  # dotfiles の中から外へ出る symlink
ln -s "$d/ext/real/gone" "$l/via_ancestor_symlink"   # 最初に在る段 (ext/real) の祖先が symlink
ln -s "$d/subalias//gone" "$l/double_slash"       # 末尾 / 付きの -L は symlink を辿るので、// で抜けないこと
ln -s "$d/gone/" "$l/trailing_slash"           # 前の claude_links.sh が skill の dir へ張った形
ln -s "$d/sub/" "$l/trailing_slash_alive"
ln -s "$d/subalias/gone/" "$l/trailing_slash_via_symlink"
touch "$work/outside/plain"
expect dangling "$l/dangling_top"
expect dangling "$l/dangling_sub"
expect dangling "$l/dangling_deep"
expect alive "$l/alive"
expect alive "$l/alive_dir"
expect other "$l/other_abs"
expect other "$l/other_rel"
expect other "$l/dotdot"
expect other "$l/dot"
expect other "$l/dotdot_mid"
expect other "$l/dotfiles_itself"
expect other "$l/prefix_lookalike"
expect other "$work/outside/plain"
expect unknown "$l/under_file"
expect unknown "$l/via_symlink"
expect unknown "$l/via_ancestor_symlink"
expect other "$l/double_slash"
expect dangling "$l/trailing_slash"
expect alive "$l/trailing_slash_alive"
expect unknown "$l/trailing_slash_via_symlink"
# 名前に改行を含むリンクは列挙で分かれ、断片 (相対パス) が判定に来る。cwd の同名のリンクを判定しない
mkdir -p "$work/cwd"
ln -s "$d/gone" "$work/cwd/victim"
(cd "$work/cwd" && [ "$(dotfiles_link_state victim)" = other ]) || { echo "FAIL: 相対パス victim を other と言わない (cwd のリンクを判定した)" >&2; fail=1; }
chmod 000 "$d/locked"
expect unknown "$l/under_locked"
chmod 755 "$d/locked"

# $HOME/dotfiles 自身が symlink (repo を別の場所に置いた形) でも、その下の無いものは dangling と言い切る。
# 下の symlink (subalias) は引き続き unknown
mv "$d" "$work/repo"
ln -s "$work/repo" "$d"
expect dangling "$l/dangling_top"
expect dangling "$l/dangling_deep"
expect alive "$l/alive"
expect unknown "$l/via_symlink"
rm "$d"
mv "$work/repo" "$d"

# HOME が相対パスなら判定しない (上へ辿るループは cwd を基準にし、リンクの置き場を基準にする -e と食い違う)
mkdir -p "$work/rd/h/dotfiles/s" "$work/rc/h/dotfiles/s"
touch "$work/rd/h/dotfiles/s/real"
ln -s "h/dotfiles/s/real" "$work/rd/lnk"
chmod 000 "$work/rd/h/dotfiles/s"
rel=$(cd "$work/rc" && HOME=h dotfiles_link_state "$work/rd/lnk")
chmod 755 "$work/rd/h/dotfiles/s"
if [ "$rel" != other ]; then
  echo "FAIL: HOME が相対パスのとき other でない (got ${rel}。在るものを指すリンクを dangling と読みうる)" >&2
  fail=1
fi

# 列挙: 深い所・隠し名・$HOME 直下を拾い、$HOME 直下より深い所 (~/.config・~/.claude の外) は拾わない
ln -s "$d/gone" "$HOME/.claude/.hidden"
ln -s "$d/gone" "$HOME/.top"
mkdir -p "$HOME/elsewhere"
ln -s "$d/gone" "$HOME/elsewhere/not_scanned"
# 改行で終わる名前のディレクトリの下のリンクは、列挙で分かれて根の外の絶対パス ($HOME/elsewhere/victim) を作る
nl_dir="$HOME/.config/x$(printf '\n_')"
nl_dir=${nl_dir%_}
mkdir -p "$nl_dir$HOME/elsewhere"
ln -s "$d/gone" "$nl_dir$HOME/elsewhere/victim"
scan=$(dotfiles_links_scan)
for want in "$l/dangling_deep" "$HOME/.claude/.hidden" "$HOME/.top"; do
  if ! grep -qxF "$want" <<<"$scan"; then
    echo "FAIL: dotfiles_links_scan が $want を拾わない" >&2
    fail=1
  fi
done
if grep -qxF "$HOME/elsewhere/victim" <<<"$scan"; then
  echo "FAIL: dotfiles_links_scan が改行を含むパスを分けて、根の外の $HOME/elsewhere/victim を出した" >&2
  fail=1
fi
if grep -qxF "$HOME/elsewhere/not_scanned" <<<"$scan"; then
  echo "FAIL: dotfiles_links_scan が根の外 ($HOME/elsewhere) を拾った" >&2
  fail=1
fi

[ "$fail" -eq 0 ] || exit 1
echo "OK: dotfiles_link_state / dotfiles_links_scan"
