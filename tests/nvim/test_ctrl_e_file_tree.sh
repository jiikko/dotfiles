#!/usr/bin/env zsh
# 挿入モードとコマンド行の <C-e> でファイルツリーが開く (nvim が固まらない) ことのテスト。
# 検証内容は ctrl_e_file_tree_check.lua 参照。

set -euo pipefail
unset CDPATH

NVIM_BIN=${NVIM:-nvim}
SCRIPT_DIR=$(cd "$(dirname "$0")" && pwd)
ROOT_DIR=$(cd "$SCRIPT_DIR/../.." && pwd)
CONFIG_FILE=NONE # 本物の設定を読むのは、check が起こす子の nvim

if ! command -v "$NVIM_BIN" >/dev/null 2>&1; then
  print -u2 "Error: nvim binary not found. Install Neovim or set \$NVIM."
  exit 1
fi

source "$SCRIPT_DIR/lib/check_log.sh"
source "$SCRIPT_DIR/lib/isolate_state.sh"

# 🚨 rtp は cwd 依存 (basic_checktime_check.lua のヘッダ参照)
cd "$ROOT_DIR" || exit 1

sandbox=$(mktemp -d)
trap 'rm -rf "$sandbox"' EXIT
tt_nvim_isolate_state "$sandbox"

print "[test-ctrl-e-file-tree] verifying <C-e> in insert mode and the command line opens the file tree"
tt_nvim_run_check "test-ctrl-e-file-tree" "ctrl_e_file_tree_check.lua"
