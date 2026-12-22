package filer

import (
	"fmt"
	"math"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jiikko/dotfiles/src/tuikit/lineedit"
	"github.com/jiikko/dotfiles/src/tuikit/listnav"
	"github.com/jiikko/dotfiles/src/tuikit/spinner"
	"github.com/jiikko/dotfiles/src/tuikit/termwidth"
)

// Options は Model の外から決めるもの。
type Options struct {
	// Now は「今」。熱の色が今に依存するので、テストと撮影で固定するために注入する。nil なら time.Now
	Now func() time.Time
	// Unsynced は、外側の端末が同期出力を反映しない (書きかけのフレームを描く。tuikit/termcaps.SyncedOutput)。
	// true なら、縦に 2 行以上動く配置の変わり目で、ノードを流さずに寄せ切る (bigShift)
	Unsynced bool
	// CdOnQuit は、q で終えると呼び出し側が WorkDir へ cd する (bin/treefiler の --cwd-file)。キー案内と ? の一覧の q の説明だけを変える。
	// glogx の F は渡さない (q は glogx ごと終えるだけ)
	CdOnQuit bool
}

// Result はキーを処理した結果、呼び出し側にしてほしいこと。
type Result int

const (
	// None は何もしない。
	None Result = iota
	// Quit は終わりたい (単体ならプログラムを、glogx なら glogx ごと終える。spec §0.1)。
	Quit
	// Exec はプロセスを起こしてほしい (中身は TakeExec。`!` と `s`)。終わったら Refresh を呼ぶ。
	Exec
)

// Notice は呼び出し側に toast で出してほしい知らせ。OK=false は失敗 (✗ 赤。glogx-ui-guide §9)。
type Notice struct {
	Text string
	OK   bool
}

type anim struct {
	x, y, alpha tween
	ghost       bool
	w           int
	fresh       bool // spawnAnim で湧いてまだ step を通っていない (寄せ切る回でも湧く動きは流す。step)
	batch       int  // 生まれた sync の回 (描く順 = order は「回 → 深さ → パス」の順。仮想化で作り直した子もこの順に戻す。virt.go)
}

// Model は treefiler の画面 1 枚分の状態。
type Model struct {
	root, cur  *node
	w, h       int
	now        func() time.Time
	anims      map[*node]*anim
	order      []*node // 描画順 (生まれた順)
	camX, camY tween
	tiles      []*tile
	shut       shutTiles // q で閉じたばかりのタイル (Place が q q で抜けたときにも記憶へ載せる。places.go)
	moving     bool
	unsynced   bool // Options.Unsynced
	cdOnQuit   bool // Options.CdOnQuit
	lastAdv    time.Time
	notices    []Notice
	nameW      []int  // 列ごとの最長の名前の幅 (layout が数える。詳細の右揃えに使う)
	opener     opener // `o` の起動 (open.go)
	linkCache  map[string]string
	cv         *canvas                     // 使い回す格子 (大きさが変わったら作り直す)
	posBuf     reusedMap[*node, place]     // layout の結果の入れ物 (毎 tick 作り直さない。layout の doc)
	colBuf     [2][]colEntry               // layoutWith の列の親の入れ物 (交互に使い回す)
	y0Buf      []int                       // layoutWith の親ごとの先頭の行の入れ物
	nowBuf     reusedMap[*node, [2]int]    // draw の「今の位置」の入れ物
	kpBuf      [][2]int                    // linesInto の子の位置の入れ物
	gridBuf    reusedMap[[2]int, lineCell] // drawLines の線の格子の入れ物 (毎フレーム作り直さない)
	gridLast   int                         // 前のフレームの格子のセルの数 (gridBuf の見込み)
	// 巨大なフォルダの仮想化 (virt.go)
	visGen       uint64
	gitGen       uint64 // gitSnap を差し替えた回数 (縦棒の太さの覚えの鍵)
	layoutSeq    int
	advN         int         // Advance の回数 (holdClock)
	animClock    float64     // Advance の dt (速さを掛けた後) の和。動き (tween) と同じ時計 (holdClock)
	advClock     [64]float64 // 直近の Advance の、dt を足す前の animClock (advN の剰余で引く。holdClock)
	stepN        int         // step の回数 (blockGeo.step)
	inStep       bool        // step の layout と sync の間 (reviveAnim が見る置き方を決める)
	syncN        int         // sync の回数 (anim.batch)
	virt         map[*node]*virtBlock
	virtPool     []*virtBlock
	virtN        int
	realBuf      []*node
	stepVirt     []*node         // 直前の step の layout で仮想化したブロックの親 (ghostCulled)
	remHolders   []*node         // 覚えの removed を持っている親 (noteStepVirt が読まれなくなった removed を捨てる。issue 726)
	refs         map[*node]*node // anyRef の覚え (layout ごと)
	refsSeq      int
	virtOverride int    // 0 = 既定 (virtMin)。テストの差し替え
	animsPeak    int    // anims が最近いちばん多かったときの数 (compactAnims)
	startDir     string // 起動したフォルダ (前回の場所を覚える鍵)
	home         string // 起動時のカーソルの絶対パス (' で戻る先。前回の場所を戻した後の位置。goto.go の goHome)
	walker       *walker
	recs         map[string]walkResult // walker の結果の写し (Advance で取り込む)
	git          gitWatch
	set          Settings
	setErrs      []string
	saveErr      string
	panel        panelState `layer:"panel"` // layer: 開いている間は全部のキーを取る層 (layers_test.go が数える)
	gitSnap      gitSet
	repoTop      map[string]string // フォルダ → 属する repo の根 ("" = repo の外)。読み直しで捨てる
	watch        *watcher
	ripples      map[*node]ripple
	bead         tween
	beadFor      *node // ビーズが走っている先 (カーソルが変わったら走り直す)
	beadVel      float64
	beadOn       bool
	pulses       []pulse     // 経路の線をカーソルから root へ走る光 (押すたびに 1 つ。pulse.go)
	pulseFor     *node       // 最後に光を出したカーソル (New で起動時のカーソルにする: 起動は動かしたのではない)
	pulseBuf     []pulseHead // pulseHeads の入れ物 (毎フレーム使い回す)
	trackBuf     []int       // 同じく、経路の横の線の桁の列
	movedAt      time.Time   // 最後にカーソルが変わったのを見た時刻 (押しっぱなしの判定。pulse.go)
	holding      bool        // 押しっぱなしの最中 (離したら光を出す)
	pane         paneState   // 右のプレビューの欄 (pane.go)
	search       searchState `layer:"search"`
	finder       finderState `layer:"finder"` // / の root 以下のファイルを探すポップアップ (finder.go)
	lastSearch   string
	searchHist   []string // 確定した検索語 (古い順、重複なし、searchHistKeep 件まで。search.go)
	exploding    *explodeJob
	loads        []*loadReq                       // 打鍵で頼んで裏で読んでいるフォルダ (load.go)
	loadCont     *loadCont                        // 読み込みを待っている打鍵の残り (load.go)
	loadRead     func(string) ([]dirEntry, error) // 打鍵で頼む読み込みの読み手 (nil = readEntries。テストが止められる読み手を入れる)
	help         bool                             `layer:"help"`
	prompt       promptState                      `layer:"prompt"`
	ask          *askBoard                        `layer:"ask"` // 確認の板 (ask.go。d のゴミ箱と、> で開く項目が多いとき)
	exec         *ExecRequest
}

// ripple はライブ更新で光った項目 (spec §4.4)。start から pulse で光り、rippleLife で消える。
type ripple struct {
	start    time.Time
	strength float64
}

const (
	rippleStep = 90 * time.Millisecond   // 1 段上の祖先へ光が昇る間隔
	rippleLife = 2200 * time.Millisecond // 光が消えるまで
)

// New は dir を root にした Model を作る。カーソルは root の最初の子 (無ければ root)。
func New(dir string, opts Options) (*Model, error) {
	root, err := newRoot(dir)
	if err != nil {
		return nil, err
	}
	// moving は最初から true: 起動時のフェードインがある。false で始めると、呼び出し側が「動いていないので tick を回さない」と
	// 判断し、透明のまま次のキーまで何も見えない (glogx の TestFilerAnimationAdvancesOnTickAndStops が捕まえた)
	m := &Model{root: root, cur: root, startDir: root.abs, now: opts.Now, anims: map[*node]*anim{}, linkCache: map[string]string{}, moving: true,
		walker: newWalker(), recs: map[string]walkResult{}, watch: newWatcher(), ripples: map[*node]ripple{}, unsynced: opts.Unsynced, cdOnQuit: opts.CdOnQuit}
	if m.now == nil {
		m.now = time.Now //nolint:forbidigo // 注入の既定値
	}
	if root.readErr != nil {
		m.fail("読めません: " + root.name)
	}
	m.set, m.setErrs = loadSettings(configPath())
	m.prompt.history = loadHistory(historyPath(), historyKeep, nil)
	m.searchHist = loadSearchHistory()
	if len(m.setErrs) > 0 {
		m.fail("設定ファイルに読めない行があります (" + itoa(len(m.setErrs)) + " 件。, の板の足元に出ています)")
	}
	m.watch.pause(!m.set.Live)
	m.applyGlobals()
	m.resort(root)
	// 最初のカーソルは設定の並びを当てた後に決める。newRoot は package の並び (order) で子を並べ、それは同じプロセスで前に作った
	// Model の設定のまま (glogx は別のフォルダで F を開くと New し直す)。当てる前に選ぶと、前の Model の並びの先頭がカーソルと root.last に残る
	if ks := m.kids(root); len(ks) > 0 {
		m.cur, root.last = ks[0], ks[0]
	}
	m.restorePlace()
	m.home = m.cur.path()
	m.startGit(true)
	m.pulseFor = m.cur
	return m, nil
}

// Refresh はディスクを読み直す (開いていたフォルダの中身。開閉とカーソルの位置は保つ)。
// カーソルの項目が消えていたら、残っているいちばん近い祖先へ移る。
func (m *Model) Refresh() {
	m.walker.forget(m.root.path(), true)
	m.root.reload()
	m.dropGoneRecs(m.root.path())
	m.cur = m.liveAncestor(m.cur)
	m.repoTop = nil  // .git を足した・消したフォルダを数え直す
	m.forgetLinks()  // 無かったファイル (負のキャッシュ) が作られているかもしれない
	m.startGit(true) // 読み直した木の開いているフォルダで取る (読み直す前の木だと、消えたフォルダを含み、現れたものを落とす)
	for _, t := range m.tiles {
		if t.diffHeld {
			t.setMode(modeDiff) // 閉じるときに止めた diff を取り直す (holdDiff)
		}
	}
	m.moving = true
}

// liveAncestor は n が今の木に繋がっていれば n、消えていれば生きているいちばん近い祖先 (読み直し・ライブ更新・検索の戻り先)。
func (m *Model) liveAncestor(n *node) *node {
	for !m.inTree(n) {
		n = n.parent
	}
	return n
}

// inTree は n が今の木に繋がっているか (読み直しで消えた項目は親の kids から外れる)。
func (m *Model) inTree(n *node) bool {
	for ; n.parent != nil; n = n.parent {
		if !slices.Contains(n.parent.kids, n) {
			return false
		}
	}
	return n == m.root
}

// Changed はライブ更新の合図のチャネル (開いているフォルダが変わると 1 つ届く)。呼ぶとポーリングが始まる。
// 呼び出し側は合図を受けたら Advance を呼んで取り込み、また Changed を待つ。Close で閉じられる (待っている側が終わる)。
func (m *Model) Changed() <-chan struct{} {
	return m.watch.start() // Live が off でもチャネルは返す (止めると、on に戻したときに待つ者がいない。watcher が読み比べを休むだけ)
}

// quitWord はキー案内の q の語 (cd して終える起動では cd)。
func (m *Model) quitWord() string {
	if m.cdOnQuit {
		return "cd"
	}
	return "quit"
}

// Close はライブ更新のポーリングと取得中の diff を止める (glogx でファイラーを閉じたとき)。
func (m *Model) Close() {
	m.endFinder()    // 裏で辿るのを止める (開き直したときに前の root の候補を出さない)
	m.loadCont = nil // 開き直したときに古い打鍵の続きで潜らない (読み込み中の記録は残し、開き直した後の Advance で取り込む)
	m.watch.close()
	for _, t := range m.tiles {
		t.holdDiff() // 取得中の git を、閉じた後まで走らせない (色付けは始まっていれば最後まで走る。highlight.Diff は止められない)
	}
	m.savePlace()
}

// Resize は画面の大きさを伝える (最下行はステータスバー)。
func (m *Model) Resize(w, h int) {
	if w != m.w || h != m.h {
		m.moving = true // カメラの目標 (画面の 38% と縦の中央) が変わる
	}
	m.w, m.h = w, h
	for _, t := range m.tiles {
		if t.mode == modeFile {
			t.src.ensure(t.scroll + 2*m.tileRows(t)) // 読めている所だけで上限を決めると、大きさが決まる前に戻したスクロール (restoreTile) を縮める
		}
		t.scroll = min(t.scroll, m.maxScroll(t)) // 折り返しは幅で行の数が変わる (広げると末尾の先を指したまま空白になる)
	}
}

// Busy は裏で走査・git の取得が走っているか (呼び出し側はこの間、遅い周期で Advance を呼んで結果を取り込む)。
// 取り込んでいない結果がある間も true (最後の結果を取り込む前に呼び出し側が tick を止める窓を塞ぐ)。
func (m *Model) Busy() bool {
	return m.walker.busy() || m.git.busy() || m.exploding != nil || m.opener.busy() || m.diffBusy() || m.paneLoading() || len(m.loads) > 0 || m.finderScanning()
}

// Animating は動いている途中か (呼び出し側はこの間だけ高い周期で Advance を呼ぶ)。
// 打鍵で頼んだ読み込みを待つ間も (頼んでから loadHot まで) 立てる: 届いた結果を次のフレームで取り込む。
func (m *Model) Animating() bool { return m.moving || m.loadsHot() }

// OwnsKeys は入力欄 (検索・!)・設定の板・キー一覧のどれかを開いているか。その間は全部のキーを filer が持つ
// (glogx は横断キーも F も渡す。spec §0.3。キー一覧は ? 以外のキーで閉じるだけなので、閉じたキーで glogx が動くと食い違う)。
func (m *Model) OwnsKeys() bool {
	return m.search.active || m.prompt.active || m.panel.open || m.help || m.ask != nil || m.finder.active
}

// Hint は呼び出し側の最下行に出す案内の 1 つ (Prio は小さいほど残す。1 = 抜ける手段。tuikit/hintfit の尺度)。
type Hint struct {
	Key, Label string
	Prio       int
}

// LayerHints は開いている層 (OwnsKeys の層) で効くキー。層が開いていなければ nil。glogx は層の間、自分の最下行をこれにする
// (glogx-ui-guide §5: 板の間はその板のキーだけ)。並びは HandleInput がキーを渡す順と同じ (キー一覧 → 設定 → 確認 → ファイルを探す → 検索 → 入力欄)
func (m *Model) LayerHints() []Hint {
	switch {
	case m.help:
		return []Hint{{"どのキーでも", "閉じる", 1}}
	case m.panel.open:
		return []Hint{{"j/k", "項目", 2}, {"h/l", "選ぶ", 3}, {"r", "既定に戻す", 4}, {"esc/,/q", "閉じる", 1}}
	case m.ask != nil:
		return []Hint{{m.ask.yesKeys(), m.ask.verb, 2}, {"その他", "キャンセル", 1}}
	case m.finder.active:
		return []Hint{{"enter", "移動", 2}, {"tab/⇧tab", "選ぶ", 3}, {"↑↓", "履歴", 4}, {"esc", "戻る", 1}}
	case m.search.active:
		return []Hint{{"enter", "確定", 2}, {"tab/ctrl+n", "次", 3}, {"shift+tab/ctrl+p", "前", 4}, {"esc", "やめる", 1}}
	case m.prompt.active:
		return []Hint{{"enter", "実行", 2}, {"esc", "やめる", 1}}
	}
	return nil
}

// SearchQuery は検索欄の今の入力 (検索していなければ "")。
func (m *Model) SearchQuery() string {
	if !m.search.active {
		return ""
	}
	return m.search.line.String()
}

// CaretPos は入力欄のキャレットの位置 (画面の桁と行)。入力欄が無ければ ok=false。
// 呼び出し側は端末のカーソルをここに置く (IME の変換中の文字が入力欄に出るように。glogx-ui-guide §7 の caret)。
func (m *Model) CaretPos() (x, y int, ok bool) {
	if m.finder.active && m.h > 0 {
		if r, ok := m.finderRect(); ok {
			_, x, y := m.finderField(r)
			return x, y, true
		}
		_, x := m.finderSmallField() // 狭い画面では最下行に出す (drawFinder)
		return x, m.h - 1, true
	}
	if f, ok := m.inputField(); ok && m.h > 0 {
		return f.caretX, m.h - 1, true
	}
	return 0, 0, false
}

// field は足元の入力欄 1 本の幾何 (描画と IME のキャレットが同じ値を使う)。
type field struct {
	prefix string // 欄の頭 (" / " / " dir $ ")
	text   string // 窓に収まる分の入力
	caretX int    // キャレットの画面の x
}

// inputField は開いている入力欄 (検索か `!`) の幾何。どちらも開いていなければ ok = false。
func (m *Model) inputField() (field, bool) {
	var pre string
	var line *lineedit.Line
	switch {
	case m.search.active:
		pre, line = searchPrefix, &m.search.line
	case m.prompt.active:
		pre, line = m.promptPrefix(), &m.prompt.line
	default:
		return field{}, false
	}
	pw := widthOf(pre)
	text, col := line.Window(max(m.w-pw-1, 1))
	return field{prefix: pre, text: text, caretX: pw + col}, true
}

// putField は入力欄の頭と入力を足元の行に描き、続きを描く x を返す。
func (m *Model) putField(c *canvas, f field) int {
	y := m.h - 1
	c.clear(0, y, m.w-1, y, cBar)
	x := c.put(0, y, f.prefix, cAccRoute, true)
	return c.put(x, y, f.text, cText, false)
}

// promptPrefix は足元の入力欄の頭 (`!` はどのフォルダで走るか・名前の入力はどこに作るか / 何の名前か)。
func (m *Model) promptPrefix() string {
	switch m.prompt.kind {
	case promptCreate:
		return " 新規 " + termwidth.Truncate(m.prompt.target.name, 24, "…") + "/ "
	case promptRename:
		return " 名前の変更 " + termwidth.Truncate(m.prompt.target.name, 24, "…") + " → "
	case promptGoto:
		return " 移動 : "
	case promptShell:
	}
	return " " + termwidth.Truncate(baseName(m.WorkDir()), 24, "…") + " $ "
}

const searchPrefix = " / "

// TakeNotices は溜まった知らせを取り出す。
func (m *Model) TakeNotices() []Notice {
	n := m.notices
	m.notices = nil
	return n
}

// fail は失敗の知らせ (押したキーが効かなかった理由。glogx-ui-guide §9 の ✗ 赤)。
func (m *Model) fail(text string) { m.notices = append(m.notices, Notice{Text: text}) }

func (m *Model) canvasH() int { return max(m.h-1, 1) }

// ---------- 時間 ----------

// Advance は now まで動きを進める。まだ動いているかを返す。
func (m *Model) Advance(now time.Time) bool {
	dt := 0.0
	if !m.lastAdv.IsZero() {
		dt = math.Min(now.Sub(m.lastAdv).Seconds(), 0.05) * speedFactor[m.set.Speed] // 動きの速さは dt に掛ける (spec §4.1)
	}
	m.lastAdv = now
	m.advN++
	m.advClock[m.advN%len(m.advClock)] = m.animClock
	m.animClock += dt
	m.takeBackground()
	m.takeExplode()
	m.takeLoads()
	m.takeFinder()
	m.moving = m.step(dt)
	return m.Animating()
}

// openDirs は root と、開いているフォルダ (git を取る repo を決める)。
func (m *Model) openDirs() []string {
	dirs := []string{m.root.path()}
	var walk func(n *node)
	walk = func(n *node) {
		for _, k := range n.kids {
			if k.dir && k.expanded && k.loaded {
				dirs = append(dirs, k.path())
				walk(k)
			}
		}
	}
	walk(m.root)
	return dirs
}

// startGit は git の取得を頼む (設定の Git が off なら何もしない。取得を始める場所はここだけにする)。
func (m *Model) startGit(force bool) {
	if m.set.Git {
		if m.repoTop == nil {
			m.repoTop = map[string]string{}
		}
		m.git.start(repoTops(m.openDirs(), m.repoTop), m.now(), force)
	}
}

// takeBackground は裏の走査と git の結果を取り込み、見えているフォルダの走査を頼む。
func (m *Model) takeBackground() {
	for _, e := range m.opener.take() {
		m.fail(e)
	}
	if d, ok := m.walker.take(); ok {
		var gone []string
		idx := newTreeIndex(m)
		for k, r := range d {
			if idx.gone(m, k) { // 頼んだ後に消えたフォルダの結果 (取り込むと消えたまま残る。issue 727)
				gone = append(gone, k)
				continue
			}
			m.recs[k] = r
		}
		m.walker.drop(gone)
	}
	if s, ok := m.git.take(); ok { // off でも取り込む (取り込まずに残すと Busy が続き、呼び出し側の tick が止まらない)
		if m.set.Git { // off にする前に始めた取得の結果は捨てる
			m.gitSnap = s
			m.gitGen++
		}
	}
	var open []string
	for _, n := range m.order {
		if !n.dir {
			continue
		}
		// 消えて縮んでいる項目 (ghost) は頼まない (消えたフォルダを数え直し続ける)。
		// 🚨 ghost だけで判定しない: ghost は step の sync で付くので、読み直しで外れた次のフレームはまだ付いておらず、drop した直後に頼み直す
		// (頼み直しは queue の底に残り、最後に消えたフォルダを読んで記録を書き戻す)
		if a := m.anims[n]; !n.detached && (a == nil || !a.ghost) {
			m.walker.request(n.path())
		}
		if n.expanded && n.loaded { // ライブ更新の見張りは今までどおり (畳んで縮んでいる間も見張る)
			open = append(open, n.path())
		}
	}
	m.watch.setDirs(open, m.loadedSig)
	for _, c := range m.watch.take() {
		m.applyChange(c)
	}
}

// loadedSig は木が読み込んだときのフォルダの中身 (ライブ更新の基準)。
func (m *Model) loadedSig(dir string) map[string]entrySig {
	n := m.findNode(dir)
	if n == nil {
		return nil
	}
	sig := make(map[string]entrySig, len(n.kids))
	for _, k := range n.kids {
		sig[k.raw] = entrySig{k.mtime, k.size, k.dir}
	}
	return sig
}

// WatchingChan は今のライブ更新の合図のチャネル (止まっていれば nil。始めはしない)。
// 届いた合図が今のチャネルからのものかを見分けるのに使う (閉じる直前の合図で待ちが 2 本に増えないように)。
func (m *Model) WatchingChan() <-chan struct{} { return m.watch.current() }

// applyChange はライブ更新の 1 件を取り込む: そのフォルダを読み直し、変わった項目から root へ光を昇らせる。
func (m *Model) applyChange(c dirChange) {
	n := m.findNode(c.dir)
	if n == nil {
		return
	}
	m.reloadDir(n)
	m.liveTiles(c.dir, slices.Concat(c.changed, c.removed))
	if slices.Contains(c.changed, ".git") || slices.Contains(c.removed, ".git") {
		m.repoTop = nil // このフォルダで git init した・repo を消した (repo の根の数え直し)
	}
	// 強制にしない: 書き込みの続くフォルダ (ログ) で毎秒 git status が走るのを、3 秒の間隔制限で止める
	m.startGit(false)
	lit := false
	if len(c.changed) > 0 { // 名前を集合にして子を 1 回だけ回す (名前 × 子の 2 重ループは 5 万件が一度に変わると 11.6 秒固まった。issue 733)
		changed := make(map[string]struct{}, len(c.changed))
		for _, name := range c.changed {
			changed[name] = struct{}{}
		}
		for _, k := range n.kids {
			if _, ok := changed[k.raw]; ok && m.visible(k) {
				m.lightUp(k)
				lit = true
			}
		}
	}
	if !lit && c.listing && m.removedVisible(c) {
		m.lightUp(n) // 見える項目が消えたときはフォルダ自身を光らせる
	}
	m.cur = m.liveAncestor(m.cur)
	m.moving = true
}

// dropGoneRecs は dir の配下 (dir 自身を除く) で、読み直した木から消えたフォルダの走査の結果を捨てる。
func (m *Model) dropGoneRecs(dir string) {
	var gone []string
	idx := newTreeIndex(m)
	under := withSep(dir)
	for p := range m.recs {
		if strings.HasPrefix(p, under) && idx.gone(m, p) {
			gone = append(gone, p)
			delete(m.recs, p)
		}
	}
	m.walker.drop(gone)
}

// treeIndex は 1 回の判定の間だけ使う、フォルダごとの「名前 → 子」の表 (初めて要るときに作る)。
// 🚨 キーごとに子を頭から舐めると、子の多いフォルダでキーの数 × 子の数になり、子 4 万件でライブ更新 1 回に約 3 秒 UI が固まった。
type treeIndex struct {
	rootPrefix string // withSep(root) (キーごとに作り直さない)
	byDir      map[*node]map[string]*node
}

func newTreeIndex(m *Model) *treeIndex {
	return &treeIndex{rootPrefix: withSep(m.root.abs), byDir: map[*node]map[string]*node{}}
}

// gone はフォルダ abs が消えたと木から分かるか: root から名前を辿り、読み込み済みのフォルダの子に次の名前が無いか、ファイルなら消えた。
// 🚨 読み込んでいないフォルダに行き着いたら「分からない」(false)。走査の結果は配下の全部のフォルダ (node の無い未展開の子孫も) を持つので、
// node が見つからないことを「消えた」とすると、その結果まで捨てて開くたびに数え直させる。
func (ix *treeIndex) gone(m *Model, abs string) bool {
	rel, ok := strings.CutPrefix(abs, ix.rootPrefix)
	if !ok || rel == "" {
		return false // root の外と root 自身は扱わない
	}
	cur := m.root
	for part := range strings.SplitSeq(rel, string(filepath.Separator)) {
		if !cur.dir || !cur.loaded {
			return false
		}
		byName, ok := ix.byDir[cur]
		if !ok {
			byName = make(map[string]*node, len(cur.kids))
			for _, k := range cur.kids {
				byName[k.raw] = k
			}
			ix.byDir[cur] = byName
		}
		next := byName[part]
		// 辿った先がファイルでも消えた: 走査の結果のキーはフォルダだけで、走査が潜る先は木と同じ readEntries の種別 (lstat) で決めるので、ファイルの node の下には来ない
		// (同じ名前のままフォルダがファイルに変わったときに、フォルダだった頃の記録を捨てる)
		if next == nil || !next.dir {
			return true
		}
		cur = next
	}
	return false
}

// removedVisible は変化に「見える項目が消えた」が含まれるか (隠した dotfile の出入りでフォルダを光らせない)。
func (m *Model) removedVisible(c dirChange) bool {
	for _, name := range c.removed {
		if m.set.ShowHidden || !hiddenName(name) { // 消えた項目は木に無いので経路の例外 (visible) は当たらない
			return true
		}
	}
	return false
}

// findNode は絶対パスの項目 (木に読み込まれていれば。読み込みはしない)。
func (m *Model) findNode(abs string) *node { return m.lookup(abs, nil) }

// lookup は root の中の絶対パスの項目を、名前を 1 段ずつ辿って探す。load が nil でなければ、まだ読んでいないフォルダを
// それで読んでから中を探す。path → node の解決はここだけに置く (root が / のときの区切りを withSep 1 か所で扱う)。
func (m *Model) lookup(abs string, load func(*node)) *node {
	if abs == m.root.abs {
		return m.root
	}
	rel, ok := strings.CutPrefix(abs, withSep(m.root.abs))
	if !ok || rel == "" {
		return nil
	}
	cur := m.root
	for part := range strings.SplitSeq(rel, string(filepath.Separator)) {
		if load != nil && cur.dir && !cur.loaded {
			load(cur)
		}
		var next *node
		for _, k := range cur.kids {
			if k.raw == part {
				next = k
			}
		}
		if next == nil {
			return nil
		}
		cur = next
	}
	return cur
}

var speedFactor = map[string]float64{"slow": 0.5, "normal": 1, "fast": 2, "instant": 1000}

// lightUp は n から root へ、1 段ごとに rippleStep 遅れて光を昇らせる (spec §4.4)。
func (m *Model) lightUp(n *node) {
	if !m.set.Ripples {
		return
	}
	now := m.now()
	k := 0
	for p := n; p != nil; p = p.parent {
		start := now.Add(time.Duration(k) * rippleStep)
		strength := math.Max(math.Pow(0.8, float64(k)), 0.35)
		if old, ok := m.ripples[p]; !ok || old.start.Add(4*rippleStep).Before(now) || start.Before(old.start) {
			m.ripples[p] = ripple{start, math.Max(strength, old.strength)}
		}
		k++
	}
}

// glow は n の今の光り方 (0〜1)。立ち上がり 0.07 秒は線形、その後 0.45 秒の指数で消える (spec §4.4 の pulse)。
func (m *Model) glow(n *node) float64 { return m.glowAt(n, 0) }

// glowAt は n の光の明るさを、時刻を ahead だけ進めて測る (肘は名前より半段先に光る。spec §4.4)。
func (m *Model) glowAt(n *node, ahead time.Duration) float64 {
	r, ok := m.ripples[n]
	if !ok {
		return 0
	}
	t := (m.now().Sub(r.start) + ahead).Seconds()
	switch {
	case t < 0:
		return 0
	case t < 0.07:
		return t / 0.07 * r.strength
	}
	return math.Exp(-(t-0.07)/0.45) * r.strength
}

// heatAge は n の色を決める経過秒 (spec §5.1 の Tree::heat)。フォルダは配下の最新、dotfile を隠している間は
// dotfile でないファイルだけの最新。まだ数えていなければ自分の mtime。
func (m *Model) heatAge(n *node) float64 {
	t := n.mtime
	if n.dir {
		if r, ok := m.recs[n.path()]; ok {
			switch {
			case m.set.ShowHidden && r.newest.After(t):
				t = r.newest
			case !m.set.ShowHidden && !r.vis.IsZero():
				t = r.vis
			}
		}
	}
	return m.now().Sub(t).Seconds()
}

func (m *Model) gitState(n *node) byte { return m.gitSnap.state(n.path(), n.dir) }

func (m *Model) sync(pos map[*node]place) {
	for n := range pos {
		if a, ok := m.anims[n]; ok {
			a.ghost = false
			a.w = m.labelWidth(n)
		}
	}
	// 生まれる順は親が先 (列順) になるよう、深さの浅い順に足す
	var born []*node
	for n := range pos {
		if _, ok := m.anims[n]; !ok {
			born = append(born, n)
		}
	}
	sortByDepth(born)
	m.syncN++
	older := false
	for _, n := range born {
		p := pos[n]
		a := m.reviveAnim(n) // 仮想化で捨てていた子 (virt.go)
		if a == nil {
			a = m.spawnAnim(n, p)
			a.batch = m.syncN
		}
		older = older || a.batch < m.syncN
		n.wasCulled = false
		m.anims[n] = a
		m.order = append(m.order, n)
	}
	if older {
		m.sortOrder()
	}
	m.ghostCulled()
	for n, a := range m.anims {
		if _, ok := pos[n]; !ok && !m.culled(n) {
			a.ghost = true
		}
	}
	m.cullFar(pos)
}

// spawnAnim は新しい項目のアニメ: いちばん近いアニメ中の祖先の右端から湧く (spec §4.2)。
func (m *Model) spawnAnim(n *node, p place) *anim {
	a := &anim{w: m.labelWidth(n), fresh: true}
	a.x.v, a.y.v = m.spawnFrom(n, p)
	if n.parent == nil {
		a.alpha.v = 1
	}
	return a
}

// spawnFrom は n が湧き出す位置 (いちばん近いアニメ中の祖先の右端。祖先が居なければ自分の置き場)。
func (m *Model) spawnFrom(n *node, p place) (x, y float64) {
	if x, y, ok := m.liveAncestorEdge(n); ok {
		return x, y
	}
	return float64(p.x), float64(p.y)
}

// liveAncestorEdge は n のいちばん近い、消えかけでないアニメを持つ祖先の右端 (湧く元・縮む先)。居なければ ok=false。
func (m *Model) liveAncestorEdge(n *node) (x, y float64, ok bool) {
	for anc := n.parent; anc != nil; anc = anc.parent {
		if pa, has := m.anims[anc]; has && !pa.ghost {
			return pa.x.v + float64(pa.w), pa.y.v, true
		}
	}
	return 0, 0, false
}

// sortByDepth は浅い順、同じ深さはパス順 (map の反復順に依らず、描く順を毎回同じにする)。
func sortByDepth(ns []*node) {
	sort.Slice(ns, func(i, j int) bool {
		if di, dj := ns[i].depth(), ns[j].depth(); di != dj {
			return di < dj
		}
		return ns[i].path() < ns[j].path()
	})
}

// ghostTarget は消える項目が縮んでいく先 (いちばん近い生きた祖先の右端)。
func (m *Model) ghostTarget(n *node) (float64, float64) {
	x, y, _ := m.liveAncestorEdge(n) // 居なければ (0, 0)
	return x, y
}

func (m *Model) step(dt float64) bool {
	m.stepN++
	m.inStep = true
	pos := m.layout()
	m.sync(pos)
	m.noteStepVirt()
	m.inStep = false
	moving := false
	snapMove := m.bigShift(pos)
	move := func(tw *tween, target float64, snap bool) bool {
		if snap {
			tw.step(target, moveDur, 0)
			tw.snap()
			return false
		}
		return tw.step(target, moveDur, dt)
	}
	kept := m.order[:0]
	for _, n := range m.order {
		a := m.anims[n]
		if a == nil {
			continue
		}
		if a.ghost {
			if snapMove { // 寄せ切ると消えかけが親の右端の 1 点に重なり、上がってきた行の上に 0.35 秒重ね書きされる。消えるのを待たない
				delete(m.anims, n)
				continue
			}
			tx, ty := m.ghostTarget(n)
			moving = a.alpha.step(0, fadeOutDur, dt) || moving
			moving = move(&a.x, tx, snapMove) || moving
			moving = move(&a.y, ty, snapMove) || moving
			if a.alpha.v <= 0.02 {
				delete(m.anims, n)
				continue
			}
		} else {
			p := pos[n]
			// 湧いたばかりの子は寄せ切る回でも流す: 開いたフォルダの子が親から広がる動きは書き直しが子の範囲で済み、開いた手応えになる
			// (2026-10-26 ユーザー回答「子が湧く動きだけ流す」)。湧く元は sync のときの (寄せる前の) 祖先なので、寄せた後の祖先から湧かせ直す
			// (祖先は order で先に寄せ終わっている)。湧く子が数百でも寄せ切りに戻さない: > で約 200 項目を開き下の兄弟が押し下がる回に
			// 外側へ書いた量は、全部寄せる版 54〜63KB・この版 64KB (隔離した tmux と Terminal.app 相当のクライアント。2026-10-26)。
			// 書き直しを生むのは既存の木の縦のずれで、それは寄せ切っている。戻すなら、湧く子の多い回で差が出る実測を添える
			snap := snapMove && !a.fresh
			if snapMove && a.fresh {
				a.x.v, a.y.v = m.spawnFrom(n, p)
			}
			a.fresh = false
			moving = a.alpha.step(1, fadeInDur, dt) || moving
			moving = move(&a.x, float64(p.x), snap) || moving
			moving = move(&a.y, float64(p.y), snap) || moving
		}
		kept = append(kept, n)
	}
	m.order = compactTail(m.order, kept)
	m.compactAnims()
	now := m.now()
	for n, r := range m.ripples {
		if now.Sub(r.start) > rippleLife {
			delete(m.ripples, n)
		}
	}
	moving = moving || len(m.ripples) > 0
	moving = m.stepBead(pos, dt) || moving
	moving = m.stepPulses(dt) || moving
	m.stepPane()
	// カメラ: カーソルの名前の左端を木の幅 (右のプレビューの欄を除く) の 38% に、選択線を画面の縦の中央に (spec §4.5)
	cp := pos[m.cur]
	if tx := float64(cp.x) - float64(m.treeWidth())*0.38; snapMove { // 縦だけ寄せて横を流すと、飛んでから滑る 2 段の動きになる
		m.camX.step(tx, camDur, 0)
		m.camX.snap()
	} else {
		moving = m.camX.step(tx, camDur, dt) || moving
	}
	moving = m.camY.step(float64(cp.y)-float64(m.canvasH()/2), camDur, dt) || moving
	kt := m.tiles[:0]
	for _, t := range m.tiles {
		target := 1.0
		if t.closing {
			target = 0
		}
		moving = t.open.step(target, popupDur, dt) || moving
		moving = t.sy.step(float64(t.scroll), scrollDur, dt) || moving
		if t.closing && t.open.v <= 0.001 {
			t.stopDiff()
			continue
		}
		kt = append(kt, t)
	}
	m.tiles = compactTail(m.tiles, kt)
	return moving
}

// bigShift は、この回の配置で目標が変わったノードに、縦に 1 歩 (1 行と行間) より大きく動くものがあるか (同期出力の無い端末のときだけ見る)。
// 選択線は y=0 に固定なので (spec §3.1)、子孫を開いた兄弟から隣へ移ると、木のほぼ全部が数行ずつ縦にずれる。流すと 1 行ずれるたびに
// 全部の行が変わり、tmux はそれを外側へほぼ全画面ずつ書き直す (200×50 で 1 フレーム約 7KB、7 行のずれで約 80KB。隔離した tmux で測った)。
// Terminal.app は書きかけのフレームを描くので、その全部が乱れとして見える。寄せ切れば書き直しは 1 回で済む。
// 兄弟へ 1 歩のずれは流す (1 行なら流しても書き直しは 1 回。行間があっても j / k の動きは残す)。その回は全部のノードを寄せ切る (一部だけ寄せると、残りが遅れて滑り、線とずれて見える)。
func (m *Model) bigShift(pos map[*node]place) bool {
	if !m.unsynced {
		return false
	}
	step := float64(1 + m.set.RowSpacing) // layout の stride
	for n, p := range pos {
		a := m.anims[n]
		// 湧いたばかりのノード (目標をまだ持たない) は数えない: 開いたフォルダの子が親から湧く動きは、木が動かなければ流す
		if a == nil || a.ghost || !a.y.init || float64(p.y) == a.y.to {
			continue
		}
		if math.Abs(float64(p.y)-a.y.v) > step {
			return true
		}
	}
	return false
}

// stepBead はカーソルが変わったら、線に沿って光の粒 (ビーズ) を前のカーソルの位置から走らせる (spec §4.3)。
func (m *Model) stepBead(pos map[*node]place, dt float64) bool {
	cx := float64(pos[m.cur].x - 2)
	if m.beadFor != m.cur {
		start := cx - 10
		if a := m.anims[m.beadFor]; a != nil && m.beadFor != nil && math.Round(a.x.v)-2 != cx {
			start = a.x.v - 2
		}
		m.beadFor, m.beadOn = m.cur, true
		// 速さも走り直す: dt が 0 のフレーム (同じ時刻の Advance・描くだけ) は下で速さを更新しないので、前の走りの速さが残り、
		// 尾の長さ (drawBead) がそれまでの経緯で変わる (同じ画面へ同じ操作で来ても、前の走りによって尾が 1 セルずれる)
		m.bead, m.beadVel = tween{v: start}, 0
	}
	if !m.beadOn {
		return false
	}
	prev := m.bead.v
	moving := m.bead.step(cx, beadDur, dt)
	if dt > 0 {
		m.beadVel = (m.bead.v - prev) / dt
	}
	if !moving {
		m.beadOn = false
	}
	return moving
}

// snapAll は動いている途中のものを全部終点へ飛ばす。消えかけの項目と閉じかけのタイルはその場で捨てる。
// キー入力のたびに呼ぶ (初動は速く・終わりはゆっくり・キーが来たら終わりを打ち切って次へ。spec §0.1)。
func (m *Model) snapAll() {
	kept := m.order[:0]
	for _, n := range m.order {
		a := m.anims[n]
		if a == nil {
			continue
		}
		if a.ghost {
			delete(m.anims, n)
			continue
		}
		a.x.snap()
		a.y.snap()
		a.alpha.snap()
		kept = append(kept, n)
	}
	m.order = compactTail(m.order, kept)
	m.camX.snap()
	m.camY.snap()
	m.beadOn = false
	kt := m.tiles[:0]
	for _, t := range m.tiles {
		if t.closing {
			t.stopDiff()
			continue
		}
		t.open.snap()
		t.sy.snap()
		kt = append(kt, t)
	}
	m.tiles = compactTail(m.tiles, kt)
}

// ---------- キー ----------

// HandleKey は 1 打鍵を処理する (キーの表記は bubbletea の KeyPressMsg.String())。入力する文字はキーから推す
// (1 文字のキーはその文字、space は空白)。入力欄に文字を入れる呼び出し側は HandleInput で KeyPressMsg.Text を渡す。
// dupscan:allow intentional 板ごとに返す型 (Action / Result) と受け口が違う 1 行の委譲。lineedit.KeyText で文字を推す約束を、板の口の形に合わせて各板が持つ
func (m *Model) HandleKey(k string) Result {
	return m.HandleInput(k, lineedit.KeyText(k))
}

// HandleInput は 1 打鍵を処理する。text はその打鍵が入力する文字 (KeyPressMsg.Text)。
func (m *Model) HandleInput(k, text string) Result {
	m.snapAll()
	defer func() { m.moving = true }() // 目標が変わったので次の Advance で動き出す
	m.startGit(false)                  // 前回から 3 秒以上たっていれば取り直す (周期のタイマーは張らない)
	if k == "ctrl+c" && !m.search.active && !m.prompt.active && m.ask == nil && !m.finder.active {
		return Quit // どこからでも即終了 (glogx-ui-guide §1)。検索中は検索の取り消し (spec §6.2)・入力欄と確認の板は取り消し
	}
	m.flushLoad() // 読み込みを待っている打鍵の残りを、このキーより先に済ませる (load.go)。ctrl+c は待たせない (q と esc は待つ: タイルや層を閉じるのにも使い、待たないと閉じた後に続きで潜る)
	if m.help {
		m.help = false // キー一覧は ? 以外のキーで閉じるだけ (spec §6.6)。閉じたキーは他の意味を持たない
		return None
	}
	if m.panel.open {
		m.panelKey(k)
		return None
	}
	if m.ask != nil {
		m.askKey(k)
		return None
	}
	if m.finder.active {
		m.finderKey(k, text)
		return None
	}
	if m.search.active {
		m.searchKey(k, text)
		return None
	}
	if m.prompt.active {
		m.promptKey(k, text)
		if m.exec != nil {
			return Exec
		}
		return None
	}
	if m.exploding != nil && k == "esc" {
		m.exploding.cancel()
		m.fail("explode を中断しました")
		return None
	}
	if m.frontTile() != nil {
		m.tileKey(k)
		if m.exec != nil {
			return Exec
		}
		return None
	}
	return m.treeKey(k)
}

func (m *Model) siblings() []*node {
	if m.cur.parent == nil {
		return []*node{m.cur}
	}
	return m.kids(m.cur.parent)
}

// moveSibling は同じ階層 (兄弟) の中で delta だけ動く。端では止まる (spec §0.1: j を押しっぱなしでも潜らない)。
func (m *Model) moveSibling(delta int) {
	if p := m.cur.parent; p != nil && m.isKidOf(p, m.cur) {
		s := m.kids(p)
		m.setCur(s[max(0, min(len(s)-1, m.cur.vidx+delta))]) // 順位は覚え (virt.go) にある。5 万件の兄弟を毎打鍵探さない
	}
}

func (m *Model) setCur(n *node) {
	m.cur = n
	if n.parent != nil {
		n.parent.last = n
	}
}

func (m *Model) halfPage() int { return max(1, m.canvasH()/4) }

// treeKeys は木の画面の動作キー (glogx-ui-guide §2: 画面固有のキーを先に捌き、残りを listnav.MotionOf へ渡す)。
// Space / Tab は treebeard の開閉 (spec §0.1 の「o 以外は treebeard で上書き」)。ctrl+c は HandleInput が先に Quit にする。
// 表にしているのは、Binds (呼び出し側の横断キーに取らせないキー) が同じ表を読むため。
var treeKeys = map[string]func(m *Model) Result{}

func init() {
	bind := func(f func(m *Model) Result, keys ...string) {
		for _, k := range keys {
			treeKeys[k] = f
		}
	}
	do := func(f func(m *Model)) func(m *Model) Result { return func(m *Model) Result { f(m); return None } }
	bind(func(*Model) Result { return Quit }, "q", "esc")
	bind(do((*Model).descend), "l", "right", "ctrl+f", "enter")
	// ctrl+b を ← の別名にするのは glogx-ui-guide §2 の例外 (pro-con のボードと同じ「← が左の列へ動くだけ」の画面)
	// root では root を 1 段上げるだけで、カーソルは元の root に残す (- を押さずに ← で上へ辿れる)。treebeard (spec §6.1) は上げた後に
	// 新しい root へカーソルを移すが、写さない: 木が左へ広がるだけで選んでいた項目から外れ、壊れたように見える (ユーザー回答 2026-10-22)
	bind(do(func(m *Model) {
		if m.cur.parent == nil {
			m.rerootUp()
			return
		}
		m.setCur(m.cur.parent)
	}), "h", "left", "ctrl+b")
	bind(do(func(m *Model) {
		if m.cur.dir && m.requestLoad(m.cur, false) { // 読み終わったら続きで開く (load.go)
			m.cur.expanded = !m.cur.expanded
		}
	}), "space", " ", "tab")
	bind(do(func(m *Model) {
		if m.cur.dir {
			m.cur.expanded = false
		}
	}), "c")
	bind(do((*Model).collapseOthers), "C")
	bind(do((*Model).collapseBelow), "<")
	bind(do((*Model).collapseAll), "Z")
	bind(do((*Model).explode), ">")
	bind(do(func(m *Model) { m.moveSibling(10) }), "J")
	bind(do(func(m *Model) { m.moveSibling(-10) }), "K")
	// ctrl+h は Backspace の別名 (入力欄の tuikit/lineedit と同じ。Backspace を押さずに ctrl+h を使う人がいる)
	bind(do((*Model).rerootUp), "-", "backspace", "ctrl+h")
	bind(do((*Model).startFinder), "/") // root 以下の全部をポップアップで探す (finder.go)
	bind(do((*Model).startSearch), "t") // 開いている木の中を探す (search.go)
	bind(do(func(m *Model) { m.repeatSearch(1) }), "n")
	bind(do(func(m *Model) { m.repeatSearch(-1) }), "N")
	// e はフォルダでもエディタ (spec §0.1)。treebeard の e (explode) にしない: フォルダとファイルで e の意味が分かれる。explode は >
	bind(func(m *Model) Result {
		m.requestEdit(m.cur.path())
		return Exec
	}, "e")
	bind(do(func(m *Model) { m.help = true }), "?")
	bind(do((*Model).startPrompt), "!")
	// a / m / d はファイルの操作 (fileops.go)。a は glogx-ui-guide §2 の「all / 巡回」の例外 (ファイラーの慣習の add)
	bind(do((*Model).startCreate), "a")
	bind(do((*Model).startRename), "m")
	bind(do((*Model).startTrash), "d")
	bind(do((*Model).startGoto), ":") // goto.go (issue 746)
	bind(do((*Model).goHome), "'")
	bind(func(m *Model) Result { m.requestShell(); return Exec }, "s")
	bind(do(func(m *Model) {
		m.set.ShowHidden = !m.set.ShowHidden // 設定の Dotfiles と同じ (保存もする)
		m.applySettings("show_hidden")
	}), ".", "I")
	bind(do(func(m *Model) { m.panel.open, m.help = true, false }), ",")
	bind(do(func(m *Model) {
		m.set.Preview = !m.set.Preview // 設定の Preview pane と同じ (保存もする)
		m.applySettings("preview")
	}), "p")
	bind(do(func(m *Model) { m.opener.open(m.cur.path(), m.cur.name) }), "o")
	bind(do(func(m *Model) { m.opener.reveal(m.cur.path(), m.cur.name) }), "O")
	bind(do(func(m *Model) { m.copyPath(false) }), "y")
	bind(do(func(m *Model) { m.copyPath(true) }), "Y")
	bind(do((*Model).cycleSortBy), "S")
	bind(do((*Model).Refresh), "r") // 開いていたフォルダは保つ (treebeard は配下の展開を失う。spec §5.7 との差)
}

// Binds は key が今の画面で filer の意味を持つか。持つキーは、呼び出し側 (glogx) が自分の横断キーとして取らずに渡す (spec §0.3)。
// 入力欄・設定の板・キー一覧の間は全部のキーを filer が持つ。
func (m *Model) Binds(key string) bool {
	if m.OwnsKeys() || key == "ctrl+c" {
		return true
	}
	_, ok := treeKeys[key]
	return ok || listnav.MotionOf(key) != listnav.None
}

func (m *Model) treeKey(k string) Result {
	if f, ok := treeKeys[k]; ok {
		return f(m)
	}
	switch listnav.MotionOf(k) {
	case listnav.Down:
		m.moveSibling(1)
	case listnav.Up:
		m.moveSibling(-1)
	case listnav.HalfDown:
		m.moveSibling(m.halfPage())
	case listnav.HalfUp:
		m.moveSibling(-m.halfPage())
	case listnav.Top:
		m.setCur(m.siblings()[0])
	case listnav.Bottom:
		s := m.siblings()
		m.setCur(s[len(s)-1])
	case listnav.None:
	}
	return None
}

func (m *Model) ensureLoaded(n *node) {
	if n.dir && !n.loaded {
		n.load()
		if n.readErr != nil {
			m.fail("読めません: " + n.name)
		}
	}
}

// descend はフォルダなら開いて潜り (最後にいた子か先頭へ)、ファイルならタイルを開く。
func (m *Model) descend() {
	if !m.cur.dir {
		m.openTile(m.cur, m.cursorRect())
		return
	}
	if !m.requestLoad(m.cur, true) {
		return // 読み終わったら続きで潜る (load.go)
	}
	m.descendLoaded()
}

// descendLoaded は読み込み済みのカーソルのフォルダを開いて潜る (見える子が無ければ何もしない)。
func (m *Model) descendLoaded() {
	ks := m.kids(m.cur)
	if len(ks) == 0 {
		return
	}
	m.cur.expanded = true
	next := m.cur.last
	if !m.isKidOf(m.cur, next) {
		next = ks[0]
	}
	m.setCur(next)
}

// collapseBelow はカーソルのフォルダと配下を全部畳む (<。ファイルの上では親のフォルダが対象で、カーソルも親へ移す)。
// c と違って配下の開閉を覚えない (次に開いたときは 1 段だけ開く)。対象に掛かる explode は止める (終わった後に開き直さない)。
func (m *Model) collapseBelow() {
	t := m.cur
	if !t.dir {
		t = t.parent // root はフォルダなので、ファイルには必ず親がいる
		m.setCur(t)
	}
	if j := m.exploding; j != nil && (under(j.target, t.abs) || under(t.abs, j.target)) {
		j.cancel()
		m.fail("explode を中断しました")
	}
	foldTree(t)
}

// foldTree は n と配下のフォルダを全部畳む (配下の開閉を覚えない)。
func foldTree(n *node) {
	n.expanded = false
	for _, k := range n.kids {
		if k.dir {
			foldTree(k)
		}
	}
}

// collapseOthers はカーソルの祖先以外を全部畳む (カーソル自身も畳む。treebeard の C。spec §6.1・§10)。
func (m *Model) collapseOthers() {
	var walk func(n *node)
	walk = func(n *node) {
		if n.dir && (!m.onPath(n) || n == m.cur) {
			n.expanded = false
		}
		for _, k := range n.kids {
			walk(k)
		}
	}
	walk(m.root)
	m.root.expanded = true
}

// collapseAll は root 以外を全部畳み、カーソルを経路の root 直下の項目へ移す (Z。treebeard に無い。2026-10-26 ユーザー依頼
// 「開いた node をリセット」)。C と違いカーソルまでの経路も畳む。走っている explode は木のどこかを開き直すので止める。
func (m *Model) collapseAll() {
	if j := m.exploding; j != nil { // < と違い対象で絞らない: root は上にしか付け替わらないので、走っている explode は必ず root の配下を開く
		j.cancel()
		m.fail("explode を中断しました")
	}
	top := m.cur
	for top.parent != nil && top.parent != m.root {
		top = top.parent
	}
	foldTree(m.root)
	m.root.expanded = true
	if ks := m.kids(m.root); top == m.root && len(ks) > 0 { // カーソルが root の上に居るなら先頭の子へ
		top = ks[0]
	}
	m.setCur(top)
}

// rerootUp は root の親を新しい root にする (- / Backspace / root での ←。spec §5.7)。上がれなかったら理由を知らせる。
func (m *Model) rerootUp() {
	old := m.root
	parentPath := filepath.Dir(old.path())
	if parentPath == old.path() {
		m.fail("これ以上 上はありません (/ です)")
		return
	}
	// 🚨 区切りの位置で切らない (`/Users` の区切りは 0 文字目で、> 0 の判定だと / へ上がれず黙った。再現 2026-10-09)
	nr, err := newRoot(parentPath)
	if err != nil {
		m.fail("1 段上へ行けません: " + termsafeLine(err.Error())) // エラーに祖先のパスが入る
		return
	}
	// 新しい root の子のうち旧 root と同じ名前の項目を旧 root で置き換える (開いた状態とアニメを保つ)
	found := false
	for i, k := range nr.kids {
		if k.raw == baseName(old.raw) {
			old.setRaw(k.raw) // abs は変わらない (同じフォルダ)
			old.parent = nr
			old.mtime, old.size = k.mtime, k.size // 新しい親は k の値で並べた。旧 root の値は開いたときのままなので写す (reload と同じ。issue 720 の敵対レビュー)
			nr.kids[i] = old
			found = true
		}
	}
	if !found {
		// 親の中に見つからない (消えた / 読めない) なら付け替えない。付け替えると旧 root が孤児になり、カーソルが木の外へ出る
		m.fail("1 段上へ行けません: " + old.name + " が親の中に見つかりません")
		return
	}
	nr.last = old
	m.root = nr
}

func baseName(p string) string {
	if i := strings.LastIndexByte(p, '/'); i >= 0 {
		return p[i+1:]
	}
	return p
}

// bottomLoadLines は G で 1 回に読み足す行数の上限。
const bottomLoadLines = 20000

// ---------- 描画 ----------

// View は今の画面 (w×h、最下行はステータスバー) を行ごとに返す。
func (m *Model) View() []string {
	if m.w <= 0 || m.h <= 0 {
		return nil
	}
	return m.draw().lines()
}

func (m *Model) draw() *canvas {
	if m.cv == nil || m.cv.w != m.w || m.cv.h != m.h {
		m.cv = newCanvas(m.w, m.h)
	} else {
		m.cv.reset()
	}
	c := m.cv
	ch := m.canvasH()
	ox, oy := int(math.Round(m.camX.v)), int(math.Round(m.camY.v))
	pos := m.layout()
	m.realizeVirtual(pos)
	now := m.nowBuf.take(len(m.order))
	for _, n := range m.order {
		if a := m.anims[n]; a != nil && !a.ghost && a.alpha.v > 0.05 {
			now[n] = [2]int{int(math.Round(a.x.v)), int(math.Round(a.y.v))}
		}
	}
	m.collectDrawn(now)
	// カーソル: 名前の背景を glogx のカーソル色で塗るだけ (spec §0.1)
	if p, ok := now[m.cur]; ok && p[1]-oy < ch {
		c.fillBg(p[0]-1-ox, p[1]-oy, p[0]+m.cur.labelCells()-ox, p[1]-oy, cCursorBg)
	}
	m.drawLines(c, now, ox, oy, ch)
	m.drawNames(c, pos, ox, oy, ch)
	m.drawBead(c, ox, oy, ch)
	m.drawPane(c, ch)
	for i, t := range m.tiles {
		front := i == len(m.tiles)-1
		p := math.Max(0, math.Min(1, t.open.v))
		r := lerpRect(t.from, slotRect(t.slot, m.w, ch), p)
		if front {
			c.dim(r, 0.55*p)
		}
		m.drawTile(c, t, r, front, p)
	}
	m.statusBar(c)
	if m.search.active {
		m.searchBar(c)
	}
	if m.prompt.active {
		m.promptBar(c)
	}
	if m.help {
		m.drawHelp(c)
	}
	if m.panel.open {
		m.drawPanel(c)
	}
	if m.ask != nil {
		m.drawAsk(c)
	}
	if m.finder.active {
		m.drawFinder(c)
	}
	return c
}

// drawBead はカーソルの行を走る光の粒。頭が明るく、尾は速さに応じて伸びる。文字の上だけを光らせる (spec §4.3)。
func (m *Model) drawBead(c *canvas, ox, oy, ch int) {
	a := m.anims[m.cur]
	if !m.beadOn || a == nil {
		return
	}
	y := int(math.Round(a.y.v)) - oy
	if y < 0 || y >= ch {
		return
	}
	head := int(math.Round(m.bead.v)) - ox
	dir := 1
	if m.beadVel >= 0 {
		dir = -1 // 尾は進む向きの後ろ
	}
	tail := int(math.Max(1, math.Min(12, math.Abs(m.beadVel)*0.05)))
	for i := 0; i <= tail; i++ {
		p := c.at(head+dir*i, y)
		if p == nil || p.s == " " || p.cont {
			continue
		}
		p.fg = mix(cAccRoute, cFlash, 1-float64(i)/float64(tail+1))
		if i == 0 {
			p.bg = mix(cBg, cAccRoute, 0.35)
		}
	}
}

func (m *Model) drawLines(c *canvas, now map[*node][2]int, ox, oy, ch int) {
	// 前のフレームのセル (と線の持ち主の node) は take が手放す。見込みは前のフレームの数 (大きな画面から戻ると作り直す)
	grid := m.linesInto(m.gridBuf.take(m.gridLast), now, oy, oy+ch-1)
	pulses := m.pulseHeads(grid, now)
	m.gridBuf.fit(len(grid))
	m.gridLast = len(grid)
	for k, lc := range grid {
		x, y := k[0]-ox, k[1]-oy
		if y >= ch {
			continue
		}
		p := c.at(x, y)
		if p == nil {
			continue
		}
		sap := heat(m.heatAge(lc.owner))
		var col rgb
		switch lc.emph {
		case emRoute:
			col = mix(cAccRoute, sap, 0.18)
		case emActive:
			col = mix(cAccAct, sap, 0.42)
		case emDim:
			col = mix(cAccDim, mix(sap, cBg, 0.55), 0.35)
		}
		if lc.routeRun { // 縦棒は光らせない: 光は桁で決まるので、縦棒ごと光ると縦の帯が瞬く
			col = pulses.light(p, k[0], col)
		}
		p.s, p.fg = glyph(m.set.Lines, lc), col
	}
	m.drawRippleElbows(c, grid, now, ox, oy, ch)
}

// drawRippleElbows は光っている項目から親への肘を、名前より半段先の明るさで光らせる (spec §4.4 の肘)。
// 範囲は親のラベルの右端から子の手前まで・親の行から子の行までで、その中の親の行・子の行・縦の成分を持つ線のセル。
func (m *Model) drawRippleElbows(c *canvas, grid lineGrid, now map[*node][2]int, ox, oy, ch int) {
	rows := min(ch, c.h)
	var bands map[[2]int]*elbowBand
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
		// 画面に見えている行と桁に切ってから回す: 外のセルは c.at が捨てる。切らないと、巨大なフォルダの子が一斉に光ったとき
		// (touch * / unzip) i 番目の子が i 行を回し、1 フレームが子の数の 2 乗の map 参照になる (3000 件で 1 フレーム 150ms)
		x0, x1 := max(pp[0]+m.labelWidth(n.parent), ox), min(np[0]-1, ox+c.w-1)
		y0, y1 := max(min(pp[1], np[1]), oy), min(max(pp[1], np[1]), oy+rows-1)
		if x0 > x1 || y0 > y1 {
			continue
		}
		// 格子をセルごとに引くのは桁の範囲と行の組ごとに 1 回にする: 同じ親の子は同じ桁の範囲を使い、画面の外まで続く兄弟は
		// 見えている行を全部回すので、子ごとに引くと 1 フレームが「光った子の数 × 画面の行 × 桁」の map 参照になる
		b := bands[[2]int{x0, x1}]
		if b == nil {
			if bands == nil {
				bands = map[[2]int]*elbowBand{}
			}
			b = newElbowBand(rows)
			bands[[2]int{x0, x1}] = b
		}
		t := 0.9 * g
		for y := y0; y <= y1; y++ {
			ends := y == pp[1] || y == np[1]
			for _, e := range b.row(c, grid, x0, x1, ox, oy, y) {
				if ends || e.vert {
					e.p.fg = mix(e.p.fg, cRipple, t)
				}
			}
		}
	}
}

// elbowCell は肘の光が通りうる線のセル (画面のセルと、縦の成分を持つか)。
type elbowCell struct {
	p    *cell
	vert bool
}

// elbowBand は 1 つの桁の範囲にある線のセルを、画面の行ごとに覚えたもの (1 フレームの間だけ)。
// 行は使うときに引く: 親がばらばらの光 (桁の範囲を共有しない) で、使わない行まで引かない。
type elbowBand struct {
	start, end []int // 行ごとの cells の範囲 (まだ引いていない行は start が負)
	cells      []elbowCell
}

func newElbowBand(rows int) *elbowBand {
	b := &elbowBand{start: make([]int, 2*rows)}
	b.start, b.end = b.start[:rows], b.start[rows:]
	for i := range b.start {
		b.start[i] = -1
	}
	return b
}

// row は y の行の、桁 x0〜x1 にある線のセル。
func (b *elbowBand) row(c *canvas, grid lineGrid, x0, x1, ox, oy, y int) []elbowCell {
	r := y - oy
	if b.start[r] < 0 {
		b.start[r] = len(b.cells)
		for x := x0; x <= x1; x++ {
			lc, ok := grid[[2]int{x, y}]
			if !ok {
				continue
			}
			if p := c.at(x-ox, r); p != nil {
				b.cells = append(b.cells, elbowCell{p, lc.mask&(dirUp|dirDown) != 0})
			}
		}
		b.end[r] = len(b.cells)
	}
	return b.cells[b.start[r]:b.end[r]]
}

func (m *Model) drawNames(c *canvas, pos map[*node]place, ox, oy, ch int) {
	q := "" // 検索の一致を色付けする語。検索中だけ (String は毎回確保するので、項目ごとに呼ばない)
	if m.search.active {
		q = m.search.line.String()
	}
	for pass := range 2 { // 消えかけの項目を先に、生きている項目を後に描く
		for _, n := range m.order {
			a := m.anims[n]
			if a == nil || (pass == 0) != a.ghost {
				continue
			}
			x, y := int(math.Round(a.x.v))-ox, int(math.Round(a.y.v))-oy
			if y < 0 || y >= ch {
				continue
			}
			base := heat(m.heatAge(n))
			st := m.gitState(n)
			switch {
			case m.onPath(n):
				base = cRouteTxt
			case st == gitIgn && m.set.DimIgnored:
				// ignored は灰色に沈める (spec §1.4 の ignored_shade)
				base = mix(mix(cBg, cIgnored, 0.1+0.08*float64(m.set.DimFloor)), base, 0.12)
			case pos[n].active:
			default:
				base = mix(base, cBg, 0.08*float64(10-m.set.FocusDim)) // 選択線から外れた枝 (spec §1.4 の off_line)
			}
			fg := mix(cBg, base, a.alpha.v)
			if g := m.glow(n); g > 0.02 {
				fg = mix(fg, cRipple, g)
				if n != m.cur {
					c.fillBg(x, y, x+a.w-1, y, mix(cBg, cRippleBg, g*a.alpha.v))
				}
			}
			nx := c.put(x, y, n.label(), fg, n.dir || m.onPath(n))
			if n.dir {
				c.put(nx, y, "/", mix(cBg, fg, 0.55), false) // フォルダの印 (ls -F と同じ。名前より薄く)
			}
			if d := m.details(n); d != "" {
				c.put(x+m.nameWidth(n)+2, y, d, mix(cBg, base, a.alpha.v*0.5), false) // 列の中で右揃え・薄く (spec §3.4)
			}
			if q != "" && m.search.hit[n] {
				if r, spans := fuzzy(n.name, q); r < rankNone {
					lw := n.labelCells()
					for _, sp := range spans {
						for k := widthOf(n.name[:sp[0]]); k < widthOf(n.name[:sp[1]]) && k < lw; k++ {
							if p := c.at(x+k, y); p != nil {
								p.fg, p.bg, p.bold = cFlash, cMatchBg, true
							}
						}
					}
				}
			}
			if a.ghost {
				continue
			}
			bx := x + a.w + 1
			switch {
			case n.dir && (!n.expanded || !m.hasKids(n)):
				// 右へ線が出ていないフォルダ (閉じている・空・中身が全部隠れている) には常に芽を付ける (ファイルと見分けるため。
				// ユーザー回答 2026-10-09。treebeard は中身のある閉じたフォルダだけ)。開いて線が出ていれば、その線が印になる。
				// 芽は、配下にいちばん重い git の変更があればその色 (spec §2.2)
				bud := mix(cBg, base, a.alpha.v*0.55)
				if gitRank(st) > 0 {
					bud = mix(cBg, gitColor[st], a.alpha.v)
				}
				c.put(bx, y, "›", bud, false)
			case !n.dir && gitRank(st) > 0:
				c.put(bx, y, string(st), mix(cBg, gitColor[st], a.alpha.v), true)
			}
		}
	}
}

func human(n int64) string {
	switch {
	case n < 1024:
		return fmt.Sprintf("%d B", n)
	case n < 1<<20:
		return fmt.Sprintf("%.1f KB", float64(n)/1024)
	case n < 1<<30:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	}
	return fmt.Sprintf("%.1f GB", float64(n)/(1<<30))
}

func ago(s float64) string {
	switch {
	case s < 60:
		return fmt.Sprintf("%ds ago", int(s))
	case s < 3600:
		return fmt.Sprintf("%dm ago", int(s/60))
	case s < 86400:
		return fmt.Sprintf("%dh ago", int(s/3600))
	case s < 365*86400:
		return fmt.Sprintf("%dd ago", int(s/86400))
	}
	return fmt.Sprintf("%.1fy ago", s/(365*86400))
}

type seg struct {
	s    string
	c    rgb
	bold bool
}

// statusBar は最下行 (spec §3.4)。左にパンくず、右に件数・大きさ・熱の点と経過時間・凡例・キーの案内。
func (m *Model) statusBar(c *canvas) {
	y := m.h - 1
	c.clear(0, y, m.w-1, y, cBar)
	var chain []*node
	for n := m.cur; n != nil; n = n.parent {
		chain = append([]*node{n}, chain...)
	}
	age := m.heatAge(m.cur)
	meta := human(m.cur.size)
	partial := ""
	if m.cur.dir {
		meta = "folder"
		if m.cur.loaded {
			meta = fmt.Sprintf("%d items", len(m.kids(m.cur)))
		}
		if r, ok := m.recs[m.cur.path()]; ok {
			meta += " · " + human(r.bytes)
			if !r.complete {
				meta += "+" // 走査の上限で打ち切った (spec §3.4)
				partial = " (partial)"
			}
		}
	}
	var right []seg
	if b := m.gitSnap.branchFor(m.cur.path()); b != "" { // カーソルの属する repo のブランチ
		right = append(right, seg{"⎇ ", cAccRoute, false}, seg{b + " · ", cText, false})
		if st := m.gitState(m.cur); st != gitNone {
			col := cMuted
			if c, ok := gitColor[st]; ok {
				col = c
			}
			right = append(right, seg{gitWord(st) + " · ", col, false})
		}
	}
	right = append(right, seg{meta + " · ", cMuted, false}, seg{"● ", heat(age), false}, seg{ago(age) + partial, cText, false}, seg{"   ", cMuted, false})
	legend := append(make([]seg, 0, 1+len(ember)+1), seg{"now ", cMuted, false})
	for _, st := range ember {
		legend = append(legend, seg{"▮", st.c, false})
	}
	legend = append(legend, seg{" old   ", cMuted, false})
	hints := []seg{{"!", cAccRoute, true}, {" cmd  ", cMuted, false}, {"s", cAccRoute, true}, {" shell  ", cMuted, false},
		{"/", cAccRoute, true}, {" find  ", cMuted, false}, {"?", cAccRoute, true}, {" keys  ", cMuted, false}, {"q", cAccRoute, true}, {" " + m.quitWord() + " ", cMuted, false}}
	if m.frontTile() != nil {
		hints = []seg{{"tab", cAccRoute, true}, {" link  ", cMuted, false}, {"e", cAccRoute, true}, {" edit  ", cMuted, false}, {"q", cAccRoute, true}, {" close ", cMuted, false}}
	}
	segW := func(ss []seg) int {
		w := 0
		for _, s := range ss {
			w += widthOf(s.s)
		}
		return w
	}
	crumbW := 1
	for i, n := range chain {
		if i > 0 {
			crumbW += 3
		}
		crumbW += widthOf(n.name)
	}
	// 幅が足りなければ凡例から落とす。抜ける手段 (q) は残す (glogx-ui-guide §5)
	if len(m.loads) > 0 {
		right = append([]seg{{spinnerFrame(m.now()) + " ", cAccRoute, false}, {"reading " + m.loads[len(m.loads)-1].n.name + " · ", cText, false}}, right...)
	}
	if m.exploding != nil {
		right = append([]seg{{spinnerFrame(m.now()) + " ", cAccRoute, false}, {"exploding · " + itoa(m.exploding.count()) + " folders · ", cText, false},
			{"esc", cAccRoute, true}, {" stops · ", cMuted, false}}, right...)
	}
	if !m.set.Legend {
		legend = nil
	}
	all := append(append(append([]seg{}, right...), legend...), hints...)
	if crumbW+2+segW(all) > m.w {
		all = append(append([]seg{}, right...), hints...)
	}
	if crumbW+2+segW(all) > m.w {
		all = hints
	}
	x := c.put(0, y, " ", cMuted, false)
	room := m.w - segW(all) - 2
	for i, n := range chain {
		if x >= room {
			break
		}
		if i > 0 {
			x = c.put(x, y, " › ", cAccAct, false)
		}
		col, bold := cMuted, false
		if i == len(chain)-1 {
			col, bold = cText, true
		}
		x = c.put(x, y, termwidth.Truncate(n.name, max(room-x, 1), "…"), col, bold)
	}
	rx := m.w - segW(all)
	for _, s := range all {
		rx = c.put(rx, y, s.s, s.c, s.bold)
	}
}

func widthOf(s string) int { return termwidth.Of(s) }

func decodeRune(s string) (rune, int) { return utf8.DecodeRuneInString(s) }

func itoa(n int) string { return strconv.Itoa(n) }

// spinnerFrame は 80ms ごとに進む点字のスピナー (spec §2.2)。
func spinnerFrame(now time.Time) string { return spinner.At(now, 80*time.Millisecond) }

// searchBar は検索中の最下行 (spec §3.4 の検索行。キーは t)。
func (m *Model) searchBar(c *canvas) {
	f, _ := m.inputField()
	y, x := m.h-1, m.putField(c, f)
	q := m.search.line.String()
	switch {
	case q == "":
		c.put(x+1, y, "  tab 移動 · ↑↓ 履歴 · enter 留まる · esc 戻る", cMuted, false)
	case len(m.search.matches) == 0:
		x = c.put(x+1, y, "  no match", cDot, false)
		c.put(x, y, "  esc 戻る", cMuted, false)
	default:
		x = c.put(x+1, y, "  "+itoa(m.search.at+1)+"/"+itoa(len(m.search.matches)), cAccRoute, false)
		c.put(x, y, "  tab 移動 · ↑↓ 履歴 · enter 留まる · esc 戻る", cMuted, false)
	}
}

// promptBar は足元の入力欄の最下行 (`!` は spec §3.4 の ! プロンプト行。a / m の名前の入力と `:` のパスも同じ欄)。
func (m *Model) promptBar(c *canvas) {
	f, _ := m.inputField()
	y, x := m.h-1, m.putField(c, f)
	hint := "  enter 実行 · esc 取り消し · $f = 選んだパス"
	switch m.prompt.kind {
	case promptCreate:
		hint = "  enter 作る (末尾 / でフォルダ) · esc 取り消し"
	case promptRename:
		hint = "  enter 変える · esc 取り消し"
	case promptGoto:
		hint = "  enter 移動 (相対は root から · ~ 可) · esc 取り消し"
	case promptShell:
	}
	c.put(x+1, y, hint, cMuted, false)
}

// details は名前の後ろに出す詳細 (設定の Name details。spec §3.2)。出さないなら ""。
func (m *Model) details(n *node) string {
	if m.set.Details == "off" || m.set.Details == "" {
		return ""
	}
	age := shortAge(m.now().Sub(n.mtime).Seconds())
	size := ""
	if n.dir {
		if r, ok := m.recs[n.path()]; ok {
			size = shortSize(r.bytes)
		}
	} else {
		size = shortSize(n.size)
	}
	switch m.set.Details {
	case "age":
		return pad4(age)
	case "size":
		return pad4(size)
	}
	return pad4(age) + " · " + pad4(size) // 幅を揃える (フォルダの大きさは数え終わるまで空)
}

// pad4 は詳細の 1 つを幅 4 の右揃えにする (spec §3.4 の `{age:>4}`)。
func pad4(s string) string { return termwidth.PadSpaces(max(0, 4-widthOf(s))) + s }

func (m *Model) detailsWidth() int {
	switch m.set.Details {
	case "age", "size":
		return 4
	case "both":
		return 11
	}
	return 0
}

// shortAge は now 5m 3h 2d 4w 8mo 3y (spec §3.2)。
func shortAge(s float64) string {
	switch {
	case s < 60:
		return "now"
	case s < 3600:
		return itoa(int(s/60)) + "m"
	case s < 86400:
		return itoa(int(s/3600)) + "h"
	case s < 7*86400:
		return itoa(int(s/86400)) + "d"
	case s < 30*86400:
		return itoa(int(s/(7*86400))) + "w"
	case s < 365*86400:
		return itoa(int(s/(30*86400))) + "mo"
	}
	return itoa(int(s/(365*86400))) + "y"
}

// shortSize は 980B 4.2K 12M 1.3G (4 桁以内。spec §3.2)。
func shortSize(n int64) string {
	units := []string{"B", "K", "M", "G", "T"}
	v := float64(max(n, 0))
	for i := range units {
		s := strconv.FormatFloat(v, 'f', 1, 64) + units[i]
		if i == 0 || v >= 9.95 {
			s = itoa(int(v+0.5)) + units[i]
		}
		// 丸めた結果が幅 4 を超えたら次の単位へ (境目を数で決めると 1000K・10.0K の取りこぼしが出た。レビューで再現 2026-10-09)
		if len(s) <= 4 || i == len(units)-1 {
			return s
		}
		v /= 1024
	}
	return ""
}
