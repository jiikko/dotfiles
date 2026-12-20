package rv

import (
	"context"
	"flag"
	"log/slog"
	"os/exec"
	osexec "os/exec"

	"subproc"
)

func runOK(ctx context.Context, name string, args ...string) (string, error) { return "", nil }

type runner interface {
	Run(ctx context.Context, dir, name string, args []string) ([]byte, error)
}

func condParam(ctx context.Context, hardened bool, args ...string) {
	if hardened {
		args = subproc.GitArgs(args...)
	}
	_ = exec.CommandContext(ctx, "git", args...) // want
}

func shadowParam(ctx context.Context, args []string) {
	for range 1 {
		args := subproc.GitArgs(args...)
		_ = args
	}
	_ = exec.CommandContext(ctx, "git", args...) // want
}

func outerPlainInFuncLit(ctx context.Context, verbose bool) {
	args := []string{"status"}
	go func() {
		if verbose {
			args = subproc.GitArgs(args...)
		}
		_ = exec.CommandContext(ctx, "git", args...) // want
	}()
}

func namedResult(ctx context.Context, pre bool) (args []string) {
	if pre {
		args = subproc.GitArgs("status")
	}
	_ = exec.CommandContext(ctx, "git", args...) // want
	return
}

func aliasedExec() {
	_ = osexec.Command("git") // want
}

type repo struct{ dir string }

func (r repo) GitArgs(a ...string) []string { return append([]string{"-C", r.dir}, a...) }

func otherGitArgs(ctx context.Context, r repo) {
	_ = exec.CommandContext(ctx, "git", r.GitArgs("status")...) // want
}

type argv []string

func conversion(ctx context.Context, args []string) {
	_ = exec.CommandContext(ctx, "git", argv(args)...) // want
}

func sliceLiteralToRunner(ctx context.Context, r runner, dir string) {
	_, _ = r.Run(ctx, dir, "git", []string{"status", "-z"}) // want
}

var statusArgs = []string{"status", "-z"}

func shadowPkgVar(ctx context.Context, verbose bool) {
	if verbose {
		statusArgs := subproc.GitArgs(statusArgs...)
		_ = statusArgs
	}
	_ = exec.CommandContext(ctx, "git", statusArgs...) // want
}

func insideGitArgs(ctx context.Context) {
	_ = subproc.GitCommand(ctx, "-C", top(exec.Command("git", "rev-parse")), "status") // want
}

func top(c *exec.Cmd) string { return "" }

// 通しているのに赤になる形 (パッケージの doc の書き換え方で通す)
func prependToGuarded(ctx context.Context, dir string) {
	a := subproc.GitArgs("status")
	a = append([]string{"-C", dir}, a...)
	_ = exec.CommandContext(ctx, "git", a...) // want
}

func gitArgs(a ...string) []string { return subproc.GitArgs(a...) }

func ownWrapper(ctx context.Context) {
	_ = exec.CommandContext(ctx, "git", gitArgs("status")...) // want
}

// 以下は git を起こさないか、GitArgs を通している (違反にならない)
func notLaunches(ctx context.Context, logger *slog.Logger, r runner, dir string, err error) {
	_, _ = runOK(ctx, "brew", "info", "git", "--json=v2")
	_ = exec.CommandContext(ctx, "git", subproc.GitArgs("log", "--", "git", "docs")...)
	logger.Warn("起動に失敗", "cmd", "git", "err", err)
	_ = flag.String("git", "git", "git のパス")
	_ = flag.Bool("git", false, "git を使う")
	var cmdline []string
	cmdline = append(cmdline, "git", "-C", dir, "status")
	_ = cmdline
	_, _ = r.Run(ctx, dir, "git", subproc.GitArgs("status"))
	_, _ = runOK(ctx, "which", "git")
	_, _ = runOK(ctx, "command", "-v", "git")
	a := subproc.GitArgs("status")
	go func() {
		_ = exec.CommandContext(ctx, "git", a...)
	}()
	setKV(nil, "vcs", "git", "hg")
	_ = errorf("%s %s: %s", "git", "status", dir)
}

func declaredThenBranches(ctx context.Context, dir string, repo bool) error {
	var a []string
	var err error
	if repo {
		a, err = subproc.GitRepoArgs(ctx, dir, "status")
	} else {
		a = subproc.GitArgs("status")
	}
	_ = err
	return exec.CommandContext(ctx, "git", a...).Run()
}

var gitStatus = func(ctx context.Context, dir string) ([]byte, error) {
	args := subproc.GitArgs("-C", dir, "status")
	return exec.CommandContext(ctx, "git", args...).Output()
}

func other(args ...string) {}

func setKV(m map[string]string, k string, vs ...string) {}

func errorf(format string, a ...any) error { return nil }
