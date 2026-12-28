# shellcheck shell=bash
# テストが起こす nvim を、手元の環境から分ける。bash と zsh の両方から source する。
#
# tt_nvim_enter_sandbox <dir>
#   この後に起こす nvim に、この checkout の設定を読ませ、<dir> (check.lua からは TT_NVIM_SANDBOX) の下へ書かせる。
#   <dir> を作るのと消すのは呼び出し側。プラグインの置き場 (XDG_DATA_HOME) は手元のものを読む。要求する変数: SCRIPT_DIR (tests/nvim)
#
# 🚨 repo の root へ移る。-u で起こした nvim は cwd の nvim/ を rtp に載せる (basic_checktime_check.lua のヘッダ参照) ので、
#    worktree のテストを本体の checkout から走らせると、本体の lua を確かめてしまう。
# 🚨 XDG_CONFIG_HOME も分ける。lazy は足りないプラグインを見つけると入れ直し、stdpath("config") の lazy-lock.json を書き直す。
#    手元のものは本体の checkout の _lazy-lock.json への symlink なので、分けないとテストが本体のファイルを書き換える。
#    写しは渡す。無いと、足りないプラグインの、lock の commit ではなく最新が手元に入る
tt_nvim_enter_sandbox() {
  cd "$SCRIPT_DIR/../.." || return
  export TT_NVIM_SANDBOX="$1"
  export XDG_STATE_HOME="$1/state" XDG_CACHE_HOME="$1/cache" XDG_CONFIG_HOME="$1/config" NVIM_LOG_FILE="$1/nvim.log"
  mkdir -p "$XDG_STATE_HOME/nvim/lazy" "$XDG_CACHE_HOME/nvim" "$XDG_CONFIG_HOME/nvim" || return
  cp _lazy-lock.json "$XDG_CONFIG_HOME/nvim/lazy-lock.json" || return
  # 更新の確認が済んだ時刻を渡す。空のままだと、lazy が全プラグインの git fetch を始める
  printf '{"checker":{"last_check":%s}}\n' "$(date +%s)" >"$XDG_STATE_HOME/nvim/lazy/state.json"
}
