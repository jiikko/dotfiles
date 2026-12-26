#!/usr/bin/env bash
set -euo pipefail
unset CDPATH

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
TMP_ZDOTDIR="$(mktemp -d)"
TMP_HOME="$(mktemp -d)"
cleanup() {
  rm -rf "$TMP_ZDOTDIR" "$TMP_HOME"
}
trap cleanup EXIT

cat <<EOF > "$TMP_ZDOTDIR/.zshrc"
source "$ROOT_DIR/_zshrc"
EOF

# mimic expected home layout
ln -s "$ROOT_DIR" "$TMP_HOME/dotfiles"
mkdir -p "$TMP_HOME/.rbenv/bin"
mkdir -p "$TMP_HOME/.rbenv/shims"
mkdir -p "$TMP_HOME/.nodebrew/current/bin"

# Create dummy rbenv script for lazy loading to work
cat > "$TMP_HOME/.rbenv/bin/rbenv" <<'RBENV'
#!/bin/sh
echo "dummy rbenv"
RBENV
chmod +x "$TMP_HOME/.rbenv/bin/rbenv"

run_zsh() {
  local cmd="$1"
  local mode="${2:-interactive}"
  local opts=(-i)
  if [[ "$mode" == "login" ]]; then
    opts=(-i -l)
  fi
  HOME="$TMP_HOME" ZDOTDIR="$TMP_ZDOTDIR" zsh "${opts[@]}" -c "$cmd"
}

assert_contains() {
  local haystack="$1"
  local needle="$2"
  local message="$3"
  if [[ "$haystack" != *"$needle"* ]]; then
    printf '✗ %s\n' "$message"
    printf '  expected to find: %s\n' "$needle"
    exit 1
  else
    printf '✓ %s\n' "$message"
  fi
}

# 1. fzf-history-widget is available
if run_zsh 'type fzf-history-widget >/dev/null'; then
  printf '✓ fzf-history-widget is defined\n'
else
  printf '✗ fzf-history-widget is not defined\n'
  exit 1
fi

# 2. Ctrl-R is bound to fzf-history-widget
bind_output="$(run_zsh 'bindkey "^R"')"
assert_contains "$bind_output" "fzf-history-widget" "Ctrl-R is bound to fzf-history-widget"

# 3. Base FZF options stay intact
fzf_opts="$(run_zsh 'print -r -- $FZF_DEFAULT_OPTS')"
assert_contains "$fzf_opts" "--height 80%" "FZF_DEFAULT_OPTS preserves height setting"
assert_contains "$fzf_opts" "--reverse" "FZF_DEFAULT_OPTS preserves reverse setting"

# 4. rbenv lazy-loading wrapper is defined inside the sandbox
# ホストの rbenv 有無で gate しない: 検証対象はサンドボックス側 (TMP_HOME に無条件で
# 用意したダミー rbenv に対し _zshrc の _lazy_anyenv_manager が lazy wrapper 関数を
# 定義するか) であり、ホスト gate だと rbenv の無い CI / 新規開発機で毎回
# silent skip され、せっかくのダミーが一度も使われない false-pass になる。
# PATH 側 (shims が載るか) は Test 5 が無条件で検証している。
rbenv_kind="$(run_zsh 'whence -w rbenv' | awk 'END{print}')"
assert_contains "$rbenv_kind" "function" "rbenv lazy wrapper function is defined in interactive shells"

# 5. PATH includes expected local bins
path_output="$(run_zsh 'print -r -- $PATH' | awk 'END{print}')"
expected_home="$TMP_HOME"
assert_path_contains() {
  local path_str="$1"
  shift
  local -a parts
  local IFS=':'
  read -r -a parts <<< "$path_str"
  local target
  for target in "$@"; do
    local found=0
    for part in "${parts[@]}"; do
      if [[ "$part" == "$target" ]]; then
        found=1
        break
      fi
    done
    if (( found == 0 )); then
      printf '✗ PATH is missing expected entry: %s\n' "$target"
      exit 1
    fi
  done
  printf '✓ PATH contains required entries\n'
}
assert_path_contains "$path_output" \
  "$expected_home/.rbenv/shims" \
  "$expected_home/.nodebrew/current/bin" \
  "$expected_home/dotfiles/bin"

# 6. Git-branch picker key binding is present
git_branch_binding="$(run_zsh 'bindkey "^g^b"')"
assert_contains "$git_branch_binding" "select-git-branch-friendly" "Ctrl-g Ctrl-b is bound to branch selector"

# 7. zcompile command exists (used by zshrc)
if run_zsh 'command -v zcompile >/dev/null'; then
  printf '✓ zcompile is available in zsh\n'
else
  printf '✗ zcompile is missing; required for cached compdump\n'
  exit 1
fi

# 8. av1c は対話シェルでは「関数」として解決する (PATH の bin/binav1c より優先される)
# 引数なし av1c のクリップボード入力は __av1ify_clipboard_mode_available が -o interactive を
# 要求するため、ここが bin/binav1c (非対話のサブプロセス) に落ちると機能が黙って死ぬ。
# stdin は /dev/null に落とす: 端末のまま走らせると本物のクリップボードを読んで入力待ちになる。
av1c_kind="$(run_zsh 'whence -w av1c' </dev/null | awk 'END{print}')"
assert_contains "$av1c_kind" "function" "av1c is a shell function in interactive shells"

# 8b. bin/ に av1c という実行ファイルを置かない (シェル関数と PATH の名前衝突を防ぐ)
# 衝突していると、_zshrc を読み直していないシェル (= av1c() 未定義) で `av1c` が黙って
# スクリプトへ落ち、引数なしのクリップボード入力がヘルプ表示に化ける (2026-08-23 実測)。
# 名前を分けてあれば同じ状況は command not found になり、リロードが要ると気づける。
# 非対話版は bin/binav1c。
if [ -e "$ROOT_DIR/bin/av1c" ]; then
  printf '✗ bin/av1c exists; it shadows the av1c shell function in stale shells (use bin/binav1c)\n'
  exit 1
fi
printf '✓ bin/ has no av1c executable shadowing the shell function\n'

# 8c. mp3toaac は PATH に bin が無くても関数から実体を直接起動する。
MP3TOAAC_TEST_BIN="$TMP_HOME/mp3toaac-path"
mkdir -p "$MP3TOAAC_TEST_BIN"
cat > "$MP3TOAAC_TEST_BIN/python3" <<'PYTHON'
#!/bin/sh
printf '%s\n' "$@" > "$MP3TOAAC_ARGS_LOG"
printf 'MOCK_PYTHON3_RAN\n'
PYTHON
chmod +x "$MP3TOAAC_TEST_BIN/python3"
MP3TOAAC_ARGS_LOG="$TMP_HOME/mp3toaac-args.log"
mp3toaac_output="$(HOME="$TMP_HOME" ZDOTDIR="$TMP_ZDOTDIR" \
  MP3TOAAC_TEST_PATH="$MP3TOAAC_TEST_BIN" MP3TOAAC_ARGS_LOG="$MP3TOAAC_ARGS_LOG" \
  zsh -i -c '
    PATH="$MP3TOAAC_TEST_PATH"
    mp3toaac --sentinel-argument
  ' 2>/dev/null)"
assert_contains "$mp3toaac_output" "MOCK_PYTHON3_RAN" "mp3toaac runs without dotfiles/bin on PATH"
mp3toaac_args="$(cat "$MP3TOAAC_ARGS_LOG")"
assert_contains "$mp3toaac_args" "$TMP_HOME/dotfiles/bin/mp3toaac" "mp3toaac wrapper invokes the dotfiles binary directly"
assert_contains "$mp3toaac_args" "--sentinel-argument" "mp3toaac forwards its arguments"

# 9. av1c を呼んだ後も av1ify の lazy-reload ラッパーが残る
# 同じ lib (_av1ify.zsh) が av1ify も再定義するので、_reload_then_call の復元対象から
# 漏らすと av1ify が実体で固定され、lib を編集しても反映されなくなる (無音の劣化)。
av1ify_body="$(run_zsh 'av1c >/dev/null 2>&1; functions av1ify' </dev/null)"
assert_contains "$av1ify_body" "_reload_then_call" "av1ify keeps its lazy-reload wrapper after av1c runs"
for wrapper in mp3toaac av1ify av1c; do
  wrapper_body="$(run_zsh "mp3toaac --help >/dev/null 2>&1; functions $wrapper" </dev/null)"
  assert_contains "$wrapper_body" "_reload_then_call" "$wrapper keeps its lazy-reload wrapper after mp3toaac runs"
done

# 10. ~/dotfiles/bin のコマンドはヒストリに入れない (zshaddhistory が 1 を返す)
# 入力は zsh が渡す形どおり末尾に改行を付ける。bin/lib はディレクトリなので対象外。
hist_rcs="$(run_zsh '
  (( ${zshaddhistory_functions[(Ie)_dotfiles_hist_skip_bin]} )) && print -n "hooked "
  for l in "ci-log -l" "FOO=1 glogx" "FOO=\"a b\" ci-log" "ls -la" "lib" "bin/ci-log" "echo ci-log"; do
    _dotfiles_hist_skip_bin "$l"$'"'"'\n'"'"'; print -n "$? "
  done' </dev/null | awk 'END{print}')"
assert_contains "$hist_rcs" "hooked 1 1 1 0 0 0 0 " "commands in ~/dotfiles/bin are kept out of history"

printf 'All zshrc tests passed.\n'
