# shellcheck shell=bash
# tests/selftest/lib/inner_make.sh — 自己テストが、本物の Makefile を内側の make として起こすときの手順 (bash 用)。
# 呼ぶ前に ROOT_DIR (repo の root) を用意しておく。
#
#   . "$ROOT_DIR/tests/selftest/lib/inner_make.sh"
#   tt_runner_repo "$R" tests/bin || exit 1            # 本物の Makefile と道具を指す、使い捨ての repo を作る
#   tt_runner_make "$R" test-dir DIR=tests/bin         # その repo の中で make を起こす
#   tt_inner_make_env make -C "$ROOT_DIR" test-dir …   # make を自分で組むときは、これを前に置く
#
# 落とす変数の一覧をテストごとに書かない。runner が集計先を増やしたときに写しの 1 つが古いまま残ると、
# わざと落とした偽のテストが、外側の runner の合計と本物の記録 (scripts/test_fail_ledger.sh) に載る。
# runner が起こすテストには、runner が同じ変数を空で渡している (Makefile の TEST_CHILD_ENV)。
# ここで落とすのは、runner を通さずにテストを起こしたときのため。

tt_inner_make_env() { # <コマンド>... : 外の make のフラグと、runner の集計先・記録先を持ち込まずに起こす
  # 記録先は unset にしない。未設定だと、runner は決まった置き場 (~/.cache の下) に書く。空なら書かない
  env -u MAKEFLAGS -u MFLAGS -u MAKELEVEL TEST_FAIL_LEDGER= TEST_FAILS_SUMMARY= TEST_SKIPS_SUMMARY= "$@"
}

tt_runner_repo() { # <dir> [<テストの dir>...] : 本物の Makefile と道具を指す、使い捨ての repo を <dir> に作る
  local d="$1" x
  shift
  mkdir -p "$d" || return 1
  for x in "$@"; do mkdir -p "$d/$x" || return 1; done
  # Makefile は自分の隣の make/ を include し、recipe は scripts/ と bin/ の道具を cwd からの相対パスで呼ぶ。
  # 道具の置き場 (scripts・bin・devtool) は、回す腕で選ばずに全部つなぐ
  for x in Makefile make scripts bin devtool; do
    [ -e "$ROOT_DIR/$x" ] || { echo "✗ tt_runner_repo: $ROOT_DIR/$x が無い" >&2; return 1; }
    ln -s "$ROOT_DIR/$x" "$d/$x" || return 1
  done
}

tt_runner_make() { # <dir> <make の引数>... : tt_runner_repo の repo の中で make を起こす
  local d="$1"
  shift
  (cd "$d" && tt_inner_make_env make "$@")
}
