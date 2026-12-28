#!/usr/bin/env zsh
# dotfiles.folds の再計算が、打っている途中の字を壊さないことの headless テスト。
# 検証内容は folds_typing_check.lua 参照。

set -euo pipefail
unset CDPATH

NVIM_BIN=${NVIM:-nvim}
SCRIPT_DIR=$(cd "$(dirname "$0")" && pwd)
CONFIG_FILE=NONE # 確かめる相手は folds.lua だけなので、本物の設定は読まない

if ! command -v "$NVIM_BIN" >/dev/null 2>&1; then
  print -u2 "Error: nvim binary not found. Install Neovim or set \$NVIM."
  exit 1
fi

source "$SCRIPT_DIR/lib/check_log.sh"

print "[test-folds-typing] verifying fold recomputation never runs in the middle of typing"
tt_nvim_run_check "test-folds-typing" "folds_typing_check.lua"
