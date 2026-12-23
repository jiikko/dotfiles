package pyre

import (
	"slices"
	"strings"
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
		{"大小を無視する後読みの集合", `(?i)(?<=[。a])い`, "Aい"},
		{"U+FFFF より後ろの字の後読み", `(?<=😀)い`, "😀い"},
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
		{"後読みの片方が 1 字の否定", `(?<=。)い|(?<=[^あ])う`, "いう"},
		{"後読みの片方が任意の字", `(?<=。)い|(?<=.)う`, "いう"},
		{"後読みの片方がグループ", `(?<=。)い|(?<=(い))う`, "いう"},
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
		{`(?m)^い`, "ああ\nいい\n", []int{0, 3, 6}},
		{`(?m)(?:^い|(?<=様、)う)`, "あ、\nい", []int{0, 2, 3}},
		{`(?<=た)版|(?<=[いう])本`, "た版いあう本", []int{1, 3, 5}},
		{`[うる]$`, "あああああう", []int{4, 5, 6}},
		{`[うる]{7}$`, "あああううううううう", []int{2, 3, 4, 5, 6, 7, 8, 9, 10}},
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

// 前の字が見つからなくても、1 回では全部の字を見ない。まれな字は regexp2 が探す方が速いので、途中で regexp2 に渡す。
// 句点と印の違う字 (「ん」) はまとめて飛ばし、印の同じ字 (「あ」) は 1 字ずつ確かめる手間がかかるので早く渡す。
func TestStartsStopsLookingPartway(t *testing.T) {
	for _, c := range []struct {
		filler      string
		least, most int
	}{{"ん", 50, 100}, {"あ", 1, 10}} {
		text := []rune(strings.Repeat(c.filler, 1_000))
		r := &regexp2.Runner{Runtext: text, Runtextend: len(text)}
		if more := MustCompile(`(?<=。)い`, 0).starts.find(r); !more || r.Runtextpos < c.least || r.Runtextpos > c.most {
			t.Errorf("句点の無い %q の並び %d 字のうち %d 字を 1 回で見た (期待 %d〜%d 字。続きがあるか: %v)", c.filler, len(text), r.Runtextpos, c.least, c.most, more)
		}
	}
}

// 途中で区切っても、区切りの前後にある一致を飛ばさない。
func TestStartsFindsMatchesAroundEveryStop(t *testing.T) {
	p := MustCompile(`(?<=。)い|う`, 0)
	for before := range 3*startsMaxSkip + 1 {
		for _, last := range []string{"。い", "う"} {
			for _, filler := range []string{"ん", "あ", "んんんあ"} { // 「あ」は印が句点と同じ
				text := string([]rune(strings.Repeat(filler, before))[:before]) + last
				if got, end := spansOf(t, p, text), before+len([]rune(last)); len(got) != 1 || !slices.Equal(got[0], []int{end - 1, end}) {
					t.Errorf("%q の並び %d 字の後ろの %q: %v", filler, before, last, got)
				}
			}
		}
	}
}

// 前後の字が何通りもあると、絞る手間の方が大きくなる。求める途中で打ち切るので、選択肢が何千あっても遅くならない。
func TestStartsGivesUpOnManyCharacters(t *testing.T) {
	for _, pattern := range []string{
		`(?<=[^。])い`, `(?<=[あ-ん])い`, `(?<=[0-4a-e])い`, `(?<=[あ-う])い|(?<=[さ-す])い`, `(?<=[あ-う])い|[さ-す]い`, `^い|[あ-う]い|[さ-す]い`,
	} {
		if p := MustCompile(pattern, 0); p.starts != nil {
			t.Errorf("%q の始まりうる位置を、前の字 %q と次の字 %q で絞った", pattern, string(p.starts.prev), string(p.starts.next))
		}
	}
}

// 探索が starts の位置だけを試す。空の一致のあとの探索 (formAdvance)・regexp2 が次の候補へ進めた後・find が途中で止まった位置も同じ。
func TestSearchUsesStarts(t *testing.T) {
	for _, c := range []struct {
		pattern, text string
		want          [][]int
	}{
		{`(?<=。)|い`, "あい", nil},
		{`(?<=。)|い`, "。あい", [][]int{{1, 1}}},
		{`い`, "。あい。い", [][]int{{4, 5}}},
		{`い`, strings.Repeat("ん", startsMaxSkip) + "い", nil},
	} {
		p := MustCompile(c.pattern, 0)
		p.starts = &starts{prev: []rune{'。'}, mask: 1 << ('。' & 63)}
		if got := spansOf(t, p, c.text); !slices.EqualFunc(got, c.want, slices.Equal) {
			t.Errorf("%q を %q に当てるとき、句点の直後のほかの位置も試した: %v", c.pattern, c.text, got)
		}
	}
}
