# shellcheck shell=bash
# tests/tmux/lib/ask_server.sh — 隔離した tmux サーバへの問い合わせに時間の上限を付ける。stop_server.sh と kill_socket.sh が使う。
# bash と zsh の両方から source する。
#
# 🚨 固まったサーバ (floating pane の無限ループなど) では client も返らないので、上限なしで問い合わせると後始末ごと止まる。
#
# 上限の秒数は TT_TMUX_REPLY_SECS (無ければ 15。混んだマシンの遅いサーバを、固まったと読まない長さ)。
# 上限を付ける runtimeout は Go でビルドする。Go の無い所 (計測の job) では、0 (上限なし) を入れてから使うと runtimeout を起こさない。

# tt__ask_init は runtimeout を用意する。PATH や HOME を差し替える前に呼ぶ
tt__ask_init() { # tt__ask_init <リポジトリルート>
  if [ "${TT_TMUX_REPLY_SECS:-}" = 0 ]; then return 0; fi
  # shellcheck source=bin/lib/runtimeout.sh
  . "$1/bin/lib/runtimeout.sh" && runtimeout_resolve "$1"
}

# tt__within は上限までコマンドを走らせる。戻り値はコマンドのもの / 124 = 時間切れ / 2 = 走らせていない (runtimeout か一時ファイルを用意できない) /
# 125〜127 = runtimeout が起こせない (秒数の誤り・コマンドが無い)。tmux の client 自身は 0 か 1 を返すので、それ以外を「サーバが居ない」と読まない
tt__within() { # tt__within <コマンド...>
  local secs="${TT_TMUX_REPLY_SECS:-15}"
  if [ "$secs" = 0 ]; then "$@"; return; fi
  [ -n "${RUNTIMEOUT:-}" ] || return 2
  "$RUNTIMEOUT" "$secs" "$@"
}

# tt__ask は上限までコマンドを走らせ、標準出力の最初の 1 行を変数へ入れる。戻り値は tt__within と同じ
# 🚨 `set -e` の呼び出し元 (trap から呼ぶテストがある) では、どちらも `|| …` で受ける。受けないと、サーバが居ないだけで後始末がそこで終わる
# 🚨 答えを $(…) で直に受けない。tmux の client は自分の stdout をサーバへ渡すので、固まったサーバがパイプを握り、client を止めても返らない
tt__ask() { # tt__ask <出力変数名> <コマンド...>
  local __var="$1" __file="" __line="" __rc=0; shift
  __file=$(mktemp) || return 2
  tt__within "$@" >"$__file" 2>/dev/null || __rc=$?
  IFS= read -r __line <"$__file" || :
  rm -f -- "$__file"
  printf -v "$__var" '%s' "$__line"
  return "$__rc"
}
