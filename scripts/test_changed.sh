#!/bin/sh
# test_changed.sh — 変えたパスを scripts/test_scope.py に渡し、選ばれたものを実行する (make test-changed PATHS="..." の本体)。
#
# 何を選ぶかはここに書かない。選び方の規則は scripts/test_scope.py だけが持つ (対応表を 2 つ持つと片方が古くなる)。
# 対象のパスは必ず引数で受ける: 共有の作業ツリーでは git の差に他のセッションの変更が混ざる。
set -u

usage() {
  cat <<'EOF'
usage: test_changed.sh [--dry-run] <path>...
       make test-changed PATHS="<path> <path>..." [DRY_RUN=1]

変えたファイルのパスから、回すテスト・Go の module・make の target を選んで実行する。
パスは repo の root からの相対 (git status が出す形。先頭の ./ は剥がす)。無いパスは削除として扱う。
空白・改行を含むファイル名は渡せない (make の $(PATHS) の展開で分かれる)。

  --dry-run   実行せず、選んだものと理由だけを出す (make 経由は DRY_RUN=1。1 だけが有効)
  --help      このヘルプを出す

選び方の規則と出力の読み方は `scripts/test_scope.py --help`。要点:
  - test-lint と test-syntax は毎回回す
  - テストは 1 本ずつ選ぶ (本文が名指すファイル・数え上げるディレクトリ・テストの中の `# test-scope:` の宣言)
  - Go の module は .github/workflows/src_<m>.yml の paths から選び、lint と test を回す
  - 共通の部品 (Makefile・tests/lib・bin/lib など) と、名指すテストが 1 本も無い道具は、全部 (`make test-full`) に切り替える
  - 検査の仕組みを変えたときと、差のファイルを自己テストが名指すときは、`make test-self` も回す

終了コード: 0 = 選んだものが全部通った (--dry-run は選べた) / 1 = 失敗があった・パスが無い / 64 = パスの形の誤り

例:
  make test-changed PATHS="_claude/hooks/tmux-pane-state.sh _claude/settings.json"
  make test-changed PATHS="src/glogx/tui.go src/glogx/render.go"
  make test-changed PATHS="zshlib/_concat.zsh" DRY_RUN=1
EOF
}

dry_run=0
case "${1:-}" in
  --help|-h) usage; exit 0 ;;
  --dry-run) dry_run=1; shift ;;
esac

if [ $# -eq 0 ]; then
  echo "✗ 対象パスが指定されていません" >&2
  echo >&2
  usage >&2
  exit 1
fi

command -v python3 >/dev/null 2>&1 || { echo "✗ python3 が無い (選び方の道具 scripts/test_scope.py が使う)" >&2; exit 1; }
root=$(CDPATH='' cd "$(dirname "$0")/.." && pwd) || exit 1
cd "$root" || exit 1

plan=$(python3 scripts/test_scope.py --tsv --paths "$@")
rc=$?
[ "$rc" -eq 0 ] || exit "$rc"
tab=$(printf '\t')

# 1 列目が $1 の行の名前を空白で繋ぐ
names() {
  printf '%s\n' "$plan" | awk -F'\t' -v k="$1" '$1 == k { printf "%s%s", sep, $2; sep = " " }'
}

printf '%s\n' "$plan" | while IFS="$tab" read -r kind name why; do
  printf '[test-changed] %-8s %s  ← %s\n' "$kind" "$name" "$why"
done

full=$(names full)
targets=$(names always)
tests=""
modules=""
self=$(names self)
selftests=$(names selftest)
if [ -z "$full" ]; then
  targets="$targets $(names target)"
  tests=$(names test)
  modules=$(names module)
fi

if [ "$dry_run" -eq 1 ]; then
  echo "[test-changed] dry-run: テストは実行していません"
  exit 0
fi

# 1 本目の失敗で止めない: 残りの赤が隠れると、直すたびに次の赤が出る
failed=""
if [ -n "$full" ]; then
  make test-full || failed="$failed test-full"
  if [ -n "$self" ]; then make test-self || failed="$failed test-self"; fi
else
  for t in $targets; do
    make "$t" || failed="$failed $t"
  done
  if [ -n "$tests" ]; then
    make test-dir DIR="$tests" || failed="$failed test-dir"
  fi
  for m in $modules; do
    # lint が落ちても test を回す (CI は 2 つを別の job で回す)
    make -C "src/$m" lint || failed="$failed src/$m:lint"
    make -C "src/$m" test || failed="$failed src/$m:test"
  done
  if [ -n "$selftests" ]; then
    make test-dir DIR="$selftests" || failed="$failed test-dir(selftest)"
  fi
fi
if [ -n "$failed" ]; then
  printf '\n✗ [test-changed] 失敗:%s\n' "$failed" >&2
  exit 1
fi
if [ -n "$self" ] && [ -z "$full" ]; then
  echo "[test-changed] 検査の仕組みを変えている。make test-self も回すこと (ここでは、差のファイルを名指す自己テストだけを回した)"
fi
