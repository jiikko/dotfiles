package diff

import (
	"slices"
	"strings"

	"ja-writing/internal/pyre"
	"ja-writing/internal/pystr"
	"ja-writing/internal/pyunicode"
)

// 依頼の言い直し (本家の _request_*)。問いの形の依頼をそのまま依頼の文に言い直した組と、依頼の言い方だけを替えて依頼を続けている組を、
// 問いの変化にも、依頼・決まりの印の変化にもしない。

const requestKind = "依頼・決まり"

var (
	requestQuestion = pyre.NewLazy(`(?:(?:いただけ|頂け|もらえ|くれ)(?:ます|ません)|お願い(?:でき|いたせ)(?:ます|ません))(?:でしょう)?か[。？?]*[」』）)]*$`, 0)
	// 頼む内容を打ち消した依頼の語 (しないでください、ご遠慮ください、お控えください、禁止)。字の並びで見るので、予定の意味の「本番を控え、」も禁止に読む (候補を出す側)
	requestProhibit    = pyre.NewLazy(`(?<!遠慮し)(?<!遠慮なさら)ないで(?:くださ|下さ|ほしい|欲しい|いただ|頂|もら)|ご?遠慮(?!なく|なさら|なし|せず|しな)|(?:を|は|も)控え(?![めの室]|た(?:今|現在|時期|段階|この|皆|みな|方々|人|選手))|控えた(?:うえ|上で|ほう|方が)|控え(?:て(?:くださ|下さ|いただ|頂|ほしい|欲しい|もら)|くださ|下さ|いただ|頂|願|るよう|ましょう|のほど|をお願い|ますよう|るべき|ることを|の(?:上|うえ))|ないよう(?:に)?[、，]?(?:くれぐれも|十分に?|充分に?)?(?:お願い|ご協力|協力|ご配慮|配慮|ご注意|注意|ご留意|留意|お気を(?:付|つ)け|気を(?:付|つ)け|して(?:くださ|下さ|いただ|頂|ほしい|欲しい|もら)|くださ|下さ|願|いただ|頂)|(?:て|で)は(?:いけ|なら|なり)|禁止(?!事項)|おやめ|やめて`, 0)
	requestOnegaiAdded = pyre.NewLazy(`お願いしたい`, 0)
	requestOnegaiKept  = pyre.NewLazy(`(?<!よろしく)(?<!宜しく)お願い(?!し(?:まし)?た(?!い)|して(?:おき|あり|いまし|いた|おりまし|おった|きまし|きた(?![いく])|みまし|みた(?![いく]))|済|され|すること(?:は|も)(?:な|あり))`, 0)
	// 依頼を続けている文の手がかり
	requestStill = pyre.NewLazy(`お願い(?!し(?:まし)?た(?!い)|して(?:おき|あり|いまし|いた|おりまし|おった|きまし|きた(?![いく])|みまし|みた(?![いく]))|済|され|すること(?:は|も)(?:な|あり)|(?:いた|致)しまし|申し上げまし|させていただきまし|でし|を受け|の件)|お待ち(?!して(?:おりまし|いまし|い?た(?!だ))|しまし|かね|の(?:方|間)|いただ(?:きまし|いた)|申し上げておりまし)|(?:いただき|頂き|賜り|くださいます|下さいます)(?:ます)?よう|(?<![こ偽身])のほど|の程(?!度)|(?:いただけ|頂け)れば(?:と(?:存じ|思)|[、，]?幸)|賜りたく`, 0)
	// 3.2.0 で依頼を表す語にした言い方。この言い方だけの増減は、3.1.0 と同じ動きにする
	requestNewMark = pyre.NewLazy(`(?:いただけ|頂け|もらえ)(?:ますと|ましたら|ると|れば|たら)|お願い(?:したい|でき(?:れば|ますと|ましたら))`, 0)
)

// requestRestated は元の文が問いの形の依頼で、後の文が問いでなく、依頼・決まりの印を持つか。片方の文だけが頼む内容を打ち消した依頼なら偽
// (送っていただけますか → 送らないでください)。
func requestRestated(old, new string) bool {
	return requestQuestion.MustSearch(pystr.RStrip(old)) && !isQuestion(new) &&
		slices.ContainsFunc(markPositions(new), func(m typeMark) bool { return m.kind == requestKind }) &&
		requestProhibitsUnshared(new, old) == requestProhibitsUnshared(old, new)
}

// requestProhibitsUnshared は text の頼む内容を打ち消した依頼の語のうち、前の 3 字ごと other にないものがあるか。
func requestProhibitsUnshared(text, other string) bool {
	rs := pyunicode.Runes(text)
	return slices.ContainsFunc(mustFinditer(requestProhibit, pyre.NewText(text), 0, pyre.NoEnd), func(m *pyre.Match) bool {
		return !strings.Contains(other, runeSlice(rs, max(0, m.Start(0)-3), m.End(0)))
	})
}

func allHits(hits []string, l *pyre.Lazy) bool {
	return len(hits) > 0 && !slices.ContainsFunc(hits, func(h string) bool { return !l.MustSearch(h) })
}

// onlyRequest は印の変化が 依頼・決まり だけなら、その当たりを返す。
func onlyRequest(items []KindHits) ([]string, bool) {
	if len(items) != 1 || items[0].Kind != requestKind {
		return nil, false
	}
	return items[0].Hits, true
}

// requestKeptMark は文の種類を表す語の変化が、依頼を言い直しただけのものか (本家の _request_restated_mark・_request_onegai_kept_mark・_request_closing_kept_mark のどれか)。
func requestKeptMark(c TypeChange) bool {
	lost, onlyLost := onlyRequest(c.Lost)
	added, onlyAdded := onlyRequest(c.Added)
	switch {
	case onlyLost && len(c.Added) == 0:
		return (allHits(lost, requestOnegaiAdded) && requestOnegaiKept.MustSearch(c.Rewrite)) || (allHits(lost, requestNewMark) && requestStill.MustSearch(c.Rewrite))
	case onlyAdded && len(c.Lost) == 0:
		return requestRestated(c.Orig, c.Rewrite) || (allHits(added, requestNewMark) && requestStill.MustSearch(c.Orig))
	}
	return false
}
