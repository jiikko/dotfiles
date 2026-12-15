#!/bin/sh
set -eu
unset CDPATH CODEX_HOME

test_dir=$(cd "$(dirname "$0")" && pwd)
root_dir=$(cd "$test_dir/../.." && pwd)
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

# 空白を含む一時 HOME で、実ユーザーの設定と共有 checkout に書かない。
export HOME="$tmp/test home"
mkdir -p "$HOME"
ln -s "$root_dir" "$HOME/dotfiles"
installer="$root_dir/scripts/install_agent_instructions.sh"
profile="$HOME/.codex"
target="$profile/AGENTS.md"
instructions="$HOME/dotfiles/_codex/AGENT.md"

check_absent() {
  if [ -e "$1" ] || [ -L "$1" ]; then
    printf 'Unexpected file or symlink: %s\n' "$1" >&2
    exit 1
  fi
}

# 初回リンクが実際に読めること、再実行と override で変化しないこと。
"$installer"
test "$(readlink "$target")" = "$instructions"
cmp "$target" "$instructions"
printf '%s\n' 'preserve override' > "$profile/AGENTS.override.md"
CODEX_HOME="$profile" "$installer"
test "$(readlink "$target")" = "$instructions"
cmp "$target" "$instructions"
test "$(cat "$profile/AGENTS.override.md")" = 'preserve override'
rm "$target"
check_absent "$target"

# 明示した別プロファイルも、既定の場所も変更しない。
mkdir -p "$tmp/alternate"
CODEX_HOME="$tmp/alternate" "$installer" 2>"$tmp/warning"
grep -q 'CODEX_HOME' "$tmp/warning"
check_absent "$target"
check_absent "$tmp/alternate/AGENTS.md"

# 実ファイル、ディレクトリ、ユーザーの相対 dangling link は衝突扱い。
printf '%s\n' 'existing rules' > "$target"
"$installer" 2>"$tmp/warning"
grep -q '既存の' "$tmp/warning"
test ! -L "$target"
test "$(cat "$target")" = 'existing rules'
rm "$target"

mkdir "$target"
"$installer" 2>"$tmp/warning"
grep -q '既存の' "$tmp/warning"
rmdir "$target"

ln -s ../missing.md "$target"
"$installer" 2>"$tmp/warning"
grep -q '既存の' "$tmp/warning"
test "$(readlink "$target")" = ../missing.md

# 旧ルートのプレビュー版を指すリンクも、壊れていても自動では置き換えない。
legacy_home="$tmp/legacy-home"
legacy_link="$legacy_home/.codex/AGENTS.md"
old_preview="$legacy_home/dotfiles/agent.md"
mkdir -p "$legacy_home/dotfiles/_codex" "$legacy_home/.codex"
cp "$instructions" "$legacy_home/dotfiles/_codex/AGENT.md"
ln -s "$old_preview" "$legacy_link"
test ! -e "$legacy_link"
HOME="$legacy_home" "$installer" 2>"$tmp/warning"
grep -q '既存の' "$tmp/warning"
test "$(readlink "$legacy_link")" = "$old_preview"
test ! -e "$legacy_link"

# シンボリックリンク化済みの親の先に書き込まない。
mv "$profile" "$tmp/previous"
ln -s "$tmp/alternate" "$profile"
"$installer" 2>"$tmp/warning"
grep -q '実ディレクトリではない' "$tmp/warning"
test "$(readlink "$profile")" = "$tmp/alternate"
check_absent "$target"

# ソースのない HOME では壊れたリンクもディレクトリも作らない。
mkdir -p "$tmp/missing-home/dotfiles"
printf '%s\n' '旧パスを読み込まない' > "$tmp/missing-home/dotfiles/agent.md"
if HOME="$tmp/missing-home" "$installer" 2>"$tmp/warning"; then
  printf 'Unexpected success without _codex/AGENT.md\n' >&2
  exit 1
fi
grep -qF 'ERROR: ~/dotfiles/_codex/AGENT.md' "$tmp/warning"
check_absent "$tmp/missing-home/.codex"

# リンクだけが残っている場合もリンクを消さず、ソース欠落を報告する。
missing_profile="$tmp/missing-home/.codex"
missing_source="$tmp/missing-home/dotfiles/_codex/AGENT.md"
mkdir "$missing_profile"
ln -s "$missing_source" "$missing_profile/AGENTS.md"
if HOME="$tmp/missing-home" "$installer" 2>"$tmp/warning"; then
  printf 'Unexpected success with a missing managed source\n' >&2
  exit 1
fi
grep -qF 'ERROR: ~/dotfiles/_codex/AGENT.md' "$tmp/warning"
test "$(readlink "$missing_profile/AGENTS.md")" = "$missing_source"

printf '%s\n' '[test-agent-instructions-link] fresh, re-run, override, rollback, redirected profiles, legacy preview and conflicts passed'
