#!/usr/bin/env bash
# shellcheck disable=SC2016 # 検査に渡すコマンドの文字は展開させずにそのまま書く ($? を含む)
# _claude/hooks/warn-truncated-verification-output.sh (PreToolUse(Bash): 検査の出力を保存せずに head / tail / grep で削る Bash を知らせる) の
# unit テスト。合成した hook JSON を stdin で流し、warn / quiet の判定を pin する。脅威モデルと「知らせない形」はフック冒頭が正本。
set -euo pipefail
unset CDPATH

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
HOOK="$ROOT_DIR/_claude/hooks/warn-truncated-verification-output.sh"
SETTINGS="$ROOT_DIR/_claude/settings.json"
HOOK_TIMEOUT=10 # 本番の配線 (settings.json) と同じ上限
# shellcheck source=bin/lib/runtimeout.sh
. "$ROOT_DIR/bin/lib/runtimeout.sh"
runtimeout_resolve "$ROOT_DIR" || exit 1
[ -x "$HOOK" ] || { printf '✗ フック本体が無い / 実行権限が無い: %s\n' "$HOOK"; exit 1; }
command -v jq >/dev/null 2>&1 || { printf '✗ jq が無いため判定を検査できない\n'; exit 1; }
jq -e '[.hooks.PreToolUse[]? | select((.matcher // "") | test("Bash")) | .hooks[]?.command // ""]
       | map(test("warn-truncated-verification-output")) | any' "$SETTINGS" > /dev/null \
  || { printf '✗ settings.json の PreToolUse(Bash) にフックが配線されていない\n'; exit 1; }
printf '✓ settings.json の PreToolUse(Bash) に配線されている\n'

fail=0
checked=0
# judge <command>: warn / quiet / error:<rc> を出す
judge() {
  local out rc=0
  out=$(jq -n --arg c "$1" '{tool_name: "Bash", tool_input: {command: $c}}' | "$RUNTIMEOUT" "$HOOK_TIMEOUT" "$HOOK") || rc=$?
  if [ "$rc" -ne 0 ]; then
    echo "error:$rc"
  elif [ -z "$out" ]; then
    echo quiet
  elif printf '%s' "$out" | jq -e '.hookSpecificOutput.hookEventName == "PreToolUse"
        and (.hookSpecificOutput.additionalContext | test("保存"))
        and (.hookSpecificOutput.permissionDecision == null)' > /dev/null 2>&1; then
    echo warn
  else
    echo "error:unexpected-output"
  fi
}
expect() { # expect <warn|quiet> <説明> <command>
  local got
  got=$(judge "$3")
  checked=$((checked + 1))
  if [ "$got" = "$1" ]; then
    printf '✓ %s: %s\n' "$1" "$2"
  else
    printf '✗ %s を期待したが %s: %s\n    %s\n' "$1" "$got" "$2" "$3"
    fail=1
  fi
}

# --- 知らせる形: 検査の出力を最初のパイプで削る道具へ渡す ---------------------------------------------
expect warn 'make test を tail で削る' 'make test 2>&1 | tail -3'
expect warn 'go test を grep で削る' 'go test ./... | grep FAIL'
expect warn '|& で渡す' 'make lint |& head -20'
expect warn 'cd の後の検査' 'cd src/glogx && go test ./internal/... 2>&1 | tail -5'
expect warn 'runtimeout の前置き' 'bin/runtimeout 600 make test 2>&1 | tail -40'
expect warn 'serial-run の前置き' 'serial-run -l test -- make test 2>&1 | tail -3'
expect warn 'VAR= の前置き' 'GOFLAGS=-mod=readonly go vet ./... | head'
expect warn 'パスで呼ぶ削る道具' 'shellcheck x.sh | /usr/bin/grep SC2086'
expect warn 'sed -n で削る' 'golangci-lint run ./... 2>&1 | sed -n 1,20p'
expect warn '同じ文の後ろの検査' 'go version; go test ./... | tail -3'
expect warn '改行の後の検査' $'echo start\nmake test 2>&1 | tail -3'
expect warn 'mutate-verify' "mutate-verify --apply 'x' --expect 'make test' 2>&1 | tail -20"
expect warn 'パイプの直後の改行' $'make test 2>&1 |\n  tail -3'
expect warn '引用符の中に空白がある VAR=' 'GOFLAGS="-mod=mod -v" go test ./... | tail'
expect warn 'heredoc の後の行' $'cat <<EOF > a\nbody\nEOF\nmake test 2>&1 | tail -3'

# --- 知らせない形 ----------------------------------------------------------------------------------
expect quiet '保存してから読む' 'make test > tmp/x/log 2>&1; rc=$?; tail -n 20 tmp/x/log'
expect quiet 'tee で保存してから削る' 'make test 2>&1 | tee tmp/x/log | tail -3'
expect quiet '検査でないコマンド' 'git log --oneline | head'
expect quiet 'go version' 'go version | head -1'
expect quiet 'go env' 'go env | grep GOPATH'
expect quiet 'go list' 'go list ./... | grep internal'
expect quiet 'make -n' 'make -n test | head'
expect quiet '新しい語の --help' 'mutate-verify --help 2>&1 | head -30'
expect quiet 'go run' 'go run ./cmd/x | head'
expect quiet 'go tool' 'go tool cover -func=c.out | tail -1'
expect quiet 'npm ls' 'npm ls | grep react'
expect quiet 'パイプが無い' 'make test'
expect quiet '削る道具でない先' 'make test 2>&1 | less'
expect quiet 'jq で読む' 'go test -json ./... | jq -r .Action'
expect quiet '語の途中の make' 'cmake --build . | tail'
expect quiet 'heredoc の本文の中' $'cat <<EOF > a\nmake test | tail -3\nEOF'
expect quiet '保存したログを読む' 'grep FAIL tmp/x/log | head'

printf '検査したケース: %d 件\n' "$checked"
[ "$checked" -gt 0 ] || { printf '✗ 1 件も検査していない\n'; exit 1; }
exit "$fail"
