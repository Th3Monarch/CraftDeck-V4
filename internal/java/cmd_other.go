//go:build !windows

package java

import "os/exec"

func configureSilentCmd(_ *exec.Cmd) {}
