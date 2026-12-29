package ledger

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// Input は台帳を組む材料。
type Input struct {
	// Outputs は周の出力。並びが周の順で、判定は後のものほど新しい
	Outputs []Output
	// Files は変更したファイル。空なら「見た範囲」を周ごとの行のまま出す
	Files []string
	// Verify は、実験で確かめていない項目に、それを挙げた周とは別の裏取りの周 (Verifiers) の判定を求めるか。
	// 「実験できず」も判定に数える: 回し直しても埋まらず、項目は「まだ確かめられていない」状態のまま、理由と一緒に台帳に残る
	Verify    bool
	Verifiers []string
	// Mutating は、実装をわざと壊してテストの不足を挙げる周の名前。不具合を探していないので、「見た範囲」で読んだ周に数えない。
	// 裏取りの周には渡していないので、判定も求めない
	Mutating []string
	// Blind は、ほかの周の出力を渡していない周の名前。ほかの周の項目を判定していたら、ID の取り違えとして採らない
	Blind []string
	// ReadOnly は、読むだけの周の名前。自分が挙げた項目を「確定 (実験)」と書いても、裏取りを求める
	ReadOnly []string
	// Design は設計の反証の周を合わせるとき。却下の根拠に、file:line のほか設計ドキュメントの節も認める
	Design bool
}

// Step は 1 つの周が項目に付けた状態。
type Step struct {
	Round    string
	Status   Status
	Evidence string
	Refused  string // 台帳の状態に採らなかった理由。採ったなら空
}

// Entry は台帳の 1 項目。
type Entry struct {
	Item
	Final      Status
	Rep        *Entry // Final が Duplicate のときの代表
	Dups       []*Entry
	Steps      []Step
	Split      bool // 周の間で確定と却下に割れた
	Unverified bool // 要るはずの裏取りの判定が無い
}

// Ledger は全部の周を合わせた結果。
type Ledger struct {
	Entries []*Entry
	Outside []Verdict // 今回の項目に無い ID への判定 (前の回の項目への判定)
	in      Input
}

// Build は周の出力を合わせる。
//
// 状態は最後に判定した周のものにする。例外は次のとおり:
//   - 「確定 (実験)」は、読んだだけの判定 (確定・却下・要確認) で上書きしない
//   - 「再現せず (実験)」と「実験できず」は状態を変えない (1 つの入力で壊せなかったことは、誤検出の証拠にならない)
//   - 「却下」は、根拠に file:line があるときだけ採る。「確定」は、根拠が書かれているときだけ採る
//   - 「重複」は、代表の項目が台帳にあるときだけ採る
//   - 裏取りの周の判定が無い項目は「要確認」にする
//
// 採らなかった判定も Steps に理由つきで残し、台帳に出す。
func Build(in Input) *Ledger {
	l := &Ledger{in: in}
	byID := map[string]*Entry{}
	for _, o := range in.Outputs {
		for _, it := range o.Items {
			l.addItem(byID, it)
		}
	}
	for _, o := range in.Outputs {
		for _, v := range o.Verdicts {
			e := byID[v.ID]
			if e == nil {
				l.Outside = append(l.Outside, v)
				continue
			}
			reason := ""
			if v.Round != e.Round && slices.Contains(in.Blind, v.Round) {
				reason = "この周には、ほかの周の項目を渡していない (ID の取り違え)"
			}
			e.judge(v, byID, in.Design, reason)
		}
	}
	for _, e := range l.Entries {
		l.decide(e)
	}
	l.groupDuplicates()
	return l
}

// addItem は項目を足す。ID は書き換えないが、別の周が同じ ID を挙げたら、後の方を「ID@周」にして両方残す。
// 前の周の項目を「新しい項目」に挙げ直しただけのもの (ID がその周の名前で始まらない) は、その項目への判定として扱う。
func (l *Ledger) addItem(byID map[string]*Entry, it Item) {
	if old := byID[it.ID]; old != nil {
		if !strings.HasPrefix(it.ID, it.Round+"-") {
			old.Steps = append(old.Steps, Step{Round: it.Round, Status: it.Status, Evidence: joinFields([]string{it.Loc, it.Title, it.Body})})
			return
		}
		it.ID += "@" + it.Round
		for n := 2; byID[it.ID] != nil; n++ {
			it.ID = fmt.Sprintf("%s#%d", strings.SplitN(it.ID, "#", 2)[0], n)
		}
	}
	e := &Entry{Item: it, Steps: []Step{{Round: it.Round, Status: it.Status, Evidence: it.Body}}}
	byID[it.ID] = e
	l.Entries = append(l.Entries, e)
}

var designRefRe = regexp.MustCompile(`§|「[^」]+」\s*の?節|節「|[^\s]\.md\b|の節`)

// judge は判定を 1 つ足す。refused が空でなければ、採らない判定として残す。
func (e *Entry) judge(v Verdict, byID map[string]*Entry, design bool, refused string) {
	st := Step{Round: v.Round, Status: v.Status, Evidence: v.Evidence, Refused: refused}
	if refused != "" {
		e.Steps = append(e.Steps, st)
		return
	}
	switch v.Status {
	case Rejected:
		if !HasFileLine(v.Evidence) && (!design || !designRefRe.MatchString(v.Evidence)) {
			st.Refused = "却下の根拠に file:line が無い"
		}
	case Duplicate:
		if rep := byID[v.Rep]; rep != nil {
			e.Rep = rep
		} else {
			st.Refused = "代表の項目 " + cmp.Or(v.Rep, "(ID なし)") + " が台帳に無い"
		}
	case Confirmed, Proven:
		if v.Evidence == "" {
			st.Refused = "根拠が書かれていない"
		}
	case Unknown, Reported, Suspected, Risk, NotReproduced, NotRun:
	}
	e.Steps = append(e.Steps, st)
}

// decide は e の Steps から最後の状態を決める。
func (l *Ledger) decide(e *Entry) {
	e.Final = Unknown
	proven, confirmed, rejected := false, false, false
	for i := range e.Steps {
		s := &e.Steps[i]
		if s.Refused != "" || s.Status == NotReproduced || s.Status == NotRun || s.Status == Unknown {
			continue
		}
		confirmed = confirmed || s.Status == Confirmed || s.Status == Proven
		rejected = rejected || s.Status == Rejected
		if proven && s.Status != Proven && s.Status != Duplicate {
			s.Refused = "読んだだけの判定では、実験での確定を変えない"
			continue
		}
		proven = proven || s.Status == Proven
		e.Final = s.Status
	}
	e.Split = confirmed && rejected
	verified := slices.ContainsFunc(e.Steps, func(s Step) bool {
		return s.Refused == "" && s.Round != e.Round && slices.Contains(l.in.Verifiers, s.Round)
	})
	// 実験の周が自分で挙げて再現した項目には、ほかの周の判定を求めない
	proof := e.Final == Proven && !slices.Contains(l.in.ReadOnly, e.Round)
	e.Unverified = l.in.Verify && !slices.Contains(l.in.Mutating, e.Round) && !verified && !proof
	if e.Unverified && (e.Final == Reported || e.Final == Confirmed || e.Final == Risk || e.Final == Proven) {
		e.Final = Suspected
	}
}

// groupDuplicates は代表の鎖を辿り、重複の項目を鎖の先の 1 件へまとめる。
func (l *Ledger) groupDuplicates() {
	for _, e := range l.Entries {
		seen := map[*Entry]bool{}
		cur := e
		for cur.Final == Duplicate && !seen[cur] {
			seen[cur] = true
			cur = cur.Rep
		}
		if cur.Final != Duplicate {
			continue
		}
		// 互いか自分を代表にしている。全部が重複のままだと、どの項目も台帳に出なくなるので、1 件を重複の前の状態へ戻す
		for i := range cur.Steps {
			if s := &cur.Steps[i]; s.Status == Duplicate && s.Refused == "" {
				s.Refused = "代表を辿ると自分に戻る"
			}
		}
		l.decide(cur)
	}
	for _, e := range l.Entries {
		if e.Final != Duplicate {
			e.Rep = nil
			continue
		}
		for e.Rep.Final == Duplicate {
			e.Rep = e.Rep.Rep
		}
		e.Rep.Dups = append(e.Rep.Dups, e)
	}
}
