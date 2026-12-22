#!/usr/bin/env bash
# scripts/check_go_test_outside_refs.sh が、module の外を `..` で読む Go のテストと workflow の paths の食い違いを落とすことを固定する。
set -uo pipefail
unset CDPATH

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)" || exit 1
CHECK="$ROOT_DIR/scripts/check_go_test_outside_refs.sh"
# shellcheck source=tests/lib/cleanup_on_exit.sh
. "$ROOT_DIR/tests/lib/cleanup_on_exit.sh"
WORK="$(mktemp -d "${TMPDIR:-/tmp}/test-outside-refs.XXXXXX")" || { echo "✗ 一時 dir を作れない"; exit 1; }
tt_cleanup_on_exit "$WORK"
fails=0
ok() { printf '  ✓ %s\n' "$1"; }
ng() { printf '  ✗ %s\n' "$1"; fails=$((fails + 1)); }

# fixture <dir>: module app (テストは src/app/pkg/x_test.go) と、外にある scripts/tool.sh・src/other/・conf を持つ repo。
# workflow の paths は stdin の行。pull_request の側だけ変えるときは PR_ITEMS で渡す
fixture() {
  local r=$1 items
  items=$(cat)
  mkdir -p "$r/src/app/pkg" "$r/src/other" "$r/scripts" "$r/.github/workflows"
  printf 'module app\n' > "$r/src/app/go.mod"
  printf 'module other\n' > "$r/src/other/go.mod"
  : > "$r/src/other/main.go"
  : > "$r/scripts/tool.sh"
  : > "$r/conf"
  : > "$r/conf.bak"
  {
    printf 'name: app\non:\n  push:\n    branches: [master]\n    paths:\n%s\n  pull_request:\n    paths:\n%s\n' "$items" "${PR_ITEMS-$items}"
    printf 'jobs:\n  app:\n    uses: ./.github/workflows/_go-project.yml\n'
  } > "$r/.github/workflows/src_app.yml"
}

# run <名前> <期待の rc> <出力に含む文字列> <テストの本文の行>   (paths は stdin)
run() {
  local r="$WORK/$1" out rc
  fixture "$r"
  printf 'package pkg\n\n%s\n' "$4" > "$r/src/app/pkg/x_test.go"
  out=$("$CHECK" --root "$r" 2>&1); rc=$?
  if [ "$rc" -eq "$2" ] && case "$out" in *"$3"*) true ;; *) false ;; esac; then ok "$1"; else ng "$1: rc=$rc (期待 $2)、[$3] を含まない。出力:"; printf '%s\n' "$out" | sed 's/^/      /'; fi
}

app="      - 'src/app/**'"
all="$app
      - scripts/tool.sh   # テストが読む
      - 'src/other/**'
      - conf"
both='var a = "../../../scripts/tool.sh"
var b = filepath.Join("..", "..", "other")'
conf='var c, _ = os.ReadFile("../../../conf")'

run covered 0 "参照 2 件" "$both" <<<"$all"
run literal-missing 1 "scripts/tool.sh を読むが" "$both" <<<"$app
      - 'src/other/**'"
run join-missing 1 "src/other/ を読むが" "$both" <<<"$app
      - scripts/tool.sh"
# dir の参照は、中の 1 本だけを書いた paths では覆えていない
run dir-needs-glob 1 "足す項目: src/other/**" "$both" <<<"$app
      - scripts/tool.sh
      - src/other/main.go"
# 途中から変数の Join は、そこまでの dir を読むものとして扱う
run join-partial 1 "src/other/ を読むが" 'var b = filepath.Join("..", "..", "other", name)' <<<"$app"
# glob の区切りから後ろを落として、手前の dir を読むものとして扱う
run glob-tail 1 "src/other/ を読むが" 'var g, _ = filepath.Glob("../../other/*.go")' <<<"$app"
run root-file 1 "conf を読むが" "$conf" <<<"$app"
run marker 0 "例外の印 1 件" "$conf // outside-ref: allow 理由" <<<"$app"
run marker-without-reason 1 "conf を読むが" "$conf // outside-ref: allow" <<<"$app"
# テストデータの字面 (repo に実在しない先) と module の中の参照だけなら、外への参照は 0 件。抽出の壊れと見分けられないので落とす
run no-outside-refs 1 "1 件も見つからない" 'var d = []string{"../../../etc/passwd", "..", "../sibling.go"}' <<<"$app"
run comment-is-not-a-ref 1 "1 件も見つからない" '// "../../../conf" を読む、とコメントに書いただけ' <<<"$app"
run commented-item 1 "conf を読むが" "$conf" <<<"$app
      # - conf"
run similar-name 1 "conf.bak を読むが" 'var c, _ = os.ReadFile("../../../conf.bak")' <<<"$app
      - conf"
PR_ITEMS="$app" run push-only 1 "pull_request.paths が覆っていない" "$conf" <<<"$app
      - conf"

r="$WORK/empty"; mkdir -p "$r/src/app" "$r/.github/workflows"; printf 'module app\n' > "$r/src/app/go.mod"
out=$("$CHECK" --root "$r" 2>&1); rc=$?
if [ "$rc" -eq 1 ] && [[ "$out" == *"1 本も見つからない"* ]]; then ok "no-test-files"; else ng "no-test-files: rc=$rc 出力: $out"; fi

out=$("$CHECK" 2>&1); rc=$?
if [ "$rc" -eq 0 ] && [[ "$out" =~ 参照\ ([0-9]+)\ 件 ]] && [ "${BASH_REMATCH[1]}" -gt 0 ]; then ok "この repo は緑 (${BASH_REMATCH[1]} 件)"; else ng "この repo: rc=$rc 出力: $out"; fi

if [ "$fails" -gt 0 ]; then printf '✗ %d 件失敗\n' "$fails"; exit 1; fi
printf '✓ check_go_test_outside_refs のテスト: すべて成功\n'
tt_reached_end
