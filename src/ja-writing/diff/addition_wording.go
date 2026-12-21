package diff

import (
	"slices"
	"strings"

	"ja-writing/internal/pyre"
	"ja-writing/internal/pystr"
	"ja-writing/internal/pyunicode"
)

// 保証と再発防止の誓いの句の言い方 (本家の _addition_promise_wordings_full・_AdditionDocument の wording_*・scope_*・target_*)。
// 原文の本文に同じ言い方の句が推敲後と同じ数以上あれば、残した句として候補にしない。同じ言い方でも、保証の相手か条件が替わった句と、読点の後ろに原文にない中身を足した句は残した句にしない。

var (
	wordingTrail     = pyre.NewLazy(`[\s、，,:：*＊）)」』】\]]+$`, 0)
	wordingParticle  = pyre.NewLazy(`(?:につきまして(?:は|も)?|におきまして(?:は|も)?|に関しまして(?:は|も)?|に対しまして(?:は|も)?|におかれましては|によりまして|を通じて|を通して|にて|にも|によって|により|において(?:は|も)?|における|について(?:は|も)?|に対して(?:は|も)?|に関して(?:は|も)?|にとって(?:は|も)?|としては|として|からは|までは|では|でも|には|とは|へは|から|まで|が|は|を|も|の|に|で|と|へ)$`, 0)
	wordingInclusive = pyre.NewLazy(`^[\s、，,:：*＊）)」』】\]]*(?:につきましても|におきましても|に関しましても|に対しましても|においても|についても|に対しても|に関しても|にとっても|にも|でも|も|まで)[\s、，,:：*＊）)」』】\]]*$`, 0)
	wordingWord      = pyre.NewLazy(`(?:[一-龥々〆ヵヶァ-ヴーA-Za-z0-9０-９Ａ-Ｚａ-ｚ._\-]{1,16}[ 　]*(?:と|や|・|及び|および|並びに)[ 　]*)*[一-龥々〆ヵヶァ-ヴーA-Za-z0-9０-９Ａ-Ｚａ-ｚ._\-]{1,16}$`, 0)
	wordingWordHead  = pyre.NewLazy(`(?:[一-龥々〆ヵヶァ-ヴーA-Za-z0-9０-９Ａ-Ｚａ-ｚ._\-]{1,16}[ 　]*(?:と|や|・|及び|および|並びに)[ 　]*)*(?:[一-龥々〆ヵヶァ-ヴーA-Za-z0-9０-９Ａ-Ｚａ-ｚ._\-]{1,16}(?:さま|さん|たち)?|みなさま|みなさん|みんな)$`, 0)
	wordingLatin     = pyre.NewLazy(`(?:[A-Za-z0-9][A-Za-z0-9._\-]*[ 　]+)+$`, 0)
	wordingMod       = pyre.NewLazy(`((?:[A-Za-z0-9][A-Za-z0-9._\-]*[ 　]+)*[一-龥々〆ヵヶァ-ヴーA-Za-z0-9０-９Ａ-Ｚａ-ｚ._\-]{1,16})の(?:お|ご)?$`, 0)
	wordingTopic     = pyre.NewLazy(`(?:につきましては|につきましても|に関しましては|に関しましても|におきましては|においては|においても|については|についても|に関しては|に関しても|としては|では|でも|には|にも|は|も|が)$`, 0)
	wordingAlways    = pyre.NewLazy(`(?:いつでも|いつまでも|どなたでも|どなた様でも|どなたさまでも|誰でも|だれでも|どこでも|どこからでも|無条件で|無条件に)$`, 0)

	// wordingLimiter は句の前の語のすぐあとの、範囲や条件を決める語。グループの順は wordingLimiterKinds と同じ。
	// 程度や話の運びの言い方 (できるだけ、なぜなら、先ほど、だからこそ) は数えない。
	wordingLimiter      = pyre.NewLazy(`(?:(に限り|にかぎり|に限って|にかぎって|に限定して|に限定し|(?<!できる)だけ|のみ|(?<![ただ])ばかり|(?<=[一-龥々〆ヵヶァ-ヴー0-9０-９])(?:限り|かぎり))|(を除き|をのぞき|を除いて|をのぞいて|を除けば|をのぞけば|以外)|((?:を|も)?含め(?:て)?)|(に限らず|にかぎらず)|((?<!から)こそ)|((?<![お押抑])さえ|すら)|(など)|(であれば|(?<!なぜ)(?<!何故)ならば|(?<!なぜ)(?<!何故)(?<!言う)(?<!換える)なら)|((?<![先後今])(?<!さき)(?<!のち)(?<!なる)(?<!この)(?<!いま)ほど|くらい|ぐらい))$`, 0)
	wordingLimiterKinds = []string{"のみ", "以外", "含め", "に限らず", "こそ", "さえ", "など", "なら", "ほど"}

	kanaForm    = pyre.NewLazy(`頂(?=[いかきくけこ])|出来(?=[たてれまるなずよ])|(?<=[るうくすつぬぶむぐいた])事(?=[はがもをにでの])|致(?=し)|(?<=[のたいうくすつぬむるぐぶ])為(?!替)|下(?=さ[いるっ])|(?<=て)見(?=[るたてれまよ])`, 0)
	kanaReplace = map[string]string{"頂": "いただ", "出来": "でき", "事": "こと", "致": "いた", "為": "ため", "下": "くだ", "見": "み"}

	scopePreventEnd   = pyre.NewLazy(`(?:ない|ぬ)よう(?:に)?$`, 0)
	scopeGuaranteeEnd = pyre.NewLazy(`(?:ます|ません)$`, 0)
	scopeWord         = pyre.NewLazy(`[一-龥々〆ヵヶァ-ヴーA-Za-z0-9０-９Ａ-Ｚａ-ｚ]{2,}`, 0)
	scopeDrop         = pyre.NewLazy(`[^一-龥々〆ヵヶァ-ヴーA-Za-z0-9０-９Ａ-Ｚａ-ｚ]+`, 0)
	scopeDigits       = strings.NewReplacer("0", "〇", "1", "一", "2", "二", "3", "三", "4", "四", "5", "五", "6", "六", "7", "七", "8", "八", "9", "九", "０", "〇", "１", "一", "２", "二", "３", "三", "４", "四", "５", "五", "６", "六", "７", "七", "８", "八", "９", "九", "ダブル", "二重")

	headWhole = pyre.NewLazy(`(?:ユーザー?|利用者|顧客|カスタマー|お?客)(?:様|さま|さん|殿|各位)?`, 0)
)

type rewrite struct {
	from *pyre.Lazy
	to   string
}

func applyRewrites(table []rewrite, text string) string {
	for _, r := range table {
		text = r.from.MustSub(r.to, text)
	}
	return text
}

// kanaFormsPlain は原文の句を探す 2 つ目の文のそろえ方 (句の語が漢字の形の句も数えるため。wordingUnits)。
var kanaFormsPlain = []rewrite{
	{pyre.NewLazy(`頂(?=[けきく])`, 0), "いただ"},
	{pyre.NewLazy(`出来(?=[まるなず])`, 0), "でき"},
	{pyre.NewLazy(`(?<=[るうくすつぬぶむぐい])事(?=[はがもを])`, 0), "こと"},
	{pyre.NewLazy(`致(?=し)`, 0), "いた"},
}

// sameWords は推敲でよくある同じ意味の書き換え (当社の製品 → 弊社の製品)。相手や中身の入れ替えと読まないために、比べる前にそろえる。
// 最後の 1 つは客と使う人を指す語で、句のすぐ前の語では sameWordsHead で 2 つに分ける (お客様 → ユーザー は相手が替わることがある)。
var (
	sameWords = []rewrite{
		{pyre.NewLazy(`(?:弊|小|自)社|(?:我|わ)が社`, 0), "当社"},
		{pyre.NewLazy(`弊(?=店|行|院|校|館|局|園|室|部|課)`, 0), "当"},
		{pyre.NewLazy(`貴(?=社|店|行|院|校|館|局|園)`, 0), "御"},
		{pyre.NewLazy(`(?:バ|ヴァ)ージョン`, 0), "\u7248"},
		{pyre.NewLazy(`有償`, 0), "有料"},
		{pyre.NewLazy(`無償`, 0), "無料"},
		{pyre.NewLazy(`チェック`, 0), "確認"},
		{pyre.NewLazy(`ユーザー?|顧客|カスタマー|お客(?:様|さま|さん)?`, 0), "利用者"},
	}
	sameWordsHead = append(slices.Clone(sameWords[:len(sameWords)-1]), []rewrite{
		{pyre.NewLazy(`ユーザー?`, 0), "利用者"},
		{pyre.NewLazy(`顧客|カスタマー|お客(?:様|さま|さん)?`, 0), "顧客"},
	}...)
)

var (
	peoplePrefix = pyre.NewLazy(`^(?:皆|みな)(?=様|さま|さん)`, 0)
	samaTail     = pyre.NewLazy(`様$`, 0)
	politeHead   = pyre.NewLazy(`^[ごお](?=[一-龥々ァ-ヴ])`, 0)
	politeTail   = pyre.NewLazy(`(?:様|さま|さん|殿)$`, 0)

	targetNow     = wordSet([]string{"いま", "今", "現在", "現状", "現行"})
	targetCurrent = wordSet([]string{"利用", "利用中", "加入", "加入中", "契約", "契約中", "既存"})
	targetPerson  = wordSet([]string{"かた", "みなさま", "みなさん", "みんな", "各位", "方", "方々", "皆"})
)

const (
	clientWord = "顧客"
	userWord   = "利用者"
)

func stripWordingTail(before string) string {
	return wordingTrail.MustSub("", wordingParticle.MustSub("", wordingTrail.MustSub("", before)))
}

// peopleNorm は人を指す語の書き分けをそろえる (皆様・皆さま → みなさま、お客様 → お客さま)。
func peopleNorm(word string) string {
	return samaTail.MustSub("さま", peoplePrefix.MustSub("みな", word))
}

// targetNorm は保証の相手の語をそろえる。head は句のすぐ前の語か (全体が客か使う人を指す語なら 2 つを分ける。複合語の中の語は分けない)。
func targetNorm(word string, head bool) string {
	whole := head && headWhole.MustFullMatch(word)
	table := sameWords
	if whole {
		table = sameWordsHead
	}
	word = applyRewrites(table, peopleNorm(word))
	if word != "みなさま" && word != "みなさん" {
		if plain := politeTail.MustSub("", politeHead.MustSub("", word)); plain != "" {
			word = plain
		}
	}
	switch {
	case word == "客" && whole:
		return clientWord
	case word == "客":
		return userWord
	case targetPerson[word]:
		return "人"
	case targetCurrent[word]:
		return "既存"
	case targetNow[word]:
		return "現在"
	}
	return word
}

// wording は句の言い方: 句の前の語 (範囲や条件を決める語の種類つき) と、句の頭から最初の「。」か「、」の前まで。
type wording struct{ word, phrase string }

// upgraded は、句のすぐ前の語が客を指す語なら使う人を指す語に替えた言い方。使う人をお客様に上げる推敲 (ユーザーは → お客様は) を原文と同じ言い方にするため、
// 推敲後の句にだけ使う (逆の向きは相手が替わることがある)。
func (w wording) upgraded() (wording, bool) {
	rest, ok := strings.CutPrefix(w.word, clientWord)
	return wording{userWord + rest, w.phrase}, ok
}

// promiseTarget は保証の相手と条件: 句の前の語の修飾と主題 (quals。\x00 でつなぐ)、相手を比べる手がかりの文、句のすぐ前に「いつでも」などがあるか。
type promiseTarget struct {
	quals, context string
	always         bool
}

func (t promiseTarget) words() []string {
	if t.quals == "" {
		return nil
	}
	return strings.Split(t.quals, "\x00")
}

// wordingForms は句の 2 つの取り方の言い方。plain は範囲や条件を決める語を外さない取り方で、limited で句の前の語が取れない (hasWord が偽) 句どうしの言い換えに使う。
type wordingForms struct {
	limited, plain wording
	hasWord        bool
	target         promiseTarget
}

func lastOfRunes(text []rune, marks string) int {
	for i := len(text) - 1; i >= 0; i-- {
		if strings.ContainsRune(marks, text[i]) {
			return i
		}
	}
	return -1
}

func wordingFormsOf(text []rune, pos, end int, name string) wordingForms {
	stop := len(text)
	for k := end; k < len(text); k++ {
		if text[k] == '。' || text[k] == '、' {
			stop = k
			break
		}
	}
	phrase := runeSlice(text, pos, stop)
	if name == "ことはない" {
		// 句は動詞の最後のかなから始まるので、句の前の「、」か「。」から句の頭までを前の語にする
		same := wording{pystr.Strip(runeSlice(text, lastOfRunes(text[:pos], "、。")+1, pos)), phrase}
		return wordingForms{limited: same, plain: same, hasWord: true}
	}
	// 句の前の 200 字だけを見る (つないだ語が長く続く 1 文で、正規表現の時間が延びないため)
	floor := max(0, pos-200)
	raw := runeSlice(text, floor, pos)
	always := wordingAlways.MustSearch(wordingTrail.MustSub("", raw))
	before := stripWordingTail(raw)
	out := wordingForms{plain: wording{phrase: phrase}}
	if m := firstMatch(wordingWord, before); m != nil {
		out.plain.word = group0(m)
	}
	var kinds []string
	for range 4 {
		m := firstMatch(wordingLimiter, before)
		if m == nil {
			break
		}
		kind := limiterKind(m)
		if group0(m) == "以外" && matchAt(wordingInclusive, pyre.NewText(runeSlice(pyunicode.Runes(raw), m.End(0), pystr.Len(raw))), 0) {
			kind = "以外も"
		}
		// 同じ意味の重ねた言い方 (のみに限り、などなど) は 1 つにする。以外を除き (二重の否定) は重ねたまま残す
		last := ""
		if len(kinds) > 0 {
			last = kinds[len(kinds)-1]
		}
		repeated := last == kind && (kind == "のみ" || kind == "など")
		if !repeated && (kind != "のみ" || last != "に限らず") {
			kinds = append(kinds, kind)
		}
		raw = pyre.NewText(before).Slice(0, m.Start(0))
		before = stripWordingTail(raw)
	}
	slices.Reverse(kinds)
	reach, head := pystr.Len(before), ""
	var quals []string
	if m := firstMatch(wordingWordHead, before); m != nil {
		out.hasWord, head = true, targetNorm(group0(m), true)
		quals, reach = wordingQualifiers(pyre.NewText(before).Slice(0, m.Start(0)))
	}
	out.limited = wording{head + strings.Join(kinds, ""), phrase}
	// 手がかりの文は、修飾と主題を取り終えた所の前の、最後の読点か句点か改行のあとから句の頭まで
	// (旧プランをご利用中のお客様も → 旧プランのお客様も を食い違いに数えない)
	context := text[:pos]
	for len(context) > 0 && (context[len(context)-1] == '、' || pyunicode.IsSpace(context[len(context)-1])) {
		context = context[:len(context)-1]
	}
	lead := context[:min(reach+floor, len(context))]
	out.target = promiseTarget{strings.Join(quals, "\x00"), applyRewrites(sameWords, peopleNorm(pyunicode.FromRunes(context[lastOfRunes(lead, "。\n、")+1:]))), always}
	return out
}

func limiterKind(m *pyre.Match) string {
	for i, kind := range wordingLimiterKinds {
		if _, ok := m.Group(i + 1); ok {
			return kind
		}
	}
	return ""
}

// wordingQualifiers は句の前の語の前の字から、語の修飾 (旧プランの) と、1 つの語を挟んだ主題の語を取る。残りの字数も返す。
func wordingQualifiers(head string) ([]string, int) {
	var quals []string
	cut := func(m *pyre.Match, text string) string { return pyre.NewText(text).Slice(0, m.Start(0)) }
	for range 2 {
		if m := firstMatch(wordingLatin, head); m != nil {
			quals = append(quals, pystr.Strip(group0(m)))
			head = cut(m, head)
		} else if m := firstMatch(wordingMod, head); m != nil {
			word, _ := m.Group(1)
			q := targetNorm(word, false)
			if q == userWord || q == "契約者" || q == "加入者" {
				q = "既存" // ご利用の・ご契約の と同じ
			}
			quals, head = append(quals, q), cut(m, head)
		}
		rest := wordingTrail.MustSub("", head)
		topic := firstMatch(wordingTopic, rest)
		if topic == nil || topic.Start(0) == 0 {
			break
		}
		rest = wordingTrail.MustSub("", cut(topic, rest))
		word := firstMatch(wordingWordHead, rest)
		if word == nil {
			break
		}
		quals, head = append(quals, targetNorm(group0(word), false)), cut(word, rest)
	}
	return quals, pystr.Len(head)
}

// kanaText は漢字で書いた補助動詞などを句の型の形にそろえた文と、元の文の位置からそろえた文の位置への対応。
type kanaText struct {
	runes []rune
	at    []int
}

func kanaTextOf(text string) kanaText {
	rs := pyunicode.Runes(text)
	var out kanaText
	plain := func(from, to int) {
		for k := from; k < to; k++ {
			out.at = append(out.at, len(out.runes))
			out.runes = append(out.runes, rs[k])
		}
	}
	last := 0
	for _, m := range mustFinditer(kanaForm, pyre.NewText(text), 0, pyre.NoEnd) {
		plain(last, m.Start(0))
		for range m.End(0) - m.Start(0) {
			out.at = append(out.at, len(out.runes))
		}
		out.runes = append(out.runes, pyunicode.Runes(kanaReplace[group0(m)])...)
		last = m.End(0)
	}
	plain(last, len(rs))
	out.at = append(out.at, len(out.runes))
	return out
}

func (k kanaText) forms(c promiseClause) wordingForms {
	return wordingFormsOf(k.runes, k.at[c.pos], k.at[c.pos+pystr.Len(c.key)], c.name)
}

// inOpenQuote は pos より前に、閉じていないかぎかっこがあるか。
func inOpenQuote(text []rune, pos int) bool {
	return lastOfRunes(text[:pos], "「『") > lastOfRunes(text[:pos], "」』")
}

// ---- 文書ごとの句の数 ----

// wordingKey は句の (種類, 名前, 言い方)。
type wordingKey struct {
	sub, name string
	wording
}

// targetCounts は相手と条件ごとの句の数 (order は現れた順。対応付けは文書の順に見る)。
type targetCounts struct {
	order []promiseTarget
	count map[promiseTarget]int
}

func (c *targetCounts) add(t promiseTarget, n int) {
	if c.count == nil {
		c.count = map[promiseTarget]int{}
	}
	if _, ok := c.count[t]; !ok {
		c.order = append(c.order, t)
	}
	c.count[t] += n
}

func mergedTargets(a, b *targetCounts) *targetCounts {
	out := &targetCounts{}
	for _, c := range []*targetCounts{a, b} {
		if c != nil {
			for _, t := range c.order {
				out.add(t, c.count[t])
			}
		}
	}
	return out
}

// wordingTable は 1 つの取り方の言い方ごとの、相手と条件ごとの句の数。
type wordingTable map[wordingKey]*targetCounts

func (t wordingTable) add(k wordingKey, target promiseTarget) {
	if t[k] == nil {
		t[k] = &targetCounts{}
	}
	t[k].add(target, 1)
}

func (t wordingTable) total(k wordingKey) int {
	n := 0
	if t[k] != nil {
		for _, c := range t[k].count {
			n += c
		}
	}
	return n
}

// wordingSide は片方の側の句の数。upgraded は使う人を指す語に替えた言い方の表、loose は limited の取り方で句の前の語が取れなかった句の数。
type wordingSide struct {
	limited, plain, upgraded wordingTable
	loose                    map[wordingKey]int
}

type droppedKey struct {
	sub, name string
	wordings  [2]wording
}

type targetKey struct {
	table  string
	key    wordingKey
	target promiseTarget
}

// promiseWordings は文書の両側の、保証と再発防止の誓いの句。
type promiseWordings struct {
	doc     *additionDoc
	kana    map[string]kanaText
	sides   *[2]wordingSide
	grams   *[2]map[string]bool
	dropped map[droppedKey]int
	kept    map[targetKey]bool
}

func newPromiseWordings(d *additionDoc) *promiseWordings {
	return &promiseWordings{doc: d, kana: map[string]kanaText{}, dropped: map[droppedKey]int{}, kept: map[targetKey]bool{}}
}

func (p *promiseWordings) kanaOf(text string) kanaText {
	k, ok := p.kana[text]
	if !ok {
		k = kanaTextOf(text)
		p.kana[text] = k
	}
	return k
}

func (p *promiseWordings) tables() *[2]wordingSide {
	if p.sides == nil {
		p.sides = &[2]wordingSide{}
		for side := range 2 {
			s := wordingSide{wordingTable{}, wordingTable{}, wordingTable{}, map[wordingKey]int{}}
			for _, b := range p.doc.bodies[side] {
				p.eachUnit(side, b.text, func(sub, name string, f wordingForms) {
					plain := wordingKey{sub, name, f.plain}
					s.limited.add(wordingKey{sub, name, f.limited}, f.target)
					s.plain.add(plain, f.target)
					if !f.hasWord {
						s.loose[plain]++
					} else if up, ok := f.limited.upgraded(); ok {
						s.upgraded.add(wordingKey{sub, name, up}, f.target)
					}
				})
			}
			p.sides[side] = s
		}
	}
	return p.sides
}

// eachUnit は本文の句ごとに visit を呼ぶ。言い方はそろえた文の上で取るが、句はそろえる前の文で探す (そろえると字数が増え、句の語のあいだの字数の窓がずれる)。
// 原文の側は、元の文と kanaFormsPlain の文の 2 つで探して同じ位置の句を 1 つに数え、かぎかっこの中の句は数えない (引用を書き手の言い切りにした推敲を、原文と同じ句にしない)。
func (p *promiseWordings) eachUnit(side int, text string, visit func(sub, name string, f wordingForms)) {
	kana := p.kanaOf(text)
	type source struct {
		text string
		kana kanaText
	}
	sources := []source{{text, kana}}
	if side == 0 {
		if plain := applyRewrites(kanaFormsPlain, text); plain != text {
			if k := kanaTextOf(plain); slices.Equal(k.runes, kana.runes) {
				sources = []source{{plain, k}, sources[0]}
			}
		}
	}
	type unit struct {
		sub, name string
		start     int
	}
	seen := map[unit]bool{}
	for _, src := range sources {
		for _, c := range p.doc.promiseClauses(src.text) {
			if c.sub == "promise" || (side == 0 && inOpenQuote(pyunicode.Runes(src.text), c.pos)) {
				continue
			}
			if u := (unit{c.sub, c.name, src.kana.at[c.pos]}); !seen[u] {
				seen[u] = true
				visit(c.sub, c.name, src.kana.forms(c))
			}
		}
	}
}

// inOriginal は推敲後の文 text の句 c を、原文から残した句とみなすか。
func (p *promiseWordings) inOriginal(text string, c promiseClause) bool {
	return p.wordingKept(text, c) && !p.scopeAdded(text, c)
}

// wordingKept は句と同じ言い方の句が、原文の本文に推敲後と同じ数以上あるか。
func (p *promiseWordings) wordingKept(text string, c promiseClause) bool {
	f := p.kanaOf(text).forms(c)
	t := p.tables()
	limited, plain := wordingKey{c.sub, c.name, f.limited}, wordingKey{c.sub, c.name, f.plain}
	enough := func(before, after int) bool { return before > 0 && after <= before }
	if f.hasWord {
		if enough(t[0].limited.total(limited), t[1].limited.total(limited)) &&
			p.targetKept("limited", limited, f.target, t[1].limited[limited], t[0].limited[limited]) {
			return true
		}
		if up, ok := f.limited.upgraded(); ok {
			alt := wordingKey{c.sub, c.name, up}
			before := t[0].limited.total(alt)
			if before > 0 && t[1].limited.total(limited)+t[1].limited.total(alt) <= t[0].limited.total(limited)+before &&
				p.targetKept("upgraded", alt, f.target, mergedTargets(t[1].limited[alt], t[1].upgraded[alt]), mergedTargets(t[0].limited[alt], t[0].upgraded[alt])) {
				return true
			}
		}
	}
	return enough(t[0].plain.total(plain), t[1].plain.total(plain)) && (!f.hasWord || t[0].loose[plain] > 0) &&
		p.targetKept("plain", plain, f.target, t[1].plain[plain], t[0].plain[plain])
}

// targetKept は同じ言い方の原文の句 (origs) のうち、保証の相手が推敲後の句 (afters) と食い違わない句が、推敲後の同じ句の数以上あるか。
func (p *promiseWordings) targetKept(table string, key wordingKey, mine promiseTarget, afters, origs *targetCounts) bool {
	if afters == nil {
		afters = &targetCounts{}
	}
	if origs == nil {
		origs = &targetCounts{}
	}
	need := max(afters.count[mine], 1)
	if origs.count[mine] >= need {
		return true
	}
	memo := targetKey{table, key, mine}
	if kept, ok := p.kept[memo]; ok {
		return kept
	}
	_, listed := afters.count[mine]
	switch {
	case len(origs.order) > 64:
		// 相手の違う句が多い文書は、比べずに残した句にする (文書の長さの 2 乗の時間にしない)
		p.kept[memo] = true
	case !listed:
		p.kept[memo] = origs.agreeing(mine) >= need
	default:
		kept := matchTargets(afters, origs)
		for _, t := range afters.order {
			p.kept[targetKey{table, key, t}] = kept[t]
		}
	}
	return p.kept[memo]
}

func (c *targetCounts) agreeing(t promiseTarget) int {
	n := 0
	for _, o := range c.order {
		if t.agrees(o) {
			n += c.count[o]
		}
	}
	return n
}

// changedPrefixes は語の前に付くと別の相手になる接頭 (会員 → 非会員)。
const changedPrefixes = "非未元前無不脱反"

// agrees は推敲後の句の相手と条件 t が、原文の句の orig と食い違わないか。相手の語は、片方の句にないか、片方の語がもう片方の語のどれかを含むか、
// 相手の句の手がかりの文にあれば食い違わない。推敲後の句にだけ「いつでも」などがあると食い違う (条件を外して強めた保証)。
func (t promiseTarget) agrees(orig promiseTarget) bool {
	if t.always && !orig.always {
		return false
	}
	after, before := t.words(), orig.words()
	fitsAll := func(words, others []string, context string) bool {
		return !slices.ContainsFunc(words, func(w string) bool {
			return !slices.ContainsFunc(others, func(o string) bool { return partOf(w, o) || partOf(o, w) }) && !unprefixedIn(w, context)
		})
	}
	return len(after) == 0 || len(before) == 0 || fitsAll(after, before, orig.context) || fitsAll(before, after, t.context)
}

func partOf(word, other string) bool {
	if !strings.Contains(other, word) {
		return false
	}
	prefix, ok := strings.CutSuffix(other, word)
	rs := pyunicode.Runes(prefix)
	return !ok || len(rs) == 0 || !strings.ContainsRune(changedPrefixes, rs[len(rs)-1])
}

func unprefixedIn(word, context string) bool {
	w, rs := pyunicode.Runes(word), pyunicode.Runes(context)
	for at := 0; at+len(w) <= len(rs); at++ {
		if slices.Equal(rs[at:at+len(w)], w) && (at == 0 || !strings.ContainsRune(changedPrefixes, rs[at-1])) {
			return true
		}
	}
	return false
}

// matchTargets は原文の句を 1 回ずつ使って推敲後の句に対応付け、全部の句が対応した相手と条件の集まりを返す (増える道を探す二部の対応付け)。
// 相手と条件が同じ句を先に対応付け、残りを食い違わない句と 1 対 1 で対応付ける。残りの句が多いときは、食い違わない原文の句の数だけで決める。
func matchTargets(afters, origs *targetCounts) map[promiseTarget]bool {
	kept := map[promiseTarget]bool{}
	var left, right []promiseTarget
	needs, total := map[promiseTarget]int{}, 0
	for _, t := range afters.order {
		kept[t] = true
		if n := afters.count[t] - min(afters.count[t], origs.count[t]); n > 0 {
			needs[t] = n
			total += n
			left = append(left, t)
		}
	}
	room := []int{}
	for _, t := range origs.order {
		if n := origs.count[t] - min(origs.count[t], afters.count[t]); n > 0 {
			right, room = append(right, t), append(room, n)
		}
	}
	if len(afters.order) > 64 || total > 256 {
		for _, t := range afters.order {
			kept[t] = origs.agreeing(t) >= max(afters.count[t], 1)
		}
		return kept
	}
	edges := make([][]int, len(left))
	for a, t := range left {
		for k, o := range right {
			if t.agrees(o) {
				edges[a] = append(edges[a], k)
			}
		}
	}
	holder := make([][]int, len(right)) // 原文の相手と条件ごとに、対応付けた left の番号 (句ごとに 1 つ)
	var reach func(a int, seen map[int]bool) bool
	reach = func(a int, seen map[int]bool) bool {
		for _, k := range edges[a] {
			if seen[k] {
				continue
			}
			seen[k] = true
			if len(holder[k]) < room[k] {
				holder[k] = append(holder[k], a)
				return true
			}
			for slot, b := range holder[k] {
				if b != a && reach(b, seen) {
					holder[k][slot] = a
					return true
				}
			}
		}
		return false
	}
	for a, t := range left {
		for range needs[t] {
			if !reach(a, map[int]bool{}) {
				// 全部は対応しない相手の句は、対応付けた原文の句を、あとの句のために空ける
				kept[t] = false
				for k := range holder {
					holder[k] = slices.DeleteFunc(holder[k], func(b int) bool { return b == a })
				}
				break
			}
		}
	}
	return kept
}

// ---- 読点の後ろの中身 ----

// promiseTail は句が「〜よう、」(誓い) か「〜ます、」「〜ません、」(保証) で切れるとき、その「、」の後ろから文の終わりの「。」の前まで。ほかの形は空。
func promiseTail(text []rune, c promiseClause) string {
	comma, period := -1, len(text)
	for k := c.pos + pystr.Len(c.key); k < len(text); k++ {
		if text[k] == '、' && comma < 0 {
			comma = k
		}
		if text[k] == '。' {
			period = k
			break
		}
	}
	end := scopeGuaranteeEnd
	if c.sub == "prevention" {
		end = scopePreventEnd
	}
	if comma < 0 || !end.MustSearch(runeSlice(text, c.pos, comma)) {
		return ""
	}
	return runeSlice(text, comma+1, period)
}

func scopeNorm(text string) string { return scopeDigits.Replace(applyRewrites(sameWords, text)) }

// scopeGrams はその側の本文をそろえ、かなと記号を除いた並びの 2 字の組の集まり。
func (p *promiseWordings) scopeGrams(side int) map[string]bool {
	if p.grams == nil {
		p.grams = &[2]map[string]bool{}
		for i := range 2 {
			var all strings.Builder
			for _, b := range p.doc.bodies[i] {
				all.WriteString(b.text)
			}
			p.grams[i] = bigramsOf(scopeDrop.MustSub("", scopeNorm(pyunicode.FromRunes(p.kanaOf(all.String()).runes))))
		}
	}
	return p.grams[side]
}

func bigramsOf(text string) map[string]bool {
	rs := pyunicode.Runes(text)
	out := map[string]bool{}
	for k := 0; k+1 < len(rs); k++ {
		out[pyunicode.FromRunes(rs[k:k+2])] = true
	}
	return out
}

// scopeKnown は語の 2 字の組がどれも grams にあるか。語の終わりの 1 字の接尾は外して見てもよい (担当 → 担当者)。
func scopeKnown(word []rune, grams map[string]bool) bool {
	known := true
	for k := 0; k+1 < len(word); k++ {
		known = known && grams[pyunicode.FromRunes(word[k:k+2])]
	}
	return known || (len(word) >= 3 && strings.ContainsRune("者様側面用", word[len(word)-1]) && scopeKnown(word[:len(word)-1], grams))
}

// unknownScope は句の読点の後ろの中身の語のうち、grams にない語の数 (前の句を指して言い直す語は数えない)。
func (p *promiseWordings) unknownScope(text string, c promiseClause, grams map[string]bool) int {
	tail := promiseTail(pyunicode.Runes(text), c)
	if tail == "" {
		return 0
	}
	n := 0
	for _, w := range matchTexts(scopeWord, scopeNorm(pyunicode.FromRunes(p.kanaOf(tail).runes))) {
		if !scopeStop[w] && !scopeKnown(pyunicode.Runes(w), grams) {
			n++
		}
	}
	return n
}

var scopeStop = wordSet([]string{"同様", "同一", "同等", "同上", "上記", "前述", "以上", "以下"})

// scopeAdded は推敲後の句の読点の後ろに、原文の本文にない語を足したか。原文の同じ言い方の句の中身から消えた語の数より多いときだけ真
// (語を替えただけの推敲を足したとみない)。
func (p *promiseWordings) scopeAdded(text string, c promiseClause) bool {
	novel := p.unknownScope(text, c, p.scopeGrams(0))
	if novel == 0 {
		return false
	}
	f := p.kanaOf(text).forms(c)
	key := droppedKey{c.sub, c.name, [2]wording{f.limited, f.plain}}
	dropped, ok := p.dropped[key]
	if !ok {
		for _, b := range p.doc.bodies[0] {
			for _, o := range p.doc.promiseClauses(b.text) {
				if o.sub == c.sub && o.name == c.name && f.sameAs(p.kanaOf(b.text).forms(o)) {
					dropped += p.unknownScope(b.text, o, p.scopeGrams(1))
				}
			}
		}
		p.dropped[key] = dropped
	}
	return novel > dropped
}

// sameAs は推敲後の句の言い方 f が、原文の句の言い方 orig とどちらかの取り方で同じか。
func (f wordingForms) sameAs(orig wordingForms) bool {
	up, ok := f.limited.upgraded()
	return f.limited == orig.limited || f.plain == orig.plain || (ok && up == orig.limited)
}
