// Package highlight は diff とコードの行へシンタックスハイライト (chroma) を付ける。glogx の diff の板・
// treefiler のタイル・markdown のフェンスコード (github.com/jiikko/dotfiles/src/tuikit/markdown) が同じ色付けを使う
// (glogx の highlight.go から移した)。
//
// 方式: git は --color=never で受け、diff の構造色 (メタ行/hunk/追加/削除の記号) は
// 自前で付け、コード本文だけを chroma でファイル拡張子ベースにハイライトする。
// トークナイズは行単位 (複数行コメントなどの状態は行を跨いで持たない)。delta と同じ
// 割り切りで、行単位でも実用上の見た目は十分。
//
// 入力は使う側で無害化 (termsafe) してから渡す。ここは色を足すだけで、制御文字は落とさない。
package highlight

import (
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/alecthomas/chroma/v2"
	"github.com/alecthomas/chroma/v2/formatters"
	"github.com/alecthomas/chroma/v2/lexers"

	"github.com/jiikko/dotfiles/src/tuikit/sgr"
)

// 256色主環境 (docs/theme-colors.md) なので formatter は terminal256、スタイルは
// テーマの基調と同じ gruvbox。truecolor 端末でも 256 色出力は問題なく表示される。
var hlFormatter = formatters.Get("terminal256")

// hlStyle は chroma の同梱の gruvbox と同じ配色。
//
// 🚨 styles.Get("gruvbox") にしない。styles は import するだけで同梱の配色 74 個の XML を全部読む (Apple M3 Max で約 3ms)。
// tuikit を使う道具は、色付けをしない起動でも毎回それを待つ。
var hlStyle = chroma.MustNewStyle("gruvbox", chroma.StyleEntries{
	chroma.Background:          "noinherit #ebdbb2 bg:#282828",
	chroma.Keyword:             "noinherit #fe8019",
	chroma.KeywordType:         "noinherit #fabd2f",
	chroma.Name:                "#ebdbb2",
	chroma.NameAttribute:       "bold #b8bb26",
	chroma.NameBuiltin:         "#fabd2f",
	chroma.NameConstant:        "noinherit #d3869b",
	chroma.NameEntity:          "noinherit #fabd2f",
	chroma.NameException:       "noinherit #fb4934",
	chroma.NameFunction:        "#fabd2f",
	chroma.NameLabel:           "noinherit #fb4934",
	chroma.NameTag:             "noinherit #fb4934",
	chroma.NameNamespace:       "noinherit #b8bb26",
	chroma.NameVariable:        "noinherit #ebdbb2",
	chroma.LiteralString:       "noinherit #b8bb26",
	chroma.LiteralStringSymbol: "#83a598",
	chroma.LiteralNumber:       "noinherit #d3869b",
	chroma.LiteralNumberFloat:  "noinherit #d3869b",
	chroma.Operator:            "#fe8019",
	chroma.Comment:             "italic #928374",
	chroma.CommentPreproc:      "noinherit #8ec07c",
	chroma.Generic:             "#ebdbb2",
	chroma.GenericDeleted:      "noinherit #282828 bg:#fb4934",
	chroma.GenericEmph:         "underline #83a598",
	chroma.GenericError:        "bold bg:#fb4934",
	chroma.GenericHeading:      "bold #b8bb26",
	chroma.GenericInserted:     "noinherit #282828 bg:#b8bb26",
	chroma.GenericOutput:       "noinherit #504945",
	chroma.GenericPrompt:       "#ebdbb2",
	chroma.GenericStrong:       "#ebdbb2",
	chroma.GenericSubheading:   "bold #b8bb26",
	chroma.GenericTraceback:    "bold bg:#fb4934",
})

// Diff は git show / git diff (--color=never) の出力へ diff 構造色 + シンタックス
// ハイライトを付ける。失敗した行は素のまま返す (ハイライトは常に best-effort)。行数は変えない。
func Diff(lines []string) []string {
	out := make([]string, 0, len(lines))
	var lex chroma.Lexer // 現在のファイルの lexer (nil = 言語不明で素通し)
	inDiff := false      // 最初の "diff --git" 以降か (それ以前は commit ヘッダー/メッセージ)
	inHunk := false      // "@@" 以降のコード本文か。ヘッダー系の判定は hunk 外に限定する:
	// hunk 内の "+++ x" / "--- x" は「先頭が ++ / -- のコード行の追加/削除」であって
	// ファイルヘッダーではない (誤ってヘッダー扱いすると ± マーカーを失う上、
	// lexerForDiffPath が偽パスで lexer を潰し以降のハイライトが消える。セルフレビューで検出)
	for _, line := range lines {
		switch {
		case strings.HasPrefix(line, "diff --git"):
			inDiff = true
			inHunk = false
			lex = nil // 次の +++ で確定するまでリセット
			out = append(out, sgr.Bold+line+sgr.Reset)
		case inDiff && !inHunk && strings.HasPrefix(line, "+++ "):
			lex = lexerForDiffPath(strings.TrimPrefix(line, "+++ "))
			out = append(out, sgr.Bold+line+sgr.Reset)
		case inDiff && !inHunk && strings.HasPrefix(line, "--- "):
			out = append(out, sgr.Bold+line+sgr.Reset)
		case inDiff && strings.HasPrefix(line, "@@"):
			// hunk ヘッダー。"@@ ... @@ 関数名" の関数名部分も含めてまとめてシアン
			inHunk = true
			out = append(out, sgr.Cyan+line+sgr.Reset)
		case inDiff && !inHunk && (strings.HasPrefix(line, "index ") || strings.HasPrefix(line, "new file mode") ||
			strings.HasPrefix(line, "deleted file mode") || strings.HasPrefix(line, "old mode") ||
			strings.HasPrefix(line, "new mode") || strings.HasPrefix(line, "similarity index") ||
			strings.HasPrefix(line, "rename from") || strings.HasPrefix(line, "rename to") ||
			strings.HasPrefix(line, "Binary files")):
			out = append(out, sgr.Dim+line+sgr.Reset)
		case inDiff && strings.HasPrefix(line, "+"):
			out = append(out, sgr.Green+"+"+sgr.Reset+codeLine(lex, line[1:]))
		case inDiff && strings.HasPrefix(line, "-"):
			out = append(out, sgr.Red+"-"+sgr.Reset+codeLine(lex, line[1:]))
		case inDiff && strings.HasPrefix(line, " "):
			out = append(out, " "+codeLine(lex, line[1:]))
		case !inDiff && strings.HasPrefix(line, "commit "):
			out = append(out, sgr.Yellow+line+sgr.Reset)
		default:
			// commit メッセージ本文・--stat 部分・空行などは素のまま
			out = append(out, line)
		}
	}
	return out
}

// lexerForDiffPath は "+++ b/path/to/file" のパス部分から lexer を解決する。
// 見つからない言語は nil (素通し)。削除ファイルの "+++ /dev/null" も Match が nil を返すので
// 専用の分岐は置かない (置いても結果が変わらず、テストで観測できない)。空白等を含むパスは
// git が "b/pa th" と quote するため Match に失敗するが、その場合も素通しに
// 落ちるだけで害はない (unquote 対応は実需要が出たら)。
func lexerForDiffPath(path string) chroma.Lexer {
	return lexers.Match(strings.TrimPrefix(path, "b/"))
}

// Lang はフェンスの言語名 (sh / zsh / golang 等。エイリアスの解決は chroma の表に委ねる) でコード 1 行を色付けする。
// 未知の言語・空の言語名は素のまま返す。
func Lang(lang, code string) string {
	if lang == "" {
		return code
	}
	return codeLine(lexerForLang(lang), code)
}

// langLexers は言語名 → chroma.Lexer (知らない言語は nil) のメモ。
//
// Lang は行ごとに呼ばれるが、lexers.Get は名前と別名で決まらない言語だと、全 lexer のファイル名の型と照合する (1 回に約 4ms)。
// 知らない言語のフェンス (閉じ忘れで後ろの本文まで含む形もある) が、行数の分だけそれを払わないようにする。
// 鍵は開いた文書のフェンスの言語名だけなので、上限は置かない。lang は文書の部分文字列で、そのまま鍵にすると文書全体が残るので写す。
var langLexers sync.Map

// lookupLexer はテストが引いた回数を数える口。
var lookupLexer = lexers.Get

func lexerForLang(lang string) chroma.Lexer {
	if v, ok := langLexers.Load(lang); ok {
		lex, _ := v.(chroma.Lexer) // nil は「知らない言語」
		return lex
	}
	lex := lookupLexer(lang)
	langLexers.Store(strings.Clone(lang), lex)
	return lex
}

// ForPath はファイル名 (拡張子・名前) で言語を選び、コード 1 行を色付けする関数を返す。名前で決まらなければ、
// 1 行目 (firstLine) の shebang の interpreter で選ぶ (拡張子の無い script)。言語が分からなければ nil。
// 🚨 lexer の選択 (lexers.Match は全 lexer の名前の型と照合する) は行ごとに呼ぶと重いので、1 つのファイルで 1 回だけ選ぶ形にしている。
func ForPath(path, firstLine string) func(code string) string {
	lex := lexers.Match(filepath.Base(path))
	if lex == nil {
		lex = shebangLexer(firstLine)
	}
	if lex == nil {
		return nil
	}
	return func(code string) string { return codeLine(lex, code) }
}

// interpreterLexers は chroma の lexer の名前・別名と一致しない interpreter の名前 → lexer の名前
// (`lexers.Get("node")` などは nil。chroma v2.27.0 で実測)
var interpreterLexers = map[string]string{
	"node": "javascript", "nodejs": "javascript", "deno": "javascript", "bun": "javascript",
	"dash": "bash", "Rscript": "r", "tclsh": "tcl", "wish": "tcl", "expect": "tcl", "osascript": "applescript",
}

var interpreterVersion = regexp.MustCompile(`[0-9][0-9.]*$`)

// shebangLexer は `#!/usr/bin/env bash` / `#!/bin/zsh -f` / `#!/usr/bin/env -S python3 -u` の interpreter から lexer を選ぶ。
// 名前 → 版の数字を外した名前 (python3.11 → python) → 対応表の順に引き、決まらなければ chroma の内容の判定に任せる。
func shebangLexer(line string) chroma.Lexer {
	rest, ok := strings.CutPrefix(line, "#!")
	if !ok {
		return nil
	}
	fields := strings.Fields(rest)
	if len(fields) == 0 {
		return nil
	}
	name := filepath.Base(fields[0])
	if name == "env" {
		// env の後の option (-S など) と変数の代入 (LANG=C) を飛ばした最初の語が interpreter
		name = ""
		for _, field := range fields[1:] {
			if strings.HasPrefix(field, "-") || strings.Contains(field, "=") {
				continue
			}
			name = filepath.Base(strings.Trim(field, `"'`))
			break
		}
	}
	if name == "" {
		return nil
	}
	for _, candidate := range []string{name, interpreterVersion.ReplaceAllString(name, "")} {
		if alias, ok := interpreterLexers[candidate]; ok {
			candidate = alias
		}
		if candidate == "" {
			continue
		}
		if lex := lexers.Get(candidate); lex != nil {
			return lex
		}
	}
	return lexers.Analyse(line)
}

// hlEscCache はトークン種別 → ANSI エスケープ列 ("" = 装飾なし) のメモ。
//
// chroma の Format はスタイル→エスケープ表 (256 色の Lab 距離最近傍探索込み) を **呼び出しの
// たびに** 丸ごと再計算する。glogx は行単位で Format していたため 5000 行の diff で同じ表を
// 5000 回作り直し、プロファイルで CPU の ~3 割が findClosest に落ちていた (実測 2026-08-13)。
// スタイル (gruvbox) と formatter (terminal256) は固定なので、種別ごとの結果は不変 = メモ化
// できる。取り出しは Format をトークン 1 個で呼んで前置エスケープを切り出す形にし、fallback
// 連鎖 (SubCategory → Category → Text) や色写像のロジックを chroma 側と二重実装しない。
var hlEscCache sync.Map // chroma.TokenType -> string

// hlEscapeFor は種別 t の前置エスケープを返す。sentinel の \x01 は ANSI エスケープ列
// (ESC・数字・';'・'['・'m') に決して現れないため、出力の切り出しが誤爆しない。
func hlEscapeFor(t chroma.TokenType) string {
	if v, ok := hlEscCache.Load(t); ok {
		return v.(string)
	}
	esc := ""
	var b strings.Builder
	if err := hlFormatter.Format(&b, hlStyle, chroma.Literator(chroma.Token{Type: t, Value: "\x01"})); err == nil {
		if i := strings.IndexByte(b.String(), '\x01'); i > 0 {
			esc = b.String()[:i]
		}
	}
	hlEscCache.Store(t, esc)
	return esc
}

// codeLine はコード 1 行を chroma でハイライトする。lexer 不明・トークナイズ
// 失敗時は素のまま返す。
//
// トークンの整形は Format を使わず自前で行う (hlEscCache の doc)。出力形式は Format
// (terminal256) と同一: 装飾ありトークンは esc + 本文 + リセット、なしは素のまま。
// 入力は 1 行 (改行を含まない) なので、chroma が補う改行はトークン末尾にしか現れない。
// Format は改行の手前でリセットするため、末尾で改行を落としてから閉じれば等価になる。
// maxLineBytes を超える 1 行は色を付けずに素通しする。chroma の lexer は言語によって行の長さの 2 乗で伸びる
// (TypeScript の日本語 16,000 字で 5〜9 秒・80,000 字で 2 分)。呼び出し側 (treefiler のタイル) は UI の
// goroutine で呼ぶので、上限が無いと画面が固まる。上限ちょうどの 1 行の所要の実測 (M 系 Mac): makefile 57 ms (2 KiB で 166 ms・
// 4 KiB で 650 ms。いちばん遅い)・TypeScript / Python 10 ms 前後・ほかは数 ms。人が書く行は 1 KiB を超えないので、超える行
// (生成物・minify) は色を諦める。
const maxLineBytes = 1024

// failure は色付けを諦めたときの知らせ先 (SetFailure)。描画と裏の goroutine の両方から読む。
var failure atomic.Pointer[func(lang string, cause any)]

// SetFailure は、lexer の panic・字句解析の失敗・終わらない lexer で色なしにしたときに呼ぶ関数を決める (指定しなければ何もしない)。
// 正規表現の時間切れは知らせない: chroma v2.27.0 の matchRules が error を捨てて次の規則へ進むので、ここへ届かない。
// cause は recover した値か error で、error の文面はコードの中身を含みうる。そのままログに書かない。
// 描画の中から行ごとに呼ぶので、同じ失敗をまとめるのは受け取る側が行う。
func SetFailure(f func(lang string, cause any)) { failure.Store(&f) }

// errEndless は lexer が 1 行の長さに見合わない数のトークンを出したとき。
type errEndless struct{}

func (errEndless) Error() string { return "lexer が終わらない" }

func reportFailure(lex chroma.Lexer, cause any) {
	f := failure.Load()
	if f == nil || *f == nil {
		return
	}
	lang := ""
	if cfg := lex.Config(); cfg != nil {
		lang = cfg.Name
	}
	(*f)(lang, cause)
}

// 🚨 chroma の lexer は入力によって panic する (v2.27.0 の YANG の `/* a /* b`・Spade の `'a`。定義に無い状態へ移る)。
// 描画の中で落ちると画面ごと終わるので、受け止めて色なしで出す。
func codeLine(lex chroma.Lexer, code string) (out string) {
	defer func() {
		if v := recover(); v != nil {
			out = code
			reportFailure(lex, v)
		}
	}()
	if lex == nil || code == "" || len(code) > maxLineBytes {
		return code
	}
	it, err := lex.Tokenise(nil, code)
	if err != nil {
		reportFailure(lex, err)
		return code
	}
	var b strings.Builder
	b.Grow(len(code) * 2)
	// 1 行から出るトークンは行の長さを大きくは超えない。超えたら終わらない lexer とみなして素通しする: chroma v2.27.0 の
	// JSONata・Jungle (入力によっては SquidConf も) は、行の終わりで同じ位置に留まってトークンを出し続ける (呼び出し側は描画の中なので画面が固まる)。
	rest := 4*len(code) + 64
	for token := it(); token != chroma.EOF; token = it() {
		if rest--; rest < 0 {
			reportFailure(lex, errEndless{})
			return code
		}
		v := strings.TrimRight(token.Value, "\n")
		if v == "" {
			continue
		}
		if esc := hlEscapeFor(token.Type); esc != "" {
			b.WriteString(esc)
			b.WriteString(v)
			b.WriteString(sgr.Reset)
			continue
		}
		b.WriteString(v)
	}
	return b.String()
}
