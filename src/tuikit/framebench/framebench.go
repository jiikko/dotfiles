// Package framebench は、描いた画面の文字列を bubbletea v2 のレンダラと同じ手順でセルへ書き直し、端末への差分まで通す
// 計測の道具。View の文字列を作るだけのベンチは、この分 (bubbletea v2.4.2 の glogx の j/k で View の約 2 倍) を測らない。
//
// 再現しているのは bubbletea v2.4.2 の cursedRenderer.flushLocked の alt screen の経路: 前のコマと同じなら何もしない (viewEquals) →
// 行に分けて描き方を決め、セルへ描く (draw) → TerminalRenderer.Render → Flush。
// 再現していないもの: カーソルの移動・表示の切り替え・同期出力の囲み・タイトル等の端末モード (どれも数十バイトで、コマの重さに関わらない)、
// 画像 (kitty・sixel)、画面の大きさの変化。
// bubbletea を上げたら、この手順が flushLocked と食い違っていないかを読み直す
// (毎コマ全体を消して描き直す v2.0.8 の手順のまま v2.4.2 を測ると、glogx の j/k の 1 コマが約 4 倍重く出た)。
//
// 🚨 色のプロファイルは TrueColor に固定する。uv.NewTerminalRenderer は書き込み先 (tty でない) と env から NoTTY を選び、
// 色を全部捨てる (差分と出るバイトが本物より軽く出る)。
// 🚨 ultraviolet のバージョンは、この package を取り込んだ側 (消費者) の go.mod で決まる。tuikit と消費者のバージョンは
// tests/scripts/test_tuikit_consumers_aligned.sh が揃える (ずれると tuikit 単体のテストが消費者と別のバージョンを測る)。
package framebench

import (
	"fmt"
	"io"
	"strings"

	"github.com/charmbracelet/colorprofile"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
)

// Renderer は固定の大きさの alt screen を描くレンダラ。
type Renderer struct {
	out       *countWriter
	scr       *uv.TerminalRenderer
	buf       uv.ScreenBuffer
	started   bool
	last      string
	lastAttrs string
	rows      []string // 前のコマの行
	checked   bool     // 前のコマの行が全部、隣の行に影響せずに描けると確かめてあるか
	failed    int      // 前のコマでその確かめに落ちた行 (無ければ -1)
}

// NewRenderer は width × height の画面を描くレンダラを作る。
func NewRenderer(width, height int) *Renderer { return newRenderer(width, height, io.Discard) }

func newRenderer(width, height int, sink io.Writer) *Renderer {
	r := &Renderer{out: &countWriter{w: sink}, buf: uv.NewScreenBuffer(width, height), failed: -1}
	r.scr = uv.NewTerminalRenderer(r.out, []string{"TERM=xterm-256color"})
	r.scr.SetColorProfile(colorprofile.TrueColor)
	r.scr.SetTabStops(-1)      // bubbletea の reset の既定 (hard tab の最適化は使わない)
	r.scr.SetScrollOptim(true) // bubbletea の reset (Windows 以外)
	// alt screen に入ったときの設定 (bubbletea の enterAltScreen)
	r.scr.SetFullscreen(true)
	r.scr.SetRelativeCursor(false)
	r.scr.Erase()
	return r
}

// Frame は 1 コマを描く。attrs は content 以外に bubbletea が前のコマと比べる属性 (tea.View.Cursor など) で、%+v の文字列で比べる。
// content と attrs が前のコマと同じなら何もせず false を返す (bubbletea も描かない)。
func (r *Renderer) Frame(content string, attrs any) bool {
	a := fmt.Sprintf("%+v", attrs)
	if r.started && content == r.last && a == r.lastAttrs {
		return false
	}
	r.started, r.last, r.lastAttrs = true, content, a
	r.draw(content)
	r.present()
	return true
}

func (r *Renderer) present() {
	r.scr.Render(r.buf.RenderBuffer)
	_ = r.scr.Flush() // 書き込み先は countWriter で失敗しない
}

// draw は content をセルへ描き、レンダラが差分を取る行に印を付ける (分かれ方は bubbletea の flushLocked と同じ)。
func (r *Renderer) draw(content string) {
	rows := strings.Split(content, "\n")
	checked, failed := r.checkRows(rows)
	cells := &untrackedCells{Buffer: r.buf.Buffer, method: r.buf.Method}
	// 前のコマ (r.checked) も確かめ済みのときだけ、変わった行だけを描く。確かめずに全体を描いたコマは、色などを次の行へ持ち越していることがあり、
	// 1 行だけ描き直してもそれは消えない
	if checked && r.checked && len(rows) == len(r.rows) && len(rows) <= r.buf.Height() {
		w := r.buf.Width()
		for y, row := range rows {
			if row != r.rows[y] {
				r.buf.TouchLine(0, y, w)
				uv.NewStyledString(row).Draw(cells, uv.Rect(0, y, w, 1))
			}
		}
	} else {
		r.buf.Clear()
		uv.NewStyledString(content).Draw(cells, r.buf.Bounds())
	}
	r.rows, r.checked, r.failed = rows, checked, failed
}

// checkRows は、rows のどの行も隣の行に影響せずに 1 行ずつ描けると確かめられたか (checked) と、確かめに落ちた行 (無ければ -1) を返す。
// 前のコマが確かめ済みなら、変わった行だけを確かめる。
func (r *Renderer) checkRows(rows []string) (checked bool, failed int) {
	if changedRows(rows, r.rows)*10 > len(rows)*9 {
		// 9 割を超えて変わるコマ (スクロールなど) は、確かめずに全体を描く (確かめる費用が、描かずに済む行の分を上回る)
		return false, -1
	}
	// ここから先は len(rows) == len(r.rows)。行数が違えば changedRows が全部の行を数え、上の if に入る (下の r.rows の添字はこれに頼る)
	if f := r.failed; f >= 0 && rows[f] == r.rows[f] {
		return false, f
	}
	for y, row := range rows {
		if (!r.checked || row != r.rows[y]) && !uv.IndependentLine(r.buf.Method, row, y == len(rows)-1) {
			return false, y
		}
	}
	return true, -1
}

func changedRows(rows, was []string) int {
	if len(rows) != len(was) {
		return len(rows)
	}
	n := 0
	for y := range rows {
		if rows[y] != was[y] {
			n++
		}
	}
	return n
}

// untrackedCells は、印を付けずにセルへ描くための画面。r.buf へ直接描かない: RenderBuffer の SetCell はセルごとに前の中身と比べて印を付け、
// bubbletea はその比較をしない (描く行には先に行ごと印を付ける) ので、直接描くと本物より重く出る。
type untrackedCells struct {
	*uv.Buffer
	method ansi.Method
}

func (c *untrackedCells) WidthMethod() uv.WidthMethod { return c.method }

// Written は端末へ出たバイトの累計。
func (r *Renderer) Written() int64 { return r.out.n }

type countWriter struct {
	w io.Writer
	n int64
}

func (c *countWriter) Write(p []byte) (int, error) {
	c.n += int64(len(p))
	return c.w.Write(p)
}
