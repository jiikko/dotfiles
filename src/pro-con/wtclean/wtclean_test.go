package wtclean

import (
	"context"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"pro-con/agents"
	"pro-con/card"
	"pro-con/gitx"
	"subproc"
)

// 🚨 本物の git worktree remove / update-ref -d を呼ぶ。fixture は全部 sandbox の下に作り、allow は testing.Testing の間
// sandbox の外を実行前に拒否する (sandbox-real-destructive-test-apis)。
var sandbox string

func TestMain(m *testing.M) {
	if err := subproc.UnsetGitLocationEnv(); err != nil { // 継承した GIT_DIR などで、一時 dir に作る repo の git が別の repo を書かない (issue 740)
		panic(err)
	}
	root, err := os.MkdirTemp("", "wtclean")
	if err != nil {
		panic(err)
	}
	sandbox = root
	SetTestSandbox(root)
	code := m.Run()
	_ = os.RemoveAll(root)
	os.Exit(code)
}

// git はテストの fixture を作る git (gitx と同じく GIT_DIR などを外す)。
func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false"}, args...)...)
	cmd.Env = gitx.Env()
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

type fixture struct {
	t    *testing.T
	repo string
	in   Inputs
}

// newFixture は parent の下に repo を作り、base の commit を origin/master にする。
func newFixture(t *testing.T, parent string) *fixture {
	t.Helper()
	dir, err := os.MkdirTemp(parent, "repo")
	if err != nil {
		t.Fatal(err)
	}
	repo, _ := filepath.EvalSymlinks(dir)
	git(t, repo, "init", "-q", "-b", "master")
	write(t, filepath.Join(repo, "a.txt"), "a\n")
	write(t, filepath.Join(repo, ".gitignore"), "tmp/\n") // 開発機の core.excludesFile に頼らない
	git(t, repo, "add", ".")
	git(t, repo, "commit", "-qm", "base")
	git(t, repo, "update-ref", "refs/remotes/origin/master", "HEAD")
	return &fixture{t: t, repo: repo, in: Inputs{Repos: map[string]string{"r": repo}, Cards: map[string]card.Card{}}}
}

func write(t *testing.T, p, s string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

// add は pro-con の PG と同じ形の worktree (<repo>/.claude/worktrees/pc-<id>・ブランチ worktree-pc-<id>) と、完了したカードを作る。
func (f *fixture) add(id string) string {
	name := "pc-" + strings.ToLower(id)
	wt := filepath.Join(f.repo, ".claude", "worktrees", name)
	git(f.t, f.repo, "worktree", "add", "-q", "-b", BranchName(name), wt, "master")
	f.in.Cards[id] = card.Card{ID: id, Repo: "r", State: card.Done}
	return wt
}

func (f *fixture) commit(wt, file string) string {
	write(f.t, filepath.Join(wt, file), file+"\n")
	git(f.t, wt, "add", file)
	git(f.t, wt, "commit", "-qm", file)
	return git(f.t, wt, "rev-parse", "HEAD")
}

// land は commit を master と origin/master へ入れる。pick なら master を 1 本進めてから cherry-pick する (祖先にならない。
// 同じ親の上へ同じ秒に写すと同じ commit になり、祖先になってしまう)。
func (f *fixture) land(sha string, pick bool) {
	if pick {
		f.commit(f.repo, "unrelated-"+sha[:7]+".txt")
		git(f.t, f.repo, "cherry-pick", sha)
	} else {
		git(f.t, f.repo, "merge", "-q", "--ff-only", sha)
	}
	git(f.t, f.repo, "update-ref", "refs/remotes/origin/master", "HEAD")
}

func (f *fixture) scan() map[string]Verdict {
	f.t.Helper()
	vs, err := Scan(context.Background(), f.in)
	if err != nil {
		f.t.Fatal(err)
	}
	out := map[string]Verdict{}
	for _, v := range vs {
		out[v.Name] = v
	}
	return out
}

func (f *fixture) clean(vs map[string]Verdict, opt Options) map[string]Result {
	f.t.Helper()
	if opt.Fresh == nil {
		opt.Fresh = func(context.Context) (Inputs, error) { return f.in, nil }
	}
	var list []Verdict
	for _, v := range vs {
		list = append(list, v)
	}
	out := map[string]Result{}
	if err := Clean(context.Background(), list, opt, func(r Result) { out[r.Verdict.Name] = r }); err != nil {
		f.t.Fatal(err)
	}
	return out
}

func exists(p string) bool { _, err := os.Lstat(p); return err == nil }

func (f *fixture) hasBranch(b string) bool {
	_, rc, err := gitx.Run(context.Background(), f.repo, "rev-parse", "--verify", "--quiet", "refs/heads/"+b)
	if err != nil {
		f.t.Fatal(err)
	}
	return rc == 0
}

func TestJudge(t *testing.T) {
	f := newFixture(t, sandbox)
	anc := f.add("C-001")
	f.land(f.commit(anc, "anc.txt"), false)
	picked := f.add("C-002")
	f.land(f.commit(picked, "picked.txt"), true)
	f.add("C-003")
	f.commit(filepath.Join(f.repo, ".claude/worktrees/pc-c-003"), "only-here.txt")
	dirty := f.add("C-004")
	write(t, filepath.Join(dirty, "a.txt"), "changed\n")
	untracked := f.add("C-005")
	write(t, filepath.Join(untracked, "new.txt"), "x\n")
	tmp := f.add("C-006")
	write(t, filepath.Join(tmp, "tmp", "report.md"), "x\n")
	emptyTmp := f.add("C-007")
	if err := os.MkdirAll(filepath.Join(emptyTmp, "tmp", "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	busy := f.add("C-008")
	f.in.Sessions = []agents.Session{{Name: "pc-c-008", Cwd: filepath.Join(busy, "src")}}
	f.add("C-009")
	f.in.Cards["C-009"] = card.Card{ID: "C-009", Repo: "r", State: card.Review}
	f.add("C-010")
	delete(f.in.Cards, "C-010")
	f.add("C-011")
	f.in.Cards["C-011"] = card.Card{ID: "C-011", Repo: "r", State: card.Done, StopAfterClose: true}
	f.add("C-012")
	f.in.Cards["C-012"] = card.Card{ID: "C-012", Repo: "r", State: card.Done, DeleteAt: time.Now()}
	f.add("C-013")
	f.in.Cards["C-013"] = card.Card{ID: "C-013", Repo: "other", State: card.Done}
	// merge commit のほかは全部 base に入っていても、merge commit (解決で中身を足せる) は git cherry では比べられないので消さない
	merged := f.add("C-014")
	f.land(f.commit(merged, "side.txt"), true)
	git(t, merged, "checkout", "-q", "-b", "tmp-side", BranchName("pc-c-014")+"~1")
	other := f.commit(merged, "other.txt")
	git(t, merged, "checkout", "-q", BranchName("pc-c-014"))
	git(t, merged, "merge", "-q", "--no-edit", "tmp-side")
	git(t, f.repo, "branch", "-D", "tmp-side")
	f.land(other, true)
	renamed := f.add("C-015")
	git(t, renamed, "checkout", "-q", "-b", "pc-c-015-r2")
	humanLock := f.add("C-016")
	git(t, f.repo, "worktree", "lock", "--reason", "人が見ている", humanLock)
	claudeLocked := f.add("C-017")
	git(t, f.repo, "worktree", "lock", "--reason", "claude session pc-c-017 (pid 999999 start Fri Sep 25 14:15:38 2026)", claudeLocked)
	role := filepath.Join(f.repo, ".claude", "worktrees", "pc-pm-20260926-000000")
	git(t, f.repo, "worktree", "add", "-q", "-b", "pm", role, "master")
	if err := os.MkdirAll(filepath.Join(f.repo, ".claude", "worktrees", "pc-c-099"), 0o755); err != nil {
		t.Fatal(err)
	}

	got := f.scan()
	want := map[string]struct {
		action Action
		why    string
	}{
		"pc-c-001":              {RemoveAll, "祖先"},
		"pc-c-002":              {RemoveAll, "git cherry の 1 本が全部 -"},
		"pc-c-003":              {Keep, "origin/master に無い commit が 1 本"},
		"pc-c-004":              {Keep, "未 commit の変更"},
		"pc-c-005":              {Keep, "未 commit の変更"},
		"pc-c-006":              {Keep, "tmp/report.md"},
		"pc-c-007":              {RemoveAll, "祖先"},
		"pc-c-008":              {Keep, "session が動いている"},
		"pc-c-009":              {Keep, "完了していない"},
		"pc-c-010":              {Keep, "記録に無い"},
		"pc-c-011":              {Keep, "止め終えていない"},
		"pc-c-012":              {Keep, "削除の途中"},
		"pc-c-013":              {Keep, "カードの repo (other)"},
		"pc-c-014":              {Keep, "merge commit"},
		"pc-c-015":              {RemoveTree, "祖先"},
		"pc-c-016":              {Keep, "人が見ている"},
		"pc-c-017":              {RemoveAll, "祖先"},
		"pc-pm-20260926-000000": {Keep, "PM・取り込みの係"},
		"pc-c-099":              {Keep, "登録されていない"},
	}
	if len(got) != len(want) {
		t.Errorf("判定の数 = %d, want %d: %v", len(got), len(want), got)
	}
	for name, w := range want {
		v, ok := got[name]
		if !ok {
			t.Errorf("%s の判定が無い", name)
			continue
		}
		if v.Action != w.action || !strings.Contains(v.Why, w.why) {
			t.Errorf("%s = %s / %q, want %s / %q を含む", name, v.Action, v.Why, w.action, w.why)
		}
	}
	if v := got["pc-c-015"]; !strings.Contains(v.BranchWhy, "pro-con が作った名前") {
		t.Errorf("pc-c-015 のブランチを残す理由 = %q", v.BranchWhy)
	}
}

// 同じ dir なら、綴り (濁点を分けるか・大小・symlink) が違っても中と読む。もう無い path は、在る祖先までを実体で、残りの名前を綴りで比べる。
func TestWithin(t *testing.T) {
	root := t.TempDir()
	onDisk, typed := filepath.Join(root, "フ\u309aロシ\u3099ェクト"), filepath.Join(root, "プロジェクト")
	for _, d := range []string{filepath.Join(onDisk, "sub"), onDisk + "2"} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	link, toSub := filepath.Join(root, "link"), filepath.Join(root, "toSub")
	for l, target := range map[string]string{link: onDisk, toSub: filepath.Join(onDisk, "sub")} {
		if err := os.Symlink(target, l); err != nil {
			t.Fatal(err)
		}
	}
	gone, goneInTyped := filepath.Join(root, "Gone"), filepath.Join(typed, "wt")
	for _, c := range []struct {
		p, dir string
		want   bool
	}{
		{onDisk, typed, true},
		{typed, onDisk, true},
		{filepath.Join(onDisk, "sub"), filepath.Join(onDisk, "SUB"), true},
		{filepath.Join(onDisk, "sub", "もう無い"), typed, true},
		{filepath.Join(onDisk, "sub"), link, true},
		{toSub, typed, true},
		{filepath.Join(root, "gone", "sub"), gone, true},
		{filepath.Join(onDisk, "wt", "sub"), goneInTyped, true},
		{filepath.Join(toSub, "もう無い"), typed, true},
		{filepath.Join(root, "none", "wt", "sub"), filepath.Join(root, "none", "wt"), true},
		{onDisk + "2", typed, false},
		{root, typed, false},
		{root, gone, false},
		{filepath.Join(onDisk, "wt2"), goneInTyped, false},
		{onDisk, goneInTyped, false},
		{filepath.Join("rel", "x"), typed, false},
		{typed, "rel", false},
	} {
		if got := within(c.p, c.dir); got != c.want {
			t.Errorf("within(%q, %q) = %v, want %v", c.p, c.dir, got, c.want)
		}
	}
}

// 同じ場所を指す path なら、綴り (大小・濁点の書き方・symlink 越し) と、その先がもう無いことによらず、答えは同じ。
// 正解は、綴りを変える前の名前の並びで決める。
func TestWithinIgnoresSpelling(t *testing.T) {
	type link struct {
		path string
		to   []string
	}
	nfd := strings.NewReplacer("ガ", "カ\u3099", "ポ", "ホ\u309a")
	_, err := os.Stat(strings.ToUpper(t.TempDir()))
	foldCase := err == nil // 大小を区別する volume では、大小の違う名前は別の場所
	total, inside := 0, 0
	for seed := range int64(40) {
		rnd := rand.New(rand.NewSource(seed))
		root := t.TempDir()
		dirs, links, made := [][]string{nil}, []link(nil), map[string]bool{}
		child := func(names ...string) []string {
			return append(slices.Clone(dirs[rnd.Intn(len(dirs))]), names[rnd.Intn(len(names))])
		}
		spell := func(names []string) string {
			p, from := root, 0
			for _, l := range links {
				if len(l.to) <= len(names) && slices.Equal(l.to, names[:len(l.to)]) && rnd.Intn(2) == 0 {
					p, from = l.path, len(l.to)
				}
			}
			for i := from; i < len(names); i++ {
				n := names[i]
				switch rnd.Intn(3) {
				case 0:
					if foldCase {
						n = strings.ToUpper(n)
					}
				case 1:
					if made[strings.Join(names[:i+1], "/")] { // もう無い名前は綴りで比べるので、濁点の書き方は変えない
						n = nfd.Replace(n)
					}
				}
				p = filepath.Join(p, n)
			}
			return p
		}
		for range 8 {
			d := child("wt", "wt2", "ガポ")
			if err := os.MkdirAll(filepath.Join(root, filepath.Join(d...)), 0o700); err != nil {
				t.Fatal(err)
			}
			dirs, made[strings.Join(d, "/")] = append(dirs, d), true
		}
		for i := range 4 {
			l := link{filepath.Join(root, "link"+strconv.Itoa(i)), dirs[rnd.Intn(len(dirs))]}
			if err := os.Symlink(spell(l.to), l.path); err != nil {
				t.Fatal(err)
			}
			links = append(links, l)
		}
		place := func() []string {
			names := dirs[rnd.Intn(len(dirs))]
			for n := rnd.Intn(3); n > 0; n-- {
				names = append(slices.Clone(names), []string{"gone", "wt", "wt2"}[rnd.Intn(3)])
			}
			return names
		}
		for range 100 {
			p, dir := place(), place()
			want := len(p) >= len(dir) && slices.Equal(p[:len(dir)], dir)
			ps, ds := spell(p), spell(dir)
			if got := within(ps, ds); got != want {
				t.Fatalf("seed %d: within(%q, %q) = %v, want %v (場所は %v と %v)", seed, ps, ds, got, want, p, dir)
			}
			total++
			if want {
				inside++
			}
		}
	}
	if inside == 0 || inside == total {
		t.Fatalf("%d 組のうち中が %d 組で、片方の答えしか試していない", total, inside)
	}
}

// 判定の途中で dir が作り直されても (同じ path のまま別の実体に替わっても)、同じ綴りの path で中に居るものは中と読む。
func TestWithinWhileReplaced(t *testing.T) {
	root := t.TempDir()
	dir, a, b := filepath.Join(root, "wt"), filepath.Join(root, "a"), filepath.Join(root, "b")
	for _, d := range []string{dir, b} {
		if err := os.Mkdir(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	stop, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		for {
			select {
			case <-stop:
				return
			default:
				_ = os.Rename(dir, a)
				_ = os.Rename(b, dir)
				_ = os.Rename(a, b)
			}
		}
	}()
	missed := 0
	for range 5000 {
		if !within(filepath.Join(dir, "src"), dir) {
			missed++
		}
	}
	close(stop)
	<-done
	if missed > 0 {
		t.Errorf("5000 回のうち %d 回、中に居るものを外と読んだ", missed)
	}
}

func TestCleanRemovesOnlyRemovable(t *testing.T) {
	f := newFixture(t, sandbox)
	anc := f.add("C-001")
	f.land(f.commit(anc, "anc.txt"), false)
	locked := f.add("C-002")
	git(t, f.repo, "worktree", "lock", "--reason", "claude session pc-c-002 (pid 999999 start Fri Sep 25 14:15:38 2026)", locked)
	kept := f.add("C-003")
	f.commit(kept, "only-here.txt")
	renamed := f.add("C-004")
	git(t, renamed, "checkout", "-q", "-b", "pc-c-004-r2")

	res := f.clean(f.scan(), Options{})
	for _, name := range []string{"pc-c-001", "pc-c-002"} {
		if r := res[name]; r.Outcome != Removed {
			t.Errorf("%s = %s (%s), want %s", name, r.Outcome, r.Detail, Removed)
		}
		if exists(filepath.Join(f.repo, ".claude", "worktrees", name)) || f.hasBranch(BranchName(name)) {
			t.Errorf("%s の worktree かブランチが残っている", name)
		}
	}
	if r := res["pc-c-004"]; r.Outcome != TreeRemoved || exists(renamed) || !f.hasBranch("pc-c-004-r2") || !f.hasBranch(BranchName("pc-c-004")) {
		t.Errorf("pc-c-004 = %s (%s): worktree だけ消し、名前の違うブランチと元のブランチは残す", r.Outcome, r.Detail)
	}
	if _, ok := res["pc-c-003"]; ok || !exists(kept) || !f.hasBranch(BranchName("pc-c-003")) {
		t.Errorf("master に無い commit がある pc-c-003 に触った: %v", res["pc-c-003"])
	}
}

// 一覧を作った後に変わったもの (未 commit の変更・session・commit) は、消す直前の取り直しで拾って消さない。
func TestCleanRejudgesEachJustBefore(t *testing.T) {
	f := newFixture(t, sandbox)
	dirty := f.add("C-001")
	busy := f.add("C-002")
	moved := f.add("C-003")
	vs := f.scan()
	write(t, filepath.Join(dirty, "late.txt"), "x\n")
	f.commit(moved, "late-commit.txt")
	calls := 0
	res := f.clean(vs, Options{Fresh: func(context.Context) (Inputs, error) {
		calls++
		in := f.in
		in.Sessions = []agents.Session{{Name: "pc-c-002", Cwd: busy}}
		return in, nil
	}})
	if calls != 3 {
		t.Errorf("取り直した回数 = %d, want 3 (1 個ごと)", calls)
	}
	for name, why := range map[string]string{"pc-c-001": "未 commit", "pc-c-002": "session", "pc-c-003": "無い commit"} {
		if r := res[name]; r.Outcome != Skipped || !strings.Contains(r.Detail, why) {
			t.Errorf("%s = %s (%s), want %s (%s)", name, r.Outcome, r.Detail, Skipped, why)
		}
	}
	for _, wt := range []string{dirty, busy, moved} {
		if !exists(wt) {
			t.Errorf("%s を消した", wt)
		}
	}
}

// 取り直しが失敗したら、残りは消さずに止まる (0 本の session と読まない)。
func TestCleanStopsWhenFreshFails(t *testing.T) {
	f := newFixture(t, sandbox)
	wt := f.add("C-001")
	err := Clean(context.Background(), []Verdict{f.scan()["pc-c-001"]}, Options{Fresh: func(context.Context) (Inputs, error) {
		return Inputs{}, os.ErrDeadlineExceeded
	}}, func(Result) { t.Error("結果が出た") })
	if err == nil || !exists(wt) {
		t.Errorf("err = %v, 残っている = %v", err, exists(wt))
	}
}

// ブランチは判定し直したときの先端のままのときだけ消す (update-ref の古い値で git が断る)。
func TestDeleteBranchRefusesMovedTip(t *testing.T) {
	f := newFixture(t, sandbox)
	f.add("C-001")
	v := f.scan()["pc-c-001"]
	if err := removeWorktree(context.Background(), v); err != nil {
		t.Fatal(err)
	}
	f.commit(f.repo, "moved.txt")
	git(t, f.repo, "branch", "-f", BranchName("pc-c-001"), "HEAD")
	if err := deleteBranch(context.Background(), f.in, v, ""); err == nil || !f.hasBranch(BranchName("pc-c-001")) {
		t.Errorf("動いたブランチを消した: err = %v", err)
	}
}

// 外した Claude の lock は、消せなかったら掛け直す (lock を外しただけで終わらない)。
func TestRemoveWorktreeRelocksOnFailure(t *testing.T) {
	f := newFixture(t, sandbox)
	wt := f.add("C-001")
	reason := "claude session pc-c-001 (pid 999999 start Fri Sep 25 14:15:38 2026)"
	git(t, f.repo, "worktree", "lock", "--reason", reason, wt)
	v := f.scan()["pc-c-001"]
	write(t, filepath.Join(wt, "late.txt"), "x\n")
	if err := removeWorktree(context.Background(), v); err == nil {
		t.Fatal("未 commit のファイルがあるのに消した")
	}
	wts, err := listWorktrees(context.Background(), f.repo)
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range wts {
		if w.Path == wt && (!w.Locked || w.LockReason != reason) {
			t.Errorf("lock が戻っていない: %+v", w)
		}
	}
}

// 消す操作の手前の拒否: sandbox の外・設定に無い repo・置き場の外・状態の置き場に重なるものは、git を呼ぶ前に断る。
func TestAllowRefusesBeforeDestroying(t *testing.T) {
	outsideRoot, err := os.MkdirTemp("", "wtclean-outside") // sandbox の外 (本物の repo の代わり)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.RemoveAll(outsideRoot) }()
	out := newFixture(t, outsideRoot)
	owt := out.add("C-001")
	res := out.clean(out.scan(), Options{})
	if r := res["pc-c-001"]; r.Outcome != Failed || !strings.Contains(r.Detail, "拒否") || !exists(owt) || !out.hasBranch(BranchName("pc-c-001")) {
		t.Errorf("sandbox の外 = %s (%s), 残っている = %v", r.Outcome, r.Detail, exists(owt))
	}

	f := newFixture(t, sandbox)
	wt := f.add("C-001")
	v := f.scan()["pc-c-001"]
	cases := map[string]struct {
		in       Inputs
		v        Verdict
		stateDir string
	}{
		"設定に無い repo":   {Inputs{Repos: map[string]string{"x": sandbox}}, v, ""},
		"置き場の外":        {f.in, withPath(v, filepath.Join(f.repo, "sub", "pc-c-001")), ""},
		"役の worktree":  {f.in, withPath(v, filepath.Join(f.repo, ".claude", "worktrees", "pc-pm-1")), ""},
		"判定と違う名前":      {f.in, withPath(v, filepath.Join(f.repo, ".claude", "worktrees", "pc-c-002")), ""},
		"状態の置き場の中":     {f.in, v, filepath.Join(wt, "state")},
		"状態の置き場が repo": {f.in, v, f.repo},
		"状態の置き場の直下":    {f.in, v, worktreesDir(f.repo)},
		"状態の置き場が相対パス":  {f.in, v, "state"},
	}
	for name, c := range cases {
		if err := allow(c.in, c.v, c.stateDir); err == nil {
			t.Errorf("%s: 拒否しなかった", name)
		}
	}
	if err := allow(f.in, v, filepath.Join(sandbox, "state")); err != nil {
		t.Errorf("消してよいものを拒否した: %v", err)
	}

	defer SetTestSandbox(sandbox)
	SetTestSandbox(worktreesDir(f.repo))
	if err := allow(f.in, v, ""); err == nil {
		t.Error("worktree だけが置き場の中で、消すブランチを持つ repo は外なのに、拒否しなかった")
	}
	t.Chdir(f.repo)
	SetTestSandbox("")
	if err := allow(f.in, v, ""); err == nil {
		t.Error("置き場が空なのに、cwd の下を拒否しなかった")
	}
}

func withPath(v Verdict, p string) Verdict { v.Path = p; return v }

// 継承した GIT_DIR が -C の先を上書きしない (hook から起動された shell で、別の repo の worktree を読み・消さない)。
func TestGitIgnoresInheritedGitDir(t *testing.T) {
	decoy := newFixture(t, sandbox)
	decoy.add("C-001")
	f := newFixture(t, sandbox)
	f.add("C-002")
	t.Setenv("GIT_DIR", filepath.Join(decoy.repo, ".git"))
	t.Setenv("GIT_WORK_TREE", decoy.repo)
	got := f.scan()
	if _, ok := got["pc-c-002"]; !ok || len(got) != 1 {
		t.Fatalf("継承した GIT_DIR の repo を読んだ: %v", got)
	}
	f.clean(got, Options{})
	if !exists(filepath.Join(decoy.repo, ".claude", "worktrees", "pc-c-001")) || !decoy.hasBranch(BranchName("pc-c-001")) {
		t.Error("継承した GIT_DIR の repo の worktree を消した")
	}
	if exists(filepath.Join(f.repo, ".claude", "worktrees", "pc-c-002")) {
		t.Error("-C の先の worktree を消していない")
	}
}

// lock の pid に claude が居れば残す。pid が使い回されて claude でないプロセスなら、Claude の lock は妨げにしない。
func TestLockHolderAlive(t *testing.T) {
	sleeper := func(argv0 string) *exec.Cmd {
		cmd := exec.Command("/bin/sleep", "30")
		cmd.Args[0] = argv0
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
		return cmd
	}
	reason := func(pid int) string {
		return "claude session pc-c-001 (pid " + strconv.Itoa(pid) + " start Fri Sep 25 14:15:38 2026)"
	}
	if c := sleeper("claude-bg-spare"); !lockHolderAlive(reason(c.Process.Pid)) {
		t.Error("claude のプロセスが居るのに居ないと読んだ")
	}
	if c := sleeper("zsh"); lockHolderAlive(reason(c.Process.Pid)) {
		t.Error("使い回された pid (claude でない) を claude と読んだ")
	}
	if lockHolderAlive(reason(999999)) {
		t.Error("居ない pid を居ると読んだ")
	}
	if !lockHolderAlive("人が見ている") {
		t.Error("読めない理由を居ない側に倒した")
	}
}

// 消えるのを再現できた経路 (2026-09-26)。どれも消さない (autobuild の産物だけは消してよい)。
func TestJudgeKeepsWhatRemoveWouldLose(t *testing.T) {
	f := newFixture(t, sandbox)
	write(t, filepath.Join(f.repo, ".git", "info", "exclude"), ".env\nbuild/\n**/.claude/worktrees/\n")
	env := f.add("C-001")
	write(t, filepath.Join(env, ".env"), "SECRET=1\n")
	nestedRepo := f.add("C-002")
	git(t, nestedRepo, "init", "-q", "build/proj")
	autobuild := f.add("C-003")
	write(t, filepath.Join(autobuild, "build", ".autobuild.built"), "x\n")
	write(t, filepath.Join(autobuild, "build", ".autobuild.rev"), "x\n")
	write(t, filepath.Join(autobuild, "build", "tool"), "#!/bin/sh\n")
	if err := os.Chmod(filepath.Join(autobuild, "build", "tool"), 0o755); err != nil {
		t.Fatal(err)
	}
	nestedWt := f.add("C-004")
	git(t, f.repo, "worktree", "add", "-q", "-b", "nested", filepath.Join(nestedWt, ".claude", "worktrees", "inner"), "master")
	// 空白だけ違う commit (patch-id は同じ) が master に入っている
	ws := f.add("C-005")
	write(t, filepath.Join(ws, "a.py"), "def f():\nz()\n")
	git(t, ws, "add", "a.py")
	git(t, ws, "commit", "-qm", "ws")
	f.commit(f.repo, "unrelated-ws.txt")
	write(t, filepath.Join(f.repo, "a.py"), "def f():\n    z()\n")
	git(t, f.repo, "add", "a.py")
	git(t, f.repo, "commit", "-qm", "ws")
	git(t, f.repo, "update-ref", "refs/remotes/origin/master", "HEAD")
	upper := f.add("C-006")
	f.in.Sessions = []agents.Session{{Name: "pc-c-006", Cwd: strings.Replace(upper, "pc-c-006", "PC-C-006", 1) + "/src"}}
	if err := os.MkdirAll(filepath.Join(upper, "src"), 0o755); err != nil {
		t.Fatal(err)
	}
	skip := f.add("C-007")
	git(t, skip, "update-index", "--skip-worktree", "a.txt")
	write(t, filepath.Join(skip, "a.txt"), "changed\n")
	busy := f.add("C-008")
	f.in.ProcCwds = []string{filepath.Join(busy, "sub")}
	f.in.Cwd = filepath.Join(f.add("C-009"), "sub")

	got := f.scan()
	for name, why := range map[string]string{
		"pc-c-001": "無視されたファイルがある (.env)",
		"pc-c-002": "無視されたファイルがある (build/proj/.git/",
		"pc-c-004": "別の worktree",
		"pc-c-005": "空白まで比べると origin/master に無い変更が 1 本",
		"pc-c-007": "skip-worktree",
		"pc-c-008": "プロセスが居る",
		"pc-c-009": "このコマンドを",
	} {
		if v := got[name]; v.Action != Keep || !strings.Contains(v.Why, why) {
			t.Errorf("%s = %s / %q, want 消さない / %q を含む", name, v.Action, v.Why, why)
		}
	}
	// 大文字小文字だけ違う cwd は、APFS (大文字小文字を区別しない) なら同じ dir。区別する volume では別の dir なので問わない
	if _, err := os.Stat(strings.Replace(upper, "pc-c-006", "PC-C-006", 1)); err == nil {
		if v := got["pc-c-006"]; v.Action != Keep || !strings.Contains(v.Why, "session が動いている") {
			t.Errorf("pc-c-006 = %s / %q, want session が動いている", v.Action, v.Why)
		}
	}
	if v := got["pc-c-003"]; v.Action != RemoveAll {
		t.Errorf("autobuild の産物だけの pc-c-003 = %s / %q, want %s", v.Action, v.Why, RemoveAll)
	}
}

// patch-id は行番号を見ない。同じ patch が master の別の場所に入った・入った後に戻されたものは、git cherry が全部 - でも中身が master に無い。
func TestJudgeKeepsWhenPatchMatchesButContentIsNotInBase(t *testing.T) {
	f := newFixture(t, sandbox)
	block := "a1\na2\na3\na4\na5\na6\n"
	write(t, filepath.Join(f.repo, "b.txt"), block+"s1\ns2\ns3\ns4\ns5\ns6\ns7\ns8\n"+block)
	git(t, f.repo, "add", "b.txt")
	git(t, f.repo, "commit", "-qm", "blocks")
	git(t, f.repo, "update-ref", "refs/remotes/origin/master", "HEAD")
	withNew := "a1\na2\na3\nNEW\na4\na5\na6\n"

	other := f.add("C-001") // 1 つ目の塊に足したが、master には 2 つ目の塊に同じ patch が入った
	write(t, filepath.Join(other, "b.txt"), withNew+"s1\ns2\ns3\ns4\ns5\ns6\ns7\ns8\n"+block)
	git(t, other, "commit", "-qam", "new")
	f.commit(f.repo, "unrelated-other.txt")
	write(t, filepath.Join(f.repo, "b.txt"), block+"s1\ns2\ns3\ns4\ns5\ns6\ns7\ns8\n"+withNew)
	git(t, f.repo, "commit", "-qam", "new")
	git(t, f.repo, "update-ref", "refs/remotes/origin/master", "HEAD")

	reverted := f.add("C-002") // master に cherry-pick された後、revert された
	f.land(f.commit(reverted, "gone.txt"), true)
	git(t, f.repo, "revert", "--no-edit", "HEAD")
	git(t, f.repo, "update-ref", "refs/remotes/origin/master", "HEAD")

	landed := f.add("C-003") // 正しく取り込まれた後、master が同じ行をさらに変えた (重ねると衝突する) ものは消してよい
	f.land(f.commit(landed, "edited.txt"), true)
	write(t, filepath.Join(f.repo, "edited.txt"), "edited later\n")
	git(t, f.repo, "commit", "-qam", "edit")
	git(t, f.repo, "update-ref", "refs/remotes/origin/master", "HEAD")

	// 戻された後に master が近くの行を変えると、重ねると衝突して木を比べられない。戻す commit (逆向きの patch) で見る
	write(t, filepath.Join(f.repo, "c.txt"), "l1\nl2\nl3\nl4\nl5\nl6\nl7\nl8\n")
	git(t, f.repo, "add", "c.txt")
	git(t, f.repo, "commit", "-qm", "c")
	git(t, f.repo, "update-ref", "refs/remotes/origin/master", "HEAD")
	revEdited := f.add("C-004") // 取り込まれて戻された後、master が隣の行を変えた
	write(t, filepath.Join(revEdited, "c.txt"), "l1\nl2\nNEW\nl3\nl4\nl5\nl6\nl7\nl8\n")
	git(t, revEdited, "commit", "-qam", "new")
	f.land(git(t, revEdited, "rev-parse", "HEAD"), true)
	git(t, f.repo, "revert", "--no-edit", "HEAD")
	write(t, filepath.Join(f.repo, "c.txt"), "l1\nl2 edited\nl3\nl4\nl5\nl6\nl7\nl8\n")
	git(t, f.repo, "commit", "-qam", "edit l2")
	git(t, f.repo, "update-ref", "refs/remotes/origin/master", "HEAD")
	partial := f.add("C-005") // 2 本のうち後の 1 本だけ戻され、前の 1 本の行を master が後で変えた
	write(t, filepath.Join(partial, "c.txt"), "l1\nl2 edited\nl3\nA\nl4\nl5\nl6\nl7\nl8\n")
	git(t, partial, "commit", "-qam", "A")
	write(t, filepath.Join(partial, "c.txt"), "l1\nl2 edited\nl3\nA\nl4\nl5\nl6\nl7\nB\nl8\n")
	git(t, partial, "commit", "-qam", "B")
	f.commit(f.repo, "unrelated-partial.txt")
	git(t, f.repo, "cherry-pick", git(t, partial, "rev-parse", "HEAD~1"), git(t, partial, "rev-parse", "HEAD"))
	git(t, f.repo, "revert", "--no-edit", "HEAD")
	write(t, filepath.Join(f.repo, "c.txt"), "l1\nl2 edited\nl3\nA2\nl4\nl5\nl6\nl7\nl8\n")
	git(t, f.repo, "commit", "-qam", "A2")
	git(t, f.repo, "update-ref", "refs/remotes/origin/master", "HEAD")
	revDeleted := f.add("C-006") // 既にあるファイルへの変更が戻された後、master がそのファイルを消した (modify/delete の衝突)
	write(t, filepath.Join(revDeleted, "a.txt"), "a\nNEW\n")
	git(t, revDeleted, "commit", "-qam", "new a")
	f.land(git(t, revDeleted, "rev-parse", "HEAD"), true)
	git(t, f.repo, "revert", "--no-edit", "HEAD")
	git(t, f.repo, "rm", "-q", "a.txt")
	git(t, f.repo, "commit", "-qm", "rm a")
	git(t, f.repo, "update-ref", "refs/remotes/origin/master", "HEAD")

	ctxEdited := f.add("C-007") // 取り込んだ後・戻す前に master が文脈の行を変えたので、git revert の patch の文脈が元の逆向きと違う
	write(t, filepath.Join(ctxEdited, "d.txt"), "l1\nl2\nNEW\nl3\nl4\nl5\nl6\n")
	git(t, ctxEdited, "add", "d.txt")
	git(t, ctxEdited, "commit", "-qm", "d")
	write(t, filepath.Join(ctxEdited, "d.txt"), "l1\nl2\nNEW2\nNEW\nl3\nl4\nl5\nl6\n")
	git(t, ctxEdited, "commit", "-qam", "new2")
	f.commit(f.repo, "unrelated-ctx.txt")
	git(t, f.repo, "cherry-pick", git(t, ctxEdited, "rev-parse", "HEAD~1"), git(t, ctxEdited, "rev-parse", "HEAD"))
	write(t, filepath.Join(f.repo, "d.txt"), "l1 edited\nl2\nNEW2\nNEW\nl3\nl4\nl5\nl6\n")
	git(t, f.repo, "commit", "-qam", "edit l1")
	git(t, f.repo, "revert", "--no-edit", "HEAD~1")
	write(t, filepath.Join(f.repo, "d.txt"), "l1 edited\nl2 edited\nNEW\nl3\nl4\nl5\nl6\n")
	git(t, f.repo, "commit", "-qam", "edit l2")
	git(t, f.repo, "update-ref", "refs/remotes/origin/master", "HEAD")

	got := f.scan()
	for _, name := range []string{"pc-c-001", "pc-c-002"} {
		if v := got[name]; v.Action != Keep || !strings.Contains(v.Why, "重ねると木が変わる") && !strings.Contains(v.Why, "戻す commit") {
			t.Errorf("%s = %s / %q, want 消さない", name, v.Action, v.Why)
		}
	}
	for _, name := range []string{"pc-c-004", "pc-c-005", "pc-c-006", "pc-c-007"} {
		if v := got[name]; v.Action != Keep || !strings.Contains(v.Why, "戻す commit") {
			t.Errorf("%s = %s / %q, want 消さない / 戻す commit", name, v.Action, v.Why)
		}
	}
	if v := got["pc-c-003"]; v.Action != RemoveAll {
		t.Errorf("取り込んだ後に master が変えた pc-c-003 = %s / %q, want %s", v.Action, v.Why, RemoveAll)
	}
}

// patch が全部一致しても、重ねる比較 (merge-tree) が失敗したら消さない。歴史が繋がらない取り込む先では merge-tree が rc=128 で断る。
func TestJudgeKeepsWhenMergeTreeFails(t *testing.T) {
	f := newFixture(t, sandbox)
	wt := f.add("C-001")
	head := f.commit(wt, "x.txt")
	root := git(t, f.repo, "commit-tree", "-m", "base2", "master^{tree}")
	other := git(t, f.repo, "commit-tree", "-m", "x2", "-p", root, head+"^{tree}")
	git(t, f.repo, "update-ref", "refs/remotes/origin/master", other)

	if v := f.scan()["pc-c-001"]; v.Action != Keep || !strings.Contains(v.Why, "比較に失敗した") {
		t.Errorf("pc-c-001 = %s / %q, want 消さない / 比較に失敗した", v.Action, v.Why)
	}
}

// 取り込む先は origin/master。origin/HEAD が作業用のブランチを指していても、そこにあるだけのものは消さない。
func TestJudgeIgnoresOriginHEAD(t *testing.T) {
	f := newFixture(t, sandbox)
	wt := f.add("C-001")
	sha := f.commit(wt, "scratch.txt")
	git(t, f.repo, "update-ref", "refs/remotes/origin/scratch", sha)
	git(t, f.repo, "symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/scratch")
	if v := f.scan()["pc-c-001"]; v.Action != Keep || !strings.Contains(v.Why, "origin/master に無い commit") {
		t.Errorf("= %s / %q", v.Action, v.Why)
	}
}

// reflog にしか無い取り込んでいない版 (amend で外した前の版) は、消す前に refs/pro-con/removed に残す。
func TestCleanKeepsReflogOnlyCommits(t *testing.T) {
	f := newFixture(t, sandbox)
	wt := f.add("C-001")
	old := f.commit(wt, "draft.txt")
	write(t, filepath.Join(wt, "draft.txt"), "final\n")
	git(t, wt, "commit", "-q", "-a", "--amend", "-m", "final")
	f.land(git(t, wt, "rev-parse", "HEAD"), false)
	res := f.clean(f.scan(), Options{})
	if r := res["pc-c-001"]; r.Outcome != Removed {
		t.Fatalf("= %s (%s)", r.Outcome, r.Detail)
	}
	if got := git(t, f.repo, "rev-parse", "refs/pro-con/removed/pc-c-001/"+old); got != old {
		t.Errorf("amend で外した版が残っていない: %s", got)
	}
}

// run0 は rc 1 も失敗にする (gitx.Run は rc 1 を結果として返す)。
func TestRun0FailsOnRC1(t *testing.T) {
	f := newFixture(t, sandbox)
	wt := f.add("C-001")
	sha := f.commit(wt, "x.txt")
	if err := run0(context.Background(), f.repo, "merge-base", "--is-ancestor", sha, "master"); err == nil {
		t.Error("rc 1 を成功と読んだ")
	}
}
