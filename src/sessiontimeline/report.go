package main

import (
	"fmt"
	"io"
	"sort"
	"time"
)

type reportOptions struct {
	top       int
	requests  bool
	timeline  bool
	skipped   bool
	location  *time.Location
	stateDir  string
	serialErr error // history.log を読めなかった理由 (読めなければ列の節を「読めない」と出す)
}

type reportInput struct {
	path     string
	parsed   *parsed
	an       *analysis
	matches  []serialMatch
	history  []histLine
	badHist  int
	nearMiss int // 時刻と cwd は合ったがコマンドが合わずに結び付けなかった行
}

// 時間は半角の列を左に置き、全角を含む名前は行の最後に置く (全角と半角を同じ列に縦に並べない)
func writeReport(w io.Writer, in reportInput, opt reportOptions) {
	p, a := in.parsed, in.an
	span := a.to.Sub(a.from)
	fmt.Fprintf(w, "session-timeline: %s\n  %s\n", p.sessionID, in.path)
	fmt.Fprintf(w, "範囲: %s 〜 %s (%s)。読んだ行 %d、時間を割り当てなかった記録 %d (--skipped で種類別)\n",
		clock(a.from, opt.location), clock(a.to, opt.location), dur(span), p.lines, sumInts(p.skipped))
	if p.legacyHuman {
		fmt.Fprintln(w, "注意: この transcript の記録は turnOrigin を持たない (古い Claude Code)。人の発話は、< で始まらない文の記録から推定した")
	}
	if len(a.requests) == 0 {
		fmt.Fprintln(w, "注意: 範囲の中に人の発話が 1 つも無い。人の番は 0 で出る")
	}
	fmt.Fprintln(w)

	fmt.Fprintln(w, "時間の内訳 (隣り合う記録の間の時間を 1 つの区分へ割り当てた合計。合計は範囲の長さと同じ):")
	writeTotals(w, a.totals, span, "  ")

	fmt.Fprintln(w, "\nturn の途中の時間を、その turn を始めたものごとに:")
	writeTotals(w, a.triggers, a.triggers.sum(), "  ")

	fg, bg := splitCalls(a.calls)
	fmt.Fprintf(w, "\n道具の呼び出し: 前景 %d 回 / 背景 %d 回 (終わりの知らせが無いもの %d)\n", len(fg), len(bg), countNoEnd(bg))
	fmt.Fprintf(w, "  前景で長かった呼び出し (呼び出しから結果まで。並べて打った組では短いものにも長い時間が付く。上位 %d):\n", opt.top)
	writeCalls(w, fg, opt.top, func(c *call) time.Duration { return c.result.Sub(c.start) })
	fmt.Fprintf(w, "  背景で長かった run (呼び出しから終わりの知らせまで。上位 %d):\n", opt.top)
	writeCalls(w, bg, opt.top, func(c *call) time.Duration {
		if c.end.IsZero() {
			return 0
		}
		return c.end.Sub(c.start)
	})

	fmt.Fprintf(w, "\nStop hook: 走った %d 回・hook の所要の合計 %s (transcript の durationMs。並行して走る hook を足した値で、過ぎた時間は時間の内訳の「%s」) / 差し戻し %d 回 (その後の作業は上の「%s」)\n",
		a.stopHooks, dur(a.stopHookTime), bucketStopHook, a.stopFeedbacks, triggerFeedback)
	fmt.Fprintf(w, "compaction: %d 回・合計 %s (transcript の durationMs)\n", a.compactions, dur(a.compactTime))
	if a.unmatchedResults > 0 || a.unmatchedNotices > 0 {
		fmt.Fprintf(w, "呼び出しに結び付かなかった記録: 結果 %d・知らせ %d (範囲の外で始まった呼び出しなど)\n", a.unmatchedResults, a.unmatchedNotices)
	}

	writeSerial(w, in, opt)
	if opt.requests {
		writeRequests(w, a, opt)
	}
	if opt.timeline {
		writeTimeline(w, a, opt)
	}
	if opt.skipped {
		fmt.Fprintln(w, "\n時間を割り当てなかった記録 (種類ごと):")
		for _, k := range sortedKeys(p.skipped) {
			fmt.Fprintf(w, "  %6d  %s\n", p.skipped[k], k)
		}
	}
}

func writeSerial(w io.Writer, in reportInput, opt reportOptions) {
	fmt.Fprintf(w, "\nserial-run の列 (%s):\n", opt.stateDir)
	if opt.serialErr != nil {
		fmt.Fprintf(w, "  読めない: %v\n", opt.serialErr)
		return
	}
	var exact, guessed int
	var wait, ran time.Duration
	for _, m := range in.matches {
		if m.exact {
			exact++
		} else {
			guessed++
		}
		wait += m.line.wait
		ran += m.line.ran
	}
	fmt.Fprintf(w, "  この session の run %d 本 (session の id で確定 %d・時刻と cwd とコマンドで推定 %d): 列の待ち %s / 実行 %s (run ごとの値の合計。run どうしの重なりを含む)\n",
		len(in.matches), exact, guessed, dur(wait), dur(ran))
	if in.nearMiss > 0 {
		fmt.Fprintf(w, "  時刻と cwd は合ったがコマンドが合わず、推定で結び付けなかった行: %d (この session の run を取りこぼしている可能性がある)\n", in.nearMiss)
	}
	if in.badHist > 0 {
		fmt.Fprintf(w, "  読めなかった history.log の行: %d\n", in.badHist)
	}
	ms := append([]serialMatch(nil), in.matches...)
	sort.SliceStable(ms, func(i, j int) bool { return ms[i].line.wait > ms[j].line.wait })
	n := min(opt.top, len(ms))
	if n == 0 || ms[0].line.wait == 0 {
		return
	}
	mine := map[histKey]bool{}
	for _, m := range in.matches {
		mine[m.line.key()] = true
	}
	fmt.Fprintf(w, "  長く待った run (上位 %d。前で走っていた run つき):\n", n)
	for _, m := range ms[:n] {
		if m.line.wait == 0 {
			break
		}
		kind := "確定"
		if !m.exact {
			kind = "推定"
		}
		fmt.Fprintf(w, "    待ち %8s  実行 %8s  %s  %s  %s\n", dur(m.line.wait), dur(m.line.ran), clock(m.line.enq, opt.location), kind, m.line.cmd)
		for _, b := range blockers(in.history, m.line) {
			who := "別の session"
			switch {
			case mine[b.key()]:
				who = "この session"
			case b.session == "-":
				who = "Claude の外"
			case !b.hasField:
				who = "session の記録なし"
			}
			fmt.Fprintf(w, "      ← 実行 %8s  %s  %s (%s)\n", dur(b.ran), who, b.cmd, b.cwd)
		}
	}
}

func writeRequests(w io.Writer, a *analysis, opt reportOptions) {
	fmt.Fprintln(w, "\n依頼ごと (ユーザーの発話から次の発話まで。上位 3 区分):")
	for _, r := range a.requests {
		fmt.Fprintf(w, "  %s  %8s  %s\n", clock(r.start, opt.location), dur(r.totals.sum()), r.title)
		keys := sortedByDuration(r.totals)
		for _, k := range keys[:min(3, len(keys))] {
			fmt.Fprintf(w, "      %8s  %s\n", dur(r.totals[k]), k)
		}
	}
}

func writeTimeline(w io.Writer, a *analysis, opt reportOptions) {
	fmt.Fprintln(w, "\n呼び出しの時系列 (始まり・所要・前景 / 背景・区分・description):")
	for _, c := range a.calls {
		mode, d := "fg", c.result.Sub(c.start)
		if c.bg {
			mode, d = "bg", 0
			if !c.end.IsZero() {
				d = c.end.Sub(c.start)
			}
		}
		fmt.Fprintf(w, "  %s  %8s  %s  %s  %s\n", clock(c.start, opt.location), dur(d), mode, c.category, c.desc)
	}
}

func writeTotals(w io.Writer, t totals, whole time.Duration, indent string) {
	for _, k := range sortedByDuration(t) {
		pct := 0.0
		if whole > 0 {
			pct = float64(t[k]) / float64(whole) * 100
		}
		fmt.Fprintf(w, "%s%8s  %5.1f%%  %s\n", indent, dur(t[k]), pct, k)
	}
}

func writeCalls(w io.Writer, cs []*call, top int, length func(*call) time.Duration) {
	sorted := append([]*call(nil), cs...)
	sort.SliceStable(sorted, func(i, j int) bool { return length(sorted[i]) > length(sorted[j]) })
	for _, c := range sorted[:min(top, len(sorted))] {
		fmt.Fprintf(w, "    %8s  %s  %s\n", dur(length(c)), c.category, c.desc)
	}
}

func splitCalls(cs []*call) (fg, bg []*call) {
	for _, c := range cs {
		if c.bg {
			bg = append(bg, c)
		} else if !c.result.IsZero() {
			fg = append(fg, c)
		}
	}
	return fg, bg
}

func countNoEnd(cs []*call) int {
	n := 0
	for _, c := range cs {
		if c.end.IsZero() {
			n++
		}
	}
	return n
}

func sortedByDuration(t totals) []string {
	keys := make([]string, 0, len(t))
	for k := range t {
		keys = append(keys, k)
	}
	sort.SliceStable(keys, func(i, j int) bool {
		if t[keys[i]] != t[keys[j]] {
			return t[keys[i]] > t[keys[j]]
		}
		return keys[i] < keys[j]
	})
	return keys
}

func sortedKeys(m map[string]int) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func sumInts(m map[string]int) int {
	n := 0
	for _, v := range m {
		n += v
	}
	return n
}

func clock(t time.Time, loc *time.Location) string {
	return t.In(loc).Format("01-02 15:04:05")
}

// dur は時間を 1h02m / 12m30s / 45s / 0.4s の形にする
func dur(d time.Duration) string {
	switch {
	case d >= time.Hour:
		return fmt.Sprintf("%dh%02dm", int(d.Hours()), int(d.Minutes())%60)
	case d >= time.Minute:
		return fmt.Sprintf("%dm%02ds", int(d.Minutes()), int(d.Seconds())%60)
	case d >= 10*time.Second:
		return fmt.Sprintf("%ds", int(d.Seconds()))
	default:
		return fmt.Sprintf("%.1fs", d.Seconds())
	}
}
