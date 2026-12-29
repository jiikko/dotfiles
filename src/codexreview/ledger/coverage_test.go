package ledger

import (
	"slices"
	"strings"
	"testing"
)

func seen(name string, lines ...string) Output {
	return Parse(name, "### 新しい項目\nなし\n### 見た範囲\n"+strings.Join(lines, "\n")+"\n")
}

func TestCoverageOf(t *testing.T) {
	files := []string{"src/a/main.go", "src/b/main.go", "src/b/tool.go", "docs/x.md", "docs/設計 メモ.md"}
	for _, c := range []struct {
		name  string
		lines []string
		want  []string // 読んだファイル
	}{
		{"表", []string{"| ファイル | 結果 |", "|---|---|", "| `src/a/main.go` | 指摘 1 件 |"}, []string{"src/a/main.go"}},
		{"行番号つき", []string{"- src/a/main.go:11: 候補なし"}, []string{"src/a/main.go"}},
		{"ほかと重ならないファイル名", []string{"- tool.go: 候補なし", "- main.go: 候補なし"}, []string{"src/b/tool.go"}},
		{"説明の中のファイル名は数えない", []string{"- src/a/main.go: 指摘 1 件 (tool.go から呼ばれる)"}, []string{"src/a/main.go"}},
		{"dir の全部", []string{"- src/b/*.go: 候補なし"}, []string{"src/b/main.go", "src/b/tool.go"}},
		{"dir の名前だけ", []string{"- `src/a/`: 候補なし"}, []string{"src/a/main.go"}},
		{"空白のある名前", []string{"- docs/設計 メモ.md: 候補なし"}, []string{"docs/設計 メモ.md"}},
		{"ほかのパスの一部", []string{"- lib/src/a/main.go: 候補なし", "- src/a/main.go.bak: 候補なし", "- xtool.go と other/tool.go: 候補なし"}, nil},
		{"文の終わり", []string{"読んだのは ./src/a/main.go. と docs/x.md。"}, []string{"src/a/main.go", "docs/x.md"}},
		{"未読", []string{"- src/a/main.go: 未読 (時間切れ)", "- docs/x.md — 候補なし"}, []string{"docs/x.md"}},
		{"未読なし", []string{"- src/a/main.go: 指摘 1 件 / 未読なし"}, []string{"src/a/main.go"}},
		{"一部未読", []string{"- src/a/main.go: 一部未読 (後ろの 300 行)"}, nil},
		{"一部しか読めていない", []string{"- src/a/main.go: 一部しか読めていない"}, nil},
		{"途中まで", []string{"- src/a/main.go: 候補なし (途中まで読んだ)"}, nil},
		{"読めなかった", []string{"- src/a/main.go: 時間切れで読んでいません"}, nil},
		{"動作の説明", []string{"- src/a/main.go: 候補なし (読めない行が残ることを確かめた)"}, []string{"src/a/main.go"}},
		{"動作の説明 2", []string{"- src/a/main.go: 候補なし (読めなかったときの戻り値と、途中まで消えた後の状態)"}, []string{"src/a/main.go"}},
		{"全体の未読", []string{"対象全体: 未読（コマンドを実行できない）"}, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			var got []string
			for _, cov := range CoverageOf(files, []Output{seen("s1", c.lines...)}, nil) {
				if len(cov.ReadBy) > 0 {
					got = append(got, cov.Path)
				}
			}
			if !slices.Equal(got, c.want) {
				t.Fatalf("got %v want %v", got, c.want)
			}
		})
	}
}

func TestCoverageSkipsNotReaders(t *testing.T) {
	outs := []Output{seen("s1", "- a.go: 未読 (大きい)"), seen("m1", "- a.go: 変異を 2 つ当てた"), seen("s2", "- a.go: 候補なし")}
	c := CoverageOf([]string{"a.go"}, outs, []string{"m1"})[0]
	if !slices.Equal(c.ReadBy, []string{"s2"}) || !slices.Equal(c.Unread, []string{"s1: - a.go: 未読 (大きい)"}) {
		t.Fatalf("%+v", c)
	}
}

func TestPartlyReadFileIsAnnounced(t *testing.T) {
	files := []string{"a.go"}
	partly := seen("s1", "- a.go: 一部未読 (後ろの 300 行)")
	const alarm = "- 🚨 a.go: 全部を読んだ周が無い (s1: - a.go: 一部未読 (後ろの 300 行))"
	if md := Build(Input{Files: files, Outputs: []Output{partly}}).Markdown(true); !strings.Contains(md, alarm) {
		t.Errorf("台帳に %q が無い\n%s", alarm, md)
	}
	if md := Build(Input{Files: files, Outputs: []Output{partly, seen("s2", "- a.go: 候補なし")}}).Markdown(true); !strings.Contains(md, "- a.go: s2\n") {
		t.Errorf("s2 が全部を読んだのに、読んだと書いていない\n%s", md)
	}
}

func TestBlank(t *testing.T) {
	files := []string{"a.go"}
	for name, c := range map[string]struct {
		o    Output
		want bool
	}{
		"全部未読":         {seen("s1", "対象全体: 未読（読み取りコマンドが時間切れ）"), true},
		"読んだ":          {seen("s1", "- a.go: 候補なし"), false},
		"一部だけ読んだ":      {seen("s1", "- a.go: 一部未読 (後ろの 300 行)"), false},
		"一部の言い換え":      {seen("s1", "- a.go: 一部のみ未読", "- b.go: 一部は読めていない"), false},
		"見た範囲が書かれていない": {seen("s1", "なし"), true},
		"項目がある":        {Parse("s1", round(item("s1-1"), "なし")), false},
		"失敗":           {Parse("s1", ""), true},
	} {
		if got := Blank(c.o, files); got != c.want {
			t.Errorf("%s: got %v want %v", name, got, c.want)
		}
	}
}
