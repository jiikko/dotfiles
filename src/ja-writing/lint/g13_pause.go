package lint

import (
	"slices"
	"strconv"
	"strings"

	"ja-writing/lint/pausecomma"
)

// G13 読点 (pause_comma。本家 yomiyasu_lint.py の _pause_comma_* と lint_text の当て方)。当て方の中身は lint/pausecomma。
// G17 (slide_comma) が候補の Objects と Heads を読む。

// g13State は G13 が文書の中で持つ状態。lines は段落と箇条書きの項目ごとに行をつないで当てた結果 (本家の pause_lines)。
// 文書で初めて当てる行で 1 回だけ作る (作ったかは built で持つ。当たりの無い文書でも表は作り直さない)。
type g13State struct {
	built bool
	lines map[int][]pausecomma.Hit
}

const pauseCommaMessageTail = "のすぐあとに読点があります（%s）。間を作るだけの読点はAIの文章らしく見えます。次のときは読点を残してください。読点のすぐあとに別の主語や主題が来るとき、長い条件や場面の枠を区切るとき、語を並べているとき、外すと語がつながったり掛かり先が変わったりするときです。小説や随筆で書き手が間として置いた読点も残してかまいません。それ以外は読点だけを外し、語順と述語は変えないでください。"

// pauseFrameNote は文頭の場面の枠のあとの句が長い行で、message の最後に足す文 (本家の _PAUSE_FRAME_NOTE)。
const pauseFrameNote = "文頭の場面の枠（「この記事では、」など）のあとの句が長く、読点を外すと区切りが見えにくくなるなら残してかまいません。"

// g13PauseComma は地の文の行ごと。pause_comma を当てる種類のとき (種類を指定しないときを含む) だけ当てる。
func (s *lintState) g13PauseComma(r *rowCtx) {
	if !ruleApplies("pause_comma", s.docTypeName()) {
		return
	}
	objects := s.docTypeName() != "essay"
	if !s.g13.built {
		s.g13.lines = pausecomma.LineHits(s.an, s.doc.proseVisibleText, objects)
		s.g13.built = true
	}
	hits, ok := s.g13.lines[r.lineNo]
	if !ok {
		hits = pausecomma.Fallback(r.plainText, objects)
	}
	if len(hits) == 0 {
		return
	}
	var phrases strings.Builder
	for _, h := range hits[:min(3, len(hits))] {
		phrases.WriteString("「" + h.Phrase + h.Chunk + "、」")
	}
	if len(hits) > 3 {
		phrases.WriteString("ほか" + strconv.Itoa(len(hits)-3) + "か所")
	}
	objectWords := []string{}
	for _, h := range hits {
		if h.Chunk == "を" {
			objectWords = append(objectWords, h.Phrase+"を")
		}
	}
	where := "短い主語や主題"
	if len(objectWords) > 0 {
		where = "短い主語や主題、目的語"
	}
	message := where + strings.Replace(pauseCommaMessageTail, "%s", phrases.String(), 1)
	if slices.ContainsFunc(hits, func(h pausecomma.Hit) bool { return h.Framed }) {
		message += pauseFrameNote
	}
	f := newFinding("pause_comma", r.lineNo, "info", message, r.stripped)
	f.Objects = objectWords
	f.Heads = len(objectWords) < len(hits)
	s.add(f)
}
