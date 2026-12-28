package tmpclean

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"path/filepath"
	"sort"
	"strings"
)

// 終了コード (tmpclean 独自。doctor の exitcode とは意味が違う)。
const (
	exitOK           = 0 // 走り切った。移せなかったものも無い (残したものは理由つきで出る)
	exitFailed       = 1 // 走り切ったが、移せなかったものがある (権限・別ボリューム)
	exitStopped      = 2 // 前提の検査で止めた。1 件も移していない (引数の誤り・判定不能・承認の不一致・古い plan)
	exitEnv          = 3 // 実行環境の失敗 (書き出し)
	exitStoppedMoved = 4 // 途中で止めた。一部は移した
)

const usage = `使い方:
  tmpclean count [-json]
      一時領域 (Claude Code の scratchpad の根・$TMPDIR) を数える。何も動かさない
  tmpclean prefs-shapes [-days 7] [-json]
      ~/Library/Preferences の直下の、名前に UUID を含む plist (com.apple. を除く) を、名前の形 (UUID を <UUID> に置き換えた名前) ごとに数える。
      形ごとに件数・N 日より古い件数・空 / 中身あり / 判定できない の件数を出す。何も動かさない
  tmpclean gone-sources [-days 7] [-json]
      ~/.cache・~/Library/Caches・~/.local/state の下で、元のファイルのパスを名前に持つもの (nvim の luac・undo・swap、Python の pyc など) を
      置き場ごとに数える。元のファイルが無い件数 (gone)・そのうち N 日より古い件数 (old)・在るか分からない件数 (unknown) と、old の大きさ・
      元の場所 (今も在る一番近い dir) を出す。kind が history の置き場は、消すと作り直せないもの (編集の履歴・復旧用のファイル) を含む。
      読めなかった dir は最後に挙げる (中は数に入っていない)。何も動かさない
  tmpclean plan -kinds session,tmpdir,derived-data,prefs,gone-source -out <dir> [-session-days 7] [-tmpdir-days 3]
                [-prefs-shape <形> ...] [-prefs-days 7] [-prefs-nonempty]
                [-gone-dir <置き場> ...] [-gone-days 7] [-gone-history] [-kept-detail] [-json]
      移す候補を選び、<dir>/plan-<ID>.json に書く。何も動かさない。
      derived-data は Xcode の DerivedData のうち、持ち主 (info.plist の WorkspacePath) が消えたもの (古さでは選ばない)。
      prefs は prefs-shapes の形を -prefs-shape で 1 つ以上選び、その形の N 日より古い空の plist を選ぶ (-prefs-nonempty で中身のあるものも)。
      gone-source は gone-sources の置き場 (place) を -gone-dir で 1 つ以上選び、元のファイルが無く N 日より古いキャッシュを選ぶ
      (-gone-history で、作り直せない履歴も)。
      -kept-detail は残した理由ごとの件数・容量と大きい順のパスを kept_detail の行に出す (理由ごとに上位 10 件。-json は全部)。
      残したものを全部歩いて測るので、DerivedData が大きいと数分かかる。測っている間も plan の 1 時間の期限は進む
      (内訳を見るための plan と、apply する plan を分けてよい)。
      種類の根 (scratchpad・TMPDIR・DerivedData・Preferences) と -gone-dir の置き場を読めなければ、0 件にせず止める (2)。
      session を選ばなければ scratchpad の根は見ない
  tmpclean apply -plan <dir>/plan-<ID>.json -approve <ID> [-json]
      plan に載っていて今も候補であるものだけを、1 件ずつ判定し直してからゴミ箱 (~/.Trash/tmpclean-…) へ移す。
      移した記録は plan と同じ dir の moved-<ID>.jsonl
  tmpclean sweep [-days 3] [-json]
      $TMPDIR の直下の空の TemporaryDirectory.* (Swift のツールチェーンが残す) を承認なしで消す (ゴミ箱を経由しない)。
      消すのは空か空の .keep-directory だけのもので、N 日より古く、開かれておらず、動いている Swift のツールの起動より前に作られたもの

  tmpclean worktrees [-root <dir>]... [-days 7] [-json]
      根 (省くと ~/src と ~/dotfiles) の下の repo と submodule の git worktree を数え、candidate (消す候補) / ask (別に聞く) /
      prunable (実体の無い登録) / keep (残す。理由つき) に分ける。登録の無い残骸 (orphans) も出す。何も動かさない
      (消すのは skill cleanup-tmp-dir が承認を取ってから、wt_tool か git --git-dir=<git_dir> worktree remove <path> で)。
      complete が false なら、列挙か判定に失敗した枝がある (failures)。0 件と未完了を分けて読む

終了コード: 0 = 走り切った / 1 = 移せなかったものがある (worktrees では、列挙か判定に失敗した枝がある) /
            2 = 前提の検査で止めた (1 件も移していない。worktrees では、根を 1 つも読めない) /
            3 = 実行環境の失敗 / 4 = 途中で止めた (一部は移した)
`

// Run は CLI の本体。cmd/tmpclean の main はこれを呼んで終了コードで終わるだけ。
func Run(args []string, stdout, stderr io.Writer) int {
	return run(context.Background(), prodDeps(), args, stdout, stderr)
}

func run(ctx context.Context, d deps, args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, usage)
		return exitStopped
	}
	switch args[0] {
	case "count":
		return runCount(d, args[1:], stdout, stderr)
	case "plan":
		return runPlan(ctx, d, args[1:], stdout, stderr)
	case "prefs-shapes":
		return runPrefsShapes(d, args[1:], stdout, stderr)
	case "gone-sources":
		return runGoneSources(ctx, d, args[1:], stdout, stderr)
	case "apply":
		return runApply(ctx, d, args[1:], stdout, stderr)
	case "sweep":
		return runSweep(ctx, d, args[1:], stdout, stderr)
	case "worktrees":
		return runWorktrees(ctx, d, args[1:], stdout, stderr)
	case "-h", "-help", "--help", "help":
		fmt.Fprint(stdout, usage)
		return exitOK
	default:
		fmt.Fprintf(stderr, "知らないサブコマンド: %s\n%s", args[0], usage)
		return exitStopped
	}
}

func newFlags(name string, stderr io.Writer) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() { fmt.Fprint(stderr, usage) }
	return fs
}

// stopped は止めた理由を出し、終了コードを返す。stopError でないもの (想定外の失敗) は実行環境の失敗として扱う。
func stopped(stderr io.Writer, err error, movedAny bool) int {
	fmt.Fprintf(stderr, "止めた: %v\n", err)
	switch {
	case movedAny:
		return exitStoppedMoved
	case isStop(err):
		return exitStopped
	default:
		return exitEnv
	}
}

func writeJSON(stdout, stderr io.Writer, v any) int {
	enc := json.NewEncoder(stdout)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		fmt.Fprintf(stderr, "JSON を書けない: %v\n", err)
		return exitEnv
	}
	return exitOK
}

func runCount(d deps, args []string, stdout, stderr io.Writer) int {
	fs := newFlags("count", stderr)
	asJSON := fs.Bool("json", false, "")
	if err := fs.Parse(args); err != nil || fs.NArg() > 0 {
		return exitStopped
	}
	rep, err := count(context.Background(), d)
	if err != nil {
		return stopped(stderr, err, false)
	}
	if *asJSON {
		return writeJSON(stdout, stderr, rep)
	}
	printArea := func(label string, c AreaCount) {
		fmt.Fprintf(stdout, "%s: %s\n  total: %d / top_level: %d / empty_dirs: %d / bytes: %d / unreadable: %d\n",
			label, c.Root, c.Total, c.TopLevel, c.EmptyDirs, c.Bytes, c.Unreadable)
		for _, p := range append(c.Projects, c.Prefixes...) {
			fmt.Fprintf(stdout, "  %7d %s\n", p.Count, p.Name)
		}
	}
	printArea("session", rep.Session)
	if rep.Tmpdir != nil {
		printArea("tmpdir", *rep.Tmpdir)
	} else {
		fmt.Fprintf(stdout, "tmpdir: (数えない: %s)\n", rep.TmpdirSkipped)
	}
	fmt.Fprintf(stdout, "other_private_tmp (消さない): %d\n", rep.OtherPrivate)
	return exitOK
}

type planOutput struct {
	ID       string         `json:"id"`
	Path     string         `json:"path"`
	Counts   map[string]int `json:"counts"`
	Kept     map[string]int `json:"kept"`
	Entries  []entry        `json:"entries"`
	Settings selection      `json:"selection"`
	// KeptDetail は -kept-detail のときだけ。残した理由ごとの件数・容量と、大きい順の全部のパス
	KeptDetail []keptReason `json:"kept_detail,omitempty"`
}

type keptReason struct {
	Reason string     `json:"reason"`
	Count  int        `json:"count"`
	Bytes  int64      `json:"bytes"`
	Paths  []keptPath `json:"paths"`
}

type keptPath struct {
	Path  string `json:"path"`
	Bytes int64  `json:"bytes"`
	// Partial は一部を読めなかった (Bytes は読めた分だけの合計)
	Partial bool `json:"partial,omitempty"`
}

// keptDetailTop は -kept-detail の文字の出力で、理由ごとに出すパスの数 (JSON は全部)
const keptDetailTop = 10

// keptDetail は残した理由ごとに容量を測って並べる。全部の dir を歩くので、指定したときだけ呼ぶ (DerivedData は 1 つで数十万ファイル)
func keptDetail(ctx context.Context, ks []kept) []keptReason {
	by := map[string]*keptReason{}
	for _, k := range ks {
		r := by[k.reason]
		if r == nil {
			r = &keptReason{Reason: k.reason}
			by[k.reason] = r
		}
		n, ok := pathBytes(ctx, k.path)
		r.Count++
		r.Bytes += n
		r.Paths = append(r.Paths, keptPath{Path: k.path, Bytes: n, Partial: !ok})
	}
	out := make([]keptReason, 0, len(by))
	for _, r := range by {
		sort.SliceStable(r.Paths, func(i, j int) bool {
			if r.Paths[i].Bytes != r.Paths[j].Bytes {
				return r.Paths[i].Bytes > r.Paths[j].Bytes
			}
			return r.Paths[i].Path < r.Paths[j].Path
		})
		out = append(out, *r)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Bytes != out[j].Bytes {
			return out[i].Bytes > out[j].Bytes
		}
		return out[i].Reason < out[j].Reason
	})
	return out
}

func runPlan(ctx context.Context, d deps, args []string, stdout, stderr io.Writer) int {
	fs := newFlags("plan", stderr)
	kinds := fs.String("kinds", "", "session,tmpdir,derived-data,prefs,gone-source のどれか (カンマ区切り)")
	out := fs.String("out", "", "plan を書く dir")
	sessionDays := fs.Int("session-days", 7, "")
	tmpdirDays := fs.Int("tmpdir-days", 3, "")
	var prefsShapesArg []string
	fs.Func("prefs-shape", "prefs の形 (繰り返せる)", func(v string) error {
		prefsShapesArg = append(prefsShapesArg, v)
		return nil
	})
	prefsDays := fs.Int("prefs-days", 7, "")
	prefsNonEmpty := fs.Bool("prefs-nonempty", false, "")
	var goneDirs []string
	fs.Func("gone-dir", "gone-source の置き場 (繰り返せる)", func(v string) error {
		goneDirs = append(goneDirs, v)
		return nil
	})
	goneDays := fs.Int("gone-days", 7, "")
	goneHistory := fs.Bool("gone-history", false, "")
	withKeptDetail := fs.Bool("kept-detail", false, "")
	asJSON := fs.Bool("json", false, "")
	if err := fs.Parse(args); err != nil || fs.NArg() > 0 {
		return exitStopped
	}
	if *out == "" {
		fmt.Fprintln(stderr, "-out が要る")
		return exitStopped
	}
	sel := selection{Kinds: splitKinds(*kinds), SessionDays: *sessionDays, TmpdirDays: *tmpdirDays}
	given := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { given[f.Name] = true })
	for name, kind := range map[string]string{"prefs-days": kindPrefs, "gone-days": kindGone} {
		if given[name] && !sel.has(kind) {
			fmt.Fprintf(stderr, "-%s は -kinds に %s があるときだけ使える\n", name, kind)
			return exitStopped
		}
	}
	if sel.has(kindPrefs) || len(prefsShapesArg) > 0 || *prefsNonEmpty {
		// prefs を選ばない plan の selection (と ID) には、prefs の条件を何も書かない
		sel.PrefsShapes, sel.PrefsDays, sel.PrefsNonEmpty = prefsShapesArg, *prefsDays, *prefsNonEmpty
	}
	if sel.has(kindGone) || len(goneDirs) > 0 || *goneHistory {
		sel.GoneDirs, sel.GoneDays, sel.GoneHistory = goneDirs, *goneDays, *goneHistory
	}
	if err := sel.validate(); err != nil {
		return stopped(stderr, err, false)
	}
	w, err := gatherWorld(ctx, d, sel)
	if err != nil {
		return stopped(stderr, err, false)
	}
	entries, ks := candidates(w, sel)
	p, err := newPlan(w.now, sel, entries)
	if err != nil {
		return stopped(stderr, err, false)
	}
	path, err := writePlan(*out, p)
	if err != nil {
		return stopped(stderr, err, false)
	}
	o := planOutput{ID: p.ID, Path: path, Counts: map[string]int{}, Kept: map[string]int{}, Entries: p.Entries, Settings: sel}
	for _, e := range p.Entries {
		o.Counts[e.Kind]++
	}
	for _, k := range ks {
		o.Kept[k.reason]++
	}
	if *withKeptDetail {
		o.KeptDetail = keptDetail(ctx, ks)
	}
	if *asJSON {
		return writeJSON(stdout, stderr, o)
	}
	fmt.Fprintf(stdout, "plan: %s\nid: %s\n", path, p.ID)
	for _, k := range sel.Kinds {
		fmt.Fprintf(stdout, "candidates.%s: %d\n", k, o.Counts[k])
	}
	for _, line := range sortedCounts(o.Kept) {
		fmt.Fprintf(stdout, "kept (%s): %d\n", line.key, line.n)
	}
	for _, r := range o.KeptDetail {
		fmt.Fprintf(stdout, "kept_detail (%s): %d 件 / %d bytes\n", r.Reason, r.Count, r.Bytes)
		for i, kp := range r.Paths {
			if i == keptDetailTop {
				fmt.Fprintf(stdout, "  … ほか %d 件 (-json で全部)\n", len(r.Paths)-keptDetailTop)
				break
			}
			partial := ""
			if kp.Partial {
				partial = " (一部を読めない)"
			}
			fmt.Fprintf(stdout, "  %14d %s%s\n", kp.Bytes, kp.Path, partial)
		}
	}
	for _, e := range p.Entries {
		fmt.Fprintf(stdout, "candidate (%s): %s\n", e.Kind, e.Path)
	}
	return exitOK
}

type applyOutput struct {
	ID      string         `json:"id"`
	Moved   []moved        `json:"moved"`
	Kept    map[string]int `json:"kept"`
	Failed  []failure      `json:"failed"`
	Stopped string         `json:"stopped,omitempty"`
	Exit    int            `json:"exit"`
}

type failure struct {
	Path   string `json:"path"`
	Reason string `json:"reason"`
}

func runApply(ctx context.Context, d deps, args []string, stdout, stderr io.Writer) int {
	fs := newFlags("apply", stderr)
	planPath := fs.String("plan", "", "plan ファイル")
	approve := fs.String("approve", "", "承認した plan の ID")
	asJSON := fs.Bool("json", false, "")
	if err := fs.Parse(args); err != nil || fs.NArg() > 0 {
		return exitStopped
	}
	if *planPath == "" || *approve == "" {
		fmt.Fprintln(stderr, "-plan と -approve が要る")
		return exitStopped
	}
	p, err := readPlan(*planPath, *approve, d.now())
	if err != nil {
		return stopped(stderr, err, false)
	}
	res := apply(ctx, d, p, filepath.Dir(*planPath))
	code := exitOK
	switch {
	case res.stopped != nil && len(res.moved) > 0:
		code = exitStoppedMoved
	case res.stopped != nil && isStop(res.stopped):
		code = exitStopped
	case res.stopped != nil:
		code = exitEnv
	case len(res.failed) > 0:
		code = exitFailed
	}
	o := applyOutput{ID: p.ID, Moved: res.moved, Kept: map[string]int{}, Failed: []failure{}, Exit: code}
	if o.Moved == nil {
		o.Moved = []moved{}
	}
	for _, k := range res.kept {
		o.Kept[k.reason]++
	}
	for _, f := range res.failed {
		o.Failed = append(o.Failed, failure{Path: f.path, Reason: f.reason})
	}
	if res.stopped != nil {
		o.Stopped = res.stopped.Error()
	}
	if *asJSON {
		if rc := writeJSON(stdout, stderr, o); rc != exitOK {
			return rc
		}
		return code
	}
	for _, m := range res.moved {
		fmt.Fprintf(stdout, "moved: %s -> %s\n", m.From, m.To)
	}
	for _, k := range res.kept {
		fmt.Fprintf(stdout, "kept (%s): %s\n", k.reason, k.path)
	}
	for _, f := range res.failed {
		fmt.Fprintf(stdout, "failed (%s): %s\n", f.reason, f.path)
	}
	fmt.Fprintf(stdout, "moved: %d / kept: %d / failed: %d\n", len(res.moved), len(res.kept), len(res.failed))
	if res.stopped != nil {
		fmt.Fprintf(stderr, "止めた: %v\n", res.stopped)
	}
	return code
}

func runPrefsShapes(d deps, args []string, stdout, stderr io.Writer) int {
	fs := newFlags("prefs-shapes", stderr)
	days := fs.Int("days", 7, "")
	asJSON := fs.Bool("json", false, "")
	if err := fs.Parse(args); err != nil || fs.NArg() > 0 {
		return exitStopped
	}
	rep, err := prefsShapes(d, *days)
	if err != nil {
		return stopped(stderr, err, false)
	}
	if *asJSON {
		return writeJSON(stdout, stderr, rep)
	}
	if rep.Root == "" {
		fmt.Fprintln(stdout, "prefs: (Preferences の dir が無い)")
		return exitOK
	}
	fmt.Fprintf(stdout, "prefs: %s\n  total: %d / shapes: %d / old は %d 日より古い件数\n", rep.Root, rep.Total, len(rep.Shapes), rep.Days)
	fmt.Fprintf(stdout, "  %7s %7s %7s %9s %7s %10s  %-10s  %s\n", "count", "old", "empty", "non_empty", "unknown", "bytes", "newest", "shape")
	for _, s := range rep.Shapes {
		fmt.Fprintf(stdout, "  %7d %7d %7d %9d %7d %10d  %-10s  %s\n", s.Count, s.Old, s.Empty, s.NonEmpty, s.Unknown, s.Bytes,
			s.Newest.Format("2006-01-02"), s.Shape)
	}
	return exitOK
}

func runGoneSources(ctx context.Context, d deps, args []string, stdout, stderr io.Writer) int {
	fs := newFlags("gone-sources", stderr)
	days := fs.Int("days", 7, "")
	asJSON := fs.Bool("json", false, "")
	if err := fs.Parse(args); err != nil || fs.NArg() > 0 {
		return exitStopped
	}
	rep, err := goneSources(ctx, d, *days)
	if err != nil {
		return stopped(stderr, err, false)
	}
	if *asJSON {
		return writeJSON(stdout, stderr, rep)
	}
	fmt.Fprintf(stdout, "gone-sources: %s\n  places: %d / unreadable: %d / old は元のファイルが無く %d 日より古い件数\n",
		strings.Join(rep.Roots, " "), len(rep.Places), len(rep.Unreadable), rep.Days)
	fmt.Fprintf(stdout, "  %7s %7s %7s %7s %12s  %-7s  %s\n", "count", "gone", "old", "unknown", "bytes", "kind", "place")
	for _, g := range rep.Places {
		kind := "cache"
		if g.History {
			kind = "history"
		}
		fmt.Fprintf(stdout, "  %7d %7d %7d %7d %12d  %-7s  %s\n", g.Count, g.Gone, g.Old, g.Unknown, g.Bytes, kind, g.Place)
		for _, o := range g.Origins {
			fmt.Fprintf(stdout, "  %31d 件の元の場所: %s\n", o.Count, o.Name)
		}
	}
	for _, p := range rep.Unreadable {
		fmt.Fprintf(stdout, "  読めない: %s\n", p)
	}
	return exitOK
}

func splitKinds(s string) []string {
	var out []string
	for _, k := range strings.Split(s, ",") {
		if k = strings.TrimSpace(k); k != "" {
			out = append(out, k)
		}
	}
	return out
}

type keyCount struct {
	key string
	n   int
}

func sortedCounts(m map[string]int) []keyCount {
	out := make([]keyCount, 0, len(m))
	for k, n := range m {
		out = append(out, keyCount{k, n})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].key < out[j].key })
	return out
}

type sweepOutput struct {
	Removed []string       `json:"removed"`
	Kept    map[string]int `json:"kept"`
	Failed  []failure      `json:"failed"`
	Limit   string         `json:"limit,omitempty"` // 消してよい範囲を決めた一番古い Swift のツール (pid と起動時刻と command)
	Stopped string         `json:"stopped,omitempty"`
	Exit    int            `json:"exit"`
}

func runSweep(ctx context.Context, d deps, args []string, stdout, stderr io.Writer) int {
	fs := newFlags("sweep", stderr)
	days := fs.Int("days", 3, "")
	asJSON := fs.Bool("json", false, "")
	if err := fs.Parse(args); err != nil || fs.NArg() > 0 {
		return exitStopped
	}
	res, err := sweep(ctx, d, *days)
	code := exitOK
	switch {
	case err != nil && len(res.removed) > 0:
		code = exitStoppedMoved
	case err != nil && isStop(err):
		code = exitStopped
	case err != nil:
		code = exitEnv
	case len(res.failed) > 0:
		code = exitFailed
	}
	o := sweepOutput{Removed: res.removed, Kept: map[string]int{}, Failed: []failure{}, Exit: code}
	if o.Removed == nil {
		o.Removed = []string{}
	}
	for _, k := range res.kept {
		o.Kept[k.reason]++
	}
	for _, f := range res.failed {
		o.Failed = append(o.Failed, failure{Path: f.path, Reason: f.reason})
	}
	if res.limit != nil {
		o.Limit = fmt.Sprintf("pid %d (%s から): %s", res.limit.pid, res.limit.started.Format("2006-01-02 15:04:05"), res.limit.command)
	}
	if err != nil {
		o.Stopped = err.Error()
	}
	if *asJSON {
		if rc := writeJSON(stdout, stderr, o); rc != exitOK {
			return rc
		}
		return code
	}
	for _, p := range res.removed {
		fmt.Fprintf(stdout, "removed: %s\n", p)
	}
	for _, f := range res.failed {
		fmt.Fprintf(stdout, "failed (%s): %s\n", f.reason, f.path)
	}
	for _, line := range sortedCounts(o.Kept) {
		fmt.Fprintf(stdout, "kept (%s): %d\n", line.key, line.n)
	}
	if o.Limit != "" {
		fmt.Fprintf(stdout, "limit: %s\n", o.Limit)
	}
	fmt.Fprintf(stdout, "removed: %d / failed: %d\n", len(res.removed), len(res.failed))
	if err != nil {
		fmt.Fprintf(stderr, "止めた: %v\n", err)
	}
	return code
}
