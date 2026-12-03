#!/usr/bin/env bash
set -euo pipefail
unset CDPATH

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/../../.." && pwd)"
YAML_FILE="$ROOT_DIR/zshlib/tmux-window-name.yaml"
ZSH_LIB="$ROOT_DIR/zshlib/_tmux_window_name.zsh"

TMP_ZDOTDIR="$(mktemp -d)"
TMP_HOME="$(mktemp -d)"
cleanup() {
  rm -rf "$TMP_ZDOTDIR" "$TMP_HOME"
}
trap cleanup EXIT

# mimic expected home layout
ln -s "$ROOT_DIR" "$TMP_HOME/dotfiles"
mkdir -p "$TMP_HOME/.rbenv/bin"
mkdir -p "$TMP_HOME/.rbenv/shims"
mkdir -p "$TMP_HOME/.nodebrew/current/bin"

cat <<EOF > "$TMP_ZDOTDIR/.zshrc"
source "$ROOT_DIR/_zshrc"
EOF

run_zsh() {
  local cmd="$1"
  env -u TMUX -u TMUX_PANE HOME="$TMP_HOME" ZDOTDIR="$TMP_ZDOTDIR" zsh -i -c "$cmd" 2>/dev/null
}

# tmux の中で起動した shell を作る (hook は TMUX があるときだけ登録される)。tmux は呼び出しを
# 記録するだけの stub にし、本物のサーバに触らない (zshrc が PATH を組み直すので、stub は -c の中で先頭へ置く)
TMUX_STUB_DIR="$TMP_HOME/stubbin"
TMUX_STUB_LOG="$TMP_HOME/tmux-calls.log"
mkdir -p "$TMUX_STUB_DIR"
cat > "$TMUX_STUB_DIR/tmux" <<EOS
#!/bin/sh
printf '%s\n' "\$*" >> "$TMUX_STUB_LOG"
EOS
chmod +x "$TMUX_STUB_DIR/tmux"
run_zsh_in_tmux() {
  local cmd="$1"
  HOME="$TMP_HOME" ZDOTDIR="$TMP_ZDOTDIR" TMUX="$TMP_HOME/fake-sock,1,0" TMUX_PANE=%9 \
    zsh -i -c "path=(\"$TMUX_STUB_DIR\" \$path); $cmd" 2>/dev/null
}

assert_equals() {
  local expected="$1"
  local actual="$2"
  local message="$3"
  if [[ "$expected" == "$actual" ]]; then
    printf '✓ %s\n' "$message"
  else
    printf '✗ %s\n  expected: "%s"\n  actual:   "%s"\n' "$message" "$expected" "$actual"
    exit 1
  fi
}

assert_contains() {
  local expected="$1"
  local actual="$2"
  local message="$3"
  if [[ "$actual" == *"$expected"* ]]; then
    printf '✓ %s\n' "$message"
  else
    printf '✗ %s\n  expected to contain: "%s"\n  actual: "%s"\n' "$message" "$expected" "$actual"
    exit 1
  fi
}

assert_file_exists() {
  local file="$1"
  local message="$2"
  if [[ -f "$file" ]]; then
    printf '✓ %s\n' "$message"
  else
    printf '✗ %s\n' "$message"
    exit 1
  fi
}

printf '\n=== Tmux Window Name Tests ===\n\n'

# Test 1: YAML ファイルが存在する
printf '## Test 1: YAML file exists\n'
assert_file_exists "$YAML_FILE" "tmux-window-name.yaml exists"

# Test 2: zsh ライブラリが存在する
printf '\n## Test 2: Zsh library exists\n'
assert_file_exists "$ZSH_LIB" "_tmux_window_name.zsh exists"

# Test 3: YAML に必須エントリが含まれている
printf '\n## Test 3: YAML contains required entries\n'
assert_contains "zsh:" "$(cat "$YAML_FILE")" "YAML contains zsh entry"
assert_contains "nvim:" "$(cat "$YAML_FILE")" "YAML contains nvim entry"
assert_contains "brew:" "$(cat "$YAML_FILE")" "YAML contains brew entry"
assert_contains "claude:" "$(cat "$YAML_FILE")" "YAML contains claude entry"
assert_contains "_default:" "$(cat "$YAML_FILE")" "YAML contains _default entry"

# Test 4: _tmux_get_display_name 関数が定義されている
printf '\n## Test 4: _tmux_get_display_name function exists\n'
result=$(run_zsh "type _tmux_get_display_name" || echo "not found")
assert_contains "function" "$result" "_tmux_get_display_name is a function"

# Test 5: _tmux_get_display_name が YAML からコマンドを取得できる
printf '\n## Test 5: _tmux_get_display_name resolves commands from YAML\n'

# 期待値は YAML 定義の正確な文字列を pin する (assert_contains "nvim" だと _default
# フォールバック時も「アイコン + コマンド名」にコマンド名が含まれて PASS してしまい、
# per-entry のタイプミス/消失を検出できない。YAML のエントリを変えたらここも更新する)。
# nvim のテスト
result=$(run_zsh '_tmux_get_display_name nvim; print -r -- "$REPLY"')
assert_equals " nvim" "$result" "_tmux_get_display_name returns exact nvim entry"

# brew のテスト
result=$(run_zsh '_tmux_get_display_name brew; print -r -- "$REPLY"')
assert_equals " brew" "$result" "_tmux_get_display_name returns exact brew entry"

# claude のテスト
result=$(run_zsh '_tmux_get_display_name claude; print -r -- "$REPLY"')
assert_equals "🤖 claude" "$result" "_tmux_get_display_name returns exact claude entry"

# Test 6: _default が未定義コマンドに適用される
printf '\n## Test 6: _default is applied to unknown commands\n'
result=$(run_zsh '_tmux_get_display_name unknowncommand123; print -r -- "$REPLY"')
assert_contains "unknowncommand123" "$result" "_tmux_get_display_name returns unknown command with default icon"

# Test 7: preexec/precmd フックは tmux の中でだけ登録される
printf '\n## Test 7: Hooks are registered only inside tmux\n'
result=$(run_zsh_in_tmux 'print -r -- "${preexec_functions[*]} | ${precmd_functions[*]}"')
assert_contains "_tmux_preexec" "$result" "_tmux_preexec is registered as a preexec hook inside tmux"
assert_contains "_tmux_precmd" "$result" "_tmux_precmd is registered as a precmd hook inside tmux"
result=$(run_zsh 'print -r -- "${preexec_functions[*]} | ${precmd_functions[*]}"')
if [[ "$result" == *_tmux_pre* ]]; then
  printf '✗ hooks are registered outside tmux: "%s"\n' "$result"
  exit 1
fi
printf '✓ hooks are not registered outside tmux\n'

# Test 8: エイリアスは展開せずタイプ名のまま表示する (2d68f3c の意図的仕様)。
# v=nvim が定義されていても window 名は "v" のまま (resolve しない) ことを確認する。
printf '\n## Test 8: Aliases are shown as-typed (not resolved)\n'
result=$(run_zsh "alias v" || echo "")
if [[ "$result" == *"nvim"* ]]; then
  printf '✓ alias v=nvim is defined\n'
else
  printf '✗ alias v=nvim is not defined\n'
  exit 1
fi
# preexec 経路 (extract → display) が alias 'v' を展開せず "v" を保つこと
result=$(run_zsh '_tmux_extract_command "v foo.txt"; _tmux_get_display_name "$REPLY"; print -r -- "$REPLY"')
assert_contains "v" "$result" "alias 'v' is displayed as-is, not expanded to nvim"
if [[ "$result" == *"nvim"* ]]; then
  printf '✗ alias was unexpectedly expanded to nvim\n'
  exit 1
fi

# Test 9: コマンド抽出がプレフィックスや代入をスキップする
printf '\n## Test 9: Command extraction skips wrappers\n'
result=$(run_zsh '_tmux_extract_command "sudo env FOO=1 /usr/bin/nvim file.txt"; print -r -- "$REPLY"')
assert_equals "nvim" "$result" "_tmux_extract_command strips sudo/env/assignments"

result=$(run_zsh '_tmux_extract_command "FOO=bar brew install fzf"; print -r -- "$REPLY"')
assert_equals "brew" "$result" "_tmux_extract_command ignores leading assignments"

# wrapper 直後の付随フラグ (sudo -E 等) を読み飛ばして実コマンドを拾う
result=$(run_zsh '_tmux_extract_command "sudo -E git status"; print -r -- "$REPLY"')
assert_equals "git" "$result" "_tmux_extract_command skips leading flags after wrappers"

result=$(run_zsh '_tmux_extract_command "noglob make build"; print -r -- "$REPLY"')
assert_equals "make" "$result" "_tmux_extract_command skips noglob wrapper"

# alias バイパスの \cmd は backslash を剥がして実コマンド名で照合する
# (剥がさないと "\nvim" が YAML の nvim にヒットせず _default に落ちる回帰の防止)
result=$(run_zsh '_tmux_extract_command "\nvim file.txt"; print -r -- "$REPLY"')
assert_equals "nvim" "$result" "_tmux_extract_command strips alias-bypass backslash"

# Test 10: OSC 2 タイトルのサニタイズ (制御文字の除去)
printf '\n## Test 10: OSC title sanitization strips control chars\n'
# BEL (0x07) を含むタイトルを渡し、出力 (printf の OSC シーケンス) に 0x07 が
# 残っていないことを確認する。ESC は 0x1b なので干渉しない。
hex=$(run_zsh $'_tmux_set_pane_title "a\abc"' | od -An -tx1 | tr -d ' \n')
if [[ -n "$hex" && "$hex" != *07* ]]; then
  printf '✓ control char (BEL) stripped from OSC title\n'
else
  printf '✗ control char leaked into OSC title (hex: %s)\n' "$hex"
  exit 1
fi

# Test 11: YAML 不在でも _TMUX_ZSH_TITLE が "zsh" にフォールバックする (退行防止)
printf '\n## Test 11: zsh title falls back when YAML is missing\n'
result=$(run_zsh '_TMUX_WINDOW_NAME_YAML=/nonexistent/path.yaml; _tmux_reload_window_names; print -r -- "$_TMUX_ZSH_TITLE"')
assert_equals "zsh" "$result" "_TMUX_ZSH_TITLE falls back to 'zsh' when YAML is absent"

# Test 12: サブコマンド抽出 (base コマンドの次に来る最初の素の語)
printf '\n## Test 12: Subcommand extraction\n'
result=$(run_zsh '_tmux_extract_subcommand "make test"; print -r -- "$REPLY"')
assert_equals "test" "$result" "_tmux_extract_subcommand returns first plain word after base"

result=$(run_zsh '_tmux_extract_subcommand "make -j4 build"; print -r -- "$REPLY"')
assert_equals "build" "$result" "_tmux_extract_subcommand skips flags after base"

result=$(run_zsh '_tmux_extract_subcommand "make FOO=1 install"; print -r -- "$REPLY"')
assert_equals "install" "$result" "_tmux_extract_subcommand skips assignments after base"

result=$(run_zsh '_tmux_extract_subcommand "sudo make install"; print -r -- "$REPLY"')
assert_equals "install" "$result" "_tmux_extract_subcommand skips wrappers before base"

result=$(run_zsh '_tmux_extract_subcommand "git commit -m x"; print -r -- "$REPLY"')
assert_equals "commit" "$result" "_tmux_extract_subcommand returns git subcommand"

# サブコマンドが無い (base コマンドのみ / 後続がフラグだけ) なら空文字
result=$(run_zsh '_tmux_extract_subcommand "make"; print -r -- "$REPLY"')
assert_equals "" "$result" "_tmux_extract_subcommand returns empty when no subcommand"

result=$(run_zsh '_tmux_extract_subcommand "ls -la"; print -r -- "$REPLY"')
assert_equals "" "$result" "_tmux_extract_subcommand returns empty when only flags follow"

# 演算子・リダイレクトが続くだけのときは subcommand 無し (シェル演算子を拾わない)
result=$(run_zsh '_tmux_extract_subcommand "make && echo ok"; print -r -- "$REPLY"')
assert_equals "" "$result" "_tmux_extract_subcommand stops at && (no subcommand)"

result=$(run_zsh '_tmux_extract_subcommand "make | grep x"; print -r -- "$REPLY"')
assert_equals "" "$result" "_tmux_extract_subcommand stops at pipe"

result=$(run_zsh '_tmux_extract_subcommand "make >out"; print -r -- "$REPLY"')
assert_equals "" "$result" "_tmux_extract_subcommand stops at redirection"

result=$(run_zsh '_tmux_extract_subcommand "make; ls"; print -r -- "$REPLY"')
assert_equals "" "$result" "_tmux_extract_subcommand stops at semicolon"

result=$(run_zsh '_tmux_extract_subcommand "make 2>&1 test"; print -r -- "$REPLY"')
assert_equals "" "$result" "_tmux_extract_subcommand stops at fd redirection"

result=$(run_zsh '_tmux_extract_subcommand "make &>log"; print -r -- "$REPLY"')
assert_equals "" "$result" "_tmux_extract_subcommand stops at &> redirection"

result=$(run_zsh '_tmux_extract_subcommand "make &>|log"; print -r -- "$REPLY"')
assert_equals "" "$result" "_tmux_extract_subcommand stops at &>| redirection"

result=$(run_zsh '_tmux_extract_subcommand "make &>>log"; print -r -- "$REPLY"')
assert_equals "" "$result" "_tmux_extract_subcommand stops at &>> redirection"

# 演算子の前に実引数があればそれを拾う (subcommand 抽出は続行)
result=$(run_zsh '_tmux_extract_subcommand "make build && true"; print -r -- "$REPLY"')
assert_equals "build" "$result" "_tmux_extract_subcommand returns arg that precedes an operator"

result=$(run_zsh '_tmux_extract_subcommand "make test >log"; print -r -- "$REPLY"')
assert_equals "test" "$result" "_tmux_extract_subcommand returns arg before redirection"

# Test 13: whitelist (_subcommands) の set 化
printf '\n## Test 13: Subcommand whitelist set\n'
result=$(run_zsh '_tmux_load_yaml; (( ${+_TMUX_SUBCOMMAND_CMDS[make]} )) && echo yes || echo no')
assert_equals "yes" "$result" "make is in the subcommand whitelist"

result=$(run_zsh '_tmux_load_yaml; (( ${+_TMUX_SUBCOMMAND_CMDS[ls]} )) && echo yes || echo no')
assert_equals "no" "$result" "ls is NOT in the subcommand whitelist"

# Test 14: window 名の組み立て (本物の _tmux_preexec が書く OSC 2 の題名を読む。題名の先頭にはアイコンが付く)
printf '\n## Test 14: Title composition (whitelist gating)\n'
osc_title() { local t="${1##*$'\e]2;'}"; printf '%s' "${t%%$'\e'*}"; }
# whitelist コマンドはサブコマンドが付く
result=$(osc_title "$(run_zsh_in_tmux "_tmux_preexec 'make test-zshrc'")")
assert_contains "make test-zshrc" "$result" "whitelisted command shows subcommand in title"
# 非 whitelist コマンドは第1語のみ (フラグは出ない)
result=$(osc_title "$(run_zsh_in_tmux "_tmux_preexec 'ls -la'")")
assert_contains "ls" "$result" "non-whitelisted command keeps base name"
if [[ "$result" == *"-la"* ]]; then
  printf '✗ non-whitelisted command leaked a flag into the title: "%s"\n' "$result"
  exit 1
fi
printf '✓ non-whitelisted command does not leak flags\n'

# Test 15: コマンドの実行で window に @last-touched を打つ (放置フェードの唯一の入力)
printf '\n## Test 15: preexec stamps @last-touched on the window of the pane\n'
. "$ROOT_DIR/tests/lib/wait_until.sh"
: > "$TMUX_STUB_LOG"
run_zsh_in_tmux "_tmux_preexec 'ls'" >/dev/null
stamped() { grep -qE '^set-option -w -t %9 @last-touched [0-9]+$' "$TMUX_STUB_LOG"; }
tt_wait_until stamped || { printf '✗ preexec did not stamp @last-touched:\n'; cat "$TMUX_STUB_LOG"; exit 1; }
printf '✓ preexec stamps @last-touched via tmux set-option -w\n'

printf '\n=== All Tests Completed ===\n'
printf 'All tmux window name tests passed successfully!\n'
