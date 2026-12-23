//go:build !windows

package connect

import "os/exec"

func configureSilentCmd(_ *exec.Cmd) {}
