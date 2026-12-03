#!/usr/bin/env bash
# scripts/tmux_periodic_save.sh (周期スナップショットの長寿命ドライバ) の unit テスト。
#
# continuum の毎秒 fork な interpolation 方式を置き換えた実装なので、置き換えで失われては
# 困る性質を pin する:
#   (1) 1 周で保存 wrapper を quiet 起動し、continuum の最終保存時刻も進める
#   (2) default socket 以外では完全 no-op (共有の last を上書きしない)
#   (3) サーバ pid が消えていたら保存せず終了する (取り残しが本番を触らない)
#   (4) 二重起動は先任が生きている限り退く (conf 再 source 対策)
#   (5) 保存スクリプト未解決でも無害終了 + 記録
# TT_PERIODIC_ONESHOT=1 で無限ループを 1 周に縮め、間隔は @continuum-save-interval を
# stub で 0 に落として即時実行させる (0 は既定へ丸められるので TT_PERIODIC_DEFAULT_MINUTES で制御)。
set -euo pipefail
unset CDPATH
unset TMUX TMUX_PANE 2>/dev/null || true

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
SCRIPT="$ROOT_DIR/scripts/tmux_periodic_save.sh"
TMP_DIR="$(mktemp -d)"
FAKE_PIDS=()
source "$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)/lib/stub_env.sh"
cleanup() {
  for p in "${FAKE_PIDS[@]:-}"; do kill "$p" 2>/dev/null || true; done
  rm -rf "$TMP_DIR"
}
trap cleanup EXIT



CALLS="$TMP_DIR/calls.log"; : > "$CALLS"; export CALLS
mkdir -p "$TMP_DIR/bin" "$TMP_DIR/state"

cat > "$TMP_DIR/bin/tmux" <<'EOS'
#!/bin/sh
echo "tmux $*" >> "$CALLS"
case "$1" in
  display-message) printf '%s\n' "${STUB_SOCKET_PATH:-}" ;;
  show)
    case "$*" in
      *@continuum-save-interval*)        printf '%s\n' "${STUB_INTERVAL:-}" ;;
      *@resurrect-save-script-path*)     printf '%s\n' "${STUB_SAVE_SCRIPT:-}" ;;
    esac ;;
esac
EOS
chmod +x "$TMP_DIR/bin/tmux"

cat > "$TMP_DIR/bin/fake_save.sh" <<'EOS'
#!/bin/sh
echo "save $*" >> "$CALLS"
[ -n "${STUB_SAVE_FAIL:-}" ] && exit 1
exit 0
EOS
chmod +x "$TMP_DIR/bin/fake_save.sh"

STUB_PATH="$TMP_DIR/bin:/usr/bin:/bin"
LOG="$TMP_DIR/trigger.log"

. "$ROOT_DIR/tests/tmux/lib/stub_assert_helper.sh"

# sleep 0 相当にするため既定間隔を 0 分にはできない (0 は既定へ丸める仕様) ので、
# sleep を即返す stub で置き換える
# sleep-ok: stub: PATH 上の sleep の stub (呼び出しを記録して即返す)
cat > "$TMP_DIR/bin/sleep" <<'EOS'
#!/bin/sh
echo "sleep $*" >> "$CALLS"
exit 0
EOS
chmod +x "$TMP_DIR/bin/sleep"  # sleep-ok: stub: sleep の stub の配置

run_periodic() {  # $1=fake server pid, 以降は env で制御
  TT_TRIGGER_LOG="$LOG" TT_PERIODIC_STATE_DIR="$TMP_DIR/state" TT_PERIODIC_ONESHOT=1 \
    run "$STUB_PATH" "$SCRIPT" "$1"
}

# --- (1) 正常系: 保存が走り timestamp が進み記録される --------------------------------
reset_calls; : > "$LOG"
tt_spawn_fake_proc; FAKE="$REPLY_PID"
STUB_SOCKET_PATH="$TT_DEFAULT_SOCK" STUB_SAVE_SCRIPT="$TMP_DIR/bin/fake_save.sh" \
  run_periodic "$FAKE"
[[ "$RC" -eq 0 ]] || { printf '✗ 正常系で exit %s\n' "$RC"; exit 1; }
assert_called "save quiet" "保存 wrapper が quiet で起動される"
assert_called "set-option -g @continuum-save-last-timestamp" "continuum の最終保存時刻を進める"
grep -qE '	periodic-save-begin server=[0-9]+ interval=900s epoch=[0-9]+' "$LOG" \
  || { printf '✗ begin 行の書式/既定間隔 (900s) が想定と違う:\n'; cat "$LOG"; exit 1; }
grep -qE '	periodic-save rc=0 epoch=[0-9]+' "$LOG" || { printf '✗ periodic-save rc=0 が無い:\n'; cat "$LOG"; exit 1; }
printf '✓ 1 周で保存 + timestamp 更新 + begin/save の記録\n'

# --- (2) @continuum-save-interval が間隔の出典になっている ----------------------------
reset_calls; : > "$LOG"
STUB_SOCKET_PATH="$TT_DEFAULT_SOCK" STUB_INTERVAL=5 STUB_SAVE_SCRIPT="$TMP_DIR/bin/fake_save.sh" \
  run_periodic "$FAKE"
assert_called "sleep 300" "@continuum-save-interval=5 分 → sleep 300 秒"  # sleep-ok: other: 期待する呼び出し文字列の中の sleep
# 0 (continuum では「無効」) と数字でない値は既定の 15 分へ寄せる (tt_save_interval_minutes)
for v in 0 abc; do
  reset_calls; : > "$LOG"
  STUB_SOCKET_PATH="$TT_DEFAULT_SOCK" STUB_INTERVAL="$v" STUB_SAVE_SCRIPT="$TMP_DIR/bin/fake_save.sh" \
    run_periodic "$FAKE"
  assert_called "sleep 900" "@continuum-save-interval=$v → 既定の 15 分 (sleep 900 秒)"  # sleep-ok: other: 期待する呼び出し文字列の中の sleep
done
# 0 で始まる値 ("08") を 8 進として読まない (前は算術が壊れて間隔が空になり、周期保存が待たずに回った)
reset_calls; : > "$LOG"
STUB_SOCKET_PATH="$TT_DEFAULT_SOCK" STUB_INTERVAL=08 STUB_SAVE_SCRIPT="$TMP_DIR/bin/fake_save.sh" \
  run_periodic "$FAKE"
assert_called "sleep 480" "@continuum-save-interval=08 → 8 分 (sleep 480 秒)"  # sleep-ok: other: 期待する呼び出し文字列の中の sleep
# 引数で渡す値 (TT_PERIODIC_DEFAULT_MINUTES) も環境変数から来る。数字でない値・桁が多すぎて回り込む値 (負・正の両方) でも 15 分に寄せ、
# 算術の失敗で周期保存のループを打ち切らない
for v in 'abc:xyz' '0:xyz' '0:0' '18446744073709551615:15' '18446744073709551617:15' 'abc:18446744073709551615'; do
  reset_calls; : > "$LOG"
  STUB_SOCKET_PATH="$TT_DEFAULT_SOCK" STUB_INTERVAL="${v%%:*}" TT_PERIODIC_DEFAULT_MINUTES="${v##*:}" \
    STUB_SAVE_SCRIPT="$TMP_DIR/bin/fake_save.sh" run_periodic "$FAKE"
  assert_called "sleep 900" "間隔 ${v%%:*}・引数 ${v##*:} → 15 分 (sleep 900 秒)"  # sleep-ok: other: 期待する呼び出し文字列の中の sleep
done

# --- (3) 保存失敗は rc=1 として記録される (無音で成功扱いにしない) --------------------
reset_calls; : > "$LOG"
STUB_SOCKET_PATH="$TT_DEFAULT_SOCK" STUB_SAVE_SCRIPT="$TMP_DIR/bin/fake_save.sh" STUB_SAVE_FAIL=1 \
  run_periodic "$FAKE"
grep -q 'periodic-save rc=1' "$LOG" || { printf '✗ 保存失敗が rc=1 で記録されない:\n'; cat "$LOG"; exit 1; }
assert_not_called "set-option -g @continuum-save-last-timestamp" "保存失敗時は timestamp を進めない"

# --- (4) 非 default socket → 完全 no-op ------------------------------------------------
reset_calls; : > "$LOG"
STUB_SOCKET_PATH="/nowhere/tmux-501/lab" STUB_SAVE_SCRIPT="$TMP_DIR/bin/fake_save.sh" \
  run_periodic "$FAKE"
[[ "$RC" -eq 0 ]] || { printf '✗ 非 default socket で exit %s\n' "$RC"; exit 1; }
assert_not_called "save quiet" "非 default socket では保存しない"
[[ ! -s "$LOG" ]] || { printf '✗ 非 default socket でログが書かれた:\n'; cat "$LOG"; exit 1; }
printf '✓ 非 default socket (テストサーバ) では完全 no-op\n'

# --- (5) サーバ pid 消滅 → 保存せず終了 ------------------------------------------------
reset_calls; : > "$LOG"
tt_free_pid; DEAD="$REPLY_PID"
STUB_SOCKET_PATH="$TT_DEFAULT_SOCK" STUB_SAVE_SCRIPT="$TMP_DIR/bin/fake_save.sh" \
  run_periodic "$DEAD"
assert_not_called "save quiet" "サーバ消滅時は保存しない (取り残しが本番を触らない)"
grep -q 'periodic-save-end' "$LOG" || { printf '✗ 終了が記録されない:\n'; cat "$LOG"; exit 1; }
printf '✓ サーバ pid 消滅で保存せず終了\n'

# --- (6) 二重起動ガード ----------------------------------------------------------------
reset_calls; : > "$LOG"
mkdir -p "$TMP_DIR/state/$FAKE.lock"
tt_spawn_fake_proc; HOLDER="$REPLY_PID"
printf '%s\n' "$HOLDER" > "$TMP_DIR/state/$FAKE.lock/pid"
STUB_SOCKET_PATH="$TT_DEFAULT_SOCK" STUB_SAVE_SCRIPT="$TMP_DIR/bin/fake_save.sh" \
  run_periodic "$FAKE"
[[ "$RC" -eq 0 ]] || { printf '✗ 二重起動で exit %s (0 のはず)\n' "$RC"; exit 1; }
assert_not_called "save quiet" "先任が生きている間は後発が保存しない"
[[ "$(cat "$TMP_DIR/state/$FAKE.lock/pid")" == "$HOLDER" ]] \
  || { printf '✗ 後発が先任の lock を奪った\n'; exit 1; }
printf '✓ 二重起動は先任の lock を奪わず退く\n'
kill "$HOLDER" 2>/dev/null; rm -rf "$TMP_DIR/state/$FAKE.lock"

# --- (6b) 死んだサーバの stale lock を掃除する ------------------------------------------
# 🚨 この観点は refactor で guards.sh の tt_lock_sweep_stale へ寄せるまで **テストが 1 本も
#   無かった** (変異検証で「掃除を no-op にしても全部 green」で発覚)。
#   掃除が止まると、死んだサーバの <pid>.lock が状態ディレクトリに溜まり続ける。
reset_calls; : > "$LOG"
# 🚨 「動いているサーバ」と「死んだサーバ」に**別々の pid** を割り当てること。tt_free_pid は
#   決定的なので、2 回呼んで同じ値を使うと lock の通常解放で消えたものを「掃除された」と
#   誤読する (実測: 掃除を no-op にする変異が green のまま通った)。
tt_free_pid; RUNSRV="$REPLY_PID"                       # 動いている側 (pid は消滅済みでよい)
tt_free_pid $(( RUNSRV - 1 )); DEADSRV="$REPLY_PID"    # 掃除対象。RUNSRV と必ず別の pid
mkdir -p "$TMP_DIR/state/$DEADSRV.lock"
tt_free_pid $(( DEADSRV - 1 )); DEADOWNER="$REPLY_PID"
printf '%s\n' "$DEADOWNER" > "$TMP_DIR/state/$DEADSRV.lock/pid"   # owner も死んでいる
# 生存 owner を持つ別サーバの lock は残らなければならない (掃除しすぎを検出する)
mkdir -p "$TMP_DIR/state/$FAKE.lock"
tt_spawn_fake_proc; LIVEOWNER="$REPLY_PID"
printf '%s\n' "$LIVEOWNER" > "$TMP_DIR/state/$FAKE.lock/pid"
# 🚨 サーバ pid が死んでいても **owner がまだ生きている** lock は残す (保存の実行中に tmux
#   サーバだけが落ちた形)。ここを掃除すると、走っている保存の lock を別インスタンスが取れて
#   二重保存になる。掃除の条件は「サーバ pid が死んでいる」だけでは足りない、を固定する。
tt_free_pid $(( DEADOWNER - 1 )); DEADSRV_LIVEOWNER="$REPLY_PID"
mkdir -p "$TMP_DIR/state/$DEADSRV_LIVEOWNER.lock"
tt_spawn_fake_proc; LIVEOWNER2="$REPLY_PID"
printf '%s\n' "$LIVEOWNER2" > "$TMP_DIR/state/$DEADSRV_LIVEOWNER.lock/pid"
STUB_SOCKET_PATH="$TT_DEFAULT_SOCK" STUB_SAVE_SCRIPT="$TMP_DIR/bin/fake_save.sh" \
  run_periodic "$RUNSRV"
[[ -d "$TMP_DIR/state/$DEADSRV.lock" ]] \
  && { printf '✗ 死んだサーバの stale lock が掃除されていない\n'; exit 1; }
printf '✓ 死んだサーバの stale lock を掃除する\n'
[[ -d "$TMP_DIR/state/$FAKE.lock" ]] \
  || { printf '✗ 生存 owner の lock まで消した (掃除しすぎ)\n'; exit 1; }
printf '✓ 生存 owner の lock は残す (掃除しすぎない)\n'
[[ -d "$TMP_DIR/state/$DEADSRV_LIVEOWNER.lock" ]] \
  || { printf '✗ サーバ pid だけ見て、生存 owner が保持中の lock を消した\n'; exit 1; }
printf '✓ サーバ pid が死んでいても owner 生存中の lock は残す\n'
kill "$LIVEOWNER" "$LIVEOWNER2" 2>/dev/null
rm -rf "$TMP_DIR/state/$FAKE.lock" "$TMP_DIR/state/$DEADSRV_LIVEOWNER.lock"

# --- (6c) lock を作れないときは無音で消えない ------------------------------------------
# 🚨 rc=2 (取得不能) を rc=1 (先任生存) と畳んで `|| exit 0` にすると、**周期保存が二度と
#   張られない**のに stdout も観測ログも 0 byte になる (chmod 500 で実測)。
#   「装置が不在になった」は必ず 1 行残す、を pin する。
if [ "$(id -u)" = 0 ]; then
  printf '🚨 root では書き込み不可ディレクトリを作れないため lock 取得失敗のテストを skip した\n'
else
  reset_calls; : > "$LOG"
  RO_STATE="$TMP_DIR/state_ro"; rm -rf "$RO_STATE"; mkdir -p "$RO_STATE"; chmod 500 "$RO_STATE"
  tt_spawn_fake_proc; ROSRV="$REPLY_PID"
  TT_TRIGGER_LOG="$LOG" TT_PERIODIC_STATE_DIR="$RO_STATE" TT_PERIODIC_ONESHOT=1 \
    STUB_SOCKET_PATH="$TT_DEFAULT_SOCK" STUB_SAVE_SCRIPT="$TMP_DIR/bin/fake_save.sh" \
    run "$STUB_PATH" "$SCRIPT" "$ROSRV"
  chmod 700 "$RO_STATE"
  assert_not_called "save quiet" "lock を取れないなら保存しない"
  grep -qE "${TT_TAB}periodic-save-aborted reason=lock-failed server=[0-9]+ epoch=[0-9]+" "$LOG" \
    || { printf '✗ lock 取得失敗が観測ログに残っていない (装置不在が無音):\n'; cat "$LOG"; exit 1; }
  printf '✓ lock を取れないときは理由を観測ログに残す\n'
  kill "$ROSRV" 2>/dev/null
fi

# --- (7) 保存スクリプト未解決 ----------------------------------------------------------
reset_calls; : > "$LOG"
STUB_SOCKET_PATH="$TT_DEFAULT_SOCK" STUB_SAVE_SCRIPT="" run_periodic "$FAKE"
[[ "$RC" -eq 0 ]] || { printf '✗ 未解決で exit %s\n' "$RC"; exit 1; }
grep -q 'periodic-save skipped=no-save-script' "$LOG" \
  || { printf '✗ skipped=no-save-script が記録されない:\n'; cat "$LOG"; exit 1; }
printf '✓ 保存スクリプト未解決でも無害終了 + 記録\n'

# --- (8) 観測ログの上限刈り (rotate 無しの単調増加を止める) ----------------------------
reset_calls
: > "$LOG"
for i in $(seq 1 40); do printf 'line-%s\n' "$i" >> "$LOG"; done
TT_TRIGGER_LOG="$LOG" TT_PERIODIC_STATE_DIR="$TMP_DIR/state" TT_PERIODIC_ONESHOT=1 \
  TT_TRIGGER_LOG_MAX_LINES=10 \
  STUB_SOCKET_PATH="$TT_DEFAULT_SOCK" STUB_SAVE_SCRIPT="$TMP_DIR/bin/fake_save.sh" \
  run "$STUB_PATH" "$SCRIPT" "$FAKE"
n="$(wc -l < "$LOG" | tr -d ' ')"
# 刈った 10 行 + その後に自分が書く periodic-save / periodic-save-end の 2 行
[ "$n" -le 13 ] || { printf '✗ ログが刈られていない (%s 行):\n' "$n"; head -3 "$LOG"; exit 1; }
grep -q 'line-40' "$LOG" || { printf '✗ 末尾の新しい行が失われた (古い方を残してしまった)\n'; exit 1; }
grep -q 'line-1$' "$LOG" && { printf '✗ 古い行が残っている (刈れていない)\n'; exit 1; }
printf '✓ 観測ログを上限行数に刈る (新しい側を残す。%s 行)\n' "$n"

# 上限の 1 割増しまでは刈らない (刈る回は書き込みを落としうる窓が開くので、上限に達した後に周期ごとに開かない)。
# 刈る判定の前に書かれるのは periodic-save-begin の 1 行だけなので、10 行で始めると判定のときにちょうど 11 行
# (上限 10 を超え、1 割増しの 11 を超えない) になる
reset_calls
: > "$LOG"
for i in $(seq 1 10); do printf 'line-%s\n' "$i" >> "$LOG"; done
TT_TRIGGER_LOG="$LOG" TT_PERIODIC_STATE_DIR="$TMP_DIR/state" TT_PERIODIC_ONESHOT=1 \
  TT_TRIGGER_LOG_MAX_LINES=10 \
  STUB_SOCKET_PATH="$TT_DEFAULT_SOCK" STUB_SAVE_SCRIPT="$TMP_DIR/bin/fake_save.sh" \
  run "$STUB_PATH" "$SCRIPT" "$FAKE"
grep -q 'line-1$' "$LOG" || { printf '✗ 上限 10 の 1 割増し (11 行) に届かないのに刈った:\n'; cat "$LOG"; exit 1; }
printf '✓ 観測ログは上限の 1 割増しを超えるまで刈らない\n'

# 1 割増しを 1 行でも超えたら刈る (11 行で始めると判定のときに 12 行)
reset_calls
: > "$LOG"
for i in $(seq 1 11); do printf 'line-%s\n' "$i" >> "$LOG"; done
TT_TRIGGER_LOG="$LOG" TT_PERIODIC_STATE_DIR="$TMP_DIR/state" TT_PERIODIC_ONESHOT=1 \
  TT_TRIGGER_LOG_MAX_LINES=10 \
  STUB_SOCKET_PATH="$TT_DEFAULT_SOCK" STUB_SAVE_SCRIPT="$TMP_DIR/bin/fake_save.sh" \
  run "$STUB_PATH" "$SCRIPT" "$FAKE"
grep -q 'line-1$' "$LOG" && { printf '✗ 上限 10 の 1 割増し (11 行) を超えたのに刈らなかった:\n'; cat "$LOG"; exit 1; }
printf '✓ 観測ログは上限の 1 割増しを超えたら刈る\n'

# 上限は環境変数から来る。先頭が 0 の値 (08) を算術に渡すと、bash は周期保存のループごと打ち切り、その回の保存も走らない
# (stderr は exec で捨てているので、見るのは保存が走ったかと刈ったか)。整数でない値は刈らずに続ける
prune_with_max() {  # $1=上限
  reset_calls
  : > "$LOG"
  for i in $(seq 1 40); do printf 'line-%s\n' "$i" >> "$LOG"; done
  TT_TRIGGER_LOG="$LOG" TT_PERIODIC_STATE_DIR="$TMP_DIR/state" TT_PERIODIC_ONESHOT=1 \
    TT_TRIGGER_LOG_MAX_LINES="$1" \
    STUB_SOCKET_PATH="$TT_DEFAULT_SOCK" STUB_SAVE_SCRIPT="$TMP_DIR/bin/fake_save.sh" \
    run "$STUB_PATH" "$SCRIPT" "$FAKE"
}
prune_with_max 08
grep -qF 'save quiet' "$CALLS" || { printf '✗ 上限 08 で保存が走らなかった:\n'; cat "$LOG"; exit 1; }
grep -q 'line-1$' "$LOG" && { printf '✗ 上限 08 を 8 と読んで刈らなかった:\n'; head -3 "$LOG"; exit 1; }
prune_with_max 18446744073709551615
grep -qF 'save quiet' "$CALLS" || { printf '✗ 上限が 20 桁で保存が走らなかった:\n'; cat "$LOG"; exit 1; }
grep -q 'line-1$' "$LOG" || { printf '✗ 上限が 20 桁 (負に回り込む) で刈った:\n'; cat "$LOG"; exit 1; }
prune_with_max abc
grep -qF 'save quiet' "$CALLS" || { printf '✗ 上限 abc で保存が走らなかった:\n'; cat "$LOG"; exit 1; }
grep -q 'line-1$' "$LOG" || { printf '✗ 整数でない上限 (abc) で刈った:\n'; head -3 "$LOG"; exit 1; }
printf '✓ 上限が先頭が 0 の値でも 10 進で読んで刈り、整数でない値なら刈らずに、どちらも保存を続ける\n'

printf '\nAll periodic-save tests passed successfully!\n'
