package filer

import (
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jiikko/dotfiles/src/testwait"
)

// settleBackground は裏の走査と git の取得が終わるまで Advance を回す (hang guard 10 秒)。
func settleBackground(t testing.TB, m *Model) {
	t.Helper()
	// walker の時計を 1 周ごとに 1 秒進める (古い結果の数え直しの間隔を実時間で待たない)
	var clock atomic.Int64
	clock.Store(time.Now().UnixNano())
	m.walker.mu.Lock()
	m.walker.now = func() time.Time { return time.Unix(0, clock.Load()) }
	m.walker.mu.Unlock()
	at := fixedNow
	testwait.Until(t, "裏の処理", func() bool {
		at = at.Add(20 * time.Millisecond)
		clock.Add(int64(time.Second))
		m.Advance(at)
		if m.Busy() {
			return false
		}
		m.Advance(at.Add(20 * time.Millisecond))
		return !m.Busy()
	})

}

// フォルダの色は配下でいちばん新しい更新で決まる。dotfile を隠している間は dotfile を数えない (spec §5.1)。
func TestFolderHeatUsesNewestInsideAndHidesDotfiles(t *testing.T) {
	m := newTest(t)
	b := m.kids(m.root)[1] // b
	if b.raw != "b" {
		t.Fatalf("前提: %q", b.raw)
	}
	deep := filepath.Join(b.path(), "deep", "x.txt")
	recent := fixedNow.Add(-2 * time.Minute)
	if err := os.Chtimes(deep, recent, recent); err != nil {
		t.Fatal(err)
	}
	dot := filepath.Join(b.path(), ".newer")
	mustWrite(t, dot, ".")
	if err := os.Chtimes(dot, fixedNow, fixedNow); err != nil {
		t.Fatal(err)
	}
	// フォルダ自身の mtime は 1 時間前 (b/deep を作った時刻より古くする)
	old := fixedNow.Add(-48 * time.Hour)
	for _, d := range []string{filepath.Join(b.path(), "deep"), b.path()} {
		if err := os.Chtimes(d, old, old); err != nil {
			t.Fatal(err)
		}
	}
	settleBackground(t, m)
	if got := m.heatAge(b); got < 119 || got > 121 {
		t.Fatalf("b の年齢 = %.0f 秒 (配下の x.txt の 120 秒になるはず。dotfile の 0 秒は数えない)", got)
	}
	m.set.ShowHidden = true
	if got := m.heatAge(b); got > 1 {
		t.Fatalf("dotfile を見せているのに dotfile の更新を数えない: %.0f 秒", got)
	}
}

func TestParsePorcelain(t *testing.T) {
	out := "## main...origin/main [ahead 1, behind 2]\x00" +
		" M src/a.go\x00" +
		"A  src/b.go\x00" +
		"?? docs/new.md\x00" +
		"UU conflict.txt\x00" +
		"R  renamed.go\x00old.go\x00" +
		"!! build/\x00" +
		"?? untracked-dir/\x00"
	s := parsePorcelain([]byte(out))
	s.top = "/r"
	if s.branch != "main ↑1 ↓2" {
		t.Fatalf("branch = %q", s.branch)
	}
	cases := map[string]struct {
		dir  bool
		want byte
	}{
		"/r/src/a.go":            {false, 'M'},
		"/r/src/b.go":            {false, '+'},
		"/r/docs/new.md":         {false, '?'},
		"/r/conflict.txt":        {false, '!'},
		"/r/renamed.go":          {false, '+'},
		"/r/old.go":              {false, gitNone}, // R の元のパスは状態に数えない
		"/r/src":                 {true, 'M'},      // 配下のいちばん重い状態
		"/r/build":               {true, gitIgn},
		"/r/build/x.o":           {false, gitIgn}, // ignored のフォルダの中
		"/r/untracked-dir/f.txt": {false, '?'},
		"/outside/a.go":          {false, gitNone},
	}
	for p, c := range cases {
		if got := s.state(p, c.dir); got != c.want {
			t.Errorf("state(%s) = %q, want %q", p, got, c.want)
		}
	}
	if s.state("/r", true) != gitNone {
		t.Error("repo の根そのものに状態を付けている")
	}
}

func TestBranchLabel(t *testing.T) {
	for in, want := range map[string]string{
		"main":                         "main",
		"main...origin/main":           "main",
		"main...origin/main [ahead 3]": "main ↑3",
		"No commits yet on dev":        "dev",
		"HEAD (no branch)":             "detached",
	} {
		if got := branchLabel(in); got != want {
			t.Errorf("branchLabel(%q) = %q, want %q", in, got, want)
		}
	}
}

// 本物の git で: 変更したファイルに印が付き、ステータスバーにブランチが出る。
func TestGitMarksFromRealRepo(t *testing.T) {
	needGit(t)
	dir := fixture(t)
	initRepo(t, dir, "trunk")
	gitIn(t, dir, "add", "a")
	gitCommit(t, dir)
	mustWrite(t, filepath.Join(dir, "a", "one.txt"), "changed\n")
	m := newAt(t, dir)
	m.Resize(120, 40)
	settleBackground(t, m)
	m.snapAll()
	cdTo(t, m, "a/one.txt")
	if m.gitState(m.cur) != 'M' {
		t.Fatalf("変更したファイルの状態 = %q", m.gitState(m.cur))
	}
	if m.gitState(m.cur.parent) != 'M' {
		t.Fatal("フォルダが配下の変更を持たない")
	}
	if !strings.Contains(m.draw().plain()[m.h-1], "trunk") {
		t.Fatal("ステータスバーにブランチが出ない")
	}
}

// 取り込んでいない結果がある間は Busy (呼び出し側が最後の結果を取り込む前に tick を止めないように)。
func TestBusyUntilResultsAreTaken(t *testing.T) {
	m := newTest(t)
	m.walker.request(m.root.path())
	// 走り終わるのを待つ (busy は取り込んでいない結果でも true なので、走っているかを直接見る)
	running := func() bool {
		m.walker.mu.Lock()
		w := m.walker.running || len(m.walker.deferred) > 0
		m.walker.mu.Unlock()
		m.git.mu.Lock()
		defer m.git.mu.Unlock()
		return w || m.git.running
	}
	idle := func() bool { return !running() }
	testwait.Until(t, "走査", idle)
	// 源ごとに見る (Model.Busy だけだと、片方の未取り込みがもう片方に隠れる)
	if !m.walker.busy() {
		t.Fatal("走査の結果を取り込んでいないのに walker.busy が false")
	}
	m.git.mu.Lock()
	gitPending := m.git.version != m.git.taken
	m.git.mu.Unlock()
	if !gitPending {
		t.Fatal("前提: git の結果がまだ取り込まれていない状態にならない")
	}
	if !m.git.busy() {
		t.Fatal("git の結果を取り込んでいないのに git.busy が false")
	}
	if !m.Busy() {
		t.Fatal("取り込んでいない結果があるのに Busy が false")
	}
	m.takeBackground()
	m.walker.mu.Lock()
	m.walker.queue = nil // 見えているフォルダの依頼は今回の主張と無関係なので捨てる
	m.walker.mu.Unlock()
	testwait.Until(t, "走りかけの 1 本", idle)
	m.takeBackground()
	if m.Busy() {
		t.Fatal("取り込んだ後も Busy のまま (tick が止まらない)")
	}
}

func TestPorcelainWorktreeRenameAndRootSlash(t *testing.T) {
	s := parsePorcelain([]byte(" R new-name.txt\x00some-old-name.txt\x00?? x.txt\x00"))
	s.top = "/"
	if got := s.state("/new-name.txt", false); got != 'M' {
		t.Fatalf("worktree 側の rename の状態 = %q", got)
	}
	if _, ok := s.files["me-old-name.txt"]; ok || len(s.files) != 2 {
		t.Fatalf("元のパスを別の項目と読み違えた: %v", s.files)
	}
	if got := s.state("/x.txt", false); got != '?' {
		t.Fatalf("repo の根が / のとき状態が引けない: %q", got)
	}
}

// ライブ更新: 開いているフォルダにファイルが増えたら合図が届き、取り込むと木に出て、その項目から root へ光が昇る。
func TestWatchPicksUpNewFileAndLightsUp(t *testing.T) {
	m := newTest(t)
	ch := m.Changed()
	defer m.Close()
	m.Advance(fixedNow) // 見るフォルダ (開いている root) を渡す。基準は木が読み込んだ中身なので、最初の観測を待たずに作ってよい
	mustWrite(t, filepath.Join(m.root.path(), "fresh.txt"), "f\n")
	// hang guard
	testwait.Recv(t, "ファイルを作っても合図が届かない", ch, testwait.Within(5*time.Second))
	m.Advance(fixedNow.Add(time.Second))
	var fresh *node
	for _, k := range m.kids(m.root) {
		if k.raw == "fresh.txt" {
			fresh = k
		}
	}
	if fresh == nil {
		t.Fatal("新しいファイルが木に出ない")
	}
	if _, ok := m.ripples[fresh]; !ok {
		t.Fatal("新しいファイルが光らない")
	}
	if r, ok := m.ripples[m.root]; !ok || r.strength >= 1 {
		t.Fatalf("root へ光が昇らない / 弱まらない: %+v", r)
	}
	m.Close()
	// hang guard
	_, ok := testwait.RecvOK(t, "Close の後もチャネルが閉じない (待っている呼び出し側が残る)", ch, testwait.Within(5*time.Second))
	if ok {
		// 溜まっていた合図を読んだ。次は閉じている
		if _, ok := <-ch; ok {
			t.Fatal("Close の後もチャネルが閉じない")
		}
	}
}

func TestDiffSig(t *testing.T) {
	t0 := fixedNow
	old := map[string]entrySig{"a": {t0, 1, false}, "b": {t0, 1, false}}
	cur := map[string]entrySig{"a": {t0.Add(time.Second), 1, false}, "c": {t0, 1, false}}
	c, ok := diffSig("/d", old, cur)
	if !ok || !c.listing || len(c.changed) != 2 {
		t.Fatalf("diffSig = %+v (a が変わり c が増え b が消えた)", c)
	}
	if _, ok := diffSig("/d", old, old); ok {
		t.Fatal("変わっていないのに変化と言う")
	}
}

// カーソルが動くとビーズが走り、次のキーで終点へ飛ぶ (打ち切られる)。
func TestBeadRunsOnMoveAndSnapsOnKey(t *testing.T) {
	m := newTest(t)
	m.HandleKey("j")
	m.Advance(fixedNow.Add(16 * time.Millisecond))
	m.Advance(fixedNow.Add(32 * time.Millisecond))
	if !m.beadOn {
		t.Fatal("カーソルが動いてもビーズが走らない")
	}
	m.HandleKey("k")
	if m.beadOn {
		t.Fatal("次のキーでビーズが打ち切られない")
	}
}

// ビーズが走り直すときは速さも 0 から: 走り直した最初のフレームが経過時間 0 (同じ時刻の Advance) でも、前の走りの速さで
// 尾の長さを決めない (経緯が違うと、同じ画面で尾が 1 セルずれる)。
func TestBeadRestartResetsVelocity(t *testing.T) {
	m := newTest(t)
	m.HandleKey("j")
	m.Advance(fixedNow.Add(16 * time.Millisecond))
	m.Advance(fixedNow.Add(32 * time.Millisecond))
	if m.beadVel == 0 {
		t.Fatal("前提: 走っているビーズに速さが無い")
	}
	m.HandleKey("j")
	m.Advance(fixedNow.Add(32 * time.Millisecond)) // 経過時間 0: 速さは更新されない
	if m.beadFor != m.cur || m.beadVel != 0 {
		t.Fatalf("走り直したのに前の速さが残る: vel=%v (走り直した=%v)", m.beadVel, m.beadFor == m.cur)
	}
}

// 隠している dotfile の出入り・変化ではフォルダを光らせない (見えない変化で毎秒光るのを止める)。
func TestHiddenDotfileChangeDoesNotLightUp(t *testing.T) {
	m := newTest(t)
	m.applyChange(dirChange{dir: m.root.path(), changed: []string{".hidden"}, removed: []string{".gone"}, listing: true})
	if len(m.ripples) != 0 {
		t.Fatalf("隠している dotfile の変化で光った: %d 件", len(m.ripples))
	}
	m.applyChange(dirChange{dir: m.root.path(), removed: []string{"gone.txt"}, listing: true})
	if _, ok := m.ripples[m.root]; !ok {
		t.Fatal("見える項目が消えてもフォルダが光らない")
	}
}

// 変化した項目から親への肘の線も、波紋の色に光る (spec §4.4 の肘)。名前だけ光るのではない。
func TestRippleLightsElbow(t *testing.T) {
	m := newTest(t)
	cdTo(t, m, "a/one.txt")
	settle(m)
	one := m.cur
	before := m.draw()
	base := make([]rgb, len(before.cells))
	for i := range before.cells {
		base[i] = before.cells[i].fg
	}
	m.lightUp(one)
	m.now = func() time.Time { return fixedNow.Add(100 * time.Millisecond) }
	after := m.draw()
	lit := 0
	for i, cl := range after.cells {
		if strings.ContainsAny(cl.s, "═║╔╗╚╝╠╣╦╩╬─│") && dist(cl.fg, cRipple) < dist(base[i], cRipple)-1 {
			lit++
		}
	}
	if lit == 0 {
		t.Fatal("肘の線が光らない")
	}
}

func dist(a, b rgb) float64 {
	d := 0.0
	for i := range a {
		d += (a[i] - b[i]) * (a[i] - b[i])
	}
	return d
}

// setGit は root を根とする repo の状態を porcelain の出力から決め打ちする。
// 設定の Git は off にする (裏の git の結果で決め打ちを上書きさせない)。
func setGit(m *Model, porcelain string) {
	m.set.Git = false
	s := parsePorcelain([]byte(porcelain))
	s.top, s.prefix = m.root.abs, withSep(m.root.abs)
	m.gitSnap = gitSet{repos: []gitSnapshot{s}}
}

// root が repo の外で、配下に repo が並ぶ (~/src のような) とき、開いたフォルダの repo ごとに印とブランチが出る (spec §5.3)。
func TestGitNestedRepos(t *testing.T) {
	isolateConfig(t)
	needGit(t)
	root := t.TempDir()
	mkRepo := func(name, branch string) string {
		dir := filepath.Join(root, name)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		initRepo(t, dir, branch)
		mustWrite(t, filepath.Join(dir, "f.txt"), "1\n")
		commitAll(t, dir)
		return dir
	}
	p1 := mkRepo("p1", "one")
	mkRepo("p2", "two")
	mustWrite(t, filepath.Join(p1, "f.txt"), "changed\n")
	m := newAt(t, root)
	m.Resize(120, 40)
	for _, name := range []string{"p1", "p2"} {
		n := m.findNode(filepath.Join(root, name))
		m.ensureLoaded(n)
		n.expanded = true
	}
	m.startGit(false) // 開いたフォルダの repo が増えたので、間隔を待たずに取る
	settleBackground(t, m)
	f := m.findNode(filepath.Join(p1, "f.txt"))
	if m.gitState(f) != 'M' {
		t.Fatalf("p1/f.txt の状態 = %q", m.gitState(f))
	}
	if m.gitState(f.parent) != 'M' {
		t.Fatalf("repo の根のフォルダ p1 の芽 = %q", m.gitState(f.parent))
	}
	if st := m.gitState(m.findNode(filepath.Join(root, "p2", "f.txt"))); st != gitNone {
		t.Fatalf("変更の無い p2/f.txt の状態 = %q", st)
	}
	m.setCur(m.findNode(filepath.Join(root, "p2", "f.txt")))
	m.snapAll()
	if bar := m.draw().plain()[m.h-1]; !strings.Contains(bar, "two") || strings.Contains(bar, "one") {
		t.Fatalf("カーソルの repo のブランチが出ない: %q", bar)
	}
}

// 外側の repo の中の入れ子の repo: 中のファイルは内側の repo で引き (深い repo が先)、変更の無い入れ子の repo の根は
// 外側から見た状態 (未追跡) のまま (開いた途端に印が消えない)。
func TestGitRepoInsideRepo(t *testing.T) {
	isolateConfig(t)
	needGit(t)
	root := t.TempDir()
	mk := func(rel, body string) { mkfile(t, filepath.Join(root, rel), body) }
	mk("top.txt", "t\n")
	initRepo(t, root, "outer")
	commitAll(t, root)
	for _, in := range []string{"dirty", "clean"} {
		mk(in+"/f.txt", "1\n")
		initRepo(t, filepath.Join(root, in), in)
		commitAll(t, filepath.Join(root, in))
	}
	mk("dirty/f.txt", "changed\n")
	m := newAt(t, root)
	m.Resize(120, 40)
	for _, in := range []string{"dirty", "clean"} {
		n := m.findNode(filepath.Join(root, in))
		m.ensureLoaded(n)
		n.expanded = true
	}
	m.startGit(false)
	settleBackground(t, m)
	if st := m.gitState(m.findNode(filepath.Join(root, "dirty", "f.txt"))); st != 'M' {
		t.Fatalf("入れ子の repo の中の変更 = %q (外側の未追跡で引いていないか)", st)
	}
	if st := m.gitState(m.findNode(filepath.Join(root, "clean"))); st != '?' {
		t.Fatalf("変更の無い入れ子の repo の根 = %q (外側から見た未追跡のはず)", st)
	}
}

func TestGitSetPrefixBoundary(t *testing.T) {
	s := parsePorcelain([]byte(" M x\x00"))
	s.top = "/a/b"
	g := gitSet{repos: []gitSnapshot{s}}
	if g.state("/a/b/x", false) != 'M' {
		t.Fatal("前提: /a/b/x が引けない")
	}
	if st := g.state("/a/bc/x", false); st != gitNone {
		t.Fatalf("/a/bc/x を /a/b の repo で引いた: %q", st)
	}
	g.repos[0].branch = "b"
	if b := g.branchFor("/a/bc/x"); b != "" {
		t.Fatalf("/a/bc/x に /a/b のブランチを出した: %q", b)
	}
}

// フォルダで git init した後、読み直し (r) でも、ライブ更新で .git が現れたときでも、repo の根を数え直す。
func TestGitRepoTopRecountedAfterInit(t *testing.T) {
	needGit(t)
	for _, via := range []string{"refresh", "live"} {
		m := newTest(t)
		a := m.findNode(filepath.Join(m.root.abs, "a"))
		m.ensureLoaded(a)
		a.expanded = true
		m.startGit(true)
		settleBackground(t, m)
		initRepo(t, a.path(), "x")
		if via == "refresh" {
			m.Refresh()
		} else {
			m.applyChange(dirChange{dir: a.path(), changed: []string{".git"}, listing: true})
			m.startGit(true)
		}
		settleBackground(t, m)
		if st := m.gitState(m.findNode(filepath.Join(a.path(), "one.txt"))); st != '?' {
			t.Fatalf("%s: git init した後の a/one.txt = %q (repo の根を数え直していない)", via, st)
		}
	}
}

func TestShortSizeStaysFourWide(t *testing.T) {
	cases := map[int64]string{0: "0B", -5: "0B", 999: "999B", 1000: "1.0K", 10188: "9.9K", 10199: "10K", 10239: "10K",
		1023 * 1000: "999K", 1023500: "1.0M", 1048575: "1.0M", 9_990_000: "9.5M", 10_430_000: "9.9M", 10_440_000: "10M"}
	for n, want := range cases {
		if got := shortSize(n); got != want || widthOf(got) > 4 {
			t.Fatalf("shortSize(%d) = %q, want %q", n, got, want)
		}
	}
}

// 肘の光は親の行・子の行・縦の成分を持つセルだけ。途中の行の兄弟の枝 (横線だけのセル) は光らない。
func TestRippleElbowSkipsSiblingRows(t *testing.T) {
	m := newTest(t)
	settle(m)
	ks := m.kids(m.root)
	last := ks[len(ks)-1]
	before := m.draw()
	base := make([]rgb, len(before.cells))
	for i := range before.cells {
		base[i] = before.cells[i].fg
	}
	m.lightUp(last)
	m.now = func() time.Time { return fixedNow.Add(100 * time.Millisecond) }
	after := m.draw()
	for i, cl := range after.cells {
		if cl.s == "═" && after.cells[i].fg != base[i] {
			y := i / after.w
			if strings.Contains(after.plain()[y], last.name) || y == m.canvasH()/2 {
				continue // 光らせた子の行・親 (root) の行
			}
			t.Fatalf("%d 行目の兄弟の枝まで光った: %q", y, after.plain()[y])
		}
	}
}

// 肘の光は画面に見えている行と桁だけを回す (巨大なフォルダの子が一斉に光ると、切らない回し方は 1 フレームが子の数の 2 乗)。
// 切っても塗るセルと色は変わらない: 切らない回し方 (正解役) と同じ配置で比べる。光った兄弟が画面の上下の外まで続く形。
func TestRippleElbowClipMatchesUnclipped(t *testing.T) {
	m := newTest(t)
	mkEmptyFiles(t, filepath.Join(m.root.abs, "big"), 300)
	m.root.reload()
	cdTo(t, m, "big/f150")
	settle(m)
	for _, k := range m.cur.parent.kids {
		m.lightUp(k)
	}
	m.now = func() time.Time { return fixedNow.Add(100 * time.Millisecond) }
	m.draw()
	ch := m.canvasH()
	ox, oy := int(math.Round(m.camX.v)), int(math.Round(m.camY.v))
	now := map[*node][2]int{}
	for _, n := range m.order {
		if a := m.anims[n]; a != nil && !a.ghost && a.alpha.v > 0.05 {
			now[n] = [2]int{int(math.Round(a.x.v)), int(math.Round(a.y.v))}
		}
	}
	above, below := 0, 0 // 画面の外にいる光った子 (切らない回し方が空回りするのはこの子たちの縦の線)
	for _, k := range m.cur.parent.kids {
		if p, ok := now[k]; ok && p[1] < oy {
			above++
		} else if ok && p[1] >= oy+ch {
			below++
		}
	}
	if above == 0 || below == 0 {
		t.Fatalf("光った子が画面の上下の外に無い: above=%d below=%d", above, below)
	}
	// カメラをずらした組でも比べる: 横 (肘の左端・右端が画面の外) と縦 (切る範囲の上端・下端) の切り詰めを当てる
	for _, d := range [][2]int{{0, 0}, {6, 0}, {-6, 0}, {12, 3}, {0, -5}} {
		dox, doy := ox+d[0], oy+d[1]
		grid := m.linesInto(lineGrid{}, now, doy, doy+ch-1)
		got, want := newCanvas(m.w, m.h), newCanvas(m.w, m.h)
		m.drawRippleElbows(got, grid, now, dox, doy, ch)
		unclippedRippleElbows(m, want, grid, now, dox, doy, ch)
		lit := 0
		for i := range want.cells {
			if got.cells[i].fg != want.cells[i].fg {
				t.Fatalf("ずらし %v: セル %d の色が違う: got %v want %v", d, i, got.cells[i].fg, want.cells[i].fg)
			}
			if want.cells[i].fg != want.blank[i].fg {
				lit++
			}
		}
		if lit == 0 {
			t.Fatalf("ずらし %v: 肘が 1 セルも光っていない (比べる意味がない配置)", d)
		}
	}
}

// 桁の範囲が部分的に重なる親・幅 1 桁の肘・上下の片方だけの縦の線でも、切らない回し方 (正解役) と同じ色になる。
// 上のテストの配置は光る親が 2 つで桁の範囲が重ならないので、位置と格子を乱数で作って当てる (種は固定)。
// 明るさは全部同じにする: 重ねて光らせる順は map の回し順で決まり、明るさが違うと順だけで浮動小数の末尾が変わる。
func TestRippleElbowMatchesUnclippedOnOverlappingBands(t *testing.T) {
	m := newTest(t)
	settle(m)
	m.now = func() time.Time { return fixedNow.Add(100 * time.Millisecond) }
	rng := rand.New(rand.NewPCG(1, 2))
	names := []string{"a", "bb", "ccccc", "日本語"}
	lit := 0
	for i := range 3000 {
		w, h := 1+rng.IntN(40), 1+rng.IntN(25)
		ch := rng.IntN(h + 3) // 画面の高さより大きい値も含む
		ox, oy := rng.IntN(20)-10, rng.IntN(20)-10
		cols := [3]int{ox + rng.IntN(w+5) - 5, ox + rng.IntN(w+5), ox + rng.IntN(w+5)}
		now, grid := map[*node][2]int{}, lineGrid{}
		m.ripples = map[*node]ripple{}
		var nodes []*node
		for range 2 + rng.IntN(20) {
			n := &node{name: names[rng.IntN(len(names))]}
			if len(nodes) > 0 {
				n.parent = nodes[rng.IntN(len(nodes))]
			}
			nodes = append(nodes, n)
			now[n] = [2]int{cols[rng.IntN(3)], oy + rng.IntN(2*h) - h/2} // 画面の上下の外も含む
			m.ripples[n] = ripple{fixedNow, 1}
		}
		for y := oy; y < oy+h; y++ {
			for x := ox; x < ox+w; x++ {
				if rng.IntN(3) > 0 {
					grid[[2]int{x, y}] = lineCell{mask: rng.IntN(16)}
				}
			}
		}
		got, want := newCanvas(w, h), newCanvas(w, h)
		m.drawRippleElbows(got, grid, now, ox, oy, ch)
		unclippedRippleElbows(m, want, grid, now, ox, oy, ch)
		for j := range want.cells {
			if got.cells[j].fg != want.cells[j].fg {
				t.Fatalf("%d 件目 (%dx%d ch=%d): セル %d の色が違う: got %v want %v", i, w, h, ch, j, got.cells[j].fg, want.cells[j].fg)
			}
			if want.cells[j].fg != want.blank[j].fg {
				lit++
			}
		}
	}
	if lit == 0 {
		t.Fatal("肘が 1 セルも光っていない (比べる意味がない配置)")
	}
}

// unclippedRippleElbows は画面に切らずに回す、切る前の drawRippleElbows (正解役)。
func unclippedRippleElbows(m *Model, c *canvas, grid lineGrid, now map[*node][2]int, ox, oy, ch int) {
	for n := range m.ripples {
		g := m.glowAt(n, rippleStep/2)
		np, ok := now[n]
		if g <= 0.02 || !ok || n.parent == nil {
			continue
		}
		pp, ok := now[n.parent]
		if !ok {
			continue
		}
		x0, x1 := pp[0]+m.labelWidth(n.parent), np[0]-1
		y0, y1 := min(pp[1], np[1]), max(pp[1], np[1])
		for y := y0; y <= y1; y++ {
			for x := x0; x <= x1; x++ {
				lc, ok := grid[[2]int{x, y}]
				if !ok || (y != pp[1] && y != np[1] && lc.mask&(dirUp|dirDown) == 0) {
					continue
				}
				if p := c.at(x-ox, y-oy); p != nil && y-oy < ch {
					p.fg = mix(p.fg, cRipple, 0.9*g)
				}
			}
		}
	}
}

// 描画の線の格子は Model の入れ物を使い回す。畳んで描き直したら、前のフレームの線 (畳んだフォルダの子への線) が残らず、
// その時点の位置から作り直した格子 (lines) と同じになる。
func TestReusedLineGridMatchesFreshAfterCollapse(t *testing.T) {
	m := newTest(t)
	cdTo(t, m, "a/one.txt")
	settle(m)
	m.draw()
	before := len(m.gridBuf.m)
	a := m.cur.parent
	a.expanded = false
	m.setCur(a)
	settle(m)
	m.draw()
	ch := m.canvasH()
	oy := int(math.Round(m.camY.v))
	now := map[*node][2]int{}
	for _, n := range m.order {
		if an := m.anims[n]; an != nil && !an.ghost && an.alpha.v > 0.05 {
			now[n] = [2]int{int(math.Round(an.x.v)), int(math.Round(an.y.v))}
		}
	}
	want, got := m.linesInto(lineGrid{}, now, oy, oy+ch-1), m.gridBuf.m
	if len(want) >= before {
		t.Fatalf("前提: 畳んでも線のセルが減っていない (%d → %d)", before, len(want))
	}
	if len(got) != len(want) {
		t.Fatalf("使い回した格子のセルが %d 個、作り直すと %d 個 (前のフレームの線が残っている)", len(got), len(want))
	}
	for k, c := range want {
		if g, ok := got[k]; !ok || g != c {
			t.Fatalf("セル %v: 使い回すと %+v (在る=%v)、作り直すと %+v", k, g, ok, c)
		}
	}
}
