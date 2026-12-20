package rv3

import (
	"context"
	"os/exec"

	"subproc"
)

var statusArgs = []string{"status", "-z"}

var cached []string

func init() { cached = []string{"status"} }

func appendToZero(ctx context.Context, dir string, hardened bool) {
	var args []string
	args = append(args, "-C", dir, "status")
	if hardened {
		args = subproc.GitArgs(args...)
	}
	_ = exec.CommandContext(ctx, "git", args...) // want
}

func pkgVarAssignedInInit(ctx context.Context, fresh bool) {
	if fresh {
		cached = subproc.GitArgs("status")
	}
	_ = exec.CommandContext(ctx, "git", cached...) // want
}

var probe = func() []string {
	args := subproc.GitArgs("rev-parse")
	return args
}

func unrelatedPkgFuncLit(ctx context.Context, dir string) {
	var args []string
	args = append(args, "-C", dir, "status")
	_ = exec.CommandContext(ctx, "git", args...) // want
}

var execCommand = func(ctx context.Context, name string, args ...string) *exec.Cmd {
	return exec.CommandContext(ctx, name, args...)
}

var helper = func() { out := []string{"x"}; _ = out }

func guardedNextToPkgFuncLits(ctx context.Context, dir string) {
	args := subproc.GitArgs("-C", dir, "status")
	_ = exec.CommandContext(ctx, "git", args...)
	out := subproc.GitArgs("status")
	_ = exec.CommandContext(ctx, "git", out...)
}

var (
	runStatus = func(ctx context.Context) error {
		out := subproc.GitArgs("status")
		return exec.CommandContext(ctx, "git", out...).Run()
	}
	collect = func(names []string) []string {
		out := []string{}
		for _, n := range names {
			out = append(out, n)
		}
		return out
	}
)
