package filer

import (
	"cmp"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/jiikko/dotfiles/src/termsafe"
	"github.com/jiikko/dotfiles/src/tuikit/termwidth"
)

// node は木の 1 項目。フォルダの中身は開いたときに初めて読む。
//
// 🚨 symlink は辿らない (lstat)。ディレクトリへの symlink は展開できない項目として扱う
// (treebeard と同じ。spec §5.1・§10)。辿ると循環と、root の外への走査が起きる。
type node struct {
	name     string // 表示に使う前に termsafe を通した名前
	raw      string // ディスク上の名前 (パスの組み立てに使う)
	lower    string // raw を小文字にしたもの (名前順の比較のたびに作り直さない。2 万件の並べ替えの大半が ToLower の確保だった)
	abs      string // 絶対パス。作るときに 1 回だけ組み立てる (毎フレーム熱と git を引くので、親をたどって連結すると確保が増える)
	dir      bool
	parent   *node
	kids     []*node
	loaded   bool
	readErr  error
	expanded bool
	last     *node // 最後にカーソルがあった子 (潜ったときに戻る先)
	mtime    time.Time
	size     int64
	// 表示の名前と幅の覚え (label / labelCells)。名前は作ったときに決まり、変わるのは列の最大幅 (labelMax。設定) だけなので、
	// 覚えたときの labelMax と組で持つ。配置と描画は全ノードの幅を毎 tick 引く (5 万件のフォルダの layout で 3.6 → 3.1 ms)
	labMax int
	lab    string
	labW   int
	// 見せる子の覚えと、親の覚えの中での自分の順位 (virt.go)。kidsVer は kids を並べ直した・読み直したら増やす
	kidsVer  int
	vis      *visKids
	vidx     int
	vgen     uint64
	freshGen uint64 // 親の覚えを作り直したときに新しく現れた子なら、その gen
	pvidx    int    // 親の覚えを作り直す前の順位 (pgen の覚えでの順位。前の目標の位置を出す)
	pgen     uint64
	// 子のブロックの配置の記録 (virt.go)。geo は今の layout、geoPrev はその前の layout のもの
	geo, geoPrev blockGeo
	// geoStep は step (アニメを進める) の layout の置き方、geoStepPrev はその前の step のもの。アニメの状態はこの置き方で進んでいる
	geoStep, geoStepPrev blockGeo
	openHold             holdClock // 子のブロックが現れた / 兄弟のずれ方がばらばらになる変化があった時 (全部を動かす期間の起点)
	virtSeq              int       // 最後に仮想化した layout の通し番号
	wasCulled            bool      // 画面から遠いのでアニメを捨てた (次に配置したとき、湧かせずに前の位置から動かす)
	culledBatch          int       // 捨てたアニメの batch (戻すときに描く順を保つ)
	// detached は自分か祖先が reload で親の kids から外れた。外れた node は使い直さないので戻らない。
	// 木から外れた node の全部ではない (root の差し替えで捨てる node には付けない。どれも描く項目 m.order に入らない)。
	// 毎フレームの判定 (裏の走査を頼むか) に使う。inTree は親の kids を舐めるので、m.order の全部に毎フレーム当てると重い
	detached bool
}

func (n *node) path() string { return n.abs }

func (n *node) depth() int {
	d := 0
	for p := n.parent; p != nil; p = p.parent {
		d++
	}
	return d
}

func (n *node) hidden() bool { return hiddenName(n.raw) }

// hiddenName は dotfile の名前か (隠す設定の対象)。名前で判定する所 (裏の走査・explode・消えた項目) はここを通す。
func hiddenName(name string) bool { return strings.HasPrefix(name, ".") }

// 表示と並びの設定 (設定の板の Column width と ORDER)。applyGlobals が書き込む。
// 🚨 配色 (theme.go) と同じく UI の 1 本の goroutine だけが読み書きする。
var (
	labelMax = 28 // 列の最大幅 (spec §3.2 の max_name 既定 28)
	order    = sortOrder{natural: true, by: "name"}
)

// sortOrder は並べ方 (設定の板の ORDER: Folders first / Natural sort / Sort by / Reverse)。
type sortOrder struct {
	foldersFirst, natural, reverse bool
	by                             string // name / modified (新しい順) / size (大きい順)
}

// less は a を b より上に置くか。Folders first は Reverse の外 (フォルダは常に上)。modified / size で同じなら名前で決める。
// フォルダは自身の値で比べる: modified はフォルダの mtime、size ではフォルダの大きさに意味が無いので 0 (フォルダどうしは名前順)。
// 裏の走査 (walk.go) の結果は使わない: 走査は配置されたフォルダにしか頼まず、巨大なフォルダで並びが揺れる。
func (o sortOrder) less(a, b *node) bool {
	if o.foldersFirst && a.dir != b.dir {
		return a.dir
	}
	c := 0
	switch o.by {
	case "modified":
		c = b.mtime.Compare(a.mtime) // 新しい方が上
	case "size":
		c = cmp.Compare(sizeKey(b), sizeKey(a)) // 大きい方が上
	}
	if c == 0 {
		c = cmpName(a.lower, b.lower, a.raw, b.raw, o.natural)
	}
	if o.reverse {
		c = -c
	}
	return c < 0
}

func sizeKey(n *node) int64 {
	if n.dir {
		return 0
	}
	return n.size
}

func (n *node) label() string {
	n.cacheLabel()
	return n.lab
}

// labelCells は label の表示幅。
func (n *node) labelCells() int {
	n.cacheLabel()
	return n.labW
}

func (n *node) cacheLabel() {
	if n.labMax == labelMax && n.lab != "" {
		return
	}
	n.labMax, n.lab = labelMax, n.name
	if n.labW = termwidth.Of(n.name); n.labW > labelMax {
		n.lab = termwidth.Truncate(n.name, labelMax, "…")
		n.labW = termwidth.Of(n.lab)
	}
}

func newNode(raw string, info os.FileInfo, parent *node) *node {
	var a entryAttr
	if info != nil {
		a = attrOf(info)
	}
	return newNodeAttr(raw, a, parent)
}

// newNodeAttr は属性 (項目そのものの lstat の値) から作る。
func newNodeAttr(raw string, a entryAttr, parent *node) *node {
	n := &node{abs: raw, name: termsafe.PlainLine(raw), parent: parent, dir: a.dir, mtime: a.mtime, size: a.size}
	n.setRaw(raw)
	if parent != nil {
		n.abs = filepath.Join(parent.abs, raw)
	}
	return n
}

// setRaw はディスク上の名前を書き換える (名前順の比較に使う小文字の名前も一緒に。raw だけを書くと並べ替えで食い違う)。
func (n *node) setRaw(raw string) {
	n.raw, n.lower = raw, strings.ToLower(raw) //nolint:gocritic // raw を書く唯一の場所 (gorules の rawViaSetRaw)
}

// newRoot は path を root にした木を作る。root は最初から開いておく。
func newRoot(path string) (*node, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	// root だけは symlink を辿る (macOS の /tmp /var /etc は symlink。辿らないと root が「ファイル」になり木が空になる)
	info, err := os.Stat(abs)
	if err != nil {
		return nil, err
	}
	n := newNode(abs, info, nil)
	n.name = termsafe.PlainLine(filepath.Base(abs))
	n.load()
	n.expanded = true
	return n, nil
}

// load はフォルダの中身を読む (1 段だけ)。失敗は readErr に残し、空のフォルダとして扱う。
func (n *node) load() {
	if !n.dir {
		return
	}
	kids, err := readKids(n, readEntries, order)
	n.setKids(kids, err)
}

// readKids は dir の中身を読み、子のノードを作って o で並べる。木には付けない (setKids が付ける)。
// 裏の goroutine からも呼ぶ (load.go): 触るのは新しく作るノードと dir.abs (作った後に書き換わらない) だけ。read と o は呼び出し側が渡す。
func readKids(dir *node, read func(string) ([]dirEntry, error), o sortOrder) ([]*node, error) {
	ents, err := read(dir.abs) // 属性は項目そのもの (lstat。symlink を辿らない)
	if err != nil {
		return nil, err
	}
	kids := make([]*node, 0, len(ents))
	for _, e := range ents {
		kids = append(kids, newNodeAttr(e.name, e.entryAttr, dir))
	}
	sortKids(kids, o)
	return kids, nil
}

// setKids は読んだ子を木に付ける (読み込み済みにする)。失敗は readErr に残し、空のフォルダとして扱う。
// kidsVer を増やすので、見せる子の覚え (visKids) は作り直される。
func (n *node) setKids(kids []*node, err error) {
	n.loaded = true
	if err != nil {
		n.readErr = err
		n.kids = nil
		return
	}
	n.kids = kids
	n.kidsVer++
}

// reload は読み込み済みのフォルダを読み直す。名前が同じ項目は古いノードをそのまま使う (開閉・last・アニメを保つ)。
// 開いていた子のフォルダも順に読み直す。
func (n *node) reload() {
	if !n.dir || !n.loaded {
		return
	}
	old := make(map[string]*node, len(n.kids))
	for _, k := range n.kids {
		old[k.raw] = k
	}
	n.load()
	for i, k := range n.kids {
		if o, ok := old[k.raw]; ok && o.dir == k.dir {
			o.mtime, o.size = k.mtime, k.size
			n.kids[i] = o
			delete(old, k.raw)
			o.reload()
		}
	}
	for _, o := range old {
		o.detach()
	}
	n.kidsVer++ // 新しい並びへ古いノードを差し戻した
	if n.last != nil && !slices.Contains(n.kids, n.last) {
		n.last = nil
	}
}

// detach は木から外れた n と、読み込み済みの配下に印を付ける。
func (n *node) detach() {
	n.detached = true
	for _, k := range n.kids {
		k.detach()
	}
}

// sortKids は o の並べ方で並べる (spec §5.6)。
func sortKids(kids []*node, o sortOrder) {
	sort.SliceStable(kids, func(i, j int) bool { return o.less(kids[i], kids[j]) })
}

// cmpName は名前順 (大文字小文字を無視し、natural なら数字の連なりを数として比べる。同じなら元の名前。spec §5.6)。
// la・lb は a・b を小文字にしたもの (node.lower)。
func cmpName(la, lb, a, b string, natural bool) int {
	c := strings.Compare(la, lb)
	if natural {
		c = naturalCmp(la, lb)
	}
	if c != 0 {
		return c
	}
	return strings.Compare(a, b)
}

// naturalCmp は数字の連なりを数として比べる (file2 < file10、file2 < file02)。
func naturalCmp(a, b string) int {
	for a != "" && b != "" {
		da, db := isDigit(a[0]), isDigit(b[0])
		if da && db {
			na, ra := digitRun(a)
			nb, rb := digitRun(b)
			ta, tb := strings.TrimLeft(na, "0"), strings.TrimLeft(nb, "0")
			switch {
			case len(ta) != len(tb):
				return cmpInt(len(ta), len(tb))
			case ta != tb:
				return strings.Compare(ta, tb)
			case len(na) != len(nb):
				return cmpInt(len(na), len(nb))
			}
			a, b = ra, rb
			continue
		}
		if a[0] != b[0] {
			return cmpInt(int(a[0]), int(b[0]))
		}
		a, b = a[1:], b[1:]
	}
	return cmpInt(len(a), len(b))
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }

func digitRun(s string) (string, string) {
	i := 0
	for i < len(s) && isDigit(s[i]) {
		i++
	}
	return s[:i], s[i:]
}

func cmpInt(a, b int) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}
