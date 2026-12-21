package diff

import (
	"slices"

	"ja-writing/internal/pyjson"
	"ja-writing/internal/pyre"
	"ja-writing/internal/pyunicode"
)

// 群 O の続き: 入れ子の主語の入れ替え (本家の _nested_swap_risks・_nest_roles・_nest_mentions)。
// 「部長が新人が発言することをやめさせた」→「部長が発言することを新人がやめさせた」のように、外の文の主語と、名詞化した節の主語が入れ替わったもの。

var (
	// 名詞化の語と、そのあとの助詞。1 つ目のかっこは節を並べるつなぎ (と、や、読点、及び など) で、当たった文は並べた節の文として見ない。
	// つなぎの「と」から、決まった言い方 (ことと思う、のと同じ、こととする など) と、「と」で始まる別の語 (ところ、とき) を除いてある。
	nestNominal  = pyre.NewLazy(`(?:(?<=[るたいうくすつぬむぶぐなだき])こと|(?<=[るたいうくすつぬむぶぐな])の)(?:(と(?!(?:[はも])?(?:ほぼ|ほとんど|少し|すこし|ちょっと|全く|まったく|全然|ぜんぜん|大きく)?(?:思(?!い[出切込])|存じ|考え(?!方)|し[たてまよ]|する|な(?:り|る(?!べく|ほど)|っ)|同じ|同時(?:期|刻)?(?![一-龥々ァ-ヶ])|同様|比べ|比較(?!的)|違[いうっ]|いた[しす]|致[しす]|させ|いえ(?:ば|る|ま|な|よ|ず|た|て|そ)|言[えうわっ]|いう|いった(?![んい])|並行(?![一-龥々ァ-ヶ]|する[一-龥々ァ-ヶ])|引き?換え(?![一-龥々ァ-ヶ])|入れ違[いうっ]|一緒(?![にの一-龥々ァ-ヶ])|逆(?![にの一-龥々ァ-ヶ])|似(?![一-龥々ァ-ヶ])|近(?:い(?!うち|[一-龥々ァ-ヶ])|かっ|く[てな])|[重異]な(?:り|っ|ら|る(?![一-龥々ァ-ヶ]))|変わら(?:ず|な(?:い(?![一-龥々ァ-ヶ])|く|かっ))|同[等義](?![の一-龥々ァ-ヶ])|(?:関係|関連|直結|拝察|推察|推測|推定)(?![の一-龥々ァ-ヶ]|する[一-龥々ァ-ヶ]))|は(?:[一-龥々、，,？?！!]|い[えうっわ]|わか|かぎ|どう|うらはら)|ころ|き(?:[にはがをで、，,。]|も(?![ちの])|の(?!う)|まで|から|だ))|や|(?<!もちろんのこと)(?<!勿論のこと)[、，,]|及び|および|並びに|ならびに|または|又は|もしくは)|(?<!なの)(?:を|に|が|は|も))|こと(?:を|に|が|は|も)|(?<=[るたいうくすつぬむぶぐ])よう(?:に|、)?(?!だ|で|な|す|見|思)`, 0)
	nestParticle = pyre.NewLazy(`(?:が|は|に(?!つ|よ|関|対|と|お|向|応|伴|基|な|も))`, 0)
)

type nestMention struct{ word, particle string }

// nestMentions は t の [start, end) の中の「語と助詞」(が、は、に)。語は newCaseMap と同じ取り方。
func nestMentions(t pyre.Text, start, end int) []nestMention {
	var found []nestMention
	for _, m := range mustFinditer(caseWord, t, start, end) {
		word, _ := m.Group(0)
		stop := m.End(0)
		h, err := honorific.Get().Match(t, stop, stop+3)
		if err != nil {
			panic(err)
		}
		if h != nil {
			stop = h.End(0)
		} else if rs := pyunicode.Runes(word); len(rs) > 2 && (rs[len(rs)-1] == '様' || rs[len(rs)-1] == '氏') {
			word = pyunicode.FromRunes(rs[:len(rs)-1])
		}
		p, err := nestParticle.Get().Match(t, stop, min(stop+2, end))
		if err != nil {
			panic(err)
		}
		if p != nil {
			g, _ := p.Group(0)
			found = append(found, nestMention{word, g})
		}
	}
	return found
}

// nestRoles は名詞化の語が 1 つだけの文での、語ごとの役。outer が真なら外の文の主語、偽なら名詞化した節の主語かさせる相手。
// words は役の決まった順 (候補の pairs の並び)、passive は外の文が受け身か。
type nestRoles struct {
	words   []string
	outer   map[string]bool
	passive bool
}

func (r *nestRoles) set(word string, outer bool) {
	if _, seen := r.outer[word]; !seen {
		r.words = append(r.words, word)
	}
	r.outer[word] = outer
}

func (r *nestRoles) name(word string) string {
	if r.outer[word] {
		return "outer"
	}
	return "inner"
}

func isTopicOrSubject(m nestMention) bool { return m.particle == "が" || m.particle == "は" }

// newNestRoles は文の役 (本家の _nest_roles。決められない文は nil)。名詞化の語のあとの が、は は outer。前の語は、あとに outer があれば全部 inner。
// なければ、前の が、は のうち最初の語は、そのあとに が、に の語があるときだけ outer で、ほかは inner。
func newNestRoles(text string) *nestRoles {
	t := pyre.NewText(text)
	nominals := mustFinditer(nestNominal, t, 0, pyre.NoEnd)
	if len(nominals) != 1 {
		return nil
	}
	nominal := nominals[0]
	if _, joint := nominal.Group(1); joint {
		return nil
	}
	before := nestMentions(t, 0, nominal.Start(0))
	after := slices.DeleteFunc(nestMentions(t, nominal.End(0), len(pyunicode.Runes(text))), func(m nestMention) bool { return !isTopicOrSubject(m) })
	if len(before) == 0 {
		return nil
	}
	seen := map[string]bool{}
	for _, m := range slices.Concat(before, after) {
		if seen[m.word] {
			return nil
		}
		seen[m.word] = true
	}
	roles := &nestRoles{outer: map[string]bool{}}
	for _, m := range after {
		roles.set(m.word, true)
	}
	for _, m := range before {
		roles.set(m.word, false)
	}
	if len(after) == 0 {
		if first := slices.IndexFunc(before, isTopicOrSubject); first >= 0 &&
			slices.ContainsFunc(before[first+1:], func(m nestMention) bool { return m.particle == "が" || m.particle == "に" }) {
			roles.set(before[first].word, true)
		}
	}
	roles.passive = mustSearchAt(passiveForm, t, nominal.End(0), pyre.NoEnd) != nil
	return roles
}

// pairKey は組の文を見分ける鍵 (行番号と文)。
type pairKey struct {
	oldLine, newLine int
	old, new         string
}

func pairKeyOf(old, new sentence) pairKey { return pairKey{old.line, new.line, old.text, new.text} }

// nestedSwapRisks は入れ子の主語の入れ替え (kind swap、subkind nested)。両方の文にある語で、outer から inner になった語と inner から outer になった語が
// どちらもあれば出す。片向きだけの変化 (主語を足した、させる相手にした) は出さない。skip は swapRisks が候補を出した組。
func (s *sides) nestedSwapRisks(groups []*sentenceGroup, skip map[pairKey]bool) []riskItem {
	var out []riskItem
	for _, group := range groups {
		for _, p := range group.pairs {
			old, new := group.old[p[0]], group.new[p[1]]
			if old.text == new.text || skip[pairKeyOf(old, new)] {
				continue
			}
			before, after := newNestRoles(old.text), newNestRoles(new.text)
			if before == nil || after == nil || before.passive != after.passive {
				continue
			}
			var pairs []pyjson.Value
			toInner, toOuter := false, false
			for _, w := range before.words {
				if outer, ok := after.outer[w]; !ok || outer == before.outer[w] {
					continue
				}
				if before.outer[w] {
					toInner = true
				} else {
					toOuter = true
				}
				o := pyjson.NewObject()
				o.Set("word", w)
				o.Set("old", before.name(w))
				o.Set("new", after.name(w))
				pairs = append(pairs, o)
			}
			if toInner && toOuter {
				d := pyjson.NewObject()
				d.Set("pairs", pairs)
				out = append(out, riskItem{groupIndex(group, &new, 1), len(out), newRisk("swap", "nested", old.line, new.line, old.text, new.text, true, true, d)})
			}
		}
	}
	return out
}
