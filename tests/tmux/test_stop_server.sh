#!/usr/bin/env bash
# test-scope: reads tests/tmux/lib/ask_server.sh
# tests/tmux/lib/stop_server.sh の tt_tmux_stop_server が、サーバの hook のジョブが済むまで待ってから返すことを固定する。
# 待たずに返すと、呼び出し側の rm -rf の後にジョブが書き、隔離 dir が $TMPDIR に作り直される。
# 🚨 socket 隔離: $TMUX は TMUX_TMPDIR より優先されるため必ず unset し、-L に一意名を付ける。
set -uo pipefail
unset CDPATH
unset TMUX TMUX_PANE

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
TMUX_BIN_PATH="${TMUX_BIN:-tmux}"
fails=0
ok() { printf '✓ %s\n' "$1"; }
ng() { printf '✗ %s\n' "$1"; fails=$((fails + 1)); }

command -v "$TMUX_BIN_PATH" >/dev/null 2>&1 || {
  printf 'SKIP: tmux が無い環境なので実行系の検査は落とした\n'
  exit 77
}

# shellcheck source=tests/lib/wait_until.sh
. "$ROOT_DIR/tests/lib/wait_until.sh"
# shellcheck source=tests/tmux/lib/stop_server.sh
. "$ROOT_DIR/tests/tmux/lib/stop_server.sh"

# socket のパスは macOS の上限 (sun_path 104 byte) に収めるため、短い mktemp -d の dir を TMUX_TMPDIR にそのまま使う
WORK="$(mktemp -d)"
TMUX_TMPDIR="$WORK"
export TMUX_TMPDIR
SOCK="dfstop-$$"
REAL_TMUX="$(command -v "$TMUX_BIN_PATH")"
T=("$REAL_TMUX" -L "$SOCK" -f /dev/null)
hung=""
cleanup() { [ -z "$hung" ] || kill -CONT "$hung" 2>/dev/null; tt_tmux_stop_server "${T[@]}" >/dev/null 2>&1; rm -rf "$WORK"; }
trap cleanup EXIT

# (1) session-closed の hook のジョブ (少し遅れて印を書く) が済むまで返らない
# sleep-ok: dummy: kill-server で閉じるセッションの中身
"${T[@]}" new-session -d -s a 'sleep 300' || { ng "隔離サーバを起こせない"; exit 1; }
pid="$("${T[@]}" display -p '#{pid}')"
# sleep-ok: window: hook のジョブがサーバより遅れて書く窓を作る
"${T[@]}" set-hook -g session-closed "run-shell 'sleep 0.5; : > \"$WORK/hook-done\"'"
tt_tmux_stop_server "${T[@]}"; rc=$?
if [ "$rc" -eq 0 ] && [ -e "$WORK/hook-done" ]; then
  ok "hook のジョブが印を書き終えてから返る"
else
  ng "hook のジョブを待たずに返った (rc=${rc}、印: $([ -e "$WORK/hook-done" ] && echo あり || echo なし))"
fi
if pgrep -g "$pid" >/dev/null 2>&1; then
  ng "返った後もサーバ ($pid) のプロセスグループが残っている"; ps -o pid,pgid,command -g "$pid"
else
  ok "返った時点でサーバのプロセスグループは空"
fi

# (2) サーバが居なければ何も待たずに 0 を返す
tt_tmux_stop_server "${T[@]}"; rc=$?
[ "$rc" -eq 0 ] && ok "サーバが居なければ 0 を返す" || ng "サーバが居ないのに rc=$rc"

# (3) 応答しないサーバでは、止まらずに 1 を返す
# sleep-ok: dummy: 止めるサーバのセッションの中身
if "${T[@]}" new-session -d -s b 'sleep 300' && pid="$("${T[@]}" display -p '#{pid}')" && hung="$pid" && kill -STOP "$pid"; then
  export ROOT_DIR
  # shellcheck disable=SC2016  # 中の $ は起こした bash が展開する
  TT_TMUX_REPLY_SECS=1 "$RUNTIMEOUT" 60 bash -c '
    . "$ROOT_DIR/tests/lib/wait_until.sh"; . "$ROOT_DIR/tests/tmux/lib/stop_server.sh"; tt_tmux_stop_server "$@"' _ "${T[@]}" 2>"$WORK/hung.err"; rc=$?
  kill -CONT "$pid"; hung=""
  [ "$rc" -eq 1 ] && grep -q '応答しない' "$WORK/hung.err" \
    && ok "応答しないサーバでは、知らせて 1 を返す" || ng "応答しないサーバで rc=$rc (124 = 返らない): $(cat "$WORK/hung.err")"
else
  ng "応答しないサーバを用意できない"
fi

# (4) 上限を 0 にすると、Go でビルドする runtimeout を起こさずに止める
# sleep-ok: dummy: 止めるサーバのセッションの中身
"${T[@]}" new-session -d -s c 'sleep 300' || ng "隔離サーバを起こせない"
pid="$("${T[@]}" display -p '#{pid}')"
export ROOT_DIR
# shellcheck disable=SC2016  # 中の $ は起こした bash が展開する
env -u RUNTIMEOUT TT_TMUX_REPLY_SECS=0 bash -c '
  . "$ROOT_DIR/tests/lib/wait_until.sh"; . "$ROOT_DIR/tests/tmux/lib/stop_server.sh"; tt_tmux_stop_server "$@" && [ -z "${RUNTIMEOUT:-}" ]' _ "${T[@]}"; rc=$?
if [ "$rc" -eq 0 ] && ! pgrep -g "$pid" >/dev/null 2>&1; then ok "上限が 0 なら、runtimeout を起こさずに止める"; else ng "上限 0 で止められないか、runtimeout を解決した (rc=$rc)"; fi

# (5) 問い合わせられないのを、サーバが居ないと読まない
for case5 in 'runtimeout が無い' 'runtimeout のパスが違う' '秒数が読めない' 'tmux が無い'; do
  (
    t=("${T[@]}")
    case "$case5" in
      'runtimeout が無い') unset RUNTIMEOUT ;;
      'runtimeout のパスが違う') RUNTIMEOUT=/nonexistent/runtimeout ;;
      '秒数が読めない') TT_TMUX_REPLY_SECS=15s ;;
      'tmux が無い') t=(/nonexistent/tmux -L "$SOCK") ;;
    esac
    tt_tmux_stop_server "${t[@]}"
  ) 2>"$WORK/noask.err"; rc=$?
  [ "$rc" -eq 1 ] && grep -q '問い合わせられない' "$WORK/noask.err" \
    && ok "問い合わせられなければ、知らせて 1 を返す ($case5)" || ng "問い合わせられないのに rc=$rc ($case5): $(cat "$WORK/noask.err")"
done

[ "$fails" -eq 0 ] || { printf '✗ %d 件失敗\n' "$fails"; exit 1; }
printf 'OK: tt_tmux_stop_server\n'
