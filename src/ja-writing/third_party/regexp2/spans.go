package regexp2

import (
	"sync"

	"github.com/dlclark/regexp2/v2/syntax"
)

// spanRunners は FindRunesSpans が使う Runner。正規表現ごとの runnerPool と違い、全部の正規表現で使い回す。
var spanRunners = sync.Pool{New: func() any { return new(Runner) }}

// FindRunesSpans は input の startAt から探した最初の一致の位置を、番号 0 から groups までのグループの [始まり, 終わり) の並びで返す
// (参加しなかったグループは -1, -1。一致しなければ nil)。
//
// FindRunesMatchStartingAt と同じ探索だが、Match を作らず、後戻りの作業領域も使い回す。
// 正規表現を多く組んで少しずつ当てる使い方では、Match と正規表現ごとの作業領域の確保が、照合の時間の大きい部分を占める。
func (re *Regexp) FindRunesSpans(input []rune, startAt, groups int) ([]int, error) {
	r := spanRunners.Get().(*Runner)
	r.attach(re)
	defer r.detach()
	m, err := r.scan(input, nil, startAt, -1, true, re.MatchTimeout)
	if m == nil || err != nil {
		return nil, err
	}
	spans := make([]int, 2*(groups+1))
	for g := range groups + 1 {
		start, end := -1, -1
		if i := m.captureIndex(g); m.isMatched(i) {
			start = m.matchIndex(i)
			end = start + m.matchLength(i)
		}
		spans[2*g], spans[2*g+1] = start, end
	}
	return spans, nil
}

// attach は、ほかの正規表現に使った r を re に使える状態にする。作業領域は、re に要る大きさに足りなければ initMatch が取り直す。
func (r *Runner) attach(re *Regexp) {
	r.re, r.code = re, re.code
	r.initTrackCount()
	if size := r.runtrackcount * 8; len(r.runtrack) < size || len(r.runstack) < size {
		r.runcrawl = nil
	}
	m := r.runmatch
	if m == nil {
		m = &Match{}
		r.runmatch = m
	}
	m.regex, m.sparseCaps = re, re.caps
	for len(m.matches) < re.capsize {
		m.matches, m.matchcount = append(m.matches, make([]int, 2)), append(m.matchcount, 0)
	}
}

// detach は r を spanRunners に戻す。戻した r が正規表現と文字列を持ち続けないように外す。
func (r *Runner) detach() {
	r.re, r.code, r.Runtext, r.runmatch.regex, r.runmatch.sparseCaps = nil, nil, nil, nil, nil
	spanRunners.Put(r)
}

// captureIndex はグループの番号を matchcount の添字にする。
func (m *Match) captureIndex(group int) int {
	if m.sparseCaps == nil {
		return group
	}
	if i, ok := m.sparseCaps[group]; ok {
		return i
	}
	return len(m.matchcount)
}

// SetFindStart は、照合を始める位置を find でも絞る。find は、今の位置 (r.Runtextpos) で一致が始まりえなければ前へ進める。進めた先で始まりうるかは
// もう一度呼んで確かめるので、途中で止めてよい。末尾まで無ければ false を返す。始まりうる位置を飛ばさないのは呼ぶ側の責任。re を照合に使う前に呼ぶ。
// regexp2 自身の探索を find で置き換えない。最初の字がまれな正規表現では、その字を直接探す方が何倍も速い。
func (re *Regexp) SetFindStart(find func(r *Runner) bool) {
	re.findFirstChar = func(r *Runner) bool {
		for {
			at := r.Runtextpos
			if !find(r) || !findFirstCharDefault(r) {
				return false
			}
			if r.Runtextpos == at {
				return true
			}
		}
	}
}

// skipFailingBranches は、今の選択肢 (Lazybranch) から、次の 1 字だけで外れると決まるものを飛ばす。飛ばした先が選択肢でなければ true。
// 選択肢を 1 つずつ試すと、戻り先を積み、外れて、戻り先を下ろして次へ移るので、語を数十並べたパターンでは照合のほとんどがその往復になる。
func (r *Runner) skipFailingBranches() bool {
	codes, pos := r.code.Codes, r.codepos
	atEnd := r.Runtextpos >= r.Runtextend
	var ch rune
	if !atEnd {
		ch = r.Runtext[r.Runtextpos]
	}
	for {
		mayMatch := true
		switch syntax.InstOp(codes[pos+2]) {
		case syntax.One:
			mayMatch = !atEnd && ch == rune(codes[pos+3])
		case syntax.Multi:
			mayMatch = !atEnd && ch == r.code.Strings[codes[pos+3]][0]
		case syntax.Set:
			mayMatch = !atEnd && r.code.Sets[codes[pos+3]].CharIn(ch)
		}
		if mayMatch {
			r.codepos = pos
			return false
		}
		if pos = codes[pos+1]; syntax.InstOp(codes[pos]) != syntax.Lazybranch {
			r.codepos = pos
			r.setOperator(codes[pos])
			return true
		}
	}
}
