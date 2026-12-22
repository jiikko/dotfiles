#!/usr/bin/env bash
# check_test_scope_decl.sh — repo を走査するテストに、`# test-scope:` の宣言が無い形を落とす。
#
#   scripts/check_test_scope_decl.sh [--list] [<repo の root>]     # root を指定しないときは、この script のある repo
#   --list は、走査の語に当たったテストを `scan<TAB>パス` で 1 行ずつ出す (どのテストを走査と読んだかを確かめる)
#
# なぜ: make test は、差に関係するテストだけを選ぶ (scripts/test_scope.py)。選び方は、テストの本文が名指すファイルと
#   数え上げる dir から導くので、repo 全体・dir の中身を名指さずに走査するテスト (`git ls-files` で全部のファイルを見る等) は、
#   どのファイルを変えても選ばれない。そういうテストは自分で宣言する。
#
# 落とすもの (tests/ の下の test_*.sh と *.bats。tests/selftest は make test が回さないので見ない):
#   - コメントでない行に走査の語があるのに、宣言が 1 行も無い。走査の語:
#       git ls-files / git grep / git archive (`git -C <dir>`・`git -c k=v` を挟む形も)
#       repo の root そのものへの grep -r と find (`.`・"$ROOT_DIR"・"$REPO_ROOT" など。root の下の dir を名指す形は見ない)
#   - 宣言の形の誤り (`# test-scope:` の後が always・reads <パス>…・local <理由> のどれでもない / reads のパスが repo に無い)
#   - 見たテストが 0 本・走査の語に当たるテストが 0 本 (列挙か語の一覧が壊れている)
#
# 宣言 (テストの中のコメントの 1 行。行頭から書く):
#   # test-scope: always            repo 全体を見る。差があれば毎回回す
#   # test-scope: reads <パス>…     名指さずに読む dir・ファイル。その下を変えたら回す
#   # test-scope: local <理由>      走査の語はあるが、この repo を走査していない (一時の repo へ向けた git・hook へ渡す文字列など)
#
# 検出しないもの: 変数で組んだパスの走査 (`find "$d"`)・テストが呼ぶ道具の中での走査・一覧に無い root の変数名・
#   走査の範囲と宣言の中身が合っているか (always で足りるのに reads と書いた等)。「走査するテストを足して宣言を忘れる」を止める網で、網羅はしない。
#
# rc: 0 = 違反なし / 1 = 違反・検査できない
set -uo pipefail
unset CDPATH
case "${1:-}" in
  -h | --help)
    sed -n '2,/^set -uo/p' "${BASH_SOURCE[0]}" | sed '$d; s/^# \{0,1\}//'
    exit 0
    ;;
esac
list=0
if [ "${1:-}" = --list ]; then list=1; shift; fi
ROOT_DIR="${1:-$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)}"
cd "$ROOT_DIR" || { printf '✗ repo の root へ移動できない: %s\n' "$ROOT_DIR"; exit 1; }
[ -d tests ] || { printf '✗ tests/ が無い: %s\n' "$ROOT_DIR"; exit 1; }

ROOT_VAR='"?\$\{?(ROOT_DIR|ROOT|REPO_ROOT|REPO|DOTFILES_DIR|root|repo_root|repo|top)\}?"?'
SCAN="git( +-[cC] +[^ ]+)* +(ls-files|grep|archive)( |\$)"
SCAN="$SCAN|grep +-[A-Za-z]*[rR][A-Za-z]*( .*)? (\\.|$ROOT_VAR)( |\$|\\))"
SCAN="$SCAN|find +(\\.|$ROOT_VAR)( |\$)"

files=$(find tests -type f \( -name 'test_*.sh' -o -name '*.bats' \) ! -name '*helper*' ! -path 'tests/selftest/*' | LC_ALL=C sort)
[ -n "$files" ] || { printf '✗ tests/ の下にテストを 1 本も列挙できなかった\n'; exit 1; }

checked=0
scanning=0
bad=0
while IFS= read -r f; do
  checked=$((checked + 1))
  decls=$(grep -nE '^#[[:space:]]*test-scope:' "$f" || true)
  if [ -n "$decls" ]; then
    while IFS= read -r d; do
      body=$(printf '%s\n' "$d" | sed -E 's/^[0123456789]+:#[[:space:]]*test-scope:[[:space:]]*//; s/[[:space:]]+$//')
      case "$body" in
        always) ;;
        "local "?*) ;;
        "reads "?*)
          for p in ${body#reads }; do
            [ -e "$p" ] || { printf '✗ %s:%s  reads のパスが repo に無い: %s\n' "$f" "${d%%:*}" "$p"; bad=$((bad + 1)); }
          done
          ;;
        *) printf '✗ %s:%s  宣言の形が違う (always / reads <パス>… / local <理由>): %s\n' "$f" "${d%%:*}" "$body"; bad=$((bad + 1)) ;;
      esac
    done <<<"$decls"
  fi
  hit=$(grep -vE '^[[:space:]]*#' "$f" | grep -nE "$SCAN" | head -1 || true)
  [ -n "$hit" ] || continue
  scanning=$((scanning + 1))
  [ "$list" -eq 0 ] || printf 'scan\t%s\n' "$f"
  if [ -z "$decls" ]; then
    printf '✗ %s  repo を走査する語があるのに宣言が無い: %s\n' "$f" "$(printf '%s' "${hit#*:}" | cut -c1-100)"
    bad=$((bad + 1))
  fi
done <<<"$files"

[ "$scanning" -gt 0 ] || { printf '✗ 走査の語に当たるテストが 0 本 (%d 本を見た。語の一覧が壊れている)\n' "$checked"; exit 1; }
if [ "$bad" -gt 0 ]; then
  printf '\n宣言の違反が %d 件。テストの 2 行目あたりに、次のどれかを 1 行書く (意味は scripts/check_test_scope_decl.sh --help):\n' "$bad"
  printf '  # test-scope: always\n  # test-scope: reads <パス>…\n  # test-scope: local <理由>\n'
  exit 1
fi
printf '✓ repo を走査する語のあるテスト %d 本は、どれも test-scope の宣言を持つ (テスト %d 本を見た)\n' "$scanning" "$checked"
