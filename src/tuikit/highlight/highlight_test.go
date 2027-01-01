package highlight

import (
	"errors"
	"fmt"
	"github.com/alecthomas/chroma/v2"
	"github.com/alecthomas/chroma/v2/lexers"
	"github.com/alecthomas/chroma/v2/styles"
	"github.com/charmbracelet/x/ansi"
	"strings"
	"testing"
	"time"

	"github.com/jiikko/dotfiles/src/tuikit/sgr"
)

// 配色の写しは chroma の同梱の gruvbox とずれない (chroma を上げて配色が変わったら、ここで気づく)。
func TestStyleMatchesBundledGruvbox(t *testing.T) {
	bundled := styles.Get("gruvbox")
	if bundled.Name != "gruvbox" {
		t.Fatalf("前提: chroma に gruvbox が無い (%s)", bundled.Name)
	}
	for tt := range chroma.StandardTypes {
		if got, want := hlStyle.Get(tt), bundled.Get(tt); got != want {
			t.Errorf("%s = %v, 同梱は %v", tt, got, want)
		}
	}
}

func TestDiffStructure(t *testing.T) {
	in := []string{
		"commit deadbeef",
		"    subject line",
		" a.go | 2 +-",
		"diff --git a/a.go b/a.go",
		"index 123..456 100644",
		"--- a/a.go",
		"+++ b/a.go",
		"@@ -1,2 +1,2 @@ func main",
		" var x = 1",
		"+return fmt.Sprintf(\"%d\", x)",
		"-return x",
	}
	out := Diff(in)
	if len(out) != len(in) {
		t.Fatalf("行数が変わった: %d -> %d", len(in), len(out))
	}
	if !strings.HasPrefix(out[0], sgr.Yellow) {
		t.Errorf("commit 行が黄色でない: %q", out[0])
	}
	if out[1] != in[1] || out[2] != in[2] {
		t.Errorf("メッセージ/stat 行は素のままのはず: %q %q", out[1], out[2])
	}
	if !strings.HasPrefix(out[7], sgr.Cyan) {
		t.Errorf("hunk 行がシアンでない: %q", out[7])
	}
	if !strings.HasPrefix(out[9], sgr.Green+"+") {
		t.Errorf("追加行の記号が緑でない: %q", out[9])
	}
	if !strings.HasPrefix(out[10], sgr.Red+"-") {
		t.Errorf("削除行の記号が赤でない: %q", out[10])
	}
	// .go の lexer が効いてコード部分に SGR (256色 fg) が入る
	if !strings.Contains(out[9], "\x1b[38;5;") {
		t.Errorf("Go コードにシンタックスハイライトが入っていない: %q", out[9])
	}
}

func TestDiffUnknownLanguagePassesThrough(t *testing.T) {
	in := []string{
		"diff --git a/data.unknownext b/data.unknownext",
		"+++ b/data.unknownext",
		"@@ -0,0 +1 @@",
		"+opaque payload line",
	}
	out := Diff(in)
	want := sgr.Green + "+" + sgr.Reset + "opaque payload line"
	if out[3] != want {
		t.Errorf("言語不明は記号色のみのはず: %q; want %q", out[3], want)
	}
}

// BenchmarkDiff は maxDiffLines 相当 (diff popup の production 上限) の
// ハイライト所要時間を測る。固定 5s の wall-clock を assert する Test にしない:
// 共有 CI runner (ubuntu-slim) の速度ムラで chroma が 5s を超え頻繁に flake した
// (2026-07-21: 実測 10.36s で fail)。固定 wall-clock は shared runner で構造的に flaky
// なので Benchmark へ移し、CI の go test ./... では走らせない (perf を見たいときは
// go test -bench=Diff ./highlight/ で測る)。production の暴走ガードは LoadCommitDiff の
// maxDiffLines 上限が担うため、CI での wall-clock ゲートは不要。
func BenchmarkDiff(b *testing.B) {
	lines := []string{"diff --git a/a.go b/a.go", "+++ b/a.go", "@@ -1 +1 @@"}
	for range 5000 { // glogx の maxDiffLines (diff の板の上限)
		lines = append(lines, `+func f(x int) string { return fmt.Sprintf("%d", x) } // comment`)
	}
	b.ResetTimer()
	for range b.N {
		Diff(lines)
	}
}

// セルフレビューで検出した実バグの回帰ガード: hunk 内の "+++" / "---" 始まりコード行
// (先頭 ++ / -- の行の追加/削除) をファイルヘッダーと誤分類しないこと。誤分類すると
// ± マーカーを失う上、偽パスで lexer が潰れ以降のハイライトが消える。
func TestDiffHunkContentNotHeader(t *testing.T) {
	in := []string{
		"diff --git a/a.go b/a.go",
		"+++ b/a.go",
		"@@ -1,2 +1,2 @@",
		"--- decrement twice",
		"+++ increment twice",
		"+var x = 1", // lexer が生きていることの確認用
	}
	out := Diff(in)
	if !strings.HasPrefix(out[3], sgr.Red+"-") {
		t.Errorf("hunk 内の --- 始まり削除行がヘッダー扱い: %q", out[3])
	}
	if !strings.HasPrefix(out[4], sgr.Green+"+") {
		t.Errorf("hunk 内の +++ 始まり追加行がヘッダー扱い: %q", out[4])
	}
	if !strings.Contains(out[5], "\x1b[38;5;") {
		t.Errorf("偽パスで lexer が潰れて以降のハイライトが消えている: %q", out[5])
	}
}

// 複数ファイルのコミット: 2 つ目の diff --git で lexer と hunk 状態がリセットされること。
func TestDiffMultiFileResetsState(t *testing.T) {
	in := []string{
		"diff --git a/a.go b/a.go",
		"+++ b/a.go",
		"@@ -1 +1 @@",
		"+var x = 1",
		"diff --git a/data.unknownext b/data.unknownext",
		"+++ b/data.unknownext",
		"@@ -1 +1 @@",
		"+var x = 1",
	}
	out := Diff(in)
	if !strings.Contains(out[3], "\x1b[38;5;") {
		t.Errorf("1 つ目のファイル (.go) がハイライトされていない: %q", out[3])
	}
	if strings.Contains(out[7], "\x1b[38;5;") {
		t.Errorf("2 つ目のファイル (言語不明) に前ファイルの lexer が残っている: %q", out[7])
	}
	if !strings.HasPrefix(out[5], sgr.Bold) {
		t.Errorf("2 つ目の +++ がヘッダー扱いされていない (inHunk リセット漏れ): %q", out[5])
	}
}

func TestForPath(t *testing.T) {
	hl := ForPath("/x/y/main.go", "")
	if hl == nil {
		t.Fatal("main.go の lexer が選ばれない")
	}
	if got := hl("func f() {}"); !strings.Contains(got, "\x1b[") || ansi.Strip(got) != "func f() {}" {
		t.Fatalf("色付け = %q", got)
	}
	if ForPath("/x/no-such-kind.zzzq", "") != nil {
		t.Fatal("知らない拡張子で lexer が選ばれた")
	}
}

// 拡張子の無い script は 1 行目の shebang の interpreter で言語を選ぶ (env 越し・版の数字・option・chroma に無い名前の対応表)
func TestForPathFallsBackToShebang(t *testing.T) {
	for _, c := range []struct{ line, want string }{
		{"#!/usr/bin/env bash", "Bash"},
		{"#!/bin/zsh -f", "Bash"},
		{"#!/usr/bin/env -S LANG=C python3 -u", "Python"},
		{"#!/usr/local/bin/python3.11", "Python"},
		{"#!/usr/bin/env node", "JavaScript"},
		{"#!/usr/bin/env ruby", "Ruby"},
	} {
		lex := shebangLexer(c.line)
		if lex == nil || lex.Config().Name != c.want {
			got := "<nil>"
			if lex != nil {
				got = lex.Config().Name
			}
			t.Fatalf("%q: got %s, want %s", c.line, got, c.want)
		}
		if ForPath("/x/bin/tool", c.line) == nil {
			t.Fatalf("%q: 拡張子の無い名前で色付けの関数が返らない", c.line)
		}
	}
	for _, line := range []string{"", "echo hi", "#!", "#!/usr/bin/env", "#!/usr/bin/env -S"} {
		if lex := shebangLexer(line); lex != nil {
			t.Fatalf("%q: 言語を選んでしまった: %s", line, lex.Config().Name)
		}
	}
	// 名前で決まるときは shebang より名前を優先する (.go のファイルの 1 行目が #! でも Go)
	if hl := ForPath("/x/main.go", "#!/usr/bin/env bash"); hl == nil || !strings.Contains(hl("package main"), "\x1b[") {
		t.Fatal("名前で決まる言語を shebang で上書きした / 色が付かない")
	}
}

// Lang は行ごとに呼ばれるので、言語の lexer を引く (知らない言語では全 lexer のファイル名の型と照合する) のは 1 言語に 1 回だけ。
func TestLangLooksUpLexerOncePerLanguage(t *testing.T) {
	orig := lookupLexer
	langLexers.Clear()
	t.Cleanup(func() { lookupLexer = orig; langLexers.Clear() })
	calls := map[string]int{}
	lookupLexer = func(name string) chroma.Lexer { calls[name]++; return orig(name) }

	for range 3 {
		if got := Lang("no-such-language", "x = 1"); got != "x = 1" {
			t.Fatalf("知らない言語の行が変わった: %q", got)
		}
		if got := Lang("go", "var x = 1"); !strings.Contains(got, "\x1b[") {
			t.Fatalf("go の行に色が付かない: %q", got)
		}
	}
	if calls["no-such-language"] != 1 || calls["go"] != 1 {
		t.Fatalf("lexer を引いた回数 = %v, どちらも 1 回のはず", calls)
	}
}

// 終わらない lexer でも戻り、行は素のまま出る。戻らない退行はこのテストの時間切れとして出る。
func TestLangReturnsWhenLexerNeverEnds(t *testing.T) {
	for _, lang := range []string{"jungle", "jsonata"} {
		const code = "x = 1 /* y"
		done := make(chan string, 1)
		go func() { done <- Lang(lang, code) }()
		select {
		case got := <-done:
			if got != code {
				t.Errorf("%s: 素のまま出ていない: %.80q", lang, got)
			}
		case <-time.After(10 * time.Second): // hang guard
			t.Fatalf("%s: 色付けが戻らない", lang)
		}
	}
}

// lexer が panic する行も素のまま出る。
func TestLangSurvivesLexerPanic(t *testing.T) {
	for lang, code := range map[string]string{"yang": "/* a /* b", "spade": "fn f<'a>(x: &'a T)"} {
		if got := Lang(lang, code); got != code {
			t.Errorf("%s: 素のまま出ていない: %q", lang, got)
		}
	}
}

type failingLexer struct{ chroma.Lexer }

func (failingLexer) Tokenise(*chroma.TokeniseOptions, string) (chroma.Iterator, error) {
	return nil, errors.New("失敗")
}

// 色付けを諦めた行は、言語と原因を知らせる。
func TestFailureIsReported(t *testing.T) {
	var got []string
	SetFailure(func(lang string, cause any) { got = append(got, lang+"/"+fmt.Sprintf("%T", cause)) })
	t.Cleanup(func() { SetFailure(nil) })
	Lang("go", "x := 1")
	Lang("yang", "/* a /* b")
	Lang("jungle", "x = 1 /* y")
	codeLine(failingLexer{lexers.Get("go")}, "x := 1")
	if len(got) != 3 || got[0] != "YANG/string" || got[1] != "Jungle/highlight.errEndless" || got[2] != "Go/*errors.errorString" {
		t.Errorf("知らせ = %q", got)
	}
}
