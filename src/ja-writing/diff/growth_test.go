//go:build !race

// race の検出を入れると 6 秒かかり、確保する量を見るテストには検出が要らないので、race なしで回す (norace_tests.sh)。

package diff

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"ja-writing/cmdenv"
)

// 文の数を 2 倍にしたとき、比較が確保する量もおよそ 2 倍で済む。文の組ごとに文字列・字の列・map を作る書き方が戻ると、3 倍から 7 倍になる。
// 所要ではなく確保した量で見る (所要は機械の空き具合で変わる)。確保をしない総当たりの伸びは、ここでは見えない。
// 上限の 2.4 は、文の組ごとに作っていたときの 2.97 倍・3.11 倍・7.29 倍と、作らなくなった後の 1.56〜2.12 倍のあいだに置いた。
func TestAllocationGrowsInProportionToSentences(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	compare := func(before, after string) {
		for name, text := range map[string]string{"before.md": before, "after.md": after} {
			if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		var errOut strings.Builder
		env := cmdenv.Env{Args: []string{"before.md", "after.md"}, Stdout: io.Discard, Stderr: &errOut, Cwd: dir}
		if rc := Main(context.Background(), env); rc != 0 {
			t.Fatalf("rc=%d: %s", rc, errOut.String())
		}
	}
	templates := []string{
		"設定を変えると、次に起動したときから反映されます。", "この機能は一つの画面で三十件まで表示できる。", "利用者が保存しなかった場合は、前の値に戻ります。",
		"処理が終わるまで約 5 分かかることがある。", "担当者は内容を確認し、必要なら修正してください。", "通信が切れたときは、もう一度試すとよい。",
		"ただし、古い端末では動かないかもしれない。", "集計の結果は 12 月 3 日の表に載せた。",
	}
	// 段落ごとに違う 2 字の語を入れる。pyre が覚えている文字列に当たらないように、呼び出しごとに from を変える
	paragraphs := func(from, n int, ending string) []string {
		out := make([]string, n)
		for i := range out {
			k := from + i
			out[i] = templates[k%len(templates)] + string([]rune{rune(0x4E00 + k%3000), rune(0x4E00 + (k*7+k/3000)%3000)}) + ending
		}
		return out
	}
	for _, c := range []struct {
		name string
		run  func(from, n int)
	}{
		{"段落の順を逆にする", func(from, n int) {
			list := paragraphs(from, n, "を使う。")
			before := strings.Join(list, "\n\n")
			slices.Reverse(list)
			compare(before, strings.Join(list, "\n\n"))
		}},
		{"全部の文が 1 行にある", func(from, n int) {
			line := strings.Join(paragraphs(from, n, "を使う。"), "")
			compare(line, strings.NewReplacer("ます。", "る。", "できる", "できます", "三十", "四十", "ください", "もらう").Replace(line))
		}},
		{"文末の種類を比べる", func(from, n int) {
			units := func(ending string) []EndingUnit {
				return EndingUnits(strings.Join(paragraphs(from, n, ending), "\n\n"), false)
			}
			endingChangesFromUnits(units("を使う。"), units("を使います。"))
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			next := 0
			allocated := func(n int) float64 {
				var before, after runtime.MemStats
				runtime.ReadMemStats(&before)
				c.run(next, n)
				runtime.ReadMemStats(&after)
				next += n
				return float64(after.TotalAlloc - before.TotalAlloc)
			}
			const n = 400
			allocated(n) // 正規表現の組み立てのように、初めの 1 回だけの確保を除く
			small, large := allocated(n), allocated(2*n)
			t.Logf("%d 文で %.1f MB、%d 文で %.1f MB (%.2f 倍)", n, small/1e6, 2*n, large/1e6, large/small)
			if large > 2.4*small {
				t.Errorf("文の数を %d から %d にすると、確保した量が %.2f 倍になった", n, 2*n, large/small)
			}
		})
	}
}
