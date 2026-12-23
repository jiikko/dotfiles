package pyre

import (
	"strconv"
	"strings"
	"testing"
)

// 覚えている文字列の合計は上限を超えない (上限より長い 1 本だけは、それだけを覚える)。忘れた後に同じ文字列を渡しても、同じ字の列になる。
func TestNewTextKeepsWithinTheLimit(t *testing.T) {
	held := func() (texts, bytes int) {
		textCache.mu.Lock()
		defer textCache.mu.Unlock()
		for s := range textCache.texts {
			bytes += len(s)
		}
		return len(textCache.texts), bytes
	}
	line := strings.Repeat("覚える文字列。", 500)
	most, alone := 0, 0
	for i := range 3 * textCacheLimit / len(line) {
		s := strconv.Itoa(i%7) + line + strconv.Itoa(i)
		if NewText(s).String() != s {
			t.Fatalf("%d 本目の字の列が、元の文字列と違う", i)
		}
		texts, bytes := held()
		if bytes > textCacheLimit {
			t.Fatalf("%d 本目で %d バイトを覚えていて、上限 %d を超えた", i, bytes, textCacheLimit)
		}
		most = max(most, texts)
		if texts == 1 {
			alone++ // 初めの 1 本か、全部を忘れた直後
		}
	}
	if most < 2 || alone > 5 {
		t.Fatalf("覚えている文字列は最も多いときで %d 本、1 本だけのときが %d 回 (上限の 3 倍を渡したので、全部を忘れるのは 3 回ほど)", most, alone)
	}
	huge := strings.Repeat("長", textCacheLimit)
	NewText(huge)
	if texts, bytes := held(); texts != 1 || bytes != len(huge) {
		t.Errorf("上限より長い文字列の後に、%d 本・%d バイトを覚えている", texts, bytes)
	}
}
