// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Manuel Guia (Th3Monarch) <craftdeckv4@gmail.com>

//go:build !windows

package connect

import (
	"os"
	"path/filepath"
)

// RestrictPrivatePath enforces owner-only POSIX permissions (0700 for dirs, 0600 for files).
func RestrictPrivatePath(path string, isDir bool) error {
	mode := os.FileMode(0o600)
	if isDir {
		mode = 0o700
	}
	return os.Chmod(path, mode)
}

// WriteHostToken ensures host-pc/session.token exists with owner-only 0600 permissions on Unix.
func WriteHostToken(hostDir string, token []byte) error {
	tokPath := filepath.Join(hostDir, "session.token")
	if err := os.WriteFile(tokPath, token, 0o600); err != nil {
		return err
	}
	return RestrictPrivatePath(tokPath, false)
}

// ReadHostToken reads host-pc/session.token on Unix systems.
func ReadHostToken(hostDir string) (string, error) {
	raw, err := os.ReadFile(filepath.Join(hostDir, "session.token"))
	if err != nil {
		return "", err
	}
	return string(raw), nil
}
