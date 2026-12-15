#!/bin/sh
# setup.sh から標準の Codex プロファイルに共通指示へのリンクだけを追加する。
set -u

instructions="$HOME/dotfiles/_codex/AGENT.md"
profile="$HOME/.codex"
target="$profile/AGENTS.md"

if [ -n "${CODEX_HOME:-}" ] && [ "$CODEX_HOME" != "$profile" ]; then
  printf '%s\n' 'WARN: CODEX_HOME が既定と異なるため ~/.codex/AGENTS.md は変更しない' >&2
  exit 0
fi
if [ -L "$profile" ] || { [ -e "$profile" ] && [ ! -d "$profile" ]; }; then
  printf '%s\n' 'WARN: ~/.codex が実ディレクトリではないため共通指示を設定しない' >&2
  exit 0
fi

if [ ! -f "$instructions" ] || [ ! -r "$instructions" ] || [ ! -s "$instructions" ]; then
  printf '%s\n' 'ERROR: ~/dotfiles/_codex/AGENT.md を読めないか空のためリンクを変更しない' >&2
  exit 1
fi
if [ -L "$target" ] && [ "$(readlink "$target")" = "$instructions" ]; then
  exit 0
fi
if [ -e "$target" ] || [ -L "$target" ]; then
  printf '%s\n' 'WARN: 既存の ~/.codex/AGENTS.md は変更しない' >&2
  exit 0
fi

mkdir -p "$profile" || exit 1
# ln だと確認後に同名ディレクトリが作られたときにその中へリンクを作る。
# symlink(2) は指定名にだけ作り、同名のエントリーがあれば失敗する。
perl -e 'symlink($ARGV[0], $ARGV[1]) or die "symlink: $!\n"' -- "$instructions" "$target"
