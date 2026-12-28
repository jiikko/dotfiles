#!/usr/bin/env zsh
# gopls の dotfiles workspace 判定・root callback・client ごとの初期化を固定する。
set -euo pipefail
unset CDPATH

NVIM_BIN=${NVIM:-nvim}
SCRIPT_DIR=$(cd "$(dirname "$0")" && pwd)
CONFIG_FILE=NONE # 確かめる相手は lsp.lua だけなので、本物の設定は読まない

if ! command -v "$NVIM_BIN" >/dev/null 2>&1; then
  print -u2 "Error: nvim binary not found. Install Neovim or set \$NVIM."
  exit 1
fi

source "$SCRIPT_DIR/lib/check_log.sh"

print "[test-gopls-workspace] verifying pure decisions and per-client wiring"
tt_nvim_run_check "test-gopls-workspace" "gopls_workspace_check.lua"
