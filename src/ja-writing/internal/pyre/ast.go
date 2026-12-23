package pyre

// 構文木 (CPython の re._parser の SubPattern の写し)。

type opKind uint8

const (
	opLiteral opKind = iota
	opNotLiteral
	opAny
	opIn
	opAt
	opSubpattern
	opBranch
	opRepeat
	opAssert
	opAssertNot
	opFailure
	opGroupRef
	opGroupRefExists
	opAtomic
)

type atKind uint8

const (
	atBeginning atKind = iota
	atEnd
	atBeginningString
	atEndString
	atBoundary
	atNonBoundary
)

type category int

const (
	catDigit category = iota
	catNotDigit
	catSpace
	catNotSpace
	catWord
	catNotWord
)

type itemKind int

const (
	itemLiteral itemKind = iota
	itemRange
	itemCategory
)

// setItem は文字の集合の 1 つの要素 (字・範囲・\d などの分類)。
type setItem struct {
	kind   itemKind
	lo, hi rune
	cat    category
}

type repeatKind uint8

const (
	repeatGreedy repeatKind = iota
	repeatLazy
	repeatPossessive
)

type seq []*node

// node は構文木の 1 つの節。1 回の実行で数百のパターンを読んで捨てるので、違う種類の節が同じ欄を使い回し、小さく保つ。
type node struct {
	op     opKind
	at     atKind     // opAt
	rkind  repeatKind // opRepeat
	negate bool       // opIn
	behind bool       // opAssert / opAssertNot: 後読みか
	r      rune       // opLiteral / opNotLiteral

	group              int // opSubpattern: 捕獲するグループの番号 (捕獲しないなら 0)。opGroupRef / opGroupRefExists: 参照するグループの番号
	addFlags, delFlags int // opSubpattern
	min, max           int // opRepeat。max が maxRepeat なら上限なし

	items []setItem // opIn
	sub   seq       // opSubpattern / opAtomic / opAssert / opAssertNot / opRepeat の中身
	alts  []seq     // opBranch の選択肢。opGroupRefExists は、参加したときの中身と、(あれば) 参加しなかったときの中身
}

// maxRepeat は繰り返しの上限なしを表す値 (_sre.MAXREPEAT)。
const maxRepeat = 1<<32 - 1

// maxGroups はグループの数の上限 (_sre.MAXGROUPS)。
const maxGroups = 1<<30 - 1

// maxWidth は後読みの幅の上限 (re._parser.MAXWIDTH)。
const maxWidth = 1 << 62

type width struct{ lo, hi int }

func satAdd(a, b int) int {
	if a >= maxWidth-b {
		return maxWidth
	}
	return a + b
}

func satMul(a, b int) int {
	if a == 0 || b == 0 {
		return 0
	}
	if a > maxWidth/b {
		return maxWidth
	}
	return a * b
}

// getWidth は SubPattern.getwidth の写し。後読みは断言の中身の幅が一定かを見る。
func (st *state) getWidth(s seq) width {
	lo, hi := 0, 0
	for _, n := range s {
		switch n.op {
		case opBranch:
			i, j := maxWidth, 0
			for _, alt := range n.alts {
				w := st.getWidth(alt)
				i, j = min(i, w.lo), max(j, w.hi)
			}
			lo, hi = satAdd(lo, i), satAdd(hi, j)
		case opAtomic:
			w := st.getWidth(n.sub)
			lo, hi = satAdd(lo, w.lo), satAdd(hi, w.hi)
		case opSubpattern:
			w := st.getWidth(n.sub)
			lo, hi = satAdd(lo, w.lo), satAdd(hi, w.hi)
		case opRepeat:
			w := st.getWidth(n.sub)
			lo = satAdd(lo, satMul(w.lo, n.min))
			if n.max == maxRepeat && w.hi != 0 {
				hi = maxWidth
			} else {
				hi = satAdd(hi, satMul(w.hi, n.max))
			}
		case opLiteral, opNotLiteral, opAny, opIn:
			lo, hi = lo+1, hi+1
		case opGroupRef:
			w := st.groupWidths[n.group]
			lo, hi = satAdd(lo, w.lo), satAdd(hi, w.hi)
		case opGroupRefExists:
			w := st.getWidth(n.alts[0])
			i, j := w.lo, w.hi
			if len(n.alts) > 1 {
				w2 := st.getWidth(n.alts[1])
				i, j = min(i, w2.lo), max(j, w2.hi)
			} else {
				i = 0
			}
			lo, hi = satAdd(lo, i), satAdd(hi, j)
		case opAt, opAssert, opAssertNot, opFailure:
		}
	}
	return width{min(lo, maxWidth), min(hi, maxWidth)}
}

// visit は s の全部の節点 (入れ子の中も) を、親より先に fn へ渡す。
func visit(s seq, fn func(*node)) {
	for _, n := range s {
		fn(n)
		visit(n.sub, fn)
		for _, alt := range n.alts {
			visit(alt, fn)
		}
	}
}
