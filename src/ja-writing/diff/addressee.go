package diff

import (
	"slices"
	"strings"

	"ja-writing/internal/pyre"
	"ja-writing/internal/pystr"
	"ja-writing/internal/pyunicode"
)

// 宛名の候補のうち、担当を述べた文の頭の句 (本家の _topic_name_kept)。「初日の受付は田中さん、」のような主題の句は、反対の側の対応する文の同じ順番の
// 「さん」「様」の前に同じ名前があれば、句の形だけを変えた推敲として宛名の候補にしない。名前・敬称・担当の順が変わったときは候補にする。

var (
	addresseeTopic  = pyre.NewLazy(`[一-鿿々〆〇ァ-ヴーA-Za-zＡ-Ｚａ-ｚ0-9０-９][はをがも][ \t　]*(?=[一-鿿々〆〇ァ-ヴーA-Za-zＡ-Ｚａ-ｚ0-9０-９])`, 0)
	topicNameTail   = pyre.NewLazy(`[一-鿿々〆〇ァ-ヴーA-Za-zＡ-Ｚａ-ｚ0-9０-９]+$`, 0)
	topicPrefixWord = pyre.NewLazy(`[一-鿿々〆〇ァ-ヴーA-Za-zＡ-Ｚａ-ｚ0-9０-９]+`, 0)
	topicKanaWord   = pyre.NewLazy(`(?<![一-鿿々〆〇ァ-ヴーA-Za-zＡ-Ｚａ-ｚ0-9０-９ぁ-ゖ])[ぁ-ゖ]{2,}(?=[一-鿿々〆〇ァ-ヴーA-Za-zＡ-Ｚａ-ｚ0-9０-９])`, 0)
	honorificAfter  = pyre.NewLazy(`(?<=[一-鿿々〆〇○ぁ-ゖァ-ヴーA-Za-zＡ-Ｚａ-ｚ0-9０-９])(?:さん|様)`, 0)

	honorificNotName = append([]string{"皆", "みな", "たく", "お客", "お子", "お父", "お母", "お兄", "お姉", "おじい", "おばあ", "お疲れ", "ご苦労", "おかげ", "お陰", "お互い"}, addresseeFamily...)
)

// honorificName は文の中の「さん」「様」の位置と敬称。
type honorificName struct {
	at   int
	word string
}

func honorificPlaces(text string) []honorificName {
	rs := pyunicode.Runes(text)
	var out []honorificName
	for _, m := range mustFinditer(honorificAfter, pyre.NewText(text), 0, pyre.NoEnd) {
		start, word := m.Start(0), group0(m)
		if pystr.EndsWithAny(runeSlice(rs, 0, start), honorificNotName) ||
			(word == "様" && slices.Contains(addresseeNotHonorific, runeSlice(rs, max(0, start-1), start+1))) {
			continue
		}
		out = append(out, honorificName{start, word})
	}
	return out
}

// namedText はつないだ文と、その中の名前の並び。offsets は文ごとの始まり。
type namedText struct {
	text    []rune
	names   []honorificName
	offsets []int
}

func namedTextOf(sentences []sentence) *namedText {
	var sb strings.Builder
	n := &namedText{}
	size := 0
	for _, sn := range sentences {
		n.offsets = append(n.offsets, size)
		size += pystr.Len(sn.text)
		sb.WriteString(sn.text)
	}
	n.text, n.names = pyunicode.Runes(sb.String()), honorificPlaces(sb.String())
	return n
}

// topicNames は宛名の句と反対の側の文を照らす。つないだ文は範囲ごとに 1 度だけ作る。
type topicNames struct {
	s      *sides
	places [2]map[int]*placeEntry
	groups []*sentenceGroup
	texts  map[topicRange]*namedText
}

// topicRange は塊 group の side の側の、first から last までの文。
type topicRange struct{ group, side, first, last int }

const unpairedOnly = -1

func (n *topicNames) textOf(r topicRange, sentences func() []sentence) *namedText {
	found := n.texts[r]
	if found == nil {
		found = namedTextOf(sentences())
		n.texts[r] = found
	}
	return found
}

// around は組の文 sentences[index] と、そのすぐ前とすぐあとの組にならなかった文をつないだもの。first は最初の文の番号。
func (n *topicNames) around(group, side int, sentences []sentence, index int, paired map[int]bool) (text *namedText, first int) {
	first, last := index, index
	for first > 0 && !paired[first-1] {
		first--
	}
	for last+1 < len(sentences) && !paired[last+1] {
		last++
	}
	return n.textOf(topicRange{group, side, first, last}, func() []sentence { return sentences[first : last+1] }), first
}

func (n *topicNames) kept(side int, token valueToken) bool {
	value := pyunicode.Runes(token.key)
	topics := mustFinditer(addresseeTopic, pyre.NewText(token.key), 0, pyre.NoEnd)
	if len(topics) == 0 {
		return false
	}
	topic := topics[len(topics)-1]
	honorific := "さん"
	if strings.HasSuffix(token.key, "様") {
		honorific = "様"
	}
	nameEnd := len(value) - pystr.Len(honorific)
	person := string(stripSpaceish(pySlice(value, topic.End(0), nameEnd)))
	entry := n.places[side][token.body.line]
	start := findRunes(n.s.texts[side], value, token.body.start)
	if person == "" || start < 0 || entry == nil {
		return false
	}
	index, ok := sentenceAt(entry.ranges, start, map[*placeEntry]bool{}, entry)
	if !ok {
		return false
	}
	group := n.groups[entry.group]
	mine, others := group.old, group.new
	if side == 1 {
		mine, others = others, mine
	}
	pairs, pairedOthers := map[int]int{}, intSet(group.pairs, side == 0)
	for _, p := range group.pairs {
		pairs[p[side]] = p[1-side]
	}
	own, first := n.around(entry.group, side, mine, index, intSet(group.pairs, side == 1))
	var other *namedText
	if partner, ok := pairs[index]; ok {
		other, _ = n.around(entry.group, 1-side, others, partner, pairedOthers)
	} else {
		other = n.textOf(topicRange{entry.group, 1 - side, unpairedOnly, unpairedOnly}, func() []sentence {
			var out []sentence
			for i, sn := range others {
				if !pairedOthers[i] {
					out = append(out, sn)
				}
			}
			return out
		})
	}
	at := start + nameEnd - mine[index].start + own.offsets[index-first]
	order := slices.IndexFunc(own.names, func(h honorificName) bool { return h.at == at })
	if order < 0 || order >= len(other.names) || other.names[order].word != honorific {
		return false
	}
	position, slot := other.names[order].at, 0
	if order > 0 {
		slot = other.names[order-1].at + pystr.Len(other.names[order-1].word)
	}
	before := runeSlice(other.text, slot, position)
	if topicReplaced(token.key, runeSlice(value, 0, topic.Start(0)+1), before) {
		return false
	}
	if nameEndsAt(other.text, person, position) {
		return true
	}
	// 句の前の語 (初日に、総務の) を外した名前で比べる。外した 2 字以上の語が、反対の側の名前の前に全部あるときだけ
	// (総務の田中 → 経理の田中、初日に田中さん → 二日目に田中さん は候補にする)
	name := firstMatch(topicNameTail, person)
	if name == nil || name.Start(0) == 0 {
		return false
	}
	lead := pyre.NewText(person).Slice(0, name.Start(0))
	return nameEndsAt(other.text, group0(name), position) && !slices.ContainsFunc(matchTexts(topicPrefixWord, lead), func(w string) bool {
		return pystr.Len(w) >= 2 && !strings.Contains(before, w)
	})
}

// topicReplaced は句の頭の話題の語を別の語に替えたか (東京会場の受付は → 大阪会場の受付は)。prefix は句 value の話題、before は反対の側の名前の前。
// 語を外しただけ・足しただけなら偽。
func topicReplaced(value, prefix, before string) bool {
	rs := pyunicode.Runes(before)
	clause := pyunicode.FromRunes(rs[lastOfRunes(rs, "、。，．！？\n")+1:])
	theirs := matchTexts(topicPrefixWord, clause)
	if len(theirs) > 0 && strings.HasSuffix(clause, theirs[len(theirs)-1]) {
		theirs = theirs[:len(theirs)-1] // 名前の並び
	}
	theirs = append(theirs, matchTexts(topicKanaWord, clause)...)
	missingIn := func(text string) func(string) bool {
		return func(w string) bool { return !strings.Contains(text, w) }
	}
	return slices.ContainsFunc(append(matchTexts(topicPrefixWord, prefix), matchTexts(topicKanaWord, prefix)...), missingIn(clause)) &&
		slices.ContainsFunc(theirs, missingIn(value))
}

func findRunes(text, want []rune, from int) int {
	for at := max(0, from); at+len(want) <= len(text); at++ {
		if slices.Equal(text[at:at+len(want)], want) {
			return at
		}
	}
	return -1
}

func isNameKanji(r rune) bool {
	return (r >= '一' && r <= '鿿') || strings.ContainsRune("々〆〇", r)
}

// nameEndsAt は text の position の前が name で終わるか。漢字だけの名前のすぐ前に漢字が続いて 3 字以下の並びになる (林さん → 小林さん) なら、別の名前。
func nameEndsAt(text []rune, name string, position int) bool {
	n := pyunicode.Runes(name)
	begin := position - len(n)
	if begin < 0 || !slices.Equal(text[begin:position], n) {
		return false
	}
	if slices.ContainsFunc(n, func(r rune) bool { return !isNameKanji(r) }) {
		return true
	}
	extra := 0
	for extra < 3 && begin-extra > 0 && isNameKanji(text[begin-extra-1]) {
		extra++
	}
	return extra == 0 || extra+len(n) > 3
}
