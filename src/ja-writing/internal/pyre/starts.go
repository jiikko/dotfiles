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
	first rset   // 一致の最初の字がどれか。空なら絞らない
	mask  uint64 // prev と next の字の下 6 ビット。1 回の比べで、どれでもない字を飛ばす
	tail  int    // 末尾からこの字数以内
}

const (
	startsMaxRunes = 8 // prev と next に持つ字の数の上限。これを超えるなら絞らない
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
	if !known || !out.begin && len(out.prev) == 0 {
		return nil
	}
	for _, r := range runes {
		out.mask |= 1 << (r & 63)
	}
	// first が無いと、(?<=[たいなる])版 のように前の字がありふれた形で、regexp2 が「版」を探すより遅くなる。
	if first, read, ok := firstOf(body, flags); ok && read {
		out.first = normalize(first)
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

// firstOf は、s に当たる並びの最初の字がどれか。字を読まずに終わりうるときは read が偽で、そのときの最初の字は s の後ろにもある。
func firstOf(s seq, flags int) (first []runeRange, read, ok bool) {
	for _, n := range s {
		var chars []runeRange
		read, ok = false, true
		switch n.op {
		case opAt, opAssert, opAssertNot:
		case opLiteral, opIn:
			read = true
			chars, ok = setOf(n, flags)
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
				chars, read, ok = append(chars, one...), read && altRead, ok && altOK
			}
		default:
			ok = false
		}
		first = append(first, chars...)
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

// charsOf は n が当たる字の全部。startsMaxRunes を超えるなら false。
func charsOf(n *node, flags int) ([]rune, bool) {
	set, ok := setOf(n, flags)
	var out []rune
	for _, r := range set {
		if int(r.hi-r.lo) >= startsMaxRunes-len(out) {
			return nil, false
		}
		for c := r.lo; c <= r.hi; c++ {
			out = append(out, c)
		}
	}
	return out, ok
}

// setOf は n が当たる字の集合。1 字と集合のほかは求めない。
// 大小を無視する形も求めない (本家のパターンにも利用者の正規表現にも、位置を絞れてこの形のものは無い)。
func setOf(n *node, flags int) (rset, bool) {
	if flags&IGNORECASE != 0 {
		return nil, false
	}
	switch n.op {
	case opLiteral:
		return single(n.r), true
	case opIn:
		return classSet(n.items, n.negate, false, rulesFor(flags)), true
	default:
		return nil, false
	}
}

// canStart は、i から始まる一致がありうるか (次の字だけで決める)。
func (st *starts) canStart(r *regexp2.Runner, i int) bool {
	return len(st.first) == 0 || i < r.Runtextend && st.first.contains(r.Runtext[i])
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
