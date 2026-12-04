package main

import (
	"testing"

	"subproc/boundarycheck"
)

// 検査の本体と脅威モデルは subproc/boundarycheck。serial-run は ps・git・利用者のコマンドを subproc の起動口だけで起こし、
// Cmd を自分で作るファイルは無い。os/exec は LookPath・ErrDot・ExitError のために import するので NoOsExec にはしない。
func TestExecBoundary(t *testing.T) {
	boundarycheck.Run(t, boundarycheck.Spec{Root: ".", Allow: map[string]string{}})
}
