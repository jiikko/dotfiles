#!/usr/bin/env bash
# _claude/hooks/deny-edit-under-running-verification.sh (検証が走っている作業ツリーへの Write / Edit を止める PreToolUse hook) のテスト。
# 判定の規則そのものは src/serialrun/edit_guard_test.go が持つ。ここは hook の入口 (配線・本物の serial-run の札で止まること・止め方・fail-open) を見る。
set -euo pipefail
unset CDPATH

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd -P)"
HOOK="$ROOT_DIR/_claude/hooks/deny-edit-under-running-verification.sh"
SETTINGS="$ROOT_DIR/_claude/settings.json"
# shellcheck source=bin/lib/runtimeout.sh
. "$ROOT_DIR/bin/lib/runtimeout.sh"
runtimeout_resolve "$ROOT_DIR" || exit 1
# shellcheck source=tests/lib/wait_until.sh
. "$ROOT_DIR/tests/lib/wait_until.sh"
# shellcheck source=bin/lib/git_location_env.sh
. "$ROOT_DIR/bin/lib/git_location_env.sh"
git_location_env_unset
# 先に 1 回ビルドを済ませる (hook は古いバイナリで走らせてビルドを裏に回すので、ビルドが無いと初回の判定が古いバイナリになる)
"$ROOT_DIR/bin/serial-run" __ready </dev/null || { echo "✗ serial-run をビルドできない"; exit 1; }

[ -x "$HOOK" ] || { echo "✗ フックが無いか実行権限が無い: $HOOK"; exit 1; }
command -v jq >/dev/null 2>&1 || { echo "✗ jq が無いため検査できない"; exit 1; }
for tool in Write Edit MultiEdit NotebookEdit; do
  jq -e --arg t "$tool" '[.hooks.PreToolUse[]? | select((.matcher // "") | split("|") | index($t))
         | .hooks[]?.command // ""] | map(test("deny-edit-under-running-verification")) | any' "$SETTINGS" >/dev/null \
    || { echo "✗ PreToolUse($tool) の配下にフックが配線されていない"; exit 1; }
done
echo "✓ settings.json の PreToolUse(Write / Edit / MultiEdit / NotebookEdit) に配線されている"

FAIL_COUNT=0
PASS_COUNT=0
TMP_DIR="$(mktemp -d)"
RUN_PID=""
GATE="$TMP_DIR/gate.fifo"
cleanup() {
  # 途中で落ちたときは serial-run に TERM を送る (serial-run は TERM で子孫ごと止めて抜ける。gate で止まった子を残さない)
  if [ -n "$RUN_PID" ]; then
    kill -TERM "$RUN_PID" 2>/dev/null || :
    wait "$RUN_PID" 2>/dev/null || :
  fi
  rm -rf "$TMP_DIR"
}
trap cleanup EXIT
# 本物の待ち列 (~/.local/state/serial-run) を読み書きしない。HOME は差し替えない (serial-run の入口のビルドが Go のキャッシュを HOME の下に持つ)。
# SERIAL_RUN_SCOPE は外す: 本番の Claude の run は repo ごとの列に札を出すので、edit-guard がその列も拾うことをここで見る (Go のテストは machine の列だけを使う)
export SERIAL_RUN_STATE_DIR="$TMP_DIR/state" XDG_STATE_HOME="$TMP_DIR/xdg"
unset SERIAL_RUN_HELD SERIAL_RUN_HOOK_DISABLE SERIAL_RUN_SCOPE

REPO="$TMP_DIR/repo"
git init -q "$REPO"
git -C "$REPO" -c user.name=t -c user.email=t@t commit -q --allow-empty -m x
# 人の global の除外 (tmp/ を ignore する設定) に tmp/ の判定を隠させない: repo の .gitignore で打ち消す (global より強い)
printf '!tmp/\n' >"$REPO/.gitignore"
REPO="$(cd "$REPO" && pwd -P)"

# decision <session_id> <file_path> [env…]: hook の判断 (deny / note / 空) を出す。hook の rc≠0 は失敗にする
decision() {
  local sid="$1" path="$2" out rc
  shift 2
  jq -n --arg s "$sid" --arg p "$path" '{tool_name:"Edit",session_id:$s,cwd:"/",tool_input:{file_path:$p}}' >"$TMP_DIR/in.json"
  set +e
  out="$(env "$@" "$RUNTIMEOUT" 20 "$HOOK" <"$TMP_DIR/in.json")"
  rc=$?
  set -e
  [ "$rc" -eq 0 ] || { echo "HOOK-RC-$rc"; return; }
  [ -n "$out" ] || return 0
  printf '%s' "$out" | jq -r '.hookSpecificOutput | if .permissionDecision then .permissionDecision
    elif .additionalContext then "note" else "?" end'
}

expect() {  # $1=期待 $2=説明 $3=session_id $4=file_path [env…]
  local want="$1" desc="$2" got
  shift 2
  got="$(decision "$@")"
  if [ "$got" = "$want" ]; then
    echo "✓ $desc"
    PASS_COUNT=$((PASS_COUNT + 1))
  else
    echo "✗ $desc: got [$got] want [$want]"
    FAIL_COUNT=$((FAIL_COUNT + 1))
  fi
}

expect "" "走っている run が無ければ何も出さない" S1 "$REPO/x.go"

# 本物の serial-run に、session S1 の札で子を走らせる (子は gate を読むまで止まる)
mkfifo "$GATE"
( cd "$REPO" && CLAUDE_CODE_SESSION_ID=S1 exec "$ROOT_DIR/bin/serial-run" -- /bin/sh -c "echo started > '$TMP_DIR/started'; read _ < '$GATE'" ) &
RUN_PID=$!
run_started() { [ -f "$TMP_DIR/started" ] && grep -q '"run_start"' "$SERIAL_RUN_STATE_DIR"/repo-*/queue/*.ticket 2>/dev/null; }
TT_WAIT_TICKS=300 tt_wait_until run_started || { echo "✗ serial-run の子が走り出さない"; exit 1; }

expect "deny" "このセッションの run の作業ツリーへの Edit を止める" S1 "$REPO/x.go"
expect "note" "他の session の run の作業ツリーなら知らせるだけ" S2 "$REPO/x.go"
expect "" "tmp/ の下は止めない" S1 "$REPO/tmp/report.md"
expect "" "SERIAL_RUN_HOOK_DISABLE=1 で止まる" S1 "$REPO/x.go" SERIAL_RUN_HOOK_DISABLE=1
# 壊れた入力・道具の失敗でも rc 0 で何も出さない (fail-open)
printf 'not json' | "$RUNTIMEOUT" 20 "$HOOK" >"$TMP_DIR/bad.out" || { echo "✗ 壊れた入力で rc≠0"; FAIL_COUNT=$((FAIL_COUNT + 1)); }
if [ -s "$TMP_DIR/bad.out" ]; then
  echo "✗ 壊れた入力で何か出した: $(cat "$TMP_DIR/bad.out")"
  FAIL_COUNT=$((FAIL_COUNT + 1))
else
  echo "✓ 壊れた入力では何も出さない"
  PASS_COUNT=$((PASS_COUNT + 1))
fi
expect "" "状態の置き場を読めないなら通す" S1 "$REPO/x.go" SERIAL_RUN_STATE_DIR="$TMP_DIR/no-such-state"

printf '\n' >"$GATE"
wait "$RUN_PID" || { echo "✗ serial-run の rc≠0"; FAIL_COUNT=$((FAIL_COUNT + 1)); }
RUN_PID=""
expect "" "run が終われば止めない" S1 "$REPO/x.go"

if [ "$FAIL_COUNT" -gt 0 ]; then
  echo "✗ $FAIL_COUNT 件失敗 ($PASS_COUNT 件通過)"
  exit 1
fi
[ "$PASS_COUNT" -gt 0 ] || { echo "✗ 検査が 1 件も走っていない"; exit 1; }
echo "✓ deny-edit-under-running-verification: すべて通過 ($PASS_COUNT 件)"
