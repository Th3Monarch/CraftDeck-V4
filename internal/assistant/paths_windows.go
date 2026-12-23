// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Manuel Guia (Th3Monarch) <craftdeckv4@gmail.com>

//go:build windows

package assistant

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"golang.org/x/sys/windows/registry"
)

var winEnvVarRe = regexp.MustCompile(`%([^%]+)%`)

func expandWindowsEnvVars(s string) string {
	return winEnvVarRe.ReplaceAllStringFunc(s, func(match string) string {
		name := match[1 : len(match)-1]
		if v := os.Getenv(name); v != "" {
			return v
		}
		// Try common case-insensitive matches for OneDrive / USERPROFILE.
		for _, env := range os.Environ() {
			k, val, ok := strings.Cut(env, "=")
			if ok && strings.EqualFold(k, name) && val != "" {
				return val
			}
		}
		return match
	})
}

// UserKnownFolder resolves the real user Desktop, Downloads, or Documents folder on Windows
// (respecting OneDrive redirection and localized folder names via User Shell Folders).
func UserKnownFolder(kind string) string {
	kind = strings.ToLower(strings.TrimSpace(kind))
	var regName string
	var fallbacks []string
	switch kind {
	case "desktop":
		regName = "Desktop"
		fallbacks = []string{
			filepath.Join("OneDrive", "Escritorio"),
			filepath.Join("OneDrive", "Desktop"),
			"Escritorio",
			"Desktop",
		}
	case "downloads":
		regName = "{374DE290-123F-4565-9164-39C4925E467B}"
		fallbacks = []string{"Downloads", "Descargas"}
	case "documents":
		regName = "Personal"
		fallbacks = []string{
			filepath.Join("OneDrive", "Documentos"),
			filepath.Join("OneDrive", "Documents"),
			"Documentos",
			"Documents",
		}
	default:
		return ""
	}

	if k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Explorer\User Shell Folders`, registry.QUERY_VALUE); err == nil {
		raw, _, err := k.GetStringValue(regName)
		_ = k.Close()
		if err == nil && strings.TrimSpace(raw) != "" {
			expanded := expandWindowsEnvVars(strings.TrimSpace(raw))
			if !strings.Contains(expanded, "%") && filepath.IsAbs(expanded) {
				return filepath.Clean(expanded)
			}
		}
	}

	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	for _, rel := range fallbacks {
		cand := filepath.Join(home, rel)
		if info, statErr := os.Stat(cand); statErr == nil && info.IsDir() {
			return cand
		}
	}
	return filepath.Join(home, fallbacks[len(fallbacks)-1])
}
