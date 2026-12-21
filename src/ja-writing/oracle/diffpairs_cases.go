package oracle

import (
	"encoding/json"
	"fmt"
	"os"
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

// DiffPairsCases は組を diffPairsPerCase ずつの case にする。
func DiffPairsCases(pairs [][2]string) []VisCase {
	var cases []VisCase
	for i, p := range pairs {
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
