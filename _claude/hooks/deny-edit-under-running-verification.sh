#!/usr/bin/env bash
#
# PreToolUse(Write / Edit / MultiEdit / NotebookEdit) フック: このセッションが serial-run で起こした検証 (make test・go test・mutate-verify など) が
# 走っている作業ツリーの中のファイルへの書き込みを deny する。他の session・Claude の外の run の木なら、止めずに知らせる。
# 判定の正本は src/serialrun/edit_guard.go (`serial-run edit-guard`)。止める範囲・止めない範囲・検出しないものはそちらと src/serialrun/README.md。
#
# なぜ: verify-execution-not-just-exit-code.md の「検証が背景で走っている間は同じ対象を編集しない」は文だけでは止まらない。
# make test の指紋の比べ (scripts/tree_fingerprint.sh) と mutate-verify の rc=9 は、編集の後に「その run は無効」と分かるだけで、回し直す時間は戻らない。
#
# 🚨 fail-open: どこで失敗しても何も出さずに exit 0 (書き込みはそのまま通る)。
# 止め方: SERIAL_RUN_HOOK_DISABLE=1 を Claude Code の環境に置く (serial-run の hook をまとめて止める)。
#
# 入力: PreToolUse の hook JSON (stdin)。出力: 止めるときは permissionDecision=deny、知らせるときは additionalContext の JSON。
set -uo pipefail
unset CDPATH

[ "${SERIAL_RUN_HOOK_DISABLE:-}" = 1 ] && exit 0
root="$(cd "$(dirname "$0")/../.." && pwd -P)" || exit 0
"$root/bin/serial-run" edit-guard 2>/dev/null
exit 0
