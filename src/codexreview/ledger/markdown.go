package ledger

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
)

// Markdown は台帳の本文。項目は、扱いを決めるもの (重要度の順)・却下に分けて並べ、重複は代表の項目の下に書く。
// unbroken は「壊せなかった箇所」も書くか。
func (l *Ledger) Markdown(unbroken bool) string {
	var b strings.Builder
	var open, rejected []*Entry
	dups := 0
	for _, e := range l.Entries {
		switch e.Final {
		case Rejected:
			rejected = append(rejected, e)
		case Duplicate:
			dups++
		case Unknown, Reported, Suspected, Risk, Confirmed, Proven, NotReproduced, NotRun:
			open = append(open, e)
		}
	}
	slices.SortStableFunc(open, func(a, b *Entry) int {
		return cmp.Or(cmp.Compare(severityRank(a), severityRank(b)), cmp.Compare(statusRank(a.Final), statusRank(b.Final)))
	})

	fmt.Fprintf(&b, "### 台帳\n扱いを決める項目 %d 件 / 却下 %d 件 / 重複 %d 件\n", len(open), len(rejected), dups)
	for _, e := range open {
		e.write(&b, true)
	}
	if len(rejected) > 0 {
		b.WriteString("\n#### 却下\n")
		for _, e := range rejected {
			e.write(&b, false)
		}
	}
	l.writeOutside(&b)
	l.writeCoverage(&b)
	if unbroken {
		writeByRound(&b, headUnbroken, l.in.Outputs, func(o Output) []string { return o.Unbroken })
	}
	writeByRound(&b, headMutations, l.in.Outputs, func(o Output) []string { return o.Mutations })
	l.writeUnread(&b)
	return b.String()
}

func severityRank(e *Entry) string { return cmp.Or(e.Severity, "P9") }

func statusRank(s Status) int {
	return slices.Index([]Status{Proven, Confirmed, Reported, Suspected, Risk}, s)
}

// write は 1 項目を書く。full でなければ、挙げた周の本文を省く (却下した項目は、却下の根拠だけ読めればよい)。
func (e *Entry) write(b *strings.Builder, full bool) {
	trail := make([]string, 0, len(e.Steps))
	for _, s := range e.Steps {
		trail = append(trail, s.Round+" "+s.Status.String())
	}
	fmt.Fprintf(b, "- [%s] %s / %s / %s / %s / %s\n", e.ID, cmp.Or(e.Loc, "(場所なし)"), cmp.Or(e.Title, "(見出しなし)"),
		cmp.Or(e.Severity, "(重要度なし)"), e.Final, strings.Join(trail, " → "))
	for _, n := range e.notes() {
		fmt.Fprintf(b, "  - 🚨 %s\n", n)
	}
	for i, s := range e.Steps {
		if s.Evidence == "" || i == 0 && !full {
			continue
		}
		fmt.Fprintf(b, "  - %s %s: %s\n", s.Round, s.Status, indent(s.Evidence))
	}
	for _, d := range e.Dups {
		fmt.Fprintf(b, "  - 重複 [%s] %s / %s", d.ID, d.Loc, d.Title)
		if full && d.Body != "" {
			fmt.Fprintf(b, ": %s", indent(d.Body))
		}
		b.WriteString("\n")
	}
}

func (e *Entry) notes() []string {
	var out []string
	if e.Unverified {
		n := "裏取りの周の判定が無い"
		if len(e.Dups) > 0 {
			n += " (ほかの項目の代表に選ばれただけ)"
		}
		out = append(out, n)
	}
	if e.Split {
		out = append(out, "割れ: 確定とした周と却下とした周がある")
	}
	for _, s := range e.Steps {
		if s.Refused != "" {
			out = append(out, fmt.Sprintf("%s の「%s」は採っていない: %s", s.Round, s.Status, s.Refused))
		}
	}
	return out
}

// indent は 2 行目からを箇条書きの中へ字下げする。
func indent(s string) string { return strings.ReplaceAll(s, "\n", "\n    ") }

func (l *Ledger) writeOutside(b *strings.Builder) {
	if len(l.Outside) == 0 {
		return
	}
	b.WriteString("\n### 前の回の項目への判定\n")
	for _, v := range l.Outside {
		fmt.Fprintf(b, "- [%s] %s / %s / %s\n", v.ID, v.Status, v.Round, indent(v.Evidence))
	}
}

func (l *Ledger) writeCoverage(b *strings.Builder) {
	if len(l.in.Files) == 0 {
		writeByRound(b, headSeen, l.in.Outputs, func(o Output) []string { return o.Seen })
		return
	}
	fmt.Fprintf(b, "\n### %s\n", headSeen)
	for _, c := range CoverageOf(l.in.Files, l.in.Outputs, l.in.Mutating) {
		switch {
		case len(c.ReadBy) > 0:
			fmt.Fprintf(b, "- %s: %s\n", c.Path, strings.Join(c.ReadBy, "・"))
		case c.Partly:
			fmt.Fprintf(b, "- 🚨 %s: 全部を読んだ周が無い (%s)\n", c.Path, strings.Join(c.Unread, " / "))
		case len(c.Unread) > 0:
			fmt.Fprintf(b, "- 🚨 %s: どの周も読んでいない (%s)\n", c.Path, strings.Join(c.Unread, " / "))
		default:
			fmt.Fprintf(b, "- 🚨 %s: どの周も読んだと書いていない\n", c.Path)
		}
	}
}

func writeByRound(b *strings.Builder, head string, outs []Output, lines func(Output) []string) {
	wrote := false
	for _, o := range outs {
		for i, line := range lines(o) {
			if !wrote {
				fmt.Fprintf(b, "\n### %s\n", head)
				wrote = true
			}
			if i == 0 {
				fmt.Fprintf(b, "%s:\n", o.Round)
			}
			b.WriteString(line + "\n")
		}
	}
}

// writeUnread は、機械が読み取れなかった周の出力を出す (読む人が、その周の出力を直接見る)。
func (l *Ledger) writeUnread(b *strings.Builder) {
	var lines []string
	for _, o := range l.in.Outputs {
		if o.Failed {
			lines = append(lines, "- "+o.Round+": 本文が無い (失敗した周)")
		}
		if o.Shapeless {
			lines = append(lines, fmt.Sprintf("- %s: 「%s」の見出しが無い。この周の出力を直接読む", o.Round, headItems))
		}
		for _, u := range o.Unparsed {
			lines = append(lines, "- "+o.Round+": "+indent(u))
		}
	}
	if len(lines) > 0 {
		b.WriteString("\n### 読み取れなかった行\n" + strings.Join(lines, "\n") + "\n")
	}
}
