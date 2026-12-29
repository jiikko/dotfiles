package review

import (
	"codexreview/ledger"
	"slices"
)

// halve は、同じ鍵のものを離さずに、重さがなるべく揃う 2 組に分ける。鍵が 1 種類なら b は空。組の中の並びは元のまま。
func halve[T any](xs []T, key func(T) string, weight func(T) int) (a, b []T) {
	total := map[string]int{}
	var keys []string
	for _, x := range xs {
		k := key(x)
		if _, ok := total[k]; !ok {
			keys = append(keys, k)
		}
		total[k] += weight(x)
	}
	slices.SortStableFunc(keys, func(x, y string) int { return total[y] - total[x] })
	inB := map[string]bool{}
	wa, wb := 0, 0
	for i, k := range keys {
		if i > 0 && wb < wa {
			inB[k] = true
			wb += total[k]
		} else {
			wa += total[k]
		}
	}
	for _, x := range xs {
		if inB[key(x)] {
			b = append(b, x)
		} else {
			a = append(a, x)
		}
	}
	return a, b
}

// splitFiles は、時間切れになった検出の周を分け直すための 2 組。
func splitFiles(files []File) (a, b []string) {
	x, y := halve(files, func(f File) string { return stem(f.Path) }, func(f File) int { return f.Lines + 1 })
	path := func(fs []File) []string {
		var out []string
		for _, f := range fs {
			out = append(out, f.Path)
		}
		return out
	}
	return path(x), path(y)
}

// assign は項目を裏取りの周の担当に分ける。parallel でなければ 1 組。
// 同じファイル (とそのテスト) の項目は離さない: 同じ不具合を別の周が挙げたものは、同じ担当に入らないと重複にまとまらない。
func assign(items []ledger.Item, parallel bool) [][]string {
	ids := func(items []ledger.Item) []string {
		var out []string
		for _, it := range items {
			out = append(out, it.ID)
		}
		return out
	}
	if !parallel {
		return [][]string{ids(items)}
	}
	a, b := halve(items, func(it ledger.Item) string { return stem(it.File()) }, func(ledger.Item) int { return 1 })
	if len(b) == 0 {
		return [][]string{ids(a)}
	}
	return [][]string{ids(a), ids(b)}
}
