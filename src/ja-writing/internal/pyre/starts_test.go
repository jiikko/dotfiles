package pyre

import (
	"slices"
	"testing"

	"github.com/dlclark/regexp2/v2"
)

func spansOf(t *testing.T, p *Pattern, text string) (out [][]int) {
	t.Helper()
	ms, err := p.Finditer(NewText(text), 0, NoEnd)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range ms {
		out = append(out, m.spans)
	}
	return out
}

// 始まりうる位置を絞っても、絞らないときと同じ一致になる。1 行が 1 つの規則で、規則が余分な位置を飛ばすと一致が消える。
func TestStartsNeverSkipsAMatch(t *testing.T) {
	for _, c := range []struct{ name, pattern, text string }{
		{"文字列の先頭か句点の直後", `^い|(?<=。)い`, "い。い"},
		{"行頭か句点の直後", `(?m)^い|(?<=。)い`, "あ\nい。い"},
		{"句点の直後か改行", `(?<=。)|\n+`, "あ。い\n\nう"},
		{"空の一致のあとの同じ位置", `(?<=。)|い`, "。い。い"},
		{"2 字の後読み", `(?<=あ。)い`, "あ。い"},
		{"後読みの集合", `(?<=[。！])い`, "！い。い"},
		{"後読みの否定の集合", `(?<=[^。！])い`, "あい"},
		{"後読みの範囲", `(?<=[あ-う])い`, "うい"},
		{"否定の後読みの前の条件", `(?<!あ)(?<=。)い`, "。い"},
		{"大小を無視する後読み", `(?i)(?<=a)い`, "Aい"},
		{"グループの中だけ大小を無視する後読み", `(?i:(?<=a))い`, "Aい"},
		{"0 回でもよい先頭", `(?:(?<=。)あ)?い`, "うい"},
		{"1 回からの繰り返し", `(?:(?<=。)い)+`, "。い"},
		{"選択肢の片方の位置が決まらない", `(?<=。)い|.う`, "いう。い"},
		{"行頭の選択肢の片方が字から始まる", `(?m)^い|う`, "あう\nい"},
		{"末尾の改行の前", `い$`, "い\n"},
		{"末尾の字数の決まった並び", `[あい]{3}$`, "うああい"},
		{"どの行の末尾でもよい", `(?m)い$`, "い\nああああ"},
		{"$ の後ろの改行", `い$\n`, "あい\n"},
		{"ASCII の外の字の大小を無視する後読み", `(?i)(?<=é)い`, "Éい"},
		{"句点の直後の、0 回でもよい字", `(?<=。)あ?い`, "。い。あい"},
		{"句点の直後の、最初の字の違う選択肢", `(?<=。)(?:うえ|いえ|あ)`, "。うえ。いえ。あ"},
		{"句点の直後の、最初の字が決まらない選択肢", `(?<=。)(?:あ|.う)`, "。いう"},
		{"句点の直後の、空の選択肢", `(?<=。)(?:あ|)`, "。い"},
		{"行頭の、大小を無視する字", `(?im)^aい`, "Aい"},
		{"句点の直後の、グループの中だけ大小を無視する字", `(?<=。)(?i:a)い`, "。Aい"},
		{"句点の直後の否定の集合", `(?<=。)[^あ]`, "。い"},
		{"後読みだけの選択肢の後ろの字", `(?:(?<=。)|(?<=、))い`, "、い"},
		{"空の選択肢の後ろの字", `(?<=。)(?:あ|)い`, "。い"},
		{"1 回からの、空になりうる繰り返しの後ろの字", `(?<=。)(?:あ?)+い`, "。い"},
		{"0 回でもよい字だけ", `(?<=。)あ?`, "。い"},
		{"句点の直後の、片方が否定の集合の選択肢", `(?<=。)(?:あ|[^うえ])`, "。い"},
		{"句点の直後の空白", `(?<=。)\s`, "。\u3000い"},
		{"句点の直後の、グループの中だけ ASCII の分類", `(?<=。)(?a:\W)`, "。い"},
		{"句点の直後の範囲の両端", `(?<=。)[あ-う]`, "。あ。う"},
		{"後読みの片方が 1 字の否定", `(?<=。)い|(?<=[^あ])う`, "いう"},
		{"後読みの片方が任意の字", `(?<=。)い|(?<=.)う`, "いう"},
		{"後読みの片方がグループ", `(?<=。)い|(?<=(い))う`, "いう"},
		{"句点の直後の、片方だけ大小を無視する選択肢", `(?<=。)(?:あ|(?i:a))い`, "。Aい"},
	} {
		p, plain := MustCompile(c.pattern, 0), MustCompile(c.pattern, 0)
		plain.starts = nil
		got, want := spansOf(t, p, c.text), spansOf(t, plain, c.text)
		if len(want) == 0 {
			t.Fatalf("%s: %q が %q に当たらない (行の書き間違い)", c.name, c.pattern, c.text)
		}
		if !slices.EqualFunc(got, want, slices.Equal) {
			t.Errorf("%s: %q を %q に当てると %v (絞らなければ %v)", c.name, c.pattern, c.text, got, want)
		}
	}
}

// 絞り込みが外れても答えは変わらず遅くなるだけなので、試す位置そのものを見る。
func TestStartsTriesOnlyPossiblePositions(t *testing.T) {
	for _, c := range []struct {
		pattern, text string
		want          []int
	}{
		{`(?<=[。！？!?])|\n+`, "あ。いう\nえ", []int{2, 4}},
		{`(?m)^.?い`, "ああ\nいい\n", []int{0, 3, 6}},
		{`(?m)^\s*い`, "ああ\nいい\n", []int{3}},
		{`(?m)^[ \t]*い`, "ああ\nいい\n", []int{3}},
		{`(?m)(?:^い|(?<=様、)う)`, "あ、\nい", []int{3}},
		{`[うる]$`, "あああああう", []int{4, 5, 6}},
		{`(?<=[たい])版`, "たあい版た", []int{3}},
		{`(?m)^#+い`, "あ\n#い\n", []int{2}},
		{`(?:(?<=た)版|(?<=い)[版本])`, "た版いあい本", []int{1, 5}},
		{`(?:(?<=た)|(?<=い))版`, "たあい版た", []int{3}},
		{`(?<=た)「?版`, "たあた版た「版", []int{3, 5}},
		{`(?<=た)[版-牌]`, "たあた版い版", []int{3}},
		{`(?<=た)[一二三四五六七八九十]`, "たあた五い五", []int{3}},
		{`(?<=た)[^あい]`, "たあた版い版", []int{3}},
		{`(?<=[あ-う])版`, "あ版え版う本", []int{1}},
		{`(?<=た)(?>「?)版`, "たあた版た「版", []int{3, 5}},
	} {
		p, text := MustCompile(c.pattern, 0), NewText(c.text).runes
		if p.starts == nil {
			t.Errorf("%q の始まりうる位置を絞らない", c.pattern)
			continue
		}
		r := &regexp2.Runner{Runtext: text, Runtextend: len(text)}
		var got []int
		for ; r.Runtextpos <= len(text) && p.starts.find(r); r.Runtextpos++ {
			got = append(got, r.Runtextpos)
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("%q を %q に当てるときに試す位置が %v (期待 %v)", c.pattern, c.text, got, c.want)
		}
	}
}

// 前後の字が何通りもあると、絞る手間の方が大きくなる。求める途中で打ち切るので、選択肢が何千あっても遅くならない。
func TestStartsGivesUpOnManyCharacters(t *testing.T) {
	for _, pattern := range []string{
		`(?<=[^。])い`, `(?<=[あ-ん])い`, `(?<=[あ-う])い|(?<=[さ-す])い`, `(?<=[あ-う])い|[さ-す]い`, `^い|[あ-う]い|[さ-す]い`,
	} {
		if p := MustCompile(pattern, 0); p.starts != nil {
			t.Errorf("%q の始まりうる位置を、前の字 %q と次の字 %q で絞った", pattern, string(p.starts.prev), string(p.starts.next))
		}
	}
}

// 探索が starts の位置だけを試す。空の一致のあとの探索 (formAdvance) も同じ。
func TestSearchUsesStarts(t *testing.T) {
	p := MustCompile(`(?<=。)|い`, 0)
	p.starts = &starts{prev: []rune{'。'}, mask: 1 << ('。' & 63)}
	for _, c := range []struct {
		text string
		want [][]int
	}{
		{"あい", nil},
		{"。あい", [][]int{{1, 1}}},
	} {
		if got := spansOf(t, p, c.text); !slices.EqualFunc(got, c.want, slices.Equal) {
			t.Errorf("%q で、句点の直後のほかの位置も試した: %v", c.text, got)
		}
	}
}
