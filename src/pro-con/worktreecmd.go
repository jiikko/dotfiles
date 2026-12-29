package main

// pro-con worktree clean — 閉じたカードの PG の worktree を片付ける。既定は一覧を出すだけで、--yes で消してよいものを
// 1 個ずつ取り直して消す。worktree とブランチを消し終えたカードは、pro-con が起動した session (transcript・claude の job・起動の記録の行)
// も消す。dispatcher の予定が毎日 04:00 にこの --yes を回す (止めるのは pro-con config set schedule off)。判定と消し方は package wtclean。

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"pro-con/agents"
	"pro-con/card"
	"pro-con/config"
	"pro-con/diskuse"
	"pro-con/dispatcher"
	"pro-con/live"
	"pro-con/schedule"
	"pro-con/store"
	"pro-con/wtclean"

	"proctree"
	"subproc"
)

const worktreeUsage = `usage: pro-con worktree clean [--yes]
  閉じたカードの PG の worktree (<repo>/.claude/worktrees/pc-<カード>) と session を片付ける。既定は一覧を出すだけ。
  --yes で、消してよいものを 1 個ずつ取り直して消す (未 commit の変更・動いている session・master との比較を消す直前に見直す)。
  ブランチも消すのは、中身が master にあり (祖先か、git cherry が全部 - で、戻す commit が無く、master に重ねても木が変わらない)、名前が worktree-pc-<カード> のときだけ。
  worktree とブランチが消えたカードは、pro-con が起動した session の transcript・claude の job (claude rm)・起動の記録の行も消す。
  master に無い commit があるもの・記録に無いもの・session が動いているものは消さず、理由を並べる。
  設定の disposable_tmp の repo (書かなければ ~/dotfiles) では、worktree の直下の tmp/ の無視されたファイルは残す理由にせず、
  状態の置き場の wtclean-tmp/<repo>/<名前>/ へ退避してから消す。--yes は 30 日を過ぎた退避も消す。`

// worktreeEnv は worktree clean が外から受け取るもの (テストが差し替える)。
type worktreeEnv struct {
	dir   string            // 状態の置き場 (記録・書庫・片付けの印・起動の記録を読む。書くのは受付の箱の forget だけ)
	repos map[string]string // 設定の repo の名前 → パス
	// disposableTmp は worktree の直下の tmp/ の無視されたファイルを退避してから消してよい repo の名前 (設定の disposable_tmp)
	disposableTmp map[string]bool
	sessions      func(ctx context.Context) ([]agents.Session, error)
	procCwds      func(ctx context.Context) ([]string, error) // 動いているプロセスの作業ディレクトリ (lsof)
	projects      string                                      // transcript の置き場 (~/.claude/projects)
	jobsDir       string                                      // claude の job の置き場 (~/.claude/jobs。空なら job を見ない)
	// removeJob は claude の job を消す (本物は claude rm)。nil なら session を消さない (一覧には出す)
	removeJob func(ctx context.Context, id string) error
	// load は残りの欄を埋める (本物は realWorktreeEnv。設定の読み込みと claude の実体の解決で数秒〜30 秒かかる)。nil なら埋まっている。
	// 🚨 --yes の lock を取った後に呼ぶ: 前に呼ぶと、dispatcher の予定の子が lock を取るまでの窓が数秒に広がり、
	// その間に dispatcher が落ちると、次の dispatcher が走っている子を「終わった」と読む (dispatcher/schedule.go の settleOrphan)
	load func(*worktreeEnv) error
}

func runWorktree(args []string, env worktreeEnv, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] != "clean" {
		_, _ = fmt.Fprintln(stderr, worktreeUsage)
		return 2
	}
	fs := flag.NewFlagSet("pro-con worktree clean", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	yes := fs.Bool("yes", false, "")
	if err := fs.Parse(args[1:]); err != nil || fs.NArg() != 0 {
		_, _ = fmt.Fprintln(stderr, worktreeUsage)
		return 2
	}
	if *yes { // dispatcher の予定 (issue 550) と人の手の実行を重ねない。一覧だけなら取らない
		unlock, err := dispatcher.LockWorktreeClean(env.dir)
		if err != nil {
			_, _ = fmt.Fprintln(stderr, "pro-con worktree clean:", err)
			if errors.Is(err, dispatcher.ErrCleanRunning) {
				return schedule.ExitLocked
			}
			return 1
		}
		defer unlock()
	}
	if env.load != nil {
		if err := env.load(&env); err != nil {
			_, _ = fmt.Fprintln(stderr, "pro-con worktree clean:", err)
			return 1
		}
	}
	ctx := context.Background()
	fresh := func(ctx context.Context) (wtclean.Inputs, error) { return worktreeInputs(ctx, env, stderr) }
	in, err := fresh(ctx)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "pro-con worktree clean:", err)
		return 1
	}
	vs, scanErr := wtclean.Scan(ctx, in)
	printVerdicts(stdout, vs)
	if scanErr != nil {
		_, _ = fmt.Fprintln(stderr, "pro-con worktree clean:", scanErr)
	}
	removing := map[string]bool{} // この一覧で worktree とブランチを消すもの (その session も消す側に並べる)
	for _, v := range vs {
		if v.Action == wtclean.RemoveAll {
			removing[v.Path] = true
		}
	}
	svs := wtclean.ScanSessions(ctx, in, removing)
	printSessionVerdicts(stdout, svs)
	rc := exitOf(scanErr)
	if !*yes {
		if n, m := countRemovable(vs), countRemovableSessions(svs); n+m > 0 {
			_, _ = fmt.Fprintf(stdout, "\n消すには: pro-con worktree clean --yes (worktree %d 個・session %d 枚分を 1 つずつ取り直して消す)\n", n, m)
		}
		return rc
	}
	_, _ = fmt.Fprintln(stdout)
	var sum cleanSummary
	sum.kept = len(vs) - countRemovable(vs)
	err = wtclean.Clean(ctx, vs, wtclean.Options{StateDir: env.dir, Fresh: fresh}, func(r wtclean.Result) {
		_, _ = fmt.Fprintf(stdout, "%s %s: %s\n", r.Outcome, r.Verdict.Name, r.Detail)
		sum.tree(r.Outcome)
		if r.Outcome == wtclean.Failed {
			rc = 1
		}
	})
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "pro-con worktree clean:", err)
		return 1
	}
	if env.removeJob != nil {
		if code := cleanWorktreeSessions(ctx, env, fresh, svs, &sum, stdout, stderr); code > rc {
			rc = code
		}
	}
	gone, err := wtclean.PruneTmpStash(env.dir, time.Now())
	for _, p := range gone {
		_, _ = fmt.Fprintf(stdout, "tmp/ の退避を消した (%d 日を過ぎた): %s\n", int(wtclean.TmpKeep/(24*time.Hour)), p)
	}
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "pro-con worktree clean: tmp/ の退避を消せない:", err)
		rc = max(rc, 1)
	}
	_, _ = fmt.Fprintln(stdout, sum.line(rc))
	return rc
}

// cleanSummary は --yes で消した・残した・失敗した数 (worktree と session)。
type cleanSummary struct {
	removed, kept, failed   int // worktree (残したは一覧で消さない側 + 取り直したら消さないもの)
	sessRemoved, sessFailed int
}

// tree は worktree 1 個の結果を数える (取り直したら消さないものは残した側)。
func (s *cleanSummary) tree(o wtclean.Outcome) {
	switch o {
	case wtclean.Removed, wtclean.TreeRemoved:
		s.removed++
	case wtclean.Skipped, wtclean.Held:
		s.kept++
	case wtclean.Failed:
		s.failed++
	}
}

// session はカード 1 枚の session の結果を数える。
func (s *cleanSummary) session(o wtclean.Outcome) {
	switch o {
	case wtclean.Removed, wtclean.TreeRemoved:
		s.sessRemoved++
	case wtclean.Failed:
		s.sessFailed++
	case wtclean.Skipped, wtclean.Held: // 取り直したら残すカード (worktree を消せなかった等)。数に入れない
	}
}

// line は最後の 1 行 (dispatcher の予定がそのまま記録する。schedule.ResultLine)。
func (s cleanSummary) line(rc int) string {
	return schedule.ResultLine(fmt.Sprintf("worktree 消した %d・残した %d・失敗 %d / session 消した %d 枚・失敗 %d 枚",
		s.removed, s.kept, s.failed, s.sessRemoved, s.sessFailed), rc)
}

// cleanWorktreeSessions は worktree とブランチを消し終えたカードの session を消す (svs は一覧で出した判定)。
func cleanWorktreeSessions(ctx context.Context, env worktreeEnv, fresh func(context.Context) (wtclean.Inputs, error),
	svs []wtclean.SessionVerdict, sum *cleanSummary, stdout, stderr io.Writer) int {
	rc := 0
	// worktree を消し終えてから材料を取り直して session を判定する (消せなかった worktree のカードの session は消さない)
	in, err := fresh(ctx)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "pro-con worktree clean:", err)
		return 1
	}
	opt := wtclean.SessionOptions{StateDir: env.dir, Fresh: fresh, RemoveJob: env.removeJob, Forget: func(id string, sids []string) error {
		_, err := store.Submit(env.dir, store.Request{Kind: store.KindForget, CardID: id, Sessions: sids, At: time.Now()})
		return err
	}}
	now := wtclean.ScanSessions(ctx, in, nil)
	for _, v := range now { // 一覧では消す側だったが、worktree を消せなかった等で取り直したら残すもの (黙って飛ばさない)
		if !v.Removable() && slices.ContainsFunc(svs, func(l wtclean.SessionVerdict) bool { return l.CardID == v.CardID && l.Removable() }) {
			_, _ = fmt.Fprintf(stdout, "%s %s の session: %s\n", wtclean.Skipped, v.CardID, v.Why)
		}
	}
	err = wtclean.CleanSessions(ctx, now, opt, func(v wtclean.SessionVerdict, o wtclean.Outcome, detail string) {
		_, _ = fmt.Fprintf(stdout, "%s %s の session: %s\n", o, v.CardID, detail)
		sum.session(o)
		if o == wtclean.Failed {
			rc = 1
		}
	})
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "pro-con worktree clean:", err)
		return 1
	}
	return rc
}

// worktreeInputs は判定の材料を読む (記録と書庫・動いている session・cwd)。session を読めないときは失敗にする (0 本と読まない)。
func worktreeInputs(ctx context.Context, env worktreeEnv, stderr io.Writer) (wtclean.Inputs, error) {
	st, err := store.Load(env.dir)
	if err != nil {
		return wtclean.Inputs{}, fmt.Errorf("記録を読めない: %w", err)
	}
	arch, err := store.LoadArchive(env.dir)
	if err != nil { // 読めない行は飛ばされる (そのカードは記録に無い扱い = 消さない側)
		_, _ = fmt.Fprintln(stderr, "pro-con worktree clean:", err)
	}
	cards := map[string]card.Card{}
	for _, c := range arch {
		cards[c.ID] = c
	}
	for _, c := range st.Cards { // 記録にあれば記録を正とする (store.Find と同じ)
		cards[c.ID] = c
	}
	ss, err := env.sessions(ctx)
	if err != nil {
		return wtclean.Inputs{}, fmt.Errorf("動いている session を読めない (読めないまま消さない): %w", err)
	}
	procs, err := env.procCwds(ctx)
	if err != nil {
		return wtclean.Inputs{}, fmt.Errorf("プロセスの作業ディレクトリを読めない (読めないまま消さない): %w", err)
	}
	purged, err := store.LoadPurged(env.dir)
	if err != nil { // 読めない行は飛ばされる (そのカードは記録に無い扱い = 消さない側)
		_, _ = fmt.Fprintln(stderr, "pro-con worktree clean:", err)
	}
	var owned []wtclean.Owned
	regPath := filepath.Join(env.dir, live.RegistryFile)
	for _, load := range []func(string) ([]live.Owned, error){live.LoadRegistry, live.LoadRetired} {
		reg, err := load(regPath)
		if err != nil {
			return wtclean.Inputs{}, fmt.Errorf("起動の記録を読めない (読めないまま消さない): %w", err)
		}
		for _, o := range reg {
			owned = append(owned, wtclean.Owned{ID: o.ID, SessionID: o.SessionID, CardID: o.CardID})
		}
	}
	cwd, _ := os.Getwd()
	return wtclean.Inputs{Repos: env.repos, Cards: cards, Sessions: ss, Cwd: cwd, ProcCwds: procs,
		Purged: purged, Owned: owned, Projects: env.projects, JobsDir: env.jobsDir, DisposableTmp: env.disposableTmp}, nil
}

// lsofCwds は自分が見えるプロセスの作業ディレクトリを lsof で読む (実測 2026-09-26: 850 本で 0.2 秒)。
// 出力の形は -F n の「n<パス>」の行。1 行も読めなければ失敗にする (0 本と読まない)。
func lsofCwds(ctx context.Context) ([]string, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	out, err := subproc.CommandContext(ctx, "lsof", "-w", "-a", "-d", "cwd", "-F", "n").Output()
	var cwds []string
	for _, l := range strings.Split(string(out), "\n") {
		if p, ok := strings.CutPrefix(l, "n"); ok && p != "" {
			cwds = append(cwds, proctree.UnescapeLsofName(p))
		}
	}
	if len(cwds) == 0 {
		return nil, fmt.Errorf("lsof が作業ディレクトリを 1 つも返さない: %w", err)
	}
	return cwds, nil
}

func printVerdicts(w io.Writer, vs []wtclean.Verdict) {
	var rm, keep []wtclean.Verdict
	for _, v := range vs {
		if v.Removable() {
			rm = append(rm, v)
		} else {
			keep = append(keep, v)
		}
	}
	_, _ = fmt.Fprintf(w, "消してよい (%d 個):\n", len(rm))
	for _, v := range rm {
		what := "worktree とブランチ " + v.Branch
		if v.Action == wtclean.RemoveTree {
			what = "worktree だけ (ブランチを残す: " + v.BranchWhy + ")"
		}
		_, _ = fmt.Fprintf(w, "  %s (%s / %s): %s — %s\n", v.Name, v.CardID, v.Repo, what, v.Why)
	}
	_, _ = fmt.Fprintf(w, "消さない (%d 個):\n", len(keep))
	for _, v := range keep {
		id := v.CardID
		if id == "" {
			id = "カード不明"
		}
		_, _ = fmt.Fprintf(w, "  %s (%s / %s): %s\n", v.Name, id, v.Repo, v.Why)
	}
}

// printSessionVerdicts は session の片付けの一覧 (消すものは transcript の数と大きさ・claude の job の数まで)。
func printSessionVerdicts(w io.Writer, vs []wtclean.SessionVerdict) {
	var rm, keep []wtclean.SessionVerdict
	for _, v := range vs {
		if v.Removable() {
			rm = append(rm, v)
		} else {
			keep = append(keep, v)
		}
	}
	_, _ = fmt.Fprintf(w, "\nsession を消してよいカード (%d 枚):\n", len(rm))
	for _, v := range rm {
		gone := ""
		if v.Purged {
			gone = "・記録から消したカード"
		}
		_, _ = fmt.Fprintf(w, "  %s (%s%s): session %d 本・transcript %d 個 (%s)・claude の job %d 本 — %s\n",
			v.CardID, v.Repo, gone, len(v.Sessions), len(v.Transcripts), diskuse.Human(v.Bytes), len(v.Jobs), v.Why)
		for _, p := range v.Transcripts { // transcript は消すと戻せないので、消す物を全部並べる
			_, _ = fmt.Fprintf(w, "      transcript %s\n", p)
		}
		for _, j := range v.Jobs {
			_, _ = fmt.Fprintf(w, "      claude rm %s\n", j)
		}
	}
	_, _ = fmt.Fprintf(w, "session を消さないカード (%d 枚):\n", len(keep))
	for _, v := range keep {
		_, _ = fmt.Fprintf(w, "  %s (%s): %s\n", v.CardID, orDashCLI(v.Repo), v.Why)
	}
}

func countRemovableSessions(vs []wtclean.SessionVerdict) int {
	n := 0
	for _, v := range vs {
		if v.Removable() {
			n++
		}
	}
	return n
}

func countRemovable(vs []wtclean.Verdict) int {
	n := 0
	for _, v := range vs {
		if v.Removable() {
			n++
		}
	}
	return n
}

func exitOf(err error) int {
	if err != nil {
		return 1
	}
	return 0
}

// realWorktreeEnv は本物の置き場・設定の repo・claude の実体で読む session。
func realWorktreeEnv(home string) (worktreeEnv, error) {
	cfg, err := config.Load(config.DefaultPath(home))
	if err != nil {
		return worktreeEnv{}, fmt.Errorf("設定を読めない: %w", err)
	}
	repos := discoverPaths(cfg, home)
	cl, err := dispatcher.ResolveClaude(context.Background(), home) // 家の cwd で解決する (resolveClaude と同じ)
	if err != nil {
		return worktreeEnv{}, err
	}
	jobs := filepath.Join(home, ".claude", "jobs")
	return worktreeEnv{dir: liveDir(home), repos: repos, disposableTmp: disposableTmpRepos(cfg, home, repos), sessions: func(ctx context.Context) ([]agents.Session, error) {
		return agents.List(ctx, agents.ExecRunner(cl.Path), jobs)
	}, procCwds: lsofCwds, projects: filepath.Join(home, ".claude", "projects"), jobsDir: jobs, removeJob: wtclean.ClaudeRemover(cl.Path, jobs)}, nil
}

// worktreeOps は dispatcher が閉じた・削除したカードの PG の worktree を見る・片付ける口 (dispatcher.WorktreeOps)。
// 判定の材料は pro-con worktree clean と同じ集め方 (worktreeInputs)。
type worktreeOps struct{ env worktreeEnv }

func (o worktreeOps) Unlanded(ctx context.Context, repoPath string, c card.Card) (string, error) {
	return wtclean.Unlanded(ctx, repoPath, card.SessionName(c))
}

// Settle は worktree-clean.lock を取ってから片付ける (予定の worktree clean --yes と重ねない。取れなければ片付けず理由を返す)。
func (o worktreeOps) Settle(ctx context.Context, repoName string, c card.Card) wtclean.Result {
	path := card.WorktreePath(o.env.repos[repoName], c)
	if path == "" {
		return wtclean.Result{Outcome: wtclean.Skipped, Detail: wtclean.NoWorktree}
	}
	unlock, err := dispatcher.LockWorktreeClean(o.env.dir)
	if err != nil {
		return wtclean.Result{Verdict: wtclean.Verdict{Repo: repoName, Path: path, Name: filepath.Base(path)}, Outcome: wtclean.Failed,
			Detail: "pro-con worktree clean と重なるので片付けない: " + err.Error()}
	}
	defer unlock()
	return wtclean.Settle(ctx, repoName, path, o.options())
}

// Decide は人が設定画面で決めた worktree を消す (remove) か残す。worktree-clean.lock を取ってから動かす。
func (o worktreeOps) Decide(v wtclean.Verdict, remove bool) (wtclean.Result, error) {
	unlock, err := dispatcher.LockWorktreeClean(o.env.dir)
	if err != nil {
		return wtclean.Result{}, fmt.Errorf("pro-con worktree clean と重なるので動かさない: %w", err)
	}
	defer unlock()
	ctx := context.Background()
	if remove {
		return wtclean.Discard(ctx, v, o.options()), nil
	}
	return wtclean.Hold(ctx, v, o.options(), time.Now()), nil
}

// Scan は残した worktree と理由の一覧 (pro-con worktree clean の一覧と同じ)。
func (o worktreeOps) Scan() ([]wtclean.Verdict, error) {
	ctx := context.Background()
	in, err := worktreeInputs(ctx, o.env, io.Discard)
	if err != nil {
		return nil, err
	}
	return wtclean.Scan(ctx, in)
}

func (o worktreeOps) options() wtclean.Options {
	return wtclean.Options{StateDir: o.env.dir, Fresh: func(ctx context.Context) (wtclean.Inputs, error) {
		return worktreeInputs(ctx, o.env, io.Discard)
	}}
}

// lazyWorktreeOps は画面の設定画面が使う worktreeOps を、初めて使うときに組む (realWorktreeEnv は claude の実体の解決で
// 数秒〜30 秒かかるので、画面の起動を待たせない)。組めなければ次に使うときに組み直す。
type lazyWorktreeOps struct {
	home string
	mu   sync.Mutex
	ops  *worktreeOps
}

func (l *lazyWorktreeOps) get() (worktreeOps, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.ops == nil {
		env, err := realWorktreeEnv(l.home)
		if err != nil {
			return worktreeOps{}, err
		}
		l.ops = &worktreeOps{env}
	}
	return *l.ops, nil
}

func (l *lazyWorktreeOps) Scan() ([]wtclean.Verdict, error) {
	o, err := l.get()
	if err != nil {
		return nil, err
	}
	return o.Scan()
}

func (l *lazyWorktreeOps) Decide(v wtclean.Verdict, remove bool) (wtclean.Result, error) {
	o, err := l.get()
	if err != nil {
		return wtclean.Result{}, err
	}
	return o.Decide(v, remove)
}
