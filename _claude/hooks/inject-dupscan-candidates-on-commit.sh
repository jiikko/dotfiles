#!/usr/bin/env bash
# PostToolUse / PostToolUseFailure(Bash) フック: いま作った commit で足した関数・型に、名前の近い既存の定義を dupscan index で引いて注入する。
# 件名が fix / ux の commit では、足した行の外の識別子 (設定のキー・API) を既に使う別の箇所も注入する (判定と検出しない形は lib/copied_knowledge.py の冒頭)。
# dupscan が無い環境ではどちらも出さない (下の command -v)。
#
# なぜ: 書く直前に候補を出す inject-dupscan-candidates-on-new-func.sh は Write / Edit にしか掛からない。Bash (python / sed / heredoc) で
# 足した関数は見ないので、同じ役割の関数をもう 1 つ書いても何も出ない (vlc-multi-video-player の issue `unify-typed-path-reading` がこの形)。
# commit は書き方によらず必ず通るので、push の前に知らせる。
#
# 🚨 止めない (additionalContext だけ)。どんな失敗も無音で rc=0 (fail-open)。
# 見る repo は commit の呼び出しの行き先 (`cd` / `-C`。どちらも無ければ cwd) だけ。cwd を無条件に足さない (別の repo への `git -C` の commit で、
#    cwd 側の新しい commit (他のセッションのものもありうる) を出す)。呼び出しの見つけ方は lib/fresh_commit.sh、いま作った commit の決め方は lib/fresh_commit.py。
#    同じ commit は 1 回だけ見る (lib/dupscan_inject.py の commit_main)
# 🚨 足した定義そのものは候補から除く (commit の後は dupscan index が足した定義も読む)
# 検出しない形 (silent): merge の commit・commit 以外で HEAD を作る操作 (cherry-pick・rebase・am)・2 分より前の commit・
#   検出器が commit と読まない起動 (変数・alias・sh -c の中。lib/git_cmd_detect.sh の冒頭)・Edit の時点で引いた名前 (印を共有するので繰り返さない)・
#   20 KB (バイト) を超えるコマンド (長い message を heredoc で渡す commit も。検出器の走査が文字単位で、10 秒の timeout を越える)・
#   実行されなかった commit (`false && git commit`・`--dry-run`) や heredoc の本文の commit で、行き先の repo に 2 分以内の別の commit があるとき (その commit を出す)・
#   検出器が行き先を読み違える形 (`cd B | cat; git commit` は B を見る。lib/git_cmd_detect.sh の冒頭)・移動と大きな編集を同じ commit でして、
#   git が移動と判定しない (類似度 50% 未満) ファイル (残した関数も新しいものと読む)・HOME が無いときの `~` (空として展開する)・
#   heredoc の本文の `cd` (後ろの本物の commit の行き先を変える)・heredoc の本文の `git -C B commit` の B が 2 分以内に同じ名前の関数を足しているとき
#   (B を先に引いて名前の印を付け、本物の commit の候補を出さない)。どれも heredoc の本文を構文として読まない限り直らない
# 脅威モデル: 止めたいのは「Bash で足した関数を、push の前に一度も知らせない」ことと「今の commit でないものを知らせる」こと。
#   知らせるだけなので、取りこぼしは今までどおり (Write / Edit の入口と定期の監査が残る)、誤りは候補を読んで無視すれば済む。シェルの完全な解析は目指さない
# 計測: lib の write_log が claude-dupscan-inject.log に入口 commit の行を足す (scripts/dupscan_usage_report.py が数える)

set -uo pipefail
unset CDPATH
# HOME が無い環境でも set -u で落とさない (検出器が `~` の展開で HOME を読む)
export HOME="${HOME-}"

# 実験用の opt-out: DUPSCAN_INJECT=off の run は注入しない (Write / Edit の入口と同じ)
[ "${DUPSCAN_INJECT:-}" = off ] && exit 0
command -v python3 >/dev/null 2>&1 || exit 0
command -v git >/dev/null 2>&1 || exit 0
command -v dupscan >/dev/null 2>&1 || exit 0

here="$(cd "$(dirname "$(readlink -f "$0")")" && pwd -P)"
# shellcheck source=_claude/hooks/lib/fresh_commit.sh
. "$here/lib/fresh_commit.sh" 2>/dev/null || exit 0
fresh_commit_dirs "$here" || exit 0

# exec しない: lib の読み込み・構文の失敗も rc=0 で黙らせる
printf '%s' "$HOOK_INPUT" | python3 -I -B "$here/lib/dupscan_inject.py" commit "$here/lib" ${FRESH_COMMIT_DIRS[@]+"${FRESH_COMMIT_DIRS[@]}"} || true
exit 0
