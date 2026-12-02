#!/usr/bin/env bash
# _claude/hooks/deny-edit-in-main-checkout.sh (dotfiles の本体の checkout への Write / Edit を deny) の unit テスト。
# 一時ディレクトリに本体・兄弟の worktree・本体の中の worktree・symlink を作り、合成した hook JSON を stdin で流して deny / allow を pin する。
# 配線 (settings.json) も見る。
set -euo pipefail
unset CDPATH

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
HOOK="$ROOT_DIR/_claude/hooks/deny-edit-in-main-checkout.sh"
SETTINGS="$ROOT_DIR/_claude/settings.json"
HOOK_TIMEOUT=10
# shellcheck source=bin/lib/runtimeout.sh
. "$ROOT_DIR/bin/lib/runtimeout.sh"
runtimeout_resolve "$ROOT_DIR" || exit 1
# shellcheck source=bin/lib/git_location_env.sh
. "$ROOT_DIR/bin/lib/git_location_env.sh"
git_location_env_unset

[ -x "$HOOK" ] || { printf '✗ フックが無いか実行権限が無い: %s\n' "$HOOK"; exit 1; }
command -v jq >/dev/null 2>&1 || { printf '✗ jq が無いため判定を検査できない (フックも jq 不在時は無効)\n'; exit 1; }
for m in Write Edit; do
  jq -e --arg m "$m" '[.hooks.PreToolUse[]? | select((.matcher // "") | split("|") | index($m)) | .hooks[]?.command // ""]
         | map(test("deny-edit-in-main-checkout")) | any' "$SETTINGS" >/dev/null \
    || { printf '✗ PreToolUse(%s) の配下にフックが配線されていない\n' "$m"; exit 1; }
  printf '✓ settings.json の PreToolUse(%s) に配線されている\n' "$m"
done

FIX="$(mktemp -d)"
trap 'rm -rf "$FIX"' EXIT
FIX="$(cd "$FIX" && pwd -P)"
H="$FIX/home"
M="$H/dotfiles"
mkdir -p "$M/_claude/rules" "$M/_claude/skills/audit" "$M/tmp/work" "$M/bin" "$H/.claude/rules" "$H/.claude/skills" "$H/other" "$H/dotfiles-x"
git -C "$M" init -q
printf 'x\n' >"$M/_claude/rules/a.md"
printf 'x\n' >"$M/bin/tool"
printf '{}\n' >"$M/_claude/settings.json"
printf 'x\n' >"$M/_claude/skills/audit/SKILL.md"
printf 'local.json\ntracked.env\n' >"$M/.gitignore"
printf 'x\n' >"$M/tracked.env"
git -C "$M" add -A && git -C "$M" add -f tracked.env && git -C "$M" commit -q -m init
git -C "$M" worktree add -q --detach "$H/dotfiles-wt-a"
git -C "$M" worktree add -q --detach "$M/.claude/worktrees/pg"
git -C "$H/other" init -q
git -C "$H/dotfiles-x" init -q
ln -s "$M/_claude/settings.json" "$H/.claude/settings.json"
# 本番の形: ~/.claude/rules は実 dir で中のファイルが 1 本ずつ symlink、~/.claude/skills/<name> は dir の symlink
ln -s "$M/_claude/rules/a.md" "$H/.claude/rules/a.md"
ln -s "$M/_claude/skills/audit" "$H/.claude/skills/audit"
# rule を改名・削除した後、setup.sh を打つまで残るリンク先の無い symlink
ln -s "$M/_claude/rules/gone.md" "$H/.claude/rules/gone.md"
ln -s "$M" "$H/dotlink"

decision() {  # $1=tool $2=file_path [$3=cwd。省くと /] → deny / allow / timeout / error / harness-error (HOOK_ENV に env の引数を足せる)
  local out rc json
  json="$(mktemp)"
  jq -n --arg t "$1" --arg p "$2" --arg w "${3-/}" '{tool_name:$t,cwd:$w,tool_input:{file_path:$p,content:"x",command:$p}}' >"$json" 2>/dev/null \
    || { rm -f "$json"; echo harness-error; return; }
  # shellcheck disable=SC2086 # HOOK_ENV は env へ渡す NAME=値 の並び。語に割るのが意図
  out="$(env -u DOTFILES_DIR -u CLAUDE_MAIN_CHECKOUT_EDIT HOME="$H" ${HOOK_ENV:-} "$RUNTIMEOUT" "$HOOK_TIMEOUT" "$HOOK" <"$json" 2>/dev/null)"
  rc=$?
  rm -f "$json"
  if [ -n "$out" ]; then
    printf '%s' "$out" | jq -r '.hookSpecificOutput.permissionDecision // "error"' 2>/dev/null || echo error
    return
  fi
  case "$rc" in
    0) echo allow ;;
    124) echo timeout ;;
    *) echo error ;;
  esac
}

FAIL_COUNT=0
expect() {  # $1=期待 $2=説明 $3=tool $4=file_path [$5=cwd]
  local got
  got="$(decision "$3" "$4" "${5-/}")"
  if [ "$got" != "$1" ]; then
    printf '✗ %s\n  期待=%s 実際=%s\n  input: %.200s\n' "$2" "$1" "$got" "$4"
    FAIL_COUNT=$((FAIL_COUNT + 1))
    return
  fi
  printf '✓ %s (%s)\n' "$2" "$1"
}

# --- deny: 本体の checkout の中 ---
expect deny "Edit で本体の既にあるファイル" Edit "$M/_claude/rules/a.md"
expect deny "Write で本体の既にあるファイル" Write "$M/bin/tool"
expect deny "Write で本体の新しいファイル" Write "$M/_claude/rules/new.md"
expect deny "Write で本体のまだ無い dir の中" Write "$M/new/dir/x.md"
expect deny "Write で本体の root の新しいファイル" Write "$M/NEW.md"
expect deny "HOME の .claude/settings.json (本体への symlink のファイル)" Edit "$H/.claude/settings.json"
expect deny "HOME の .claude/rules/ の既にある rule (本体への symlink のファイル)" Edit "$H/.claude/rules/a.md"
expect deny "HOME の .claude/skills/<name>/ (本体への symlink の dir) の下の新しいファイル" Write "$H/.claude/skills/audit/new.md"
expect deny "相対パス (cwd が本体)" Edit "_claude/rules/a.md" "$M"
expect deny "./ で始まる相対パス (cwd が本体の下の dir)" Write "./x.md" "$M/bin"
# shellcheck disable=SC2088 # hook に渡すのは展開していない ~ そのもの
expect deny 'チルダで始まるパス' Edit '~/.claude/settings.json'
expect deny "まだ無い dir の後ろの .. で本体に戻る (tmp の下から)" Edit "$M/tmp/nx/../../bin/tool"
expect deny "まだ無い dir の後ろの .. で本体に戻る (他の repo から)" Write "$H/other/nx/../../dotfiles/bin/tool"
expect deny "まだ無い dir の後ろの .. で symlink に戻る" Edit "$H/.claude/nx/../settings.json"
expect deny "まだ無い dir の後ろの . と .. で本体に戻る" Write "$H/other/nx/./../../dotfiles/bin/tool"
expect deny "リンク先の無い symlink (本体の消えた rule を指す) に Write" Write "$H/.claude/rules/gone.md"
expect deny "追跡中で .gitignore のパターンにも当たるファイル" Edit "$M/tracked.env"
expect deny "本体を指す symlink の dir の下の新しいファイル" Write "$H/dotlink/new/x.md"
expect deny ".. を挟んで本体に戻るパス" Write "$H/other/../dotfiles/bin/tool"
expect deny "tmp を経由して .. で本体に戻るパス" Write "$M/tmp/../bin/tool"
HOOK_ENV="DOTFILES_DIR=$H/other" expect deny "DOTFILES_DIR が指す本体" Write "$H/other/a.md"
HOOK_ENV="GIT_DIR=$H/other/.git GIT_WORK_TREE=$H/other" expect deny "継承した GIT_DIR が別の repo を指していても" Edit "$M/bin/tool"

# --- allow: worktree・tmp/・他の repo・逃げ道 ---
expect allow "兄弟の worktree" Edit "$H/dotfiles-wt-a/bin/tool"
expect allow "兄弟の worktree の新しいファイル" Write "$H/dotfiles-wt-a/new/x.md"
expect allow "本体の中の worktree (.claude/worktrees/)" Edit "$M/.claude/worktrees/pg/bin/tool"
expect allow "本体の中の worktree の新しいファイル" Write "$M/.claude/worktrees/pg/new.md"
expect allow "名前の前方が同じ兄弟の repo" Write "$H/dotfiles-x/a.md"
expect allow "本体の tmp/ の下" Write "$M/tmp/work/report.md"
expect allow "本体の tmp/ のまだ無い dir の下" Write "$M/tmp/new-2026/report.md"
expect allow "他の repo" Edit "$H/other/a.md"
expect allow "repo の外" Write "$FIX/plain/x.md"
expect allow "相対パス (cwd が他の repo)" Write "bin/tool" "$H/other"
expect allow "相対パス (cwd が無い)" Write "bin/tool" ""
expect allow "本体の .gitignore に当たるファイル" Write "$M/local.json"
expect allow "HOME の .claude/rules/ (実 dir) に新しく作るファイル (本体を書かない)" Write "$H/.claude/rules/new.md"
expect allow "Bash (対象外)" Bash "$M/bin/tool"
expect allow "NotebookEdit (対象外)" NotebookEdit "$M/a.ipynb"
HOOK_ENV="CLAUDE_MAIN_CHECKOUT_EDIT=allow" expect allow "CLAUDE_MAIN_CHECKOUT_EDIT=allow" Edit "$M/bin/tool"
HOOK_ENV="CLAUDE_MAIN_CHECKOUT_EDIT=1" expect deny "CLAUDE_MAIN_CHECKOUT_EDIT が allow 以外" Edit "$M/bin/tool"
HOOK_ENV="DOTFILES_DIR=$FIX/nowhere" expect allow "本体が無い (判定できないので通す)" Edit "$M/bin/tool"

# deny の案内が worktree の作り方とパスを含む (止めた理由と次の手が読める)
reason=$(printf '%s' "$(jq -n --arg p "$H/.claude/settings.json" '{tool_name:"Edit",tool_input:{file_path:$p}}')" |
  env -u DOTFILES_DIR HOME="$H" "$RUNTIMEOUT" "$HOOK_TIMEOUT" "$HOOK" 2>/dev/null | jq -r '.hookSpecificOutput.permissionDecisionReason // ""')
case $reason in
  *"worktree add"*"$H/.claude/settings.json (実体は $M/_claude/settings.json)"* | *"$H/.claude/settings.json (実体は $M/_claude/settings.json)"*"worktree add"*)
    printf '✓ deny の理由に worktree の作り方と symlink の実体が出る\n' ;;
  *) printf '✗ deny の理由に worktree の作り方か実体のパスが無い: %.300s\n' "$reason"; FAIL_COUNT=$((FAIL_COUNT + 1)) ;;
esac

if [ "$FAIL_COUNT" -ne 0 ]; then
  printf '✗ %d 件失敗\n' "$FAIL_COUNT"
  exit 1
fi
printf '✓ すべて通過\n'
