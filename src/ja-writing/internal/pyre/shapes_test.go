package pyre

import (
	"testing"
	"unicode/utf16"
)

// regexp2 の誤りで本家と違う答えを返しうる形 (README の「揃わない範囲」)。パターンの文字列ではなく、pyre の構文木で数える
// (`a*+` と `(?>a)`、`\ud83d` と `[\ud83d]` のどの書き方でも拾う)。
// 記録の本家のパターンにこの形が入ったら、ずれが起きる形かを調べ直す。
func unreliableShapes(pattern string, flags int) ([]string, error) {
	res, err := parsePattern([]rune(pattern), flags)
	if err != nil {
		return nil, err
	}
	var found []string
	visit(res.body, func(n *node) {
		switch n.op {
		case opAtomic:
			found = append(found, "atomic")
		case opRepeat:
			if n.rkind == repeatPossessive {
				found = append(found, "possessive")
			}
		case opLiteral, opNotLiteral:
			if utf16.IsSurrogate(n.r) {
				found = append(found, "surrogate")
			}
		case opIn:
			for _, it := range n.items {
				if it.kind != itemCategory && (utf16.IsSurrogate(it.lo) || utf16.IsSurrogate(it.hi)) {
					found = append(found, "surrogate")
				}
			}
		case opAny, opAt, opSubpattern, opBranch, opAssert, opAssertNot, opFailure, opGroupRef, opGroupRefExists:
		}
	})
	return found, nil
}

func TestUnreliableShapesFindsEachWritingOfTheShape(t *testing.T) {
	for _, tc := range []struct{ pattern, want string }{
		{`(?:a?+)?a`, "possessive"},
		{`a*+`, "possessive"},
		{`a{1,2}+b`, "possessive"},
		{`(?>a?)?a`, "atomic"},
		{`x(?:(?>ab))`, "atomic"},
		{`あ\ud83d`, "surrogate"},
		{`[^\ud83d]`, "surrogate"},
		{`[\ud7ff-\ud800]`, "surrogate"},
		{`[\udfff-\ue000]`, "surrogate"},
	} {
		got, err := unreliableShapes(tc.pattern, 0)
		if err != nil || len(got) == 0 || got[0] != tc.want {
			t.Errorf("%q: %v %v、期待 %s", tc.pattern, got, err, tc.want)
		}
	}
	for _, pattern := range []string{`(?:a?)?a`, `a*?b`, `(?:ab)+`, `[a-z]\w`, `(?=a)b`, `[^a]`, `[\u4e00-\ufaff]`} {
		if got, err := unreliableShapes(pattern, 0); err != nil || len(got) != 0 {
			t.Errorf("%q を誤って数えた: %v %v", pattern, got, err)
		}
	}
}
