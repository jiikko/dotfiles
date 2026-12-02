# shellcheck shell=bash
# tests/tmux/lib/stop_server.sh — 隔離した tmux サーバを止め、サーバと hook のジョブが抜けるまで待つ。
# bash と zsh の両方から source する (test_tmux.sh / test_smooth_scroll.sh は zsh)。
# 呼ぶ前に tests/lib/wait_until.sh を source しておく。
#
# 🚨 `kill-server` の直後に隔離 dir を `rm -rf` しない。kill-server はサーバが抜ける前に返り、
#   抜けるときに history-file (_tmux.conf の ~/.tmux_history) を書き、session-closed の hook
#   (scripts/tmux_log_session_closed.sh) の run-shell がサーバに問い合わせられないまま観測ログ ($HOME/.cache) を
#   mkdir -p して書く。隔離した HOME が消した dir の下にあると、$TMPDIR に home/ だけの dir を作り直す。
#   hook のジョブはサーバのプロセスグループ (= サーバの pid。サーバは daemon になるときに setsid する) に入るので、
#   そのグループが空になるまで待つ。サーバの pid だけを待つと、サーバの後まで走るジョブを取り逃がす。
#
# 使い方: tt_tmux_stop_server <tmux を呼ぶ argv>   例: tt_tmux_stop_server tmux -L "$SOCK"
# 戻り値: 0 = グループが空になった (サーバが元から居ない場合も含む) / 1 = 待ちきれなかった (stderr に 🚨)
tt__tmux_pgrp_empty() { ! pgrep -g "$1" >/dev/null 2>&1; }
tt_tmux_stop_server() {
  local pid
  pid=$("$@" display -p '#{pid}' 2>/dev/null) || pid=""
  "$@" kill-server >/dev/null 2>&1 || :
  # pgrep -g に 0 や空を渡すと自分のグループを指すので、ここで弾く
  case "$pid" in ''|0|*[!0123456789]*) return 0 ;; esac
  tt_wait_until tt__tmux_pgrp_empty "$pid" && return 0
  printf '🚨 tt_tmux_stop_server: サーバ (pid %s) のプロセスグループが待っても空にならない:\n' "$pid" >&2
  ps -o pid,ppid,pgid,command -g "$pid" >&2 2>/dev/null || :
  return 1
}
