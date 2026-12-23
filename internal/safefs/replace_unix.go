// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Manuel Guia (Th3Monarch) <craftdeckv4@gmail.com>

//go:build !windows

package safefs

import (
	"os"
	"path/filepath"
)

// ReplaceFile atomically replaces destPath with tmpPath via POSIX rename
// and performs a best-effort fsync on the parent directory.
func ReplaceFile(tmpPath, destPath string) error {
	if err := os.Rename(tmpPath, destPath); err != nil {
		return err
	}
	if dir, err := os.Open(filepath.Dir(destPath)); err == nil {
		_ = dir.Sync()
		_ = dir.Close()
	}
	return nil
}

// RestrictPrivatePath sets owner-only permissions (0700 for directories, 0600 for files).
func RestrictPrivatePath(path string, isDir bool) error {
	if isDir {
		return os.Chmod(path, 0o700)
	}
	return os.Chmod(path, 0o600)
}
