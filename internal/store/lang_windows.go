//go:build windows

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Manuel Guia (Th3Monarch) <craftdeckv4@gmail.com>

package store

import (
	"strconv"
	"strings"

	"golang.org/x/sys/windows/registry"
)

func mapInstallerLCID(raw string) string {
	val := strings.TrimSpace(raw)
	if val == "" {
		return ""
	}
	n, err := strconv.Atoi(val)
	if err != nil {
		return ""
	}
	switch n {
	case 1034, 3082, 2058, 11274, 13322, 9226, 5130, 7178, 12298, 17418, 4106, 18442, 19466, 6154, 15370, 10250, 20490, 16394, 14346, 8202:
		return "es"
	case 1033, 2057, 3081, 4105, 5129, 6153, 7177, 16393:
		return "en"
	case 1046, 2070:
		return "pt"
	case 1036, 2060, 3084, 4108, 5132:
		return "fr"
	case 1031, 2055, 3079, 4103, 5127:
		return "de"
	default:
		return ""
	}
}

// DetectDefaultLanguage reads the NSIS InstallerLanguage registry key on Windows
// so CraftDeck starts in the same language chosen during Setup.
func DetectDefaultLanguage() string {
	k, err := registry.OpenKey(registry.CURRENT_USER, `Software\CraftDeck`, registry.QUERY_VALUE)
	if err == nil {
		defer k.Close()
		if s, _, err := k.GetStringValue("InstallerLanguage"); err == nil {
			if lang := mapInstallerLCID(s); lang != "" {
				return lang
			}
		}
		if d, _, err := k.GetIntegerValue("InstallerLanguage"); err == nil {
			if lang := mapInstallerLCID(strconv.FormatUint(d, 10)); lang != "" {
				return lang
			}
		}
	}
	return "es"
}
