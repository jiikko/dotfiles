package ledger

import (
	"path"
	"regexp"
	"slices"
	"strings"
)

// Coverage は変更したファイル 1 つの、周ごとの「見た範囲」。
type Coverage struct {
	Path   string
	ReadBy []string // 読んだ周
	Unread []string // 読んでいないか、一部だけ読んだと書いた周の行 (「s1: …」)
	Partly bool     // どれかの周が一部だけ読んだ
}

// 「候補なし (読めない行が残ることを確かめた)」のように、対象の動作を言う文には当てない。
var (
	unreadRe    = regexp.MustCompile(`未読|(?:読(?:めて|んで)い?|読め)(?:ない|なかった|ません(?:でした)?)\s*(?:$|[)）。、(（/])|一部(?:だけ|のみ|しか)\s*読|読み切れ(?:な|て)|途中まで(?:しか|だけ)?\s*読(?:んだ|め|了)`)
	partlyRe    = regexp.MustCompile(`一部(?:は|が|だけ|のみ|しか)?\s*(?:未読|読)|読み切れ|途中まで`)
	notUnreadRe = regexp.MustCompile(`未読(?:の?ファイル)?\s*(?:は|が|[:：])?\s*(?:なし|無し|ない|無い|0)`)
)

// CoverageOf は files の 1 つずつについて、どの周が読んだかを「見た範囲」の行から集める。
// どの行にも出てこないファイルは、読んでいないものとして扱う (書き漏らしと読み漏らしは区別できない)。
func CoverageOf(files []string, outs []Output, notReaders []string) []Coverage {
	skip := map[string]bool{}
	for _, r := range notReaders {
		skip[r] = true
	}
	cov := make([]Coverage, len(files))
	for i, f := range files {
		cov[i].Path = f
	}
	base := map[string]int{}
	for _, f := range files {
		base[path.Base(f)]++
	}
	for _, o := range outs {
		if o.Failed || skip[o.Round] {
			continue
		}
		read := map[int]bool{}
		for _, line := range o.Seen {
			unread := unreadRe.MatchString(line) && !notUnreadRe.MatchString(line)
			for _, i := range mentioned(line, files, base) {
				if unread {
					cov[i].Unread = append(cov[i].Unread, o.Round+": "+strings.TrimSpace(line))
					cov[i].Partly = cov[i].Partly || partlyRe.MatchString(line)
				} else if !read[i] {
					read[i] = true
					cov[i].ReadBy = append(cov[i].ReadBy, o.Round)
				}
			}
		}
	}
	return cov
}

// mentioned は line が名指ししているファイルの番号。フルパス → ほかと重ならないファイル名 → 「dir/ の全部」の順に探す
// (フルパスで書いてある行の説明の中のファイル名は数えない)。
func mentioned(line string, files []string, base map[string]int) []int {
	pick := func(match func(f string) bool) []int {
		var out []int
		for i, f := range files {
			if match(f) {
				out = append(out, i)
			}
		}
		return out
	}
	if full := pick(func(f string) bool { return containsPath(line, f) }); len(full) > 0 {
		return full
	}
	if byName := pick(func(f string) bool { b := path.Base(f); return base[b] == 1 && containsPath(line, b) }); len(byName) > 0 {
		return byName
	}
	var dirs []string
	for _, m := range dirRe.FindAllStringSubmatch(line, -1) {
		dirs = append(dirs, strings.TrimPrefix(m[1], "./"))
	}
	return pick(func(f string) bool {
		return slices.ContainsFunc(dirs, func(d string) bool { return strings.HasPrefix(f, d) })
	})
}

// dirRe は「dir/」「dir/*.go」「dir/**」の dir の部分。
var dirRe = regexp.MustCompile("((?:[^\\s`|()（）「」、,:：*]+/)+)(?:[*`\\s、,:：）)]|$)")

// containsPath は line が p を 1 つのパスとして含むか (ほかのパスの一部として現れるものは数えない)。
func containsPath(line, p string) bool {
	for from := 0; ; {
		i := strings.Index(line[from:], p)
		if i < 0 {
			return false
		}
		start := from + i
		end := start + len(p)
		before := strings.TrimSuffix(line[:start], "./")
		if !endsInPath(before) && !continuesPath(line[end:]) {
			return true
		}
		from = end
	}
}

func isPathByte(c byte) bool {
	return c == '_' || c == '-' || c == '/' || '0' <= c && c <= '9' || 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z'
}

func endsInPath(s string) bool { return s != "" && (isPathByte(s[len(s)-1]) || s[len(s)-1] == '.') }

// continuesPath は、文の終わりのピリオドをパスの続き (拡張子) と区別する。
func continuesPath(s string) bool {
	return s != "" && (isPathByte(s[0]) || s[0] == '.' && len(s) > 1 && isPathByte(s[1]))
}

// Blank は、周が変更したファイルを 1 つも読まずに終わったか。codex がコマンドを実行できないと、
// rc=0 のまま「全部未読」とだけ書いた本文が返る。
func Blank(o Output, files []string) bool {
	if o.Failed || len(o.Items) > 0 || len(files) == 0 {
		return o.Failed
	}
	for _, c := range CoverageOf(files, []Output{o}, nil) {
		if len(c.ReadBy) > 0 || c.Partly {
			return false
		}
	}
	return true
}
