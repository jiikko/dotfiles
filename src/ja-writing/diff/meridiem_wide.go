package diff

import (
	"cmp"
	"slices"
	"strings"

	"ja-writing/internal/pystr"
)

// 文書全体で比べるときの、午前・午後の時刻を 24 時制にした値 (本家の _MeridiemWide)。文をまとめた・分けた・動かした推敲で、組にならなかった文の「午後2時」と相手の文の「14時」を同じ値とみなす (present)。
// 変わっていない行の値と、同じ語のない文どうしの値と、始まりの時刻と終わりの時刻の違う文どうしの値は見ない (関係のない「14時」で、消した「午後2時」を打ち消さないため)。

// clockUse は書いたままの値と、24 時制にそろえた値の組。
type clockUse struct{ raw, clock numKey }

func rawOf(u clockUse) numKey      { return u.raw }
func clockOfUse(u clockUse) numKey { return u.clock }

func compareKeys(a, b numKey) int {
	return cmp.Or(strings.Compare(a.value, b.value), strings.Compare(a.unit, b.unit))
}

// usesOf は書かれた値が raw の時刻だけを取り出す。
func usesOf(uses []clockUse, raw numKey) []clockUse {
	return slices.DeleteFunc(slices.Clone(uses), func(u clockUse) bool { return u.raw != raw })
}

func compareUses(a, b clockUse) int {
	return cmp.Or(compareKeys(a.raw, b.raw), compareKeys(a.clock, b.clock))
}

// meridiemRow は変わった塊の文 1 つ。
type meridiemRow struct {
	sentence  sentence
	numbers   []number
	clock     clockNumbers
	group     int
	inherited []numKey // 範囲・並びで「午後」を引き継いだ値
	role      timeRole
	words     map[string]bool  // 文の語 (「午前」「午後」を除く)
	keys      func() *keySet   // 24 時制にそろえた値
	used      map[clockUse]int // 組の文の中で相手にした値 (文書全体の比べの手がかりにしない)
	pinned    bool             // まとめた・分けた推敲の項目どうしの入れ替えと見た文
	// bad は、引き継いだ値が関係のある相手の文にない文。24 時制の値を手がかりにしない (「午後1時、4時、7時 → 13時、4時、7時」は並びの後ろが午後を失った書き換え)
	bad bool
}

type meridiemWide struct {
	s     *sides
	rows  [2][]*meridiemRow
	half  []bool // 塊ごとの、「半」を読むか (塊の文に午前か午後があるか)
	rowAt [2]map[int]*meridiemRow
	texts [2]map[string]bool           // 文 (前後の空白を除く)
	where [2]map[numKey][]*meridiemRow // 24 時制にそろえた単位つきの値 → その値のある文
	// 次の 3 つは、組の文の比べ (pairUsed) が全部済んでから 1 度だけ作る
	settled bool
	places  [2]map[numKey][]clockPlace // 書いたままの値 → その文と 24 時制の値
	spare   [2]map[numKey]int          // 書いたままの値ごとに相手の側と引いて残った、24 時制の値の数
}

type clockPlace struct {
	row   *meridiemRow
	clock numKey
}

// newMeridiemWide は、変わった塊の文に「午前」も「午後」もなければ nil。
func (s *sides) newMeridiemWide(groups []*sentenceGroup) *meridiemWide {
	w := &meridiemWide{s: s, half: make([]bool, len(groups))}
	found := false
	mentions := func(sn sentence) bool { return hasMeridiem(sn.text) }
	for i, g := range groups {
		w.half[i] = slices.ContainsFunc(g.old, mentions) || slices.ContainsFunc(g.new, mentions)
		found = found || w.half[i]
	}
	if !found {
		return nil
	}
	for side := range 2 {
		w.rowAt[side], w.where[side], w.texts[side] = map[int]*meridiemRow{}, map[numKey][]*meridiemRow{}, map[string]bool{}
	}
	for i, g := range groups {
		for side, sentences := range [2][]sentence{g.old, g.new} {
			for _, sn := range sentences {
				w.addRow(side, i, sn)
			}
		}
	}
	for side := range 2 {
		for _, row := range w.rows[side] {
			row.bad = slices.ContainsFunc(row.inherited, func(key numKey) bool { return !w.found(side, row, key, true) })
		}
	}
	return w
}

func (w *meridiemWide) addRow(side, group int, sn sentence) {
	numbers := w.s.sentenceNumbers(side, sn)
	row := &meridiemRow{sentence: sn, numbers: numbers, clock: w.s.clockOr(side, sn, numbers, w.half[group]), group: group, role: timeRoleOf(sn, numbers), used: map[clockUse]int{}}
	row.inherited = w.s.inheritedKeys(side, sn, numbers, row.clock)
	row.words = map[string]bool{}
	for _, word := range matchTexts(contentWord, strings.NewReplacer(forenoon, "\n", afternoon, "\n").Replace(sn.text)) {
		row.words[word] = true
	}
	var keys *keySet
	row.keys = func() *keySet {
		if keys == nil {
			keys = newKeySet(row.clock.numbers)
		}
		return keys
	}
	for _, n := range row.clock.numbers {
		if n.unit != "" {
			w.where[side][n.key()] = append(w.where[side][n.key()], row)
		}
	}
	w.rows[side] = append(w.rows[side], row)
	w.rowAt[side][sn.start], w.texts[side][pystr.Strip(sn.text)] = row, true
}

// inheritedKeys は、すぐ前に「午前」も「午後」もないのに 24 時制にした値。
func (s *sides) inheritedKeys(side int, sn sentence, numbers []number, c clockNumbers) []numKey {
	var out []numKey
	for i, n := range c.numbers {
		if c.origin[i] == addedHalf || n.key() == numbers[c.origin[i]].key() {
			continue
		}
		if word, _ := meridiemBefore(s.docText(side), numbers[c.origin[i]].start, sn.start); word == "" {
			out = append(out, n.key())
		}
	}
	return out
}

// direct は 24 時制にそろえた並び。範囲・並びで「午後」を引き継いだ値があれば numbers のまま。
func (w *meridiemWide) direct(side, group int, sn sentence, numbers []number) clockNumbers {
	c := w.s.clockOr(side, sn, numbers, w.half[group])
	if len(w.s.inheritedKeys(side, sn, numbers, c)) > 0 {
		return unchangedClock(numbers)
	}
	return c
}

// local は組の文の keys のうち、そのままか 24 時制にそろえた値が、相手の組の文 (sentences[index]) とそのまわりの組にならなかった文にあるもの。
// 範囲・日付・時刻のまとまりの部品の値 (clusterPartners) を、文書全体でなく組のまわりで見るときに使う。
func (w *meridiemWide) local(side, group int, sn sentence, numbers []number, keys []numKey, sentences []sentence, index int, paired map[int]bool) []numKey {
	if len(keys) == 0 {
		return nil
	}
	first, last := index, index
	for first > 0 && !paired[first-1] {
		first--
	}
	for last+1 < len(sentences) && !paired[last+1] {
		last++
	}
	var around []number
	for _, other := range sentences[first : last+1] {
		around = append(around, w.direct(1-side, group, other, w.s.sentenceNumbers(1-side, other)).numbers...)
	}
	others := newKeySet(around)
	c := w.direct(side, group, sn, numbers)
	plain, clocked := notationIndex(numbers), notationIndex(c.numbers)
	return slices.DeleteFunc(slices.Clone(keys), func(key numKey) bool {
		if present(key, plain, others) {
			return false
		}
		for i, n := range c.numbers {
			if c.origin[i] != addedHalf && numbers[c.origin[i]].key() == key && n.key() != key && present(n.key(), clocked, others) {
				return false
			}
		}
		return true
	})
}

func (r *meridiemRow) shares(o *meridiemRow) bool {
	for word := range r.words {
		if o.words[word] {
			return true
		}
	}
	return false
}

func (r *meridiemRow) related(o *meridiemRow) bool { return r.group == o.group || r.shares(o) }

// left は、組の文の中で相手にしていない 24 時制の値 key が文に残っているか。
func (r *meridiemRow) left(key numKey) bool {
	if len(r.used) == 0 {
		return true
	}
	count := counterOf(r.clock.numbers)[key]
	for use, n := range r.used {
		if use.clock == key {
			count -= n
		}
	}
	return count > 0
}

// found は文 row の値 key (clocked なら 24 時制にそろえた値) が、関係のある相手の側の文の 24 時制にそろえた値にあるか。
func (w *meridiemWide) found(side int, row *meridiemRow, key numKey, clocked bool) bool {
	if key.unit != "" {
		return slices.ContainsFunc(w.where[1-side][key], func(o *meridiemRow) bool {
			return !o.bad && row.related(o) && o.left(key) && !row.role.differs(o.role)
		})
	}
	numbers := row.numbers
	if clocked {
		numbers = row.clock.numbers
	}
	index := notationIndex(numbers)
	return slices.ContainsFunc(w.rows[1-side], func(o *meridiemRow) bool {
		return !o.bad && row.related(o) && present(key, index, o.keys())
	})
}

// foundChanged は書いたままの値 key が、同じ語のある相手の側の書き換えた文 (この側に同じ文がない文) にあるか。
func (w *meridiemWide) foundChanged(side int, row *meridiemRow, key numKey) bool {
	return slices.ContainsFunc(w.where[1-side][key], func(o *meridiemRow) bool {
		return !o.bad && row.shares(o) && o.left(key) && !row.role.differs(o.role) &&
			!w.texts[side][pystr.Strip(o.sentence.text)]
	})
}

// uses は単位つきの値ごとの (書いたままの値, 24 時制の値) (読んだ「半」の 30 分は除く)。
func (r *meridiemRow) uses() []clockUse {
	var out []clockUse
	for i, n := range r.clock.numbers {
		if r.clock.origin[i] != addedHalf && n.unit != "" {
			out = append(out, clockUse{r.numbers[r.clock.origin[i]].key(), n.key()})
		}
	}
	return out
}

// elements は多重集合の要素を、数だけ繰り返して昇順に並べたもの。
func elements[K comparable](bag map[K]int, compare func(a, b K) int) []K {
	var out []K
	for k, n := range bag {
		for range n {
			out = append(out, k)
		}
	}
	slices.SortFunc(out, compare)
	return out
}

// pairUsed は組の文の中で相手にした値を覚える (1 つの値で 2 つの値を打ち消さないため)。
// 1. 書いたままの値が同じで 24 時制にそろえた値が違う数 (閉店は午後8時です。→ 閉店は20時、開店は8時です。の 午後8時 と 8時)。
// 2. cancelMeridiem で組の文どうしで打ち消した値。打ち消したあとも組の文に同じ 24 時制の値が残るときは、同じ書き方の値をまとめた推敲なので覚えない。
func (w *meridiemWide) pairUsed(p clockPair, before, after [2]counter, pinned bool) {
	if pinned {
		for side, extra := range [2][]followItem{p.extraOld, p.extraNew} {
			for _, e := range extra {
				w.rowAt[side][e.sentence.start].pinned = true
			}
		}
	}
	rows := [2]*meridiemRow{w.rowAt[0][p.old.start], w.rowAt[1][p.new.start]}
	uses := [2][]clockUse{rows[0].uses(), rows[1].uses()}
	same := func(u clockUse) bool { return u.raw == u.clock }
	if !slices.ContainsFunc(slices.Concat(uses[0], uses[1]), func(u clockUse) bool { return !same(u) }) {
		return
	}
	self := func(u clockUse) clockUse { return u }
	bags := [2]map[clockUse]int{tally(uses[0], self), tally(uses[1], self)}
	used := [2]map[clockUse]int{{}, {}}
	raws := [2]map[numKey]int{tally(uses[0], rawOf), tally(uses[1], rawOf)}
	only := [2]map[clockUse]int{bagMinus(bags[0], bags[1]), bagMinus(bags[1], bags[0])}
	for raw, count := range raws[0] {
		if raws[1][raw] == 0 {
			continue
		}
		var rest [2][]clockUse
		for side := range 2 {
			rest[side] = usesOf(elements(only[side], compareUses), raw)
		}
		shared := count - len(rest[0])
		left := min(count, raws[1][raw]) - shared
		for side := range 2 {
			for _, u := range rest[side][:max(0, left)] {
				used[side][u]++
			}
		}
	}
	cancelled := [2]counter{before[0].minus(after[0]), before[1].minus(after[1])}
	if len(cancelled[0]) > 0 && len(cancelled[1]) > 0 {
		rest := [2][]clockUse{elements(bagMinus(bags[0], used[0]), compareUses), elements(bagMinus(bags[1], used[1]), compareUses)}
		// pick は打ち消した値ごとに、相手の側にある 24 時制の値 (prefer) を先に選ぶ
		pick := func(side int, prefer map[numKey]int) []clockUse {
			var picked []clockUse
			for raw, count := range cancelled[side] {
				options := usesOf(rest[side], raw)
				slices.SortStableFunc(options, func(a, b clockUse) int { return boolInt(prefer[a.clock] <= 0) - boolInt(prefer[b.clock] <= 0) })
				picked = append(picked, options[:min(count, len(options))]...)
			}
			slices.SortFunc(picked, compareUses)
			return picked
		}
		var picked [2][]clockUse
		picked[1] = pick(1, tally(slices.DeleteFunc(slices.Clone(rest[0]), func(u clockUse) bool { return cancelled[0][u.raw] == 0 }), clockOfUse))
		picked[0] = pick(0, tally(picked[1], clockOfUse))
		counts := [2]map[numKey]int{tally(picked[0], clockOfUse), tally(picked[1], clockOfUse)}
		for side := range 2 {
			for _, u := range uses[side] {
				if after[side][u.raw] > 0 {
					delete(counts[0], u.clock)
				}
			}
		}
		for side := range 2 {
			taken := map[numKey]int{}
			for _, u := range picked[side] {
				if taken[u.clock] < min(counts[0][u.clock], counts[1][u.clock]) {
					taken[u.clock]++
					used[side][u]++
				}
			}
		}
	}
	for side := range 2 {
		for u, n := range used[side] {
			rows[side].used[u] += n
		}
	}
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// settle は、書いたままの値の置き場 (places) と、相手の側と引いて残った 24 時制の値の数 (spare) を作る。
func (w *meridiemWide) settle() {
	if w.settled {
		return
	}
	w.settled = true
	var written [2]map[clockUse]int
	for side := range 2 {
		w.places[side], written[side], w.spare[side] = map[numKey][]clockPlace{}, map[clockUse]int{}, map[numKey]int{}
		for _, row := range w.rows[side] {
			if row.bad {
				continue
			}
			for i, n := range row.clock.numbers {
				use := clockUse{clock: n.key()} // 読んだ「半」の 30 分は、書いてあるとおりの値なしで数える
				if row.clock.origin[i] != addedHalf {
					use.raw = row.numbers[row.clock.origin[i]].key()
					w.places[side][use.raw] = append(w.places[side][use.raw], clockPlace{row, n.key()})
				}
				if n.unit != "" {
					written[side][use]++
				}
			}
			for use, n := range row.used {
				written[side][use] -= n
			}
		}
		written[side] = bagMinus(written[side], nil)
	}
	for side := range 2 {
		for use, n := range bagMinus(written[side], written[1-side]) {
			w.spare[side][use.clock] += n
		}
	}
}

// present は keys (side の側の値) のうち、変わった塊の文にあるその値 (そのままか 24 時制にそろえた値) が、関係のある相手の側の変わった塊の文にあるもの。
// 単位つきの値は、相手の側に残ったもの (spare) か、相手の側の書き換えた文にあるもの (foundChanged) があるときだけ手がかりにする
// (会議は午後2時に始まります。資料は14時までに配ります。→ 会議は始まります。資料は14時までに配ります。の 14時 は、元の 14時 の相手)。
func (w *meridiemWide) present(side int, keys []numKey) []numKey {
	w.settle()
	return slices.DeleteFunc(slices.Clone(keys), func(key numKey) bool {
		type rowClock struct {
			row   *meridiemRow
			clock numKey
		}
		used := map[rowClock]int{}
		for _, place := range w.places[side][key] {
			if place.row.pinned {
				continue
			}
			if at := (rowClock(place)); used[at] < place.row.used[clockUse{key, place.clock}] {
				used[at]++
				continue
			}
			if place.clock != key && (place.clock.unit == "" || w.spare[1-side][place.clock] > 0) && w.found(side, place.row, place.clock, true) {
				return false
			}
			if (key.unit == "" || w.spare[1-side][key] > 0 || w.foundChanged(side, place.row, key)) && w.found(side, place.row, key, false) {
				return false
			}
		}
		return true
	})
}

// swaps は組の文で出していない (swappedAt にない)「午前」と「午後」の入れ替え。どちらかの 24 時制の時が相手の側の変わった文に同じ数だけあるとき
// (文を動かして 24 時制で書いた) と、関係のない文どうしのときは出さない。
func (w *meridiemWide) swaps(full *fullDiff, swappedAt [2]map[int]bool) []riskItem {
	type rowTag struct {
		meridiemTag
		row *meridiemRow
	}
	var tags [2][]rowTag
	hours := [2]map[int]int{{}, {}}
	for side := range 2 {
		for _, row := range w.rows[side] {
			for _, tag := range w.s.meridiemTags(side, row.sentence, row.numbers) {
				if !swappedAt[side][tag.start] {
					tags[side] = append(tags[side], rowTag{tag, row})
				}
			}
			for _, n := range row.clock.numbers {
				if hour, ok := clockHour(n.value); ok && n.hourLike() {
					hours[side][hour]++
				}
			}
		}
	}
	keyOfTag := func(t rowTag) meridiemKey { return t.key }
	olds, news := tally(tags[0], keyOfTag), tally(tags[1], keyOfTag)
	lost, gained := bagMinus(olds, news), bagMinus(news, olds)
	var words []meridiemKey
	for k := range lost {
		words = append(words, k)
	}
	slices.SortFunc(words, func(a, b meridiemKey) int {
		return cmp.Or(strings.Compare(a.word, b.word), strings.Compare(a.value, b.value))
	})
	oldHunk, newHunk := hunkFinder(full, 0), hunkFinder(full, 1)
	var out []riskItem
	for _, key := range words {
		other := meridiemKey{otherMeridiem(key.word), key.value}
		count := min(lost[key], gained[other])
		oldHour, valid := key.hour24()
		newHour, _ := other.hour24()
		if count == 0 || !valid || hours[1][oldHour] >= hours[0][oldHour] || hours[0][newHour] >= hours[1][newHour] {
			continue
		}
		taken := map[int]bool{}
		for _, old := range tags[0] {
			if old.key != key || len(taken) >= count {
				continue
			}
			for i, tag := range tags[1] {
				if tag.key != other || taken[i] || !old.row.related(tag.row) {
					continue
				}
				taken[i] = true
				from, to := old.row.sentence, tag.row.sentence
				hunk, ok := newHunk(to.line)
				if !ok {
					hunk, _ = oldHunk(from.line)
				}
				out = append(out, riskItem{hunk, 1000000 + to.start, newRisk("number", "meridiem", from.line, to.line, from.text, to.text, true, true,
					numberDetail([]string{old.shown}, []string{tag.shown}))})
				break
			}
		}
	}
	return out
}

func (k meridiemKey) hour24() (int, bool) {
	hour, ok := clockHour(k.value)
	if ok && k.word == afternoon && hour <= 11 {
		hour += 12
	}
	return hour, ok
}
