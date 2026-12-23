package diff

import (
	"slices"
	"strings"

	"ja-writing/internal/pyjson"
	"ja-writing/internal/pyre"
	"ja-writing/internal/pyunicode"
)

// 意味の範囲を広げた照らし合わせ (本家の _scope_risks)。義務の強さ・どれか一つから全部・範囲の語・期限の語・条件の句・境目の言い方・消えた文。
// --fail-on に数えるのは choice と boundary だけ。

// obligationWord は義務の強さの集まりと、その語。
type obligationWord struct {
	name    string
	pattern *pyre.Lazy
}

var obligationWords = []obligationWord{
	{"任意", pyre.NewLazy(`必須で(?:は)?(?:な[いく]|ありません|ございません)|任意|(?:て|で)も[一-龥ぁ-んァ-ヴー]{0,6}?なくても(?:よい|良い|いい|結構|(?:構|かま)(?:わない|わず|いません|わ))`, 0)},
	{"不要", pyre.NewLazy(`不要|必要(?:は|が|も)?(?:な[いく]|ありません|ございません)|なくて(?:も)?(?:よい|良い|いい|結構|(?:構|かま)(?:わない|わず|いません|わ))`, 0)},
	{"決まり", pyre.NewLazy(`必要があ(?:る|ります|り)|必須(?!で(?:は)?(?:な|あり|ござ))|なければ(?:ならな|なりませ|いけな|いけませ)(?:い|ん|かった)?|なくては(?:ならな|なりませ)(?:い|ん|かった)?|ねばなら(?:ない|ず|ぬ)?|義務`, 0)},
	{"お願い", pyre.NewLazy(`お願い(?:します|いたします|致します|申し上げます)|(?:て|で)(?:ください|下さい)|(?:ご|お)[一-龥ぁ-んァ-ヴー]{1,8}(?:ください|下さい)`, 0)},
}

// obligationChanges は義務の強さの変化。上から順に見て最初に当たった 1 つを出す。
var obligationChanges = []struct {
	subkind        string
	source, target []string
}{
	{"optional_to_unneeded", []string{"任意"}, []string{"不要"}}, {"unneeded_to_optional", []string{"不要"}, []string{"任意"}},
	{"duty_to_optional", []string{"決まり"}, []string{"任意", "不要"}}, {"optional_to_duty", []string{"任意", "不要"}, []string{"決まり"}},
	{"duty_to_request", []string{"決まり"}, []string{"お願い"}},
}

var (
	// どれか一つの言い方 (名詞 + または・か + 名詞)。グループは 左の名詞・つなぐ語・右の名詞
	oneOf      = pyre.NewLazy(oneOfSource, 0)
	oneOfKeep  = pyre.NewLazy(`または|又は|もしくは|若しくは|あるいは|或いは|いずれ|どちら|どれ|両方|すべて|全て|全部|ともに|共に|から選|の中から|のうち|(?<!そ)の一方(?!的)|の片方|(?:一方|片方)を選|から(?:1|１|一|ひと)つ`, 0)
	oneOfKinds = wordSet([]string{"どれか一つ", "どれか一つ（連体）", "どれでも", "全部", "全部（連体）"})
	oneOfJoins = []string{"と", "および", "及び"}

	quantifierWords = []*pyre.Lazy{
		pyre.NewLazy(`すべて|全て|全部|全件|全面`, 0),
		pyre.NewLazy(`全員`, 0),
		pyre.NewLazy(`一切(?!れ)`, 0),
		pyre.NewLazy(`例外なく|もれなく|漏れなく`, 0),
	}

	deadlineWord = pyre.NewLazy(`までに(?!な)(?<!参考までに)(?<!これまでに)(?<!今までに)(?<!いままでに)|(?<=[日週月年間分秒])以内|より前に|(?<!有効)(?<!賞味)(?<!消費)(?<!使用)期限|必着`, 0)
	deadlineKept = pyre.NewLazy(`まで|以内|期限|期日|締め?切|〆切|より前|以前|必着`, 0)

	conditionClause = pyre.NewLazy(`([^、。！？!?\n]{1,25}?)(?:場合(?:に)?は|場合、|場合に限|ときは|時は|際は|際には|ならば?、|たら、|れば、|(?<=[たる])方は|(?<=の)日は|(?<=[るいた])限り、?)`, 0)
	conditionWord   = pyre.NewLazy(`[一-龥々〆ヵヶ]+|[ァ-ヴー]{2,}|[A-Za-zＡ-Ｚａ-ｚ][A-Za-zＡ-Ｚａ-ｚ0-9０-９_]*|[0-9０-９]+`, 0)
	conditionSkip   = wordSet([]string{"これ", "それ", "上記", "今回", "以下", "前回", "場合", "方", "日", "時", "次", "際"})
	longKanjiWord   = pyre.NewLazy(`[一-龥々〆ヵヶ]{3,}`, 0)

	droppedHeading = pyre.NewLazy(`[ \t]{0,3}#`, 0)
	droppedEnd     = pyre.NewLazy(`[。．！？!?][」』）)]*$`, 0)
	droppedPreview = pyre.NewLazy(`以下|次の|下記|について[^。]*?(?:説明|解説|紹介|まとめ)|提案します|とおり|通り|を順に|^(?:(?:本|この)(?:記事|稿|文書|書|章|節|ページ|資料|ガイド|ドキュメント|セクション|手引き|マニュアル|レポート|報告書|エントリー?|ノート|投稿)|ここ)では`, 0)
	droppedWord    = pyre.NewLazy(`[一-龥々〆ヵヶ]{2,}|[ァ-ヴ][ァ-ヴー]{2,}|[A-Za-z][A-Za-z0-9_]{2,}`, 0)

	// どちらかの文がこの形 (未満にならないよう、以上でないと) の組は、打ち消しが境目の語に掛かって向きを字の並びで決められないので、境目の候補にしない
	boundaryNegatedWord = pyre.NewLazy(`(?:以上|以下|未満)(?:(?:に|と)(?:は|も)?(?:[一-龥](?=[ぁ-ん])|[一-龥]{2}(?=[さしせす]))?|で(?:は|も)?)[ぁ-ん]{0,8}?(?:な(?:い|く|かっ|けれ|さそ)|ませ|ず(?![つっ]))`, 0)
	boundaryStrict      = pyre.NewLazy(`(?<!期待を)(?<!想像を)(?<!予想を)(?<!予測を)(?<!期待)(?<!想像)(?<!予想)(?<!予測)(?:超え(?!な|ず|ませ|られ(?:な|ませ|ず)|ては(?:いけ|なら)|ること(?:は|が|の|も)?(?:まず|決して|絶対に|一切)?(?:でき(?:な|ませ|ず|かね)|あり(?:ませ|え(?:な|ませ)|得(?:な|ませ))|な(?:い(?!わけ(?:では|じゃ))|[くかけさ])|ございませ|許され(?:な|ませ|ず)))|超す|超過(?!しな|せず|しませ|しては(?:いけ|なら)|すること(?:は|が|の|も)?(?:まず|決して|絶対に|一切)?(?:でき(?:な|ませ|ず|かね)|あり(?:ませ|え(?:な|ませ)|得(?:な|ませ))|な(?:い(?!わけ(?:では|じゃ))|[くかけさ])|ございませ|許され(?:な|ませ|ず)))|上回(?!らな|らず|りませ|れな|っては(?:いけ|なら)|ること(?:は|が|の|も)?(?:まず|決して|絶対に|一切)?(?:でき(?:な|ませ|ず|かね)|あり(?:ませ|え(?:な|ませ)|得(?:な|ませ))|な(?:い(?!わけ(?:では|じゃ))|[くかけさ])|ございませ|許され(?:な|ませ|ず)))|下回(?!らな|らず|りませ|れな|っては(?:いけ|なら)|ること(?:は|が|の|も)?(?:まず|決して|絶対に|一切)?(?:でき(?:な|ませ|ず|かね)|あり(?:ませ|え(?:な|ませ)|得(?:な|ませ))|な(?:い(?!わけ(?:では|じゃ))|[くかけさ])|ございませ|許され(?:な|ませ|ず))))|未満|満たな|満たず`, 0)
	boundaryInclusive   = pyre.NewLazy(`(?<=[^はがをにでもと。、「（\s])(?<!期待)(?<!想像)(?<!予想)(?<!予測)以[上下]|(?<![配伝通調発上速熟練送示栄先])達[しす]|到達|(?<!期待を)(?<!想像を)(?<!予想を)(?<!予測を)(?:超え(?:ない|なかった|ず|ません|られ(?:な|ませ|ず)|ては(?:いけ|なら)|ること(?:は|が|の|も)?(?:まず|決して|絶対に|一切)?(?:でき(?:な|ませ|ず|かね)|あり(?:ませ|え(?:な|ませ)|得(?:な|ませ))|な(?:い(?!わけ(?:では|じゃ))|[くかけさ])|ございませ|許され(?:な|ませ|ず)))|超過(?:しない|せず|しません|しては(?:いけ|なら)|すること(?:は|が|の|も)?(?:まず|決して|絶対に|一切)?(?:でき(?:な|ませ|ず|かね)|あり(?:ませ|え(?:な|ませ)|得(?:な|ませ))|な(?:い(?!わけ(?:では|じゃ))|[くかけさ])|ございませ|許され(?:な|ませ|ず)))|[上下]回(?:らない|らなかった|らず|りません|れな|っては(?:いけ|なら)|ること(?:は|が|の|も)?(?:まず|決して|絶対に|一切)?(?:でき(?:な|ませ|ず|かね)|あり(?:ませ|え(?:な|ませ)|得(?:な|ませ))|な(?:い(?!わけ(?:では|じゃ))|[くかけさ])|ございませ|許され(?:な|ませ|ず))))`, 0)
)

// droppedLimit は消えた文の候補を出さなくなる件数 (書き直しが大きい文書は全文差分で読む)。
const droppedLimit = 3

const oneOfSource = `([一-龥々ァ-ヴーA-Za-zＡ-Ｚａ-ｚ0-9０-９]{1,15})、?(または|又は|もしくは|若しくは|あるいは|或いは|か(?<![何誰数幾]か)(?<![何数幾][一-龥]か)(?<![0-9０-９一二三四五六七八九十百千]か)(?!所|箇所|ヵ所|月|国|条|年|日|否|確|判|検|調|評|決|点|把|見極|吟味|試|迷|問|尋|分か|明|心配|不安|気))、?([一-龥々ァ-ヴーA-Za-zＡ-Ｚａ-ｚ0-9０-９]{1,15})`

func fromTo(from, to string) *pyjson.Object {
	d := pyjson.NewObject()
	d.Set("from", from)
	d.Set("to", to)
	return d
}

func firstMatch(l *pyre.Lazy, text string) *pyre.Match {
	return mustSearchAt(l, pyre.NewText(text), 0, pyre.NoEnd)
}

// obligationHits は集まりごとの、text でいちばん前に当たった語。任意の言い方 (してもしなくてもよい) の中の不要の言い方は数えない。
func obligationHits(text string) map[string]*pyre.Match {
	t := pyre.NewText(text)
	found := map[string]*pyre.Match{}
	var optional []*pyre.Match
	for _, w := range obligationWords {
		matches := mustFinditer(w.pattern, t, 0, pyre.NoEnd)
		switch w.name {
		case "任意":
			optional = matches
		case "不要":
			matches = slices.DeleteFunc(matches, func(m *pyre.Match) bool {
				return slices.ContainsFunc(optional, func(o *pyre.Match) bool { return o.Start(0) <= m.Start(0) && m.Start(0) < o.End(0) })
			})
		}
		if len(matches) > 0 {
			found[w.name] = matches[0]
		}
	}
	return found
}

func earliestHit(hits map[string]*pyre.Match, names []string) (string, bool) {
	var first *pyre.Match
	for _, n := range names {
		if m := hits[n]; m != nil && (first == nil || m.Start(0) < first.Start(0)) {
			first = m
		}
	}
	if first == nil {
		return "", false
	}
	return group0(first), true
}

func obligationRisk(old, new sentence) *pyjson.Object {
	oldHits, newHits := obligationHits(old.text), obligationHits(new.text)
	for _, c := range obligationChanges {
		before, hasBefore := earliestHit(oldHits, c.source)
		after, hasAfter := earliestHit(newHits, c.target)
		_, kept := earliestHit(newHits, c.source)
		if !hasBefore || !hasAfter || kept || (c.subkind == "duty_to_request" && oldHits["お願い"] != nil) {
			continue
		}
		return newRisk("obligation", c.subkind, old.line, new.line, old.text, new.text, true, true, fromTo(before, after))
	}
	return nil
}

// choiceJoinedRisk は元の文のどれか一つの言い方 (電話かメール) を、後の文で「と」「および」でつないだ書き換え (kind choice、subkind one_to_all)。
// 後の文にどれか一つか全部を表す言い方があれば出さない (全部の言い方がある組は logicRisks が出す)。
func choiceJoinedRisk(old, new sentence) *pyjson.Object {
	if !containsAny(new.text, oneOfJoins) {
		return nil
	}
	t := pyre.NewText(old.text)
	word, joined := "", ""
	for _, m := range mustFinditer(oneOf, t, 0, pyre.NoEnd) {
		w, _ := m.Group(2)
		at := m.Start(2)
		if w == "か" && mustSearchAt(questionKaLeft, t, max(0, at-16), at) != nil && matchAt(questionKaRight, t, at+1) {
			continue
		}
		l, _ := m.Group(1)
		r, _ := m.Group(3)
		left, right := pyunicode.Runes(l), pyunicode.Runes(r)
		head, tail := runeSlice(left, max(0, len(left)-2), len(left)), runeSlice(right, 0, 2)
		if i := slices.IndexFunc(oneOfJoins, func(j string) bool { return strings.Contains(new.text, head+j+tail) }); i >= 0 {
			word, joined = w, oneOfJoins[i]
			break
		}
	}
	if joined == "" || oneOfKeep.MustSearch(new.text) || oneOf.MustSearch(new.text) ||
		slices.ContainsFunc(logicPositions(new.text), func(m typeMark) bool { return oneOfKinds[m.kind] }) {
		return nil
	}
	d := fromTo("どれか一つ", "全部")
	d.Set("old_hits", pyjson.Strings([]string{word}))
	d.Set("new_hits", pyjson.Strings([]string{joined}))
	return newRisk("choice", "one_to_all", old.line, new.line, old.text, new.text, true, true, d)
}

// scopeDocs は 2 つの文書の全文と、その中の語の数 (組の文の語が文書全体でも減ったかを見る。初めて要るときに数えて覚える)。
type scopeDocs struct {
	texts [2]haystack
	count func(scopeKey) int
}

type scopeKey struct {
	side    int
	pattern *pyre.Lazy
}

func newScopeDocs(s *sides) *scopeDocs {
	d := &scopeDocs{texts: [2]haystack{newHaystack(pyunicode.FromRunes(s.texts[0])), newHaystack(pyunicode.FromRunes(s.texts[1]))}}
	d.count = memoize(func(k scopeKey) int { return countMatches(k.pattern, d.texts[k.side].text) })
	return d
}

// fewer は patterns の語を合わせた数が、推敲後の文書で元の文書より少ないか。
func (d *scopeDocs) fewer(patterns ...*pyre.Lazy) bool {
	left := 0
	for _, p := range patterns {
		left += d.count(scopeKey{0, p}) - d.count(scopeKey{1, p})
	}
	return left > 0
}

func matchTexts(l *pyre.Lazy, text string) []string {
	var out []string
	for _, m := range mustFinditer(l, pyre.NewText(text), 0, pyre.NoEnd) {
		out = append(out, group0(m))
	}
	return out
}

// quantifierRisk は範囲の語が消えた書き換え。4 つの集まりを合わせた語の数が減っていない組 (漏れなく → すべて) と、
// 「も」を 2 つ以上足して範囲を言い直した組は出さない。
func (d *scopeDocs) quantifierRisk(old, new sentence) *pyjson.Object {
	if strings.Count(new.text, "も")-strings.Count(old.text, "も") >= 2 {
		return nil
	}
	hits, after := make([][]string, len(quantifierWords)), make([]int, len(quantifierWords))
	left := 0
	for i, p := range quantifierWords {
		hits[i], after[i] = matchTexts(p, old.text), countMatches(p, new.text)
		left += len(hits[i]) - after[i]
	}
	if left <= 0 || !d.fewer(quantifierWords...) {
		return nil
	}
	var words []string
	for i, p := range quantifierWords {
		if len(hits[i]) > after[i] && d.fewer(p) {
			words = append(words, hits[i]...)
		}
	}
	if len(words) == 0 {
		return nil
	}
	return newRisk("quantifier", nil, old.line, new.line, old.text, new.text, true, true, wordsDetail(unique(words)))
}

// deadlineRisk は期限の語 (までに、以内) が消えた書き換え。直前の 2 字ごと推敲後の文書に残っている語は、期限が残っているので数えない。
func (d *scopeDocs) deadlineRisk(old, new sentence) *pyjson.Object {
	if deadlineKept.MustSearch(new.text) {
		return nil
	}
	rs := pyunicode.Runes(old.text)
	var words []string
	for _, m := range mustFinditer(deadlineWord, pyre.NewText(old.text), 0, pyre.NoEnd) {
		word := group0(m)
		if d.texts[1].contains(runeSlice(rs, max(0, m.Start(0)-2), m.End(0))) || (word == "より前に" && strings.Contains(new.text, "前")) {
			continue
		}
		words = append(words, word)
	}
	if len(words) == 0 || !d.fewer(deadlineWord) {
		return nil
	}
	return newRisk("deadline", nil, old.line, new.line, old.text, new.text, true, true, wordsDetail(unique(words)))
}

// wordRemains は word が doc に残っているか。3 字以上の漢字の語は、2 字ずつに切ったどれかが残っていればよい (上限回数 → 回数が上限に)。
func wordRemains(word string, doc haystack) bool {
	if doc.contains(word) {
		return true
	}
	if !longKanjiWord.MustFullMatch(word) {
		return false
	}
	rs := pyunicode.Runes(word)
	for i := range len(rs) - 1 {
		if doc.contains(runeSlice(rs, i, i+2)) {
			return true
		}
	}
	return false
}

// conditionRisk は条件の句が消えた書き換え。後の文の条件の句の数が元の文より少ないときだけ、句の中の語が推敲後の文書のどこにもない句を 1 つ出す。
func (d *scopeDocs) conditionRisk(old, new sentence) *pyjson.Object {
	clauses := mustFinditer(conditionClause, pyre.NewText(old.text), 0, pyre.NoEnd)
	if len(clauses) == 0 || countMatches(conditionClause, new.text) >= len(clauses) {
		return nil
	}
	for _, m := range clauses {
		body, _ := m.Group(1)
		words := slices.DeleteFunc(matchTexts(conditionWord, body), func(w string) bool { return conditionSkip[w] })
		if len(words) > 0 && !slices.ContainsFunc(words, func(w string) bool { return wordRemains(w, d.texts[1]) }) {
			detail := pyjson.NewObject()
			detail.Set("clause", group0(m))
			return newRisk("condition", nil, old.line, new.line, old.text, new.text, true, true, detail)
		}
	}
	return nil
}

// boundaryStem は境目の語の動詞のもと (超え・超す・超過 → 超)。ほかの語はそのまま。
func boundaryStem(word string) string {
	for _, stem := range []string{"超", "上回", "下回"} {
		if strings.HasPrefix(word, stem) {
			return stem
		}
	}
	return word
}

// boundaryRisk は境目の言い方の変化 (超える・未満 ↔ 以上・以下・達する)。同じ動詞の形を変えただけの組は、同じ境目を言い直したので出さない。
func boundaryRisk(old, new sentence) *pyjson.Object {
	if boundaryNegatedWord.MustSearch(old.text) || boundaryNegatedWord.MustSearch(new.text) {
		return nil
	}
	oldStrict, oldInclusive := firstMatch(boundaryStrict, old.text), firstMatch(boundaryInclusive, old.text)
	newStrict, newInclusive := firstMatch(boundaryStrict, new.text), firstMatch(boundaryInclusive, new.text)
	subkind := ""
	var from, to string
	switch {
	case oldStrict != nil && oldInclusive == nil && newInclusive != nil && newStrict == nil:
		subkind, from, to = "strict_to_inclusive", group0(oldStrict), group0(newInclusive)
	case oldInclusive != nil && oldStrict == nil && newStrict != nil && newInclusive == nil:
		subkind, from, to = "inclusive_to_strict", group0(oldInclusive), group0(newStrict)
	}
	if subkind == "" || boundaryStem(from) == boundaryStem(to) {
		return nil
	}
	return newRisk("boundary", subkind, old.line, new.line, old.text, new.text, true, true, fromTo(from, to))
}

// droppedWords は組にならなかった元の文が段落から丸ごと消えた文なら、推敲後の文書にない内容の語 (そうでなければ空)。
func (s *sides) droppedWords(sn sentence, newDoc haystack) []string {
	head := runeSlice(pyunicode.Runes(sn.text), 0, 15)
	if newDoc.contains(sn.text) || matchAt(droppedHeading, pyre.NewText(s.lines[0][sn.line-1]), 0) || strings.ContainsAny(head, "：:") ||
		strings.HasPrefix(sn.text, "■") || strings.HasPrefix(sn.text, "【") || !droppedEnd.MustSearch(sn.text) || droppedPreview.MustSearch(sn.text) {
		return nil
	}
	words := unique(matchTexts(droppedWord, sn.text))
	total := len(words)
	missing := slices.DeleteFunc(words, func(w string) bool { return wordRemains(w, newDoc) })
	if len(missing) >= 2 && len(missing)*2 >= total {
		return missing
	}
	return nil
}

// droppedSentenceRisks は段落から丸ごと消えた文。変わった塊で文の数が減ったときだけ、組にならなかった元の文を見る。
func (s *sides) droppedSentenceRisks(groups []*sentenceGroup, newDoc haystack) []*pyjson.Object {
	var out []*pyjson.Object
	var kept map[string]bool // 推敲後の文 (初めて要るときに作る)。動いただけの文を、1 つずつ全文から探さない
	for _, group := range groups {
		if len(group.old) <= len(group.new) {
			continue
		}
		paired := intSet(group.pairs, false)
		for i, sn := range group.old {
			if paired[i] {
				continue
			}
			if kept == nil {
				kept = map[string]bool{}
				for _, after := range s.lineSentences(1, 0, len(s.lines[1])) {
					kept[after.text] = true
				}
			}
			if kept[sn.text] {
				continue
			}
			if words := s.droppedWords(sn, newDoc); len(words) > 0 {
				out = append(out, newRisk("dropped_sentence", nil, sn.line, 0, sn.text, "", true, false, wordsDetail(words)))
				if len(out) >= droppedLimit {
					return nil
				}
			}
		}
	}
	return out
}

// scopeRisks は上の候補を作り、行の順、同じ行では kind の順に並べる。choices が偽なら (type_changes を渡さないとき)、「と」でつないだ書き換えの候補を作らない。
func (s *sides) scopeRisks(groups []*sentenceGroup, choices bool) []*pyjson.Object {
	docs := newScopeDocs(s)
	var out []*pyjson.Object
	for _, group := range groups {
		for _, p := range group.pairs {
			old, new := group.old[p[0]], group.new[p[1]]
			if old.text == new.text {
				continue
			}
			if choices {
				out = append(out, choiceJoinedRisk(old, new))
			}
			out = append(out, obligationRisk(old, new), docs.quantifierRisk(old, new), docs.deadlineRisk(old, new), docs.conditionRisk(old, new), boundaryRisk(old, new))
		}
	}
	out = slices.DeleteFunc(out, func(r *pyjson.Object) bool { return r == nil })
	out = append(out, s.droppedSentenceRisks(groups, docs.texts[1])...)
	slices.SortStableFunc(out, func(a, b *pyjson.Object) int { return riskOrder[riskKind(a)] - riskOrder[riskKind(b)] })
	sortByLines(out)
	return out
}

// withoutCoveredDrops は消えた文の候補のうち、同じ元の行にほかの kind の候補があるものを外す (同じ変化を 2 回数えない)。
func withoutCoveredDrops(risks []*pyjson.Object) []*pyjson.Object {
	covered := map[pyjson.Value]bool{}
	for _, r := range risks {
		if line, _ := r.Get("old_line"); riskKind(r) != "dropped_sentence" && line != nil {
			covered[line] = true
		}
	}
	return slices.DeleteFunc(risks, func(r *pyjson.Object) bool {
		line, _ := r.Get("old_line")
		return riskKind(r) == "dropped_sentence" && covered[line]
	})
}
