package review

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"proctree/localetest"
	"safefs/sandbox"
	"strings"
	"syscall"
	"testing"

	"github.com/jiikko/dotfiles/src/testwait"
)

func (f *fixture) clean(dir string) int {
	f.t.Helper()
	f.out.Reset()
	f.err.Reset()
	return Clean(testwait.ChildContext(f.t), f.env, []string{dir})
}

// finishedRun は、実験の worktree が残っている、終わった run の置き場と、その run.json の中身。
func (f *fixture) finishedRun() (string, *work) {
	f.t.Helper()
	f.standard()
	f.review(RCOK, nil)
	w, err := openWork(f.runDir())
	must(f.t, err)
	w.release()
	return w.dir, w
}

func TestProcessesUnderJapaneseDirAreFound(t *testing.T) {
	localetest.Each(t, func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "一時")
		localetest.Start(t, localetest.Program(t, filepath.Join(dir, "周")))
		got, err := processesUsing(t.Context(), []string{dir})
		must(t, err)
		if len(got) != 1 || !strings.Contains(got[0], dir+"/周") {
			t.Errorf("%s のプロセス = %q", dir, got)
		}
	})
}

func TestProcessesWorkingInJapaneseDirAreFound(t *testing.T) {
	localetest.Each(t, func(t *testing.T) {
		tmp, err := filepath.EvalSymlinks(t.TempDir())
		must(t, err)
		dir := filepath.Join(tmp, "一時")
		must(t, os.MkdirAll(filepath.Join(dir, "周"), 0o755))
		must(t, os.Mkdir(dir+"2", 0o755))
		for i, cwd := range []string{filepath.Join(dir, "周"), dir + "2"} {
			cmd := localetest.Program(t, filepath.Join(t.TempDir(), fmt.Sprintf("server%d", i)))
			cmd.Dir = cwd
			localetest.Start(t, cmd)
		}
		got, err := processesUsing(t.Context(), []string{dir})
		must(t, err)
		if len(got) != 1 || !strings.Contains(got[0], "/server0") {
			t.Errorf("%s で動いているプロセス = %q", dir, got)
		}
	})
}

// opens は path を開いたままのプロセスを、テストの終わりまで残す。
func (f *fixture) opens(path string) {
	f.t.Helper()
	f.stays(exec.CommandContext(testwait.ChildContext(f.t), "tail", "-f", path))
}

// holds は、path をコマンド行に持たず、開いているだけのプロセスを、テストの終わりまで残す。
func (f *fixture) holds(path string) {
	f.t.Helper()
	file, err := os.Open(path)
	must(f.t, err)
	defer func() { _ = file.Close() }()
	cmd := exec.CommandContext(testwait.ChildContext(f.t), "cat")
	cmd.ExtraFiles = []*os.File{file}
	_, err = cmd.StdinPipe()
	must(f.t, err)
	f.stays(cmd)
}

func (f *fixture) stays(cmd *exec.Cmd) {
	f.t.Helper()
	must(f.t, cmd.Start())
	f.t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
}

func (f *fixture) kept(w *work) {
	f.t.Helper()
	for _, d := range append([]string{w.dir}, w.Tmp...) {
		if !fileExists(d) {
			f.t.Errorf("断ったのに %s が消えている", d)
		}
	}
	if n := strings.Count(f.git("worktree", "list"), "/lab/"); n != 3 {
		f.t.Errorf("断ったのに、実験の worktree が %d 個になっている", n)
	}
}

func TestCleanRemovesOnlyWhatTheRunMade(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	dir, w := f.finishedRun()
	other := filepath.Join(f.env.LabTmp, "codex-review.other")
	must(t, os.Mkdir(other, 0o755))
	// 実験の周が書いたものが残っていても外せる
	must(t, os.WriteFile(filepath.Join(f.cwd("e1a"), "made.go"), []byte("package x\n"), 0o644))

	if rc := f.clean(dir); rc != RCOK {
		t.Fatalf("rc = %d\n%s", rc, f.err.String())
	}
	for _, d := range append([]string{dir}, w.Tmp...) {
		if fileExists(d) {
			t.Errorf("%s が残っている", d)
		}
	}
	if !fileExists(other) {
		t.Error("この run が作っていない dir を消した")
	}
	if got := f.git("worktree", "list"); strings.Contains(got, "\n") {
		t.Errorf("worktree が残っている:\n%s", got)
	}
	if st := f.git("status", "--porcelain"); st != " M a.go\n M b.go" {
		t.Errorf("対象の checkout が変わった: %q", st)
	}
}

func TestHooksOfTheRepoDoNotRun(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	hooks := filepath.Join(f.repo, ".git/hooks")
	must(t, os.MkdirAll(hooks, 0o755))
	for _, name := range []string{"post-checkout", "pre-commit", "post-index-change"} {
		f.tool(filepath.Join(hooks, name), "echo "+name+" >> '"+f.fake+"/hooked'; exit 1")
	}
	dir, _ := f.finishedRun()
	if rc := f.clean(dir); rc != RCOK {
		t.Errorf("rc = %d\n%s", rc, f.err.String())
	}
	if got := f.called("", "hooked"); got != "" {
		t.Errorf("走った hook: %s", got)
	}
}

// 一時領域が利用者の repo の中にあると、.git を消された実験の worktree で打つ git が、その repo に届く。
func TestExperimentThatLostItsGitDoesNotReachTheRepoAround(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.env.LabTmp = filepath.Join(f.repo, "ignored")
	must(t, os.Mkdir(f.env.LabTmp, 0o755))
	head := f.git("rev-parse", "HEAD")
	f.script("e1a", "run.sh", "rm .git")
	dir, _ := f.finishedRun()
	f.contains("標準エラー", f.err.String(), "e1a: 実験の証拠を写せない")
	if rc := f.clean(dir); rc != RCError {
		t.Errorf("rc = %d", rc)
	}
	if st := f.git("status", "--porcelain"); st != " M a.go\n M b.go" || f.git("rev-parse", "HEAD") != head {
		t.Errorf("外側の repo が変わった: %q", st)
	}
}

func TestCleanToleratesWhatIsAlreadyGone(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	dir, w := f.finishedRun()
	must(t, os.RemoveAll(w.Hold))
	if rc := f.clean(dir); rc != RCOK || fileExists(dir) {
		t.Errorf("rc = %d\n%s", rc, f.err.String())
	}
}

func TestCleanRefuses(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		prepare func(f *fixture, w *work)
		want    string
	}{
		"同じ名前の dir が別の run のもの": {func(f *fixture, w *work) {
			must(f.t, os.WriteFile(filepath.Join(w.Tmp[1], markFile), []byte("OTHER\n"), 0o600))
		}, "印が合わない"},
		"印の無い dir": {func(f *fixture, w *work) {
			must(f.t, os.Remove(filepath.Join(w.Tmp[1], markFile)))
		}, "印が合わない"},
		"別の場所を指す symlink に替わっている": {func(f *fixture, w *work) {
			moved := filepath.Join(filepath.Dir(f.repo), "moved")
			must(f.t, os.Rename(w.Hold, moved))
			must(f.t, os.Symlink(moved, w.Hold))
		}, "印が合わない"},
		"使っているプロセスがある":           {func(f *fixture, w *work) { f.opens(filepath.Join(w.Tmp[1], markFile)) }, "使っているプロセスがある"},
		"中のファイルを開いているだけのプロセスがある": {func(f *fixture, w *work) { f.holds(filepath.Join(w.Tmp[1], markFile)) }, "使っているプロセスがある"},
		"run が動いている": {func(f *fixture, w *work) {
			busy, err := openWork(w.dir)
			must(f.t, err)
			f.t.Cleanup(busy.release)
		}, "動いている"},
		"消す検査点が断る": {func(f *fixture, _ *work) {
			f.env.Guard = func(_, _ string) error { return errors.New("検査点が断った") }
		}, "検査点が断った"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t)
			dir, w := f.finishedRun()
			tt.prepare(f, w)
			if rc := f.clean(dir); rc != RCError {
				t.Errorf("rc = %d", rc)
			}
			f.contains("標準エラー", f.err.String(), tt.want)
			if name != "消す検査点が断る" { // worktree は git が外すので、検査点より前に消えている
				f.kept(w)
			} else if !fileExists(w.Hold) || !fileExists(dir) {
				t.Error("検査点が断ったのに消えている")
			}
		})
	}
}

// 使われていないかを確かめてから消すまでの間に、一時領域の dir が別のものに替わることがある。
func TestCleanLooksAgainJustBeforeRemoving(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	dir, w := f.finishedRun()
	guard, mark := f.env.Guard, filepath.Join(w.Tmp[len(w.Tmp)-1], markFile)
	f.env.Guard = func(op, path string) error { // 1 つ目の dir を消す直前に、最後の dir が別の run のものになる
		must(t, os.WriteFile(mark, []byte("OTHER\n"), 0o600))
		return guard(op, path)
	}
	if rc := f.clean(dir); rc != RCError {
		t.Errorf("rc = %d", rc)
	}
	if !fileExists(mark) || !fileExists(dir) {
		t.Errorf("途中で別のものになった dir か、run の置き場を消した\n%s", f.err.String())
	}
}

func TestCleanDoesNotFollowADirThatWasSwapped(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	dir, w := f.finishedRun()
	theirs := filepath.Join(filepath.Dir(f.repo), "theirs")
	must(t, os.Mkdir(theirs, 0o755))
	must(t, os.WriteFile(filepath.Join(theirs, "data"), nil, 0o644))
	must(t, os.WriteFile(filepath.Join(theirs, markFile), []byte("OTHER\n"), 0o600))
	guard := f.env.Guard
	f.env.Guard = func(op, path string) error { // 消す直前に、同じ名前が別の run の dir を指すようになる
		if path == w.Hold {
			must(t, os.Rename(path, path+".moved"))
			must(t, os.Symlink(theirs, path))
		}
		return guard(op, path)
	}
	if rc := f.clean(dir); rc != RCError {
		t.Errorf("rc = %d", rc)
	}
	if !fileExists(filepath.Join(theirs, "data")) {
		t.Error("別の dir の中身を消した")
	}
}

func TestCleanCanBeRunAgainWhenTheParentRefused(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	dir, w := f.finishedRun()
	parent := filepath.Dir(w.Hold)
	must(t, os.Chmod(parent, 0o500))
	t.Cleanup(func() { _ = os.Chmod(parent, 0o700) })
	if rc := f.clean(dir); rc != RCError {
		t.Errorf("rc = %d", rc)
	}
	must(t, os.Chmod(parent, 0o700))
	if rc := f.clean(dir); rc != RCOK || fileExists(w.Hold) || fileExists(dir) {
		t.Errorf("rc = %d\n%s", rc, f.err.String())
	}
}

func TestCleanDoesNotEraseAMountedVolume(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	dir, w := f.finishedRun()
	point := filepath.Join(f.cwd("e1a"), "volume")
	sandbox.MountImage(t, point)
	if rc := f.clean(dir); rc != RCError {
		t.Errorf("rc = %d", rc)
	}
	if !fileExists(filepath.Join(point, sandbox.MountedFile)) {
		t.Error("マウントされたボリュームの中身が消えた")
	}
	f.kept(w)
}

func TestUnreadableWorkingDirsAreAnError(t *testing.T) {
	t.Parallel()
	const others = "p7\nfcwd\nn/tmp/a/x\n"
	got, err := insideOf(others+"p42\nfcwd\nn/\n", "42", []string{"/tmp/a"})
	if err != nil || len(got) != 1 || !got["7"] {
		t.Errorf("%v, %v", got, err)
	}
	for _, out := range []string{"", others, others + "p42\n"} {
		if got, err := insideOf(out, "42", []string{"/tmp/a"}); err == nil {
			t.Errorf("%q: 読めていないのに %v を返す", out, got)
		}
	}
}

func TestCleanRemovesReadOnlyDirs(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	dir, w := f.finishedRun()
	for _, parent := range []string{f.cwd("e1a"), filepath.Join(filepath.Dir(f.cwd("e1a")), "t")} {
		mod := filepath.Join(parent, "go-mod", "x@v1")
		must(t, os.MkdirAll(mod, 0o755))
		must(t, os.WriteFile(filepath.Join(mod, "go.mod"), nil, 0o444))
		for _, d := range []string{mod, filepath.Dir(mod)} {
			must(t, os.Chmod(d, 0o555))
			t.Cleanup(func() { _ = os.Chmod(d, 0o755) })
		}
	}
	if rc := f.clean(dir); rc != RCOK {
		t.Errorf("rc = %d\n%s", rc, f.err.String())
	}
	for _, d := range append([]string{dir}, w.Tmp...) {
		if fileExists(d) {
			t.Errorf("%s が残っている", d)
		}
	}
}

func TestCleanCanBeRunAgainAfterItStopped(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	dir, _ := f.finishedRun()
	locked := filepath.Join(filepath.Dir(f.cwd("e1a")), "t", "locked")
	must(t, os.WriteFile(locked, nil, 0o600))
	const immutable = 0x2 // UF_IMMUTABLE
	must(t, syscall.Chflags(locked, immutable))
	t.Cleanup(func() { _ = syscall.Chflags(locked, 0) })
	if rc := f.clean(dir); rc != RCError {
		t.Errorf("消せないものがあるのに rc = %d", rc)
	}
	must(t, syscall.Chflags(locked, 0))
	if rc := f.clean(dir); rc != RCOK || fileExists(dir) || fileExists(locked) {
		t.Errorf("打ち直しても片付かない: rc = %d\n%s", rc, f.err.String())
	}
}

func TestCleanRefusesWhatIsNotARun(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	for name, state := range map[string]string{
		"run.json が無い":    "",
		"ほかの道具の run.json": `{"id": "20261229", "status": "done"}`,
	} {
		if state != "" {
			f.write(stateFile, state)
		}
		if rc := f.clean(f.repo); rc != RCError || !fileExists(filepath.Join(f.repo, "a.go")) {
			t.Errorf("%s: rc = %d", name, rc)
		}
		if fileExists(filepath.Join(f.repo, lockFile)) {
			t.Errorf("%s: run でない dir に lock を作った", name)
		}
		must(t, os.RemoveAll(filepath.Join(f.repo, stateFile)))
	}
	for _, args := range [][]string{nil, {"a", "b"}, {"--force"}} {
		if rc := Clean(t.Context(), f.env, args); rc != RCUsage {
			t.Errorf("%v: rc = %d", args, rc)
		}
	}
}
