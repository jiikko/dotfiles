#!/usr/bin/env bash
# 下の dir の中のファイルを git grep で数え上げる。変えたファイルから回すテストを選ぶ道具 (scripts/test_scope.py) が次の行を読む
# test-scope: reads bin scripts
# scripts/lib/tmux_float_geometry.sh の tt_float_new_pane を本物の tmux (隔離したサーバ) で確かめる。
#   - zoom していない window には floating pane を作り、pane id を返す
#   - zoom 中の window には作らず、何も出さずに rc=0 を返す (作ると、その pane が消えるときに tmux 3.7b のサーバが落ちる)
#   - new-pane の引数は if-shell の文字列を通っても 1 byte も変わらない
#   - 対象を渡さない形が /bin/bash (3.2) の set -u で走る (bin/tmux-toast は /bin/bash で走る)
#   - floating pane を作る呼び出し (new-pane) は lib の外に無い
# 🚨 socket 隔離: $TMUX は TMUX_TMPDIR より優先されるため必ず unset し、-L に一意名を付ける。
set -uo pipefail
unset CDPATH
unset TMUX TMUX_PANE

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
LIB="$ROOT_DIR/scripts/lib/tmux_float_geometry.sh"
TMUX_BIN_PATH="${TMUX_BIN:-tmux}"
fails=0
ok() { printf '✓ %s\n' "$1"; }
ng() { printf '✗ %s\n' "$1"; fails=$((fails + 1)); }

# (0) floating pane を作る呼び出しは lib の tt_float_new_pane か、直前の行に `float-guard:` の印のある行だけにある
# (tmux が無い環境でも見る)。zoom の判定を飛ばして new-pane を呼ぶと、同じ形でサーバを落とす。印は、同じコマンド列の中で
# zoom を解いてから作る形 (_tmux.conf の prefix *) に付ける。
# 検出しない形: new-pane を変数・別名 (alias / command-alias) で組む呼び出し、bin・scripts・_tmux.conf の外のファイル
LIB_REL="scripts/lib/tmux_float_geometry.sh"
newpane_re='(^|[[:space:]"'"'"'(;=])(new-pane|newp)([[:space:]"]|$)'
hits=$(git -C "$ROOT_DIR" grep -nE "$newpane_re" -- bin scripts _tmux.conf \
  | grep -vE '^[^:]+:[0-9]+:[[:space:]]*#' | grep -v 'list-commands new-pane') || :
outside=""
guarded=0
while IFS=: read -r f n _; do
  [ -n "$f" ] && [ "$f" != "$LIB_REL" ] || continue
  if [ "$n" -gt 1 ] && grep -q 'float-guard:' <<< "$(sed -n "$((n - 1))p" "$ROOT_DIR/$f")"; then
    guarded=$((guarded + 1))
  else
    outside+="$f:$n"$'\n'
  fi
done <<< "$hits"
if ! grep -q "^$LIB_REL:" <<< "$hits"; then
  ng "前提: lib の new-pane の行を検出できない (検出の形が壊れている)"
elif [ -n "$outside" ]; then
  ng "lib の外で、zoom の判定を通さずに new-pane を呼んでいる (tt_float_new_pane を通すか、zoom を解いてから作って float-guard: の印を付ける):
$outside"
elif [ "$guarded" -lt 1 ]; then
  ng "前提: _tmux.conf の prefix * の float-guard: の行を検出できない (検出の形が壊れている)"
else
  ok "new-pane を呼ぶのは lib の tt_float_new_pane と float-guard: の印のある $guarded 行だけ"
fi

command -v "$TMUX_BIN_PATH" >/dev/null 2>&1 || {
  [ "$fails" -gt 0 ] && exit 1
  printf 'SKIP: tmux が無い環境なので実行系の検査は落とした\n'
  exit 77
}
REAL_TMUX="$(command -v "$TMUX_BIN_PATH")"

# shellcheck source=tests/lib/wait_until.sh
. "$ROOT_DIR/tests/lib/wait_until.sh"
# shellcheck source=tests/tmux/lib/stop_server.sh
. "$ROOT_DIR/tests/tmux/lib/stop_server.sh"
# shellcheck source=scripts/lib/tmux_float_geometry.sh
. "$LIB"

# socket のパスは macOS の上限 (sun_path 104 byte) に収めるため、短い mktemp -d の dir を TMUX_TMPDIR にそのまま使う
WORK="$(mktemp -d)"
TMUX_TMPDIR="$WORK"
export TMUX_TMPDIR
SOCK="dffloat-$$"
T=("$REAL_TMUX" -L "$SOCK" -f /dev/null)
cleanup() { tt_tmux_stop_server "${T[@]}" >/dev/null 2>&1; rm -rf "$WORK"; }
trap cleanup EXIT
# lib は素の tmux を呼ぶので、隔離したサーバへ向ける
tmux() { "${T[@]}" "$@"; }
pane_count() { "${T[@]}" list-panes -t s 2>/dev/null | grep -c . || :; }
GEOM=(-x 60 -y 3 -X 100 -Y 40)

# sleep-ok: dummy: テストの間だけ居ればよいセッションの中身
"${T[@]}" new-session -d -s s -x 200 -y 50 'sleep 600' || { ng "隔離サーバを起こせない"; exit 1; }
# list-commands は、サーバが居なければ起こす。隔離した socket へ、セッションを作った後に打つ
# (セッションの無いサーバはすぐに抜けるので、先に打つと new-session とぶつかる)
if ! grep -q -- '-X x-position' <<< "$("${T[@]}" list-commands new-pane 2>/dev/null)"; then
  [ "$fails" -gt 0 ] && exit 1
  printf 'SKIP: この tmux (%s) は floating pane (new-pane -X) を持たない\n' "$("$REAL_TMUX" -V)"
  exit 77
fi

# (1) zoom していない window には作り、引数は 1 byte も変わらずに届く
# 先頭の ~ (ホームのパスへの展開)・改行 (後ろの空白は落ち、後ろの # はコメントになる)・二重引用符・$ (環境変数の展開)・\ を含める
# shellcheck disable=SC2016 # $HOME を展開させずに渡し、届いた後も展開されていないことを見る
msg='~root/x a"b $HOME \c '"'"'d; e #{pane_id} ~x'$'\n''   2 行目'$'\n''#3 行目'
out="$WORK/msg"
before=$(pane_count)
# shellcheck disable=SC2016 # $1 / $2 は pane の中の sh が展開する
# sleep-ok: dummy: 作った pane が数えられる間だけ居ればよい中身
pid=$(tt_float_new_pane -t s -- -d -P -F '#{pane_id}' "${GEOM[@]}" -- sh -c 'printf "%s" "$1" > "$2"; sleep 600' x "$msg" "$out"); rc=$?
if [ "$rc" -eq 0 ] && [ -n "$pid" ] && [ "$(pane_count)" -eq $((before + 1)) ]; then
  ok "zoom していない window には作って pane id を返す"
else
  ng "zoom していない window: rc=$rc pane=[$pid] pane の数 $before → $(pane_count)"
fi
if tt_wait_until test -s "$out" && [ "$(cat "$out")" = "$msg" ]; then
  ok "引数が if-shell の文字列を通っても変わらない"
else
  ng "引数が変わった: 期待 [$msg] / 届いた [$(cat "$out" 2>/dev/null)]"
fi
[ -n "$pid" ] && "${T[@]}" kill-pane -t "$pid"

# (2) 対象を渡さない形が /bin/bash (3.2) の set -u で走り (空の配列の展開で落ちない)、escape も同じに働く
if [ -x /bin/bash ]; then
  out2="$WORK/msg2"
  pid2=$(REAL_TMUX="$REAL_TMUX" SOCK="$SOCK" LIB="$LIB" MSG="$msg" OUT="$out2" /bin/bash -uc '
    tmux() { "$REAL_TMUX" -L "$SOCK" -f /dev/null "$@"; }
    . "$LIB"
    # sleep-ok: dummy: 作った pane が数えられる間だけ居ればよい中身
    tt_float_new_pane -- -d -P -F "#{pane_id}" -x 60 -y 3 -X 100 -Y 40 -- sh -c "printf \"%s\" \"\$1\" > \"\$2\"; sleep 600" x "$MSG" "$OUT"' 2>&1); rc=$?
  if [ "$rc" -eq 0 ] && [[ "$pid2" == %* ]]; then
    ok "対象を渡さない形が /bin/bash ($(/bin/bash -c 'echo $BASH_VERSION')) の set -u で走る"
  else
    ng "対象を渡さない形 (/bin/bash の set -u): rc=$rc 出力 [$pid2]"
  fi
  if tt_wait_until test -s "$out2" && [ "$(cat "$out2")" = "$msg" ]; then
    ok "/bin/bash でも引数が変わらない"
  else
    ng "/bin/bash で引数が変わった: 期待 [$msg] / 届いた [$(cat "$out2" 2>/dev/null)]"
  fi
  [[ "$pid2" == %* ]] && "${T[@]}" kill-pane -t "$pid2"
else
  ok "対象を渡さない形: /bin/bash が無いので飛ばした"
fi

# (3) zoom 中の window には作らず、何も出さずに rc=0
# sleep-ok: dummy: zoom するために足す 2 つ目の pane の中身
"${T[@]}" split-window -d -t s 'sleep 600'
"${T[@]}" resize-pane -t s -Z
[ "$("${T[@]}" display -p -t s '#{window_zoomed_flag}')" = 1 ] || ng "前提: window を zoom できていない"
before=$(pane_count)
# 作ってしまったら、pane がすぐ抜けてサーバが落ちる中身にする (true)
pid3=$(tt_float_new_pane -t s -- -d -P -F '#{pane_id}' "${GEOM[@]}" -- true); rc=$?
if [ "$rc" -eq 0 ] && [ -z "$pid3" ] && [ "$(pane_count)" -eq "$before" ]; then
  ok "zoom 中の window には作らず、何も出さずに rc=0"
else
  ng "zoom 中の window: rc=$rc pane=[$pid3] pane の数 $before → $(pane_count)"
fi
# (4) 対象を渡さない形 (toast の呼び方) でも、zoom 中の window には作らない
if [ -x /bin/bash ]; then
  before=$(pane_count)
  pid4=$(REAL_TMUX="$REAL_TMUX" SOCK="$SOCK" LIB="$LIB" /bin/bash -uc '
    tmux() { "$REAL_TMUX" -L "$SOCK" -f /dev/null "$@"; }
    . "$LIB"
    tt_float_new_pane -- -d -P -F "#{pane_id}" -x 60 -y 3 -X 100 -Y 40 -- true' 2>&1); rc=$?
  if [ "$rc" -eq 0 ] && [ -z "$pid4" ] && [ "$(pane_count)" -eq "$before" ]; then
    ok "対象を渡さない形でも zoom 中の window には作らない"
  else
    ng "対象を渡さない形の zoom 中: rc=$rc 出力 [$pid4] pane の数 $before → $(pane_count)"
  fi
fi
# sleep-ok: negative: 作っていれば pane が抜けてサーバが落ちる。落ちないことは待つ条件が無いので時間で見る
sleep 1
if "${T[@]}" list-sessions >/dev/null 2>&1; then
  ok "zoom 中に作ろうとした後もサーバが生きている"
else
  ng "zoom 中に作ろうとした後にサーバが落ちた"
fi

if [ "$fails" -gt 0 ]; then
  printf '✗ %d 件失敗\n' "$fails"
  exit 1
fi
printf 'OK: tt_float_new_pane\n'
