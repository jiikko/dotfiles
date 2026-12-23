package pyre

import (
	"fmt"
	"math"
	"strings"
	"sync"

	"github.com/dlclark/regexp2/v2"

	"ja-writing/internal/pyunicode"
)

// NoEnd は endpos を指定しないときの値 (sys.maxsize)。
const NoEnd = math.MaxInt

// form は同じパターンを regexp2 のどの形で動かすか。
type form int

const (
	formSearch    form = iota // そのまま。どこからでも探す
	formMatch                 // 探索の開始位置に張り付ける (match)
	formFullmatch             // 開始位置から末尾までを覆う (fullmatch)
	formPastEnd               // pos > endpos の match (空の一致だけ。emitter.pastEnd)
	formAdvance               // 直前の一致が空だったときの次の探索。開始位置の空の一致を断る (Python 3.7 以降の規則)
	formCount
)

type compiled struct {
	once sync.Once
	re   *regexp2.Regexp
	err  error
}

// Pattern は re.Pattern。compile した後は複数の goroutine から使える。
type Pattern struct {
	pattern    string
	given      int // 渡されたフラグ (corePastEnd が読み直すときに使う)
	flags      int
	groups     int
	groupIndex map[string]int
	groupNames []string
	closeRank  []int
	core       string
	filter     string  // search の開始位置の絞り込み (startfilter.go)
	needs      needs   // 当たる文字列が必ず含むもの (needs.go)
	starts     *starts // 一致が始まりうる位置 (starts.go)
	forms      [formCount]compiled
}

// Compile は re.compile(pattern, flags)。search の形の regexp2 まで組み、regexp2 に直せないパターンもここで誤りにする (利用者が書いたパターンを受ける所のため)。
func Compile(pattern string, flags int) (*Pattern, error) {
	p, err := translate(pattern, flags)
	if err != nil {
		return nil, err
	}
	if _, err := p.regexp(formSearch); err != nil {
		return nil, err
	}
	return p, nil
}

// MustCompile はコードに書いたパターン用の Compile。読めなければ panic する。
// regexp2 は照合の形ごとに、初めて使うときに組む。ここで search の形を組まない: match にだけ使うパターンや一度も当てないパターンが、
// 1 回の実行で読むパターンの 3〜5 割あり、小さい文書では組む手間が照合より重い。
func MustCompile(pattern string, flags int) *Pattern {
	p, err := translate(pattern, flags)
	if err != nil {
		panic(err)
	}
	return p
}

// translate はパターンを読み、regexp2 の字面に直す (regexp2 はまだ組まない)。
func translate(pattern string, flags int) (*Pattern, error) {
	res, perr := parsePattern(pyunicode.Runes(pattern), flags)
	if perr != nil {
		return nil, perr
	}
	core, err := emitCore(res, false)
	if err != nil {
		return nil, err
	}
	p := &Pattern{
		pattern: pattern, given: flags, flags: res.flags, groups: res.groups, groupIndex: map[string]int{}, core: core, filter: res.state.searchFilter(res.body, res.flags),
		needs: needsOf(res.body, res.flags), starts: res.state.startsOf(res.body, res.flags), groupNames: make([]string, res.groups+1), closeRank: closeRanks(res.body, res.groups),
	}
	for name, i := range res.state.groupDict {
		p.groupIndex[name] = i
		p.groupNames[i] = name
	}
	return p, nil
}

// emitCore は構文木を regexp2 の字面に直す。pastEnd は pos > endpos の match 用の字面にする (emitter.pastEnd)。
func emitCore(res *parsed, pastEnd bool) (string, error) {
	em := &emitter{st: res.state}
	em.explicit = em.needsExplicit(res.body)
	em.pastEnd = pastEnd
	var b strings.Builder
	if err := em.seq(&b, res.body, res.flags); err != nil {
		return "", err
	}
	return b.String(), nil
}

// corePastEnd は pos > endpos の match 用の字面。めったに使わないので持っておかず、使うときにパターンを読み直して作る。
func (p *Pattern) corePastEnd() (string, error) {
	res, err := parsePattern(pyunicode.Runes(p.pattern), p.given)
	if err != nil {
		return "", err
	}
	return emitCore(res, true)
}

// closeRanks はグループの閉じ括弧が (パターンの中で) 何番目に来るか。lastindex を決める。
func closeRanks(body seq, groups int) []int {
	ranks := make([]int, groups+1)
	next := 0
	var walk func(s seq)
	walk = func(s seq) {
		for _, n := range s {
			walk(n.sub)
			for _, alt := range n.alts {
				walk(alt)
			}
			if n.op == opSubpattern && n.group != 0 {
				ranks[n.group] = next
				next++
			}
		}
	}
	walk(body)
	return ranks
}

func (p *Pattern) regexp(f form) (*regexp2.Regexp, error) {
	c := &p.forms[f]
	c.once.Do(func() {
		src := p.core
		// formAdvance には足さない: 絞り込みがあるのは先頭が字の集合のパターンで、空の一致をしないので、空の一致のあとの探索 (formAdvance) は起きない。
		if p.filter != "" && f == formSearch {
			src = p.filter + "(?:" + src + ")"
		}
		switch f {
		case formMatch:
			src = `\G(?:` + src + `)`
		case formPastEnd:
			if src, c.err = p.corePastEnd(); c.err != nil {
				return
			}
			src = `\G(?:` + src + `)`
		case formFullmatch:
			src = `\G(?:` + src + `)\z`
		case formAdvance:
			src = `(?:` + src + `)(?!\G)`
		default:
		}
		c.re, c.err = regexp2.Compile(src, regexp2.OptionMaxBacktrackingStackSize(-1))
		if c.err != nil {
			c.err = fmt.Errorf("パターン %q を regexp2 に直した %q が compile できません: %w", p.pattern, src, c.err)
			return
		}
		if p.starts != nil && (f == formSearch || f == formAdvance) {
			c.re.SetFindStart(p.starts.find)
		}
	})
	return c.re, c.err
}

// Pattern は元のパターンの文字列。
func (p *Pattern) Pattern() string { return p.pattern }

// Flags は re.Pattern.flags (UNICODE / ASCII の補いと、パターンの中のフラグを含む)。
func (p *Pattern) Flags() int { return p.flags }

// Groups は捕獲するグループの数。
func (p *Pattern) Groups() int { return p.groups }

// GroupIndex は名前付きのグループの名前と番号 (写しを返す)。
func (p *Pattern) GroupIndex() map[string]int {
	out := make(map[string]int, len(p.groupIndex))
	for k, v := range p.groupIndex {
		out[k] = v
	}
	return out
}

// Text は検索する文字列。コードポイントの列に直したものを持つので、同じ文字列を多くのパターンに当てるときは 1 回だけ作って使い回す。
type Text struct {
	runes []rune
	marks markSet // runes の全体の印 (needs.go)
}

// NewText は文字列 (WTF-8) を Text にする。
// 同じ行や文書全体に多くのパターンを当てるので、直した並びを覚えて使い回す。
// 並びは共有するので、Text と照合 (regexp2 も) は並びを読むだけにする (書き換えると、同じ文字列の別の Text が変わる)。
func NewText(s string) Text {
	textCache.mu.Lock()
	defer textCache.mu.Unlock()
	if t, ok := textCache.texts[s]; ok {
		return t
	}
	runes := pyunicode.Runes(s)
	t := Text{runes, newMarkSet(runes)}
	bytes := len(s) + 4*cap(t.runes) + 8*cap(t.marks) + textCacheSlot
	textCache.bytes += bytes
	if textCache.texts == nil || textCache.bytes > textCacheLimit {
		textCache.texts, textCache.bytes = map[string]Text{}, bytes
	}
	textCache.texts[s] = t
	return t
}

const (
	// textCacheLimit は、覚えておくのに使うメモリの見積もりの上限。超えたら全部忘れる。
	// 文書全体の文字列は何度も渡される。1 字 1 バイトの文書では 1 本が元の 9〜13 倍になるので、8MB だと 500KB の英文で忘れ続けて遅くなる。
	textCacheLimit = 16 << 20
	// textCacheSlot は 1 本ごとに足す、map の置き場と確保の端数の見積もり。数えないと、短い文字列の多い文書で上限の何倍も使う。
	textCacheSlot = 128
)

var textCache struct {
	mu    sync.Mutex
	texts map[string]Text
	bytes int
}

// Len はコードポイントの数。
func (t Text) Len() int { return len(t.runes) }

// Slice は [start, end) の字の列を文字列にする。
func (t Text) Slice(start, end int) string { return pyunicode.FromRunes(t.runes[start:end]) }

// String は全体を文字列にする。
func (t Text) String() string { return pyunicode.FromRunes(t.runes) }

// Match は re.Match。
type Match struct {
	re    *Pattern
	text  Text
	spans []int // 2 * (グループ数 + 1)。参加しなかったグループは -1, -1
}

// Pattern はこの一致を作ったパターン。
func (m *Match) Pattern() *Pattern { return m.re }

// Span は group 番号のグループの [start, end)。参加しなかったグループは -1, -1。範囲外の番号も -1, -1。
func (m *Match) Span(group int) (start, end int) {
	if group < 0 || group > m.re.groups {
		return -1, -1
	}
	return m.spans[2*group], m.spans[2*group+1]
}

// Start はグループの始まり (参加しなかったら -1)。
func (m *Match) Start(group int) int { s, _ := m.Span(group); return s }

// End はグループの終わり (参加しなかったら -1)。
func (m *Match) End(group int) int { _, e := m.Span(group); return e }

// Group はグループの文字列。参加しなかったグループ・範囲外の番号は ok が偽。
func (m *Match) Group(group int) (s string, ok bool) {
	start, end := m.Span(group)
	if start < 0 {
		return "", false
	}
	return m.text.Slice(start, end), true
}

// Str は参加しなかったグループ (None) を区別できる文字列。
type Str struct {
	Value string
	Set   bool
}

// Groups は 1 番から最後のグループの文字列。
func (m *Match) Groups() []Str {
	out := make([]Str, m.re.groups)
	for g := 1; g <= m.re.groups; g++ {
		s, ok := m.Group(g)
		out[g-1] = Str{s, ok}
	}
	return out
}

// GroupDict は名前付きのグループの名前から文字列への写し。
func (m *Match) GroupDict() map[string]Str {
	out := make(map[string]Str, len(m.re.groupIndex))
	for name, g := range m.re.groupIndex {
		s, ok := m.Group(g)
		out[name] = Str{s, ok}
	}
	return out
}

// LastIndex は最後に閉じた捕獲グループの番号 (無ければ ok が偽)。
// 一致したグループのうち末尾が最も後ろのもの、同じ末尾なら閉じ括弧が後ろのものを選ぶ推定で、Python の値と食い違いうる。
// Python は成功した経路で最後に実行された閉じを返すが、regexp2 は閉じた順を返さず、位置と閉じ括弧の並びから復元できない。
// 同じ位置で閉じる 2 つのグループの、実行の順と閉じ括弧の並びが逆になる形 (`(?:(?P<a>x*$)|(?P<b>y))*` を "y" に search すると、Python は a、ここは b) と、
// 先読みの中のグループが後のグループより遠くまで進む形で外れる。規則を複雑にして当たる形を増やしても、実行の順は復元できない (README の「揃わない範囲」)。
func (m *Match) LastIndex() (index int, ok bool) {
	bestEnd, bestRank := -1, -1
	for g := 1; g <= m.re.groups; g++ {
		start, end := m.Span(g)
		if start < 0 {
			continue
		}
		if end > bestEnd || end == bestEnd && m.re.closeRank[g] > bestRank {
			index, bestEnd, bestRank, ok = g, end, m.re.closeRank[g], true
		}
	}
	return index, ok
}

// LastGroup は LastIndex のグループの名前 (名前が無いときは ok が偽)。
func (m *Match) LastGroup() (name string, ok bool) {
	index, found := m.LastIndex()
	if !found || m.re.groupNames[index] == "" {
		return "", false
	}
	return m.re.groupNames[index], true
}

func clamp(v, n int) int { return min(max(v, 0), n) }

// run は rs[:endpos] の中で、pos から探して最初の一致を返す。
func (p *Pattern) run(f form, t Text, pos, endpos int) (*Match, error) {
	if p.needs.absentFrom(t.marks) {
		return nil, nil
	}
	pos, endpos = clamp(pos, t.Len()), clamp(endpos, t.Len())
	runes := t.runes[:endpos]
	if pos > endpos {
		// 本家は pos > endpos の match だけが、字を読まない (空の) 一致を返す。search / fullmatch / finditer は一致しない
		if f != formMatch {
			return nil, nil
		}
		f, runes = formPastEnd, t.runes[:pos]
	}
	re, err := p.regexp(f)
	if err != nil {
		return nil, err
	}
	spans, err := re.FindRunesSpans(runes, pos, p.groups)
	if err != nil {
		return nil, fmt.Errorf("パターン %q の照合に失敗しました: %w", p.pattern, err)
	}
	// formPastEnd は rs[:pos] の末尾 (pos) から探すので、一致は必ず空になる。長さは見ない。
	if spans == nil {
		return nil, nil
	}
	return &Match{re: p, text: t, spans: spans}, nil
}

// Search は pattern.search(string, pos, endpos)。一致しなければ nil。
func (p *Pattern) Search(t Text, pos, endpos int) (*Match, error) {
	return p.run(formSearch, t, pos, endpos)
}

// Match は pattern.match(string, pos, endpos)。
func (p *Pattern) Match(t Text, pos, endpos int) (*Match, error) {
	return p.run(formMatch, t, pos, endpos)
}

// FullMatch は pattern.fullmatch(string, pos, endpos)。
func (p *Pattern) FullMatch(t Text, pos, endpos int) (*Match, error) {
	return p.run(formFullmatch, t, pos, endpos)
}

// scan は finditer / findall / sub / split の共通の走査。match ごとに visit を呼び、false を返したら止める。
// 直前の一致が空だったら、次の探索は開始位置に空の一致を許さない (Python 3.7 以降)。
func (p *Pattern) scan(t Text, pos, endpos int, visit func(*Match) (bool, error)) error {
	start, advance := clamp(pos, t.Len()), false
	for {
		f := formSearch
		if advance {
			f = formAdvance
		}
		m, err := p.run(f, t, start, endpos)
		if err != nil || m == nil {
			return err
		}
		if more, err := visit(m); err != nil || !more {
			return err
		}
		advance = m.spans[0] == m.spans[1]
		start = m.spans[1]
	}
}

// Finditer は pattern.finditer(string, pos, endpos) の全部の一致。
func (p *Pattern) Finditer(t Text, pos, endpos int) ([]*Match, error) {
	var out []*Match
	err := p.scan(t, pos, endpos, func(m *Match) (bool, error) {
		out = append(out, m)
		return true, nil
	})
	return out, err
}

// Findall は pattern.findall。グループが無ければ一致した文字列、1 つなら そのグループ、2 つ以上ならグループの文字列の列を 1 要素にする
// (参加しなかったグループは空の文字列)。戻り値の各要素は、前の 2 つでは長さ 1 の列。
func (p *Pattern) Findall(t Text, pos, endpos int) ([][]string, error) {
	var out [][]string
	err := p.scan(t, pos, endpos, func(m *Match) (bool, error) {
		switch p.groups {
		case 0:
			s, _ := m.Group(0)
			out = append(out, []string{s})
		default:
			row := make([]string, p.groups)
			for g := 1; g <= p.groups; g++ {
				row[g-1], _ = m.Group(g)
			}
			out = append(out, row)
		}
		return true, nil
	})
	return out, err
}

// Subn は pattern.subn(repl, string, count) (repl は置換の書式)。count が 0 なら全部置き換える。
func (p *Pattern) Subn(repl string, t Text, count int) (string, int, error) {
	tmpl, err := p.ParseTemplate(repl)
	if err != nil {
		return "", 0, err
	}
	return p.subn(func(m *Match) (string, error) { return tmpl.expand(m), nil }, t, count)
}

// SubnFunc は repl が関数のときの pattern.subn。
func (p *Pattern) SubnFunc(repl func(*Match) string, t Text, count int) (string, int, error) {
	return p.subn(func(m *Match) (string, error) { return repl(m), nil }, t, count)
}

// Sub は pattern.sub (置換の書式)。
func (p *Pattern) Sub(repl string, t Text, count int) (string, error) {
	s, _, err := p.Subn(repl, t, count)
	return s, err
}

// SubFunc は repl が関数のときの pattern.sub。
func (p *Pattern) SubFunc(repl func(*Match) string, t Text, count int) (string, error) {
	s, _, err := p.SubnFunc(repl, t, count)
	return s, err
}

func (p *Pattern) subn(repl func(*Match) (string, error), t Text, count int) (string, int, error) {
	out := make([]byte, 0, 3*t.Len())
	last, n := 0, 0
	if count >= 0 {
		err := p.scan(t, 0, NoEnd, func(m *Match) (bool, error) {
			s, err := repl(m)
			if err != nil {
				return false, err
			}
			out = append(pyunicode.AppendRunes(out, t.runes[last:m.spans[0]]), s...)
			last = m.spans[1]
			n++
			return count == 0 || n < count, nil
		})
		if err != nil {
			return "", 0, err
		}
	}
	return string(pyunicode.AppendRunes(out, t.runes[last:])), n, nil
}

// Split は pattern.split(string, maxsplit)。グループがあればその文字列も間に入る (参加しなかったグループは Set が偽)。
func (p *Pattern) Split(t Text, maxsplit int) ([]Str, error) {
	var out []Str
	last, n := 0, 0
	if maxsplit >= 0 {
		err := p.scan(t, 0, NoEnd, func(m *Match) (bool, error) {
			out = append(out, Str{t.Slice(last, m.spans[0]), true})
			out = append(out, m.Groups()...)
			n++
			last = m.spans[1]
			return maxsplit == 0 || n < maxsplit, nil
		})
		if err != nil {
			return nil, err
		}
	}
	return append(out, Str{t.Slice(last, t.Len()), true}), nil
}

// Escape は re.escape。
func Escape(s string) string {
	const special = "()[]{}?*+-|^$\\.&~# \t\n\r\v\f"
	var sb strings.Builder
	for _, r := range pyunicode.Runes(s) {
		if r < 0x80 && strings.ContainsRune(special, r) {
			sb.WriteByte('\\')
		}
		sb.WriteString(pyunicode.FromRunes([]rune{r}))
	}
	return sb.String()
}
