package pyre

import (
	"slices"

	"github.com/dlclark/regexp2/v2"
)

// 一致が始まりうる位置を、前後の 1 字か、末尾からの字数だけで絞る。
// regexp2 は、行頭の ^・句点の直後 ((?<=。))・行末の $ で決まる形でも、全部の位置で照合を始めてみる (1 字あたり 30〜60ns)。
// 一致の最初の字だけで決まる形と、文字列の先頭だけで始まる形は regexp2 が自分で絞るので、ここでは扱わない。

// starts は一致が始まりうる位置の条件。begin・prev・next のどれか 1 つが成り立つ位置だけを試す。
// tail が 0 でなければ、tail だけを見る。
type starts struct {
	begin bool   // 文字列の先頭
	prev  []rune // 前の字がどれか
	next  []rune // 次の字がどれか
	mask  uint64 // prev と next の字の下 6 ビット。1 回の比べで、どれでもない字を飛ばす
	tail  int    // 末尾からこの字数以内
}

const (
	startsMaxRunes = 8 // prev と next に持つ字の数の上限。これを超えるなら絞らない
	startsMaxTail  = 8 // tail の上限
	// startsMaxSkip は find が 1 回に見る字数の上限。無いと、regexp2 がまれな字や並びを直接探す方が速い形でも、find が末尾まで見る (最大で、絞らないときの 5.8 倍かかる)。
	// startsMissCost は、印が当たったのに違う字だったときに、その上限から引く字数。その 1 字には、飛ばせる字 (0.5ns) の 20 倍近い手間がかかる。
	// 引かないと、前の字と印を分け合う字の多い文書で、絞らないときの 1.8 倍かかる (英文に `(?<=[!%)/234(])` で始まる語を当てるなど)。
	// 2 つで、どの集合でも、1 回に見る手間が照合を 1 回始めてみる手間 (50〜70ns) と同じくらいまでに収まる。だから、regexp2 が見つけた位置ごとに見ても、絞らないときとほぼ同じ所要で済む。
	startsMaxSkip  = 64
	startsMissCost = 8
)

// startsOf は、パターンの一致が始まりうる位置。決められないときと、regexp2 が自分で絞る形は nil。
func (st *state) startsOf(body seq, flags int) *starts {
	out := &starts{}
	known := out.add(body, flags)
	runes := slices.Concat(out.prev, out.next)
	if known && out.begin && len(runes) == 0 {
		return nil
	}
	if tail := st.tailOf(body, flags); tail > 0 && tail <= startsMaxTail {
		return &starts{tail: tail}
	}
	if !known || !out.begin && len(out.prev) == 0 {
		return nil
	}
	for _, r := range runes {
		out.mask |= 1 << (r & 63)
	}
	return out
}

// tailOf は、$ を必ず通るパターンの一致が、末尾から何字以内で始まるか。$ を通らなければ 0。
func (st *state) tailOf(body seq, flags int) int {
	if flags&MULTILINE != 0 || !slices.ContainsFunc(body, func(n *node) bool { return n.op == opAt && n.at == atEnd }) {
		return 0
	}
	return st.getWidth(body).hi + 1 // $ は末尾の改行の前でも成り立つ
}

// add は s から始まる一致の位置を条件に足す。決められなければ false。
func (st *starts) add(s seq, flags int) bool {
	for _, n := range s {
		switch n.op {
		case opAssertNot:
			continue
		case opAt:
			if n.at != atBeginning && n.at != atBeginningString {
				continue
			}
			st.begin = true
			if n.at == atBeginning && flags&MULTILINE != 0 {
				st.prev = withRunes(st.prev, '\n')
			}
			return true
		case opAssert:
			if !n.behind || len(n.sub) == 0 {
				continue
			}
			chars, ok := charsOf(n.sub[len(n.sub)-1], flags)
			if !ok {
				continue
			}
			st.prev = withRunes(st.prev, chars...)
			return true
		case opLiteral, opIn:
			chars, ok := charsOf(n, flags)
			st.next = withRunes(st.next, chars...)
			return ok
		case opSubpattern:
			return st.add(n.sub, combineFlags(flags, n.addFlags, n.delFlags))
		case opRepeat:
			return n.min > 0 && st.add(n.sub, flags)
		case opBranch:
			for _, alt := range n.alts {
				if !st.add(alt, flags) || len(st.prev)+len(st.next) > startsMaxRunes {
					return false // 用語の一覧のように選択肢が数千あるので、上限を超えたら残りを読まない
				}
			}
			return true
		default:
			return false
		}
	}
	return false
}

// withRunes は rs に、more のうちまだ無い字を足す。
func withRunes(rs []rune, more ...rune) []rune {
	for _, r := range more {
		if !slices.Contains(rs, r) {
			rs = append(rs, r)
		}
	}
	return rs
}

// charsOf は、1 字か集合の n が当たる字の全部。startsMaxRunes を超えるときと、ほかの形は false。
// 大小を無視する形も求めない (本家のパターンにも利用者の正規表現にも、位置を絞れてこの形のものは無い)。
func charsOf(n *node, flags int) (chars []rune, ok bool) {
	var set rset
	switch {
	case flags&IGNORECASE != 0:
		return nil, false
	case n.op == opLiteral:
		set = single(n.r)
	case n.op == opIn:
		set = classSet(n.items, n.negate, false, rulesFor(flags))
	default:
		return nil, false
	}
	for _, r := range set {
		if int(r.hi-r.lo) >= startsMaxRunes-len(chars) {
			return nil, false
		}
		for c := r.lo; c <= r.hi; c++ {
			chars = append(chars, c)
		}
	}
	return chars, true
}

// find は、一致が始まりうる位置まで r.Runtextpos を進める (regexp2 の SetFindStart に渡す)。
func (st *starts) find(r *regexp2.Runner) bool {
	text, i := r.Runtext, r.Runtextpos
	if st.tail > 0 {
		r.Runtextpos = max(i, r.Runtextend-st.tail)
		return true
	}
	if i == 0 && st.begin || i > 0 && slices.Contains(st.prev, text[i-1]) {
		return true
	}
	stop := i + startsMaxSkip
	for end := min(stop, r.Runtextend); i < end; i++ {
		c := text[i]
		if st.mask>>(c&63)&1 == 0 {
			continue
		}
		if slices.Contains(st.next, c) {
			r.Runtextpos = i
			return true
		}
		if slices.Contains(st.prev, c) {
			r.Runtextpos = i + 1
			return true
		}
		stop -= startsMissCost
		end = min(stop, r.Runtextend)
	}
	r.Runtextpos = i
	return i < r.Runtextend
}
