package review

import (
	"cmp"
	"codexreview/ledger"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

// runner は 1 つの run の流れ。
type runner struct {
	env     Env
	work    *work
	prompts prompts
	base    brief // どの周にも共通の値
	labs    *labs
	began   time.Time    // この起動の始まり。--resume では run の始まりより後になる
	ready   func() error // codex がこの環境でコマンドを実行できるか。最初の周の前に 1 回だけ確かめる

	mu      sync.Mutex
	results []result
	notes   []string // 報告に出す、欠けではないこと
}

// errNotReady は、codex が動かないので周を 1 つも起こさなかったときの誤り。
var errNotReady = errors.New("codex の疎通確認が通らない")

func newRunner(ctx context.Context, e Env, w *work, abort context.CancelCauseFunc) (*runner, error) {
	p, err := loadPrompts(e.Templates)
	if err != nil {
		return nil, err
	}
	b, err := newBrief(w, e.LabTmp)
	if err != nil {
		return nil, err
	}
	r := &runner{env: e, work: w, prompts: p, base: b, labs: &labs{env: e, work: w}, began: e.now()}
	r.ready = sync.OnceValue(func() error {
		err := e.ping(ctx, filepath.Join(w.Hold, "ping"), w.Src)
		if err != nil {
			abort(fmt.Errorf("%w: %w", errNotReady, err))
		}
		return err
	})
	return r, nil
}

// role は周の役割。並びは台帳に合わせる順で、台帳は後ろの周の判定ほど新しいと読む。
type role int

const (
	detecting role = iota // 検出
	pickingUp             // 検出が読まなかったファイルの検出
	mutating              // 変異
	proving               // 裏取りと実験
	rereading             // 実験の代わりに読むだけの裏取り
	opposing              // 上位モデルの反証
)

// step は 1 つの周の指定。
type step struct {
	role  role
	name  string
	tmpl  string
	brief brief
	model model
	limit time.Duration
	write bool     // 使い捨ての worktree で書かせる
	files []string // 読むはずの変更したファイル (1 つも読んでいなければ空振り)
	// idle は、本文はあるが、この周の仕事をしていないか。nil なら見ない
	idle func(ledger.Output) string
}

func (r *runner) roundName(name string) string {
	if k := r.work.Options.Round; k > 0 {
		return fmt.Sprintf("k%d%s", k, name)
	}
	return name
}

// run は 1 つの周を回して、結果を控える。
func (r *runner) run(ctx context.Context, s step) result {
	res := r.attempt(ctx, s)
	r.mu.Lock()
	r.results = append(r.results, res)
	r.mu.Unlock()
	switch {
	case !res.ok():
		r.env.logf("🚨 %s: %s (%s)", s.name, res.cause, res.detail)
	case res.reused:
		r.env.logf("%s: 前に終わっていた結果を使う", s.name)
	default:
		r.env.logf("%s: 終了 (%s・新しい項目 %d 件・判定 %d 件)", s.name, spent(res.meta), len(res.out.Items), len(res.out.Verdicts))
	}
	return res
}

func (r *runner) attempt(ctx context.Context, s step) result {
	fail := func(c cause, format string, args ...any) result {
		if ctx.Err() != nil {
			c = interrupted
		}
		return result{role: s.role, name: s.name, round: r.roundName(s.name), cause: c, detail: fmt.Sprintf(format, args...)}
	}
	s.brief.Round = r.roundName(s.name)
	prompt, err := r.prompts.render(s.tmpl, s.brief.limited(s.limit))
	if err != nil {
		return fail(skipped, "プロンプトを組めない: %v", err)
	}
	dir := filepath.Join(r.work.rounds(), s.name)
	j := job{name: s.name, round: s.brief.Round, prompt: prompt, dir: r.work.Src, model: s.model, limit: s.limit}
	if m, ok := finished(dir, prompt); ok {
		// 時間切れの周は、同じプロンプトと上限で起こすと、同じ所でまた切れる
		if res := r.judge(dir, j, m, s); res.ok() || res.cause == timedOut {
			res.reused = true
			return res
		}
	}
	if line := r.limitLine(); line != "" {
		return fail(skipped, "枠切れの後なので起こさない: %s", line)
	}
	if s.write {
		if j.lab, err = r.labs.make(ctx, s.name); err != nil {
			return fail(skipped, "実験の worktree を用意できない: %v", err)
		}
		j.dir = j.lab.tree
	}
	if err := r.ready(); err != nil {
		return fail(skipped, "%v", err)
	}
	if err := freshDir(dir); err != nil {
		return fail(skipped, "%v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, promptFile), []byte(prompt), 0o644); err != nil {
		return fail(skipped, "%v", err)
	}
	r.env.logf("%s: 起動 (%s %s・上限 %d 分)", s.name, j.model.name, j.model.effort, int(j.limit.Minutes()))
	m, err := r.env.launch(ctx, dir, j)
	if err != nil {
		return fail(crashed, "%v", err)
	}
	// 後始末は、中断されていても済ませる (途中の記録を残す)
	after := context.WithoutCancel(ctx)
	var left []string
	if j.lab != nil {
		if err := j.lab.collect(after, dir); err != nil {
			r.env.logf("🚨 %s: 実験の証拠を写せない: %v", s.name, err)
		}
		if left, err = processesUsing(after, []string{j.lab.dir}); err != nil {
			r.env.logf("🚨 %s: %v", s.name, err)
		}
	}
	if ctx.Err() != nil {
		if len(left) > 0 { // 中断した run は報告を出さない
			r.env.logf("🚨 %s が起こして止めなかったプロセスが残っている:\n%s", s.name, shorten(left))
		}
		return fail(interrupted, "rc=%d", m.RC)
	}
	if m, err = r.env.finish(after, dir, j, m); err != nil {
		return fail(crashed, "%v", err)
	}
	res := r.judge(dir, j, m, s)
	res.leftovers = left
	return res
}

func (r *runner) judge(dir string, j job, m meta, s step) result {
	res := judge(dir, j, m, s.files, []string{m.Dir, r.work.Target.Tree})
	res.role = s.role
	if res.ok() && s.idle != nil {
		if why := s.idle(res.out); why != "" {
			res.cause, res.detail = blank, why
		}
	}
	return res
}

// finished は、同じプロンプトで最後まで進んだ周の記録が dir に在るか。使える結果かは judge が決める。
func finished(dir, prompt string) (meta, bool) {
	var m meta
	b, err := os.ReadFile(filepath.Join(dir, metaFile))
	if err != nil || json.Unmarshal(b, &m) != nil {
		return m, false
	}
	old, err := os.ReadFile(filepath.Join(dir, promptFile))
	return m, err == nil && string(old) == prompt
}

// freshDir は空の dir を作る。前の結果があれば、消さずに名前を変えて残す。
func freshDir(dir string) error {
	if _, err := os.Lstat(dir); err == nil {
		for n := 1; ; n++ {
			old := fmt.Sprintf("%s.old%d", dir, n)
			if _, err := os.Lstat(old); errors.Is(err, os.ErrNotExist) {
				if err := os.Rename(dir, old); err != nil {
					return err
				}
				break
			}
		}
	}
	return os.Mkdir(dir, 0o755)
}

// limitLine は、どれかの周が枠切れになっていれば、その上限の行。
func (r *runner) limitLine() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, res := range r.results {
		if res.cause == limited {
			return res.detail
		}
	}
	return ""
}

func (r *runner) note(format string, args ...any) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.notes = append(r.notes, fmt.Sprintf(format, args...))
}

func parallel[T any](n int, f func(i int) T) []T {
	out := make([]T, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Go(func() { out[i] = f(i) })
	}
	wg.Wait()
	return out
}

// full は、検出と変異を並べて回し、検出の項目を裏取りと実験の周で確かめる。
func (r *runner) full(ctx context.Context) {
	mutated := make(chan struct{})
	go func() {
		defer close(mutated)
		r.mutate(ctx)
	}()
	found := r.detect(ctx)
	if r.work.Options.SharedTests {
		<-mutated // 実験の周どうしが、worktree の外の固定のパスを取り合う
	}
	var wg sync.WaitGroup
	wg.Go(func() { r.verify(ctx, found) })
	wg.Go(func() { r.pickUp(ctx, found) })
	wg.Wait()
	<-mutated
	if r.work.Options.Sol && len(found) > 0 {
		r.run(ctx, step{role: opposing, name: "sol", tmpl: tmplReread, model: sol, limit: roundLimit, files: r.work.Target.paths(),
			brief: r.with(func(b *brief) { b.Outputs = r.outputs(r.usable()) })})
	}
}

func (r *runner) with(change func(*brief)) brief {
	b := r.base
	change(&b)
	return b
}

// detect は、読み始める所の違う検出を並べて回し、使える結果を返す。
func (r *runner) detect(ctx context.Context) []result {
	n := detectCount(r.work.Options, r.work.Target)
	a, b := splitFiles(r.work.Target.Files)
	halves := [][]string{a, b}
	per := parallel(n, func(i int) []result {
		name := fmt.Sprintf("s%d", i+1)
		res := r.detectOne(ctx, name, i+1, nil)
		if res.cause != timedOut || len(b) == 0 {
			return []result{res}
		}
		// 同じ run をそのまま回し直すと、同じ所で時間切れになる。見るファイルを分ける
		r.note("%s は時間切れだったので、見るファイルを分けて %sa と %sb で回し直した", name, name, name)
		r.replaced(name)
		return parallel(len(halves), func(k int) result {
			return r.detectOne(ctx, name+string(rune('a'+k)), i+1, halves[k])
		})
	})
	return onlyOK(slices.Concat(per...))
}

func (r *runner) detectOne(ctx context.Context, name string, entry int, only []string) result {
	files := only
	if len(only) == 0 {
		files = r.work.Target.paths()
	}
	return r.run(ctx, step{role: detecting, name: name, tmpl: tmplDetect, model: luna, limit: roundLimit, files: files,
		brief: r.with(func(b *brief) { b.Entry, b.Only = entry, only })})
}

// replaced は、name の結果を、ほかの周で代えたものとして数えない。
func (r *runner) replaced(name string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.results = slices.DeleteFunc(r.results, func(res result) bool { return res.name == name })
}

// pickUp は、どの検出も読んだと書いていない動くコードのファイルを、もう 1 本に読ませる。
func (r *runner) pickUp(ctx context.Context, found []result) {
	if len(found) == 0 {
		return
	}
	outs := make([]ledger.Output, len(found))
	for i, f := range found {
		outs[i] = f.out
	}
	var unread []string
	for _, c := range ledger.CoverageOf(r.work.Target.livePaths(), outs, nil) {
		if len(c.ReadBy) == 0 {
			unread = append(unread, c.Path)
		}
	}
	if len(unread) == 0 {
		return
	}
	r.note("どの検出も読んでいないファイルを gap に読ませた: %s", strings.Join(unread, "・"))
	r.run(ctx, step{role: pickingUp, name: "gap", tmpl: tmplDetect, model: luna, limit: roundLimit, files: unread,
		brief: r.with(func(b *brief) { b.Entry, b.Only, b.Gap = 1, unread, true })})
}

// mutate は、変更した関数をわざと壊して、既存のテストが気づくかを見る周を回す。
func (r *runner) mutate(ctx context.Context) {
	why := r.work.Options.NoMutate
	// 前の回のテストの不足を直した回は、直しがテストだけでも回す (同じ変異を当て直す)
	if why == "" && len(r.work.Target.livePaths()) == 0 && r.work.Options.Notes == "" {
		why = "動くコードの変更が無い"
	}
	if why != "" {
		r.note("変異の検査は回していない: %s", why)
		return
	}
	r.run(ctx, step{role: mutating, name: "m1", tmpl: tmplMutate, model: luna, limit: roundLimit, write: true, brief: r.base,
		idle: func(o ledger.Output) string {
			tried := slices.ContainsFunc(o.Mutations, func(line string) bool { return !strings.Contains(line, "試していない") })
			if !tried && len(o.Items) == 0 {
				return "変異を 1 つも試していない"
			}
			return ""
		}})
}

// verify は検出の項目を裏取りと実験の周に確かめさせる。周が失敗したら、その担当の分だけを、読むだけの裏取りに代える。
func (r *runner) verify(ctx context.Context, found []result) {
	var items []ledger.Item
	for _, f := range found {
		items = append(items, f.out.Items...)
	}
	if len(items) == 0 {
		if len(found) > 0 {
			r.note("検出の項目が 0 件なので、裏取りと実験の周は起こしていない")
		}
		return
	}
	outputs := r.outputs(found)
	liveFiles, _ := r.work.Target.liveSize()
	groups := assign(items, len(found) > 1 && liveFiles > 1 && !r.work.Options.SharedTests)
	parallel(len(groups), func(i int) struct{} {
		suffix := ""
		if len(groups) > 1 {
			suffix = string(rune('a' + i))
		}
		s := step{role: proving, tmpl: tmplVerify, model: luna, limit: roundLimit, idle: noVerdict,
			brief: r.with(func(b *brief) { b.Outputs, b.IDs, b.Others = outputs, groups[i], len(groups) > 1 })}
		exp := s
		exp.name, exp.write = "e1"+suffix, true
		res := r.run(ctx, exp)
		if res.ok() || ctx.Err() != nil || res.cause == limited {
			return struct{}{}
		}
		s.role, s.name, s.tmpl = rereading, "v1"+suffix, tmplReread
		if p := filepath.Join(r.work.rounds(), exp.name, progressFile); fileExists(p) {
			s.brief.Progress = []string{p}
		}
		if r.run(ctx, s).ok() {
			r.note("%s が失敗したので、担当の項目は %s が読むだけで裏取りした (実験はしていない)", exp.name, s.name)
		}
		return struct{}{}
	})
}

func noVerdict(o ledger.Output) string {
	if len(o.Verdicts) == 0 {
		return "担当の項目の判定が 1 つも無い"
	}
	return ""
}

// light は、文言だけの変更を 1 本で見る。
func (r *runner) light(ctx context.Context) {
	r.run(ctx, step{role: detecting, name: "s1", tmpl: tmplLight, model: luna, limit: lightLimit, brief: r.base})
}

// outputs は周の出力のパス。
func (r *runner) outputs(rs []result) []string {
	out := make([]string, len(rs))
	for i, res := range rs {
		out[i] = filepath.Join(r.work.rounds(), res.name, outFile)
	}
	return out
}

func (r *runner) usable() []result { return onlyOK(r.sorted()) }

func onlyOK(rs []result) []result {
	return slices.DeleteFunc(rs, func(res result) bool { return !res.ok() })
}

// sorted は、全部の周の結果を役割の順に並べたもの。
func (r *runner) sorted() []result {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := slices.Clone(r.results)
	slices.SortStableFunc(out, func(a, b result) int {
		return cmp.Or(cmp.Compare(a.role, b.role), strings.Compare(a.name, b.name))
	})
	return out
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}
