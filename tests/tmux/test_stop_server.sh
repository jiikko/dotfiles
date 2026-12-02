#!/usr/bin/env bash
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
cleanup() { tt_tmux_stop_server "${T[@]}" >/dev/null 2>&1; rm -rf "$WORK"; }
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

[ "$fails" -eq 0 ] || { printf '✗ %d 件失敗\n' "$fails"; exit 1; }
printf 'OK: tt_tmux_stop_server\n'
