package tmpclean

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"tmpclean/internal/runner"
)

// wtFake は git を本物で起こし、lsof -d cwd だけを差し替える runner。cwd は lsof の n 行に出す path (/private の付く形を含む)。
type wtFake struct {
	cwd     map[int]string // pid → cwd
	lsofOut *string        // 指定すれば lsof の出力をそのまま返す (失敗を作る)
}

func (f *wtFake) run(ctx context.Context, name string, args ...string) (string, string, int, error) {
	if name != "lsof" {
		return runner.Exec(ctx, name, args...)
	}
	if f.lsofOut != nil {
		return *f.lsofOut, "", 0, nil
	}
	var b strings.Builder
	// 本物の形 (p / c / fcwd / n が 1 組)。下限 (lsofCwdMin) に届くよう、関係の無い cwd で埋める
	for i := range lsofCwdMin {
		fmt.Fprintf(&b, "p%d\ncfiller\nfcwd\nn/filler/%d\n", 10000+i, i)
	}
	for pid, cwd := range f.cwd {
		fmt.Fprintf(&b, "p%d\ncproc%d\nfcwd\nn%s\n", pid, pid, cwd)
	}
	return b.String(), "", 0, nil
}

func wtEnv(t *testing.T) {
	t.Helper()
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_AUTHOR_NAME", "t")
	t.Setenv("GIT_AUTHOR_EMAIL", "t@example.com")
	t.Setenv("GIT_COMMITTER_NAME", "t")
	t.Setenv("GIT_COMMITTER_EMAIL", "t@example.com")
	// commit の後に背景で走る自動メンテナンスは、gitdir のファイルの無い登録を prune する。fixture が走査の途中で消えて結果が揺れる
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "maintenance.auto")
	t.Setenv("GIT_CONFIG_VALUE_0", "false")
}

func gitT(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, errOut, rc, err := runner.Exec(context.Background(), "git", append([]string{"-C", dir, "-c", "protocol.file.allow=always"}, args...)...)
	if err != nil || rc != 0 {
		t.Fatalf("git %v (in %s): rc=%d err=%v\n%s", args, dir, rc, err, errOut)
	}
	return out
}

// newRepo は commit を 1 つ持つ repo を作る。
func newRepo(t *testing.T, dir string) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	gitT(t, dir, "init", "-q", "-b", "master")
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitT(t, dir, "add", "a.txt")
	gitT(t, dir, "commit", "-q", "-m", "init")
	return dir
}

// wtRoot は wtEnv を張り、symlink を解いた使い捨ての dir を返す (macOS の /var は /private/var への symlink)。
func wtRoot(t *testing.T) string {
	t.Helper()
	wtEnv(t)
	r, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// wtScanT は 30 日後の時刻で数える (作ったばかりの worktree を「古い」にする)。
func wtScanT(t *testing.T, f *wtFake, roots ...string) WorktreeReport {
	t.Helper()
	return wtScanAt(t, f, time.Now().Add(30*24*time.Hour), roots...)
}

func wtScanAt(t *testing.T, f *wtFake, now time.Time, roots ...string) WorktreeReport {
	t.Helper()
	d := deps{run: f.run, now: func() time.Time { return now }}
	rep, err := scanWorktrees(context.Background(), d, roots, 7)
	if err != nil {
		t.Fatalf("scanWorktrees: %v", err)
	}
	return rep
}

func wtByPath(rep WorktreeReport, p string) (WorktreeEntry, bool) {
	for _, w := range rep.Worktrees {
		if w.Path == p {
			return w, true
		}
	}
	return WorktreeEntry{}, false
}

// 0 件と未完了を分ける: repo の無い根は complete で 0 件、無い根は skipped で complete、根の中の読めない dir は complete=false。
func TestWorktreesZeroVersusIncomplete(t *testing.T) {
	empty := wtRoot(t)
	missing := filepath.Join(empty, "no-such")
	rep := wtScanT(t, &wtFake{}, empty, missing)
	if !rep.Complete || len(rep.Worktrees) != 0 || rep.Repos != 0 {
		t.Fatalf("空の根: complete=%v worktrees=%d repos=%d failures=%v", rep.Complete, len(rep.Worktrees), rep.Repos, rep.Failures)
	}
	if len(rep.Skipped) != 1 || rep.Skipped[0] != missing {
		t.Fatalf("無い根は skipped に出す: %v", rep.Skipped)
	}

	root := wtRoot(t)
	locked := filepath.Join(root, "locked")
	if err := os.Mkdir(locked, 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0o755) })
	rep = wtScanT(t, &wtFake{}, root)
	if rep.Complete || len(rep.Failures) != 1 || rep.Failures[0].Path != locked {
		t.Fatalf("読めない dir は failures に出し complete=false: complete=%v failures=%v", rep.Complete, rep.Failures)
	}
}

func TestWorktreesUnreadableRootStops(t *testing.T) {
	root := filepath.Join(wtRoot(t), "r")
	if err := os.Mkdir(root, 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(root, 0o755) })
	var out, errb bytes.Buffer
	d := deps{run: (&wtFake{}).run, now: time.Now}
	if rc := run(context.Background(), d, []string{"worktrees", "-root", root}, &out, &errb); rc != exitStopped {
		t.Fatalf("根を 1 つも読めなければ 2 で止める: rc=%d stderr=%s", rc, errb.String())
	}
}

// submodule の 1 つが壊れていても (checkout の .git ファイルが消えた・gitdir が無い所を指す)、git dir から辿るので
// 両方の submodule の worktree が見える (submodule foreach / .gitmodules の checkout から辿ると後ろか壊れた方を落とす)。
func TestWorktreesBrokenSubmoduleDoesNotHideOthers(t *testing.T) {
	root := wtRoot(t)
	src := wtRoot(t)
	subA := newRepo(t, filepath.Join(src, "a"))
	subB := newRepo(t, filepath.Join(src, "b"))
	sup := newRepo(t, filepath.Join(root, "sup"))
	gitT(t, sup, "submodule", "add", "-q", subA, "a")
	gitT(t, sup, "submodule", "add", "-q", subB, "b")
	gitT(t, sup, "commit", "-q", "-m", "subs")
	wtA := filepath.Join(root, "wt-a")
	wtB := filepath.Join(root, "wt-b")
	gitT(t, filepath.Join(sup, "a"), "worktree", "add", "-q", "--detach", wtA)
	gitT(t, filepath.Join(sup, "b"), "worktree", "add", "-q", "--detach", wtB)

	for _, breakA := range []struct {
		name string
		do   func()
	}{
		{"checkout の .git ファイルを消す", func() { _ = os.Remove(filepath.Join(sup, "a", ".git")) }},
		{"checkout の .git ファイルが無い gitdir を指す", func() {
			_ = os.WriteFile(filepath.Join(sup, "a", ".git"), []byte("gitdir: ../no-such-gitdir\n"), 0o644)
		}},
	} {
		t.Run(breakA.name, func(t *testing.T) {
			breakA.do()
			rep := wtScanT(t, &wtFake{}, root)
			if rep.Submodules != 2 {
				t.Errorf("submodule は 2 つ: %d", rep.Submodules)
			}
			for _, wt := range []string{wtA, wtB} {
				if _, ok := wtByPath(rep, wt); !ok {
					t.Errorf("%s が列挙されない: %+v failures=%v", wt, rep.Worktrees, rep.Failures)
				}
			}
		})
	}
}

// 中で動くプロセスは path と一致するか path + "/" で始まるものだけ。名前の続く隣の worktree (wt-a と wt-a2) を巻き込まない。
// lsof は /private の付く形を返すので、/var の形で登録した path とも揃える。
func TestWorktreesProcessMatchesOnlyInside(t *testing.T) {
	wtEnv(t)
	tmp := t.TempDir() // /var/folders/... (symlink を解いていない形で登録する)
	repo := newRepo(t, filepath.Join(tmp, "repo"))
	wtA := filepath.Join(tmp, "wt-a")
	wtA2 := filepath.Join(tmp, "wt-a2")
	gitT(t, repo, "worktree", "add", "-q", "--detach", wtA)
	gitT(t, repo, "worktree", "add", "-q", "--detach", wtA2)
	realA, err := filepath.EvalSymlinks(wtA)
	if err != nil {
		t.Fatal(err)
	}
	realA2, err := filepath.EvalSymlinks(wtA2)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(wtA2, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	f := &wtFake{cwd: map[int]string{4242: normalizeLsofPath(realA2) + "/sub"}}
	rep := wtScanT(t, f, tmp)
	a, ok := wtByPath(rep, realA)
	if !ok {
		t.Fatalf("wt-a が無い: %+v", rep.Worktrees)
	}
	if len(a.Procs) != 0 || a.Class != wtCandidate {
		t.Errorf("wt-a に隣の wt-a2 のプロセスを数えた: class=%s procs=%v reason=%s", a.Class, a.Procs, a.Reason)
	}
	a2, _ := wtByPath(rep, realA2)
	if len(a2.Procs) != 1 || a2.Class != wtKeep {
		t.Errorf("wt-a2 の中のプロセスを数えない: class=%s procs=%v", a2.Class, a2.Procs)
	}
}

// 相対の gitdir は `.git` のファイルの dir から解決する。在る登録を指す相対の gitdir を残骸に数えない。無い登録を指すものは残骸。
func TestWorktreesRelativeGitdirOrphan(t *testing.T) {
	root := wtRoot(t)
	repo := newRepo(t, filepath.Join(root, "repo"))
	wt := filepath.Join(root, "wt")
	gitT(t, repo, "worktree", "add", "-q", "--detach", wt)
	rel, err := filepath.Rel(wt, filepath.Join(repo, ".git", "worktrees", "wt"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wt, ".git"), []byte("gitdir: "+rel+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gone := filepath.Join(root, "gone")
	if err := os.Mkdir(gone, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(gone, ".git"), []byte("gitdir: ../repo/.git/worktrees/gone\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	rep := wtScanT(t, &wtFake{}, root)
	if len(rep.Orphans) != 1 || rep.Orphans[0].Path != gone {
		t.Fatalf("残骸は gone だけ: %+v", rep.Orphans)
	}
}

// 数えるのは読み取りだけ: git status が stat の古い index を書き戻すと、最後に触った時刻 (index の mtime) が今に変わり、
// 他人の worktree に index.lock も作る。--no-optional-locks で打つので index は変わらない。
func TestWorktreesDoesNotTouchIndex(t *testing.T) {
	root := wtRoot(t)
	repo := newRepo(t, filepath.Join(root, "repo"))
	wt := filepath.Join(root, "wt")
	gitT(t, repo, "worktree", "add", "-q", "--detach", wt)
	old := time.Now().Add(-48 * time.Hour)
	// tracked のファイルの mtime を index の記録と食い違わせる (status が refresh したくなる形)。中身は同じなので変更には数えない
	if err := os.Chtimes(filepath.Join(wt, "a.txt"), time.Now(), time.Now()); err != nil {
		t.Fatal(err)
	}
	index := filepath.Join(repo, ".git", "worktrees", "wt", "index")
	if err := os.Chtimes(index, old, old); err != nil {
		t.Fatal(err)
	}
	rep := wtScanT(t, &wtFake{}, root)
	w, ok := wtByPath(rep, wt)
	if !ok || w.Dirty != 0 {
		t.Fatalf("wt: ok=%v %+v", ok, w)
	}
	fi, err := os.Stat(index)
	if err != nil {
		t.Fatal(err)
	}
	if !fi.ModTime().Equal(old) {
		t.Errorf("index を書き戻した: mtime %v → %v", old, fi.ModTime())
	}
}

// 分け方: 変更 → keep、無視されたファイル (git worktree remove が黙って消す) → ask、参照の無くなる commit → ask、何も無い → candidate、
// 消えた worktree → prunable。lsof が失敗したら全件「判定できない」で残し、complete=false。
func TestWorktreesClassify(t *testing.T) {
	root := wtRoot(t)
	repo := newRepo(t, filepath.Join(root, "repo"))
	if err := os.WriteFile(filepath.Join(repo, ".gitignore"), []byte("out/\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitT(t, repo, "add", ".gitignore")
	gitT(t, repo, "commit", "-q", "-m", "ignore")
	mk := func(name string) string {
		p := filepath.Join(root, name)
		gitT(t, repo, "worktree", "add", "-q", "--detach", p)
		return p
	}
	clean, dirty, ignored, unique, gone := mk("clean"), mk("dirty"), mk("ignored"), mk("unique"), mk("gone")
	if err := os.WriteFile(filepath.Join(dirty, "a.txt"), []byte("changed\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(ignored, "out"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ignored, "out", "report.md"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitT(t, unique, "commit", "-q", "--allow-empty", "-m", "only here")
	if err := os.RemoveAll(gone); err != nil {
		t.Fatal(err)
	}

	rep := wtScanT(t, &wtFake{}, root)
	want := map[string]string{clean: wtCandidate, dirty: wtKeep, ignored: wtAsk, unique: wtAsk, gone: wtPrunable}
	for p, class := range want {
		w, ok := wtByPath(rep, p)
		if !ok || w.Class != class {
			t.Errorf("%s: class=%q want %q (reason=%s)", filepath.Base(p), w.Class, class, w.Reason)
		}
	}
	if w, _ := wtByPath(rep, unique); w.Unique != 1 || w.Target != "" {
		t.Errorf("unique: %+v (origin が無いので取り込む先は空)", w)
	}
	if !rep.Complete {
		t.Errorf("complete=false: %v", rep.Failures)
	}

	few := "p1\ncx\nfcwd\nn/\n"
	rep = wtScanT(t, &wtFake{lsofOut: &few}, root)
	if rep.Complete {
		t.Error("lsof の件数が少なければ complete=false")
	}
	if w, _ := wtByPath(rep, clean); w.Class != wtKeep || !strings.Contains(w.Reason, "判定できない") {
		t.Errorf("lsof の失敗で候補にした: %+v", w)
	}
}

// JSON の出力は complete=false でも書き、rc は 1。
func TestWorktreesJSONAndRC(t *testing.T) {
	root := wtRoot(t)
	locked := filepath.Join(root, "locked")
	if err := os.Mkdir(locked, 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0o755) })
	var out, errb bytes.Buffer
	d := deps{run: (&wtFake{}).run, now: time.Now}
	rc := run(context.Background(), d, []string{"worktrees", "-root", root, "-json"}, &out, &errb)
	if rc != exitFailed {
		t.Fatalf("rc=%d stderr=%s", rc, errb.String())
	}
	var rep WorktreeReport
	if err := json.Unmarshal(out.Bytes(), &rep); err != nil {
		t.Fatalf("JSON を読めない: %v\n%s", err, out.String())
	}
	if rep.Complete || len(rep.Failures) != 1 {
		t.Errorf("complete=%v failures=%v", rep.Complete, rep.Failures)
	}
}

// 数える repo は他人のもの。repo の設定に書かれたコマンド (fsmonitor・filter の clean) を走らせない。
func TestWorktreesDoesNotRunRepoConfigCommands(t *testing.T) {
	root := wtRoot(t)
	repo := newRepo(t, filepath.Join(root, "repo"))
	wt := filepath.Join(root, "wt")
	gitT(t, repo, "worktree", "add", "-q", "--detach", wt)
	marker := filepath.Join(root, "ran")
	gitT(t, repo, "config", "core.fsmonitor", "touch "+marker+"-fsmonitor; false")
	gitT(t, repo, "config", "filter.evil.clean", "touch "+marker+"-clean; cat")
	if err := os.WriteFile(filepath.Join(wt, ".gitattributes"), []byte("*.txt filter=evil\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// 大きさは同じで mtime だけ変える。大きさが違えば git は中身を読まずに「変わった」と決め、clean filter を通さない
	future := time.Now().Add(time.Hour)
	if err := os.Chtimes(filepath.Join(wt, "a.txt"), future, future); err != nil {
		t.Fatal(err)
	}
	rep := wtScanT(t, &wtFake{}, root)
	if _, ok := wtByPath(rep, wt); !ok {
		t.Fatalf("wt が無い: %+v failures=%v", rep.Worktrees, rep.Failures)
	}
	for _, sfx := range []string{"-fsmonitor", "-clean"} {
		if _, err := os.Stat(marker + sfx); err == nil {
			t.Errorf("repo の設定のコマンドが走った: %s", sfx)
		}
	}
}

// submodule を初期化した worktree は、中の変更を数えないので残す (git worktree remove もこの形を消さない)。
func TestWorktreesKeepsWorktreeWithSubmodules(t *testing.T) {
	root := wtRoot(t)
	sub := newRepo(t, filepath.Join(wtRoot(t), "sub"))
	repo := newRepo(t, filepath.Join(root, "repo"))
	gitT(t, repo, "submodule", "add", "-q", sub, "s")
	gitT(t, repo, "commit", "-q", "-m", "sub")
	wt := filepath.Join(root, "wt")
	gitT(t, repo, "worktree", "add", "-q", "--detach", wt)
	gitT(t, wt, "submodule", "update", "-q", "--init")
	// submodule の git dir のローカルの filter も走らせない (status が submodule の中で子の git を起こすと走る)
	marker := filepath.Join(root, "ran-sub-clean")
	sm := filepath.Join(wt, "s")
	gitT(t, sm, "config", "filter.evil.clean", "touch "+marker+"; cat")
	if err := os.WriteFile(filepath.Join(sm, ".gitattributes"), []byte("*.txt filter=evil\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	future := time.Now().Add(time.Hour)
	if err := os.Chtimes(filepath.Join(sm, "a.txt"), future, future); err != nil {
		t.Fatal(err)
	}
	rep := wtScanT(t, &wtFake{}, root)
	w, ok := wtByPath(rep, wt)
	if !ok || w.Class != wtKeep || !w.HasSubmodules {
		t.Fatalf("submodule を持つ worktree を残さない: ok=%v %+v", ok, w)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Error("submodule の git dir の filter が走った")
	}
}

// 消すと失うものがある・使っている worktree は候補にしない。どれも git worktree remove (--force なし) が黙って通る形か、使用中の印。
func TestWorktreesKeepsWhatRemoveWouldLose(t *testing.T) {
	root := wtRoot(t)
	repo := newRepo(t, filepath.Join(root, "repo"))
	mk := func(name string) string {
		p := filepath.Join(root, name)
		gitT(t, repo, "worktree", "add", "-q", "--detach", p)
		return p
	}
	gitDirOf := func(wt string) string {
		return strings.TrimSpace(gitT(t, wt, "rev-parse", "--absolute-git-dir"))
	}
	assumed, skipped, wtRef, locked, nonASCII := mk("assumed"), mk("skipped"), mk("wtref"), mk("locked"), mk("wt-é")
	for wt, flag := range map[string]string{assumed: "--assume-unchanged", skipped: "--skip-worktree"} {
		if err := os.WriteFile(filepath.Join(wt, "a.txt"), []byte("modified\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		gitT(t, wt, "update-index", flag, "a.txt")
	}
	gitT(t, wtRef, "commit", "-q", "--allow-empty", "-m", "only in refs/worktree")
	gitT(t, wtRef, "update-ref", "refs/worktree/keep", "HEAD")
	gitT(t, wtRef, "reset", "-q", "--hard", "master")
	// 途中の操作の印。cherry-pick / revert の連続は、衝突を解いて commit した後は sequencer/ だけが残る
	head := strings.TrimSpace(gitT(t, repo, "rev-parse", "HEAD"))
	ops := map[string]string{}
	// notes の merge の途中は、解決を登録の dir の NOTES_MERGE_WORKTREE/ に書く (remove は登録ごと消す)
	for _, op := range []string{"MERGE_HEAD", "CHERRY_PICK_HEAD", "REVERT_HEAD", "BISECT_LOG", "rebase-merge", "rebase-apply", "sequencer", "NOTES_MERGE_WORKTREE", "NOTES_MERGE_PARTIAL"} {
		wt := mk("op-" + op)
		ops[op] = wt
		mark := filepath.Join(gitDirOf(wt), op)
		var err error
		if strings.HasPrefix(op, "rebase-") || op == "sequencer" || op == "NOTES_MERGE_WORKTREE" {
			err = os.Mkdir(mark, 0o755)
		} else {
			err = os.WriteFile(mark, []byte(head+"\n"), 0o644)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	gitT(t, repo, "worktree", "lock", locked)

	rep := wtScanT(t, &wtFake{}, root)
	for _, c := range []struct {
		wt, class, reason string
	}{
		{assumed, wtKeep, "assume-unchanged"},
		{skipped, wtKeep, "skip-worktree"},
		{wtRef, wtAsk, "参照の無くなる commit が 1 件"},
		{locked, wtKeep, "lock"},
		{nonASCII, wtKeep, "lsof が書き換える文字"},
	} {
		w, ok := wtByPath(rep, c.wt)
		if !ok || w.Class != c.class || !strings.Contains(w.Reason, c.reason) {
			t.Errorf("%s: class=%q reason=%q, want %q (%q を含む)", filepath.Base(c.wt), w.Class, w.Reason, c.class, c.reason)
		}
	}

	for op, wt := range ops {
		if w, _ := wtByPath(rep, wt); w.Class != wtKeep || !slices.Contains(w.Ops, op) {
			t.Errorf("途中の操作 %s の worktree: class=%q ops=%v reason=%q", op, w.Class, w.Ops, w.Reason)
		}
	}

	// 最後に触ってから days 日未満のものは残す (使っている途中の worktree を守る主な条件)
	fresh := mk("fresh")
	rep = wtScanAt(t, &wtFake{}, time.Now(), root)
	if w, _ := wtByPath(rep, fresh); w.Class != wtKeep || !strings.Contains(w.Reason, "日未満") {
		t.Errorf("作ったばかりの worktree を候補にした: %+v", w)
	}
}

// 登録した path と lsof の path の大小が違っても (APFS は大小を区別しない)、中で動くプロセスを見落とさない。
func TestWorktreesProcessMatchIgnoresCase(t *testing.T) {
	root := wtRoot(t)
	repo := newRepo(t, filepath.Join(root, "repo"))
	if err := os.Mkdir(filepath.Join(root, "CaseDir"), 0o755); err != nil {
		t.Fatal(err)
	}
	wt := filepath.Join(root, "casedir", "wt")
	gitT(t, repo, "worktree", "add", "-q", "--detach", wt)
	f := &wtFake{cwd: map[int]string{4242: normalizeLsofPath(filepath.Join(root, "CaseDir", "wt"))}}
	rep := wtScanT(t, f, root)
	w, ok := wtByPath(rep, wt)
	if !ok || w.Class != wtKeep || len(w.Procs) != 1 {
		t.Errorf("大小の違う path のプロセスを見落とした: ok=%v %+v", ok, w)
	}
}

// 列挙が黙って欠けない: symlink の根・深さ 7 の repo・bare repo・入れ子の submodule・status.showUntrackedFiles=no の repo の worktree も数える。
func TestWorktreesEnumeratesAllShapes(t *testing.T) {
	real := wtRoot(t)
	link := filepath.Join(wtRoot(t), "link")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	src := wtRoot(t)
	var want []string
	add := func(repo, name string) {
		p := filepath.Join(real, "wts", name)
		gitT(t, repo, "worktree", "add", "-q", "--detach", p)
		want = append(want, p)
	}
	deep := newRepo(t, filepath.Join(real, "a", "b", "c", "d", "e", "f", "deep"))
	add(deep, "deep")
	bare := filepath.Join(real, "bare.git")
	gitT(t, real, "clone", "-q", "--bare", deep, bare)
	add(bare, "bare")
	inner := newRepo(t, filepath.Join(src, "inner"))
	mid := newRepo(t, filepath.Join(src, "mid"))
	gitT(t, mid, "submodule", "add", "-q", inner, "inner")
	gitT(t, mid, "commit", "-q", "-m", "inner")
	top := newRepo(t, filepath.Join(real, "top"))
	gitT(t, top, "submodule", "add", "-q", mid, "mid")
	gitT(t, top, "commit", "-q", "-m", "mid")
	gitT(t, top, "submodule", "update", "-q", "--init", "--recursive")
	add(filepath.Join(top, "mid", "inner"), "nested")
	// linked worktree の中で初期化した submodule の git dir は <common>/worktrees/<名前>/modules に置かれる
	topWt := filepath.Join(real, "wts", "top-linked")
	gitT(t, top, "worktree", "add", "-q", "--detach", topWt)
	gitT(t, topWt, "submodule", "update", "-q", "--init")
	add(filepath.Join(topWt, "mid"), "in-linked")
	// repo の bin/wt は repo 自身の worktree にだけ使う (submodule の worktree には使わない)
	if err := os.MkdirAll(filepath.Join(top, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(top, "bin", "wt"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	quiet := newRepo(t, filepath.Join(real, "quiet"))
	gitT(t, quiet, "config", "status.showUntrackedFiles", "no")
	add(quiet, "quiet")

	rep := wtScanT(t, &wtFake{}, link)
	if !rep.Complete {
		t.Errorf("complete=false: %v", rep.Failures)
	}
	for _, p := range want {
		if w, ok := wtByPath(rep, p); !ok || w.Class != wtCandidate {
			t.Errorf("%s が候補として数えられない: ok=%v %+v (failures=%v)", filepath.Base(p), ok, w, rep.Failures)
		}
	}
	if w, _ := wtByPath(rep, topWt); w.WtTool != filepath.Join(top, "bin", "wt") {
		t.Errorf("repo 自身の worktree に bin/wt を使わない: %q", w.WtTool)
	}
	if w, _ := wtByPath(rep, filepath.Join(real, "wts", "nested")); w.WtTool != "" {
		t.Errorf("submodule の worktree に repo の bin/wt を使う: %q", w.WtTool)
	}
}

func TestWorktreesAllRootsMissingStops(t *testing.T) {
	missing := filepath.Join(wtRoot(t), "no-such")
	d := deps{run: (&wtFake{}).run, now: time.Now}
	if _, err := scanWorktrees(context.Background(), d, []string{missing}, 7); err == nil {
		t.Fatal("根が全部無いのに 0 件で走り切った")
	}
}

// 実体の無い登録も、登録の HEAD・refs/worktree から辿れる commit を持つ。dir を mv しただけの worktree は登録を直せば戻る。どちらも登録を消さない。
func TestWorktreesPrunableKeepsWhatRegistrationHolds(t *testing.T) {
	root := wtRoot(t)
	repo := newRepo(t, filepath.Join(root, "repo"))
	mk := func(name string, commit bool) string {
		p := filepath.Join(root, name)
		gitT(t, repo, "worktree", "add", "-q", "--detach", p)
		if commit {
			gitT(t, p, "commit", "-q", "--allow-empty", "-m", "only here")
		}
		return p
	}
	gone, goneWithCommit, refOnly, moved := mk("gone", false), mk("gone-commit", true), mk("ref-only", false), mk("moved", true)
	gitT(t, refOnly, "commit", "-q", "--allow-empty", "-m", "only in refs/worktree")
	gitT(t, refOnly, "update-ref", "refs/worktree/keep", "HEAD")
	gitT(t, refOnly, "reset", "-q", "--hard", "master")
	for _, p := range []string{gone, goneWithCommit, refOnly} {
		if err := os.RemoveAll(p); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Rename(moved, moved+"-new"); err != nil {
		t.Fatal(err)
	}
	rep := wtScanT(t, &wtFake{}, root)
	for _, c := range []struct{ wt, class, reason string }{
		{gone, wtPrunable, "実体の無い登録"},
		{goneWithCommit, wtAsk, "参照の無くなる commit が 1 件"},
		{refOnly, wtAsk, "参照の無くなる commit が 1 件"},
		{moved, wtKeep, "git worktree repair " + moved + "-new"},
	} {
		if w, ok := wtByPath(rep, c.wt); !ok || w.Class != c.class || !strings.Contains(w.Reason, c.reason) {
			t.Errorf("%s: ok=%v class=%q reason=%q, want %q (%q を含む)", filepath.Base(c.wt), ok, w.Class, w.Reason, c.class, c.reason)
		}
	}
	// 移された worktree から repo を辿り直しても、同じ repo を二度数えない
	if !rep.Complete || len(rep.Orphans) != 0 || rep.Repos != 1 {
		t.Errorf("complete=%v failures=%v orphans=%v repos=%d", rep.Complete, rep.Failures, rep.Orphans, rep.Repos)
	}
}

// 根の中の `.git` のファイルからも repo を辿る: repo が根の外にある worktree・--separate-git-dir の repo・`.git` が symlink の repo。
func TestWorktreesFindsReposThroughGitFiles(t *testing.T) {
	root, outside := wtRoot(t), wtRoot(t)
	far := newRepo(t, filepath.Join(outside, "far"))
	farWt := filepath.Join(root, "far-wt")
	gitT(t, far, "worktree", "add", "-q", "--detach", farWt)

	sep := filepath.Join(root, "sep")
	gitT(t, outside, "init", "-q", "-b", "master", "--separate-git-dir="+filepath.Join(outside, "sep.git"), sep)
	gitT(t, sep, "commit", "-q", "--allow-empty", "-m", "init")
	sepWt := filepath.Join(outside, "sep-wt")
	gitT(t, sep, "worktree", "add", "-q", "--detach", sepWt)

	sym := newRepo(t, filepath.Join(root, "sym"))
	if err := os.Rename(filepath.Join(sym, ".git"), filepath.Join(outside, "sym.git")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "sym.git"), filepath.Join(sym, ".git")); err != nil {
		t.Fatal(err)
	}
	symWt := filepath.Join(outside, "sym-wt")
	gitT(t, sym, "worktree", "add", "-q", "--detach", symWt)

	rep := wtScanT(t, &wtFake{}, root)
	for _, p := range []string{farWt, sepWt, symWt} {
		if w, ok := wtByPath(rep, p); !ok || w.Class != wtCandidate {
			t.Errorf("%s: ok=%v %+v", filepath.Base(p), ok, w)
		}
	}
	if !rep.Complete {
		t.Errorf("complete=false: %v", rep.Failures)
	}
}

// worktree の config.worktree の core.worktree が別の木を指しても、その worktree 自身の木を数える (無視されたファイルを見落とさない)。
func TestWorktreesReadsItsOwnTreeDespiteCoreWorktree(t *testing.T) {
	root := wtRoot(t)
	repo := newRepo(t, filepath.Join(root, "repo"))
	gitT(t, repo, "config", "extensions.worktreeConfig", "true")
	w1, w2 := filepath.Join(root, "w1"), filepath.Join(root, "w2")
	gitT(t, repo, "worktree", "add", "-q", "--detach", w1)
	gitT(t, repo, "worktree", "add", "-q", "--detach", w2)
	gitT(t, w1, "config", "--worktree", "core.worktree", w2)
	if err := os.WriteFile(filepath.Join(repo, ".git", "info", "exclude"), []byte("*.log\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(w1, "data.log"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	rep := wtScanT(t, &wtFake{}, root)
	if w, _ := wtByPath(rep, w1); w.Ignored != 1 || w.Class != wtAsk {
		t.Errorf("w1 の無視されたファイルを数えない: %+v", w)
	}
}

// 壊れた `.git` のファイル (テストの fixture によくある) を失敗に数えない。git dir でないものを指すものは見ず、登録の形でないものは残骸に出す。
func TestWorktreesBrokenGitFilesAreNotFailures(t *testing.T) {
	root := wtRoot(t)
	repo := newRepo(t, filepath.Join(root, "repo"))
	write := func(dir, line string) {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, ".git"), []byte(line+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(root, "not-git"), "gitdir: "+filepath.Join(root, "repo", "a.txt"))
	write(filepath.Join(root, "bad-char"), "gitdir: "+filepath.Join(repo, ".git", "worktrees", "x\x00y"))
	noGitdir := filepath.Join(repo, ".git", "worktrees", "no-gitdir")
	if err := os.MkdirAll(noGitdir, 0o755); err != nil {
		t.Fatal(err)
	}
	write(filepath.Join(root, "no-gitdir"), "gitdir: "+noGitdir)
	fakeCommon := filepath.Join(root, "fake", "worktrees", "w")
	if err := os.MkdirAll(fakeCommon, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(fakeCommon, "gitdir"), []byte(filepath.Join(root, "fake-wt", ".git")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	write(filepath.Join(root, "fake-wt"), "gitdir: "+fakeCommon)

	rep := wtScanT(t, &wtFake{}, root)
	if !rep.Complete {
		t.Errorf("壊れた .git を失敗に数えた: %v", rep.Failures)
	}
	got := map[string]bool{}
	for _, o := range rep.Orphans {
		got[filepath.Base(o.Path)] = true
	}
	for _, name := range []string{"bad-char", "fake-wt"} {
		if !got[name] {
			t.Errorf("%s を残骸に出さない: %v", name, rep.Orphans)
		}
	}
	// 登録の gitdir のファイルが無いだけなら、中の git は動き repair で戻る。残骸にしない
	if w, ok := wtByPath(rep, filepath.Join(root, "no-gitdir")); got["no-gitdir"] || !ok || w.Class != wtKeep {
		t.Errorf("gitdir のファイルが無い登録の worktree を残さない: ok=%v %+v orphans=%v", ok, w, rep.Orphans)
	}
	if got["not-git"] || rep.Repos != 1 {
		t.Errorf("git dir でないものを数えた: repos=%d orphans=%v", rep.Repos, rep.Orphans)
	}
}

// 移された・壊れた・写された worktree は、残骸にも候補にもしない (repair で戻るものを消させない)。
func TestWorktreesRecoverableShapesAreKept(t *testing.T) {
	root := wtRoot(t)

	// repo ごと mv: worktree の `.git` は古い登録を指し、登録は新しい場所で prunable になる
	r1 := newRepo(t, filepath.Join(root, "r1"))
	w1 := filepath.Join(r1, ".claude", "worktrees", "w")
	gitT(t, r1, "worktree", "add", "-q", "--detach", w1)
	if err := os.WriteFile(filepath.Join(w1, "a.txt"), []byte("changed\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	r1moved := filepath.Join(root, "r1-moved")
	if err := os.Rename(r1, r1moved); err != nil {
		t.Fatal(err)
	}

	// 写し: 生きた worktree を cp した dir は同じ登録を指す
	r2 := newRepo(t, filepath.Join(root, "r2"))
	w2 := filepath.Join(root, "w2")
	gitT(t, r2, "worktree", "add", "-q", "--detach", w2)
	w2copy := filepath.Join(root, "w2-copy")
	if err := os.CopyFS(w2copy, os.DirFS(w2)); err != nil {
		t.Fatal(err)
	}

	// --relative-paths の登録が prunable になった
	r3 := newRepo(t, filepath.Join(root, "r3"))
	w3 := filepath.Join(root, "w3")
	gitT(t, r3, "worktree", "add", "-q", "--relative-paths", "--detach", w3)
	if err := os.RemoveAll(w3); err != nil {
		t.Fatal(err)
	}

	// dir は在って `.git` だけが無い
	r4 := newRepo(t, filepath.Join(root, "r4"))
	w4 := filepath.Join(root, "w4")
	gitT(t, r4, "worktree", "add", "-q", "--detach", w4)
	if err := os.Remove(filepath.Join(w4, ".git")); err != nil {
		t.Fatal(err)
	}

	rep := wtScanT(t, &wtFake{}, root)
	if len(rep.Orphans) != 0 {
		t.Errorf("repair で戻るものを残骸にした: %v", rep.Orphans)
	}
	for _, c := range []struct{ wt, class, reason string }{
		{filepath.Join(r1moved, ".claude", "worktrees", "w"), wtKeep, "名前が同じ prunable の登録"},
		{w1, wtKeep, "repair"},
		{w2, wtCandidate, ""},
		{w2copy, wtKeep, "コピー"},
		{w3, wtPrunable, "実体の無い登録"},
		{w4, wtKeep, ".git が無い"},
	} {
		if w, ok := wtByPath(rep, c.wt); !ok || w.Class != c.class || !strings.Contains(w.Reason, c.reason) {
			t.Errorf("%s: ok=%v class=%q reason=%q, want %q (%q を含む)", c.wt, ok, w.Class, w.Reason, c.class, c.reason)
		}
	}
	if !rep.Complete {
		t.Errorf("complete=false: %v", rep.Failures)
	}
}

// 実体の無い登録は、path で登録を引く。名前 (basename) で引くと、同じ名前の別の worktree の登録の commit を数える。
func TestWorktreesPrunableFindsRegistrationByPath(t *testing.T) {
	root := wtRoot(t)
	repo := newRepo(t, filepath.Join(root, "repo"))
	a, b := filepath.Join(root, "a", "w"), filepath.Join(root, "b", "w")
	gitT(t, repo, "worktree", "add", "-q", "--detach", a)
	gitT(t, repo, "worktree", "add", "-q", "--detach", b)
	gitT(t, b, "commit", "-q", "--allow-empty", "-m", "only in b")
	if err := os.RemoveAll(b); err != nil {
		t.Fatal(err)
	}
	rep := wtScanT(t, &wtFake{}, root)
	if w, _ := wtByPath(rep, b); w.Class != wtAsk || w.Unique != 1 {
		t.Errorf("b の登録の commit を数えない: %+v", w)
	}
}

// 歩いた path と登録の path の大小が違っても、同じ worktree として 1 件で数える (移されたと読まない)。
func TestWorktreesCaseDifferentPathIsSameWorktree(t *testing.T) {
	root := wtRoot(t)
	repo := newRepo(t, filepath.Join(root, "repo"))
	if err := os.Mkdir(filepath.Join(root, "WT"), 0o755); err != nil {
		t.Fatal(err)
	}
	wt := filepath.Join(root, "wt")
	gitT(t, repo, "worktree", "add", "-q", "--detach", wt)
	rep := wtScanT(t, &wtFake{}, root)
	if len(rep.Worktrees) != 1 || rep.Worktrees[0].Class != wtCandidate {
		t.Errorf("大小の違う path を別の worktree に数えた: %+v", rep.Worktrees)
	}
}

// repo だけを mv した worktree (登録はまだ worktree を指す) を、一覧の行と残骸の 2 回に数えない。
func TestWorktreesRepoMovedWorktreeStaysIsCountedOnce(t *testing.T) {
	root := wtRoot(t)
	repo := newRepo(t, filepath.Join(root, "R"))
	wt := filepath.Join(root, "wt")
	gitT(t, repo, "worktree", "add", "-q", "--detach", wt)
	if err := os.Rename(repo, filepath.Join(root, "R2")); err != nil {
		t.Fatal(err)
	}
	rep := wtScanT(t, &wtFake{}, root)
	n := 0
	for _, w := range rep.Worktrees {
		if w.Path == wt {
			n++
			if w.Class != wtKeep {
				t.Errorf("候補にした: %+v", w)
			}
		}
	}
	if n != 1 || len(rep.Orphans) != 0 {
		t.Errorf("worktree の行 %d 件・残骸 %v (1 件・0 件のはず)", n, rep.Orphans)
	}
}

// repo と worktree をどちらも mv したとき、対になるかを `.git` のファイルを歩く順で変えない (根の外の repo は、別の worktree から辿る)。
func TestWorktreesPairingDoesNotDependOnWalkOrder(t *testing.T) {
	for _, moved := range []string{"a_wt", "z_wt"} {
		t.Run(moved, func(t *testing.T) {
			root, out := wtRoot(t), wtRoot(t)
			repo := newRepo(t, filepath.Join(out, "Rold"))
			old := filepath.Join(root, "old")
			gitT(t, repo, "worktree", "add", "-q", "--detach", old)
			if err := os.WriteFile(filepath.Join(old, "a.txt"), []byte("dirty\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			repoNew := filepath.Join(out, "Rnew")
			if err := os.Rename(repo, repoNew); err != nil {
				t.Fatal(err)
			}
			if err := os.Rename(old, filepath.Join(root, moved)); err != nil {
				t.Fatal(err)
			}
			gitT(t, repoNew, "worktree", "add", "-q", "--detach", filepath.Join(root, "m_new"))
			rep := wtScanT(t, &wtFake{}, root)
			if len(rep.Orphans) != 0 {
				t.Errorf("移した worktree を残骸にした: %v", rep.Orphans)
			}
			for _, p := range []string{old, filepath.Join(root, moved)} {
				if w, ok := wtByPath(rep, p); !ok || w.Class != wtKeep {
					t.Errorf("%s を残さない: ok=%v %+v", p, ok, w)
				}
			}
		})
	}
}

// 外側の worktree の無視された dir の中に生きた worktree があれば、外側を消させない (git worktree remove は中ごと消す)。
func TestWorktreesKeepsOuterOfNestedWorktree(t *testing.T) {
	root := wtRoot(t)
	repo := newRepo(t, filepath.Join(root, "R"))
	if err := os.WriteFile(filepath.Join(repo, ".gitignore"), []byte(".claude/worktrees/\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitT(t, repo, "add", ".gitignore")
	gitT(t, repo, "commit", "-q", "-m", "ignore")
	outer := filepath.Join(root, "A")
	inner := filepath.Join(outer, ".claude", "worktrees", "B")
	gitT(t, repo, "worktree", "add", "-q", "--detach", outer)
	gitT(t, repo, "worktree", "add", "-q", "--detach", inner)
	rep := wtScanT(t, &wtFake{}, root)
	if w, _ := wtByPath(rep, outer); w.Class != wtKeep || !strings.Contains(w.Reason, "中に別の worktree・repo か残骸") {
		t.Errorf("入れ子の外側を残さない: %+v", w)
	}
	if w, _ := wtByPath(rep, inner); w.Class != wtCandidate {
		t.Errorf("内側: %+v", w)
	}
}

// 外側の worktree の無視された dir にある repo は、根の走査の一覧に出ない形 (外の git dir・深さの上限の下・名前が *.git でない bare) でも、外側を消させない。
func TestWorktreesKeepsOuterOfReposTheWalkDoesNotList(t *testing.T) {
	cases := map[string]func(t *testing.T, ign, out string){
		"separate-git-dir": func(t *testing.T, ign, out string) {
			gitT(t, ign, "init", "-q", "--separate-git-dir="+filepath.Join(out, "sep.git"), "inner")
		},
		"deeper-than-walk": func(t *testing.T, ign, out string) {
			newRepo(t, filepath.Join(ign, "a", "b", "c", "d", "e", "f", "g", "inner"))
		},
		"bare-not-dot-git": func(t *testing.T, ign, out string) {
			src := newRepo(t, filepath.Join(out, "src"))
			gitT(t, ign, "clone", "-q", "--bare", src, "backup")
		},
	}
	for name, plant := range cases {
		t.Run(name, func(t *testing.T) {
			root, out := wtRoot(t), wtRoot(t)
			repo := newRepo(t, filepath.Join(root, "R"))
			if err := os.WriteFile(filepath.Join(repo, ".gitignore"), []byte("ign/\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			gitT(t, repo, "add", ".gitignore")
			gitT(t, repo, "commit", "-q", "-m", "ignore")
			w := filepath.Join(root, "W1")
			gitT(t, repo, "worktree", "add", "-q", "--detach", w)
			ign := filepath.Join(w, "ign")
			if err := os.MkdirAll(ign, 0o755); err != nil {
				t.Fatal(err)
			}
			plant(t, ign, out)
			rep := wtScanT(t, &wtFake{}, root)
			if e, ok := wtByPath(rep, w); !ok || e.Class != wtKeep || !strings.Contains(e.Reason, "中に別の worktree・repo か残骸") {
				t.Errorf("中の repo ごと消せる形に分けた: ok=%v %+v", ok, e)
			}
		})
	}
}

// 外側の worktree の中に、中の `.git` を探しても見えない「戻せないもの」がある形でも、外側を消させない。
func TestWorktreesKeepsOuterWhenInsideIsHiddenFromGitSearch(t *testing.T) {
	cases := map[string]func(t *testing.T, repo, root, w string) string{
		// path そのものが symlink: git worktree remove は先の中身を消してから失敗する
		"symlink-path": func(t *testing.T, repo, root, w string) string {
			real := filepath.Join(root, "real")
			if err := os.Rename(w, real); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(real, w); err != nil {
				t.Fatal(err)
			}
			return "symlink"
		},
		// 中の worktree の .git が消えている (同じ走査が別の行で「中のファイルを確かめる」と出す)
		"inner-without-dot-git": func(t *testing.T, repo, root, w string) string {
			inner := filepath.Join(w, "ign", "inner")
			gitT(t, repo, "worktree", "add", "-q", "--detach", inner)
			if err := os.Remove(filepath.Join(inner, ".git")); err != nil {
				t.Fatal(err)
			}
			return "中に別の worktree・repo か残骸"
		},
		// 大小を区別しない volume では git は .GIT も gitlink として読む
		"upper-case-gitlink": func(t *testing.T, repo, root, w string) string {
			inner := filepath.Join(w, "ign", "inner")
			gitT(t, filepath.Join(w, "ign"), "init", "-q", "--separate-git-dir="+filepath.Join(root, "sep.git"), "inner")
			if err := os.Rename(filepath.Join(inner, ".git"), filepath.Join(inner, ".GIT")); err != nil {
				t.Fatal(err)
			}
			return "中に別の worktree・repo か残骸"
		},
	}
	for name, plant := range cases {
		t.Run(name, func(t *testing.T) {
			root := wtRoot(t)
			repo := newRepo(t, filepath.Join(root, "R"))
			if err := os.WriteFile(filepath.Join(repo, ".gitignore"), []byte("ign/\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			gitT(t, repo, "add", ".gitignore")
			gitT(t, repo, "commit", "-q", "-m", "ignore")
			w := filepath.Join(root, "W1")
			gitT(t, repo, "worktree", "add", "-q", "--detach", w)
			if err := os.MkdirAll(filepath.Join(w, "ign"), 0o755); err != nil {
				t.Fatal(err)
			}
			want := plant(t, repo, root, w)
			rep := wtScanT(t, &wtFake{}, root)
			if e, ok := wtByPath(rep, w); !ok || e.Class != wtKeep || !strings.Contains(e.Reason, want) {
				t.Errorf("中ごと消せる形に分けた (%q を含む keep のはず): ok=%v %+v", want, ok, e)
			}
		})
	}
}

// 初期化していない submodule の空の dir に置いたファイルは status に出ず、git worktree remove は消すので、その worktree を残す。
func TestWorktreesKeepsFilesInUnpopulatedSubmoduleDir(t *testing.T) {
	root, out := wtRoot(t), wtRoot(t)
	sub := newRepo(t, filepath.Join(out, "sub"))
	repo := newRepo(t, filepath.Join(root, "R"))
	gitT(t, repo, "submodule", "add", "-q", sub, "s")
	gitT(t, repo, "commit", "-q", "-m", "sub")
	w := filepath.Join(root, "W1")
	gitT(t, repo, "worktree", "add", "-q", "--detach", w)
	rep := wtScanT(t, &wtFake{}, root)
	if e, _ := wtByPath(rep, w); e.Class != wtCandidate {
		t.Fatalf("空の submodule の dir だけなら候補のはず: %+v", e)
	}
	if err := os.WriteFile(filepath.Join(w, "s", "notes.txt"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	rep = wtScanT(t, &wtFake{}, root)
	if e, _ := wtByPath(rep, w); e.Class != wtKeep || len(e.SubmoduleDirs) != 1 || e.SubmoduleDirs[0] != "s" {
		t.Errorf("submodule の dir の中身ごと消せる形に分けた: %+v", e)
	}
}

// 親が読めない worktree は、dir が在るのに Lstat が失敗する。無いと読んで prunable にすると、登録 (index・reflog) を消させる。
func TestWorktreesUnreadableParentIsNotPrunable(t *testing.T) {
	root := wtRoot(t)
	repo := newRepo(t, filepath.Join(root, "R"))
	parent := filepath.Join(root, "locked")
	w := filepath.Join(parent, "w")
	gitT(t, repo, "worktree", "add", "-q", "--detach", w)
	if err := os.Chmod(parent, 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(parent, 0o755) })
	rep := wtScanT(t, &wtFake{}, filepath.Join(root, "R"))
	if e, ok := wtByPath(rep, w); !ok || e.Class != wtKeep {
		t.Errorf("在るかを確かめられない登録を消させる区分にした: ok=%v %+v", ok, e)
	}
}
