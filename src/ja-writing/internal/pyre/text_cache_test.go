package pyre

import (
	"strconv"
	"strings"
	"sync"
	"testing"
	"unsafe"
)

// heldTexts は、覚えている文字列の数と、それが使っているメモリの下限。
func heldTexts() (texts, bytes int) {
	textCache.mu.Lock()
	defer textCache.mu.Unlock()
	for s, t := range textCache.texts {
		bytes += int(unsafe.Sizeof(s)+unsafe.Sizeof(t)) + len(s) + 4*cap(t.runes) + 8*cap(t.marks)
	}
	return len(textCache.texts), bytes
}

// 覚えておくのに使うメモリは、文字列が長くても短くても上限を超えない (上限より長い 1 本だけは、それだけを覚える)。
// 忘れた後に同じ文字列を渡しても、同じ字の列になる。
func TestNewTextKeepsWithinTheLimit(t *testing.T) {
	for _, c := range []struct {
		name, body   string
		count, every int
	}{
		{"長い行", strings.Repeat("覚える文字列。", 500), 600, 1},
		{"短い語", "", 100_000, 9_973},
	} {
		most, forgot, last := 0, 0, 0
		for i := range c.count {
			s := strconv.Itoa(i%7) + c.body + strconv.Itoa(i)
			if NewText(s).String() != s {
				t.Fatalf("%s: %d 本目の字の列が、元の文字列と違う", c.name, i)
			}
			texts := len(textCache.texts)
			if texts <= last {
				forgot++
			}
			most, last = max(most, texts), texts
			if i%c.every != 0 && texts != 1 {
				continue
			}
			if _, bytes := heldTexts(); bytes > textCacheLimit {
				t.Fatalf("%s: %d 本目で %d バイトを覚えていて、上限 %d を超えた", c.name, i, bytes, textCacheLimit)
			}
		}
		if most < 2 || forgot < 2 || forgot > 12 {
			t.Errorf("%s: 覚えている文字列は最も多いときで %d 本、全部を忘れたのは %d 回", c.name, most, forgot)
		}
	}
	huge := strings.Repeat("長", textCacheLimit/8)
	NewText(huge)
	if texts, _ := heldTexts(); texts != 1 {
		t.Errorf("上限より長い文字列の後に、%d 本を覚えている", texts)
	}
}

// 締め切りを過ぎた hook は、残した goroutine が照合を続けるあいだに本体も照合する。
func TestNewTextFromManyGoroutines(t *testing.T) {
	var wg sync.WaitGroup
	for g := range 4 {
		wg.Go(func() {
			for i := range 2_000 {
				if s := strconv.Itoa((i + g) % 50); NewText(s).String() != s {
					t.Errorf("%q の字の列が、元の文字列と違う", s)
				}
			}
		})
	}
	wg.Wait()
}
