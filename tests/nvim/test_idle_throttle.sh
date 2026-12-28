#!/usr/bin/env zsh
# dotfiles.idle_throttle (使っていない間、プラグインの確認の間隔を延ばす) のテスト。
# 検証内容は idle_throttle_check.lua 参照。

set -euo pipefail
unset CDPATH

NVIM_BIN=${NVIM:-nvim}
SCRIPT_DIR=$(cd "$(dirname "$0")" && pwd)
ROOT_DIR=$(cd "$SCRIPT_DIR/../.." && pwd)
CONFIG_FILE="$ROOT_DIR/_nviminit.lua"

if ! command -v "$NVIM_BIN" >/dev/null 2>&1; then
  print -u2 "Error: nvim binary not found. Install Neovim or set \$NVIM."
  exit 1
fi

source "$SCRIPT_DIR/lib/check_log.sh"

# 🚨 rtp は cwd 依存 (basic_checktime_check.lua のヘッダ参照)
cd "$ROOT_DIR" || exit 1

sandbox=$(mktemp -d)
trap 'rm -rf "$sandbox"' EXIT
export TT_IDLE_SANDBOX="$sandbox"
# 手元の状態・キャッシュ・ログに書かない。lazy には、更新の確認が済んだ時刻を渡して走らせない
export XDG_STATE_HOME="$sandbox/state" XDG_CACHE_HOME="$sandbox/cache" NVIM_LOG_FILE="$sandbox/nvim.log"
mkdir -p "$XDG_STATE_HOME/nvim/lazy"
print -r -- "{\"checker\":{\"last_check\":$(date +%s)}}" > "$XDG_STATE_HOME/nvim/lazy/state.json"
export DOTFILES_IDLE_THROTTLE_MS=0 # 確かめる相手は子の nvim だけなので、親は休ませない

print "[test-idle-throttle] verifying plugin polling slows down while idle and recovers on a key"
tt_nvim_run_check "test-idle-throttle" "idle_throttle_check.lua"
