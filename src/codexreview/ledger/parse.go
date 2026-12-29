// Package ledger は codex のレビューの周の出力 (skill codex-review の templates/round-output.md の形) を読み、
// 全部の周を合わせた最終の台帳を組む。
//
// 周の出力は codex が書く文なので、決めた形から少しずつ外れる (1 行に判定が 2 つ・場所がリンク・表と箇条書きの混在)。
// 読み取れなかった行は捨てずに Output.Unparsed へ残し、台帳にそのまま出す: 捨てると、指摘が 1 件消えたことに誰も気づけない。
package ledger

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

// Status は項目の状態。
type Status int

// 状態の語は templates/round-output.md が周に書かせるもの。NotReproduced と NotRun は判定にだけ現れ、項目の状態を変えない。
const (
	Unknown Status = iota
	Reported
	Suspected
	Risk
	Confirmed
	Proven
	Rejected
	Duplicate
	NotReproduced
	NotRun
)

func (s Status) String() string {
	switch s {
	case Reported:
		return "指摘"
	case Suspected:
		return "要確認"
	case Risk:
		return "未確認リスク"
	case Confirmed:
		return "確定"
	case Proven:
		return "確定 (実験)"
	case Rejected:
		return "却下"
	case Duplicate:
		return "重複"
	case NotReproduced:
		return "再現せず (実験)"
	case NotRun:
		return "実験できず"
	case Unknown:
	}
	return "不明"
}

// Item は周が「新しい項目」に挙げた 1 件。
type Item struct {
	ID       string
	Round    string // 挙げた周
	Loc      string // file:line (周が書いたとおり)
	Title    string
	Severity string // P0〜P3。読み取れなければ空
	Status   Status
	Body     string // 発火条件と根拠
}

// File は場所の欄の、最初のファイルのパス。読み取れなければ空。
func (it Item) File() string {
	if m := fileLineRe.FindStringSubmatch(it.Loc); m != nil {
		return m[1]
	}
	if !strings.ContainsAny(it.Loc, " \n") && strings.ContainsAny(it.Loc, "./") {
		return it.Loc // 行番号の無い書き方
	}
	return ""
}

// Verdict は周が「判定」に書いた 1 件。
type Verdict struct {
	ID       string
	Round    string
	Status   Status
	Rep      string // Duplicate の代表の ID
	Evidence string
}

// Output は 1 つの周の出力を読んだ結果。
type Output struct {
	Round     string
	Failed    bool // 本文が無いか、失敗した周
	Shapeless bool // 本文はあるが「新しい項目」の見出しが無い (項目を 1 件も読み取れない)
	Items     []Item
	Verdicts  []Verdict
	Seen      []string // 「見た範囲」の行
	Unbroken  []string // 「壊せなかった箇所」の行
	Mutations []string // 「当てた変異」の行 (変異の周だけが書く)
	Unparsed  []string // 「新しい項目」「判定」のうち、読み取れなかった行
}

const (
	headItems     = "新しい項目"
	headVerdicts  = "判定"
	headSeen      = "見た範囲"
	headUnbroken  = "壊せなかった箇所"
	headMutations = "当てた変異"
)

// FailedText は失敗した周の出力の代わりに書く文。
const FailedText = "(この周は失敗)"

var (
	headingRe = regexp.MustCompile(`^(#{1,6})\s+(?:\d+\s*[.．)]\s*)?(\S.*?)\s*$`)
	idPattern = `[A-Za-z][A-Za-z0-9_]*-\d+`
	bulletRe  = regexp.MustCompile(`^(\s*)(?:[-*+]|\d+[.)])\s+(.*)$`)
	// 項目と判定の行。ID の前後の `**` とバッククォートは読み飛ばす
	entryRe      = regexp.MustCompile("^(\\s*)(?:[-*+]|\\d+[.)])\\s+[*`]*\\[(" + idPattern + ")\\][*`]*[\\s:：]*(.*)$")
	bareEntryRe  = regexp.MustCompile("^()[*`]*\\[(" + idPattern + ")\\][*`]*[\\s:：]*(.*)$")
	leadingIDRe  = regexp.MustCompile("^[\\s、,・と]*[*`]*\\[(" + idPattern + ")\\][*`]*[\\s:：]*")
	anyIDRe      = regexp.MustCompile(idPattern)
	severityRe   = regexp.MustCompile("^[\\s*`]*(?:重要度\\s*[:：]?\\s*)?[(（]?(P[0-3])(?:[\\s*`()（）]|$)")
	statusLeadRe = regexp.MustCompile("^[\\s*`]*(?:状態\\s*[:：]|→)?[\\s*`]*")
	noneRe       = regexp.MustCompile(`^[-*\s]*(?:該当)?(?:なし|無し|ありません)[。．.]?\s*(.*)$`)
	fieldSepRe   = regexp.MustCompile(`\s+/\s+|\s*／\s*`)
	mdLinkRe     = regexp.MustCompile("\\[`?([^\\]`]+)`?\\]\\(([^()\\s]+)\\)")
	// 場所。拡張子か dir を持つパスと、持たないが名前でファイルと分かるもの (Makefile・_zshrc) を拾う。時刻 (12:30) と host:port は拾わない
	fileLineRe = regexp.MustCompile("(" + pathChar + "*(?:[A-Za-z]" + pathChar + "*[./]|[./]" + pathChar + "*[A-Za-z]|[A-Z][A-Za-z]*file|_[A-Za-z])" + pathChar + "*)(?::|#L)\\d+")
)

const pathChar = "[^\\s`(（「」、,:：|]"

// Parse は 1 つの周の出力を読む。roots は、絶対パスで書かれた場所を相対パスに直すために落とす木 (周が読んだ worktree。後で消える)。
func Parse(round, text string, roots ...string) Output {
	out := Output{Round: round}
	if t := strings.TrimSpace(text); t == "" || strings.HasPrefix(t, FailedText) {
		out.Failed = true
		return out
	}
	sections, replaced, ok := splitSections(relativize(text, roots))
	out.Shapeless = !ok
	out.parseItems(sections[headItems])
	out.keepOwn(replaced)
	out.parseVerdicts(sections[headVerdicts])
	out.Seen = contentLines(sections[headSeen])
	out.Unbroken = contentLines(sections[headUnbroken])
	out.Mutations = contentLines(sections[headMutations])
	return out
}

// relativize は worktree の絶対パスを相対パスにし、ファイルへのリンクを素のパスに直す (URL のリンクは残す)。
func relativize(text string, roots []string) string {
	// 長いものから落とす: checkout の中に worktree があるとき、checkout を先に落とすと worktree の dir がパスの頭に残る
	roots = slices.SortedFunc(slices.Values(roots), func(a, b string) int { return len(b) - len(a) })
	for _, r := range roots {
		if r != "" {
			text = strings.ReplaceAll(text, strings.TrimSuffix(r, "/")+"/", "")
		}
	}
	return mdLinkRe.ReplaceAllStringFunc(text, func(m string) string {
		p := mdLinkRe.FindStringSubmatch(m)
		if strings.Contains(p[2], "://") {
			return m
		}
		return strings.TrimPrefix(p[2], "./")
	})
}

// splitSections は決まった見出しごとの行を返す。同じ見出しが 2 度あれば後のものを採る: 本文が前の周の出力を引用していることがあり、
// その周自身の節はいつも最後に来る。「新しい項目」の見出しが無ければ ok は false。
// コードブロックの中の `# …` (シェルのコメント) は節を終わらせない。決まった見出しはブロックの中でも数える (全体を囲って返すことがある)。
// replaced は、後の節に置き換わった「新しい項目」の行。
func splitSections(text string) (sections map[string][]string, replaced []string, ok bool) {
	sections = map[string][]string{}
	cur, depth, fences := "", 0, 0
	for line := range strings.Lines(text) {
		line = strings.TrimRight(line, " \t\r\n")
		// 全体を囲った出力の中にもコードブロックがあるので、段を数える。言語名の付いた囲みはいつも開く方
		if info, ok := strings.CutPrefix(strings.TrimSpace(line), "```"); ok && !strings.Contains(info, "```") {
			if info != "" || fences == 0 {
				fences++
			} else {
				fences--
			}
		}
		m := headingRe.FindStringSubmatch(line)
		if m == nil {
			if cur != "" {
				sections[cur] = append(sections[cur], line)
			}
			continue
		}
		if name := sectionName(m[2]); name != "" {
			cur, depth = name, len(m[1])
			if cur == headItems {
				replaced = append(replaced, sections[cur]...)
			}
			sections[cur] = nil
			ok = ok || cur == headItems
			continue
		}
		switch {
		case fences > 0:
			if cur != "" {
				sections[cur] = append(sections[cur], line)
			}
		case len(m[1]) <= depth: // 節の中の小見出し (#### P1 など) では終わらせない
			cur = ""
		}
	}
	return sections, replaced, ok
}

func sectionName(heading string) string {
	for _, n := range []string{headItems, headVerdicts, headSeen, headUnbroken, headMutations} {
		if strings.HasPrefix(strings.Trim(heading, "*「"), n) {
			return n
		}
	}
	return ""
}

// contentLines は、「なし」だけの行・空行・表の罫線・コードフェンスを除いた行。
func contentLines(lines []string) []string {
	var out []string
	for _, l := range lines {
		t := strings.TrimSpace(l)
		m := noneRe.FindStringSubmatch(t)
		if t == "" || strings.HasPrefix(t, "```") || strings.Trim(t, "|:- ") == "" || m != nil && m[1] == "" {
			continue
		}
		out = append(out, l)
	}
	return out
}

// isNone は「項目なし」と読んでよい行か。括弧の注は落としてよいが、後ろに文が続くなら読む人へ見せる。
func isNone(line string) bool {
	m := noneRe.FindStringSubmatch(line)
	return m != nil && (m[1] == "" || strings.HasPrefix(m[1], "(") || strings.HasPrefix(m[1], "（"))
}

// entry は項目か判定の 1 件分の行をつないだもの。
type entry struct{ id, text string }

// splitEntries は `- [ID] …` で始まる行ごとに、続きの行をつなげて返す。どの項目にも属さない行は rest に返す。
// 1 件目より深く字下げされた `- [ID]` は、その項目の中の箇条書きとして続きに含める。
// stray は、ID を読めない箇条書きのうち、前の項目の続きにせず rest へ返すもの。
func splitEntries(lines []string, bareOK, stray func(string) bool) (entries []entry, rest []string) {
	base, open := -1, false // open は、続きの行をつなげる項目があるか
	for _, l := range lines {
		t := strings.TrimSpace(l)
		if t == "" {
			continue
		}
		m := entryRe.FindStringSubmatch(l)
		if m == nil {
			if b := bareEntryRe.FindStringSubmatch(l); b != nil && bareOK(b[3]) {
				m = b
			}
		}
		if m != nil && (base < 0 || len(m[1]) <= base) {
			base = len(m[1])
			entries, open = append(entries, entry{id: m[2], text: m[3]}), true
			continue
		}
		if b := bulletRe.FindStringSubmatch(l); b != nil && len(b[1]) <= base && stray(b[2]) {
			open = false
		}
		if open {
			last := &entries[len(entries)-1]
			last.text += "\n" + t
			continue
		}
		if !isNone(t) && !strings.HasPrefix(t, "```") {
			rest = append(rest, t)
		}
	}
	return entries, rest
}

func hasSeverity(s string) bool { _, k := findSeverity(fieldSepRe.Split(s, -1)); return k > 0 }

func (o *Output) parseItems(lines []string) {
	entries, rest := splitEntries(lines, hasSeverity, hasSeverity)
	o.Unparsed = append(o.Unparsed, rest...)
	for _, e := range entries {
		o.Items = append(o.Items, parseItem(o.Round, e))
	}
}

// keepOwn は、後の節に置き換わった「新しい項目」のうち、この周自身が挙げたものと、ID を書き忘れたものを Unparsed に残す。
func (o *Output) keepOwn(replaced []string) {
	entries, rest := splitEntries(replaced, func(string) bool { return false }, hasSeverity)
	o.Unparsed = append(o.Unparsed, slices.DeleteFunc(rest, func(l string) bool { return !hasSeverity(l) })...)
	for _, e := range entries {
		kept := slices.ContainsFunc(o.Items, func(it Item) bool { return it.ID == e.id })
		if strings.HasPrefix(e.id, o.Round+"-") && !kept {
			o.Unparsed = append(o.Unparsed, "["+e.id+"] "+e.text)
		}
	}
}

// Trouble は、項目か判定を取りこぼした恐れがあるときの理由。
func (o Output) Trouble() string {
	switch {
	case o.Failed:
		return "本文が無い"
	case o.Shapeless:
		return "本文の見出しが決まった形ではないので、項目を読み取れない"
	case len(o.Unparsed) > 0:
		return fmt.Sprintf("項目か判定として読み取れなかった行が %d 行ある (台帳の「読み取れなかった行」)", len(o.Unparsed))
	}
	return ""
}

func findSeverity(fields []string) (sev string, index int) {
	for i, f := range fields {
		if m := severityRe.FindStringSubmatch(f); m != nil {
			return m[1], i
		}
	}
	return "", -1
}

// parseItem は `file:line / 見出し / 重要度 / 状態 / 発火条件と根拠` を欄に分ける。見出しと根拠の中の ` / ` で欄がずれるので、
// 重要度の欄 (無ければ状態の欄) を基準に左右を分ける。どちらも無ければ、本文を落とさず「指摘」のまま返す。
func parseItem(round string, e entry) Item {
	it := Item{ID: e.id, Round: round, Status: Reported}
	fields := fieldSepRe.Split(e.text, -1)
	sev, k := findSeverity(fields)
	it.Severity = sev
	if k == 0 && len(fields) > 1 { // 重要度を場所より先に書いた形
		fields, k = fields[1:], -1
	}
	it.Loc = strings.Trim(strings.TrimSpace(fields[0]), "`*")
	split := k // この欄より左が見出し
	at := k + 1
	if k < 0 {
		split = statusIndex(fields)
		at = split
	}
	if split < 0 {
		it.Body = joinFields(fields[1:])
		return it
	}
	it.Title = joinFields(fields[1:split])
	body := fields[at:]
	if len(body) > 0 {
		if v := parseStatus(body[0]); v.Status != Unknown {
			it.Status = v.Status
			body = append([]string{v.Evidence}, body[1:]...)
		}
	}
	it.Body = joinFields(body)
	return it
}

// statusIndex は状態の語だけが書かれた欄の位置 (場所の欄は除く)。無ければ -1。
func statusIndex(fields []string) int {
	for i, f := range fields {
		if v := parseStatus(f); i > 0 && v.Status != Unknown && v.Evidence == "" {
			return i
		}
	}
	return -1
}

func joinFields(fields []string) string {
	kept := make([]string, 0, len(fields))
	for _, f := range fields {
		if f = strings.TrimSpace(f); f != "" {
			kept = append(kept, f)
		}
	}
	return strings.Join(kept, " / ")
}

func (o *Output) parseVerdicts(lines []string) {
	hasStatus := func(s string) bool { return parseStatus(fieldSepRe.Split(s, -1)[0]).Status != Unknown }
	// ID を読めない判定の行は、続きにしてよい: その項目をほかの周も判定していなければ、台帳が「裏取りの周の判定が無い」で知らせる
	entries, rest := splitEntries(lines, hasStatus, func(string) bool { return false })
	o.Unparsed = append(o.Unparsed, rest...)
	for _, e := range entries {
		vs := parseVerdictLine(o.Round, e)
		if len(vs) == 0 {
			o.Unparsed = append(o.Unparsed, "["+e.id+"] "+e.text)
		}
		o.Verdicts = append(o.Verdicts, vs...)
	}
}

// parseVerdictLine は 1 行の判定を読む。`[a] 重複 ([c]) / [b] 重複 ([c]) / 根拠` のように 1 行に判定が並ぶことも、
// `[a]・[b] 確定 / 根拠` のように 1 つの判定に ID が並ぶこともある。根拠は、その行の全部の判定に付ける。
func parseVerdictLine(round string, e entry) []Verdict {
	fields := fieldSepRe.Split(e.text, -1)
	ids := []string{e.id}
	head := takeLeadingIDs(fields[0], &ids)
	v := parseStatus(head)
	rest := fields[1:]
	// 場所を書き直してから状態を書く形 (`[a] file:line / 確定 / 根拠`)
	if v.Status == Unknown && len(rest) > 0 {
		if v2 := parseStatus(rest[0]); v2.Status != Unknown {
			v2.Evidence = joinFields([]string{head, v2.Evidence})
			v, rest = v2, rest[1:]
		}
	}
	if v.Status == Unknown {
		return nil
	}
	var out []Verdict
	add := func(ids []string, v Verdict) {
		for _, id := range ids {
			out = append(out, Verdict{ID: id, Round: round, Status: v.Status, Rep: v.Rep, Evidence: v.Evidence})
		}
	}
	add(ids, v)
	for len(rest) > 0 {
		var more []string
		next := takeLeadingIDs(rest[0], &more)
		nv := parseStatus(next)
		if len(more) == 0 || nv.Status == Unknown {
			break
		}
		add(more, nv)
		rest = rest[1:]
	}
	if tail := joinFields(rest); tail != "" {
		for i := range out {
			out[i].Evidence = joinFields([]string{out[i].Evidence, tail})
		}
	}
	return out
}

// takeLeadingIDs は s の先頭に並ぶ [ID] を ids へ移し、残りを返す。
func takeLeadingIDs(s string, ids *[]string) string {
	for {
		m := leadingIDRe.FindStringSubmatch(s)
		if m == nil {
			return strings.TrimSpace(s)
		}
		*ids = append(*ids, m[1])
		s = s[len(m[0]):]
	}
}

// statusWords は先に当たったものを採る。「確定できない」のような打ち消しは「確定」より前に置く。
var statusWords = []struct {
	word   string
	status Status
}{
	{"確定でき", Suspected},
	{"確定せ", Suspected},
	{"未確定", Suspected},
	{"要確認", Suspected},
	{"未確認", Risk},
	{"確定", Confirmed},
	{"再現せず", NotReproduced},
	{"却下", Rejected},
	{"重複", Duplicate},
	{"指摘", Reported},
	{"組めなかった", NotRun},
	{"実験できず", NotRun},
	{"実験できなかった", NotRun},
	{"実行できなかった", NotRun},
}

// parseStatus は状態の語で始まる欄を読む。語の後ろの文は Evidence に返す。
func parseStatus(field string) Verdict {
	s := statusLeadRe.ReplaceAllString(field, "")
	for _, w := range statusWords {
		rest, ok := strings.CutPrefix(s, w.word)
		if !ok {
			continue
		}
		v := Verdict{Status: w.status}
		if w.word == "未確認" {
			rest = strings.TrimPrefix(rest, "リスク")
		}
		note, rest := cutParen(strings.TrimLeft(rest, "*`"))
		switch v.Status {
		case Confirmed:
			if strings.HasPrefix(note, "実験") {
				v.Status = Proven
				note = strings.TrimLeft(strings.TrimPrefix(note, "実験"), "。、 ")
			}
		case NotReproduced:
			note = strings.TrimLeft(strings.TrimPrefix(note, "実験"), "。、 ")
		case Duplicate:
			if v.Rep = anyIDRe.FindString(note); v.Rep == "" {
				v.Rep = anyIDRe.FindString(rest)
			}
			note = ""
		case Unknown, Reported, Suspected, Risk, Proven, Rejected, NotRun:
		}
		v.Evidence = joinFields([]string{note, strings.TrimLeft(strings.TrimPrefix(rest, "**"), " :：。、—-")})
		return v
	}
	return Verdict{Evidence: strings.TrimSpace(field)}
}

// cutParen は s の先頭の括弧 (半角でも全角でも) の中身と、その後ろを返す。括弧で始まらなければ中身は空。
func cutParen(s string) (inside, after string) {
	t := strings.TrimSpace(s)
	open, size := utf8.DecodeRuneInString(t)
	if open != '(' && open != '（' {
		return "", s
	}
	depth := 0
	for i, r := range t {
		switch r {
		case '(', '（':
			depth++
		case ')', '）':
			depth--
			if depth == 0 {
				return strings.TrimSpace(t[size:i]), t[i+utf8.RuneLen(r):]
			}
		}
	}
	return strings.TrimSpace(t[size:]), ""
}

// HasFileLine は文が file:line の形の場所を含むか。
func HasFileLine(s string) bool { return fileLineRe.MatchString(s) }
