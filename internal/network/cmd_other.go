//go:build !windows

package network

import "os/exec"

func configureSilentCmd(_ *exec.Cmd) {}
