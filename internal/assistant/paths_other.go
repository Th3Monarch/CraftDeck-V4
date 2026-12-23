// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Manuel Guia (Th3Monarch) <craftdeckv4@gmail.com>

//go:build !windows

package assistant

import (
	"os"
	"path/filepath"
	"strings"
)

// UserKnownFolder resolves the user's Desktop, Downloads, or Documents folder on non-Windows platforms.
func UserKnownFolder(kind string) string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "desktop":
		return filepath.Join(home, "Desktop")
	case "downloads":
		return filepath.Join(home, "Downloads")
	case "documents":
		return filepath.Join(home, "Documents")
	default:
		return ""
	}
}
