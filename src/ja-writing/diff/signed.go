package diff

import (
	"slices"
	"strings"

	"ja-writing/internal/pyre"
	"ja-writing/internal/pystr"
	"ja-writing/internal/pyunicode"
)

// 符号つきの数の読み方 (本家の _triangle_token・_decrease_context・_triangle_sign_pairs・_masked_minus)。
// 会計の表の「▲3%」「△120万円」を負の数に読み、伏せた番号 (090-****-5678) の「-」は符号に読まない。

const triangleSigns = "▲△"

var (
	triangleArrows      = pyre.NewLazy(`[▼▽]`, 0)
	triangleRating      = pyre.NewLazy(`([○◎◯△×✕])[ \t　]*[0-9０-９]`, 0)
	triangleRatingBlock = pyre.NewLazy(`[○◎◯〇](?=[0-9０-９ \t　|｜:：]|$)`, 0)
	triangleValueLine   = pyre.NewLazy(`(?:[,.][0-9]+)*[ \t　]*(?:[%％]|[千万億兆百]*円|ポイント|pt|bp|[人件名社店台個本回点倍])?[ \t　]*(?:[（(][^（()）\n]{0,20}[)）])?[ \t　。]*`, 0)
	triangleBullet      = pyre.NewLazy(`[ \t　]*(?:[-*+・][ \t　]+|[0-9０-９]+[.)．）][ \t　]*)?([○◎◯〇])[ \t　]+(?=[^ \t　0-9０-９|｜:：])`, 0)

	// decrease は負の向きの語 (減る・下がる・足りない・損をする)、increase は増える向きの語。向きを決めない語に当たる 1 字 (低調の低、取引の引) は語の形で書く。
	decrease        = pyre.NewLazy(`減(?!価)|低[下減くいめ]|下[落降回がげ振押方ぶ]|少な|小さ|縮|短[くいめ縮]|削|落ち(?![着つ])|落と|沈|細[るりっ]|しぼ|萎|薄|軽[くい減め]|安[くい価]|損(?!益)|欠[損けく員落]|失[いっわう]|赤字|不足|未達|割[引安れ]|割り?込|(?<![取差])(?<!差し)引(?!き?[上揚続用退出当越継率受力])|抑|圧縮|節[約減]|切り詰|切りつめ|流出|持ち?出し|後退|鈍化|改善|悪化|お得|マイナス|ダウン|オフ|カット|ロス|ディスカウント`, 0)
	increase        = pyre.NewLazy(`増|上[昇回がげ振向積]|伸|高|長[いくかめ]|延|多[いくかめ]|膨ら|拡大|好転|回復|向上|割[増高]|流入|黒字|アップ|プラス`, 0)
	decreaseNegated = pyre.NewLazy(`[ぁ-ゖ]{0,3}?(?:ない|なかっ|ず(?!つ)|ません|ありませ)`, 0)
	decreaseShort   = pyre.NewLazy(`届か|届きませ|満た(?:ず|ない|なかっ|ぬ)|及ば|及びませ|足りな|足りませ|足らな|足らず`, 0)
	decreaseSummary = pyre.NewLazy(`いずれも|ともに|共に|どちらも|それぞれ|両方とも|そろって|揃って`, 0)
	decreaseStop    = pyre.NewLazy(`[、。，,！!？?\n|]|は|(?<=[だすたね])が`, 0)
	decreaseTopic   = pyre.NewLazy(`(?:減少|減収|減益|減額|減|低下|下落|値下げ|値下がり|赤字|損失|欠損|損|マイナス|値引き|割引|削減|縮小|不足|未達|悪化|後退|目減り|流出|短縮)(?:幅|率|額|分|量|数|高)?$`, 0)
	numberRest      = pyre.NewLazy(`(?:[,.][0-9]+)*`, 0)

	maskStarRun    = pyre.NewLazy(`(?<!\*)\*+(?!\*)`, 0)
	maskNumberNext = pyre.NewLazy(`[-\u2212]?[0-9]`, 0)
	maskWordBefore = pyre.NewLazy(`[一-鿿々〆ぁ-ゖァ-ヴー]`, 0)
	maskSignUnit   = pyre.NewLazy(`(?:[,，][0-9]{3})*(?:[%％℃°]|度|ポイント|pt|円|万|億|件|人|倍|割|個|本|台|回|点)`, 0)
)

const (
	decreaseSummaryReach = 30
	decreaseAfterReach   = 10
	decreaseBeforeReach  = 12
	decreaseTopicTail    = 6
	decreaseTopicReach   = 15
	decreaseBeforeStop   = "はが、。，,\n|"

	maskChars   = "*＊●〇○×■□"
	maskHyphens = "-\u2010\u2011\u2212\uff0d"
)

// signReader は 1 つの側の「▲」「△」と「-」つきの値を読む。行ごとの下調べは 1 度だけにする (1 行に値が多い文書で、値ごとに行を読み直さないため)。
type signReader struct {
	s       *sides
	side    int
	text    []rune
	doc     pyre.Text
	arrows  []bool // 行を含む、空行をはさまずに続く行に「▼」「▽」があるか (「▲」は上げ下げの印)
	ratings []bool // 同じ範囲に評価の「○」「◎」があるか (「△」は評価の印)
	lines   map[int]triangleLine
	stars   map[int]starRuns
}

type triangleLine struct {
	first int // 行頭の空白のあとの位置
	skip  bool
}

func (s *sides) newSignReader(side int) *signReader {
	return &signReader{s: s, side: side, text: s.texts[side], doc: s.docText(side), lines: map[int]triangleLine{}, stars: map[int]starRuns{}}
}

// blockFlags は行ごとの、その行を含む空行をはさまずに続く行 (段落・箇条・表) のどれかが hit に当たるか。
func blockFlags(lines []string, hit func(string) bool) []bool {
	flags := make([]bool, len(lines))
	for start := 0; start < len(lines); start++ {
		end := start
		for end < len(lines) && pystr.Strip(lines[end]) != "" {
			end++
		}
		if slices.ContainsFunc(lines[start:end], hit) {
			for k := start; k < end; k++ {
				flags[k] = true
			}
		}
		start = end
	}
	return flags
}

// ratingLine は評価の印のある行か。箇条の記号の「○ 営業利益は〜」と、伏せ字の並び「○○ 商事」は数えない。
func ratingLine(line string) bool {
	t, rs := pyre.NewText(line), pyunicode.Runes(line)
	skip := -1
	if m := mustMatch(triangleBullet, t, 0); m != nil {
		skip = m.Start(1)
	}
	return slices.ContainsFunc(mustFinditer(triangleRatingBlock, t, 0, pyre.NoEnd), func(m *pyre.Match) bool {
		at := m.Start(0)
		return at != skip && (at == 0 || !strings.ContainsRune("○◎◯〇", rs[at-1]))
	})
}

func (r *signReader) isMarkLine(line int, triangle rune) bool {
	if r.arrows == nil {
		r.arrows = blockFlags(r.s.lines[r.side], triangleArrows.MustSearch)
	}
	if r.arrows[line-1] {
		return true
	}
	if triangle != '△' {
		return false
	}
	if r.ratings == nil {
		r.ratings = blockFlags(r.s.lines[r.side], ratingLine)
	}
	return r.ratings[line-1]
}

// triangle は「▲」「△」で始まる値 (start から end) の (比べる値, 書かれた形, 位置)。負の数なら比べる値を「-」にそろえる。符号に読まない形は数だけにする:
// 上げ下げ・評価の印のある行、行頭の箇条の印 (値だけの行を除く)、年・月・「/」の前、将棋の指し手 (▲7六歩)。
func (r *signReader) triangle(start, end, line int) (key, shown string, at int) {
	lineStart, raw := r.s.starts[r.side][line-1], r.s.lines[r.side][line-1]
	digits := strings.TrimLeft(runeSlice(r.text, start+1, end), " ")
	at = end - pystr.Len(digits)
	facts, ok := r.lines[lineStart]
	if !ok {
		marks := map[string]bool{}
		for _, m := range mustFinditer(triangleRating, pyre.NewText(raw), 0, pyre.NoEnd) {
			mark, _ := m.Group(1)
			marks[mark] = true
		}
		facts = triangleLine{lineStart + pystr.Len(raw) - pystr.Len(pystr.LStrip(raw)), len(marks) >= 2}
		r.lines[lineStart] = facts
	}
	if facts.skip || r.isMarkLine(line, r.text[start]) {
		return digits, digits, at
	}
	if start <= facts.first && (r.text[start+1] == ' ' || !fullMatchAt(triangleValueLine, r.doc, end, lineStart+pystr.Len(raw))) {
		return digits, digits, at
	}
	if end < len(r.text) {
		after := r.text[end]
		if strings.ContainsRune("年月/／一二三四五六七八九", after) ||
			(pystr.Len(digits) == 2 && !strings.Contains(digits, "0") && strings.ContainsRune("歩香桂銀金角飛玉王龍竜馬と", after)) {
			return digits, digits, at
		}
	}
	return "-" + digits, runeSlice(r.text, start, end), start
}

// ---- 負の向きの言い方 ----

// decreasingWords は数のあとの短い文字列で、増える向きの語より先に、打ち消していない負の向きの語が出るか。
func decreasingWords(window string) bool {
	at := func(l *pyre.Lazy) (int, int) {
		if m := firstMatch(l, window); m != nil {
			return m.Span(0)
		}
		return len(window) + 1, 0
	}
	none := len(window) + 1
	short, _ := at(decreaseShort)
	down, downEnd := at(decrease)
	up, _ := at(increase)
	if short != none && short <= down && short < up {
		return true
	}
	return down != none && up >= down && mustMatch(decreaseNegated, pyre.NewText(window), downEnd) == nil
}

func indexFrom(text []rune, r rune, from int) int {
	for k := from; k < len(text); k++ {
		if text[k] == r {
			return k
		}
	}
	return len(text)
}

// decreaseContext は start から end の符号のない数が、負の向きの言い方 (3% 減、マイナス 3%、減少幅は 3%) で書いてあるか。
func (s *sides) decreaseContext(side, start, end int) bool {
	text, doc := s.texts[side], s.docText(side)
	if pystr.EndsWithAny(runeSlice(text, max(0, start-4), start), []string{"マイナス", "-", "−", "－"}) {
		return true
	}
	rest := end
	if m := mustMatch(numberRest, doc, end); m != nil {
		rest = m.End(0)
	}
	window := runeSlice(text, rest, rest+decreaseAfterReach)
	stop := firstMatch(decreaseStop, window)
	if stop != nil {
		window = pyre.NewText(window).Slice(0, stop.Start(0))
	}
	if decreasingWords(window) {
		return true
	}
	if stop != nil && strings.Contains("、，,", group0(stop)) {
		// 読点のあとで前の値をまとめて受ける語 (いずれも、ともに) に、負の向きの語が続く
		sentenceEnd := min(indexFrom(text, '。', rest), indexFrom(text, '\n', rest))
		if from, to := rest+stop.Start(0), min(sentenceEnd, rest+decreaseSummaryReach); from <= to {
			if m := mustSearchAt(decreaseSummary, doc, from, to); m != nil && decreasingWords(runeSlice(text, m.End(0), min(sentenceEnd, m.End(0)+decreaseAfterReach))) {
				return true
			}
		}
	}
	falls := func(from, to int) bool {
		return mustSearchAt(decrease, doc, from, to) != nil && mustSearchAt(increase, doc, from, to) == nil
	}
	position := start
	for position > max(0, start-decreaseBeforeReach) && !strings.ContainsRune(decreaseBeforeStop, text[position-1]) {
		position--
	}
	if falls(position, start) {
		return true
	}
	// 節の主題 (数の前の「は」「が」の前の名詞) の終わりの語
	marker := position - 1
	for marker >= 0 && strings.ContainsRune(" \t　、", text[marker]) {
		marker--
	}
	if marker < 0 || (text[marker] != 'は' && text[marker] != 'が') {
		return false
	}
	head := marker
	for head > max(0, marker-decreaseTopicReach) && !strings.ContainsRune("、。，,\n|", text[head-1]) {
		head--
	}
	return mustSearchAt(decreaseTopic, doc, head, marker) != nil || falls(max(head, marker-decreaseTopicTail), marker)
}

// signPair は同じ絶対値で符号の違う組 (元の値, 後の値)。
type signPair struct{ old, new valueToken }

func unsigned(key string) string { return pystr.LStripChars(key, "+−-") }

// confirmedSignPairs は「▲」「△」の負の数の組を、同じ塊の中で同じ数の負の数を数え直して確かめ、負の数が減った (増えた) 分だけを残す。
// 負の数は、負の符号の値と、負の向きの言い方で書いた符号のない数。「売上高は▲3%、客数は3%増」→「売上高は3%減り、客数は3%増えた」を出さず、
// 「営業利益は▲3%、売上高は3%減」→「営業利益は3%、売上高は3%減」を出す。▲・△のない組は数え直さない。
func (s *sides) confirmedSignPairs(pairs []signPair, tokens [2][]valueToken, places [2]map[int]*placeEntry) []signPair {
	negativeSide := func(p signPair) (negative, plain valueToken, plainSide int) {
		if negativeSign(p.old.key) {
			return p.old, p.new, 1
		}
		return p.new, p.old, 0
	}
	var triangle []int
	keep := make([]bool, len(pairs))
	for i, p := range pairs {
		if negative, _, _ := negativeSide(p); strings.HasPrefix(negative.body.text, "▲") || strings.HasPrefix(negative.body.text, "△") {
			triangle = append(triangle, i)
		} else {
			keep[i] = true
		}
	}
	if len(triangle) == 0 {
		return pairs
	}
	const outside = -1
	groupOf := func(side int, b body) int {
		if entry := places[side][b.line]; entry != nil {
			return entry.group
		}
		return outside
	}
	type place struct {
		value string
		group int
	}
	var byValue [2]map[place][]valueToken
	for side := range 2 {
		byValue[side] = map[place][]valueToken{}
		for _, t := range tokens[side] {
			at := place{unsigned(t.key), groupOf(side, t.body)}
			byValue[side][at] = append(byValue[side][at], t)
		}
	}
	falling := func(side int, t valueToken) bool {
		return s.decreaseContext(side, t.body.start, t.body.start+pystr.Len(t.body.text))
	}
	negatives := func(side int, value string, region [2]int) int {
		groups := region[:]
		if region[0] == region[1] {
			groups = region[:1]
		}
		n := 0
		for _, g := range groups {
			for _, t := range byValue[side][place{value, g}] {
				if negativeSign(t.key) || (!strings.HasPrefix(t.key, "+") && falling(side, t)) {
					n++
				}
			}
		}
		return n
	}
	// 符号のない側が負の向きの言い方の組は後に回し、そうでない組を先に残す
	plainFalls := map[int]bool{}
	for _, i := range triangle {
		_, plain, side := negativeSide(pairs[i])
		plainFalls[i] = falling(side, plain)
	}
	slices.SortStableFunc(triangle, func(a, b int) int { return boolInt(plainFalls[a]) - boolInt(plainFalls[b]) })
	type slot struct {
		value  string
		region [2]int
		lost   bool
	}
	budgets := map[slot]int{}
	for _, i := range triangle {
		p := pairs[i]
		a, b := groupOf(0, p.old.body), groupOf(1, p.new.body)
		at := slot{unsigned(p.old.key), [2]int{min(a, b), max(a, b)}, negativeSign(p.old.key)}
		if _, ok := budgets[at]; !ok {
			budgets[at] = negatives(0, at.value, at.region) - negatives(1, at.value, at.region)
			if !at.lost {
				budgets[at] = -budgets[at]
			}
		}
		if budgets[at] > 0 {
			budgets[at]--
			keep[i] = true
		}
	}
	var out []signPair
	for i, p := range pairs {
		if keep[i] {
			out = append(out, p)
		}
	}
	return out
}

// ---- 伏せた番号 ----

// starRuns は 1 行の半角の「*」の並び。closers は同じ行の前の同じ数の並び (強調の始まり) を閉じる並びの位置、
// last は並びの長さごとの、すぐあとが番号でない最後の並びの位置。
type starRuns struct {
	closers map[int]bool
	last    map[int]int
}

func (r *signReader) starsOf(lineStart int) starRuns {
	found, ok := r.stars[lineStart]
	if ok {
		return found
	}
	found = starRuns{map[int]bool{}, map[int]int{}}
	lineEnd := indexFrom(r.text, '\n', lineStart)
	opened := map[int]bool{}
	for _, m := range mustFinditer(maskStarRun, r.doc, lineStart, lineEnd) {
		start, finish := m.Span(0)
		length := finish - start
		numberNext := mustMatch(maskNumberNext, r.doc, finish) != nil
		if !numberNext {
			found.last[length] = start
		}
		if start > lineStart && r.text[start-1] == '\\' {
			continue // 「\*」で書いた字の「*」は強調の印にしない
		}
		if opened[length] && start > lineStart && !pyunicode.IsSpace(r.text[start-1]) {
			delete(opened, length)
			found.closers[start] = true
		} else if finish < lineEnd && !pyunicode.IsSpace(r.text[finish]) && !numberNext {
			opened[length] = true
		}
	}
	r.stars[lineStart] = found
	return found
}

// maskedMinus は「-」つきの値 (start から end) の「-」が、伏せ字のすぐあとの番号の区切りか。半角の「*」は強調の記号にもなるので、強調を閉じる並びのあと
// (売上は**前年比**-3%) と、強調の中 (**-3%**) は負の数に読む。強調の記号と一部を伏せた番号が同じ行にあると (**電話 090-12**-5678)、伏せ字を閉じと読む。
func (r *signReader) maskedMinus(start, end, line int) bool {
	lineStart := r.s.starts[r.side][line-1]
	run := start
	for run > lineStart && strings.ContainsRune(maskChars, r.text[run-1]) {
		run--
	}
	if run == start {
		return false
	}
	if slices.ContainsFunc(r.text[run:start], func(c rune) bool { return c != '*' }) {
		return start-run >= 2 // 1 字の「×」は掛け算の記号のことがある
	}
	if run > lineStart && strings.ContainsRune(maskHyphens, r.text[run-1]) {
		return true
	}
	stars := r.starsOf(lineStart)
	if stars.closers[run] {
		return false
	}
	if run > lineStart && pyunicode.IsDigit(r.text[run-1]) {
		return true
	}
	if start-run == 1 && run > lineStart && mustMatch(maskWordBefore, r.doc, run-1) != nil &&
		(slices.Contains(r.text[start:end], '.') || mustMatch(maskSignUnit, r.doc, end) != nil) {
		return false // 漢字・仮名のすぐあとの「*」1 字のあとの量 (前年比*-3%) は、注の印か掛け算の記号のことが多い
	}
	last, ok := stars.last[start-run]
	return !ok || last < end
}
