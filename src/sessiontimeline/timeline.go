package main

import (
	"time"
)

// 道具の呼び出しに当てはまらない時間の区分
const (
	bucketModel      = "モデルの生成"
	bucketNoResponse = "応答の無い turn (始まった後、応答の記録が来ないまま次の turn が始まった)"
	bucketIdle       = "手が空いて知らせを待つ (背景の結果・別の session)"
	bucketStopHook   = "Stop hook の実行"
	bucketCompaction = "compaction"
	bucketIdleOther  = "その他の空き"
)

// turn を始めたもの (どの作業が何に起こされたか)
const (
	triggerFirst    = "(最初の発話の前)"
	triggerHuman    = "人の発話"
	triggerFeedback = "Stop hook の差し戻し"
	triggerNotify   = "背景の知らせ"
)

type totals map[string]time.Duration

func (t totals) sum() time.Duration {
	var s time.Duration
	for _, d := range t {
		s += d
	}
	return s
}

// request はユーザーの発話 1 つから次の発話までの区間
type request struct {
	start  time.Time
	title  string
	totals totals
}

type analysis struct {
	from, to time.Time // 割り当てた範囲 (--since で前を切る)
	totals   totals
	triggers totals // 作業の時間 (turn の途中の時間) を、その turn を始めたものごとに
	requests []*request
	calls    []*call // 範囲の中で始まった呼び出し (始まりの順)

	stopHooks, stopBlocks, stopFeedbacks int
	stopHookTime                         time.Duration // transcript の durationMs の合計 (並行して走る hook を足した値)
	compactions                          int
	compactTime                          time.Duration
	unmatchedResults, unmatchedNotices   int
}

// walk は時刻で並べた記録を頭から辿り、隣り合う記録の間の時間を、前の記録の後の状態と次の記録の種類で 1 つの区分へ割り当てる。
// 区分の合計は割り当てた範囲の長さと一致する (二重に数えない)。since より前の記録は状態 (待っている呼び出し・turn) を作るためだけに辿り、
// 時間・回数・一覧には数えない。
//
// 結果の返っていない前景の呼び出しがあれば、その呼び出しの区分にする。並べて打った呼び出しの結果は遅い方の時刻に引かれることがあり、
// 呼び出しごとに「呼び出しから結果まで」を足すと短い呼び出し (Edit・update_plan) に長い Bash の時間が付く。そこで、待っている呼び出しの
// うち結果が最後に返るものを 1 つ選んで割り当てる (representative。結果の時刻は readTranscript の link が先に付けておく)
func walk(p *parsed, since time.Time) *analysis {
	a := &analysis{totals: totals{}, triggers: totals{}}
	outstanding := map[string]*call{}
	turnEnded := true
	responded := true // 今の turn に応答の記録 (assistant・道具の呼び出し) が来たか
	trigger := triggerFirst
	var cur *request
	evs := p.events
	a.from, a.to = evs[0].at, evs[len(evs)-1].at
	if !since.IsZero() && since.After(a.from) {
		a.from = since
	}
	for i, ev := range evs {
		inRange := !ev.at.Before(a.from)
		if i > 0 {
			from, to := evs[i-1].at, ev.at
			if from.Before(a.from) {
				from = a.from
			}
			if gap := to.Sub(from); gap > 0 {
				b := bucketFor(outstanding, turnEnded, responded, ev.kind)
				a.totals[b] += gap
				if cur != nil {
					cur.totals[b] += gap
				}
				if !turnEnded || len(outstanding) > 0 {
					a.triggers[trigger] += gap
				}
			}
		}
		switch ev.kind {
		case evToolStart:
			outstanding[ev.toolID] = ev.tool
			if inRange {
				a.calls = append(a.calls, ev.tool)
			}
			turnEnded, responded = false, true
		case evToolResult:
			if p.calls[ev.toolID] == nil {
				if inRange {
					a.unmatchedResults++
				}
				continue
			}
			delete(outstanding, ev.toolID)
		case evNotification:
			if c := p.calls[ev.toolID]; (c == nil || !c.bg) && inRange {
				a.unmatchedNotices++
			}
			if turnEnded && ev.wakes {
				trigger, turnEnded, responded = triggerNotify, false, false
			}
		case evHuman, evHumanMidTurn:
			if inRange {
				cur = &request{start: ev.at, title: ev.text, totals: totals{}}
				a.requests = append(a.requests, cur)
			}
			if ev.kind == evHuman {
				trigger, turnEnded, responded = triggerHuman, false, false
			}
		case evHumanOp:
			// slash command・Esc での中断は人の操作で、その後に assistant の end_turn は来ない。来るまでをモデルの生成に数えない
			turnEnded = true
			clear(outstanding)
		case evAutoPrompt:
			if turnEnded {
				trigger, responded = "別の起こし手: "+ev.origin, false
			}
			turnEnded = false
		case evStopFeedback:
			if inRange {
				a.stopFeedbacks++
			}
			trigger, turnEnded, responded = triggerFeedback, false, false
		case evAssistant, evCompactSummary:
			turnEnded, responded = false, true
		case evTurnEnd:
			turnEnded, responded = true, true
		case evStopHook:
			if inRange {
				a.stopHooks++
				a.stopHookTime += time.Duration(ev.durationMs) * time.Millisecond
				if ev.hookBlocked {
					a.stopBlocks++
				}
			}
		case evCompact:
			if inRange {
				a.compactions++
				a.compactTime += time.Duration(ev.durationMs) * time.Millisecond
			}
		}
	}
	return a
}

func bucketFor(outstanding map[string]*call, turnEnded, responded bool, next eventKind) string {
	if c := representative(outstanding); c != nil {
		return c.category
	}
	if next == evCompact || next == evCompactSummary {
		return bucketCompaction
	}
	if !turnEnded {
		// 応答の無いまま次の turn の起こし手 (人の発話・別の起こし手) が来たなら、その turn は応答しなかった (落ちた・人が離れた)。
		// モデルの生成に数えると、記録の無い数百時間がモデルの生成になる。turn の途中に届く人の発話 (evHumanMidTurn) は、応答の前の考え中にも届くので含めない
		if !responded && (next == evHuman || next == evAutoPrompt) {
			return bucketNoResponse
		}
		return bucketModel
	}
	switch next {
	case evHuman, evHumanMidTurn, evHumanOp:
		return catHuman
	case evStopHook, evStopFeedback:
		return bucketStopHook
	case evNotification, evAutoPrompt:
		return bucketIdle
	case evToolStart, evToolResult, evAssistant, evTurnEnd, evCompact, evCompactSummary:
		return bucketIdleOther
	}
	return bucketIdleOther
}

// representative は待っている呼び出しのうち、時間を割り当てる 1 つ。結果が最後に返るもの (返らないものは最後とみなす) を選び、
// 結果の時刻が 1 秒以内に並ぶもの (並べて打った組で、まとめて結果が付いたもの) は、人の番 > Bash > サブエージェント > その他 の順で選ぶ
func representative(outstanding map[string]*call) *call {
	var best *call
	for _, c := range outstanding {
		if best == nil || later(c, best) {
			best = c
		}
	}
	return best
}

func later(c, than *call) bool {
	cr, tr := resultOrFar(c), resultOrFar(than)
	if d := cr.Sub(tr); d > time.Second || d < -time.Second {
		return d > 0
	}
	if pc, pt := priority(c), priority(than); pc != pt {
		return pc < pt
	}
	if !cr.Equal(tr) {
		return cr.After(tr)
	}
	return c.id < than.id // map の順に依らない
}

func resultOrFar(c *call) time.Time {
	if c.result.IsZero() {
		return time.Unix(1<<40, 0)
	}
	return c.result
}

func priority(c *call) int {
	switch {
	case c.category == catHuman:
		return 0
	case c.name == "Bash":
		return 1
	case c.name == "Agent":
		return 2
	default:
		return 3
	}
}
