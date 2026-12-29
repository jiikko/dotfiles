#!/usr/bin/env bash
# _tmux.conf の alert-bell の帯 (display-message) が出ている間も、打ったキーがペインへ届くことを固定する。
#
# 🚨 display-message に -N を付けると、表示中のキー入力は捨てられる (tmux 3.7c で実測)。
# Claude Code の応答完了のベル (_claude/hooks/tmux-pane-state.sh) は別 window で作業している最中に鳴るので、
# 帯の 800ms に打った文字が消える。IME で変換中の文字は確定の瞬間にまとめてキーとして届くので、変換中の文が丸ごと消える。
#
# send-keys は key table とクライアントのキー処理を通らないので、この挙動は再現できない。pty で attach した
# クライアントへ書く (verify-interactive-prompt-with-pty-driver.md)。
#
# 🚨 socket 隔離: $TMUX は TMUX_TMPDIR より優先されるので、必ず unset してユニークな -L を使う
# (_claude/rules/tmux-probe-requires-socket-isolation.md)。
set -uo pipefail
unset CDPATH TMUX TMUX_PANE

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
CONF="$ROOT_DIR/_tmux.conf"
SOCK="bellkeys-$$"
TMP_DIR="$(mktemp -d)"
# HOME も分ける。conf を読んだサーバは、抜けるときに ~/.tmux_history を書き直す
TMUX_TMPDIR="$TMP_DIR"
export TMUX_TMPDIR
# shellcheck source=tests/tmux/lib/isolate_env.sh
. "$ROOT_DIR/tests/tmux/lib/isolate_env.sh"
# shellcheck source=tests/lib/wait_until.sh
. "$ROOT_DIR/tests/lib/wait_until.sh"
# shellcheck source=tests/tmux/lib/stop_server.sh
. "$ROOT_DIR/tests/tmux/lib/stop_server.sh"
# shellcheck source=tests/tmux/lib/kill_socket.sh
. "$ROOT_DIR/tests/tmux/lib/kill_socket.sh"
cleanup() {
  tt_tmux_stop_server tmux -L "$SOCK" || :
  tt_tmux_kill_socket "$SOCK" || {
    printf '✗ 隔離サーバを止められなかった (上の stderr の回収手順を実行すること)\n' >&2
    rm -rf "$TMP_DIR"
    exit 1
  }
  rm -rf "$TMP_DIR"
}
trap cleanup EXIT

if tmux -L "$SOCK" ls >/dev/null 2>&1; then
  printf '✗ 隔離できていない (このソケットに既存サーバがある)\n' >&2
  exit 1
fi

TMUX_BIN="$(type -P tmux)"
tmux -L "$SOCK" -f "$CONF" new-session -d -s s -x 100 -y 20 cat 2>/dev/null
tmux -L "$SOCK" new-window -d -t s: cat
# conf の帯 (index 0) の後ろに印を足す。印で確かめるのは alert-bell の hook が発火したことまでで、帯の表示そのものは見ていない
# (同じ hook の後ろなので、帯の display-message が走った後に書かれる。帯が描かれたかは端末の描画を読まないと分からない)。
# 発火を確かめてからキーを打つので、bell が鳴らないまま緑になる形は防ぐ
MARK="$TMP_DIR/fired"
tmux -L "$SOCK" set-hook -ag alert-bell "run-shell 'echo fired >> $MARK'"
hidden_tty="$(tmux -L "$SOCK" display -p -t 's:{end}' '#{pane_tty}')"
front_pane="$(tmux -L "$SOCK" display -p -t 's:{start}' '#{pane_id}')"

python3 -u - "$TMUX_BIN" "$SOCK" "$hidden_tty" "$front_pane" "$MARK" <<'PY'
import os, pty, subprocess, sys, threading, time
tmux, sock, hidden_tty, front, mark = sys.argv[1:]
def t(*a):
    return subprocess.run([tmux, "-L", sock, *a], capture_output=True, text=True, stdin=subprocess.DEVNULL, timeout=10).stdout
def wait(cond, limit):
    end = time.monotonic() + limit
    while time.monotonic() < end:
        if cond():
            return True
        time.sleep(0.02)
    return False

# 🚨 pty の子には TERM を与える。CI runner は TERM 未設定で、その pty の `tmux attach` は何も出さずに即終了する
child_env = dict(os.environ)
child_env.setdefault("TERM", "xterm-256color")
pid, fd = pty.fork()
if pid == 0:
    os.execvpe(tmux, [tmux, "-L", sock, "attach", "-t", "s:{start}"], child_env)
# クライアントの描画を読み捨てる。読まないと pty のバッファが埋まり、クライアントが書き込みで止まる
def drain():
    try:
        while os.read(fd, 65536):
            pass
    except OSError:
        pass
threading.Thread(target=drain, daemon=True).start()
try:
    if not wait(lambda: t("list-clients").strip() != "", 10):
        print("✗ ハーネス異常: pty のクライアントが attach しない"); sys.exit(1)
    with open(hidden_tty, "w") as f:
        f.write("\a")
    rang = time.monotonic()
    if not wait(lambda: os.path.exists(mark), 10):
        print("✗ ハーネス異常: 隠れた window のベルで alert-bell が発火しない"); sys.exit(1)
    lag = time.monotonic() - rang
    # 帯は 800ms。それを過ぎてから打つと、-N があっても届いて緑になる
    if lag > 0.6:
        print(f"✗ 判定不能: alert-bell の発火まで {lag:.2f}s かかり、帯が出ている間に打てない"); sys.exit(1)
    os.write(fd, b"typed-during-band")
    if wait(lambda: "typed-during-band" in t("capture-pane", "-p", "-t", front), 3):
        print("✓ alert-bell の帯が出ている間に打ったキーがペインへ届く")
        sys.exit(0)
    print("✗ alert-bell の帯が出ている間に打ったキーが捨てられた (display-message の -N を疑う)")
    sys.exit(1)
finally:
    os.kill(pid, 9)
    os.waitpid(pid, 0)
PY
