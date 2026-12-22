#!/usr/bin/env bash
# src/<module>/ の Go のテストが module の外のファイルを `..` で読むのに、その module の CI (src_<module>.yml) の
# paths が覆っていない形を落とす。
#
# 覆っていないと、外のファイルだけを変えた push でそのテストが CI のどこでも走らない
# (tests.yml は Go のテストを回さず、src_<module>.yml は paths に当たらない)。
#
# 読む形:
#   - 文字列 1 つ: "../../scripts/x.sh"
#   - Join の先頭から並ぶ文字列の引数: filepath.Join("..", "..", "lockman")
#     途中から変数なら、そこまでの dir を読むものとして扱う (glob や書式の字を含む区切りから後ろも同じ)
#   解決した先が repo の中に実在し、module (src/<module>) の外にあるものだけを数える。
#   ファイルは push と pull_request の両方の paths に当たること、dir は `<dir>/**` の形で丸ごと覆われていることを求める。
# 検出しない形 (レビューで見る):
#   - 変数や関数で組んだパス (repo の root を git や go.mod から探して、そこから辿る形を含む)
#   - `..` だけの字面 (".."。不正な名前の入力として並べたテストデータと見分けられない。"../.." は読む)
#   - `..` で始まらない字面 ("x/../../y")・文字列の連結の後ろ側
#   - _test.go 以外 (testdata の下・テストが起こす script) からの参照
#   - workflow の paths の flow の形 (`paths: [a, b]`)
# 例外: CI を起こさないと決めた参照は、同じ行のコメントに `outside-ref: allow <理由>` を書く。
#
# 使い方: scripts/check_go_test_outside_refs.sh [--root <repo>]   (--root はテスト用)
# rc: 0 全部覆われている / 1 覆われていない参照がある・対象が 0 件・python3 が無い / 2 使い方の誤り
set -uo pipefail
unset CDPATH
ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
command -v python3 >/dev/null 2>&1 || { printf '✗ python3 が無い。検査できないので緑にしない\n'; exit 1; }
exec python3 "$ROOT_DIR/scripts/lib/go_test_outside_refs.py" "$@"
