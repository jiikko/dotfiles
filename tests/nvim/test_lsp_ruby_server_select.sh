#!/usr/bin/env zsh
# Ruby の LSP サーバ選択 (ruby_lsp / solargraph の排他) のテスト。
# 検証内容と守っている不変条件は lsp_ruby_server_select_check.lua のヘッダ参照。
#
# LSP サーバのバイナリも fixture repo も要らないので、CI でも実機と同じ検査が走る (判定は vim.fs.root を
# 差し替えて見る。ファイルを開いてからサーバが起きるまでの通しは、一時の dir に作った project と、
# ruby-lsp の代わりの sh の script で見る)。

set -euo pipefail
unset CDPATH

NVIM_BIN=${NVIM:-nvim}
SCRIPT_DIR=$(cd "$(dirname "$0")" && pwd)
ROOT_DIR=$(cd "$SCRIPT_DIR/../.." && pwd)
CONFIG_FILE="$ROOT_DIR/_nviminit.lua"
# 🚨 静的 pin が **この checkout の** _nviminit.lua を読むように渡す。渡さないと
# lua 側のフォールバック ($HOME/dotfiles) が効いて、worktree で走らせても**本番を検査する**
# (= 隔離環境のつもりで本番を見る形。test_lsp_progress.sh が同じ理由で export している)。
export DOTFILES_INIT="$CONFIG_FILE"

if ! command -v "$NVIM_BIN" >/dev/null 2>&1; then
  print -u2 "Error: nvim binary not found. Install Neovim or set \$NVIM."
  exit 1
fi

source "$SCRIPT_DIR/lib/check_log.sh"

print "[test-lsp-ruby-server-select] verifying ruby_lsp / solargraph exclusivity"
tt_nvim_run_check "test-lsp-ruby-server-select" "lsp_ruby_server_select_check.lua"
