package diff

import (
	"slices"
	"strings"

	"ja-writing/internal/pyre"
	"ja-writing/internal/pyunicode"
)

// 午前・午後のあとの時刻 (本家の _meridiem_* と _cancel_zero_minutes)。「午後」のすぐあとの 0〜11 時を 24 時制にした値 (午後3時 → 15時) でもう一度比べ、
// 数値の候補が減るときだけ減らす (値は書き換えず、候補には書いてあるとおりの形を出す)。範囲・並びの後ろの時刻は、前の時刻以上で 11 時までのときだけ「午後」を引き継ぐ。
// 「午前」の時刻・午後12時・「午後は3時から」のように間に語のある時刻はそろえない。片側だけをそろえて候補を作らないよう、比べ直しで元になかった違いが出るときは何も打ち消さない。

var (
	meridiemBeforeWord = pyre.NewLazy(`(午前|午後)[ \t\u3000]?$`, 0)
	meridiemRange      = pyre.NewLazy(`[ \t\u3000]*(?:[~\u301c\uff5e]|から|[-\u2010-\u2013\u2212\uff0d])[ \t\u3000]*`, 0)
	meridiemList       = pyre.NewLazy(`[ \t\u3000]*(?:[、，,]|と)[ \t\u3000]*`, 0)
)

const (
	forenoon      = "午前"
	afternoon     = "午後"
	meridiemReach = 3 // 時刻の前を見る字数 (「午後」と空白 1 つ)
)

func hasMeridiem(text string) bool {
	return strings.Contains(text, forenoon) || strings.Contains(text, afternoon)
}

func otherMeridiem(word string) string {
	if word == afternoon {
		return forenoon
	}
	return afternoon
}

// meridiemBefore は start から始まる数のすぐ前 (floor より前は見ない) の「午前」か「午後」と、その位置。なければ語は空。
func meridiemBefore(t pyre.Text, start, floor int) (string, int) {
	m := mustSearchAt(meridiemBeforeWord, t, max(floor, start-meridiemReach), start)
	if m == nil {
		return "", start
	}
	word, _ := m.Group(1)
	return word, m.Start(1)
}

// clockHour は 2 桁までの数の値。
func clockHour(value string) (int, bool) {
	if value == "" || len(value) > 2 {
		return 0, false
	}
	hour := 0
	for _, r := range value {
		if r < '0' || r > '9' {
			return 0, false
		}
		hour = hour*10 + int(r-'0')
	}
	return hour, true
}

func hourValue(hour int) string { return string([]rune{rune('0' + hour/10), rune('0' + hour%10)}) }

// hourLike は時刻の時を表す数か (3時、3:30 の 3、3〜5時 の 3)。
func (n number) hourLike() bool {
	if n.unit == "時" {
		return true
	}
	if n.unit != "" || n.notation == nil || n.notation.frame == nil {
		return false
	}
	joins, units, at := n.notation.frame.joins, n.notation.frame.units, n.notation.frame.at
	if at >= len(joins) {
		return false
	}
	return (joins[at] == "colon" && (at == 0 || joins[at-1] != "colon")) || ((joins[at] == "range" || joins[at] == "dash") && units[at+1] == "時")
}

// clusterChunks は文の数値の並びを、範囲・日付・時刻のまとまりごとの (始まり, 終わり) に分ける。まとまりの印と並びが合わなければ ok が偽。
func clusterChunks(numbers []number) (chunks [][2]int, ok bool) {
	for index := 0; index < len(numbers); {
		cluster := numbers[index].cluster
		end := index + max(1, len(cluster))
		if end > len(numbers) {
			return nil, false
		}
		for k := index; k < end; k++ {
			if !slices.Equal(numbers[k].cluster, cluster) || (cluster != nil && numbers[k].key() != cluster[k-index]) {
				return nil, false
			}
		}
		chunks = append(chunks, [2]int{index, end})
		index = end
	}
	return chunks, true
}

func (n number) halfAfter(text []rune) bool {
	return n.unit == "時" && n.end < len(text) && text[n.end] == '半'
}

// addedHalf は読んだ「半」の 30 分の数の、元の番号。
const addedHalf = -1

// clockNumbers は文の数値を 24 時制にそろえた並びと、並びの数ごとの元の番号。
type clockNumbers struct {
	numbers []number
	origin  []int
}

func unchangedClock(numbers []number) clockNumbers {
	origin := make([]int, len(numbers))
	for i := range origin {
		origin[i] = i
	}
	return clockNumbers{numbers, origin}
}

// afternoonValues は「午後」の付いた (範囲・並びで引き継いだ) 時の値を 24 時制にした、数ごとの値。
func (s *sides) afternoonValues(side int, sn sentence, numbers []number) []string {
	text, t := s.texts[side], s.docText(side)
	values := make([]string, len(numbers))
	for i, n := range numbers {
		values[i] = n.value
	}
	head, last := -1, -1 // 「午後」を引き継げる前の時刻の時 (12 時制) と、その数の番号
	for index, n := range numbers {
		if !n.hourLike() {
			continue
		}
		hour, valid := clockHour(n.value)
		if word, _ := meridiemBefore(t, n.start, sn.start); word != "" {
			head = -1
			if word == afternoon && valid && hour <= 11 {
				head = hour
				values[index] = hourValue(head + 12)
			}
			last = index
			continue
		}
		inherit := false
		if head >= 0 && valid && head <= hour && hour <= 11 && last >= 0 && sameClock(numbers, last, index) {
			begin := numbers[index-1].end
			if numbers[index-1].halfAfter(text) {
				begin++
			}
			inherit = fullMatchAt(meridiemRange, t, begin, n.start) || fullMatchAt(meridiemList, t, begin, n.start)
		}
		head = -1
		if inherit {
			values[index] = hourValue(hour + 12)
			head = hour
		}
		last = index
	}
	return values
}

// sameClock は last と index の間の数が、last の時刻の分だけか。
func sameClock(numbers []number, last, index int) bool {
	for _, n := range numbers[last+1 : index] {
		if n.unit != "分" && (n.unit != "" || n.cluster == nil || !slices.Equal(n.cluster, numbers[last].cluster)) {
			return false
		}
	}
	return true
}

func fullMatchAt(l *pyre.Lazy, t pyre.Text, pos, end int) bool {
	m, err := l.Get().FullMatch(t, pos, end)
	if err != nil {
		panic(err)
	}
	return m != nil
}

// clockOf は文の数値のうち、午後の 0〜11 時を 24 時制にし、half が真なら「時」の数のすぐあとの「半」を 30 分の数として足した並び。変えた数も足した数もなければ ok が偽。
// まとまりの印 (cluster と notation の値の並び) も変えた値にそろえる。
func (s *sides) clockOf(side int, sn sentence, numbers []number, half bool) (clockNumbers, bool) {
	pm := strings.Contains(sn.text, afternoon)
	halves := half && strings.Contains(sn.text, "半")
	if !pm && !halves {
		return clockNumbers{}, false
	}
	chunks, ok := clusterChunks(numbers)
	if !ok {
		return clockNumbers{}, false
	}
	values := make([]string, len(numbers))
	if pm {
		values = s.afternoonValues(side, sn, numbers)
	} else {
		for i, n := range numbers {
			values[i] = n.value
		}
	}
	any := false
	var out clockNumbers
	for _, chunk := range chunks {
		part, partValues := numbers[chunk[0]:chunk[1]], values[chunk[0]:chunk[1]]
		changed, allUnits := false, true
		for i, n := range part {
			changed = changed || partValues[i] != n.value
			allUnits = allUnits && n.unit != ""
		}
		tail := halves && allUnits && part[len(part)-1].halfAfter(s.texts[side])
		any = any || changed || tail
		var keys []numKey
		var group []string
		if len(part) > 1 {
			for i, n := range part {
				keys = append(keys, numKey{partValues[i], n.unit})
				if n.unit == "" {
					group = append(group, partValues[i])
				}
			}
			if tail {
				keys = append(keys, numKey{"30", "分"})
				changed = true
			}
		}
		for i, n := range part {
			if changed {
				if n.notation != nil && len(n.notation.group) > 0 {
					n.notation = &notation{group, n.notation.follow, n.notation.frame}
				}
				n.value, n.cluster = partValues[i], keys
			}
			if tail && i == len(part)-1 {
				if n.cluster = keys; keys == nil {
					n.cluster = []numKey{{n.value, "時"}, {"30", "分"}}
				}
				out.numbers = append(out.numbers, n, number{start: n.end, end: n.end + 1, value: "30", unit: "分", cluster: n.cluster})
				out.origin = append(out.origin, chunk[0]+i, addedHalf)
				continue
			}
			out.numbers, out.origin = append(out.numbers, n), append(out.origin, chunk[0]+i)
		}
	}
	return out, any
}

// clockOr は clockOf。変えるものがなければ numbers のまま。
func (s *sides) clockOr(side int, sn sentence, numbers []number, half bool) clockNumbers {
	if c, ok := s.clockOf(side, sn, numbers, half); ok {
		return c
	}
	return unchangedClock(numbers)
}

// writtenBack は 24 時制にそろえた値の counter を、書いてあるとおりの値に戻す。読んだ「半」の 30 分が残れば ok が偽。
func (c clockNumbers) writtenBack(left counter, numbers []number) (counter, bool) {
	back := left.clone()
	for i, n := range c.numbers {
		if c.origin[i] == addedHalf {
			if back[n.key()] > 0 {
				return nil, false
			}
			continue
		}
		if original := numbers[c.origin[i]].key(); original != n.key() && back[n.key()] > 0 {
			back[n.key()]--
			back[original]++
		}
	}
	return back.positive(), true
}

// clockBindings は 24 時制にそろえた数ごとの (手がかり, 値) の多重集合 (numberContexts と同じ手がかりで、「午前」「午後」は飛ばす)。項目どうしの時刻の入れ替えを見分けるのに使う。
func (s *sides) clockBindings(side int, sn sentence, c clockNumbers) map[ctxKey]int {
	text, t := s.texts[side], s.docText(side)
	found := map[ctxKey]int{}
	for index, n := range c.numbers {
		if c.origin[index] == addedHalf {
			continue
		}
		_, at := meridiemBefore(t, n.start, sn.start)
		head := pySlice(text, sn.start, at)
		for len(head) > 0 && isSpaceish(head[len(head)-1]) {
			head = head[:len(head)-1]
		}
		headText := ""
		if len(head) > 0 && !strings.ContainsRune("、，,", head[len(head)-1]) {
			headText = pyunicode.FromRunes(head[max(0, len(head)-2):])
		}
		end := sn.start + len(pyunicode.Runes(sn.text))
		if index+1 < len(c.numbers) {
			end = c.numbers[index+1].start
		}
		words := slices.DeleteFunc(tailWords(runeSlice(text, n.end, max(n.end, end))), func(w string) bool { return w == forenoon || w == afternoon })
		found[ctxKey{head: headText, words: wordsKey(words), key: n.key()}]++
	}
	return found
}

// ---- 項目の名前 (時刻の前の節の主題。小学生は、1組は、東京会場では) と時の値の組 ----

var (
	itemName     = pyre.NewLazy("(?:\\*{1,3}|_{1,3})?((?:お|ご)?[0-9A-Za-z０-９Ａ-Ｚａ-ｚ一-龥々〆ヵヶァ-ヴー]+(?:[ \t　][0-9A-Za-z０-９Ａ-Ｚａ-ｚ]+)*(?:の[0-9A-Za-z０-９Ａ-Ｚａ-ｚ一-龥々〆ヵヶァ-ヴー]+(?:[ \t　][0-9A-Za-z０-９Ａ-Ｚａ-ｚ]+)*)*(?:の?みなさ[まん]|さま|さん|たち|くん|ちゃん)?(?:[（(][^）)、，,]{1,12}[）)])?)(?:\\*{1,3}|_{1,3})?[ \t　]*(?:では|には|は|が|も|[：:])[ \t　]*$", 0)
	itemNameKana = pyre.NewLazy("[ \t　]*(?:\\*{1,3}|_{1,3})?([ぁ-ゖ]+[0-9A-Za-z０-９Ａ-Ｚａ-ｚ一-龥々〆ヵヶァ-ヴー]+(?:[ \t　][0-9A-Za-z０-９Ａ-Ｚａ-ｚ]+)*(?:の[0-9A-Za-z０-９Ａ-Ｚａ-ｚ一-龥々〆ヵヶァ-ヴー]+(?:[ \t　][0-9A-Za-z０-９Ａ-Ｚａ-ｚ]+)*)*(?:の?みなさ[まん]|さま|さん|たち|くん|ちゃん)?(?:[（(][^）)、，,]{1,12}[）)])?)(?:\\*{1,3}|_{1,3})?[ \t　]*(?:では|には|は|が|も|[：:])[ \t　]*", 0)
)

// notHourAfter は「時」のあとがこの字なら時刻の時でない字 (3 時間、2 時点)。
const notHourAfter = "代差期点給速間"

// itemHour は項目の名前と組にする時の数か (hourLike のほか、数と「時」のあいだに空白のある「18 時」も時の数に読む)。
func (n number) itemHour() bool {
	if n.hourLike() {
		return true
	}
	if n.unit != "" || n.notation == nil {
		return false
	}
	follow := pyunicode.Runes(n.notation.follow)
	return len(follow) > 0 && follow[0] == '時' && (len(follow) == 1 || !strings.ContainsRune(notHourAfter, follow[1]))
}

func (n number) itemKey() numKey {
	if n.unit != "" || n.hourLike() || !n.itemHour() {
		return n.key()
	}
	return numKey{n.value, "時"}
}

type clockItem struct {
	name string
	key  numKey
}

// clockItems は時の数ごとの (項目の名前, 値) の並び。名前がなければ同じ節の前の名前を引き継ぎ、名前の取れない時の数が 1 つでもあれば ok が偽。
// kana は、ひらがなで始まる名前 (こども会は) を節の頭から取るか。
func (s *sides) clockItems(side int, sn sentence, c clockNumbers, kana bool) (out []clockItem, ok bool) {
	text, t := s.texts[side], s.docText(side)
	item, floor, head := "", sn.start, true
	for index, n := range c.numbers {
		if c.origin[index] == addedHalf || !n.itemHour() {
			continue
		}
		_, at := meridiemBefore(t, n.start, sn.start)
		for k := at - 1; k >= floor; k-- {
			if strings.ContainsRune("、，,", text[k]) {
				floor, item, head = k+1, "", true
				break
			}
		}
		var found *pyre.Match
		if head && kana {
			m, err := itemNameKana.Get().FullMatch(t, floor, at)
			if err != nil {
				panic(err)
			}
			found = m
		}
		if found == nil {
			if found = mustSearchAt(itemName, t, floor, at); found != nil && found.End(0) != at {
				found = nil
			}
		}
		if found != nil {
			item, _ = found.Group(1)
		}
		if item == "" {
			return nil, false
		}
		out = append(out, clockItem{item, n.itemKey()})
		floor, head = n.end, false
	}
	return out, true
}

// tally は並びの多重集合 (値は f で取る)。
func tally[T any, K comparable](list []T, f func(T) K) map[K]int {
	out := map[K]int{}
	for _, x := range list {
		out[f(x)]++
	}
	return out
}

// itemsSwapped は 2 つ以上の名前と時の値の多重集合がどちらも同じで、名前と値の結び付きだけが違えば真 (項目どうしの時刻の入れ替え)。
func itemsSwapped(old, new []clockItem) bool {
	name := func(i clockItem) string { return i.name }
	key := func(i clockItem) numKey { return i.key }
	self := func(i clockItem) clockItem { return i }
	names := tally(old, name)
	return len(names) >= 2 && countsEqual(names, tally(new, name)) && countsEqual(tally(old, key), tally(new, key)) && !countsEqual(tally(old, self), tally(new, self))
}

// clockItemsAround は組の文と、前とあとの組にならなかった文の clockItems をつないだもの。
func (s *sides) clockItemsAround(side int, sn sentence, c clockNumbers, extra []followItem, kana bool) ([]clockItem, bool) {
	items, ok := s.clockItems(side, sn, c, kana)
	for _, e := range extra {
		if !ok {
			return nil, false
		}
		var more []clockItem
		more, ok = s.clockItems(side, e.sentence, s.clockOr(side, e.sentence, e.numbers, true), kana)
		items = append(items, more...)
	}
	return items, ok
}

// ---- 時刻が 1 つだけの文の、始まりの時刻か終わりの時刻か ----

var (
	timeStartStrong = pyre.NewLazy(`始|開[場演店館会門]|スタート`, 0)
	timeEndStrong   = pyre.NewLazy(`終|締め?切|〆切|期限|閉`, 0)
	timeStartWeak   = pyre.NewLazy(`集合|出発|から`, 0)
	timeEndWeak     = pyre.NewLazy(`解散|まで`, 0)
	timeStop        = pyre.NewLazy(`停止|中止|休止|できな|使えな|ません|なくな|不可`, 0)
)

type clockRole int

const (
	roleUnknown clockRole = iota
	roleStart
	roleEnd
)

// timeRole は時の数が 1 つだけの文の時刻の役目と、強い語 (開場、締切) で決まったか。弱い語 (から、まで) は、停止や否定の語のある文では数えない
// (「午後5時から受付を停止します」は使える時間の終わり)。
type timeRole struct {
	role   clockRole
	strong bool
}

func timeRoleOf(sn sentence, numbers []number) timeRole {
	hours := 0
	for _, n := range numbers {
		if n.itemHour() {
			hours++
		}
	}
	if hours != 1 {
		return timeRole{}
	}
	strongStart, strongEnd := timeStartStrong.MustSearch(sn.text), timeEndStrong.MustSearch(sn.text)
	weak := !timeStop.MustSearch(sn.text)
	start := strongStart || (weak && timeStartWeak.MustSearch(sn.text))
	end := strongEnd || (weak && timeEndWeak.MustSearch(sn.text))
	switch {
	case start == end:
		return timeRole{}
	case start:
		return timeRole{roleStart, strongStart || strongEnd}
	}
	return timeRole{roleEnd, strongStart || strongEnd}
}

// differs は始まりと終わりが違い、少なくとも片方が強い語で決まったか。
func (r timeRole) differs(o timeRole) bool {
	return r.role != roleUnknown && o.role != roleUnknown && r.role != o.role && (r.strong || o.strong)
}

// ---- 組の文の打ち消し ----

// clockPair は組の文 1 つと、そのまわりの組にならなかった文 (続く文と、最初の組の文より前の文)。
type clockPair struct {
	old, new               sentence
	oldNumbers, newNumbers []number
	extraOld, extraNew     []followItem
}

// cancelMeridiem は組の文の数値を 24 時制で比べ直し、消えた値と元にない値が減るときだけ、減らした値を返す。項目どうしの時刻の入れ替えと、始まりの時刻を
// 終わりの時刻に書き換えた組は打ち消さない。まとめた・分けた推敲の入れ替えと見たときは pinned が真 (前後の文の値を文書全体の比べでも打ち消さない)。
func (s *sides) cancelMeridiem(removed, added counter, p clockPair) (_, _ counter, pinned bool) {
	if len(removed) == 0 && len(added) == 0 {
		return removed, added, false
	}
	inExtra := func(e followItem) bool { return hasMeridiem(e.sentence.text) }
	if !hasMeridiem(p.old.text) && !hasMeridiem(p.new.text) && !slices.ContainsFunc(p.extraOld, inExtra) && !slices.ContainsFunc(p.extraNew, inExtra) {
		return removed, added, false
	}
	if timeRoleOf(p.old, p.oldNumbers).differs(timeRoleOf(p.new, p.newNumbers)) {
		return removed, added, false
	}
	olds, news := s.clockOr(0, p.old, p.oldNumbers, true), s.clockOr(1, p.new, p.newNumbers, true)
	swapped := func(extraOld, extraNew []followItem) bool {
		return slices.ContainsFunc([]bool{true, false}, func(kana bool) bool {
			oldItems, oldOK := s.clockItemsAround(0, p.old, olds, extraOld, kana)
			newItems, newOK := s.clockItemsAround(1, p.new, news, extraNew, kana)
			return oldOK && newOK && itemsSwapped(oldItems, newItems)
		})
	}
	if len(p.extraOld)+len(p.extraNew) > 0 && swapped(p.extraOld, p.extraNew) {
		return removed, added, true
	}
	oldCount, newCount := counterOf(olds.numbers), counterOf(news.numbers)
	if (oldCount.equal(newCount) || countsEqual(tally(olds.numbers, number.itemKey), tally(news.numbers, number.itemKey))) && swapped(nil, nil) {
		return removed, added, false
	}
	if oldCount.equal(newCount) {
		// 値の並びか手がかりの多重集合のどちらかだけが違う組は、値と語の結び付きが変わった入れ替え
		oldBound, newBound := s.clockBindings(0, p.old, olds), s.clockBindings(1, p.new, news)
		if !countsEqual(oldBound, newBound) && (!slices.Equal(numberKeys(olds.numbers), numberKeys(news.numbers)) || countsEqual(hintsOf(oldBound), hintsOf(newBound))) {
			return removed, added, false
		}
	}
	clocked := func(side int, extra []followItem) []followItem {
		out := make([]followItem, len(extra))
		for i, e := range extra {
			out[i] = followItem{e.sentence, s.clockOr(side, e.sentence, e.numbers, true).numbers}
		}
		return out
	}
	left, fresh := oldCount.minus(newCount), newCount.minus(oldCount)
	movedRemoved := movedKeys(clocked(1, p.extraNew), fresh, p.old.text, p.new.text)
	movedAdded := movedKeys(clocked(0, p.extraOld), left, p.new.text, p.old.text)
	left, fresh = cancelNotation(left.minus(movedRemoved), fresh.minus(movedAdded), olds.numbers, news.numbers)
	left, fresh = cancelZeroMinutes(left, fresh, olds.numbers, news.numbers)
	backRemoved, okRemoved := olds.writtenBack(left, p.oldNumbers)
	backAdded, okAdded := news.writtenBack(fresh, p.newNumbers)
	if !okRemoved || !okAdded || len(backRemoved.minus(removed)) > 0 || len(backAdded.minus(added)) > 0 ||
		totalOf(backRemoved, backAdded) >= totalOf(removed, added) {
		return removed, added, false
	}
	return backRemoved, backAdded, false
}

func hintsOf(bound map[ctxKey]int) map[ctxKey]int {
	out := map[ctxKey]int{}
	for k, n := range bound {
		k.key = numKey{}
		out[k] += n
	}
	return out
}

// ---- 分が 0 の時刻 ----

// colonTime は「:」でつないだ時と分の組。head はまとまりの頭の番号 (同じ範囲 (9:00〜17:00) の組は同じ番号)。
type colonTime struct {
	hour, minute number
	head         int
}

func colonTimes(numbers []number) []colonTime {
	var found []colonTime
	for index := 0; index+1 < len(numbers); index++ {
		n, following := numbers[index].notation, numbers[index+1].notation
		if n == nil || n.frame == nil || following == nil || following.frame == nil {
			continue
		}
		joins, units, at := n.frame.joins, n.frame.units, n.frame.at
		if following.frame.at != at+1 || index < at || joins[at] != "colon" || (at > 0 && joins[at-1] == "colon") ||
			(at+1 < len(joins) && joins[at+1] == "colon") || units[at] != "" || units[at+1] != "" {
			continue
		}
		found = append(found, colonTime{numbers[index], numbers[index+1], index - at})
	}
	return found
}

// cancelZeroMinutes は分が 0 の時刻を「時」だけで書いた形 (18:00 → 18時) を、表記の違いとして打ち消す (cancelNotation は相手の側に「0分」がないと打ち消せない)。
// 引いた組と同じ範囲の分が 0 でない組 (14:00〜15:30 の 15:30) も、相手の側に時と分があれば一緒に引く。時の並びが相手の側と同じ順でない書き換えは時刻の入れ替えなので残す。
func cancelZeroMinutes(removed, added counter, oldNumbers, newNumbers []number) (counter, counter) {
	if len(removed) == 0 || len(added) == 0 {
		return removed, added
	}
	removed, added = removed.clone(), added.clone()
	for _, p := range []struct {
		mine, other     counter
		numbers, others []number
	}{{removed, added, oldNumbers, newNumbers}, {added, removed, newNumbers, oldNumbers}} {
		times := colonTimes(p.numbers)
		var hoursThere, wanted []string
		for _, n := range p.others {
			if n.unit == "時" {
				hoursThere = append(hoursThere, n.value)
			}
		}
		for _, t := range times {
			if slices.Contains(hoursThere, t.hour.value) {
				wanted = append(wanted, t.hour.value)
			}
		}
		if !inOrder(wanted, hoursThere) {
			continue
		}
		var heads []int
		for _, t := range times {
			if t.minute.value == "0" && !slices.Contains(heads, t.head) {
				heads = append(heads, t.head)
			}
		}
		for _, head := range heads {
			var zero, rest []colonTime
			for _, t := range times {
				switch {
				case t.head != head:
				case t.minute.value == "0":
					zero = append(zero, t)
				default:
					rest = append(rest, t)
				}
			}
			if takeTimePairs(p.mine, p.other, zero, false) {
				takeTimePairs(p.mine, p.other, rest, true)
			}
		}
	}
	return removed.positive(), added.positive()
}

// inOrder は wanted の値が found の中に同じ順で現れるか (間にほかの値があってよい)。
func inOrder(wanted, found []string) bool {
	for _, w := range wanted {
		at := slices.Index(found, w)
		if at < 0 {
			return false
		}
		found = found[at+1:]
	}
	return true
}

func takeTimePairs(mine, other counter, pairs []colonTime, withMinutes bool) bool {
	covers := func(have, need counter) bool {
		for k, n := range need {
			if have[k] < n {
				return false
			}
		}
		return true
	}
	taken := false
	for _, p := range pairs {
		needMine := counter{}
		needMine[numKey{p.hour.value, ""}]++
		needMine[numKey{p.minute.value, ""}]++
		needOther := counter{{p.hour.value, "時"}: 1}
		if withMinutes {
			needOther[numKey{p.minute.value, "分"}] = 1
		}
		if !covers(mine, needMine) || !covers(other, needOther) {
			continue
		}
		for k, n := range needMine {
			mine[k] -= n
		}
		for k, n := range needOther {
			other[k] -= n
		}
		taken = true
	}
	return taken
}

// ---- 同じ時刻の「午前」と「午後」の入れ替え ----

// meridiemTag は「午前」「午後」のすぐあとの時刻。
type meridiemTag struct {
	key   meridiemKey
	shown string
	start int
}

type meridiemKey struct{ word, value string }

func (s *sides) meridiemTags(side int, sn sentence, numbers []number) []meridiemTag {
	if !hasMeridiem(sn.text) {
		return nil
	}
	var tags []meridiemTag
	for index, n := range numbers {
		if !n.hourLike() {
			continue
		}
		word, start := meridiemBefore(s.docText(side), n.start, sn.start)
		if word == "" {
			continue
		}
		end := n.end
		if n.unit == "" && index+1 < len(numbers) && slices.Equal(numbers[index+1].cluster, n.cluster) {
			end = numbers[index+1].end // 午後3:30 は分まで出す
		} else if n.halfAfter(s.texts[side]) {
			end++
		}
		tags = append(tags, meridiemTag{meridiemKey{word, n.value}, runeSlice(s.texts[side], start, end), n.start})
	}
	return tags
}

func tagKey(t meridiemTag) meridiemKey { return t.key }

// meridiemSwap は組の文で「午前」と「午後」が入れ替わった時刻の、元の形と後の形の並びと、その数の位置。
type meridiemSwap struct {
	removed, added []string
	at             [2][]int
}

func (s *sides) meridiemSwaps(p pairCompare) meridiemSwap {
	olds, news := s.meridiemTags(0, p.old, p.oldNumbers), s.meridiemTags(1, p.new, p.newNumbers)
	oldKeys, newKeys := tally(olds, tagKey), tally(news, tagKey)
	lost, gained := bagMinus(oldKeys, newKeys), bagMinus(newKeys, oldKeys)
	var out meridiemSwap
	for _, tag := range olds {
		if lost[tag.key] == 0 {
			continue
		}
		other := meridiemKey{otherMeridiem(tag.key.word), tag.key.value}
		swapped := min(lost[tag.key], gained[other])
		delete(lost, tag.key)
		gained[other] -= swapped
		for side, tags := range [2][]meridiemTag{olds, news} {
			want, left := tag.key, swapped
			if side == 1 {
				want = other
			}
			for _, t := range tags {
				if left == 0 || t.key != want {
					continue
				}
				left--
				out.at[side] = append(out.at[side], t.start)
				if side == 0 {
					out.removed = append(out.removed, t.shown)
				} else {
					out.added = append(out.added, t.shown)
				}
			}
		}
	}
	return out
}

// leadingUnpaired は組の文 sentences[index] より前の文がどれも組にならなかったなら、その文と数値の並び。前に組の文があれば空
// (その組の文の続く文として見るため、2 つの組で同じ値を使わない)。first はその側の最初の組の文の位置。
func (s *sides) leadingUnpaired(side int, sentences []sentence, index, first int) []followItem {
	if first < index {
		return nil
	}
	out := make([]followItem, index)
	for i := range out {
		out[i] = followItem{sentences[i], s.sentenceNumbers(side, sentences[i])}
	}
	return out
}
