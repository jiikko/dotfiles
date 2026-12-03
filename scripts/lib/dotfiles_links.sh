# shellcheck shell=bash
# ~/dotfiles を指す symlink の列挙と判定 (読み取りだけ)。
# setup.sh (zsh) の掃除と tests/claude/test_dangling_symlinks.sh (bash) の検査が、見る場所と条件をここから得る。
# 🚨 消す口をここに置かない。消すのは setup.sh だけで、検査は報告だけにする (検査が消し始めると、make test が利用者の HOME を書き換える)。
# bash と zsh の両方から source するので、配列と方言の展開を使わない。

# dotfiles_links_find_deep <根>: 根の下の symlink を深さを切らずに列挙する。
# 🚨 深さを切らない。置き場所の深さを決め打つと、setup.sh が深い所 (~/.config/nvim/init.lua) へ張り始めたときに
# 検査も掃除も気づかないうちに対象外にする。深さ制限を足すならここ 1 か所で、検査の canary A がそれを落とす。
dotfiles_links_find_deep() {
  [ -d "$1" ] || return 0
  find "$1" -type l 2>/dev/null
  return 0
}

# dotfiles_links_scan: setup.sh がリンクを張る場所の symlink を 1 行 1 本で出す。
# setup.sh が $HOME 直下・~/.claude・~/.config 以外へ張り始めたら、ここに根を足す。
# $HOME 直下だけ深さ 1 (ホーム全部の走査になるため)。
dotfiles_links_scan() {
  find "$HOME" -maxdepth 1 -type l 2>/dev/null
  dotfiles_links_find_deep "$HOME/.claude"
  dotfiles_links_find_deep "$HOME/.config"
  return 0
}

# dotfiles_link_state <パス>: 1 語を出す。
#   other    絶対パスでない / symlink でない / リンク先の文字列が $HOME/dotfiles/ で始まらない / `.` `..` `//` の段を含む (dotfiles の外へ出うる)
#   alive    リンク先が在る
#   dangling リンク先が無いと言い切れる (消してよい)
#   unknown  リンク先が在るか確かめられない (消さない)
# 「無いと言い切れる」は、リンク先から上へ辿って最初に在るものが dotfiles の中 ($HOME/dotfiles 自身を含む) のディレクトリで、
# 中を辿れる (検索の権限がある) とき。辿れないディレクトリの下は [ -e ] が偽になるので、それを無いと読まない。
dotfiles_link_state() {
  local link=$1 target p q
  # 列挙は 1 行 1 本なので、改行を含む名前は分かれて相対パスの断片が来る。絶対パスでないものは判定しない
  case "$link" in /*) ;; *) echo other; return 0 ;; esac
  if [ ! -L "$link" ]; then echo other; return 0; fi
  if ! target=$(readlink "$link"); then echo unknown; return 0; fi
  case "$target" in
    "$HOME"/dotfiles/*) ;;
    *) echo other; return 0 ;;
  esac
  # `//` と末尾の `/` も除く (末尾 `/` 付きのパスへの -L は symlink を辿るので、下の symlink の判定が抜ける)
  case "$target/" in
    */./* | */../* | *//*) echo other; return 0 ;;
  esac
  if [ -e "$link" ]; then echo alive; return 0; fi
  p=$target
  while [ ! -e "$p" ] && [ ! -L "$p" ]; do
    q=${p%/*}
    [ -n "$q" ] && [ "$q" != "$p" ] || break
    p=$q
  done
  case "$p" in
    "$HOME"/dotfiles | "$HOME"/dotfiles/*) ;;
    *) echo unknown; return 0 ;;
  esac
  # p がリンク先そのもの (在るのに link が辿れない = 途中の権限・壊れた連鎖) か、ディレクトリでないか、中を辿れないなら言い切れない。
  # dotfiles の中の symlink も言い切れない (辿った先が dotfiles の外かもしれない)。$HOME/dotfiles 自身が symlink なのは
  # 置き方の 1 つ (指す先が dotfiles そのもの) なので、下の段の検査は $HOME/dotfiles の手前で止める
  if [ "$p" = "$target" ] || [ ! -d "$p" ] || [ ! -x "$p" ]; then
    echo unknown
    return 0
  fi
  # p だけでなく、$HOME/dotfiles から p までの段のどれが symlink でも言い切れない
  q=$p
  while [ "$q" != "$HOME/dotfiles" ]; do
    if [ -L "$q" ]; then echo unknown; return 0; fi
    q=${q%/*}
  done
  echo dangling
}
