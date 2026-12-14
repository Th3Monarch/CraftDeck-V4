//go:build !windows

package downloader

import "os/exec"

func configureSilentCmd(_ *exec.Cmd) {}
