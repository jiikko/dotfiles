package diff

import (
	"fmt"
	"testing"

	"ja-writing/internal/pyre"
)

func TestDynamicPatternsStayBoundedAndCorrect(t *testing.T) {
	for i := range dynamicPatternLimit*2 + 1 {
		word := fmt.Sprintf("語%d番", i)
		if got := len(finditerDynamic(pyre.Escape(word), pyre.NewText("前の"+word+"と"+word))); got != 2 {
			t.Fatalf("%s の一致が %d 件 (期待 2 件)", word, got)
		}
		if n := len(dynamicPatterns.m); n > dynamicPatternLimit {
			t.Fatalf("%d 種類を引いた後、%d 件を覚えている (上限 %d)", i+1, n, dynamicPatternLimit)
		}
	}
	first := dynamicPattern("同じ")
	if again := dynamicPattern("同じ"); again != first {
		t.Error("同じ文字列を続けて引いたのに、組み直した")
	}
}
