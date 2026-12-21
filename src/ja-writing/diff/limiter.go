package diff

import (
	"strings"

	"ja-writing/internal/pyjson"
	"ja-writing/internal/pyre"
	"ja-writing/internal/pyunicode"
)

// 範囲を絞る語 (だけ、のみ、しか〜ない、に限る) が消えた書き換え (本家の _limiter_risks。kind limiter。--fail-on に数える)。

var (
	// 範囲を絞らない使い方 (できるだけ、だけでなく、いただけます、のみならず、しかし、に限らず など) は数えない
	limiterWord = pyre.NewLazy(`だけ(?<!できるだけ)(?<!出来るだけ)(?<!どれだけ)(?<!あれだけ)(?<!好きなだけ)(?!(?:(?<=必要なだけ)|(?<=欲しいだけ)|(?<=ほしいだけ))(?:(?![でだな。])|(?=で(?:足り|十分|構わ|かまわ|よい|いい|良い|結構|大丈夫|OK)))|で(?:は)?な|では(?:あり|ござ)|じゃな|ど|れど|あって|(?<=それだけ)に|(?:(?<=[^な]ただけ)|(?<=[^んと]なだけ)|(?<=いだけ))に[、，,]|(?:(?<=[うくすつぬむるぐぶいだ]だけ)|(?<=[^な]ただけ))で(?!は|す|し[たょ]|あ)|(?<=いただけ)(?:ま|る|れ|な(?!ら)|ず|た|て|そう)|で(?:は)?(?=[^、。！？!?\n]{0,30}?(?:ない|なく|なかっ|ません|(?<!ま)ず(?:[、。に]|$))))|のみ(?!ならず)|しか(?![しもたけくるっろれらな]|あり|ござ|(?<=たしか)[にめな])(?=[^、。！？!?\n]{1,30}?(?:ない|なか|ません|ず))|に限(?:る(?!(?:もの|わけ)(?:では|じゃ)(?:な|あり))|り(?!ませ|な[くい]|[がはも]|ある)|られ(?!ませ|な[いく]|ず|て(?:は)?(?:い(?:な|ませ)|お(?:らず|りませ)|い(?:る|た)(?:もの|わけ)(?:では|じゃ)(?:な|あり))|る(?:もの|わけ)(?:では|じゃ)(?:な|あり))|って(?!(?:は)?(?:い(?:な|ませ)|お(?:らず|りませ)|い(?:る|た)(?:もの|わけ)(?:では|じゃ)(?:な|あり)))|定(?!され(?:ませ|な(?!ければ(?:な[らり]|いけ|だめ|ダメ|駄目)|くては|くちゃ|いと(?:いけ|な[らり]|だめ|ダメ|駄目))|ず|て(?:は)?(?:い(?:な|ませ)|お(?:らず|りませ)|い(?:る|た)(?:もの|わけ)(?:では|じゃ)(?:な|あり))|る(?:もの|わけ)(?:では|じゃ)(?:な|あり))|し(?:ませ|な(?!ければ(?:な[らり]|いけ|だめ|ダメ|駄目)|くては|くちゃ|いと(?:いけ|な[らり]|だめ|ダメ|駄目))|て(?:は)?(?:い(?:な|ませ)|お(?:らず|りませ)|い(?:る|た)(?:もの|わけ)(?:では|じゃ)(?:な|あり)))|する(?:もの|わけ)(?:では|じゃ)(?:な|あり)|せず))`, 0)
	// 推敲後の文でだけ、範囲を絞る言い方として数える語 (ところまで、にとどめ、に絞り、〜限定)
	limiterKept = pyre.NewLazy(`ところまで|までにとどめ|にとどめ|に留め|に絞[っりる]|(?<!に)(?<!期間)(?<!数量)限定(?!せず|しませ|され(?:ず|ませ)|的|\u7248|品|(?:し|され)な(?!けれ|くては|くちゃ|いと(?!決め|いう|言))|(?:し|され)て(?:は)?(?:い(?:な|ませ)|お(?:らず|りませ)|い(?:る|た)(?:もの|わけ)(?:では|じゃ)(?:な|あり))|(?:する|される)(?:もの|わけ)(?:では|じゃ))|に限定(?:し|され)な(?=けれ|いと(?!決め|いう|言)|くては|くちゃ)|(?:必要な|欲しい|ほしい)だけ`, 0)
)

func countMatches(l *pyre.Lazy, text string) int {
	return len(mustFinditer(l, pyre.NewText(text), 0, pyre.NoEnd))
}

func limiterCount(text string) int {
	return countMatches(limiterWord, text) + countMatches(limiterKept, text)
}

// limiterRisks は変わった塊で限定の語が減り、組の文で、直前の 2 字ごと推敲後の文書に残っていない限定の語が、後の文の限定の言い方の数より多いときに出す
// (同じ塊の別の文へ移した書き換えは、塊の数で外れる)。
func (s *sides) limiterRisks(groups []*sentenceGroup) []*pyjson.Object {
	var out []*pyjson.Object
	newDoc := pyunicode.FromRunes(s.texts[1])
	for _, group := range groups {
		if len(group.pairs) == 0 {
			continue
		}
		left := 0
		for _, sn := range group.old {
			left += countMatches(limiterWord, sn.text)
		}
		if left == 0 {
			continue
		}
		for _, sn := range group.new {
			left -= limiterCount(sn.text)
		}
		if left <= 0 {
			continue
		}
		for _, p := range group.pairs {
			old, new := group.old[p[0]], group.new[p[1]]
			if old.text == new.text {
				continue
			}
			rs := pyunicode.Runes(old.text)
			var missing []string
			for _, m := range mustFinditer(limiterWord, pyre.NewText(old.text), 0, pyre.NoEnd) {
				if !strings.Contains(newDoc, runeSlice(rs, max(0, m.Start(0)-2), m.Start(0)+2)) {
					missing = append(missing, group0(m))
				}
			}
			if len(missing) > limiterCount(new.text) {
				out = append(out, newRisk("limiter", nil, old.line, new.line, old.text, new.text, true, true, wordsDetail(unique(missing))))
			}
		}
	}
	return out
}

func wordsDetail(words []string) pyjson.Value {
	d := pyjson.NewObject()
	d.Set("words", pyjson.Strings(words))
	return d
}
