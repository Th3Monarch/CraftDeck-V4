//go:build !windows

package runner

import "os/exec"

func configureServerCmd(_ *exec.Cmd) {}
