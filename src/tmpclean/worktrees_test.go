package tmpclean

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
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
	d := deps{run: f.run, now: func() time.Time { return time.Now().Add(30 * 24 * time.Hour) }}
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
	// 中身を変えて clean filter が要る形にする
	if err := os.WriteFile(filepath.Join(wt, "a.txt"), []byte("changed\n"), 0o644); err != nil {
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
	rep := wtScanT(t, &wtFake{}, root)
	w, ok := wtByPath(rep, wt)
	if !ok || w.Class != wtKeep || !w.HasSubmodules {
		t.Fatalf("submodule を持つ worktree を残さない: ok=%v %+v", ok, w)
	}
}
