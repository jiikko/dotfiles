package review

import (
	"codexreview/ledger"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"userdirs"
)

const (
	ledgerFile    = "ledger.md"
	nextRoundLine = "次の回に足す指定: "
)

// report は台帳を書いて標準出力に出し、終了コードを決める。
func (r *runner) report() (int, error) {
	if r.work.Options.LabelOnly {
		return r.reportLight()
	}
	results := r.sorted()
	l, missing := r.build(results)
	head, tail := r.header(results, missing), r.footer(results)
	if err := os.WriteFile(filepath.Join(r.work.dir, ledgerFile), []byte(head+l.Markdown(true)+tail), 0o644); err != nil {
		return RCError, err
	}
	// 壊せなかった箇所は、敵対的モードの報告と、前の回の直しがもう起きないかの報告で使う。ほかでは、読む量を減らすためにファイルだけに書く
	o := r.work.Options
	return r.finish(results, r.exitCode(results, missing), head+l.Markdown(o.Mode == Adversarial || o.Notes != "")+tail)
}

// finish は所要を記録して、報告を標準出力に出す。
func (r *runner) finish(results []result, rc int, text string) (int, error) {
	r.record(results, rc)
	if _, err := fmt.Fprint(r.env.Stdout, text); err != nil {
		return RCError, fmt.Errorf("報告を標準出力に書けない (周は終わっている): %w", err)
	}
	return rc, nil
}

func (r *runner) exitCode(results []result, missing []string) int {
	detected := false
	for _, res := range results {
		if res.cause == limited {
			return RCLimited
		}
		detected = detected || res.role == detecting && res.ok()
	}
	switch {
	case !detected:
		return RCError
	case len(missing) > 0:
		return RCPartial
	default:
		return RCOK
	}
}

// build は台帳を組み、欠けたもの (使えなかった周・読み取れなかった行・裏取りを通っていない項目) を並べる。
func (r *runner) build(results []result) (l *ledger.Ledger, missing []string) {
	in := ledger.Input{Files: r.work.Target.paths(), Verify: true}
	for _, res := range results {
		if !res.ok() {
			missing = append(missing, r.describeFailure(res))
			continue
		}
		if why := res.out.Trouble(); why != "" {
			missing = append(missing, fmt.Sprintf("%s: %s。%s を直接読む", res.name, why, r.outputs([]result{res})[0]))
		}
		in.Outputs = append(in.Outputs, res.out)
		if res.role != proving && res.role != mutating {
			in.ReadOnly = append(in.ReadOnly, res.round)
		}
		switch res.role {
		case detecting, pickingUp:
			in.Blind = append(in.Blind, res.round)
		case mutating:
			in.Blind = append(in.Blind, res.round)
			in.Mutating = append(in.Mutating, res.round)
		case proving, rereading, opposing:
			in.Verifiers = append(in.Verifiers, res.round)
		}
	}
	l = ledger.Build(in)
	var unverified []string
	for _, e := range l.Entries {
		if e.Unverified {
			unverified = append(unverified, "["+e.ID+"]")
		}
	}
	if len(unverified) > 0 {
		missing = append(missing, "裏取りの周の判定が無い項目: "+strings.Join(unverified, " "))
	}
	return l, missing
}

func (r *runner) describeFailure(res result) string {
	s := fmt.Sprintf("%s: %s (%s)", res.name, res.cause, res.detail)
	if p := filepath.Join(r.work.rounds(), res.name, progressFile); fileExists(p) {
		s += "。途中までの記録: " + p
	}
	return s
}

func (r *runner) header(results []result, missing []string) string {
	t := r.work.Target
	detected := 0
	for _, res := range results {
		if res.role == detecting {
			detected++
		}
	}
	var b strings.Builder
	fmt.Fprintf(&b, "# codex-review: %s\n", t.Label)
	fmt.Fprintf(&b, "%s・検出 %d 本・%s・所要 %s\n", r.work.Options.Mode, detected, t.size(), minutes(r.env.now().Sub(r.began)))
	writeList(&b, "欠けたもの", missing)
	notes := r.notes
	if line := t.skippedLine(); line != "" {
		notes = append([]string{line}, notes...)
	}
	writeList(&b, "補足", notes)
	b.WriteString("\n")
	return b.String()
}

func (r *runner) footer(results []result) string {
	var b strings.Builder
	rounds := make([]string, 0, len(results))
	var left []string
	for _, res := range results {
		rounds = append(rounds, fmt.Sprintf("%s %s", res.name, spent(res.meta)))
		left = append(left, res.leftovers...)
	}
	fmt.Fprintf(&b, "\n### 周\n%s\n", strings.Join(rounds, " / "))
	if len(left) > 0 {
		fmt.Fprintf(&b, "\n### 残っているプロセス\n周が起こして止めなかったもの。pid を確かめてから止める:\n%s", shorten(left))
	}
	fmt.Fprintf(&b, "\n置き場: %s (周の出力は rounds/<周>/%s、台帳の全部は %s)\n", r.work.dir, outFile, ledgerFile)
	b.WriteString(r.work.trailer())
	return b.String()
}

// trailer は報告の終わりの 2 行。最後の行は、次の回の run にそのまま足せる形にする。
func (w *work) trailer() string {
	return fmt.Sprintf("片付ける (再現テストを走らせ直す用が済んでから): codex-review clean %s\n%s--round %d --prev %s..%s\n",
		w.dir, nextRoundLine, max(w.Options.Round, 1)+1, w.Target.Base, w.Target.To)
}

// labelOnlyRe は、簡易の周が最後まで見てから書く 1 行。本文の説明の中の同じ語には当てない。
var labelOnlyRe = regexp.MustCompile(`(?m)^[\s*#>-]*文言だけ[\s*]*[:：][\s*]*(?:はい|いいえ)`)

// reportLight は、1 本だけの簡易の本文をそのまま出す。
func (r *runner) reportLight() (int, error) {
	res := r.sorted()[0]
	rc := RCOK
	if res.cause == limited {
		rc = RCLimited
	} else if !res.ok() {
		rc = RCError
	}
	text := "失敗: " + r.describeFailure(res)
	if res.ok() {
		b, err := os.ReadFile(filepath.Join(r.work.rounds(), res.name, outFile))
		if err != nil {
			return RCError, err
		}
		text = strings.TrimSpace(string(b))
		if !labelOnlyRe.MatchString(text) {
			rc = RCPartial
			text = "🚨 「文言だけ: はい / いいえ」の行が無い。最後まで見ていない恐れがある\n\n" + text
		}
	}
	if line := r.work.Target.skippedLine(); line != "" {
		text += "\n\n" + line
	}
	return r.finish([]result{res}, rc, fmt.Sprintf("# codex-review: %s (簡易・1 本)\n\n%s\n\n周: %s\n%s",
		r.work.Target.Label, text, spent(res.meta), r.work.trailer()))
}

func writeList(b *strings.Builder, head string, lines []string) {
	if len(lines) == 0 {
		return
	}
	fmt.Fprintf(b, "\n### %s\n", head)
	for _, l := range lines {
		b.WriteString("- " + l + "\n")
	}
}

func spent(m meta) string {
	if m.Started.IsZero() {
		return "起こしていない"
	}
	s := minutes(time.Duration(m.Seconds) * time.Second)
	if m.Tokens > 0 {
		s += "・" + strconv.Itoa(m.Tokens/1000) + "k トークン"
	}
	return s
}

func minutes(d time.Duration) string {
	if d < time.Minute {
		return fmt.Sprintf("%d 秒", int(d.Seconds()))
	}
	return fmt.Sprintf("%d 分", int(d.Round(time.Minute).Minutes()))
}

// record は run の所要と件数を 1 行残す。本数や上限を見直すときの実測にする。
func (r *runner) record(results []result, rc int) {
	type round struct {
		Name     string `json:"name"`
		Cause    cause  `json:"cause,omitempty"`
		Seconds  int    `json:"seconds"`
		Tokens   int    `json:"tokens"`
		Reused   bool   `json:"reused,omitempty"` // --resume で、前の起動の結果を使った
		Items    int    `json:"items"`
		Verdicts int    `json:"verdicts"`
	}
	files, lines := r.work.Target.extent()
	rec := struct {
		Started time.Time `json:"started"`
		Seconds int       `json:"seconds"`
		Repo    string    `json:"repo"`
		Mode    Mode      `json:"mode"`
		Light   bool      `json:"light,omitempty"`
		Round   int       `json:"round,omitempty"`
		Files   int       `json:"files"`
		Lines   int       `json:"lines"`
		RC      int       `json:"rc"`
		Rounds  []round   `json:"rounds"`
	}{
		Started: r.began, Seconds: int(r.env.now().Sub(r.began).Seconds()), Repo: r.work.Target.Repo, Mode: r.work.Options.Mode,
		Light: r.work.Options.LabelOnly, Round: r.work.Options.Round, Files: files, Lines: lines, RC: rc,
	}
	for _, res := range results {
		rec.Rounds = append(rec.Rounds, round{res.name, res.cause, res.meta.Seconds, res.meta.Tokens, res.reused, len(res.out.Items), len(res.out.Verdicts)})
	}
	if err := appendHistory(rec); err != nil {
		r.env.logf("🚨 所要の記録を残せない: %v", err)
	}
}

func appendHistory(rec any) error {
	b, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	dir, err := userdirs.StateDir("codex-review")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(filepath.Join(dir, "history.jsonl"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.Write(append(b, '\n')); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}
