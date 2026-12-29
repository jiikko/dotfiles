package main

import (
	"testing"

	"subproc/boundarycheck"
)

// 外部コマンドは全部 subproc.CommandContext で起こす。os/exec は *exec.Cmd の型・ExitError・LookPath に要るので NoOsExec にはしない。
// 判定と検出しない形は subproc/boundarycheck。
func TestExecBoundary(t *testing.T) {
	boundarycheck.Run(t, boundarycheck.Spec{Root: ".", Allow: map[string]string{}})
}
