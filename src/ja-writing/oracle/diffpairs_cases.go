package oracle

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"os"
	"slices"
	"strings"
)

// 本家のテストが diff に渡した組 (testdata/diff-pairs.json。py/extract_test_pairs.py が集める) の記録。組ごとに、diff() の戻り値・それを json.dumps した
// 文字列 (鍵の順も比べる)・人が読む出力 (report) を持つ。どの候補の分かれ目も本家の作者が書いた例を通るので、本家を上げたときに写し漏れが出る。

// DiffPairsFile は記録のファイル (testdata/golden/ の中)、DiffPairsInput は入力の組のファイル (testdata/ の中)。
const (
	DiffPairsFile  = "diff-pairs.json"
	DiffPairsInput = "diff-pairs.json"
)

// DiffPairsFunctions は記録の対象の関数。
var DiffPairsFunctions = []string{"diff", "dumps", "report"}

// diffPairsPerCase は 1 つの case に入れる組の数。
const diffPairsPerCase = 50

// LoadDiffPairs は入力の組を読む。0 件は error (空振りで緑にしない)。
func LoadDiffPairs(path string) ([][2]string, error) {
	body, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var pairs [][2]string
	if err := json.Unmarshal(body, &pairs); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if len(pairs) == 0 {
		return nil, fmt.Errorf("%s に組が無い", path)
	}
	return pairs, nil
}

// diffMeridiemPairs は、1 文に「午前」「午後」の時刻が 2 つ以上あり、いくつかが入れ替わる組 (固定の種。何度でも同じ並び)。
// 本家のテストの組は 1 文に入れ替わりが 1 つなので、文の候補 1 件にまとめる処理と、文書全体の候補に分ける処理の違いが出ない。
func diffMeridiemPairs() [][2]string {
	r := rand.New(rand.NewPCG(1201, 9))
	pick := func(words ...string) string { return words[r.IntN(len(words))] }
	type item struct{ topic, half, hour, verb string }
	text := func(sentences [][]item) string {
		var b strings.Builder
		for _, s := range sentences {
			for i, x := range s {
				b.WriteString(x.topic + "は" + x.half + x.hour)
				if i == len(s)-1 {
					b.WriteString("に" + x.verb + "。")
				} else {
					b.WriteString("、")
				}
			}
		}
		return b.String()
	}
	pairs := make([][2]string, 0, 300)
	for range cap(pairs) {
		sentences := make([][]item, 1+r.IntN(3))
		for i := range sentences {
			for range 1 + r.IntN(3) {
				sentences[i] = append(sentences[i], item{pick("会議", "受付", "発表", "搬入", "点検"), pick("午前", "午後"),
					pick("3時", "3:30", "10時", "3時半", "9時", "三時"), pick("始めます", "終わります", "行います")})
			}
		}
		old := text(sentences)
		for range 1 + r.IntN(3) {
			s := sentences[r.IntN(len(sentences))]
			a, b := &s[r.IntN(len(s))], &s[r.IntN(len(s))]
			switch r.IntN(4) {
			case 0:
				a.half = map[string]string{"午前": "午後", "午後": "午前"}[a.half]
			case 1:
				a.half, b.half = b.half, a.half
			case 2:
				a.hour, b.hour = b.hour, a.hour
			default:
				r.Shuffle(len(sentences), func(i, j int) { sentences[i], sentences[j] = sentences[j], sentences[i] })
			}
		}
		pairs = append(pairs, [2]string{old, text(sentences)})
	}
	return pairs
}

// DiffPairsCases は組と diffMeridiemPairs を diffPairsPerCase ずつの case にする。
func DiffPairsCases(pairs [][2]string) []VisCase {
	var cases []VisCase
	for i, p := range slices.Concat(pairs, diffMeridiemPairs()) {
		if i%diffPairsPerCase == 0 {
			cases = append(cases, VisCase{Name: fmt.Sprintf("pairs/%d", i)})
		}
		d := dcall("diff", p[0], p[1])
		d.Save = DiffGroundSave
		c := &cases[len(cases)-1]
		c.Calls = append(c.Calls, d, diffGroundDumps(), dcall("report", diffRef(DiffGroundSave)))
	}
	return cases
}
