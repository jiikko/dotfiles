package rv3

import (
	"context"
	"os/exec"

	"subproc"
)

func shadowPkgVarInOtherFile(ctx context.Context, verbose bool) {
	if verbose {
		statusArgs := subproc.GitArgs(statusArgs...)
		_ = statusArgs
	}
	_ = exec.CommandContext(ctx, "git", statusArgs...) // want
}
