#!/usr/bin/env bash
# root の Makefile の recipe に直に書いた lint が、指摘を見つけたら失敗すること。
# recipe の中で `;` や for で繋ぐと、見つけた道具の rc が後ろのコマンドの rc に置き換わる。
# 壊れたファイルは一覧の先頭に置く (for の最後に置くと、rc を見ていない形でも失敗する)。
set -uo pipefail
unset CDPATH
ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)" || exit 1
cd "$ROOT_DIR" || exit 1
T=$(mktemp -d "${TMPDIR:-/tmp}/lint-recipes.XXXXXX") || exit 1
trap 'rm -rf "$T"' EXIT
fails=0

echo '{}' > "$T/good.json"
echo '{' > "$T/bad.json"
printf -- '---\na: 1\n' > "$T/good.yml"
printf -- '---\na: [\n' > "$T/bad.yml"
: > "$T/good.rb"
echo 'def' > "$T/bad.rb"
: > "$T/good.zsh"
echo 'if' > "$T/bad.zsh"
mkdir "$T/ok" "$T/ng"
printf '#!/bin/sh\nexit 0\n' > "$T/ok/actionlint"
printf '#!/bin/sh\necho "found a problem"\nexit 1\n' > "$T/ng/actionlint"
chmod +x "$T/ok/actionlint" "$T/ng/actionlint"

# expect <名前> <PATH> <期待する rc> <make の引数...>
expect() {
  local name=$1 path=$2 want=$3 out rc
  shift 3
  out=$(env -u MAKEFLAGS -u MAKELEVEL PATH="$path" make "$@" 2>&1)
  rc=$?
  if [ "$rc" -eq "$want" ]; then
    printf '✓ %s\n' "$name"
  else
    printf '✗ %s (rc=%s 期待 %s): %s\n' "$name" "$rc" "$want" "$out"
    fails=$((fails + 1))
  fi
}
# yamllint の無い PATH (ruby で構文だけを見る経路)
bare=/usr/bin:/bin
if PATH="$bare" command -v yamllint >/dev/null; then
  echo "✗ $bare に yamllint がある (ruby の経路を試せない)"
  exit 1
fi

expect "test-json: 正しければ通る" "$PATH" 0 test-json JSON_FILES="$T/good.json"
expect "test-json: 途中の誤りで失敗" "$PATH" 2 test-json JSON_FILES="$T/bad.json $T/good.json"
expect "test-yaml (yamllint なし): 正しければ通る" "$bare" 0 test-yaml YAML_FILES="$T/good.yml"
expect "test-yaml (yamllint なし): 途中の誤りで失敗" "$bare" 2 test-yaml YAML_FILES="$T/bad.yml $T/good.yml"
expect "test-zsh-syntax: 正しければ通る" "$PATH" 0 test-zsh-syntax ZSH_SYNTAX_FILES="$T/good.zsh"
expect "test-zsh-syntax: 途中の誤りで失敗" "$PATH" 2 test-zsh-syntax ZSH_SYNTAX_FILES="$T/bad.zsh $T/good.zsh"
expect "test-ruby-syntax: 正しければ通る" "$PATH" 0 test-ruby-syntax RUBY_SYNTAX_FILES="$T/good.rb"
expect "test-ruby-syntax: 途中の誤りで失敗" "$PATH" 2 test-ruby-syntax RUBY_SYNTAX_FILES="$T/bad.rb $T/good.rb"
expect "test-actionlint: 指摘が無ければ通る" "$T/ok:$PATH" 0 test-actionlint
expect "test-actionlint: 指摘があれば失敗" "$T/ng:$PATH" 2 test-actionlint

if [ "$fails" -gt 0 ]; then
  printf '✗ %d 件失敗\n' "$fails"
  exit 1
fi
