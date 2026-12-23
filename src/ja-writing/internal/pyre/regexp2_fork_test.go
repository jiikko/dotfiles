package pyre

import (
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"unicode"
	"unicode/utf8"

	"github.com/dlclark/regexp2/v2"
	"github.com/dlclark/regexp2/v2/syntax"
)

// regexp2 は go.mod の replace で third_party/regexp2 の写しを使う (compile の最適化の 1 字ずつの走査に上限を置いた写し。
// third_party/regexp2/README.md)。replace が外れるか、写し直しで上限が消えると、lint の起動込みの所要が 3 割ほど延びるが、
// 答えは変わらないので記録の比べでは気づけない。
// BMP の全部のループの後ろに BMP の外の集合が来る形は、重ならないことを知るのに 100 万字を回す。上流は回し切って重ならないと知り、
// ループを atomic にする (NtSetloopatomic)。写しは上限で「重なりうる」と答え、atomic にしない (NtSetloop)。
func TestRegexp2IsTheLocalFork(t *testing.T) {
	tree, err := syntax.Parse(`[\x{0}-\x{FFFF}]*[\x{10000}-\x{10FFFF}]`, syntax.ParseOptions{})
	if err != nil {
		t.Fatal(err)
	}
	loop := tree.Root
	for loop.T != syntax.NtSetloop && loop.T != syntax.NtSetloopatomic {
		if len(loop.Children) == 0 {
			t.Fatalf("ループのノードが見つからない (%v)", loop.T)
		}
		loop = loop.Children[0]
	}
	if loop.T != syntax.NtSetloop {
		t.Fatalf("ループが %v になった。regexp2 が third_party/regexp2 の写し (1 字ずつの走査に上限) でない", loop.T)
	}
}

// 後方参照が、前のループの手放した字を後ろの 0 回からのループに取らせて当たる形で、本家の re と同じ答えになる
// (third_party/regexp2/README.md の「直した所」の 2。上流の regexp2 は前のループを atomic にして当たらない)。
// 1 つ目は後ろのループが前のループと重なる形 (上流の誤り)、2 つ目は上限を超える大きい集合で「重なりうる」と答える形。
func TestRegexp2BackreferenceAfterNullableLoopMatchesPython(t *testing.T) {
	for _, c := range []struct{ pattern, text string }{
		{`([ad]*)([ab]*)c\2b`, "aacab"},
		{`([\x00-\u1fff]*)([\U00010000-\U0010ffff]*)([ab]*)\u3000\3b`, "aa\u3000ab"},
	} {
		m, err := MustCompile(c.pattern, UNICODE).Search(NewText(c.text), 0, NoEnd)
		if err != nil {
			t.Fatal(err)
		}
		if m == nil || m.Start(0) != 0 || m.End(0) != 5 {
			t.Errorf("%q を %q に当てた答えが本家の re (span (0, 5)) と違う: %v", c.pattern, c.text, m)
		}
	}
}

// 大きい集合の後ろに 0 回からの小さい集合のループが来る形は、小さい方を回して重ならないと知り、前のループを atomic にする
// (third_party/regexp2/README.md の「直した所」の 3。大きい方を回すと上限で「重なりうる」に倒れ、長い漢字の並びで約 6 倍遅くなる)。
// lint の本番のパターン (片仮名・漢字の語の後ろに平仮名の送り) と同じ形。
func TestRegexp2EnumeratesTheSmallerSet(t *testing.T) {
	tree, err := syntax.Parse(`[\x{3005}-\x{3006}\x{30A1}-\x{30F6}\x{30FC}\x{4E00}-\x{9FA5}]*[\x{3041}-\x{3093}]*(?=\n?\z)`, syntax.ParseOptions{})
	if err != nil {
		t.Fatal(err)
	}
	loop := tree.Root
	for loop.T != syntax.NtSetloop && loop.T != syntax.NtSetloopatomic {
		if len(loop.Children) == 0 {
			t.Fatalf("ループのノードが見つからない (%v)", loop.T)
		}
		loop = loop.Children[0]
	}
	if loop.T != syntax.NtSetloopatomic {
		t.Fatalf("前のループが %v になった (atomic でない)。MayOverlap が字の少ない方を回していない", loop.T)
	}
}

// 範囲を昇順に並べたクラスも、順を入れ替えたクラスも、同じ集合になる (third_party/regexp2/README.md の「直した所」の 4)。
func TestRegexp2ClassRangeOrderDoesNotMatter(t *testing.T) {
	dump := func(class string) string {
		tree, err := syntax.Parse(class, syntax.ParseOptions{})
		if err != nil {
			t.Fatal(err)
		}
		return tree.Dump()
	}
	for _, c := range []struct{ name, ascending, shuffled string }{
		{"離れている", `[0-9A-Fa-fあ-ん]`, `[あ-んa-f0-9A-F]`},
		{"隣り合う", `[0-9A-Fa-fg-z]`, `[g-za-f0-9A-F]`},
		{"重なる", `[0-9A-Fa-fe-z]`, `[e-z0-9a-fA-F]`},
		{"前の範囲に含まれる", `[0-9A-Fa-zc-d]`, `[c-da-z0-9A-F]`},
	} {
		if a, b := dump(c.ascending), dump(c.shuffled); a != b {
			t.Errorf("%s: %s と %s が違う集合になった\n%s\n%s", c.name, c.ascending, c.shuffled, a, b)
		}
	}
}

// FindRunesSpans (third_party/regexp2/spans.go) は、作業領域を全部の正規表現で使い回す。グループの数・後戻りの深さ・グループの番号の付き方が違う正規表現を
// 複数の goroutine で入れ替わりに当てて、使い回さない FindRunesMatchStartingAt と同じ位置になることを見る。
func TestFindRunesSpansMatchesFindRunesMatch(t *testing.T) {
	var res []*regexp2.Regexp
	for _, pattern := range []string{
		`b`, `(?!)`, `()`, `(a)|(b)`, `(?:(a)|(b)|(c))*`, `(a*)(b*)c\1`, `((a)(b)?)+c`, `(x)?(?=(y))`, `(a|ab)(c|bcd)(d*)`, `(?<7>a)(?<3>b)?`, `(?(1)a|(b))*c`,
		strings.Repeat(`(a)?b?`, 20) + `c`, `(?:a|b|c)*(?:(d)|e)`,
	} {
		res = append(res, regexp2.MustCompile(pattern, regexp2.OptionMaxBacktrackingStackSize(-1)))
	}
	texts := []string{"", "b", "aab", "abcabcd", "xyyx", "abababcabab", strings.Repeat("abc", 300) + "d"}
	const groups = 45
	var wg sync.WaitGroup
	matched := make([]int, 4)
	for worker := range matched {
		wg.Go(func() {
			for i := range len(res) * len(texts) * 3 {
				k := i*(worker+1) + worker
				re, text := res[k%len(res)], []rune(texts[k/len(res)%len(texts)])
				start := i % (len(text) + 1)
				m, err := re.FindRunesMatchStartingAt(text, start)
				if err != nil {
					t.Error(err)
				}
				var want []int
				if m != nil {
					matched[worker]++
					want = slices.Repeat([]int{-1}, 2*(groups+1))
					for _, g := range re.GetGroupNumbers() {
						if group := m.GroupByNumber(g); len(group.Captures) > 0 {
							want[2*g], want[2*g+1] = group.RuneIndex, group.RuneIndex+group.RuneLength
						}
					}
				}
				if got, err := re.FindRunesSpans(text, start, groups); err != nil || !slices.Equal(got, want) {
					t.Errorf("%q を %q の %d から: %v %v、期待 %v", re, string(text), start, got, err, want)
				}
			}
		})
	}
	wg.Wait()
	if slices.Min(matched) < 50 {
		t.Fatalf("一致した組が少なすぎる: %v", matched)
	}
}

// 位置を絞る関数を渡しても、最初の字は regexp2 が直接探す。やめても答えは同じで、まれな字で始まる正規表現が何倍も遅くなるだけなので、尋ねた回数で見る。
func TestSetFindStartKeepsTheOwnSearch(t *testing.T) {
	re, asked := regexp2.MustCompile(`版`), 0
	re.SetFindStart(func(*regexp2.Runner) bool { asked++; return true })
	spans, err := re.FindRunesSpans([]rune(strings.Repeat("あ", 1_000)+"版"), 0, 0)
	if err != nil || !slices.Equal(spans, []int{1_000, 1_001}) {
		t.Fatalf("一致の位置: %v %v", spans, err)
	}
	if asked > 5 {
		t.Errorf("最初の字が 1 か所にしか無いのに、始まりうるかを %d か所で尋ねた", asked)
	}
}

// 作業領域は、前に当てた正規表現に足りる大きさのまま残る。小さい正規表現の後に、後戻りの多い正規表現を当てても足りる。
func TestFindRunesSpansGrowsStorageLeftBySmallerPattern(t *testing.T) {
	small := regexp2.MustCompile(`a`, regexp2.OptionMaxBacktrackingStackSize(-1))
	large := regexp2.MustCompile(strings.Repeat(`(?:a|ab)`, 80)+`c`, regexp2.OptionMaxBacktrackingStackSize(-1))
	text := []rune(strings.Repeat("a", 80) + "c")
	// sync.Pool を空にして、次に使う作業領域を small の大きさで作らせる
	runtime.GC()
	runtime.GC()
	if _, err := small.FindRunesSpans(text, 0, 0); err != nil {
		t.Fatal(err)
	}
	if spans, err := large.FindRunesSpans(text, 0, 0); err != nil || !slices.Equal(spans, []int{0, len(text)}) {
		t.Errorf("一致の位置: %v %v、期待 [0 %d]", spans, err, len(text))
	}
}

// 集合に入るかは、0〜127 の字は表で、それより後ろは範囲で引く (third_party/regexp2/README.md の「直した所」の 5)。
// 集合の書き方 (否定・カテゴリ・引き算) ごとに、表の境目をまたぐ字で、集合の意味どおりに当たることを見る。
func TestRegexp2ClassMembership(t *testing.T) {
	hexOrKana := func(r rune) bool { return '0' <= r && r <= '9' || 'a' <= r && r <= 'f' || 'ぁ' <= r && r <= 'ん' }
	for _, c := range []struct {
		class string
		want  func(rune) bool
	}{
		{`[0-9a-fぁ-ん]`, hexOrKana},
		{`[^0-9a-fぁ-ん]`, func(r rune) bool { return !hexOrKana(r) }},
		{`[\x00-\x7E]`, func(r rune) bool { return r <= 0x7E }},
		{`[\x7F-\x80]`, func(r rune) bool { return r == 0x7F || r == 0x80 }},
		{`[a-z-[aeiou]]`, func(r rune) bool { return 'a' <= r && r <= 'z' && !strings.ContainsRune("aeiou", r) }},
		{`[\p{Lu}0-9]`, func(r rune) bool { return unicode.IsUpper(r) || '0' <= r && r <= '9' }},
		{`[^\p{Lu}]`, func(r rune) bool { return !unicode.IsUpper(r) }},
	} {
		re := regexp2.MustCompile(`\G`+c.class, regexp2.OptionMaxBacktrackingStackSize(-1))
		for _, block := range [][2]rune{{0, 0x180}, {'ぁ' - 2, 'ん' + 2}} {
			for r := block[0]; r <= block[1]; r++ {
				spans, err := re.FindRunesSpans([]rune{r}, 0, 0)
				if err != nil || (spans != nil) != c.want(r) {
					t.Errorf("%s が %U に当たるか: %v %v、期待 %v", c.class, r, spans != nil, err, c.want(r))
				}
			}
		}
	}
}

// 次の 1 字だけで外れると決まる選択肢は、戻り先を積まずに飛ばす (third_party/regexp2/README.md の「直した所」の 6)。
// 最初の命令 (1 字・文字列・集合・それ以外) と並びの違う選択肢を 5 字までの文字列の全部に当て、同じ左からの優先を持つ標準の regexp と同じ位置になることを見る。
// 否定の先読みは標準の regexp に無いので、続きの字から答えを決めて比べる。
func TestRegexp2SkipsOnlyAlternativesThatFail(t *testing.T) {
	var texts [][]rune
	for prev := [][]rune{{}}; len(prev[0]) <= 5; {
		var next [][]rune
		for _, p := range prev {
			for _, r := range "abcあい" {
				next = append(next, append(slices.Clone(p), r))
			}
		}
		texts, prev = append(texts, prev...), next
	}
	compile := func(pattern string) *regexp2.Regexp {
		return regexp2.MustCompile(pattern, regexp2.OptionMaxBacktrackingStackSize(-1))
	}
	for _, pattern := range []string{
		`c(?:a|ab|[bc]|あい|あ)`, `(?:ab|a|b?|c)(?:あい|い)`, `(?:(?:b|c)a|[あい]+b|bc|)c`, `a(?:い|(?:b|あ)い|c)*b`, `(?:[ab]|あ[いc]|c$)(?:c|あ|$)`,
	} {
		ours, std := compile(pattern), regexp.MustCompile(pattern)
		for _, text := range texts {
			var want []int
			if at := std.FindStringIndex(string(text)); at != nil {
				want = []int{utf8.RuneCountInString(string(text)[:at[0]]), utf8.RuneCountInString(string(text)[:at[1]])}
			}
			if got, err := ours.FindRunesSpans(text, 0, 0); err != nil || !slices.Equal(got, want) {
				t.Errorf("%q を %q に当てた位置: %v %v、期待 %v", pattern, string(text), got, err, want)
			}
		}
	}
	for ahead, follows := range map[string][]string{`b`: {"b"}, `[bい]`: {"b", "い"}, `あい`: {"あい"}, `bc|あ|cc`: {"bc", "あ", "cc"}} {
		re := compile(`a(?!` + ahead + `)`)
		for _, text := range texts {
			var want []int
			for i, r := range text {
				rest := string(text[i+1:])
				if r == 'a' && !slices.ContainsFunc(follows, func(f string) bool { return strings.HasPrefix(rest, f) }) {
					want = []int{i, i + 1}
					break
				}
			}
			if got, err := re.FindRunesSpans(text, 0, 0); err != nil || !slices.Equal(got, want) {
				t.Errorf("%q を %q に当てた位置: %v %v、期待 %v", re, string(text), got, err, want)
			}
		}
	}
}

// 決まった並びの中に U+FFFF があっても、前に何字あっても当たる (third_party/regexp2/README.md の「直した所」の 7。上流は並びを飛び越す)。
func TestRegexp2FindsSequencesWithFFFF(t *testing.T) {
	for _, hit := range []string{"\uffffa", "a\uffffb", "ab\uffff"} {
		re := regexp2.MustCompile(hit, regexp2.OptionMaxBacktrackingStackSize(-1))
		for before := range 2 * len([]rune(hit)) {
			text := []rune(strings.Repeat("x", before) + hit)
			if spans, err := re.FindRunesSpans(text, 0, 0); err != nil || !slices.Equal(spans, []int{before, len(text)}) {
				t.Errorf("%+q を %+q に当てた位置: %v %v、期待 [%d %d]", hit, string(text), spans, err, before, len(text))
			}
		}
	}
}

// 上流が節を書き換えるときに、当たりを落とす書き方 (third_party/regexp2/README.md の「直した所」の番号ごとに並べる)。
func TestRegexp2RewritesKeepMatches(t *testing.T) {
	for _, c := range []struct {
		pattern, text string
		want          []int
	}{
		// 8. 1 字だけ抜く集合
		{`(?:^|;)[^a]`, ";ab", []int{0, 1}},
		{`(?:^|;)[^,]b`, ";ab", []int{0, 3}},
		{`(?:^|、)([^、]+?い)、`, "でも、これは努力じゃない、仕組み", []int{2, 13}},
		{`(?:\Z|;).`, ";ab", []int{0, 2}},
		{`x*[^😀]`, "x_", []int{0, 2}},
		{`x|[^😀]`, "x_", []int{0, 1}},
		{`x*[^\U0010ffff]`, "x_", []int{0, 2}},
		{`御[中社]|.様|.殿`, "御中", []int{0, 2}},
		{`ab?|.c|.d`, "a", []int{0, 1}},
		{`[ab][cd]|[^a]x|[^a]b`, "ac", []int{0, 2}},
		{`[^😀]b|[^😀]c|d[ef]`, "😁b", []int{0, 2}},
		{`[^\uffff]b|[^\uffff]c|d[ef]`, "😀b", []int{0, 2}},
		// 9. まとめると、1 つの範囲だけ抜く形になる集合
		{`版(?:[^、a]|[^、b]|[あい])`, "版あ", []int{0, 2}},
		{`(?:[^、a]|[^、b]|あ)版`, "あ版", []int{0, 2}},
		{`版(?:[^ac]|a|c)`, "版c", []int{0, 2}},
	} {
		m, err := MustCompile(c.pattern, 0).Search(NewText(c.text), 0, NoEnd)
		if err != nil || m == nil || !slices.Equal(m.spans[:2], c.want) {
			t.Errorf("%+q を %+q に当てた位置が、本家の re の %v と違う: %v %v", c.pattern, c.text, c.want, m, err)
		}
	}
}

// ? を直に重ねた形は、1 つの ? と同じ命令になる (third_party/regexp2/README.md の「直した所」の 10)。
// 重なったまま残しても答えは同じで、重ねた数と並べた数で所要だけが伸びるので、本家の記録との比べでは気づけない。
func TestRegexp2MergesNestedOptionals(t *testing.T) {
	codes := func(pattern string) []int {
		tree, err := syntax.Parse(pattern, syntax.ParseOptions{})
		if err != nil {
			t.Fatal(err)
		}
		code, err := syntax.Write(tree)
		if err != nil {
			t.Fatal(err)
		}
		return code.Codes
	}
	for _, c := range []struct{ nested, single string }{
		{`の(?:(?:(?:版本)?)?)?様`, `の(?:版本)?様`},
		{`の(?:(?:(版|本い)??)??)??様`, `の(?:(版|本い))??様`},
	} {
		if got, want := codes(c.nested), codes(c.single); !slices.Equal(got, want) {
			t.Errorf("%s の命令が %s と違う\n%v\n%v", c.nested, c.single, got, want)
		}
	}
}

// 集合の番号を引く鍵から作り直した集合は、元と同じ集合になる (third_party/regexp2/README.md の「直した所」の 11 で、書く側と読む側を揃えて直した)。
func TestRegexp2CharSetSurvivesItsKey(t *testing.T) {
	for _, class := range []string{`[^a\x{E000}-\x{FFFF}]`, `[\x{D83D}-\x{DE00}あ-ん\x{1F600}-\x{10FFFF}]`, `[\p{Lu}\P{Nd}a-z-[aeiou]]`} {
		tree, err := syntax.Parse(class, syntax.ParseOptions{})
		if err != nil {
			t.Fatal(err)
		}
		node := tree.Root
		for node.Set == nil {
			node = node.Children[0]
		}
		if got := syntax.NewCharSetRuntime(string(node.Set.Hash())); !got.Equals(node.Set) {
			t.Errorf("%s が %s になった", class, got.String())
		}
	}
}
