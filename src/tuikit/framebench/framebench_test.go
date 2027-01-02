package framebench

import (
	"bytes"
	"slices"
	"strings"
	"testing"
)

// 色を捨てずに端末へ出す (NoTTY のまま測ると SGR が全部消え、差分と出るバイトが本物より軽く出る)。
func TestFrameKeepsColors(t *testing.T) {
	var out bytes.Buffer
	r := newRenderer(20, 3, &out)
	r.Frame("\x1b[38;2;255;0;0mred\x1b[m plain", nil)
	if !strings.Contains(out.String(), "red") {
		t.Fatalf("前提: 描いた文字が出ていない: %q", out.String())
	}
	if !strings.Contains(out.String(), "38;2;255;0;0") {
		t.Fatalf("色が捨てられた (TrueColor で出していない): %q", out.String())
	}
	if r.Written() != int64(out.Len()) {
		t.Fatalf("Written が出たバイトと合わない: %d / %d", r.Written(), out.Len())
	}
}

// 前のコマと content も属性も同じなら描かない (bubbletea の viewEquals)。属性 (カーソルの位置) だけ変わったコマは描く。
func TestFrameSkipsOnlyIdenticalFrames(t *testing.T) {
	r := NewRenderer(20, 3)
	type cursor struct{ X, Y int }
	if !r.Frame("a", &cursor{1, 0}) {
		t.Fatal("1 コマ目を描かなかった")
	}
	n := r.Written()
	if r.Frame("a", &cursor{1, 0}) || r.Written() != n {
		t.Fatal("同じコマを描き直した")
	}
	if !r.Frame("a", &cursor{2, 0}) {
		t.Fatal("カーソルだけ動いたコマを描かなかった (bubbletea は描く)")
	}
	if !r.Frame("b", &cursor{2, 0}) || r.Written() == n {
		t.Fatal("中身の変わったコマが端末へ出ていない")
	}
}

// touchedRows は、レンダラが差分を取る行 (印の付いた行) の番号。
func touchedRows(r *Renderer) []int {
	ys := []int{}
	for y, ld := range r.buf.Touched {
		if ld != nil && (ld.FirstCell != -1 || ld.LastCell != -1) {
			ys = append(ys, y)
		}
	}
	return ys
}

func frames(r *Renderer, contents ...string) {
	for _, c := range contents {
		r.Frame(c, nil)
	}
}

var allFour = []int{0, 1, 2, 3}

// 行数が同じで、どの行も隣の行に影響しないコマが続いたら、変わった行だけに印を付けて描く。
// 最初のコマの次のコマは、まだ全体を描く (最初のコマは確かめずに描いている)。
func TestDrawTouchesOnlyChangedRowsOnceTwoFramesAreChecked(t *testing.T) {
	var out bytes.Buffer
	r := newRenderer(20, 4, &out)
	frames(r, "a\nb\nc\nd")
	if got := touchedRows(r); len(got) != 0 {
		t.Fatalf("前提: 描いた後に印が残っている: %v", got)
	}
	r.draw("a\nB\nc\nd")
	if got := touchedRows(r); !slices.Equal(got, allFour) {
		t.Fatalf("最初のコマの次のコマで印が付いた行 = %v、want 全部の行", got)
	}
	r.present()
	out.Reset()
	r.draw("a\nB\nC\nd")
	if got := touchedRows(r); !slices.Equal(got, []int{2}) {
		t.Fatalf("1 行だけ変わったコマで印が付いた行 = %v、want [2]", got)
	}
	r.present()
	if !strings.Contains(out.String(), "C") {
		t.Fatalf("変わった行が端末へ出ていない: %q", out.String())
	}
}

// 9 割を超える行が変わったコマ (スクロール) は全体を描き、その次のコマも全体を描く。
func TestDrawRedrawsWholeFrameAfterMostRowsChanged(t *testing.T) {
	r := NewRenderer(20, 4)
	frames(r, "a\nb\nc\nd", "a\nB\nc\nd", "a\nB\nC\nd", "w\nx\ny\nz")
	r.draw("w\nX\ny\nz")
	if got := touchedRows(r); !slices.Equal(got, allFour) {
		t.Fatalf("全部の行が変わったコマの次のコマで印が付いた行 = %v、want 全部の行", got)
	}
}

// 色を閉じずに次の行へ続く行がある間は、毎コマ全体を描く。その行が閉じた形に変わったら、変わった行だけを描く形に戻る。
func TestDrawRedrawsWholeFrameWhileARowLeavesItsStyleOpen(t *testing.T) {
	const open = "\x1b[31mred"
	r := NewRenderer(20, 4)
	frames(r, "a\n"+open+"\nc\nd", "a\n"+open+"\nC\nd")
	r.draw("a\n" + open + "\nc2\nd")
	if got := touchedRows(r); !slices.Equal(got, allFour) {
		t.Fatalf("色を閉じない行があるコマで印が付いた行 = %v、want 全部の行", got)
	}
	r.present()
	frames(r, "a\nred\nc2\nd")
	r.draw("a\nred\nc3\nd")
	if got := touchedRows(r); !slices.Equal(got, []int{2}) {
		t.Fatalf("色を閉じた後のコマで印が付いた行 = %v、want [2]", got)
	}
}

// 変わった行だけを描いてきたセルは、最後のコマを全体で描いたセルと同じになる (短くなった行の残り・元に戻った行を含む)。
func TestRowByRowCellsMatchAWholeRedraw(t *testing.T) {
	steps := []string{
		"abcdef\n日本語の行\nxyz",
		"abcdef\n日本語の行\nxy",
		"abcdef\n日本\nxy",
		"abcdef\n日本語の行\nxy",
		"ab\n日本語の行\nxy",
	}
	r := NewRenderer(12, 3)
	frames(r, steps...)
	if !r.checked {
		t.Fatal("前提: 変わった行だけを描く形になっていない")
	}
	whole := NewRenderer(12, 3)
	frames(whole, steps[len(steps)-1])
	if got, want := r.buf.Render(), whole.buf.Render(); got != want {
		t.Fatalf("セルが全体を描いたときと違う:\n got %q\nwant %q", got, want)
	}
}
