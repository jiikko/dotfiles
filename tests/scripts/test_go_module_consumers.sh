#!/usr/bin/env bash
# scripts/go_module_consumers.sh が、import の書き方と go.mod の持ち方ごとに利用者を分けて出すことを固定する。
set -uo pipefail
unset CDPATH

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)" || exit 1
TOOL="$ROOT_DIR/scripts/go_module_consumers.sh"
WORK="$(mktemp -d "${TMPDIR:-/tmp}/test-go-module-consumers.XXXXXX")" || { echo "✗ 一時 dir を作れない"; exit 1; }
trap 'rm -rf "$WORK"' EXIT
fails=0
ok() { printf '  ✓ %s\n' "$1"; }
ng() { printf '  ✗ %s\n' "$1"; fails=$((fails + 1)); }

# expect_line <名前> <出力> <行>: 出力にその行がそのまま在る
expect_line() {
  if printf '%s\n' "$2" | awk -v w="$3" '$0 == w { f = 1 } END { exit !f }'; then ok "$1"; else ng "$1: [$3] が無い。出力:"; printf '%s\n' "$2" | sed 's/^/      /'; fi
}

R="$WORK/repo"
mk() { mkdir -p "$(dirname "$R/$1")" && cat > "$R/$1"; }
mk src/shared/go.mod <<'EOF'
module example.com/shared
EOF
mk src/shared/sub/sub.go <<'EOF'
package sub
EOF
mk src/shared/self.go <<'EOF'
package shared

import "example.com/shared/sub"

var _ = sub.X
EOF
# 括弧の import・別名つき・サブ package
mk src/a/go.mod <<'EOF'
module a

require example.com/shared v0.0.0

replace example.com/shared => ../shared
EOF
mk src/a/main.go <<'EOF'
package main

import (
	"fmt"
	sh "example.com/shared/sub" // 別名
)
EOF
# テストだけ (単行の import)
mk src/b/go.mod <<'EOF'
module b

replace (
	example.com/shared => ../shared
)
EOF
mk src/b/b.go <<'EOF'
package b
EOF
mk src/b/b_test.go <<'EOF'
package b

import "example.com/shared"
EOF
# go.mod にだけ持つ (推移的な依存のための replace)
mk src/c/go.mod <<'EOF'
module c

require example.com/shared v0.0.0 // indirect

replace example.com/shared => ../shared
EOF
mk src/c/c.go <<'EOF'
package c
EOF
# replace せず require だけで持ち、本番コードで import する
mk src/d/go.mod <<'EOF'
module d

require (
	example.com/shared v0.0.0-20261201000000-abcdef012345
)
EOF
mk src/d/d.go <<'EOF'
package d

import _ "example.com/shared"
EOF
# 数えないもの: 関数より後の文字列・testdata・入れ子の module・名前の前方だけが一致する別の package
mk src/e/go.mod <<'EOF'
module e
EOF
mk src/e/e.go <<'EOF'
package e

import "example.com/sharedx"

func f() string {
	return `
import "example.com/shared"
`
}
EOF
mk src/e/testdata/t.go <<'EOF'
package t

import "example.com/shared"
EOF
mk src/e/third_party/z/go.mod <<'EOF'
module z
EOF
mk src/e/third_party/z/z.go <<'EOF'
package z

import "example.com/shared"
EOF

# コメントの形: import の括弧の中のコメント行・package より前の func を含むコメント・cgo の前文 (const を含む)
mk src/f/go.mod <<'EOF'
module f
EOF
mk src/f/f.go <<'EOF'
/*
func doc() は package の前の説明
*/
package f

import (
	// ) この行で括弧を閉じたと読まない
	"example.com/shared"
)
EOF
mk src/h/go.mod <<'EOF'
module h
EOF
mk src/h/cgo.go <<'EOF'
package f

/*
const int x = 1;
*/
import "C"
import "example.com/shared/sub"
EOF
mk src/e/usez.go <<'EOF'
package e

import "z"
EOF
# コメントアウトした import・空白を含むファイル名
mk src/k/go.mod <<'EOF'
module k
EOF
mk "src/k/my file.go" <<'EOF'
package k

import (
	"fmt"
	// "example.com/shared"
	/* "example.com/shared/sub" */
)
EOF
# go が読まない dir: _ と . で始まる dir・vendor
mk src/g/go.mod <<'EOF'
module g
EOF
for d in _skip .hidden vendor/example.com/shared; do
  mk "src/g/$d/x.go" <<'EOF'
package x

import "example.com/shared"
EOF
done

echo "== module の単位"
out=$("$TOOL" --root "$R" shared); rc=$?
if [ "$rc" -eq 0 ]; then ok "rc=0"; else ng "rc=$rc"; fi
expect_line "見出し" "$out" "example.com/shared (src/shared) を使う module"
expect_line "本番 (括弧・別名・サブ package と、require だけの module・コメントの形)・関数の後・testdata・入れ子の module・_ と . と vendor の dir・コメントアウトした import・前方一致を数えない・自分を数えない" "$out" "本番コードで import: a d f h"
expect_line "テストだけ" "$out" "テストだけで import: b"
expect_line "go.mod にだけ持つ" "$out" "go.mod にだけ持つ: c"
expect_line "require だけ" "$out" "replace せず require だけ: d"

echo "== package の単位"
out=$("$TOOL" --root "$R" shared/sub)
expect_line "サブ package を対象にする (cgo の前文の後の import を読む)" "$out" "本番コードで import: a h"
out=$("$TOOL" --root "$R" -p shared/sub)
expect_line "-p は同じ module の package も数える" "$out" "本番コードで import: a h shared"
out=$("$TOOL" --root "$R" -p shared)
expect_line "-p の単位は package の dir" "$out" "テストだけで import: b"

out=$("$TOOL" --root "$R" e/third_party/z)
expect_line "入れ子の module を対象にすると、その module の名前で探す" "$out" "z (src/e/third_party/z) を使う module"
expect_line "入れ子の module は外側の module から使われる" "$out" "本番コードで import: e"

echo "== 使い方の誤り"
"$TOOL" --root "$R" nope >/dev/null 2>&1; rc=$?
if [ "$rc" -eq 2 ]; then ok "無い module は rc=2"; else ng "無い module の rc=$rc"; fi
"$TOOL" --root "$R" shared/nope >/dev/null 2>&1; rc=$?
if [ "$rc" -eq 2 ]; then ok "無い package は rc=2"; else ng "無い package の rc=$rc"; fi
help=$("$TOOL" --help); case "$help" in 使い方:*) ok "--help" ;; *) ng "--help が使い方を出さない" ;; esac

echo "== この repo の実物 (既知の利用者)"
out=$("$TOOL" tuikit/hintfit)
case "$out" in *"本番コードで import: "*mac-lan-manager*) ok "hintfit を mac-lan-manager が使う" ;; *) ng "hintfit の利用者に mac-lan-manager が無い: $out" ;; esac
out=$("$TOOL" -p doctor/internal/displaycheck)
case "$out" in *"テストだけで import: "*doctor/health*) ok "displaycheck を doctor/health のテストが使う" ;; *) ng "displaycheck の利用者に doctor/health が無い: $out" ;; esac

[ "$fails" -eq 0 ] || { echo "✗ $fails 件失敗"; exit 1; }
echo "✓ go_module_consumers.sh"
