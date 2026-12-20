//go:build !windows

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Manuel Guia (Th3Monarch) <craftdeckv4@gmail.com>

package store

import (
	"os"
	"strings"
)

// DetectDefaultLanguage inspects LC_ALL / LANG on Linux/macOS to choose the initial UI language.
func DetectDefaultLanguage() string {
	for _, key := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
		v := strings.ToLower(strings.TrimSpace(os.Getenv(key)))
		if v == "" {
			continue
		}
		switch {
		case strings.HasPrefix(v, "pt"):
			return "pt"
		case strings.HasPrefix(v, "fr"):
			return "fr"
		case strings.HasPrefix(v, "de"):
			return "de"
		case strings.HasPrefix(v, "en"):
			return "en"
		case strings.HasPrefix(v, "es"):
			return "es"
		}
	}
	return "es"
}
