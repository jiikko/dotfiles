package pyre

import (
	"testing"
	"unicode/utf16"
)

// writesLoneSurrogate は、単独のサロゲートを字として書いたパターンか。regexp2 の誤りで本家と違う答えを返しうる (README の「揃わない範囲」)。
// パターンの文字列ではなく、pyre の構文木で見る (`[\ud83d]` は `\ud83d` と同じ 1 字で、`[^\ud83d]` は集合)。
// 記録の本家のパターンにこの形が入ったら、ずれが起きる形かを調べ直す。
func writesLoneSurrogate(pattern string, flags int) (bool, error) {
	res, err := parsePattern([]rune(pattern), flags)
	if err != nil {
		return false, err
	}
	found := false
	visit(res.body, func(n *node) { found = found || n.op == opLiteral && utf16.IsSurrogate(n.r) })
	return found, nil
}

func TestWritesLoneSurrogateSeesTheParsedLiteral(t *testing.T) {
	for pattern, want := range map[string]bool{
		`あ\ud83d`: true, `[\ud83d]`: true, `(?:a|\udfff{2})b`: true,
		`[^\ud83d]`: false, `[\ud83d\ude00]`: false, `[\ud7ff-\ud800]`: false, `\ud7ff\ue000`: false, `[^\ue000-\uffff]`: false,
	} {
		if got, err := writesLoneSurrogate(pattern, 0); err != nil || got != want {
			t.Errorf("%q: %v %v、期待 %v", pattern, got, err, want)
		}
	}
}
