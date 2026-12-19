package tmpclean

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	"safefs"
	"subproc"
)

// worktrees は skill cleanup-tmp-dir の「worktree の数え方と分け方」の正本。何も動かさない (消すのは skill が承認を取って
// bin/wt remove / git worktree remove で行う)。
//
// 列挙は .gitmodules の checkout からではなく git dir (<common-dir>/modules/**) から辿る。checkout から辿ると、.git ファイルが消えた
// submodule・deinit した submodule の worktree が見えず、失敗にも数えずに 0 件になる。`git submodule foreach --recursive` も使わない
// (入れ子の 1 つで失敗すると後ろを列挙しない)。
//
// git は全部 --no-optional-locks で打つ。git status は stat の古い index を書き戻し (他人の worktree に index.lock を作る)、
// 最後に触った時刻に使う index の mtime も今に変える。mtime は status より前にも読む (git のバージョンで書き戻しの条件が変わるため)。
const (
	// worktreeDepth は根から `.git` (dir もファイルも) と bare repo を探す深さの上限。これより深い所は見ない (README の「検出しないもの」)
	worktreeDepth = 8
	// lsofCwdMin は `lsof -d cwd` の n 行の下限。本物の macOS で cwd を持つプロセスが 20 に満たないことは無い (2026-12-19 に 888 行)。
	// 少なければ lsof が途中で失敗したとみなし、全件を「判定できない」で残す (空を「プロセスなし」と読まない)
	lsofCwdMin = 20
)

// wtOps は git dir の下にあると、その worktree で操作が途中になっているもの。
var wtOps = []string{"rebase-merge", "rebase-apply", "MERGE_HEAD", "CHERRY_PICK_HEAD", "REVERT_HEAD", "BISECT_LOG", "sequencer", "NOTES_MERGE_WORKTREE", "NOTES_MERGE_PARTIAL"}

// 区分。skill の「分ける」の 4 つと同じ。
const (
	wtCandidate = "candidate" // 消す候補
	wtAsk       = "ask"       // 別に聞く (消すと参照の無くなる commit か、無視されたファイルを失う)
	wtPrunable  = "prunable"  // 実体が無く、登録だけが持つ commit も無い登録
	wtKeep      = "keep"      // 残す (理由つき)
)

// WorktreeReport は `tmpclean worktrees` の出力。
type WorktreeReport struct {
	Roots      []string          `json:"roots"`
	Skipped    []string          `json:"skipped_roots,omitempty"` // 無い根 (そのマシンに無い。失敗には数えない)
	Repos      int               `json:"repos"`
	Submodules int               `json:"submodules"`
	Complete   bool              `json:"complete"` // 列挙と判定に失敗した枝が無い (0 件と未完了を分ける)
	Failures   []WorktreeFailure `json:"failures"`
	Counts     map[string]int    `json:"counts"`
	Worktrees  []WorktreeEntry   `json:"worktrees"`
	Orphans    []WorktreeOrphan  `json:"orphans"`
	Days       int               `json:"days"`
}

// WorktreeFailure は列挙・判定に失敗した枝。
type WorktreeFailure struct {
	Path string `json:"path"`
	Cmd  string `json:"cmd"`
	Err  string `json:"err"`
}

// WorktreeEntry は worktree 1 件。GitDir は登録を持つ git dir で、消すときは `git --git-dir=<GitDir> worktree remove <Path>`。
type WorktreeEntry struct {
	Path    string   `json:"path"`
	GitDir  string   `json:"git_dir"`
	Repo    string   `json:"repo"`              // 根の下で見つけた repo (submodule ならその superproject)
	WtTool  string   `json:"wt_tool,omitempty"` // Repo の直下の bin/wt (在れば skill はこれで消す)
	Branch  string   `json:"branch,omitempty"`
	Dirty   int      `json:"dirty"`
	Ignored int      `json:"ignored"` // 無視されたファイル。git worktree remove は --force なしでも黙って消す
	Unique  int      `json:"unique"`
	Ops     []string `json:"ops,omitempty"`
	Locked  bool     `json:"locked"`
	// HasSubmodules は submodule を初期化してある (<git-dir>/modules が在る)。中の変更は数えない。git worktree remove もこの worktree を消さない
	HasSubmodules bool `json:"has_submodules,omitempty"`
	// SubmoduleDirs は中身のある gitlink の dir (未初期化の submodule の dir に置いたファイルは status に出ず、git worktree remove は消す)
	SubmoduleDirs []string `json:"submodule_dirs,omitempty"`
	// Hidden は assume-unchanged か skip-worktree のファイル (中身を変えても status に出ない)
	Hidden      int      `json:"hidden,omitempty"`
	LastTouched string   `json:"last_touched,omitempty"` // <git-dir>/index の mtime (RFC 3339)
	Procs       []string `json:"procs,omitempty"`        // "<pid> <command>"
	Bytes       int64    `json:"bytes"`
	// Target は UNIQUE が 0 でないときに比べた取り込む先 (origin/HEAD・origin/master・origin/main の順)。無ければ空
	Target     string `json:"target,omitempty"`
	InTarget   bool   `json:"in_target,omitempty"`   // HEAD が Target の祖先
	CherryPlus int    `json:"cherry_plus,omitempty"` // git cherry Target HEAD の + (同じ patch が Target に無い commit)
	Class      string `json:"class"`
	Reason     string `json:"reason,omitempty"`
	// Registration は実体の無い登録の dir (<git dir>/worktrees/<名前>)。prunable の HEAD は git --git-dir=<registration> rev-parse HEAD で引く
	Registration string `json:"registration,omitempty"`
	lastTouched  time.Time
	reg          string // 登録 (<git dir>/worktrees/<名前>)。分からなければ空
	prunable     bool
}

// WorktreeOrphan は登録の無い残骸: `.git` のファイルの gitdir が <git dir>/worktrees/<名前> を指し、その dir が無い。
type WorktreeOrphan struct {
	Path   string `json:"path"`
	GitDir string `json:"gitdir"`
	Bytes  int64  `json:"bytes"`
}

type cwdProc struct {
	pid  int
	cmd  string
	path string
}

type wtScan struct {
	ctx  context.Context
	d    deps
	rep  *WorktreeReport
	seen map[string][]string // 数えた worktree の path。鍵は wtKey (大小と symlink をそろえた組)。組の中は実体で比べる
	// scanned は worktree list を打った git dir (実体の path)。`.git` のファイルから辿り直す repo を二度数えない
	scanned map[string]bool
	procs   []cwdProc
	procsOK bool
	days    int
}

func (s *wtScan) fail(path, cmd string, err error) {
	s.rep.Failures = append(s.rep.Failures, WorktreeFailure{Path: path, Cmd: cmd, Err: err.Error()})
}

// git は git dir か worktree を名指して打つ。rc≠0 は err (stderr つき)。数える repo は他人のもの (tmp の下の展開物を含む) なので、
// 開いた repo の設定からコマンド (core.fsmonitor など) を走らせない subproc.GitArgs を通す (--no-optional-locks もそこで付く)。
func (s *wtScan) git(okRC []int, args ...string) (string, int, error) {
	return runOK(s.ctx, s.d, okRC, "git", subproc.GitArgs(args...)...)
}

func runWorktrees(ctx context.Context, d deps, args []string, stdout, stderr io.Writer) int {
	fs := newFlags("worktrees", stderr)
	var roots []string
	fs.Func("root", "走査する根 (繰り返せる)", func(v string) error {
		if !filepath.IsAbs(v) {
			return fmt.Errorf("-root は絶対パスで: %s", v)
		}
		roots = append(roots, filepath.Clean(v))
		return nil
	})
	days := fs.Int("days", 7, "")
	asJSON := fs.Bool("json", false, "")
	if err := fs.Parse(args); err != nil || fs.NArg() > 0 {
		return exitStopped
	}
	if *days < 1 || *days > 3650 {
		fmt.Fprintf(stderr, "-days は 1〜3650: %d\n", *days)
		return exitStopped
	}
	if len(roots) == 0 {
		roots = d.worktreeRoots
	}
	if len(roots) == 0 {
		fmt.Fprintln(stderr, "根が無い ($HOME を読めない。-root で指定する)")
		return exitStopped
	}
	// 継承した GIT_DIR などは `git -C <dir>` の先ではなく別の repo を読ませる (hook・git rebase -x から起動されたとき)
	if err := subproc.UnsetGitLocationEnv(); err != nil {
		fmt.Fprintf(stderr, "git の環境変数を外せない: %v\n", err)
		return exitEnv
	}
	rep, err := scanWorktrees(ctx, d, roots, *days)
	if err != nil {
		return stopped(stderr, err, false)
	}
	rc := exitOK
	if !rep.Complete {
		rc = exitFailed
	}
	if *asJSON {
		if r := writeJSON(stdout, stderr, rep); r != exitOK {
			return r
		}
		return rc
	}
	fmt.Fprintf(stdout, "repos: %d / submodules: %d / complete: %v / candidate %d・ask %d・prunable %d・keep %d・orphan %d (%d 日)\n",
		rep.Repos, rep.Submodules, rep.Complete, rep.Counts[wtCandidate], rep.Counts[wtAsk], rep.Counts[wtPrunable], rep.Counts[wtKeep],
		rep.Counts["orphan"], rep.Days)
	for _, r := range rep.Skipped {
		fmt.Fprintf(stdout, "skipped_root (無い)\t%s\n", showPath(r))
	}
	for _, f := range rep.Failures {
		fmt.Fprintf(stdout, "failure\t%s\t%s\t%s\n", showPath(f.Path), f.Cmd, showPath(f.Err))
	}
	for _, w := range rep.Worktrees {
		fmt.Fprintf(stdout, "%s\t%s\tdirty=%d ignored=%d unique=%d last=%s bytes=%d\t%s\n",
			w.Class, showPath(w.Path), w.Dirty, w.Ignored, w.Unique, w.LastTouched, w.Bytes, w.Reason)
	}
	for _, o := range rep.Orphans {
		fmt.Fprintf(stdout, "orphan\t%s\tgitdir=%s bytes=%d\t登録の無い残骸 (git の道具では消せない。repo を移したなら git -C <repo> worktree repair <path> で戻る)\n", showPath(o.Path), showPath(o.GitDir), o.Bytes)
	}
	return rc
}

func scanWorktrees(ctx context.Context, d deps, roots []string, days int) (WorktreeReport, error) {
	rep := WorktreeReport{Roots: roots, Days: days, Counts: map[string]int{}, Failures: []WorktreeFailure{},
		Worktrees: []WorktreeEntry{}, Orphans: []WorktreeOrphan{}}
	s := &wtScan{ctx: ctx, d: d, rep: &rep, seen: map[string][]string{}, scanned: map[string]bool{}, days: days}

	type found struct{ repos, gitFiles []string }
	var all found
	readable := 0
	for _, root := range roots {
		fi, err := os.Stat(root)
		if errors.Is(err, fs.ErrNotExist) {
			rep.Skipped = append(rep.Skipped, root)
			continue
		}
		if err != nil || !fi.IsDir() {
			if err == nil {
				err = errors.New("dir でない")
			}
			s.fail(root, "stat", err)
			continue
		}
		// WalkDir は symlink の根に降りない (/tmp・/var も symlink)。解いてから歩く
		real, err := filepath.EvalSymlinks(root)
		if err != nil {
			s.fail(root, "symlink を解く", err)
			continue
		}
		repos, files, ok := s.walkRoot(real)
		if ok {
			readable++
		}
		all.repos = append(all.repos, repos...)
		all.gitFiles = append(all.gitFiles, files...)
	}
	if readable == 0 {
		// 根が全部無い (打ち間違い) も 0 件にしない
		return rep, stopf("根を 1 つも読めない (無い根: %v / 失敗: %v)", rep.Skipped, rep.Failures)
	}

	s.procs, s.procsOK = s.cwdProcs()
	for _, repo := range all.repos {
		s.scanRepo(repo)
	}
	var links []gitLink
	for _, f := range all.gitFiles {
		if l, ok := s.readGitLink(f); ok {
			links = append(links, l)
			s.reachRepo(l)
		}
	}
	for _, l := range links {
		s.checkFile(l)
	}
	s.keepOuterWorktrees()
	sort.Slice(rep.Worktrees, func(i, j int) bool { return rep.Worktrees[i].Path < rep.Worktrees[j].Path })
	for _, w := range rep.Worktrees {
		rep.Counts[w.Class]++
	}
	rep.Counts["orphan"] = len(rep.Orphans)
	rep.Complete = len(rep.Failures) == 0
	return rep, nil
}

// walkRoot は根の下の repo (`.git` が dir のもの・名前が *.git の bare repo) と `.git` のファイルを集める。刈るのは git dir だけで、
// repo の作業木の中は歩き続ける (入れ子の独立した repo も数える)。読めない dir は失敗に積む。symlink の dir には降りない。
func (s *wtScan) walkRoot(root string) (repos, gitFiles []string, ok bool) {
	ok = true
	err := filepath.WalkDir(root, func(p string, de fs.DirEntry, err error) error {
		if err != nil {
			if p == root {
				ok = false
			}
			s.fail(p, "readdir", err)
			return nil
		}
		if p == root {
			return nil
		}
		if de.Name() == ".git" {
			if de.IsDir() {
				repos = append(repos, filepath.Dir(p))
				return fs.SkipDir
			}
			if de.Type().IsRegular() {
				gitFiles = append(gitFiles, p)
			} else if de.Type()&fs.ModeSymlink != 0 && isGitDir(p) {
				repos = append(repos, filepath.Dir(p)) // `.git` が git dir への symlink の repo
			}
			return nil
		}
		if de.IsDir() && strings.HasSuffix(de.Name(), ".git") && isGitDir(p) {
			repos = append(repos, p) // bare repo (`git -C <bare>` も common dir を返す)
			return fs.SkipDir
		}
		if de.IsDir() && pathDepth(root, p) >= worktreeDepth {
			return fs.SkipDir
		}
		return nil
	})
	if err != nil {
		s.fail(root, "walk", err)
		ok = false
	}
	return repos, gitFiles, ok
}

func pathDepth(root, p string) int {
	rel, err := filepath.Rel(root, p)
	if err != nil || rel == "." {
		return 0
	}
	return strings.Count(rel, string(filepath.Separator)) + 1
}

// cwdProcs は `lsof -d cwd` を 1 回取る。少なすぎれば失敗とみなす (ok=false)。
func (s *wtScan) cwdProcs() ([]cwdProc, bool) {
	out, _, err := runOK(s.ctx, s.d, []int{0, 1}, "lsof", "-w", "-d", "cwd", "-Fpcn")
	if err != nil {
		s.fail("", "lsof -d cwd", err)
		return nil, false
	}
	var ps []cwdProc
	var cur cwdProc
	for _, line := range strings.Split(out, "\n") {
		if line == "" {
			continue
		}
		switch line[0] {
		case 'p':
			cur = cwdProc{}
			cur.pid, _ = strconv.Atoi(line[1:])
		case 'c':
			cur.cmd = line[1:]
		case 'n':
			cur.path = normalizeLsofPath(line[1:])
			ps = append(ps, cur)
		}
	}
	if len(ps) < lsofCwdMin {
		s.fail("", "lsof -d cwd", fmt.Errorf("cwd を %d 件しか返さない (失敗とみなす)", len(ps)))
		return nil, false
	}
	return ps, true
}

// realPath は lsof の path と比べられる形 (symlink を解いて /private を付ける)。解けなければ元の path。
func realPath(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		p = r
	}
	return normalizeLsofPath(p)
}

// gitDirs は repo の common dir と、その modules/** の下の git dir (入れ子の submodule も)。
func (s *wtScan) gitDirs(repo string) []string {
	out, _, err := s.git([]int{0}, "-C", repo, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		s.fail(repo, "git rev-parse --git-common-dir", err)
		return nil
	}
	common := strings.TrimSpace(out)
	if s.scanned[realPath(common)] {
		return nil // `.git` のファイルから辿り直した repo・壊れた `.git` から親を見つけた repo を二度数えない
	}
	dirs := []string{common}
	s.moduleGitDirs(filepath.Join(common, "modules"), &dirs)
	// linked worktree の中で初期化した submodule は <common>/worktrees/<名前>/modules に置かれる
	if wts, err := os.ReadDir(filepath.Join(common, "worktrees")); err == nil {
		for _, w := range wts {
			if w.IsDir() {
				s.moduleGitDirs(filepath.Join(common, "worktrees", w.Name(), "modules"), &dirs)
			}
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		s.fail(filepath.Join(common, "worktrees"), "readdir", err)
	}
	return dirs
}

// moduleGitDirs は modules の下の git dir を集める。名前に / を含む submodule は modules/<a>/<b> になるので、git dir でない dir は潜って探し、
// 見つけた git dir の modules (入れ子の submodule) も辿る。読めない dir は失敗に積む (0 件にしない)。
func (s *wtScan) moduleGitDirs(dir string, dirs *[]string) {
	ents, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return
	}
	if err != nil {
		s.fail(dir, "readdir", err)
		return
	}
	for _, e := range ents {
		if !e.IsDir() {
			continue
		}
		p := filepath.Join(dir, e.Name())
		if isGitDir(p) {
			s.rep.Submodules++
			*dirs = append(*dirs, p)
			s.moduleGitDirs(filepath.Join(p, "modules"), dirs)
		} else {
			s.moduleGitDirs(p, dirs)
		}
	}
}

func isGitDir(p string) bool {
	if fi, err := os.Stat(filepath.Join(p, "HEAD")); err != nil || !fi.Mode().IsRegular() {
		return false
	}
	fi, err := os.Stat(filepath.Join(p, "objects"))
	return err == nil && fi.IsDir()
}

type porcelainWT struct {
	path, branch     string
	locked, prunable bool
	bare             bool
}

// parseWorktreeList は `git worktree list --porcelain -z` を 1 件ずつに分ける (先頭は main)。
func parseWorktreeList(out string) []porcelainWT {
	var wts []porcelainWT
	for _, f := range strings.Split(out, "\x00") {
		k, v, _ := strings.Cut(f, " ")
		if k == "worktree" {
			wts = append(wts, porcelainWT{path: v})
			continue
		}
		if len(wts) == 0 {
			continue
		}
		cur := &wts[len(wts)-1]
		switch k {
		case "branch":
			cur.branch = strings.TrimPrefix(v, "refs/heads/")
		case "locked":
			cur.locked = true
		case "prunable":
			cur.prunable = true
		case "bare":
			cur.bare = true
		}
	}
	return wts
}

func (s *wtScan) scanRepo(repo string) {
	dirs := s.gitDirs(repo)
	if len(dirs) == 0 {
		return
	}
	s.rep.Repos++
	tool := ""
	if fi, err := os.Stat(filepath.Join(repo, "bin", "wt")); err == nil && fi.Mode().IsRegular() && fi.Mode()&0o111 != 0 {
		tool = filepath.Join(repo, "bin", "wt")
	}
	for _, gd := range dirs {
		if s.scanned[realPath(gd)] {
			continue
		}
		s.scanned[realPath(gd)] = true
		// linked worktree の登録は <git dir>/worktrees/ にしか無い。無ければ list を打たない (checkout の消えた submodule の git dir では、
		// core.worktree の先が無く list が失敗する。登録が無いのに失敗に数えると complete が落ち続ける)
		if _, err := os.Lstat(filepath.Join(gd, "worktrees")); errors.Is(err, fs.ErrNotExist) {
			continue
		}
		out, _, err := s.git([]int{0}, "--git-dir="+gd, "worktree", "list", "--porcelain", "-z")
		if err != nil {
			s.fail(gd, "git worktree list", err)
			continue
		}
		wts := parseWorktreeList(out)
		for i, w := range wts {
			if i == 0 {
				continue // main (submodule なら .git/modules/<path> の checkout)
			}
			if s.counted(w.path) {
				continue
			}
			s.markCounted(w.path)
			e := WorktreeEntry{Path: w.path, GitDir: gd, Repo: repo, Branch: w.branch, Locked: w.locked, prunable: w.prunable}
			if gd == dirs[0] {
				e.WtTool = tool // bin/wt は repo 自身の worktree の道具。submodule の worktree には使わない
			}
			if w.prunable {
				s.measurePrunable(&e)
			} else {
				s.measure(&e, s.procs, s.procsOK)
				classify(&e, s.d.now(), s.days)
			}
			s.rep.Worktrees = append(s.rep.Worktrees, e)
		}
	}
}

// measurePrunable は実体の無い登録から辿れる commit を数える。登録は HEAD・refs/worktree・reflog を持ち、消すとそこからしか辿れない
// commit は参照を失う (外付けの volume が外れた・dir を mv した worktree は、作業中の commit を持ったまま prunable になる)。
func (s *wtScan) measurePrunable(e *WorktreeEntry) {
	unknown := func(cmd string, err error) {
		s.fail(e.Path, cmd, err)
		e.Class, e.Reason = wtKeep, "判定できない ("+cmd+": "+err.Error()+")"
	}
	// dir は在って `.git` だけが無い。git worktree remove は拒み、中のファイルは残っている
	if _, err := os.Lstat(e.Path); err == nil {
		e.Class, e.Reason = wtKeep, "dir は在るが .git が無い (中のファイルを確かめる。git worktree remove は拒む)"
		return
	} else if !errors.Is(err, fs.ErrNotExist) {
		// 親が読めない (EACCES) と在る dir も見えない。無いと読むと、登録 (index・reflog) を消させる
		unknown("lstat", err)
		return
	}
	reg, err := registrationDir(e.GitDir, e.Path)
	if err != nil {
		unknown("登録を探す", err)
		return
	}
	e.reg, e.Registration = reg, reg
	u, _, err := s.git([]int{0}, "--git-dir="+reg, "rev-list", "--count", "HEAD", "--glob=refs/worktree/*", "--not", "--branches", "--remotes")
	if err != nil {
		unknown("git rev-list --count", err)
		return
	}
	if e.Unique, err = strconv.Atoi(strings.TrimSpace(u)); err != nil {
		unknown("git rev-list --count", err)
		return
	}
	if e.Unique > 0 {
		e.Class, e.Reason = wtAsk, fmt.Sprintf("実体の無い登録。参照の無くなる commit が %d 件 (登録を消すと失う)", e.Unique)
		return
	}
	e.Class, e.Reason = wtPrunable, "実体の無い登録"
}

// registrationDir は worktree の path の登録 (<git dir>/worktrees/<名前>) を、登録の gitdir のファイルから探す。
func registrationDir(gitDir, wt string) (string, error) {
	base := filepath.Join(gitDir, "worktrees")
	ents, err := os.ReadDir(base)
	if err != nil {
		return "", err
	}
	// 大小だけが違う登録が 2 つある (大小を区別する volume) ときに別の登録を取らないよう、一致を先に探す
	var folded string
	for _, ent := range ents {
		reg := filepath.Join(base, ent.Name())
		p, err := regWorktree(reg)
		if err != nil {
			continue
		}
		if filepath.Clean(p) == filepath.Clean(wt) || realPath(p) == realPath(wt) {
			return reg, nil
		}
		if folded == "" && wtKey(p) == wtKey(wt) {
			folded = reg
		}
	}
	if folded != "" {
		return folded, nil
	}
	return "", fmt.Errorf("%s の下に %s の登録が無い", base, wt)
}

// regWorktree は登録の gitdir のファイルが指す worktree の path。`worktree add --relative-paths` の登録は相対で、登録の dir から解決する。
func regWorktree(reg string) (string, error) {
	b, err := os.ReadFile(filepath.Join(reg, "gitdir"))
	if err != nil {
		return "", err
	}
	p := strings.TrimSpace(string(b))
	if !filepath.IsAbs(p) {
		p = filepath.Join(reg, p)
	}
	return filepath.Dir(filepath.Clean(p)), nil
}

// wtKey は同じ worktree でありうる path の組の鍵。symlink を解き、大小をそろえる (APFS は大小を区別しない。歩いた path と登録の path の大小が違うことがある)。
// 大小を区別する volume では別の dir も同じ組に入るので、同一性は組の中を sameDir で決める。
func wtKey(p string) string { return strings.ToLower(realPath(p)) }

// measure は 1 件の状態を読む。失敗したコマンドは Reason に積み、classify が「判定できない」にする。
func (s *wtScan) measure(e *WorktreeEntry, procs []cwdProc, procsOK bool) {
	var errs []string
	note := func(cmd string, err error) {
		errs = append(errs, cmd+": "+err.Error())
		s.fail(e.Path, cmd, err)
	}
	wt := e.Path
	gdOut, _, err := s.git([]int{0}, "-C", wt, "rev-parse", "--absolute-git-dir")
	if err != nil {
		note("git rev-parse --absolute-git-dir", err)
		e.Reason = "判定できない (" + strings.Join(errs, " / ") + ")"
		return
	}
	gitDir := strings.TrimSpace(gdOut)
	e.reg = gitDir
	// 作業ツリーを名指す。worktree の config.worktree の core.worktree が別の木を指すと、-C だけの status はその木を読む
	at := []string{"--git-dir=" + gitDir, "--work-tree=" + wt}
	if fi, err := os.Stat(filepath.Join(gitDir, "index")); err == nil {
		e.lastTouched = fi.ModTime()
	} else {
		note("stat index", err)
	}
	// status は作業ツリーを読むので、repo のローカルの filter (clean / process) も止める (GitRepoArgs)。submodule の中では子の git が
	// submodule 自身の filter を読むので子を起こさない (--ignore-submodules=dirty)。その分 submodule の中の変更は数えないので、
	// 初期化された submodule を持つ worktree は classify が残す
	// --untracked-files=normal を明示する (status.showUntrackedFiles=no の repo では --ignored と組めずに rc=128 で落ちる)
	if a, err := subproc.GitRepoArgs(s.ctx, wt, append(at, "status", "--porcelain=v1", "-z", "--ignored=matching", "--untracked-files=normal",
		"--ignore-submodules=dirty")...); err != nil {
		note("git config (filter)", err)
	} else if st, _, err := runOK(s.ctx, s.d, []int{0}, "git", a...); err != nil {
		note("git status", err)
	} else {
		e.Dirty, e.Ignored = countStatusZ(st)
	}
	if fi, err := os.Stat(filepath.Join(gitDir, "modules")); err == nil && fi.IsDir() {
		e.HasSubmodules = true
	}
	if ls, _, err := s.git([]int{0}, append(at, "ls-files", "-s", "-z")...); err == nil {
		e.SubmoduleDirs = filledGitlinks(wt, ls)
	} else {
		note("git ls-files -s", err)
	}
	// assume-unchanged (小文字の tag) と skip-worktree (S) のファイルは、中身を変えても status に出ない。worktree remove は黙って消す
	if lf, _, err := s.git([]int{0}, append(at, "ls-files", "-v", "-z")...); err == nil {
		e.Hidden = countHiddenZ(lf)
	} else {
		note("git ls-files -v", err)
	}
	// 起点に refs/worktree/* (その worktree だけの ref。worktree remove で消える) も入れる
	if u, _, err := s.git([]int{0}, append(at, "rev-list", "--count", "HEAD", "--glob=refs/worktree/*", "--not", "--branches", "--remotes")...); err == nil {
		e.Unique, err = strconv.Atoi(strings.TrimSpace(u))
		if err != nil {
			note("git rev-list --count", err)
		}
	} else {
		note("git rev-list --count", err)
	}
	for _, op := range wtOps {
		if _, err := os.Lstat(filepath.Join(gitDir, op)); err == nil {
			e.Ops = append(e.Ops, op)
		}
	}
	if !e.lastTouched.IsZero() {
		e.LastTouched = e.lastTouched.Format(time.RFC3339)
	}
	if procsOK {
		// 登録した path と lsof が返す path は大小が違うことがある。区別する volume で別の dir も中と読んでも、残す側に倒れるだけ
		root := realPath(wt)
		for _, p := range procs {
			if safefs.WithinFold(p.path, root) {
				e.Procs = append(e.Procs, fmt.Sprintf("%d %s", p.pid, p.cmd))
			}
		}
	} else {
		errs = append(errs, "lsof -d cwd が失敗した")
	}
	if strings.ContainsFunc(realPath(wt), lsofEscapes) {
		errs = append(errs, "path に lsof が書き換える文字を含む (中で動くプロセスを照合できない)")
	}
	n, ok := pathBytes(s.ctx, realPath(wt))
	e.Bytes = n
	if !ok {
		errs = append(errs, "容量の一部を読めない")
	}
	if e.Unique > 0 {
		s.target(e)
	}
	if len(errs) > 0 {
		e.Reason = "判定できない (" + strings.Join(errs, " / ") + ")"
	}
}

// target は UNIQUE が 0 でない worktree を取り込む先と比べる。
func (s *wtScan) target(e *WorktreeEntry) {
	for _, ref := range []string{"origin/HEAD", "origin/master", "origin/main"} {
		if _, _, err := s.git([]int{0}, "-C", e.Path, "rev-parse", "--verify", "-q", ref); err != nil {
			continue
		}
		e.Target = ref
		_, rc, err := s.git([]int{0, 1}, "-C", e.Path, "merge-base", "--is-ancestor", "HEAD", ref)
		e.InTarget = err == nil && rc == 0
		if out, _, err := s.git([]int{0}, "-C", e.Path, "cherry", ref, "HEAD"); err == nil {
			for _, l := range strings.Split(out, "\n") {
				if strings.HasPrefix(l, "+") {
					e.CherryPlus++
				}
			}
		}
		return
	}
}

// countHiddenZ は `git ls-files -v -z` のうち、assume-unchanged (tag が小文字) か skip-worktree (S) のファイルを数える。
func countHiddenZ(out string) int {
	n := 0
	for _, f := range strings.Split(out, "\x00") {
		if len(f) < 2 {
			continue
		}
		if t := f[0]; (t >= 'a' && t <= 'z') || t == 'S' {
			n++
		}
	}
	return n
}

// filledGitlinks は `git ls-files -s -z` の gitlink (mode 160000) のうち、wt の中の dir に何か在るものを返す。
// linked worktree では submodule を初期化せず空の dir を作るので、そこに置いたファイルは status にも出ない
func filledGitlinks(wt, out string) []string {
	var dirs []string
	for _, f := range strings.Split(out, "\x00") {
		meta, path, ok := strings.Cut(f, "\t")
		if !ok || !strings.HasPrefix(meta, "160000 ") {
			continue
		}
		if ents, err := os.ReadDir(filepath.Join(wt, path)); err == nil && len(ents) > 0 {
			dirs = append(dirs, path)
		} else if err != nil && !errors.Is(err, fs.ErrNotExist) {
			dirs = append(dirs, path) // 読めない dir も中身が無いとは言えない
		}
	}
	return dirs
}

// countStatusZ は `git status --porcelain=v1 -z --ignored` の件数を、変更 (未追跡を含む) と無視されたファイルに分けて数える。
// rename・copy は元の名前が次のフィールドに続くので飛ばす。
func countStatusZ(out string) (dirty, ignored int) {
	fields := strings.Split(out, "\x00")
	for i := 0; i < len(fields); i++ {
		f := fields[i]
		if len(f) < 3 {
			continue
		}
		switch {
		case strings.HasPrefix(f, "!!"):
			ignored++
		default:
			dirty++
			if f[0] == 'R' || f[0] == 'C' {
				i++
			}
		}
	}
	return dirty, ignored
}

// classify は skill の「分ける」。順は「残す」の理由が先 (消すと失うものがある・使用中)、次に「別に聞く」、最後に候補。
func classify(e *WorktreeEntry, now time.Time, days int) {
	if e.Reason != "" {
		e.Class = wtKeep
		return
	}
	keep := func(why string) { e.Class, e.Reason = wtKeep, why }
	switch {
	case e.Dirty > 0:
		keep(fmt.Sprintf("未コミットの変更が %d 件", e.Dirty))
	case len(e.Ops) > 0:
		keep("途中の操作: " + strings.Join(e.Ops, ","))
	case e.Hidden > 0:
		keep(fmt.Sprintf("assume-unchanged / skip-worktree のファイルが %d 件 (変更を status で数えられない)", e.Hidden))
	case e.HasSubmodules:
		keep("submodule を初期化してある (中の変更を数えていない。git worktree remove も消さない)")
	case len(e.SubmoduleDirs) > 0:
		keep("submodule の dir に中身がある (" + strings.Join(e.SubmoduleDirs, ", ") + "。status に出ず、git worktree remove は消す)")
	case e.Locked:
		keep("lock されている")
	case len(e.Procs) > 0:
		keep("中で動くプロセス: " + strings.Join(e.Procs, ", "))
	case now.Sub(e.lastTouched) < time.Duration(days)*24*time.Hour:
		keep(fmt.Sprintf("最後に触ってから %d 日未満", days))
	case e.Unique > 0:
		e.Class = wtAsk
		target := e.Target
		if target == "" {
			target = "無し"
		}
		e.Reason = fmt.Sprintf("消すと参照の無くなる commit が %d 件 (取り込む先: %s / 祖先: %v / cherry の +: %d)",
			e.Unique, target, e.InTarget, e.CherryPlus)
		if e.Ignored > 0 {
			e.Reason += fmt.Sprintf("・無視されたファイルが %d 件", e.Ignored)
		}
	case e.Ignored > 0:
		e.Class = wtAsk
		e.Reason = fmt.Sprintf("無視されたファイルが %d 件 (git worktree remove は --force なしでも消す)", e.Ignored)
	default:
		e.Class = wtCandidate
	}
}

// showPath は文字の出力の 1 件 1 行を崩さない形 (タブ・改行・制御文字を含むなら引用する)。JSON は元のまま出す。
func showPath(p string) string {
	if strings.ContainsFunc(p, func(r rune) bool { return r < 0x20 || r == 0x7f }) {
		return strconv.Quote(p)
	}
	return p
}

// gitLink は根の中の `.git` のファイル 1 つ。gd はそれが指す git dir (相対なら `.git` のファイルの dir から解く。cwd から解くと、在るものを残骸に数える)。
type gitLink struct{ file, gd, wt string }

func (s *wtScan) readGitLink(gitFile string) (gitLink, bool) {
	b, err := os.ReadFile(gitFile)
	if err != nil {
		s.fail(gitFile, "read .git", err)
		return gitLink{}, false
	}
	gd, ok := strings.CutPrefix(strings.TrimSpace(string(b)), "gitdir: ")
	if !ok {
		return gitLink{}, false
	}
	if !filepath.IsAbs(gd) {
		gd = filepath.Join(filepath.Dir(gitFile), gd)
	}
	return gitLink{file: gitFile, gd: filepath.Clean(gd), wt: filepath.Dir(gitFile)}, true
}

// isRegistration は gd が linked worktree の登録 (<git dir>/worktrees/<名前>) の形か。
// dupscan:allow intentional git が登録を置く dir の名前の規約。pro-con の isShim (shim の置き場の規約) とは別に変わる
func isRegistration(gd string) bool { return filepath.Base(filepath.Dir(gd)) == "worktrees" }

// reachRepo は `.git` のファイルが指す先の repo を辿る (--separate-git-dir の repo・submodule の checkout・根の外の repo の linked worktree)。
// 全部の `.git` で辿り終えてから checkFile で分ける。途中で分けると、後から辿る repo の登録と対にできず、歩く順で結果が変わる
func (s *wtScan) reachRepo(l gitLink) {
	if !isRegistration(l.gd) {
		if isGitDir(l.gd) && !s.scanned[realPath(l.gd)] {
			s.scanRepo(l.wt)
		}
		return
	}
	if common := filepath.Dir(filepath.Dir(l.gd)); isGitDir(common) {
		s.scanRepo(common)
	}
}

// checkFile は根の中の `.git` のファイルを、指す登録で分ける (repo は reachRepo で辿り終えている)。
//   - worktrees の下でない (--separate-git-dir の repo・submodule の checkout) か、一覧で数えた worktree: 見ない
//   - <git dir>/worktrees/<名前> が無い (名前が同じ prunable の登録も無い) か、持ち主が git dir でない: 登録の無い残骸 (orphan)
//   - 在るのに一覧で数えていない: keep (移された・登録が壊れた・コピー)
func (s *wtScan) checkFile(l gitLink) {
	gitFile, gd, wt := l.file, l.gd, l.wt
	// 一覧で数えた worktree (登録が別の path を向いて「判定できない」になったものを含む) を、残骸として二度出さない
	if !isRegistration(gd) || s.counted(wt) {
		return
	}
	orphan := func() {
		n, _ := pathBytes(s.ctx, wt)
		s.rep.Orphans = append(s.rep.Orphans, WorktreeOrphan{Path: wt, GitDir: gd, Bytes: n})
	}
	// 読めないのは権限のときだけ。ほかの失敗 (無い・path に使えない文字で EINVAL・途中がファイル) は、その path に登録が無い
	if _, err := os.Stat(gd); errors.Is(err, fs.ErrPermission) {
		s.fail(gitFile, "stat gitdir", err)
		return
	} else if err != nil {
		// repo ごと mv すると、worktree の `.git` は古い登録を指したまま、登録は新しい場所で prunable になる。名前が同じ prunable の登録があれば
		// 対として残す (repair で戻る。片方を消すと、もう片方は二度と戻らない)
		if !s.pairPrunable(filepath.Base(gd), wt) {
			orphan()
		}
		return
	}
	if common := filepath.Dir(filepath.Dir(gd)); !isGitDir(common) {
		orphan() // 持ち主の repo が無い登録は git の道具が扱えない
		return
	}

	// 登録は在るのに、この path では一覧に出ない: 登録の path が違う (dir を mv した・登録の gitdir のファイルが無い) か、別の worktree のコピー
	keep := func(reason string, base *WorktreeEntry) {
		s.markCounted(wt)
		e := WorktreeEntry{Path: wt, Class: wtKeep, Reason: reason, reg: gd}
		if base != nil {
			e.GitDir, e.Repo = base.GitDir, base.Repo
		}
		e.Bytes, _ = pathBytes(s.ctx, wt)
		s.rep.Worktrees = append(s.rep.Worktrees, e)
	}
	for i := range s.rep.Worktrees {
		w := &s.rep.Worktrees[i]
		if w.reg == "" || wtKey(w.reg) != wtKey(gd) {
			continue
		}
		if w.prunable {
			w.Class, w.Reason = wtKeep, "dir が "+wt+" へ移された (git worktree repair "+wt+" で登録を直す)"
			keep("登録 "+w.Path+" の移った先 (git worktree repair "+wt+" で登録を直す)", w)
			return
		}
		keep(w.Path+" の登録を指すコピー (自分の登録は無い。消す前に中を確かめる)", w)
		return
	}
	keep("登録 "+gd+" はこの path で worktree list に出ない (git worktree repair "+wt+" で直るか確かめる)", nil)
}

// counted は p を worktree として数えたか。大小を区別しない volume では大小だけが違う path が同じ dir を指し、
// 区別する volume では別の dir を指すので、文字列でなく実体で比べる (無い path は文字列で比べる)。
func (s *wtScan) counted(p string) bool {
	for _, q := range s.seen[wtKey(p)] {
		if sameDir(p, q) {
			return true
		}
	}
	return false
}

func (s *wtScan) markCounted(p string) { s.seen[wtKey(p)] = append(s.seen[wtKey(p)], realPath(p)) }

func sameDir(a, b string) bool {
	fa, errA := os.Stat(a)
	fb, errB := os.Stat(b)
	if errA != nil || errB != nil {
		return realPath(a) == realPath(b)
	}
	return os.SameFile(fa, fb)
}

// keepOuterWorktrees は、git worktree remove が自分の外のものまで消す candidate / ask を残す: path が symlink (先の中身を消す)・
// 中に同じ走査の別の行がある・中に自分のもの以外の `.git` (dir・ファイル・symlink) か bare repo の形か、別の volume の mount point がある。
// git worktree remove は中を丸ごと消し、中のものが外側の無視された dir (.claude/worktrees/ など) にあると、外側の status には `!!` の 1 行しか出ない。
// 根の走査の一覧 (深さの上限・bare の名前の形・.git のファイルの repo を含まない) で代えない。一覧に無いことは中に無いことを示さない
func (s *wtScan) keepOuterWorktrees() {
	for i := range s.rep.Worktrees {
		w := &s.rep.Worktrees[i]
		if (w.Class != wtCandidate && w.Class != wtAsk) || w.prunable {
			continue // prunable の登録は dir が無い (消すのは登録だけ)
		}
		if fi, err := os.Lstat(w.Path); err == nil && fi.Mode()&fs.ModeSymlink != 0 {
			// git worktree remove は link の先の中身を消してから、link の rmdir で失敗する。先の中は歩いていない
			w.Class, w.Reason = wtKeep, "worktree の path が symlink (git worktree remove は先の中身を消してから失敗する)"
		} else if inner := s.rowInside(w.Path); inner != "" {
			// 同じ走査が別に分けた行 (.git の無い worktree の dir・残骸) は、中の .git を探しても見つからない
			w.Class, w.Reason = wtKeep, "中に別の worktree・repo か残骸がある ("+inner+")。git worktree remove はそれごと消す"
		} else if why, err := nestedLoss(w.Path); err != nil {
			w.Class, w.Reason = wtKeep, "中を読めない ("+err.Error()+")。git worktree remove は中ごと消す"
		} else if why != "" {
			w.Class, w.Reason = wtKeep, why
		}
	}
}

// rowInside は、この走査が出した行のうち dir が在るもの (worktree の行・残骸) で、wt の中にあるものを返す。
func (s *wtScan) rowInside(wt string) string {
	var rows []string
	for _, o := range s.rep.Worktrees {
		rows = append(rows, o.Path) // prunable でも dir が在ることがある (.git だけが消えた worktree)
	}
	for _, o := range s.rep.Orphans {
		rows = append(rows, o.Path)
	}
	for _, p := range rows {
		if _, err := os.Lstat(p); err != nil {
			continue
		}
		if !sameDir(p, wt) && safefs.WithinFold(realPath(p), realPath(wt)) {
			return p
		}
	}
	return ""
}

// nestedLoss は wt の中を深さの上限なしで歩き、git worktree remove が一緒に消すもの (wt 自身の `.git` 以外の `.git`・bare repo の形 (HEAD と objects)・
// 別の volume の mount point (mount の中身を消してから、mount point の rmdir で失敗する)) を見つけたら、残す理由を返す。symlink の dir は辿らない (remove は link だけを消す)
func nestedLoss(wt string) (string, error) {
	found := ""
	var dev int32
	err := filepath.WalkDir(wt, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			fi, err := d.Info()
			if err != nil {
				return err
			}
			st, ok := fi.Sys().(*syscall.Stat_t)
			if !ok {
				return fmt.Errorf("%s: stat の dev を読めない", p)
			}
			if p == wt {
				dev = st.Dev
			} else if st.Dev != dev {
				found = "中に別の volume の mount point がある (" + p + ")。git worktree remove は mount の中身を消す"
				return fs.SkipAll
			}
		}
		if p == wt {
			return nil
		}
		if strings.EqualFold(d.Name(), ".git") { // 大小を区別しない volume では git は .GIT も読む
			// 自分のものと読むのは直下のちょうど .git だけ。直下の .GIT は、大小を区別する volume では git status にも出ない別の repo
			if filepath.Dir(p) == wt && d.Name() == ".git" {
				// wt 自身の .git (linked worktree ではファイル)。ファイルに SkipDir を返すと同じ dir の残りを飛ばす
				if d.IsDir() {
					return fs.SkipDir
				}
				return nil
			}
			found = "中に別の worktree・repo か残骸がある (" + p + ")。git worktree remove はそれごと消す"
			return fs.SkipAll
		}
		if d.IsDir() && isGitDir(p) {
			found = "中に別の worktree・repo か残骸がある (" + p + ")。git worktree remove はそれごと消す"
			return fs.SkipAll
		}
		return nil
	})
	return found, err
}

// pairPrunable は登録の無い worktree と、名前 (<git dir>/worktrees/<名前>) が同じ prunable の登録を対にして両方を残す。
func (s *wtScan) pairPrunable(name, wt string) bool {
	found := false
	for i := range s.rep.Worktrees {
		w := &s.rep.Worktrees[i]
		if !w.prunable || w.reg == "" || filepath.Base(w.reg) != name {
			continue
		}
		w.Class, w.Reason = wtKeep, "登録の無い "+wt+" と名前が同じ (repo か worktree が移された。git -C "+w.Repo+" worktree repair "+wt+" で戻る)"
		if !found {
			s.markCounted(wt)
			e := WorktreeEntry{Path: wt, GitDir: w.GitDir, Repo: w.Repo, Class: wtKeep,
				Reason: "名前が同じ prunable の登録 " + w.Path + " がある (repo か worktree が移された。repair で戻る)"}
			e.Bytes, _ = pathBytes(s.ctx, wt)
			s.rep.Worktrees = append(s.rep.Worktrees, e)
		}
		found = true
	}
	return found
}
