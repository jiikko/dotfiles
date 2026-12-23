package visibility

import (
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"

	"ja-writing/internal/pyre"
	"ja-writing/internal/pystr"
	"ja-writing/internal/pyunicode"
)

var (
	containerMarker = pyre.NewLazy(`(?:[-+*]|\d{1,9}[.)])(?:[ \t]+|$)`, 0)
	setext          = pyre.NewLazy(`^ {0,3}(?:=+|-+)[ \t]*$`, 0)
	thematic        = pyre.NewLazy(`^ {0,3}(?:(?:\*[ \t]*){3,}|(?:-[ \t]*){3,}|(?:_[ \t]*){3,})$`, 0)
	fenceOpen       = pyre.NewLazy("^ {0,3}(`{3,}|~{3,})(.*)$", 0)
	atxHeading      = pyre.NewLazy(`^ {0,3}#{1,6}(?:[ \t]+|$)`, 0)
	physicalBreak   = pyre.NewLazy(`\r\n|\r|\n`, 0)
	tableDelimiter  = pyre.NewLazy(`[ \t]*:?-+:?[ \t]*`, 0)
	htmlDeclaration = pyre.NewLazy(`<![A-Z]`, 0)
	htmlRawStart    = pyre.NewLazy(`<(?:script|pre|style|textarea)(?:[ \t>]|$)`, pyre.IGNORECASE)
	htmlRawName     = pyre.NewLazy(`<([A-Za-z]+)`, 0)
	htmlTagStart    = pyre.NewLazy(`</?([A-Za-z][A-Za-z0-9-]*)(?:[ \t/>]|$)`, 0)
	htmlTagName     = pyre.NewLazy(`</?([A-Za-z][A-Za-z0-9-]*)`, 0)
)

var htmlBlockTags = func() map[string]bool {
	m := map[string]bool{}
	for _, t := range strings.Fields("address article aside base basefont blockquote body caption center col colgroup " +
		"dd details dialog dir div dl dt fieldset figcaption figure footer form frame " +
		"frameset h1 h2 h3 h4 h5 h6 head header hr html iframe legend li link main " +
		"menu menuitem nav noframes ol optgroup option p param section source summary " +
		"table tbody td tfoot th thead title tr track ul") {
		m[t] = true
	}
	return m
}()

// 本家は閉じ方の正規表現を行ごとに compile する (re のキャッシュが効く)。同じパターンを何度も pyre.Compile しない。
// 上限 (本家の re は 512 件を超えると捨てる) を置かない理由: 鍵は HTML ブロックの固定の終わりの形と、柵の (字, 幅) の組だけ。柵の幅は別々の幅が n 種類あるなら、
// その柵の行の長さの合計が n^2/2 以上になるので、読んだ文書の字数 L に対して幅は √(2L) 種類までで、字は ` と ~ の 2 つ。CLI は 1 回の実行で読む文書が限られるので、
// 増える量は読んだ量の平方根。常駐して無数の文書を読む使い方を足すなら、そのとき上限を置く。
var (
	compiledMu    sync.Mutex
	compiledCache = map[string]*pyre.Lazy{}
)

func cachedRegexp(pattern string, flags int) *pyre.Lazy {
	key := strconv.Itoa(flags) + ":" + pattern
	compiledMu.Lock()
	defer compiledMu.Unlock()
	p, ok := compiledCache[key]
	if !ok {
		p = pyre.NewLazy(pattern, flags)
		compiledCache[key] = p
	}
	return p
}

// Line は MarkdownLine (1 つの物理行の解析結果)。位置はコードポイントの添字。
type Line struct {
	Line         int
	Raw          string
	Start        int
	Ending       string
	ContentStart int
	Content      string
	// ContentColumn は入れ物 (引用・リスト) の端の桁。タブを 4 桁の区切りまで広げた行で数える (タブの無い行では ContentStart - Start と同じ)。
	ContentColumn int
	QuoteDepth    int
	ListItem      bool
	Kind          string
}

// ExpandedContent は、タブを 4 桁の区切りまで広げた行の、入れ物の端の桁から後ろ (タブの無い行は Content と同じ)。字下げを比べる・行の構造を読む側が使う。
func (l *Line) ExpandedContent() string {
	if !strings.Contains(l.Raw, "\t") {
		return l.Content
	}
	return str(expandTabs(runesOf(l.Raw))[l.ContentColumn:])
}

// Block は MarkdownBlock。Lines は Analysis.Lines と同じ *Line (kind を書き換えると両方に見える)。
type Block struct {
	Kind  string
	Lines []*Line
}

// Analysis は analyze_markdown の戻り値。
// 🚨 LineVisibleText と RangeOverlapsProtected は結果の覚え (本家の dict の _line_visible_cache と _kind_mask_cache) を書くので、複数の goroutine から同時に呼ばない。
type Analysis struct {
	Text           string
	Lines          []*Line
	Blocks         []*Block
	ProtectedSpans []Span
	MaskSpans      [][2]int
	MaskEnds       []int

	runes     []rune
	lineCache map[lineKey]string
	kindMasks map[string]masks
}

type masks struct {
	spans [][2]int
	ends  []int
}

// firstEndingAfter は終わりが pos より後ろの、最初の範囲の添字 (bisect_right(ends, pos))。
func (m masks) firstEndingAfter(pos int) int {
	return sort.Search(len(m.ends), func(i int) bool { return m.ends[i] > pos })
}

type lineKey struct {
	line int
	kind string // Kinds.key。nil (全部) は all を立てて、空の集合と区別する
	all  bool
}

// containers は _containers (行の頭の引用・リストの印)。(印の長さ, 引用の深さ, リストの項目か)。
func containers(raw []rune, allowList bool) (prefix, quotes int, listItem bool) {
	if len(raw) > 0 && raw[0] != ' ' && raw[0] != '>' &&
		(!allowList || (raw[0] != '-' && raw[0] != '+' && raw[0] != '*' && !pyunicode.IsDigit(raw[0]))) {
		return 0, 0, false
	}
	pos := 0
	var t pyre.Text
	haveText := false
	for pos < len(raw) {
		candidate := pos
		for candidate < len(raw) && candidate-pos < 3 && raw[candidate] == ' ' {
			candidate++
		}
		if candidate < len(raw) && raw[candidate] == '>' {
			quotes++
			pos = candidate + 1
			if pos < len(raw) && isSpaceTab(raw[pos]) {
				pos++
			}
			continue
		}
		if allowList {
			if !haveText {
				t, haveText = pyre.NewText(str(raw)), true
			}
			if marker := matchAt(containerMarker, t, candidate); marker != nil {
				listItem = true
				pos = marker.End(0)
				continue
			}
		}
		break
	}
	return pos, quotes, listItem
}

// columns は _columns (行頭の空白・タブの桁数。タブは 4 桁の区切りまで進む)。
func columns(text []rune) int {
	cols := 0
	for _, ch := range text {
		switch ch {
		case ' ':
			cols++
		case '\t':
			cols += 4 - cols%4
		default:
			return cols
		}
	}
	return cols
}

// charAtColumn は _char_at_column (タブを広げた行の column 桁目か、その後ろにある最初の字の添字)。桁をまたぐタブは、前の部分に入れる。
func charAtColumn(raw []rune, column int) int {
	cols := 0
	for index, ch := range raw {
		if cols >= column {
			return index
		}
		if ch == '\t' {
			cols += 4 - cols%4
		} else {
			cols++
		}
	}
	return len(raw)
}

// expandTabs は 1 行の s.expandtabs(4) (改行を含まない行だけに使う)。
func expandTabs(raw []rune) []rune {
	if !slices.Contains(raw, '\t') {
		return raw
	}
	out := make([]rune, 0, len(raw)+8)
	for _, ch := range raw {
		if ch != '\t' {
			out = append(out, ch)
			continue
		}
		for n := 4 - len(out)%4; n > 0; n-- {
			out = append(out, ' ')
		}
	}
	return out
}

type physicalRow struct {
	start  int
	raw    []rune
	ending []rune
}

// physicalLines は _physical_lines (\r\n・\r・\n で行に割る。最後に改行の後ろの行を必ず 1 つ足す)。
func physicalLines(text []rune, t pyre.Text) []physicalRow {
	var rows []physicalRow
	start := 0
	for _, m := range must(physicalBreak.Get().Finditer(t, 0, pyre.NoEnd)) {
		s, e := m.Span(0)
		rows = append(rows, physicalRow{start, text[start:s], text[s:e]})
		start = e
	}
	return append(rows, physicalRow{start, text[start:], nil})
}

// tableCells は _table_cells (GFM の表のセルの境界。escape された | はコードの中でもデータ)。
func tableCells(content []rune) [][]rune {
	stripped := stripSpaceTab(content)
	starts := []int{0}
	var ends []int
	for index, ch := range stripped {
		if ch == '|' && !escaped(stripped, index) {
			ends = append(ends, index)
			starts = append(starts, index+1)
		}
	}
	ends = append(ends, len(stripped))
	cells := make([][]rune, 0, len(starts))
	for i := range min(len(starts), len(ends)) {
		cells = append(cells, stripped[starts[i]:ends[i]])
	}
	if len(stripped) > 0 && stripped[0] == '|' {
		cells = cells[1:]
	}
	if len(stripped) > 0 && stripped[len(stripped)-1] == '|' && !escaped(stripped, len(stripped)-1) {
		cells = cells[:len(cells)-1]
	}
	return cells
}

// fenceState は開いている柵。indent は、柵の中の行がリストの項目に留まるのに要る字下げ (引用の印の後ろから数える)。
// contained が偽 (本家の None) なら、入れ物が「引用の後ろにリスト」の形でない柵 (- > ``` など) で、行を柵の入れ物からでなく containers で読む。
// closer は柵の入れ物を外れた行から先で、閉じる柵の形をした行の添字 (-1 はまだ探していない)。
type fenceState struct {
	char      rune
	width     int
	depth     int
	contained bool
	indent    int
	listItem  bool
	closer    int
}

func (f *fenceState) closedBy(content []rune) bool {
	closing := cachedRegexp("^ {0,3}("+pyre.Escape(string(f.char))+"{"+strconv.Itoa(f.width)+",})[ \\t]*$", 0)
	return matchAt(closing, pyre.NewText(str(content)), 0) != nil
}

// quotePrefixEnd は _quote_prefix_end (行頭の引用の印をちょうど count 個読んだ後の位置)。印が足りなければ ok が偽。
func quotePrefixEnd(raw []rune, count int) (end int, ok bool) {
	pos := 0
	for range count {
		candidate := pos
		for candidate < len(raw) && candidate-pos < 3 && raw[candidate] == ' ' {
			candidate++
		}
		if candidate >= len(raw) || raw[candidate] != '>' {
			return 0, false
		}
		pos = candidate + 1
		if pos < len(raw) && isSpaceTab(raw[pos]) {
			pos++
		}
	}
	return pos, true
}

// innerStart は _fence_inner_start (柵の中の行の中身が始まる位置)。行が柵の入れ物を外れていれば ok が偽。空白だけの行は外れない。
func (f *fenceState) innerStart(raw []rune) (start int, ok bool) {
	pos, ok := quotePrefixEnd(raw, f.depth)
	if !ok {
		return 0, false
	}
	lead := 0
	for pos+lead < len(raw) && raw[pos+lead] == ' ' {
		lead++
	}
	if lead < f.indent && pos+lead < len(raw) {
		return 0, false
	}
	return pos + min(f.indent, lead), true
}

// fenceRows は _fence_rows (空白・タブ・> の後ろが 3 つ以上の ` か ~ で始まる行の添字を、字ごとに集めたもの)。
func fenceRows(rows []physicalRow) map[rune][]int {
	shaped := map[rune][]int{}
	for index, row := range rows {
		pos := 0
		for pos < len(row.raw) && (isSpaceTab(row.raw[pos]) || row.raw[pos] == '>') {
			pos++
		}
		if pos+2 < len(row.raw) && (row.raw[pos] == '`' || row.raw[pos] == '~') && row.raw[pos+1] == row.raw[pos] && row.raw[pos+2] == row.raw[pos] {
			shaped[row.raw[pos]] = append(shaped[row.raw[pos]], index)
		}
	}
	return shaped
}

// closerRow は _fence_closer_row (begin から先で最初に柵の字が来る行が、引用の印の後ろで閉じる柵の形をしていればその添字。違えば -1)。
func (f *fenceState) closerRow(rows []physicalRow, shaped map[rune][]int, begin int) int {
	marks := shaped[f.char]
	at := sort.SearchInts(marks, begin)
	if at == len(marks) {
		return -1
	}
	raw := rows[marks[at]].raw
	pos, ok := quotePrefixEnd(raw, f.depth)
	if !ok || !f.closedBy(lstripSpaceTab(raw[pos:])) {
		return -1
	}
	return marks[at]
}

type htmlUntil struct {
	set     bool
	blank   bool
	pattern string
}

// AnalyzeMarkdown は analyze_markdown。skipFrontmatter が真なら、先頭の --- で囲まれた部分を frontmatter にする。
// 本家は <ſcript> のように、IGNORECASE では script・pre・style・textarea に当たるが ASCII の字だけの名前には当たらない行で AssertionError になる。同じく error を返す。
func AnalyzeMarkdown(text string, skipFrontmatter bool) (*Analysis, error) {
	runes := runesOf(text)
	t := pyre.NewText(text)
	rows := physicalLines(runes, t)
	a := &Analysis{Text: text, runes: runes}
	var protected []Span
	st := &analyzer{}
	fmEnd := 0
	if skipFrontmatter && stringsEqualRunes(stripRunesPy(rows[0].raw), "---") {
		for index := 1; index < len(rows); index++ {
			if stringsEqualRunes(stripRunesPy(rows[index].raw), "---") {
				fmEnd = index + 1
				break
			}
		}
	}
	// ブロックの構造は、タブを 4 桁の区切りまで広げた行で読む (CommonMark と同じ)。Line の Raw・Content・ContentStart は元の行の字で返す。
	expanded := make([]physicalRow, len(rows))
	for i, row := range rows {
		expanded[i] = physicalRow{row.start, expandTabs(row.raw), row.ending}
	}
	st.contents = make([][]rune, 0, len(rows))
	var shaped map[rune][]int
	for index, row := range expanded {
		start, raw, original := row.start, row.raw, rows[index].raw
		inner, inFence := 0, false
		if st.fence != nil && st.fence.contained {
			// 柵の中では、新しい印より先に柵の入れ物を探す (コードの中の「- 」「> 」はコード)。引用に留まったままリストの項目を外れた行は、
			// その行から先に閉じる柵の形の行があればそこまでを今までの読み方で読み、無ければ柵をここで終える。
			inner, inFence = st.fence.innerStart(raw)
			if _, quoted := quotePrefixEnd(raw, st.fence.depth); !inFence && quoted {
				if st.fence.closer < index {
					if shaped == nil {
						shaped = fenceRows(expanded)
					}
					st.fence.closer = st.fence.closerRow(expanded, shaped, index)
				}
				if st.fence.closer < 0 {
					st.fence = nil
				}
			}
		}
		var prefix, depth int
		var listItem bool
		if inFence {
			prefix, depth, listItem = inner, st.fence.depth, st.fence.listItem
		} else {
			prefix, depth, listItem = st.containersOf(raw)
		}
		content := raw[prefix:]
		stripped := stripSpaceTab(content)
		ct := pyre.NewText(str(content))
		st.contents = append(st.contents, content)
		cut := charAtColumn(original, prefix)
		info := &Line{Line: index + 1, Raw: str(original), Start: start, Ending: str(row.ending), ContentStart: start + cut,
			Content: str(original[cut:]), ContentColumn: prefix, QuoteDepth: depth, ListItem: listItem, Kind: "paragraph"}
		if cut != 0 {
			protected = append(protected, Span{start, start + cut, "container_prefix"})
		}
		kind := ""
		switch {
		case index < fmEnd:
			kind = "frontmatter"
		case st.fence != nil && depth < st.fence.depth:
			st.fence = nil
		}
		if kind == "" && st.fence != nil {
			kind = "code"
			if st.fence.closedBy(content) {
				st.fence = nil
			}
		}
		if kind == "" && st.html.set {
			kind = "html_block"
			if st.html.blank {
				if len(stripped) == 0 {
					st.html = htmlUntil{}
				}
			} else if searchFrom(cachedRegexp(st.html.pattern, pyre.IGNORECASE), ct, 0) != nil {
				st.html = htmlUntil{}
			}
		}
		if kind == "" {
			var err error
			kind, err = st.classify(raw, content, ct, stripped, prefix, depth, listItem)
			if err != nil {
				return nil, err
			}
		}
		info.Kind = kind
		a.Lines = append(a.Lines, info)
		if kind == "blank" || kind == "thematic_break" || kind == "heading_underline" {
			st.current = nil
			continue
		}
		if kind == "code" || kind == "frontmatter" || kind == "html_block" || kind == "reference_definition" {
			protected = append(protected, Span{start, start + len(original) + len(row.ending), kind})
		}
		current := st.current
		continueBlock := current != nil && current.Kind == kind && kind != "heading" && kind != "table" && kind != "list"
		if continueBlock && kind == "quote" && current.Lines[0].QuoteDepth != depth {
			continueBlock = false
		}
		if kind == "list" && current != nil && current.Kind == "list" {
			if _, _, item := containers(raw, true); !item {
				continueBlock = true
			}
		}
		if kind == "paragraph" && current != nil && current.Kind == "quote" && depth == 0 {
			continueBlock = true
			info.Kind = "quote"
		}
		if !continueBlock {
			current = &Block{Kind: info.Kind}
			st.current = current
			st.blocks = append(st.blocks, current)
		}
		current.Lines = append(current.Lines, info)
	}
	a.Blocks = st.blocks
	// 定義は、完成した葉の段落の先頭だけで認識する。これで複数行のラベル・宛先・タイトルを受け入れ、定義の形をした後ろの行が既存の文章を割り込むことを防ぐ。
	var referenceBlocks []*Block
	for _, block := range a.Blocks {
		rows := block.Lines
		offset := 0
		if block.Kind == "paragraph" || block.Kind == "list" || block.Kind == "quote" || block.Kind == "heading" {
			contents := make([][]rune, len(rows))
			for i, r := range rows {
				contents[i] = st.contents[r.Line-1]
			}
			for offset < len(rows) {
				end, ok := referenceDefinitionEnd(contents, offset, false)
				if !ok {
					break
				}
				referenceRows := rows[offset : end+1]
				for _, r := range referenceRows {
					r.Kind = "reference_definition"
					protected = append(protected, Span{r.Start, r.Start + pyunicode.RuneCount(r.Raw) + pyunicode.RuneCount(r.Ending), "reference_definition"})
				}
				referenceBlocks = append(referenceBlocks, &Block{Kind: "reference_definition", Lines: referenceRows})
				offset = end + 1
			}
		}
		if offset < len(rows) {
			referenceBlocks = append(referenceBlocks, &Block{Kind: block.Kind, Lines: rows[offset:]})
		}
	}
	a.Blocks = referenceBlocks
	// インラインの解析は葉のブロックの境界を越えない。
	for _, block := range a.Blocks {
		switch block.Kind {
		case "code", "frontmatter", "html_block", "reference_definition":
			continue
		}
		first, last := block.Lines[0], block.Lines[len(block.Lines)-1]
		begin := first.Start
		finish := last.Start + pyunicode.RuneCount(last.Raw)
		segment := slices.Clone(runes[begin:finish])
		for _, r := range block.Lines {
			for position := r.Start; position < r.ContentStart; position++ {
				segment[position-begin] = ' '
			}
		}
		for _, sp := range inlineProtectedSpans(newSource(segment)) {
			protected = append(protected, Span{begin + sp.Start, begin + sp.End, sp.Kind})
		}
	}
	slices.SortFunc(protected, compareSpans)
	a.ProtectedSpans = protected
	a.MaskSpans, a.MaskEnds = mergeMasks(protected)
	return a, nil
}

func mergeMasks(ordered []Span) ([][2]int, []int) {
	merged := [][2]int{}
	for _, sp := range ordered {
		if n := len(merged); n > 0 && sp.Start <= merged[n-1][1] {
			merged[n-1][1] = max(merged[n-1][1], sp.End)
		} else {
			merged = append(merged, [2]int{sp.Start, sp.End})
		}
	}
	ends := make([]int, len(merged))
	for i, m := range merged {
		ends[i] = m[1]
	}
	return merged, ends
}

func stringsEqualRunes(r []rune, s string) bool {
	if len(r) != len(s) {
		return false
	}
	for i := range len(s) {
		if r[i] != rune(s[i]) {
			return false
		}
	}
	return true
}

// stripRunesPy は s.strip() (Python の空白)。
func stripRunesPy(r []rune) []rune {
	i, j := 0, len(r)
	for i < j && pyunicode.IsSpace(r[i]) {
		i++
	}
	for j > i && pyunicode.IsSpace(r[j-1]) {
		j--
	}
	return r[i:j]
}

// analyzer は analyze_markdown の行を読み進める間の状態 (柵・HTML ブロックの終わり・今のブロック・ここまでのブロック)。
type analyzer struct {
	blocks  []*Block
	current *Block
	fence   *fenceState
	html    htmlUntil
	// listIndent は続いているリストの項目の字下げ (本家の active_list_indent。0 は項目が続いていない)。
	listIndent int
	// contents は行ごとの、入れ物を除いた中身 (タブを広げた行の字。ブロックの構造はこちらで読む)。
	contents [][]rune
}

func (st *analyzer) inTextBlock() bool {
	c := st.current
	return c != nil && (c.Kind == "paragraph" || c.Kind == "quote" || c.Kind == "list")
}

// containersOf は、柵の入れ物で読まない行の (印の長さ, 引用の深さ, リストの項目か)。続くリストの項目の字下げ (listIndent) を書き換える。
func (st *analyzer) containersOf(raw []rune) (prefix, depth int, listItem bool) {
	prefix, depth, listItem = containers(raw, true)
	quotePrefix, quoteDepth, _ := containers(raw, false)
	qt := pyre.NewText(str(raw[quotePrefix:]))
	// setext と thematic の規則は、リストの印の認識より先に効く。
	if matchAt(thematic, qt, 0) != nil || (st.inTextBlock() && matchAt(setext, qt, 0) != nil) {
		prefix, depth, listItem = quotePrefix, quoteDepth, false
	}
	if listItem {
		st.listIndent = prefix
	} else if st.listIndent != 0 && depth != 0 && prefix >= st.listIndent {
		listItem = true
	} else if st.listIndent != 0 && !pystr.IsBlank(raw) {
		indent := len(raw) - len(lstripSpaceTab(raw))
		if depth == 0 && indent >= st.listIndent {
			prefix = st.listIndent
			listItem = true
		} else if depth == 0 {
			st.listIndent = 0
		}
	}
	return prefix, depth, listItem
}

// classify は、柵の中・HTML ブロックの中でない行の種類を決める。
// setext の下線は今のブロックと前の行の種類を書き換え、表の区切りの行は見出しの行を表のブロックに移す (blocks と current を書き換える)。
func (st *analyzer) classify(raw, content []rune, ct pyre.Text, stripped []rune, prefix, depth int, listItem bool) (string, error) {
	current := st.current
	if marker := matchAt(fenceOpen, ct, 0); marker != nil && (content[marker.Start(1)] != '`' || !slices.Contains(content[marker.Start(2):marker.End(2)], '`')) {
		st.fence = &fenceState{char: content[marker.Start(1)], width: marker.End(1) - marker.Start(1), depth: depth, listItem: listItem, closer: -1}
		if opened, ok := quotePrefixEnd(raw, depth); ok && opened <= prefix && (listItem || opened == prefix) {
			st.fence.contained = true
			if listItem {
				st.fence.indent = prefix - opened
			}
		}
		return "code", nil
	}
	switch {
	case columns(content) >= 4 && (current == nil || current.Kind == "code"):
		return "code", nil
	case len(stripped) == 0:
		return "blank", nil
	case matchAt(atxHeading, ct, 0) != nil:
		return "heading", nil
	case matchAt(setext, ct, 0) != nil && st.inTextBlock():
		current.Kind = "heading"
		for _, earlier := range current.Lines {
			earlier.Kind = "heading"
		}
		return "heading_underline", nil
	case matchAt(thematic, ct, 0) != nil:
		return "thematic_break", nil
	case st.inTextBlock() && len(current.Lines) > 0 && slices.Contains(content, '|') && isTableDelimiterRow(content, st.contents[current.Lines[len(current.Lines)-1].Line-1]):
		header := current.Lines[len(current.Lines)-1]
		current.Lines = current.Lines[:len(current.Lines)-1]
		header.Kind = "table"
		if len(current.Lines) == 0 {
			// current は最後に足したブロック。
			st.blocks = st.blocks[:len(st.blocks)-1]
		}
		st.blocks = append(st.blocks, &Block{Kind: "table", Lines: []*Line{header}})
		st.current = nil
		return "table", nil
	case current != nil && current.Kind == "table" && slices.Contains(content, '|'):
		return "table", nil
	}
	htmlStart := lstripSpaceTab(content)
	hs := pyre.NewText(str(htmlStart))
	var until htmlUntil
	switch {
	case hasPrefixAt(htmlStart, "<!--", 0):
		until = htmlUntil{set: true, pattern: "-->"}
	case hasPrefixAt(htmlStart, "<?", 0):
		until = htmlUntil{set: true, pattern: `\?>`}
	case hasPrefixAt(htmlStart, "<![CDATA[", 0):
		until = htmlUntil{set: true, pattern: `\]\]>`}
	case matchAt(htmlDeclaration, hs, 0) != nil:
		until = htmlUntil{set: true, pattern: ">"}
	case matchAt(htmlRawStart, hs, 0) != nil:
		opening := matchAt(htmlRawName, hs, 0)
		if opening == nil {
			return "", newError(TypeAssertionError, "")
		}
		tag := str(htmlStart[opening.Start(1):opening.End(1)])
		until = htmlUntil{set: true, pattern: "</" + tag + `\s*>`}
	case matchAt(htmlTagStart, hs, 0) != nil:
		opening := matchAt(htmlTagName, hs, 0)
		if opening == nil {
			return "", newError(TypeAssertionError, "")
		}
		tag := strings.ToLower(str(htmlStart[opening.Start(1):opening.End(1)]))
		if htmlBlockTags[tag] {
			until = htmlUntil{set: true, blank: true}
		} else if !st.inTextBlock() {
			if end, ok := tagEnd(newSource(htmlStart), 0, nil); ok && len(stripSpaceTab(htmlStart[end:])) == 0 {
				until = htmlUntil{set: true, blank: true}
			}
		}
	}
	if until.set {
		st.html = until
		if !until.blank && searchFrom(cachedRegexp(until.pattern, pyre.IGNORECASE), ct, 0) != nil {
			st.html = htmlUntil{}
		}
		return "html_block", nil
	}
	switch {
	case listItem:
		return "list", nil
	case depth != 0:
		return "quote", nil
	}
	return "paragraph", nil
}

// isTableDelimiterRow は表の区切りの行 (|---|:--:|) かどうか。セルの数が直前の行と同じで、全部のセルが - を 1 つ以上持つ区切り。
func isTableDelimiterRow(content, previous []rune) bool {
	cells := tableCells(content)
	if len(cells) != len(tableCells(previous)) {
		return false
	}
	for _, cell := range cells {
		if !fullMatches(tableDelimiter, cell) {
			return false
		}
	}
	return true
}

// Kinds は LineVisibleText と RangeOverlapsProtected が伏せる種類 (Span.Kind) の集合。nil は全部で、空の集合は何も伏せない。
// 組むのに並べ替えと鍵づくりが要るので、行ごとに作らず、package の変数に持って使い回す。
type Kinds struct {
	names []string
	key   string // 集合と 1 対 1 の文字列。結果の覚えの鍵
}

// KindsOf は names の集合 (順と重なりは結果に関わらない)。
func KindsOf(names ...string) *Kinds {
	names = slices.Compact(slices.Sorted(slices.Values(names)))
	// 名前を区切り文字でつなぐと、名前に区切りを含む 1 つの種類 ("a\x00b") が 2 つの種類 ("a" と "b") の集合と同じ鍵になる。長さを前に付けて、集合と鍵を 1 対 1 にする。
	var key strings.Builder
	for _, n := range names {
		key.WriteString(strconv.Itoa(len(n)))
		key.WriteByte(':')
		key.WriteString(n)
	}
	return &Kinds{names, key.String()}
}

// mergedMasks は _merged_masks。
func mergedMasks(spans []Span, kinds *Kinds) masks {
	var chosen []Span
	for _, sp := range spans {
		if slices.Contains(kinds.names, sp.Kind) {
			chosen = append(chosen, sp)
		}
	}
	slices.SortFunc(chosen, compareSpans)
	m, e := mergeMasks(chosen)
	return masks{m, e}
}

func (a *Analysis) masksFor(kinds *Kinds) masks {
	if kinds == nil {
		return masks{a.MaskSpans, a.MaskEnds}
	}
	if m, ok := a.kindMasks[kinds.key]; ok {
		return m
	}
	if a.kindMasks == nil {
		a.kindMasks = map[string]masks{}
	}
	m := mergedMasks(a.ProtectedSpans, kinds)
	a.kindMasks[kinds.key] = m
	return m
}

// LineVisibleText は line_visible_text。選んだ種類 (kinds) の保護された範囲を空白にした、lineNo (1 から) 行目の字。
// lineNo は Python の添字と同じ規則で、0 以下は後ろから数え、範囲の外は IndexError。
func (a *Analysis) LineVisibleText(lineNo int, kinds *Kinds) (string, error) {
	ck := lineKey{line: lineNo, all: kinds == nil}
	if kinds != nil {
		ck.kind = kinds.key
	}
	if v, ok := a.lineCache[ck]; ok {
		return v, nil
	}
	idx := lineNo - 1
	if idx < 0 {
		idx += len(a.Lines)
	}
	if idx < 0 || idx >= len(a.Lines) {
		return "", newError(TypeIndexError, "list index out of range")
	}
	row := a.Lines[idx]
	result := a.visible(row, kinds)
	if a.lineCache == nil {
		a.lineCache = map[lineKey]string{}
	}
	a.lineCache[ck] = result
	return result, nil
}

func (a *Analysis) visible(row *Line, kinds *Kinds) string {
	start := row.Start
	rawRunes := runesOf(row.Raw)
	end := start + len(rawRunes)
	if len(a.ProtectedSpans) == 0 {
		return row.Raw
	}
	m := a.masksFor(kinds)
	begin := m.firstEndingAfter(start)
	if begin >= len(m.spans) || m.spans[begin][0] >= end {
		return row.Raw
	}
	visible := slices.Clone(rawRunes)
	for index := begin; index < len(m.spans); index++ {
		left, right := m.spans[index][0], m.spans[index][1]
		if left >= end {
			break
		}
		for position := max(left, start); position < min(right, end); position++ {
			if visible[position-start] != '\r' && visible[position-start] != '\n' {
				visible[position-start] = ' '
			}
		}
	}
	return str(visible)
}

// RangeOverlapsProtected は range_overlaps_protected (空でない [start, end) が保護された範囲に掛かるか)。
func (a *Analysis) RangeOverlapsProtected(start, end int, kinds *Kinds) bool {
	if end <= start {
		return false
	}
	m := a.masksFor(kinds)
	index := m.firstEndingAfter(start)
	return index < len(m.spans) && m.spans[index][0] < end
}
