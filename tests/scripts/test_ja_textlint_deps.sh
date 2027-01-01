#!/usr/bin/env bash
# `scripts/ja_textlint_deps.sh` が、起動を確かめられた lock だけを記録することを確かめる。
# 本物の bin/ja-textlint は起こさない (依存が無いと npm ci が走る)。HOME を一時の dir に差し替え、その下の dotfiles に
# 偽の bin/ja-textlint と lock を置く (script は repo のものを起こす)。
# 本物が `--version` に rc 0 と出力を返すことは tests/bin/test_ja_textlint.sh が、記録を _zshrc の監視が読むことは
# tests/zshrc/test_dotfiles_check_result_ownership.sh が見る。
set -euo pipefail
unset CDPATH

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
TMP_DIR="$(mktemp -d)"
trap 'rm -rf "$TMP_DIR"' EXIT

fail=0
note() { printf '✓ %s\n' "$1"; }
bad() { printf '✗ %s\n' "$1"; fail=1; }

STATE_HOME="$TMP_DIR/state"
STATE="$STATE_HOME/dotfiles/ja-textlint-lock.sha256"
FAKE_LOG="$TMP_DIR/fake.log"

# script は $HOME/dotfiles を相手にする。repo の lock (script の置き場の lock) とは中身の違う lock を置く
new_tree() {
  HOME_DIR="$TMP_DIR/home.$1"
  TREE="$HOME_DIR/dotfiles"
  LOCK="$TREE/_claude/skills/ja-writing/textlint/package-lock.json"
  mkdir -p "$TREE/bin" "$(dirname "$LOCK")"
  printf '{"lock":"%s"}\n' "$1" >"$LOCK"
  rm -rf "$STATE_HOME" "$FAKE_LOG"
}

# 偽の bin/ja-textlint。$1 = 本体 (bash)。呼ばれ方 (引数・cwd・JA_TEXTLINT_NO_INSTALL・標準入力) を FAKE_LOG に残す
fake_ja_textlint() {
  cat >"$TREE/bin/ja-textlint" <<'FAKE'
#!/usr/bin/env bash
{
  printf 'args=%s\n' "$*"
  printf 'cwd=%s\n' "$(pwd -P)"
  printf 'no_install=%s\n' "${JA_TEXTLINT_NO_INSTALL-unset}"
  if read -r _line; then echo "stdin=data"; else echo "stdin=eof"; fi
} >"$FAKE_LOG"
FAKE
  printf '%s\n' "$1" >>"$TREE/bin/ja-textlint"
  chmod +x "$TREE/bin/ja-textlint"
}

# 別の cwd から、JA_TEXTLINT_NO_INSTALL を継承させ、読める標準入力を付けて起こす (どれも script が自分で直す)。
# STATE_ENV = XDG_STATE_HOME の渡し方 (env の引数。`-u` を渡せるように、代入より前に置く)
STATE_ENV=("XDG_STATE_HOME=$STATE_HOME")
run_deps() {
  RC=0
  echo "data" >"$TMP_DIR/stdin"
  (cd "$TMP_DIR" && env "${STATE_ENV[@]}" HOME="$HOME_DIR" FAKE_LOG="$FAKE_LOG" JA_TEXTLINT_NO_INSTALL=1 "$ROOT_DIR/scripts/ja_textlint_deps.sh" "$@" <"$TMP_DIR/stdin") \
    >"$TMP_DIR/out" 2>"$TMP_DIR/err" || RC=$?
}

sha_of() { shasum -a 256 "$1" | awk '{print $1}'; }

# --- 1. 起動できたら、その lock の sha256 を記録する ---
new_tree ok
fake_ja_textlint 'echo "fake: npm の進み具合" >&2; echo "v9.9.9"'
run_deps
if [ "$RC" -eq 0 ] && [ "$(cat "$TMP_DIR/out")" = "ja-textlint: textlint v9.9.9" ]; then
  note "起動できたら rc 0 で、バージョンを 1 行で出す"
else
  bad "起動できたのに rc=${RC} / 出力: $(cat "$TMP_DIR/out" "$TMP_DIR/err")"
fi
if [ -f "$STATE" ] && [ "$(cat "$STATE")" = "$(sha_of "$LOCK")" ]; then
  note "確かめた lock (\$HOME/dotfiles のもの。script の置き場のものではない) の sha256 を記録する"
else
  bad "記録が \$HOME/dotfiles の lock の sha256 と違う: $(cat "$STATE" 2>&1) / 期待 $(sha_of "$LOCK")"
fi
if grep -qx 'args=--version' "$FAKE_LOG" && grep -qx "cwd=$(cd "$TREE" && pwd -P)" "$FAKE_LOG"; then
  note "呼び出し元の cwd ではなく、\$HOME/dotfiles で --version を起こす"
else
  bad "起こし方が違う: $(cat "$FAKE_LOG" 2>&1)"
fi
if grep -qx 'no_install=unset' "$FAKE_LOG" && grep -qx 'stdin=eof' "$FAKE_LOG"; then
  note "継承した JA_TEXTLINT_NO_INSTALL を外し、標準入力を渡さない"
else
  bad "JA_TEXTLINT_NO_INSTALL か標準入力が ja-textlint に届いている: $(cat "$FAKE_LOG" 2>&1)"
fi
if grep -qF 'fake: npm の進み具合' "$TMP_DIR/err"; then
  note "ja-textlint の標準エラーをそのまま流す"
else
  bad "ja-textlint の標準エラーが出ていない: $(cat "$TMP_DIR/err")"
fi

# --- 1b. XDG_STATE_HOME を設定していないマシンでは、$HOME/.local/state に記録する ---
new_tree nostatehome
fake_ja_textlint 'echo "v9.9.9"'
STATE_ENV=(-u XDG_STATE_HOME)
run_deps
STATE_ENV=("XDG_STATE_HOME=$STATE_HOME")
home_state="$HOME_DIR/.local/state/dotfiles/ja-textlint-lock.sha256"
if [ "$RC" -eq 0 ] && [ -f "$home_state" ] && [ "$(cat "$home_state")" = "$(sha_of "$LOCK")" ]; then
  note "XDG_STATE_HOME が無ければ \$HOME/.local/state/dotfiles に記録する"
else
  bad "XDG_STATE_HOME が無いときの記録が無いか違う: rc=${RC} / $(cat "$home_state" 2>&1) / $(cat "$TMP_DIR/err")"
fi

# --- 2. 起動できなければ rc 1 で、前の記録を書き換えない ---
for body in 'echo "ja-textlint: npm ci に失敗した" >&2; exit 3' 'exit 0'; do
  new_tree fail
  mkdir -p "$(dirname "$STATE")"
  echo "previous" >"$STATE"
  fake_ja_textlint "$body"
  run_deps
  if [ "$RC" -eq 1 ] && [ "$(cat "$STATE")" = "previous" ] && [ ! -s "$TMP_DIR/out" ] && grep -qF '起動できない' "$TMP_DIR/err"; then
    note "起動できない (${body##*; }) なら rc 1 で、前の記録を残す"
  else
    bad "起動できない (${body}) のに rc=${RC} / 記録: $(cat "$STATE" 2>&1) / 出力: $(cat "$TMP_DIR/out" "$TMP_DIR/err")"
  fi
done
new_tree fail-first
fake_ja_textlint 'exit 3'
run_deps
if [ "$RC" -eq 1 ] && [ ! -e "$STATE" ]; then
  note "記録が無いマシンで起動できなければ、記録を作らない"
else
  bad "起動できないのに記録ができた: rc=${RC} / $(cat "$STATE" 2>&1)"
fi

# --- 2b. 記録を書けなければ rc 1 で、バージョンの行を出さない ---
# 記録のパスに dir を置いて、書き込みを失敗させる (dir の中へ書いて成功にしない)
new_tree unwritable
fake_ja_textlint 'echo "v9.9.9"'
mkdir -p "$STATE"
run_deps
if [ "$RC" -eq 1 ] && [ ! -s "$TMP_DIR/out" ] && grep -qF '記録を書けない' "$TMP_DIR/err" && [ -z "$(ls -A "$STATE")" ]; then
  note "記録を書けなければ rc 1 で、起動できたとは出さない"
else
  bad "記録を書けないのに rc=${RC} / 記録のパスの中: $(ls -A "$STATE") / 出力: $(cat "$TMP_DIR/out" "$TMP_DIR/err")"
fi

# --- 3. 確かめている間に lock が変わったら記録しない ---
new_tree race
fake_ja_textlint 'echo "changed" >>_claude/skills/ja-writing/textlint/package-lock.json; echo "v9.9.9"'
run_deps
if [ "$RC" -eq 1 ] && [ ! -e "$STATE" ] && grep -qF 'lock が変わった' "$TMP_DIR/err"; then
  note "確かめている間に lock が変わったら rc 1 で、記録しない"
else
  bad "lock が変わったのに rc=${RC} / 記録: $(cat "$STATE" 2>&1) / $(cat "$TMP_DIR/err")"
fi

# --- 4. lock が無ければ ja-textlint を起こさない ---
new_tree nolock
fake_ja_textlint 'echo "v9.9.9"'
rm "$LOCK"
run_deps
if [ "$RC" -eq 1 ] && [ ! -e "$FAKE_LOG" ] && [ ! -e "$STATE" ] && grep -qF 'lock を読めない' "$TMP_DIR/err"; then
  note "lock が無ければ rc 1 で、ja-textlint を起こさない"
else
  bad "lock が無いのに rc=${RC} / 起こした: $(cat "$FAKE_LOG" 2>&1) / $(cat "$TMP_DIR/err")"
fi

# --- 5. 使い方 ---
new_tree usage
fake_ja_textlint 'echo "v9.9.9"'
run_deps --help
if [ "$RC" -eq 0 ] && grep -qF 'rc 64' "$TMP_DIR/out" && ! grep -q '^#' "$TMP_DIR/out" && [ ! -e "$FAKE_LOG" ]; then
  note "--help は使い方と rc の読み方を出し、何も起こさない"
else
  bad "--help: rc=${RC} / $(cat "$TMP_DIR/out" "$TMP_DIR/err")"
fi
run_deps extra
if [ "$RC" -eq 64 ] && [ ! -e "$FAKE_LOG" ] && [ ! -e "$STATE" ]; then
  note "引数を渡すと rc 64 で、何も起こさない"
else
  bad "引数つき: rc=${RC} / $(cat "$TMP_DIR/out" "$TMP_DIR/err")"
fi

# --- 6. setup.sh の段: 呼ぶ・skip する・失敗しても続ける ---
# setup.sh を丸ごと起こす tests/setup/test_setup.sh は、この段を skip する (skip の行が出ることだけを見る)。
# ここでは段だけを setup.sh から抜き出し、偽の scripts/ja_textlint_deps.sh と組で起こす
# 行頭の if から行頭の fi までの塊のうち、skip の変数の名前を含むものを段とする (条件の書き方には依らない)
STEP="$(awk '
  /^if / { buf = ""; on = 1 }
  on { buf = buf $0 "\n" }
  on && $0 == "fi" { if (index(buf, "DOTFILES_SKIP_JA_TEXTLINT_DEPS")) { printf "%s", buf; exit } on = 0 }
' "$ROOT_DIR/setup.sh")"
if [ -z "$STEP" ]; then
  bad "setup.sh から ja-textlint の依存の段を抜き出せない (段の形を変えた?)"
else
  new_tree step
  mkdir -p "$TREE/scripts"
  # $1 = 偽の script の rc。残りは env に足す引数 (skip の変数)
  run_step() {
    local fake_rc="$1"
    shift
    printf '#!/bin/sh\necho called >>"%s"\nexit %s\n' "$TMP_DIR/step.log" "$fake_rc" >"$TREE/scripts/ja_textlint_deps.sh"
    chmod +x "$TREE/scripts/ja_textlint_deps.sh"
    rm -f "$TMP_DIR/step.log"
    RC=0
    env -u DOTFILES_SKIP_JA_TEXTLINT_DEPS HOME="$HOME_DIR" "$@" zsh -f -c "${STEP}"$'\n''echo STEP-END' >"$TMP_DIR/out" 2>"$TMP_DIR/err" || RC=$?
  }
  run_step 0
  if [ "$RC" -eq 0 ] && [ -f "$TMP_DIR/step.log" ] && grep -qx 'STEP-END' "$TMP_DIR/out" && ! grep -q 'WARN' "$TMP_DIR/out"; then
    note "setup.sh の段は、skip の変数が無ければ script を呼ぶ"
  else
    bad "skip の変数が無いのに script を呼ばない (か、WARN を出した): rc=${RC} / $(cat "$TMP_DIR/out" "$TMP_DIR/err")"
  fi
  run_step 0 DOTFILES_SKIP_JA_TEXTLINT_DEPS=1
  if [ "$RC" -eq 0 ] && [ ! -e "$TMP_DIR/step.log" ] && grep -qF 'skip: ja-textlint の依存' "$TMP_DIR/out"; then
    note "skip の変数があれば script を呼ばない"
  else
    bad "skip の変数があるのに script を呼んだ (か、skip の行が無い): rc=${RC} / $(cat "$TMP_DIR/out" "$TMP_DIR/err")"
  fi
  run_step 1
  if [ "$RC" -eq 0 ] && [ -f "$TMP_DIR/step.log" ] && grep -q '^WARN: ja-textlint の依存' "$TMP_DIR/out" && grep -qx 'STEP-END' "$TMP_DIR/out"; then
    note "script が失敗したら WARN を出し、setup.sh の残りへ進む"
  else
    bad "script が失敗したのに WARN が無いか、先へ進まない: rc=${RC} / $(cat "$TMP_DIR/out" "$TMP_DIR/err")"
  fi
fi

[ "$fail" -eq 0 ] || exit 1
echo "ok"
