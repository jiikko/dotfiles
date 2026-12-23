package pyre

import (
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// forgetTexts は覚えている文字列を全部忘れ、それで空いたヒープの量を返す。
func forgetTexts() int {
	heap := func() int {
		var m runtime.MemStats
		runtime.GC()
		runtime.GC() // sync.Pool の中身は、2 回目で捨てられる
		runtime.ReadMemStats(&m)
		return int(m.HeapAlloc)
	}
	before := heap()
	textCache.mu.Lock()
	textCache.texts, textCache.bytes = nil, 0
	textCache.mu.Unlock()
	return before - heap()
}

// 上限まで覚えたときに本当に使っているヒープは、文字列の長さや字の種類によらず、上限と同じくらいになる。
// 多すぎるとメモリを使い、少なすぎると同じ文字列を何度も作り直す。
func TestNewTextKeepsAboutTheLimit(t *testing.T) {
	for _, c := range []struct{ name, body string }{
		{"長い日本語", strings.Repeat("覚える文字列。", 600)},
		{"長い英字", strings.Repeat("remember", 600)},
		{"短い語", ""},
	} {
		forgetTexts()
		texts := 0
		for ; texts < 1_000_000 && textCache.bytes < textCacheLimit*98/100; texts++ {
			if s := strconv.Itoa(texts) + c.body; NewText(s).String() != s {
				t.Fatalf("%s: %d 本目の字の列が、元の文字列と違う", c.name, texts)
			}
		}
		if remembered := len(textCache.texts); remembered != texts {
			t.Errorf("%s: 上限の前に忘れた (%d 本を渡して、覚えているのは %d 本)", c.name, texts, remembered)
		}
		if held := forgetTexts(); held < textCacheLimit*3/4 || held > textCacheLimit*5/4 {
			t.Errorf("%s: %d 本を覚えるのに %d バイトを使った (上限 %d)", c.name, texts, held, textCacheLimit)
		}
	}
}

// 上限を超えたら全部忘れ、上限より長い 1 本だけは、それだけを覚える。忘れた後は、また上限まで覚える。
func TestNewTextForgetsOverTheLimit(t *testing.T) {
	forgetTexts()
	NewText("短い")
	huge := strings.Repeat("長", textCacheLimit/8)
	NewText(huge)
	if _, ok := textCache.texts[huge]; !ok || len(textCache.texts) != 1 {
		t.Errorf("上限より長い文字列の後に覚えているのが %d 本で、その文字列を覚えているのは %v", len(textCache.texts), ok)
	}
	if got := NewText("短い").String(); got != "短い" {
		t.Errorf("忘れた後の字の列が %q", got)
	}
	if NewText("次"); len(textCache.texts) != 2 {
		t.Errorf("忘れた後に 2 本を渡して、覚えているのが %d 本", len(textCache.texts))
	}
	forgetTexts()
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
