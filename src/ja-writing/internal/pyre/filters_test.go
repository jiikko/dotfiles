//go:build !race

package pyre

import (
	"math/rand/v2"
	"slices"
	"testing"
)

// piece は正規表現の一部と、それに当たりうる文字列。
type piece struct{ pattern, text string }

// patternMaker は、照合の前の絞り込み (needs.go・starts.go) が読む形を多めに混ぜて正規表現を作る。
type patternMaker struct{ *rand.Rand }

func (m patternMaker) pick(from ...string) string { return from[m.IntN(len(from))] }

func (m patternMaker) one() piece {
	ones := []piece{
		{"あ", "あ"}, {"い", "い"}, {"。", "。"}, {"a", "a"}, {`\n`, "\n"}, {".", "う"}, {`\s`, "\n"}, {`\w`, "a"}, {"[あい]", "い"},
		{"[^あ]", "い"}, {"[^あい]", "。"}, {"[あ-う]", "う"}, {"(い)", "い"}, {"(?i:a)", "A"}, {`(?a:\W)`, "う"}, {"[a。]", "a"}, {"😀", "😀"},
	}
	return ones[m.IntN(len(ones))]
}

func (m patternMaker) lookbehind() piece {
	before, last := m.pick("", "", "あ"), m.one()
	return piece{"(?<=" + before + last.pattern + ")", before + last.text}
}

func (m patternMaker) part(depth int) piece {
	switch k := m.IntN(16); {
	case k < 2:
		return m.lookbehind()
	case k < 4:
		return piece{m.pick("(?<!", "(?=", "(?!") + m.one().pattern + ")", ""}
	case k < 5:
		return piece{m.pick("^", "$", `\b`), ""}
	case k < 6:
		return piece{m.pick(`\1`, "(?(1)い)", "(?(1)い|う)"), ""} // 1 番のグループが無い正規表現は、組めないので使わない
	case k < 8 && depth > 0:
		in := m.alternatives(depth - 1)
		return piece{m.pick("(?:", "(?:", "(", "(?>", "(?i:", "(?m:") + in.pattern + ")" + m.pick("", "", "?", "+"), in.text}
	default:
		one, times := m.one(), m.pick("", "", "", "?", "*", "+")
		return piece{one.pattern + times, one.text}
	}
}

func (m patternMaker) alternatives(depth int) (out piece) {
	for i := range m.IntN(3) + 1 {
		alt := piece{m.pick("", "^", `\A`), ""}
		if m.IntN(2) == 0 {
			alt = m.lookbehind()
		}
		for range m.IntN(4) {
			next := m.part(depth)
			alt.pattern, alt.text = alt.pattern+next.pattern, alt.text+next.text
		}
		if i > 0 {
			out.pattern += "|"
		}
		out.pattern += alt.pattern
		if i == 0 || m.IntN(2) == 0 {
			out.text = alt.text
		}
	}
	return out
}

// 絞り込みを外した照合と、同じ一致になる。答えの変わる形を手では挙げきれないので、固定の種で作った正規表現と文字列で比べる
// (-race では 10 倍かかる。1 つの goroutine で順に当てるだけなので、race の検査からは外す)。
func TestFiltersNeverChangeTheMatches(t *testing.T) {
	m := patternMaker{rand.New(rand.NewPCG(1227, 1))}
	letters := func() (s string) {
		for range m.IntN(4) {
			s += m.pick("あ", "い", "う", "。", "a", "A", "\n", "😀")
		}
		return s
	}
	filtered, matched := 0, 0
	for range 6_000 {
		made := m.alternatives(2)
		pattern := m.pick("", "", "(?m)", "(?i)") + made.pattern
		p, err := Compile(pattern, 0)
		if err != nil {
			continue
		}
		plain := MustCompile(pattern, 0)
		plain.starts, plain.needs = nil, nil
		if p.starts != nil {
			filtered++
		}
		for range 4 {
			text := letters() + m.pick("", made.text) + letters()
			got, want := spansOf(t, p, text), spansOf(t, plain, text)
			if !slices.EqualFunc(got, want, slices.Equal) {
				t.Errorf("%q を %q に当てると %v (絞らなければ %v)", pattern, text, got, want)
			}
			if p.starts != nil && len(want) > 0 {
				matched++
			}
		}
	}
	if filtered < 1_000 || matched < 2_000 { // 今の作り方では 1,400 本と 3,200 組ほど
		t.Errorf("位置を絞った正規表現が %d 本、それが当たった組が %d しか無い", filtered, matched)
	}
}
