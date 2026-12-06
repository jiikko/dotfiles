#!/usr/bin/env bash
# scripts/check_skill_sparse_checkout.sh が、sparse の一覧から replace を辿った先の dir と、repo に無いパスの漏れを落とすことを固定する。
set -uo pipefail
unset CDPATH

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)" || exit 1
CHECK="$ROOT_DIR/scripts/check_skill_sparse_checkout.sh"
WORK="$(mktemp -d "${TMPDIR:-/tmp}/test-skill-sparse.XXXXXX")" || { echo "✗ 一時 dir を作れない"; exit 1; }
trap 'rm -rf "$WORK"' EXIT
fails=0
ok() { printf '  ✓ %s\n' "$1"; }
ng() { printf '  ✗ %s\n' "$1"; fails=$((fails + 1)); }

# fixture <dir> <sparse の一覧>: app が dep を、dep が deep を replace で使う repo を作る
fixture() {
  local r=$1
  mkdir -p "$r/src/app" "$r/src/dep" "$r/src/deep" "$r/bin" "$r/_claude/skills/x"
  printf 'module app\n\nreplace dep => ../dep\n' > "$r/src/app/go.mod"
  printf 'module dep\n\nreplace (\n\tdeep => ../deep\n)\n' > "$r/src/dep/go.mod"
  printf 'module deep\n' > "$r/src/deep/go.mod"
  : > "$r/bin/app"
  # shellcheck disable=SC2016 # 文書に書く git のコマンドの "$D" は展開しない
  printf '# x\n\n```sh\ngit -C "$D" sparse-checkout set --no-cone \\\n  %s\ngit -C "$D" checkout master\n```\n' "$2" > "$r/_claude/skills/x/README.md"
}

# run <名前> <期待の rc> <出力に含む文字列> <sparse の一覧>
run() {
  local r="$WORK/$1" out rc
  fixture "$r" "$4"
  out=$("$CHECK" "$r" 2>&1); rc=$?
  if [ "$rc" -eq "$2" ] && case "$out" in *"$3"*) true ;; *) false ;; esac; then ok "$1"; else ng "$1: rc=$rc (期待 $2)、[$3] を含まない。出力:"; printf '%s\n' "$out" | sed 's/^/      /'; fi
}

run full 0 "src/ の項目 3 件" '/bin/app /src/app/ /src/dep/ /src/deep/'
run missing-direct 1 "/src/dep/ が無い" '/bin/app /src/app/ /src/deep/'
run missing-transitive 1 "/src/deep/ が無い" '/bin/app /src/app/ /src/dep/'
run stale-path 1 "/bin/gone が repo に無い" '/bin/gone /src/app/ /src/dep/ /src/deep/'
run no-src 1 "go.mod を持つ src/<m>/ が無い" '/_claude/'
run missing-root 1 "/src/app/ が無い (入口の /bin/app" '/bin/app /src/dep/ /src/deep/'

# run_doc <名前> <期待の rc> <出力に含む文字列>: README の本文を stdin から受ける
run_doc() {
  local r="$WORK/$1" out rc
  fixture "$r" '/bin/app'
  cat > "$r/_claude/skills/x/README.md"
  out=$("$CHECK" "$r" 2>&1); rc=$?
  if [ "$rc" -eq "$2" ] && case "$out" in *"$3"*) true ;; *) false ;; esac; then ok "$1"; else ng "$1: rc=$rc (期待 $2)、[$3] を含まない。出力:"; printf '%s\n' "$out" | sed 's/^/      /'; fi
}

run_doc continuation 1 "/src/deep/ が無い" <<'EOF'
```sh
git -C "$D" sparse-checkout set --no-cone \
  /bin/app \
  /src/app/ /src/dep/ # deep は書き忘れ
git -C "$D" checkout master
```
EOF
run_doc continuation-ok 0 "src/ の項目 3 件" <<'EOF'
```sh
git -C "$D" sparse-checkout set --no-cone \
  /bin/app \
  /src/app/ /src/dep/ /src/deep/ # 全部
```
EOF
# 1 つ目の一覧だけが dep を持つ。合わせて読むと 2 つ目の漏れが隠れる
run_doc two-blocks 1 "/src/dep/ が無い" <<'EOF'
```sh
git sparse-checkout set /src/app/ /src/dep/ /src/deep/
```
別の取り出し方:
```sh
git sparse-checkout set /src/app/ /src/deep/
```
EOF
run_doc comment-backslash 1 "/src/dep/ が無い" <<'EOF'
```sh
git sparse-checkout set --no-cone \
  /bin/app /src/app/ # app の本体 \
  /src/dep/ /src/deep/
```
EOF
run_doc quoted-and-chained 0 "src/ の項目 3 件" <<'EOF'
```sh
git sparse-checkout set '/bin/app' "/src/app/" /src/dep/ /src/deep/ && git checkout master
```
EOF
run_doc prompt 1 "行頭が git でない set の行" <<'EOF'
```sh
git sparse-checkout set /bin/app /src/app/ /src/dep/ /src/deep/
$ git sparse-checkout set /src/app/
```
EOF
run_doc inline-mention 0 "src/ の項目 3 件" <<'EOF'
一覧は sparse-checkout set /src/nope/ のように書く (この行は git のコマンドではない)。
```sh
git sparse-checkout set /src/app/ /src/dep/ /src/deep/
```
EOF

empty="$WORK/empty"; mkdir -p "$empty/_claude/skills/x"
printf '# 一覧の無い文書\n' > "$empty/_claude/skills/x/README.md"
out=$("$CHECK" "$empty" 2>&1); rc=$?
if [ "$rc" -eq 1 ]; then ok "sparse の文書が 0 件なら失敗"; else ng "sparse の文書が 0 件で rc=$rc: $out"; fi

out=$("$CHECK" 2>&1); rc=$?
if [ "$rc" -eq 0 ]; then ok "この repo の実物は緑"; else ng "この repo の実物で rc=$rc"; printf '%s\n' "$out" | sed 's/^/      /'; fi

[ "$fails" -eq 0 ] || { echo "✗ $fails 件失敗"; exit 1; }
echo "✓ check_skill_sparse_checkout.sh"
