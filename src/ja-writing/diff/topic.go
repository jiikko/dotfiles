package diff

import (
	"maps"
	"slices"
	"strings"

	"ja-writing/internal/pyjson"
	"ja-writing/internal/pyre"
	"ja-writing/internal/pystr"
	"ja-writing/internal/pyunicode"
)

// 話題ごとの入れ替わり (本家の _topic_* と _topic_swap_risks)。「初日の受付は田中さん、二日目は鈴木さん」の人の組み合わせが入れ替わった推敲と、
// 「旧プランは使えません。新プランは使えます。」の否定が別の話題へ移った推敲を出す。同じ hunk の文をまとめて見る。話題の区切りは読点でなく、
// 話題の語から次の話題の語か文の終わりまで (「この間は、」→「この間は」のような読点の直しで区切りが変わらない)。
// kind topic は見直しの候補で、--fail-on に数えない。

var (
	topicParticles   = []string{"からは", "までは", "では", "には", "へは", "は"}
	topicKanji       = pyre.NewLazy(`[一-龥々〆ヵヶ]`, 0)
	topicNounEnd     = pyre.NewLazy(`[一-龥々〆ヵヶァ-ヴーA-Za-z0-9０-９Ａ-Ｚａ-ｚ）)」』]`, 0)
	topicNameChar    = pyre.NewLazy(`[一-龥々〆ヵヶァ-ヴー]`, 0)
	topicAlnum       = pyre.NewLazy(`[A-Za-z0-9]`, 0)
	topicHiragana    = pyre.NewLazy(`[ぁ-ゖ]`, 0)
	topicHonorifics  = []string{"さん", "さま", "くん", "ちゃん", "様", "氏", "殿", "先生", "君"}
	topicNotAfterHa  = pyre.NewLazy(`ず|じめ|っき`, 0)
	topicNotAfterDe  = pyre.NewLazy(`な[いくかけ]|ありません|ござい`, 0)
	topicSpace       = pyre.NewLazy(`[ 　]+`, 0)
	topicIdioms      = pyre.NewLazy(`問わず|(?:に)?関係なく|(?:に)?(?:かかわ|関わ|拘)らず|(?:のみ|だけ)?に限らず|むだなく|無駄なく|間もなく|まもなく|ほどなく|余儀なく|滞りなく|とどこおりなく|漏れなく|もれなく|隈なく|くまなく|遠慮なく|迷わず|欠かさず|残らず|相変わらず|取りあえず|とりあえず|取り敢えず|思わず|絶えず|少なからず|構わず|かまわず|知らず知らず|さりげなく|何気なく|なにげなく|問題(?:は|が|も)?なし`, 0)
	topicNashi       = pyre.NewLazy(`(?<![はてと])なし(?![いくかけげさと崩])`, 0)
	topicTail        = pyre.NewLazy(`(?:になっています|になっている|になっております|となっています|となっている|となっております|になります|となります|です|だ|である|ます)$`, 0)
	topicJoiner      = pyre.NewLazy(`(?<=[すだ])(?:が|けれども|けれど|けど|し)$`, 0)
	topicShika       = pyre.NewLazy(`しか(?![しもたるりられけ])(?=[^、。，．]{0,20}?(?:ない|なく|なかっ|ません|ず))`, 0)
	topicOnly        = pyre.NewLazy(`だけ(?!ど|れど)|のみ`, 0)
	topicPerson      = pyre.NewLazy(`(?<![一-龥々〆ヵヶァ-ヴーA-Za-z])([一-龥々〆ヵヶァ-ヴー]{1,6}?)(さん|さま|様|氏|殿|先生|くん|君|ちゃん)(?![一-龥々〆ヵヶァ-ヴー])`, 0)
	topicPersonBad   = []string{"仏", "利用者", "奥", "子", "客", "母", "父", "王", "疲", "皆", "皆々", "神", "義母", "義父", "苦労", "諸", "顧客"}
	topicPersonBadIn = wordSet(topicPersonBad)
)

const (
	topicOkuriEnd    = "いきしちみりえけせめれぎじびげ"   // 名詞の送り仮名の終わり (問い合わせ、仕組み、切り替え)
	topicKeyBoundary = "、，,。．！？!?「『（(：:をが" // この字のあとから助詞までを話題の語にする
	topicBlankMarks  = "、，,。．"
	topicHeadMarks   = "、，,"
	topicEndMarks    = "、，,。．！？!?"
	topicKeyMax      = 24 // 話題の語の字数の上限 (長い語は終わりの側を残す)
	topicKeyScan     = 40 // 話題の語の始まりを探す字数の上限
)

// topicNounEndAt は文の [0, end) が話題の語の終わりの形か (漢字、片仮名、英数字、閉じかっこ、漢字のあとの名詞の送り仮名、人名の敬称)。
func topicNounEndAt(c ctext, end int) bool {
	if end <= 0 {
		return false
	}
	for _, h := range topicHonorifics {
		if begin := end - pystr.Len(h); begin > 0 && hasPrefixAt(c.rs, begin, h) && matchAt(topicNameChar, c.t, begin-1) {
			return true
		}
	}
	ch := c.rs[end-1]
	switch {
	case matchAt(topicNounEnd, c.t, end-1):
		return true
	case ch == ' ' || ch == 0x3000:
		return end >= 2 && matchAt(topicAlnum, c.t, end-2)
	case strings.ContainsRune(topicOkuriEnd, ch):
		if end >= 2 && matchAt(topicKanji, c.t, end-2) {
			return true
		}
		return end >= 3 && matchAt(topicHiragana, c.t, end-2) && matchAt(topicKanji, c.t, end-3)
	}
	return false
}

// topicNormal は話題の語の書き方にそろえた字 (NFKC にして空白を除く)。
func topicNormal(text string) string {
	return topicSpace.MustSub("", pyunicode.Normalize(pyunicode.NFKC, text))
}

// topicMarker は文の中の話題の印。begin は語の始め、end は助詞の終わり。
type topicMarker struct {
	begin, end int
	key        string
}

func topicMarkers(c ctext) []topicMarker {
	var out []topicMarker
	lastEnd := 0
	for found, r := range c.rs {
		if r != 'は' {
			continue
		}
		start, particle := found, "は"
		for _, p := range topicParticles {
			if at := found + 1 - pystr.Len(p); at >= 0 && hasPrefixAt(c.rs, at, p) {
				start, particle = at, p
				break
			}
		}
		if start < lastEnd || (particle == "は" && matchAt(topicNotAfterHa, c.t, found+1)) ||
			(particle == "では" && matchAt(topicNotAfterDe, c.t, found+1)) || !topicNounEndAt(c, start) {
			continue
		}
		begin := start
		for begin > lastEnd && !strings.ContainsRune(topicKeyBoundary, c.rs[begin-1]) && start-begin < topicKeyScan {
			begin--
		}
		key := pyunicode.Runes(topicNormal(runeSlice(c.rs, begin, start)))
		if len(key) == 0 {
			continue
		}
		out = append(out, topicMarker{begin, found + 1, pyunicode.FromRunes(key[max(0, len(key)-topicKeyMax):])})
		lastEnd = found + 1
	}
	return out
}

func isTopicBlank(rs []rune) bool {
	return !slices.ContainsFunc(rs, func(r rune) bool { return !strings.ContainsRune(topicBlankMarks, r) && !pyunicode.IsSpace(r) })
}

// topicTrim は中身の前の読点と空白、後ろの句読点と空白を外す。
func topicTrim(rs []rune) string {
	begin, end := 0, len(rs)
	for begin < end && (strings.ContainsRune(topicHeadMarks, rs[begin]) || pyunicode.IsSpace(rs[begin])) {
		begin++
	}
	for end > begin && (strings.ContainsRune(topicEndMarks, rs[end-1]) || pyunicode.IsSpace(rs[end-1])) {
		end--
	}
	return pyunicode.FromRunes(rs[begin:end])
}

// topicSegment は話題の区切り 1 つ。content は中身、took は受けた中身か、source は受けた先の語 (受けた先がなければ自分の語)。
// 中身が句読点だけの話題 (「今週は、ステージングでは〜」の「今週は、」) は、同じ文のあとで最初に中身のある話題の終わりまでを中身にする (受けた中身)。
type topicSegment struct {
	key      string
	sentence int
	content  string
	took     bool
	source   string
}

func topicSegments(texts []string) []topicSegment {
	var out []topicSegment
	for index, text := range texts {
		c := newCtext(text)
		marks := topicMarkers(c)
		found := make([]topicSegment, len(marks))
		sourceEnd, sourceKey, haveSource := 0, "", false
		shared, haveShared := "", false
		for x := len(marks) - 1; x >= 0; x-- {
			key, particleEnd, end := marks[x].key, marks[x].end, len(c.rs)
			if x+1 < len(marks) {
				end = marks[x+1].begin
			}
			own := c.rs[particleEnd:end]
			switch {
			case !isTopicBlank(own):
				found[x] = topicSegment{key, index, topicTrim(own), false, key}
				sourceEnd, sourceKey, haveSource, haveShared = end, key, true, false
			case !haveSource:
				found[x] = topicSegment{key, index, topicTrim(own), true, key}
			default:
				if !haveShared {
					shared, haveShared = topicTrim(c.rs[particleEnd:sourceEnd]), true
				}
				found[x] = topicSegment{key, index, shared, true, sourceKey}
			}
		}
		out = append(out, found...)
	}
	return out
}

// topicNegationMarks は話題の中身の否定の印 (否定の形をした慣用の言い方を伏せてから数え、「なし」を足す)。
func topicNegationMarks(text string) [][2]int {
	masked := mustSubFunc(topicIdioms, pyre.NewText(text), maskWith("〇"))
	marks := negationMarks(masked)
	for _, m := range mustFinditer(topicNashi, pyre.NewText(masked), 0, pyre.NoEnd) {
		marks = append(marks, [2]int{m.Start(0), m.End(0)})
	}
	slices.SortFunc(marks, func(a, b [2]int) int { return slices.Compare(a[:], b[:]) })
	return marks
}

// topicFlipped は話題の中身どうしで否定の有無が変わったか。見つからなければ、文末の言い方 (です、になっています など) をそろえてもう一度見る。
func topicFlipped(old, new string) bool {
	if _, _, ok := negationFlipWith(old, new, topicNegationMarks); ok {
		return true
	}
	oldCore, newCore := topicTail.MustSub("", old), topicTail.MustSub("", new)
	if oldCore == "" || newCore == "" || (oldCore == old && newCore == new) {
		return false
	}
	_, _, ok := negationFlipWith(oldCore, newCore, topicNegationMarks)
	return ok
}

// topicLimiterSwap は「しか〜ない」と「だけ」「のみ」の言い換えか (範囲を絞るのは同じで、否定の印の数だけが変わる)。
func topicLimiterSwap(old, new string) bool {
	oldShika, newShika := topicShika.MustSearch(old), topicShika.MustSearch(new)
	oldOnly, newOnly := topicOnly.MustSearch(old), topicOnly.MustSearch(new)
	return (oldShika && !newShika && newOnly && !oldOnly) || (newShika && !oldShika && oldOnly && !newOnly)
}

// topicCore は中身の入れ替わりを見るための中身 (節をつなぐ語と文末の言い方を外す。有料ですが → 有料)。
func topicCore(text string) string { return topicTail.MustSub("", topicJoiner.MustSub("", text)) }

// topicMention は中身の人の語 (name は名前、shown は書き方)。
type topicMention struct{ name, shown string }

func topicPersons(text string) []topicMention {
	var found []topicMention
	for _, m := range mustFinditer(topicPerson, pyre.NewText(text), 0, pyre.NoEnd) {
		name, _ := m.Group(1)
		title, _ := m.Group(2)
		whole, _ := m.Group(0)
		rs := pyunicode.Runes(name)
		if topicPersonBadIn[name] || actorNotTitleSet[string(rs[len(rs)-1])+title] || ((title == "様" || title == "氏") && len(rs) < 2) {
			continue
		}
		found = append(found, topicMention{name, whole})
	}
	return found
}

// topicMove は話題から話題へ移った人 1 人。
type topicMove struct{ name, before, after string }

// topicCycle は moved のうち、巡り (A→B と B→A、A→B→C→A など) になる人の並び。最初に巡りに入る人の、後の話題から元の話題へ戻る最短の道の人を並べる。
func topicCycle(moved []topicMove) []topicMove {
	byTopic := map[string][]topicMove{}
	var roots []string
	for _, m := range moved {
		if _, ok := byTopic[m.before]; !ok {
			roots = append(roots, m.before)
		}
		byTopic[m.before] = append(byTopic[m.before], m)
	}
	component := topicComponents(roots, byTopic)
	at := slices.IndexFunc(moved, func(m topicMove) bool { return component[m.before] == component[m.after] })
	if at < 0 {
		return nil
	}
	first := moved[at]
	parents := map[string]topicMove{} // 話題 → その話題に着いた移動
	seen := map[string]bool{first.after: true}
	for frontier := []string{first.after}; len(frontier) > 0; {
		var following []string
		for _, topic := range frontier {
			for _, m := range byTopic[topic] {
				if m.after == first.before {
					path := []topicMove{m}
					for topic != first.after {
						step := parents[topic]
						path = append(path, step)
						topic = step.before
					}
					path = append(path, first)
					slices.Reverse(path)
					return path
				}
				if !seen[m.after] {
					seen[m.after] = true
					parents[m.after] = m
					following = append(following, m.after)
				}
			}
		}
		frontier = following
	}
	return nil
}

// topicComponents は話題を点・人を辺とした図の、強く連結した成分 (話題 → 成分の代表)。再帰を使わない Tarjan の方法。
func topicComponents(roots []string, byTopic map[string][]topicMove) map[string]string {
	order, low := map[string]int{}, map[string]int{}
	onStack, component := map[string]bool{}, map[string]string{}
	var stack []string
	type frame struct {
		node string
		next int
	}
	enter := func(node string) frame {
		order[node] = len(order)
		low[node] = order[node]
		stack = append(stack, node)
		onStack[node] = true
		return frame{node: node}
	}
	for _, root := range roots {
		if _, ok := order[root]; ok {
			continue
		}
		work := []frame{enter(root)}
		for len(work) > 0 {
			top := &work[len(work)-1]
			if edges := byTopic[top.node]; top.next < len(edges) {
				target := edges[top.next].after
				top.next++
				if _, ok := order[target]; !ok {
					work = append(work, enter(target))
				} else if onStack[target] {
					low[top.node] = min(low[top.node], order[target])
				}
				continue
			}
			node := top.node
			work = work[:len(work)-1]
			if len(work) > 0 {
				parent := work[len(work)-1].node
				low[parent] = min(low[parent], low[node])
			}
			if low[node] != order[node] {
				continue
			}
			for {
				member := stack[len(stack)-1]
				stack = stack[:len(stack)-1]
				onStack[member] = false
				component[member] = node
				if member == node {
					break
				}
			}
		}
	}
	return component
}

// topicParents は受けた中身を持つ話題 (「前半は、司会は〜、記録は〜」の「前半」) で始まる文の、あとの話題の語ごとの始めの話題の語 (親)。
func topicParents(segments []topicSegment) map[string]string {
	parents := map[string]string{}
	current, parent := -1, ""
	for _, seg := range segments {
		if seg.sentence != current {
			current, parent = seg.sentence, ""
			if seg.took && seg.source != seg.key {
				parent = seg.key
			}
		} else if parent != "" {
			parents[seg.key] = parent
		}
	}
	return parents
}

// topicComparable は元と後の同じ語の話題の区切りを比べるか。受けた中身は、元と後の両方で受けたときは受けた先の語が同じときだけ、片方だけで受けたときは
// 受けた先の語がもう片方の中身にあるときだけ比べる。親の話題で始まる文の話題は、元と後の親の語が違えば比べない (段落を入れ替えて、親の違う文が組になったとき)。
func topicComparable(old, new topicSegment, oldParent, newParent string) bool {
	if old.took && new.took {
		if old.source != new.source {
			return false
		}
	} else if old.took || new.took {
		taker, other := new, old
		if old.took {
			taker, other = old, new
		}
		if taker.source == taker.key || !strings.Contains(topicNormal(other.content), taker.source) {
			return false
		}
	}
	return oldParent == "" || newParent == "" || oldParent == newParent
}

// topicChange は話題ごとの入れ替わり 1 つ。kind は person (人の入れ替わり) か negation (否定の移動)、old と new は文の番号。
type topicChange struct {
	kind     string
	topics   []pyjson.Value
	old, new []int
}

// topicTable は 1 つの組の、比べる話題 (元と後のどちらでも 1 度だけ出て、topicComparable が比べるとした語)。
type topicTable struct {
	common   []string
	old, new map[string]topicSegment
	position map[string]int
}

func newTopicTable(oldTexts, newTexts []string) *topicTable {
	oldSegments, newSegments := topicSegments(oldTexts), topicSegments(newTexts)
	once := func(segments []topicSegment) map[string]topicSegment {
		counts, out := map[string]int{}, map[string]topicSegment{}
		for _, seg := range segments {
			counts[seg.key]++
			out[seg.key] = seg
		}
		maps.DeleteFunc(out, func(key string, _ topicSegment) bool { return counts[key] != 1 })
		return out
	}
	t := &topicTable{old: once(oldSegments), new: once(newSegments), position: map[string]int{}}
	oldParents, newParents := topicParents(oldSegments), topicParents(newSegments)
	for _, seg := range oldSegments {
		old, inOld := t.old[seg.key]
		new, inNew := t.new[seg.key]
		if inOld && inNew && topicComparable(old, new, oldParents[seg.key], newParents[seg.key]) {
			t.position[seg.key] = len(t.common)
			t.common = append(t.common, seg.key)
		}
	}
	return t
}

func (t *topicTable) sentences(keys []string) (old, new []int) {
	for _, k := range keys {
		old, new = append(old, t.old[k].sentence), append(new, t.new[k].sentence)
	}
	slices.Sort(old)
	slices.Sort(new)
	return slices.Compact(old), slices.Compact(new)
}

func topicChanges(oldTexts, newTexts []string) []topicChange {
	t := newTopicTable(oldTexts, newTexts)
	if len(t.common) < 2 {
		return nil
	}
	var out []topicChange
	if c, ok := t.personChange(); ok {
		out = append(out, c)
	}
	if c, ok := t.negationChange(oldTexts, newTexts); ok {
		out = append(out, c)
	}
	return out
}

// topicGroup は同じ中身を持つ話題の語 (受けた中身の話題が多いとき、同じ中身の人を話題ごとに数え直さない)。
type topicGroup struct {
	persons []topicMention
	keys    []string
}

func topicGroups(keys []string, by map[string]topicSegment) []*topicGroup {
	var out []*topicGroup
	index := map[string]*topicGroup{}
	for _, key := range keys {
		content := by[key].content
		g := index[content]
		if g == nil {
			g = &topicGroup{persons: topicPersons(content)}
			index[content] = g
			out = append(out, g)
		}
		g.keys = append(g.keys, key)
	}
	return out
}

// topicPlace は人の出る話題の数と、最初の話題、そこでの書き方。
type topicPlace struct {
	name  string
	count int
	first string
	shown string
}

func topicPlaces(groups []*topicGroup, same map[string]string) []*topicPlace {
	var out []*topicPlace
	index := map[string]*topicPlace{}
	for _, g := range groups {
		seen := map[string]bool{}
		for _, m := range g.persons {
			name := same[m.name]
			if seen[name] {
				continue
			}
			seen[name] = true
			p := index[name]
			if p == nil {
				p = &topicPlace{name: name, first: g.keys[0], shown: m.shown}
				index[name] = p
				out = append(out, p)
			}
			p.count += len(g.keys)
		}
	}
	return out
}

// personChange は人の入れ替わり: 元でも後でも 1 つの話題にだけ出る人が、別の話題へ移って巡りになったとき。
func (t *topicTable) personChange() (topicChange, bool) {
	// 受けた中身は受けた先の節をくり返すので、受けた先の話題も比べるときは入れない (人を 2 つの話題に数えてしまう)
	repeated := func(seg topicSegment) bool {
		_, compared := t.position[seg.source]
		return seg.took && compared
	}
	keys := slices.DeleteFunc(slices.Clone(t.common), func(k string) bool { return repeated(t.old[k]) || repeated(t.new[k]) })
	oldGroups, newGroups := topicGroups(keys, t.old), topicGroups(keys, t.new)
	// 同じ人の別の書き方 (向井理さんと向井さん) は 1 人にする (2 字以上の名前で始まる名前は、その名前にまとめる)
	same := map[string]string{}
	for _, g := range slices.Concat(oldGroups, newGroups) {
		for _, m := range g.persons {
			same[m.name] = m.name
		}
	}
	for name := range same {
		rs := pyunicode.Runes(name)
		for size := 2; size < len(rs); size++ {
			head := pyunicode.FromRunes(rs[:size])
			if _, ok := same[head]; ok {
				same[name] = head
				break
			}
		}
	}
	newPlaces := map[string]*topicPlace{}
	for _, p := range topicPlaces(newGroups, same) {
		newPlaces[p.name] = p
	}
	var moved []topicMove
	oldShown := map[string]string{}
	for _, p := range topicPlaces(oldGroups, same) {
		if n := newPlaces[p.name]; p.count == 1 && n != nil && n.count == 1 && p.first != n.first {
			moved = append(moved, topicMove{p.name, p.first, n.first})
			oldShown[p.name] = p.shown
		}
	}
	cycle := topicCycle(moved)
	if len(cycle) == 0 {
		return topicChange{}, false
	}
	slices.SortStableFunc(cycle, func(a, b topicMove) int { return t.position[a.before] - t.position[b.before] })
	c := topicChange{kind: "person"}
	var topics []string
	for _, m := range cycle {
		var arrived []string
		for _, other := range cycle {
			if other.after == m.before {
				arrived = append(arrived, newPlaces[other.name].shown)
			}
		}
		c.topics = append(c.topics, topicValue(m.before, pyjson.Strings([]string{oldShown[m.name]}), pyjson.Strings(arrived)))
		topics = append(topics, m.before)
	}
	c.old, c.new = t.sentences(topics)
	return c, true
}

func topicValue(topic string, old, new pyjson.Value) pyjson.Value {
	o := pyjson.NewObject()
	o.Set("topic", topic)
	o.Set("old", old)
	o.Set("new", new)
	return o
}

// memoize は f の結果を引数ごとに覚える (受けた中身の話題は、同じ長い中身を何度も数える)。
func memoize[K comparable, V any](f func(K) V) func(K) V {
	cache := map[K]V{}
	return func(k K) V {
		v, ok := cache[k]
		if !ok {
			v = f(k)
			cache[k] = v
		}
		return v
	}
}

// negationChange は否定の移動: 否定の印の数の合計が元と後で同じで、ある話題の中身から否定が消え、別の話題の中身に否定が増えたとき。
// 2 つの話題の中身がそのまま入れ替わったとき (値も一緒に動いた形) は、topicFlipped がなくても組にする。
func (t *topicTable) negationChange(oldTexts, newTexts []string) (topicChange, bool) {
	negations := memoize(func(text string) int { return len(topicNegationMarks(text)) })
	total := 0
	for _, text := range oldTexts {
		total += len(topicNegationMarks(text))
	}
	for _, text := range newTexts {
		total -= len(topicNegationMarks(text))
	}
	if total != 0 {
		return topicChange{}, false
	}
	limiterSwap := memoize(func(p [2]string) bool { return topicLimiterSwap(p[0], p[1]) })
	flipped := memoize(func(p [2]string) bool { return topicFlipped(p[0], p[1]) })
	core := memoize(topicCore)
	var lost, gained, unflipped []string
	for _, key := range t.common {
		old, new := t.old[key].content, t.new[key].content
		before, after := negations(old), negations(new)
		if old == new || before == after || (max(before-after, after-before) == 1 && limiterSwap([2]string{old, new})) {
			continue
		}
		switch {
		case !flipped([2]string{old, new}):
			unflipped = append(unflipped, key)
		case before > after:
			lost = append(lost, key)
		default:
			gained = append(gained, key)
		}
	}
	// 受けた中身の話題 (「自動更新は、Windows 用では〜」の「自動更新」) より、自分の中身のある話題を先に選ぶ
	byRank := func(a, b string) int {
		if x, y := t.old[a].took, t.old[b].took; x != y {
			if y {
				return -1
			}
			return 1
		}
		return t.position[a] - t.position[b]
	}
	all := slices.Concat(lost, gained, unflipped)
	slices.SortFunc(lost, byRank)
	slices.SortFunc(gained, byRank)
	first, second, ok := t.firstPair(lost, gained)
	if !ok && len(unflipped) > 0 {
		ends := map[[2]string]string{}
		coresOf := func(key string) [2]string {
			return [2]string{core(t.old[key].content), core(t.new[key].content)}
		}
		for _, key := range all {
			if _, seen := ends[coresOf(key)]; !seen {
				ends[coresOf(key)] = key
			}
		}
		loses := func(key string) bool { return negations(t.old[key].content) > negations(t.new[key].content) }
		slices.SortFunc(all, byRank)
		for _, key := range all {
			c := coresOf(key)
			other, found := ends[[2]string{c[1], c[0]}]
			if found && other != key && c[0] != c[1] && loses(key) != loses(other) {
				first, second, ok = key, other, true
				break
			}
		}
	}
	if !ok {
		return topicChange{}, false
	}
	if t.position[first] > t.position[second] {
		first, second = second, first
	}
	c := topicChange{kind: "negation"}
	for _, key := range []string{first, second} {
		c.topics = append(c.topics, topicValue(key, t.old[key].content, t.new[key].content))
	}
	c.old, c.new = t.sentences([]string{first, second})
	return c, true
}

// firstPair は lost と gained (どちらも並べた順) から、元の中身の違う最初の組を選ぶ (組を全部は作らない)。
func (t *topicTable) firstPair(lost, gained []string) (string, string, bool) {
	if len(lost) == 0 || len(gained) == 0 {
		return "", "", false
	}
	head := t.old[gained[0]].content
	other := slices.IndexFunc(gained, func(k string) bool { return t.old[k].content != head })
	for _, key := range lost {
		if t.old[key].content != head {
			return key, gained[0], true
		}
		if other >= 0 {
			return key, gained[other], true
		}
	}
	return "", "", false
}

// sideText は 1 つの側の文。
type sideText struct {
	side int
	text string
}

// textsOf は候補の元の文と後の文の集まり (話題の候補を重ねて出さないために使う)。
func textsOf(items []riskItem) map[sideText]bool {
	out := map[sideText]bool{}
	for _, item := range items {
		out[sideText{0, riskString(item.risk, "old")}] = true
		out[sideText{1, riskString(item.risk, "new")}] = true
	}
	return out
}

// topicSwapRisks は話題ごとの入れ替わり (kind topic、subkind person か negation)。negations と swaps は今の候補が出た文で、
// 人の入れ替わりは swap、否定の移動は negation の候補と同じ文だけなら出さない。
func (s *sides) topicSwapRisks(groups []*sentenceGroup, negations, swaps map[sideText]bool, masks *[2]*masker) []*pyjson.Object {
	bodiesOf := func(m *masker, sentences []sentence) (bodies []body, texts []string) {
		for _, sn := range sentences {
			if b, ok := m.body(sn); ok {
				bodies, texts = append(bodies, b), append(texts, b.text)
			}
		}
		return bodies, texts
	}
	var out []*pyjson.Object
	for _, group := range groups {
		if len(group.old) == 0 || len(group.new) == 0 {
			continue
		}
		oldBodies, oldTexts := bodiesOf(masks[0], group.old)
		newBodies, newTexts := bodiesOf(masks[1], group.new)
		if len(oldBodies) == 0 || len(newBodies) == 0 {
			continue
		}
		for _, c := range topicChanges(oldTexts, newTexts) {
			seen := negations
			if c.kind == "person" {
				seen = swaps
			}
			fresh := func(side int, bodies []body, indexes []int) bool {
				return slices.ContainsFunc(indexes, func(i int) bool { return !seen[sideText{side, bodies[i].raw}] })
			}
			if !fresh(0, oldBodies, c.old) && !fresh(1, newBodies, c.new) {
				continue
			}
			d := pyjson.NewObject()
			d.Set("topics", c.topics)
			out = append(out, newRisk("topic", c.kind, oldBodies[c.old[0]].line, newBodies[c.new[0]].line, topicJoin(oldBodies, c.old), topicJoin(newBodies, c.new), true, true, d))
		}
	}
	return out
}

// topicJoin は候補の元と後の文をつなぐ。別の行の文で、前の文が句点などで終わらないとき (箇条書きの項目) は全角の空白を挟む。
func topicJoin(bodies []body, indexes []int) string {
	var parts strings.Builder
	last := ""
	for n, i := range indexes {
		b := bodies[i]
		if n > 0 && b.line != bodies[indexes[n-1]].line && !pystr.EndsWithAny(last, []string{"。", "．", "！", "？", "!", "?"}) {
			parts.WriteString("\u3000")
		}
		parts.WriteString(b.raw)
		last = b.raw
	}
	return parts.String()
}
