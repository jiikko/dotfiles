package ledger

import (
	"slices"
	"strings"
	"testing"
)

// round は 4 つの節を持つ周の出力を組む。
func round(items, verdicts string) string {
	return "本文\n\n### 新しい項目\n\n" + items + "\n\n### 判定\n\n" + verdicts + "\n\n### 見た範囲\n\nなし\n\n### 壊せなかった箇所\n\nなし\n"
}

func TestParseItemFields(t *testing.T) {
	for _, c := range []struct {
		name, line string
		want       Item
	}{
		{"決まった形", "- [s1-1] src/a.go:12 / 空の入力で落ちる / P1 / 指摘 / 引数が空のとき",
			Item{ID: "s1-1", Loc: "src/a.go:12", Title: "空の入力で落ちる", Severity: "P1", Status: Reported, Body: "引数が空のとき"}},
		{"見出しと根拠の中の区切り", "- [s1-2] src/a.go:12 / 読み / 書きの順が逆 / P2 / 要確認 / A / B の順",
			Item{ID: "s1-2", Loc: "src/a.go:12", Title: "読み / 書きの順が逆", Severity: "P2", Status: Suspected, Body: "A / B の順"}},
		{"強調と全角の括弧", "- **[m1-1]** `src/a.go:3` / x / **P3** / 確定（実験） / go test rc=0",
			Item{ID: "m1-1", Loc: "src/a.go:3", Title: "x", Severity: "P3", Status: Proven, Body: "go test rc=0"}},
		{"重要度が先頭", "- [s1-3] P2 / src/a.go:4 / x / 指摘 / y",
			Item{ID: "s1-3", Loc: "src/a.go:4", Title: "x", Severity: "P2", Status: Reported, Body: "y"}},
		{"重要度が無い", "- [s1-4] src/a.go:5 / x / 未確認リスク / y",
			Item{ID: "s1-4", Loc: "src/a.go:5", Title: "x", Status: Risk, Body: "y"}},
		{"欄に分けられない", "- [s1-5] src/a.go:5 が壊れる / 理由は後で",
			Item{ID: "s1-5", Loc: "src/a.go:5 が壊れる", Status: Reported, Body: "理由は後で"}},
		{"続きの行と、中の箇条書き", "- [s1-6] src/a.go:6 / x / P1 / 指摘 / y\n  - [s2-1] と同じ原因\n  直し方は z",
			Item{ID: "s1-6", Loc: "src/a.go:6", Title: "x", Severity: "P1", Status: Reported, Body: "y\n- [s2-1] と同じ原因\n直し方は z"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			c.want.Round = "s1"
			o := Parse("s1", round(c.line, "なし"))
			if len(o.Items) != 1 || o.Items[0] != c.want {
				t.Fatalf("got %+v\nwant %+v", o.Items, c.want)
			}
			if len(o.Unparsed) != 0 {
				t.Fatalf("読み取れなかった行: %q", o.Unparsed)
			}
		})
	}
}

func TestParseVerdicts(t *testing.T) {
	for _, c := range []struct {
		name, line string
		want       []Verdict
	}{
		{"1 行に 1 つ", "- [s1-1] 却下 / src/a.go:3 が防ぐ", []Verdict{{ID: "s1-1", Status: Rejected, Evidence: "src/a.go:3 が防ぐ"}}},
		{"1 行に 2 つ", "- [s1-6] 重複 ([s2-2]) / [s3-6] 重複 ([s2-2]) / 同じ経路",
			[]Verdict{{ID: "s1-6", Status: Duplicate, Rep: "s2-2", Evidence: "同じ経路"}, {ID: "s3-6", Status: Duplicate, Rep: "s2-2", Evidence: "同じ経路"}}},
		{"ID が並ぶ", "- [s1-1]・[s2-1] 確定 / src/a.go:3",
			[]Verdict{{ID: "s1-1", Status: Confirmed, Evidence: "src/a.go:3"}, {ID: "s2-1", Status: Confirmed, Evidence: "src/a.go:3"}}},
		{"試した本数", "- [s1-1] 再現せず（実験。試した入力 3 本） / go test rc=0",
			[]Verdict{{ID: "s1-1", Status: NotReproduced, Evidence: "試した入力 3 本 / go test rc=0"}}},
		{"場所を書き直す", "- [s1-1] src/a.go:3 / 確定 (実験) / rc=1", []Verdict{{ID: "s1-1", Status: Proven, Evidence: "src/a.go:3 / rc=1"}}},
		{"区切りがコロン", "- [s1-1] 確定: src/a.go:3", []Verdict{{ID: "s1-1", Status: Confirmed, Evidence: "src/a.go:3"}}},
		{"確定の打ち消し", "- [s1-1] 確定できない / 時計が要る", []Verdict{{ID: "s1-1", Status: Suspected, Evidence: "ない / 時計が要る"}}},
		{"未確定", "- [s1-1] 未確定 / x", []Verdict{{ID: "s1-1", Status: Suspected, Evidence: "x"}}},
		{"実験できず", "- [s1-1] 組めなかった (GUI のアプリを起動できない)", []Verdict{{ID: "s1-1", Status: NotRun, Evidence: "GUI のアプリを起動できない"}}},
		{"根拠の記号は残す", "- [s1-1] **却下**: `a.go:3` が *p の nil (空) を先に断る", []Verdict{{ID: "s1-1", Status: Rejected, Evidence: "`a.go:3` が *p の nil (空) を先に断る"}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			for i := range c.want {
				c.want[i].Round = "e1"
			}
			o := Parse("e1", round("なし", c.line))
			if !slices.Equal(o.Verdicts, c.want) {
				t.Fatalf("got %+v\nwant %+v", o.Verdicts, c.want)
			}
		})
	}
}

func TestParseNone(t *testing.T) {
	if o := Parse("s1", round("- なし（前の周の項目だけ）", "なし。")); len(o.Unparsed) != 0 {
		t.Errorf("%q", o.Unparsed)
	}
	if o := Parse("s1", round("なし。ただし a.go は読めていない", "なし")); len(o.Unparsed) != 1 {
		t.Errorf("「なし」の後ろの文を落とした: %q", o.Unparsed)
	}
	o := Parse("s1", "### 新しい項目\nなし\n### 壊せなかった箇所\n- なし\n- なしの引数でも落ちない\n")
	if !slices.Equal(o.Unbroken, []string{"- なしの引数でも落ちない"}) {
		t.Errorf("%q", o.Unbroken)
	}
}

// 決めた形から外れた行は、捨てずに Unparsed に残る。
func TestParseKeepsUnreadableLines(t *testing.T) {
	o := Parse("e1", round("src/a.go:3 が壊れる", "- [s1-1] たぶん大丈夫 / src/a.go:3"))
	want := []string{"src/a.go:3 が壊れる", "[s1-1] たぶん大丈夫 / src/a.go:3"}
	if !slices.Equal(o.Unparsed, want) || len(o.Items)+len(o.Verdicts) != 0 {
		t.Fatalf("got %q items=%v verdicts=%v", o.Unparsed, o.Items, o.Verdicts)
	}
}

// ID を書き忘れた項目を前の項目の続きにすると、項目が 1 件減ったことに誰も気づけない。
func TestParseDoesNotSwallowAnItemWithoutID(t *testing.T) {
	const lost = "- src/b.go:9 / 閉じ忘れ / P1 / 指摘 / 失敗したとき"
	o := Parse("s1", round("- [s1-1] src/a.go:3 / x / P2 / 指摘 / y\n  - 直し方の候補 / P2 の中では先\n"+lost+"\n  続き\n- [s1-2] src/a.go:5 / z / P2 / 指摘 / w", "なし"))
	if !slices.Equal(o.Unparsed, []string{lost, "続き"}) || len(o.Items) != 2 || o.Items[0].Body != "y\n- 直し方の候補 / P2 の中では先" {
		t.Fatalf("got %q items=%+v", o.Unparsed, o.Items)
	}
}

func TestParseFailedAndShapeless(t *testing.T) {
	for _, text := range []string{"", " \n", FailedText + "\nerror: x"} {
		if o := Parse("s1", text); !o.Failed || o.Shapeless {
			t.Errorf("%q: %+v", text, o)
		}
	}
	if o := Parse("s1", "指摘はありません。\n"); o.Failed || !o.Shapeless {
		t.Errorf("見出しの無い本文: %+v", o)
	}
}

// 前の周の出力を引用してから自分の節を書いた周では、後の節だけを読む。
func TestParseTakesLastSection(t *testing.T) {
	o := Parse("e1", round("- [s1-1] src/a.go:1 / 引用 / P1 / 指摘 / x", "- [s1-9] 却下 / src/a.go:1")+round("なし", "- [s1-1] 確定 / src/a.go:1"))
	if len(o.Items) != 0 || len(o.Verdicts) != 1 || o.Verdicts[0].ID != "s1-1" {
		t.Fatalf("items=%v verdicts=%v", o.Items, o.Verdicts)
	}
}

// 下書きの節と清書の節に同じ見出しを付けた周では、清書に無い自分の項目を読み取れなかった行に出す。
func TestParseKeepsOwnItemsOfTheReplacedSection(t *testing.T) {
	const quoted, both, lost = "- [s2-1] a.go:1 / 引用 / P1 / 指摘 / x", "- [s1-1] a.go:2 / 両方 / P1 / 指摘 / x", "[s1-2] a.go:3 / 下書きだけ / P1 / 指摘 / x"
	const noID = "- a.go:4 / ID の無い下書き / P1 / 指摘 / x"
	o := Parse("s1", round("下書き:\n"+quoted+"\n"+both+"\n"+noID+"\n- "+lost, "なし")+round(both, "なし"))
	if len(o.Items) != 1 || !slices.Equal(o.Unparsed, []string{noID, lost}) {
		t.Fatalf("items=%+v unparsed=%q", o.Items, o.Unparsed)
	}
}

// コードブロックの中の `# …` で節を終わらせると、その後の項目が全部消える。
func TestParseFenceDoesNotEndSection(t *testing.T) {
	items := "- [s1-1] src/a.sh:1 / x / P1 / 指摘 / 次で落ちる\n```sh\n# 再現\nfoo\n```\n- [s1-2] src/a.sh:2 / y / P2 / 指摘 / z"
	o := Parse("s1", round(items, "なし"))
	if len(o.Items) != 2 || !strings.Contains(o.Items[0].Body, "# 再現\nfoo") {
		t.Fatalf("%+v", o.Items)
	}
	if o := Parse("s1", "```\n"+round(items, "なし")+"```\n"); len(o.Items) != 2 {
		t.Fatalf("全体を囲った出力: %+v", o.Items)
	}
}

// 節の中の小見出しは節を終わらせず、知らない見出しは終わらせる。
func TestParseHeadingDepth(t *testing.T) {
	text := "### 新しい項目\n#### P1\n- [s1-1] a.go:1 / x / P1 / 指摘 / y\n### 補足\n- [s1-2] a.go:2 / x / P1 / 指摘 / y\n"
	if o := Parse("s1", text); len(o.Items) != 1 || o.Items[0].Body != "y" {
		t.Fatalf("%+v", o.Items)
	}
}

// 周が読んだ worktree は後で消えるので、そこを指す絶対パスとリンクは相対パスに直す。
func TestParseRelativizesWorktreePaths(t *testing.T) {
	item := "- [s1-1] [a.go:3](/work/src/pkg/a.go:3) / [`b.go`](/work/src/pkg/b.go) も / P1 / 指摘 / /work/src/pkg/c.go:1 と [仕様](https://example.com/x) と /else/d.go:2"
	o := Parse("s1", round(item, "なし"), "/work/src/", "")
	want := Item{ID: "s1-1", Round: "s1", Loc: "pkg/a.go:3", Title: "pkg/b.go も", Severity: "P1", Status: Reported,
		Body: "pkg/c.go:1 と [仕様](https://example.com/x) と /else/d.go:2"}
	if len(o.Items) != 1 || o.Items[0] != want {
		t.Fatalf("got %+v\nwant %+v", o.Items, want)
	}
	// worktree が checkout の中にあるとき
	o = Parse("s1", round("- [s1-1] /repo/tmp/x/src/a.go:3 / /repo/b.go / P1 / 指摘 / x", "なし"), "/repo", "/repo/tmp/x/src")
	if it := o.Items[0]; it.Loc != "a.go:3" || it.Title != "b.go" {
		t.Fatalf("%+v", it)
	}
}

func TestHasFileLine(t *testing.T) {
	for s, want := range map[string]bool{
		"`tree.go:98-100` が防ぐ": true, "README `:11`": false, "README.md:11": true, "Makefile:3": true, "_zshrc:12": true, ".gitignore:2": true,
		"bin/land:40": true, "src/a.go#L10": true, "12:30 に実行": false, "localhost:8080": false, "https://example.com/a": false, "起こらない": false,
	} {
		if got := HasFileLine(s); got != want {
			t.Errorf("%q: got %v want %v", s, got, want)
		}
	}
}

func TestItemFile(t *testing.T) {
	for loc, want := range map[string]string{
		"src/a.go:12-16,23-27":  "src/a.go",
		"src/a.go:3、src/b.go:4": "src/a.go",
		"Makefile:10":           "Makefile",
		"bin/tool#L3":           "bin/tool",
		"README.md":             "README.md",
		"呼び出し元の全部":              "",
		"12:30 の実行":             "",
	} {
		if got := (Item{Loc: loc}).File(); got != want {
			t.Errorf("%q: got %q want %q", loc, got, want)
		}
	}
}
