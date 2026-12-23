package pyre

import (
	"math/bits"
	"unicode/utf8"
)

// 照合の前の絞り込み。当たる文字列が必ず含む字をパターンから求めておき、文字列に無ければ照合しない (regexp2 も組まない)。
// lint と diff は数百のパターンを 1 行・1 文ずつに当て、当たらない照合の多くは、パターンの語が文字列に 1 つも無いだけで外れる。
//
// 絞り込みが言うのは「当たらない」だけで、当たりうるときは照合に任せる。要るか決められない形は、要るものに数えない
// (数えなければ絞り込みが弱くなるだけで、答えは変わらない。余分に数えると、当たるはずのものを落とす)。

// mark は 1 字、または隣り合う 2 字を表すハッシュ値。違う字が同じ値になることはある。
type mark uint32

func markRune(r rune) mark { return mark(uint32(r) * 0x9E3779B1) }

func markPair(a, b rune) mark { return mark((uint32(a)*0x9E3779B1 ^ uint32(b)) * 0x85EBCA6B) }

// markSet は文字列に在る字と、隣り合う 2 字の印。印が在っても、その字が在るとは限らない (無ければ必ず無い)。長さは 2 のべき。
type markSet []uint64

// markSetMaxShift は、印の 32 ビットを使い切る長さ (これより長くしても、当たる位置は増えない)。
const markSetMaxShift = 32 - 6

func newMarkSet(rs []rune) markSet {
	set := make(markSet, 1<<min(bits.Len(uint(len(rs)/2)), markSetMaxShift)) // 1 字に 32 ビット以上。印は 1 字に 2 つなので、埋まるのは 1/16 まで
	shift := set.shift()
	put := func(m mark) { set[m>>shift>>6] |= 1 << (m >> shift & 63) }
	for i, r := range rs {
		put(markRune(r))
		if i > 0 {
			put(markPair(rs[i-1], r))
		}
	}
	return set
}

// shift は印の上の桁を markSet の位置にするための桁数。
func (s markSet) shift() int { return markSetMaxShift - bits.TrailingZeros(uint(len(s))) }

// has は m の印が在るか。shift は s.shift()。
func (s markSet) has(m mark, shift int) bool { return s[m>>shift>>6]>>(m>>shift&63)&1 != 0 }

// MayContain は、t に s が含まれうるか。偽なら必ず含まれない。真でも、含まれるとは限らない。
func (t Text) MayContain(s string) bool {
	if len(t.marks) == 0 {
		return true
	}
	shift, last := t.marks.shift(), rune(-1)
	for _, r := range s {
		if r == utf8.RuneError {
			return true // range は、サロゲートと壊れた字を U+FFFD と区別しない
		}
		m := markRune(r)
		if last >= 0 {
			m = markPair(last, r)
		}
		if !t.marks.has(m, shift) {
			return false
		}
		last = r
	}
	return true
}

// needs は、当たる文字列が必ず含むもの。どれか 1 組の印が全部要る。nil は、要るものを決められない (絞り込まない)。
type needs [][]mark

const (
	needsMaxSets  = 256 // これより多い選択肢は、調べる方が照合より高くつくので絞り込まない
	needsMaxMarks = 6   // 1 組に持つ印の数。長い語の後ろの字まで調べても、外れる数はほとんど増えない
)

// absentFrom は、要るものが 1 組もそろっていない (パターンが当たりえない) か。
func (n needs) absentFrom(s markSet) bool {
	if n == nil || len(s) == 0 {
		return false
	}
	shift := s.shift()
next:
	for _, set := range n {
		for _, m := range set {
			if !s.has(m, shift) {
				continue next
			}
		}
		return false
	}
	return true
}

// looseness は選択肢の緩さ (大きいほど、どれかがそろいやすい)。同じ並びの中の選択肢から、一番絞れるものを選ぶのに使う。
func (n needs) looseness() int {
	sum := 0
	for _, set := range n {
		sum += 64 >> min(2*len(set), 6)
	}
	return sum
}

// needsOf は s に当たる文字列が必ず含むもの。
func needsOf(s seq, flags int) needs {
	var always []mark // 選択肢によらず要る印
	var oneOf needs   // どれかが要る組
	last := rune(-1)  // すぐ前に来る字 (分からなければ -1)
	for _, n := range s {
		before := last
		last = -1
		var found needs
		switch n.op {
		case opLiteral:
			if flags&IGNORECASE != 0 && rulesFor(flags).isCased(n.r) {
				continue
			}
			last = n.r
			if len(always) < needsMaxMarks {
				if before < 0 {
					always = append(always, markRune(n.r))
				} else {
					always = append(always, markPair(before, n.r))
				}
			}
			continue
		case opAt, opAssertNot:
			last = before
			continue
		case opAssert:
			last = before
			found = needsOf(n.sub, flags)
		case opIn:
			found = needsOfSet(n, flags)
		case opSubpattern:
			found = needsOf(n.sub, combineFlags(flags, n.addFlags, n.delFlags))
		case opAtomic:
			found = needsOf(n.sub, flags)
		case opRepeat:
			if n.min > 0 {
				found = needsOf(n.sub, flags)
			}
		case opBranch:
			found = needsOfBranches(n.alts, flags)
		default:
		}
		switch {
		case len(found) == 1:
			always = append(always, found[0][:min(len(found[0]), max(0, needsMaxMarks-len(always)))]...)
		case found != nil && (oneOf == nil || found.looseness() < oneOf.looseness()):
			oneOf = found
		}
	}
	if oneOf == nil {
		if always == nil {
			return nil
		}
		return needs{always}
	}
	for i, set := range oneOf {
		oneOf[i] = append(set, always[:min(len(always), max(0, needsMaxMarks-len(set)))]...)
	}
	return oneOf
}

func needsOfSet(n *node, flags int) needs {
	if n.negate || flags&IGNORECASE != 0 || len(n.items) > needsMaxSets {
		return nil
	}
	var out needs
	for _, it := range n.items {
		if it.kind != itemLiteral {
			return nil // 範囲も 1 字ずつの印にすると、調べる数が増えて、lint も diff も 1〜3% 遅くなる
		}
		out = append(out, []mark{markRune(it.lo)})
	}
	return out
}

func needsOfBranches(alts []seq, flags int) needs {
	var out needs
	for _, alt := range alts {
		one := needsOf(alt, flags)
		if one == nil || len(out)+len(one) > needsMaxSets {
			return nil
		}
		out = append(out, one...)
	}
	return out
}
