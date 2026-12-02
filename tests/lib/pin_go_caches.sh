# shellcheck shell=sh
# tests/lib/pin_go_caches.sh — HOME を差し替えるテストが、差し替える前に source する。
# go の module cache と build cache の場所を今の (実の) 値で環境変数に固定する。
#
# 🚨 `export HOME=...` より前に source する。後だと、差し替えた HOME の下の場所を固定する。
#
# 固定しないと何が起きるか: 本物の _tmux.conf を読むサーバや scripts/ の道具は bin/tmux-toast →
# bin/termwidth を起こし、未ビルドの checkout (新しい worktree) では bin/lib/go_autobuild.zsh が
# その場で go build する。go は GOMODCACHE を GOPATH (goenv は $HOME/go/<バージョン>、素の go は
# $HOME/go) から、GOCACHE を $HOME/Library/Caches から組むので、差し替えた HOME の下に module を
# 取得し直す (ネットワークに出る)。module cache のファイルは読み取り専用で、テストの後始末の
# `rm -rf` が消せず、一時 dir ごと残る。
#
# 後始末で `chmod -R u+w` してから消す形にしない。残骸は消えるが、テストのたびの取得と、空の
# build cache からの全ビルドが残る。
#
# GOENV (`go env -w` の書き先。$HOME/Library/Application Support/go/env) は固定しない。
# 固定すると、HOME の隔離を頼りに `go env -w` を打つテストが実のファイルを書き換える。

if [ -z "${GOMODCACHE:-}" ] || [ -z "${GOCACHE:-}" ]; then
  # go が無い環境では何もしない (自動ビルドの側が「go が無い」と案内する)
  if _pgc_out="$(go env GOMODCACHE GOCACHE 2>/dev/null)"; then
    {
      IFS= read -r _pgc_mod || _pgc_mod=''
      IFS= read -r _pgc_build || _pgc_build=''
    } <<_PGC_EOF_
$_pgc_out
_PGC_EOF_
    # 絶対パスだけを採る (GOCACHE=off や壊れた出力を固定しない)
    case "$_pgc_mod" in /*) [ -n "${GOMODCACHE:-}" ] || export GOMODCACHE="$_pgc_mod" ;; esac
    case "$_pgc_build" in /*) [ -n "${GOCACHE:-}" ] || export GOCACHE="$_pgc_build" ;; esac
  fi
  unset _pgc_out _pgc_mod _pgc_build
fi
