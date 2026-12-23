package entry

import (
	"context"
	"runtime"
	"runtime/debug"
	"runtime/metrics"
	"testing"

	"github.com/jiikko/dotfiles/src/testwait"

	"ja-writing/cmdenv"
)

// readGC は GOGC と、次の GC が走るヒープの大きさ。
func readGC() (percent, goal uint64) {
	samples := []metrics.Sample{{Name: "/gc/gogc:percent"}, {Name: "/gc/heap/goal:bytes"}}
	metrics.Read(samples)
	return samples[0].Value.Uint64(), samples[1].Value.Uint64()
}

// 起動してから最初の GC はヒープが 32MB になるまで走らず、1 回走ったら元の GOGC に戻る。
func TestRunDefersOnlyTheFirstGC(t *testing.T) {
	normal := debug.SetGCPercent(100)
	t.Cleanup(func() { debug.SetGCPercent(normal) })
	t.Setenv("GOGC", "")

	var goal uint64
	Run([]string{"lint"}, func(context.Context, cmdenv.Env) int {
		_, goal = readGC()
		return 0
	})
	if goal < 32<<20 {
		t.Errorf("最初の GC が、ヒープが %d バイトになったときに走る", goal)
	}

	runtime.GC()
	testwait.Until(t, "1 回目の GC の後に GOGC が元に戻る", func() bool {
		percent, _ := readGC()
		return percent == 100
	})
}

// GOGC を渡して起動したら、その値のまま走る。
func TestRunKeepsGOGCFromTheEnvironment(t *testing.T) {
	normal := debug.SetGCPercent(50)
	t.Cleanup(func() { debug.SetGCPercent(normal) })
	t.Setenv("GOGC", "50")

	var percent uint64
	Run([]string{"lint"}, func(context.Context, cmdenv.Env) int {
		percent, _ = readGC()
		return 0
	})
	if percent != 50 {
		t.Errorf("GOGC=50 で起動したのに %d で走る", percent)
	}
}
