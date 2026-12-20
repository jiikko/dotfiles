package a

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"

	"subproc"
)

func runOK(ctx context.Context, name string, args ...string) (string, error) { return "", nil }

func run(name string, args ...string) error { return nil }

func boolItem(group, label, key, desc string, f func() *bool) {}

func launchers(ctx context.Context, args []string) {
	_ = exec.Command("git", subproc.GitArgs(args...)...)
	_ = exec.CommandContext(ctx, "git", subproc.GitArgs("status")...)
	_ = subproc.CommandContext(ctx, "/usr/bin/git", subproc.GitArgs("log")...)
	_ = exec.Command("git", "status")                      // want
	_ = exec.CommandContext(ctx, "git", args...)           // want
	_ = subproc.CommandContext(ctx, "/usr/bin/git", "log") // want
	_ = exec.Command("git")                                // want
	_ = exec.Command(`git`, "status")                      // want
	_ = exec.Command("which", "git")
	_ = subproc.Output(ctx, "git", "rev-parse") // want
	_ = subproc.GitCommand(ctx, "status")
	_ = exec.Command("git", append(subproc.GitArgs("log"), "-p")...)
	_ = exec.Command("git", append([]string{"-c", "x=y"}, args...)...) // want
}

func multiline(ctx context.Context) {
	_ = exec.CommandContext(ctx, // want
		"git",
		"status",
	)
}

func helpers(ctx context.Context, dir string, args []string) {
	_, _ = runOK(ctx, "git", subproc.GitArgs(args...)...)
	_, _ = runOK(ctx, "git", args...)        // want
	_, _ = runOK(ctx, "git", "status", "-z") // want
	_ = run("git", "-C", dir, "status")      // want
	if a, err := subproc.GitRepoArgs(ctx, dir, "status"); err == nil {
		_, _ = runOK(ctx, "git", a...)
	}
	b := subproc.GitArgs("log")
	b = append(b, "-p")
	_, _ = runOK(ctx, "git", b...)
	c := subproc.GitArgs("log")
	c = []string{"log"}
	_, _ = runOK(ctx, "git", c...) // want
	var d []string
	_, _ = runOK(ctx, "git", d...) // want
	f := func() {
		e := subproc.GitArgs("log")
		_, _ = runOK(ctx, "git", e...)
	}
	f()
	_ = run("git")
	args = append(args, "-p")
	_, _ = runOK(ctx, "git", args...) // want
}

func notLaunches(home string, err error) {
	_ = filepath.Join(home, ".config", "git", "ignore")
	_ = fmt.Errorf("%s: %w", "git", err)
	_ = errors.New("git")
	_, _ = exec.LookPath("git")
	boolItem("BEHAVIOR", "Git status", "git", "git の印", func() *bool { return nil })
}
