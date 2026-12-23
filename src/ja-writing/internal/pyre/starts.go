package pyre

import (
	"slices"

	"github.com/dlclark/regexp2/v2"
)

// 一致が始まりうる位置を、前後の 1 字か、末尾からの字数だけで絞る。
// regexp2 は、行頭の ^・句点の直後 ((?<=。))・行末の $ で決まる形でも、全部の位置で照合を始めてみる (1 字あたり 30〜60ns)。
// 一致の最初の字だけで決まる形と、文字列の先頭だけで始まる形は regexp2 が自分で絞るので、ここでは扱わない。

// starts は一致が始まりうる位置の条件。begin・prev・next のどれか 1 つが成り立つ位置のうち、次の字が first にある所だけを試す。
// tail が 0 でなければ、tail だけを見る。
type starts struct {
	begin bool   // 文字列の先頭
	prev  []rune // 前の字がどれか
	next  []rune // 次の字がどれか
	first []rune // 一致の最初の字がどれか。空なら絞らない
	mask  uint64 // prev と next の字の下 6 ビット。1 回の比べで、どれでもない字を飛ばす
	tail  int    // 末尾からこの字数以内
}

const (
	startsMaxRunes = 8 // prev と next・first に持つ字の数の上限。これを超えるなら絞らない
	startsMaxTail  = 8 // tail の上限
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
	if !known || !out.begin && len(out.prev) == 0 || len(runes) > startsMaxRunes {
		return nil
	}
	for _, r := range runes {
		out.mask |= 1 << (r & 63)
	}
	// first が無いと、(?<=[たいなる])版 のように前の字がありふれた形で、regexp2 が「版」を探すより遅くなる。
	if first, read, ok := firstOf(body, flags); ok && read && len(first) <= startsMaxRunes {
		out.first = first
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
		case opAtomic:
			return st.add(n.sub, flags)
		case opRepeat:
			return n.min > 0 && st.add(n.sub, flags)
		case opBranch:
			for _, alt := range n.alts {
				if !st.add(alt, flags) {
					return false
				}
			}
			return true
		default:
			return false
		}
	}
	return false
}

// firstOf は、s に当たる並びの最初の字がどれか。字を読まずに終わりうるときは read が偽で、そのときの最初の字は s の後ろにもある。
func firstOf(s seq, flags int) (first []rune, read, ok bool) {
	for _, n := range s {
		var chars []rune
		read, ok = false, true
		switch n.op {
		case opAt, opAssert, opAssertNot:
		case opLiteral, opIn:
			read = true
			chars, ok = charsOf(n, flags)
		case opSubpattern:
			chars, read, ok = firstOf(n.sub, combineFlags(flags, n.addFlags, n.delFlags))
		case opAtomic:
			chars, read, ok = firstOf(n.sub, flags)
		case opRepeat:
			chars, read, ok = firstOf(n.sub, flags)
			read = read && n.min > 0
		case opBranch:
			read = true
			for _, alt := range n.alts {
				one, altRead, altOK := firstOf(alt, flags)
				chars, read, ok = withRunes(chars, one...), read && altRead, ok && altOK
			}
		default:
			ok = false
		}
		first = withRunes(first, chars...)
		if read || !ok {
			return first, read, ok
		}
	}
	return first, false, true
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

// charsOf は n が当たる字の全部。字の並びで書かれた 1 字の形だけを読む。
func charsOf(n *node, flags int) ([]rune, bool) {
	if flags&IGNORECASE != 0 || n.negate {
		return nil, false
	}
	switch n.op {
	case opLiteral:
		return []rune{n.r}, true
	case opIn:
		var out []rune
		for _, it := range n.items {
			if it.kind != itemLiteral || len(out) == startsMaxRunes {
				return nil, false
			}
			out = append(out, it.lo)
		}
		return out, true
	default:
		return nil, false
	}
}

// canStart は、i から始まる一致がありうるか (次の字だけで決める)。
func (st *starts) canStart(r *regexp2.Runner, i int) bool {
	return len(st.first) == 0 || i < r.Runtextend && slices.Contains(st.first, r.Runtext[i])
}

// find は r.Runtextpos から後ろで、一致が始まりうる最初の位置へ進める。無ければ末尾へ進めて false (regexp2 の探索の約束)。
func (st *starts) find(r *regexp2.Runner) bool {
	text, i := r.Runtext, r.Runtextpos
	if st.tail > 0 {
		r.Runtextpos = max(i, r.Runtextend-st.tail)
		return true
	}
	if (i == 0 && st.begin || i > 0 && slices.Contains(st.prev, text[i-1])) && st.canStart(r, i) {
		return true
	}
	for ; i < r.Runtextend; i++ {
		c := text[i]
		if st.mask>>(c&63)&1 == 0 {
			continue
		}
		if slices.Contains(st.next, c) {
			r.Runtextpos = i
			return true
		}
		if slices.Contains(st.prev, c) && st.canStart(r, i+1) {
			r.Runtextpos = i + 1
			return true
		}
	}
	r.Runtextpos = r.Runtextend
	return false
}
