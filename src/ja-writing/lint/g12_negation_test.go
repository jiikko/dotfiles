package lint

import (
	"testing"

	"ja-writing/internal/pyre"
)

// 本家の _has_negative_parallelism は、NEGATIVE_PARALLELISM_PATTERN の search と同じ答えになる検索として書かれている。
// 「ではなく」の前後に来うる断片を 5 つまで並べた全部の文字列で、その正規表現と突き合わせる。
func TestNegativeParallelismMatchesTheUpstreamPattern(t *testing.T) {
	pattern := pyre.NewLazy(`([^。、]+)ではなく、?([^。、]+)`, 0)
	pieces := []string{"あ", "。", "、", "，", "！", " ", "ではなく", "では"}
	texts, hits := 0, 0
	var walk func(prefix string, left int)
	walk = func(prefix string, left int) {
		texts++
		want := pattern.MustSearch(prefix)
		if want {
			hits++
		}
		if got := hasNegativeParallelism(prefix); got != want {
			t.Errorf("hasNegativeParallelism(%q) = %v、正規表現では %v", prefix, got, want)
		}
		if left == 0 {
			return
		}
		for _, p := range pieces {
			walk(prefix+p, left-1)
		}
	}
	walk("", 5)
	if hits == 0 || hits == texts {
		t.Fatalf("%d 本のうち当たるのが %d 本で、当たる形と当たらない形の両方を試していない", texts, hits)
	}
}
