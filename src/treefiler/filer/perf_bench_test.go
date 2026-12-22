package filer

import (
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// hugeFolderModel は 1 つのフォルダに n 件のファイル (と dotfile 1 件) を置き、そのフォルダを開いてカーソルを中へ入れた Model。
// dotfile を混ぜるのは、隠す設定 (既定) で kids が絞り込みのスライスを作る経路を通すため (実際のフォルダには .DS_Store 等がある)。
func hugeFolderModel(b *testing.B, n int) *Model {
	b.Helper()
	isolateConfig(b)
	dir := b.TempDir()
	big := filepath.Join(dir, "big")
	for _, d := range []string{big, filepath.Join(dir, "alpha"), filepath.Join(dir, "beta")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			b.Fatal(err)
		}
	}
	for i := range n {
		mustWrite(b, filepath.Join(big, fmt.Sprintf("f%06d.txt", i)), "")
	}
	mustWrite(b, filepath.Join(big, ".DS_Store"), "")
	m := newAt(b, dir)
	m.Resize(200, 50)
	cur := m.loadPath(filepath.Join(big, fmt.Sprintf("f%06d.txt", n/2))) // big の真ん中のファイルへ (big を開く)
	if cur == nil {
		b.Fatal("big の中のファイルが読めない")
	}
	for p := cur.parent; p != nil; p = p.parent {
		p.expanded = true
	}
	m.setCur(cur)
	settleBackground(b, m)
	// 開いた直後に全部の子を動かす期間 (spawnHold。virt.go) を過ぎた、止まった画面にする。🚨 期間は動きの時計 (1 回の Advance の進みは
	// 0.05 秒で頭打ち) で測るので、1 秒先へ 1 回だけ進めても抜けない。60fps で 1 秒ぶん進める
	for at, end := m.lastAdv, m.lastAdv.Add(time.Second); at.Before(end); {
		at = at.Add(16 * time.Millisecond)
		m.Advance(at)
	}
	m.snapAll()
	if v := strings.Join(m.draw().plain(), "\n"); !strings.Contains(v, fmt.Sprintf("f%06d.txt", n/2)) {
		b.Fatalf("前提: big の中を描いていない:\n%s", v)
	}
	return m
}

// hugeSizes は巨大なフォルダの件数。2 つ並べるのは、1 フレームの時間が件数に比例しないことを同じ実行の中で比べるため。
var hugeSizes = []int{5000, 50000}

// eachHugeSize は件数ごとの sub-benchmark を回す。
func eachHugeSize(b *testing.B, run func(b *testing.B, m *Model)) {
	for _, n := range hugeSizes {
		b.Run(fmt.Sprintf("n=%d", n), func(b *testing.B) {
			m := hugeFolderModel(b, n)
			b.ReportAllocs()
			b.ResetTimer()
			run(b, m)
		})
	}
}

// BenchmarkViewHugeFolder は止まった画面 1 フレーム (View)。
func BenchmarkViewHugeFolder(b *testing.B) {
	eachHugeSize(b, func(b *testing.B, m *Model) {
		for range b.N {
			_ = m.View()
		}
	})
}

// BenchmarkLayoutHugeFolder は配置の計算 (動きの最中は Advance の step が毎 tick 呼ぶ。View の draw も呼ぶ)。
func BenchmarkLayoutHugeFolder(b *testing.B) {
	eachHugeSize(b, func(b *testing.B, m *Model) {
		for range b.N {
			_ = m.layout()
		}
	})
}

// BenchmarkMoveHugeFolder は巨大なフォルダの中で j を 1 回押し、動きが止まるまで 60fps で進める (キー 1 回ぶんの重さ)。
func BenchmarkMoveHugeFolder(b *testing.B) {
	eachHugeSize(b, func(b *testing.B, m *Model) {
		at := m.lastAdv // 準備の続きから進める (巻き戻すと、開いた直後の期間 spawnHold に戻って全部の子を動かす)
		for range b.N {
			m.HandleKey("j")
			for range 40 {
				at = at.Add(16 * time.Millisecond)
				m.Advance(at)
				_ = m.View()
			}
		}
	})
}

// BenchmarkSearchKeyHugeFolder は巨大なフォルダの中の検索の打鍵 (`99` から backspace + 1 文字 = 空でない検索語での一致の引き直し 2 回。
// 空欄へ戻す打鍵は列を作らないので、比べる前後で同じ数の引き直しになるよう空欄を通らない)。
func BenchmarkSearchKeyHugeFolder(b *testing.B) {
	eachHugeSize(b, func(b *testing.B, m *Model) {
		m.HandleKey("t")
		m.HandleKey("9")
		m.HandleKey("9")
		for range b.N {
			m.HandleKey("backspace")
			m.HandleKey("9")
		}
	})
}

// BenchmarkSearchStepHugeFolder は検索中の tab (次の一致へ)。
func BenchmarkSearchStepHugeFolder(b *testing.B) {
	eachHugeSize(b, func(b *testing.B, m *Model) {
		m.HandleKey("t")
		m.HandleKey("9")
		for range b.N {
			m.HandleKey("tab")
		}
	})
}

// BenchmarkReadHugeFolder はフォルダを読む 1 回 (木の load とライブ更新の readSig)。ファイル 9 割・フォルダ 1 割。
func BenchmarkReadHugeFolder(b *testing.B) {
	for _, n := range hugeSizes {
		dir := b.TempDir()
		for i := range n {
			p := filepath.Join(dir, fmt.Sprintf("e%06d", i))
			var err error
			if i%10 == 0 {
				err = os.Mkdir(p, 0o755)
			} else {
				err = os.WriteFile(p, nil, 0o644)
			}
			if err != nil {
				b.Fatal(err)
			}
		}
		b.Run(fmt.Sprintf("load/n=%d", n), func(b *testing.B) {
			b.ReportAllocs()
			for range b.N {
				nd := &node{abs: dir, dir: true}
				nd.load()
				if len(nd.kids) != n {
					b.Fatalf("読めた %d 件", len(nd.kids))
				}
			}
		})
		b.Run(fmt.Sprintf("readSig/n=%d", n), func(b *testing.B) {
			b.ReportAllocs()
			for range b.N {
				if len(readSig(dir)) != n {
					b.Fatal("件数が違う")
				}
			}
		})
	}
}

// BenchmarkViewScreenSizes は止まった画面 1 フレーム (View) を画面の大きさごとに測る (木は小さい。描画は画面のセル数に比例する)。
func BenchmarkViewScreenSizes(b *testing.B) {
	for _, sz := range [][2]int{{80, 24}, {200, 50}, {300, 80}} {
		b.Run(fmt.Sprintf("%dx%d", sz[0], sz[1]), func(b *testing.B) {
			m := hugeFolderModel(b, 20)
			m.Resize(sz[0], sz[1])
			for at, end := m.lastAdv, m.lastAdv.Add(time.Second); at.Before(end); {
				at = at.Add(16 * time.Millisecond)
				m.Advance(at)
			}
			b.ReportAllocs()
			b.ResetTimer()
			for range b.N {
				_ = m.View()
			}
		})
	}
}

// BenchmarkLiveUpdateAllChangedHugeFolder は、開いた巨大なフォルダの全部の項目が 1 周で変わったライブ更新の取り込み 1 回。
func BenchmarkLiveUpdateAllChangedHugeFolder(b *testing.B) {
	eachHugeSize(b, func(b *testing.B, m *Model) {
		big := m.cur.parent
		names := make([]string, 0, len(big.kids))
		for _, k := range big.kids {
			names = append(names, k.raw)
		}
		for range b.N {
			m.applyChange(dirChange{dir: big.abs, changed: names})
		}
	})
}

// BenchmarkRippleFrameHugeFolder は、開いた巨大なフォルダの全部の項目が光っている間の 1 フレーム (Advance + View)。
// 光っている子は画面の外でも配置されるので、止まった画面 (BenchmarkViewHugeFolder) と違い件数に比例する。
// 時計は止めてあるので光は消えず、どのフレームも同じ明るさで回る。
func BenchmarkRippleFrameHugeFolder(b *testing.B) {
	eachHugeSize(b, func(b *testing.B, m *Model) {
		big := m.cur.parent
		names := make([]string, 0, len(big.kids))
		for _, k := range big.kids {
			names = append(names, k.raw)
		}
		m.applyChange(dirChange{dir: big.abs, changed: names})
		lit := m.now().Add(100 * time.Millisecond) // 光り始めの時刻のままだと、肘だけが光って名前がまだ光らない
		m.now = func() time.Time { return lit }
		at := m.lastAdv
		frame := func() {
			at = at.Add(16 * time.Millisecond)
			m.Advance(at)
			_ = m.View()
		}
		for range 5 { // 光った子を配置し終えるまでのフレーム (配置の確保) を測る区間から外す
			frame()
		}
		b.ResetTimer()
		for range b.N {
			frame()
		}
	})
}

// BenchmarkFinderRefilter は `/` で上限 (10 万件) まで集めた候補を、語を打ち替えて絞り直す 1 打鍵。語ごとに一致する割合が違う
// (t はほぼ全部・zzzz は 0 件・Model は大文字小文字を区別する)。パスは深さ 1〜7 の作りもの (種は固定)。
func BenchmarkFinderRefilter(b *testing.B) {
	words := []string{"src", "internal", "model", "filer", "treefiler", "README", "tools", "docs", "node_modules", "pkg", "cmd", "test",
		"util", "handler", "config", "main", "index", "render", "layout", "walk", "watch", "git", "diff", "preview", "tile",
		"Library", "Application Support", "Caches", "日本語のフォルダ", "vendor"}
	exts := []string{".go", ".md", ".ts", ".json", ".txt", "_test.go", ".swift", ""}
	rng := rand.New(rand.NewPCG(1, 2))
	paths := make([]finderPath, 0, 100000)
	for i := range cap(paths) {
		var rel strings.Builder
		for range rng.IntN(7) {
			rel.WriteString(words[rng.IntN(len(words))] + "/")
		}
		rel.WriteString(words[rng.IntN(len(words))] + itoa(i%997) + exts[rng.IntN(len(exts))])
		paths = append(paths, finderPath{rel: rel.String(), shown: rel.String()})
	}
	deep := func(dir, ext string) []finderPath { // 全件が名前の末尾で一致する、長いパス
		out := make([]finderPath, 0, cap(paths))
		for i := range cap(out) {
			p := dir + fmt.Sprintf("%06d", i) + ext
			out = append(out, finderPath{rel: p, shown: p})
		}
		return out
	}
	run := func(name, q string, paths []finderPath) {
		b.Run(name, func(b *testing.B) {
			f := &finderState{active: true, paths: paths}
			f.line.Insert(q)
			b.ReportAllocs()
			for b.Loop() {
				f.refilter()
				_ = f.list()
			}
		})
	}
	for _, q := range []string{"t", "tr", "mdl", "model", "Model", "zzzz"} {
		run(q, q, paths)
	}
	run("deep-ascii", "go", deep(strings.Repeat("internal/component/", 10), ".go"))
	run("deep-ja", "md", deep(strings.Repeat("日本語のフォルダ/", 4), ".md"))
}
