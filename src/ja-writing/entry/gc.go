package entry

import (
	"os"
	"runtime"
	"runtime/debug"
)

// firstGCPercent は、最初の GC までの GOGC。最初の GC が走るヒープの大きさ (4MB × GOGC / 100) が 32MB になる。
// 実際の文書 69 組の確保量は lint が最大 20MB・diff は中央値 18MB で、32MB までなら lint は全部、diff は 8 割が GC なしで終わる。
const firstGCPercent = 800

// deferFirstGC は、最初の GC をヒープが 32MB になるまで遅らせ、1 回走ったら元の GOGC に戻す。
// そのあいだは捨てた値もメモリに残る (実際の文書の diff の常駐メモリは、中央値で 21MB が 26MB、最大で 32MB が 44MB)。
// 上げたままにすると、大きい文書で常駐メモリが膨らむ (256KB どうしの diff は GOGC=400 で 92MB が 137MB)。
// GOGC を渡して起動したときは、その値のまま走る (メモリや所要を調べるとき用)。
func deferFirstGC() {
	if os.Getenv("GOGC") != "" {
		return
	}
	normal := debug.SetGCPercent(firstGCPercent)
	// 何も指していない値の後始末は、最初の GC の直後に走る。
	runtime.AddCleanup(new([2]*byte), func(percent int) { debug.SetGCPercent(percent) }, normal)
}
