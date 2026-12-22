# shellcheck shell=bash
# commit の後に走る PostToolUse / PostToolUseFailure(Bash) の hook の入口。commit の呼び出しを見つけ、行き先の dir を集める
# (そのうちどの repo の HEAD が「いま作った commit」かは lib/fresh_commit.py が決める)。
#
# 🚨 heredoc の本文を落としてから判定しない (lib/hook_io.sh の hook_strip_heredocs)。コメントの中の `<<EOF` を heredoc の始まりと読み、本物の
#    `git commit` の行まで落とす。本文に書いた `git -C … commit` を呼び出しと読む誤りは、その repo の reflog が新しいときだけ表に出るので受け入れる

# fresh_commit_dirs <hooks の dir>: stdin の hook の JSON を読み (HOOK_INPUT・HOOK_CMD)、commit の行き先を配列 FRESH_COMMIT_DIRS に入れる (`.` は cwd)。
# commit の呼び出しが無い・読めないなら rc=1。
# shellcheck disable=SC2034  # FRESH_COMMIT_DIRS は呼び出し側が読む
fresh_commit_dirs() {
  local here="$1" bytes d
  FRESH_COMMIT_DIRS=()
  # shellcheck source=_claude/hooks/lib/hook_io.sh
  . "$here/lib/hook_io.sh" 2>/dev/null || return 1
  hook_read_bash_command || return 1
  # 全部の Bash の呼び出しで走るので、検出器の文字単位の走査の前に安く抜ける。長さはバイトで数える (多バイトの字が多いと、字数が上限の内でも走査が 10 秒を越える)
  case "$HOOK_CMD" in *commit*) ;; *) return 1 ;; esac
  bytes=$(LC_ALL=C; printf '%s' "${#HOOK_CMD}")
  [ "$bytes" -le 20000 ] || return 1
  # shellcheck source=_claude/hooks/lib/git_cmd_detect.sh
  . "$here/lib/git_cmd_detect.sh" 2>/dev/null || return 1
  git_cmd_invokes "$HOOK_CMD" commit || return 1
  # 行き先が空の行は cwd (git_cmd_invokes の約束)。
  # here-string (<<<) で読まない: 各行が改行で終わるので、here-string の足す改行が空の行 (= cwd) を 1 つ増やし、別の repo への commit でも cwd を見る
  while IFS= read -r d; do
    FRESH_COMMIT_DIRS+=("${d:-.}")
  done < <(printf '%s' "$GIT_CMD_TARGET_DIRS")
}
