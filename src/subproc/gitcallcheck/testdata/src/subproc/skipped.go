package subproc

import "os/exec"

func x() { _ = exec.Command("git", "status") }
