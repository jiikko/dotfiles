package diff

import (
	"strings"

	"ja-writing/internal/pyre"
)

// haystack は、語や文を 1 つずつ探す文書の全文。
// 消えた語や文は最後まで読まないと無いと分からないので、strings.Contains だけで探すと、消えた数 × 文書の長さの時間がかかる。
type haystack struct {
	text  string
	index pyre.Text
}

func newHaystack(text string) haystack { return haystack{text, pyre.NewText(text)} }

// contains は strings.Contains と同じ答え。
func (h haystack) contains(s string) bool {
	return h.index.MayContain(s) && strings.Contains(h.text, s)
}
