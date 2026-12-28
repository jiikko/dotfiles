# shellcheck shell=bash
# 本物の設定で起こす nvim が書き込む場所 (状態・キャッシュ・ログ・プラグインの lock) を、手元のものから分ける。bash と zsh の両方から source する。
#
# tt_nvim_isolate_state <dir>
#   nvim に、<dir> の下へ書かせる。<dir> を作るのと消すのは呼び出し側。プラグインの置き場 (XDG_DATA_HOME) は手元のものを読む
#
# 🚨 XDG_CONFIG_HOME も分ける。lazy は足りないプラグインを見つけると入れ直し、stdpath("config") の lazy-lock.json を書き直す。
#    手元のものは本体の checkout の _lazy-lock.json への symlink なので、分けないとテストが本体のファイルを書き換える
tt_nvim_isolate_state() {
  export XDG_STATE_HOME="$1/state" XDG_CACHE_HOME="$1/cache" XDG_CONFIG_HOME="$1/config" NVIM_LOG_FILE="$1/nvim.log"
  mkdir -p "$XDG_STATE_HOME/nvim/lazy" "$XDG_CACHE_HOME/nvim" "$XDG_CONFIG_HOME/nvim" || return
  # 更新の確認が済んだ時刻を渡す。空のままだと、lazy が全プラグインの git fetch を始める
  printf '{"checker":{"last_check":%s}}\n' "$(date +%s)" >"$XDG_STATE_HOME/nvim/lazy/state.json"
}
