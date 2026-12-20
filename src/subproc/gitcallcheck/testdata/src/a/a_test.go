package a

import "os/exec"

func y() { _ = exec.Command("git", "status") }
