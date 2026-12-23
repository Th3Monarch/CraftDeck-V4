// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Manuel Guia (Th3Monarch) <craftdeckv4@gmail.com>

//go:build windows

package craftdeckpkg

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"golang.org/x/sys/windows/registry"
)

const (
	extKeyPath         = `Software\Classes\.craftdeck`
	progID             = "CraftDeck.ServerPackage"
	progIDKeyPath      = `Software\Classes\CraftDeck.ServerPackage`
	progIDIconKeyPath  = `Software\Classes\CraftDeck.ServerPackage\DefaultIcon`
	progIDCmdKeyPath   = `Software\Classes\CraftDeck.ServerPackage\shell\open\command`
	contentType        = "application/x-craftdeck-server"
	shcneAssocChanged  = 0x08000000
	shcnfIDList        = 0x0000
)

var (
	shell32DLL         = syscall.NewLazyDLL("shell32.dll")
	procSHChangeNotify = shell32DLL.NewProc("SHChangeNotify")
)

func setRegStringIfChanged(k registry.Key, name, want string) (bool, error) {
	cur, _, err := k.GetStringValue(name)
	if err == nil && cur == want {
		return false, nil
	}
	if err := k.SetStringValue(name, want); err != nil {
		return false, err
	}
	return true, nil
}

// RegisterFileAssociation registers .craftdeck under HKCU\Software\Classes (per-user, zero UAC)
// so Windows shows the CraftDeck icon and launches CraftDeck on double-click.
// Returns true if any registry entry was created or updated.
func RegisterFileAssociation(exePath string) (bool, error) {
	if strings.TrimSpace(exePath) == "" {
		resolved, err := os.Executable()
		if err != nil {
			return false, err
		}
		exePath = resolved
	}
	absExe, err := filepath.Abs(exePath)
	if err != nil {
		return false, err
	}
	lowExe := strings.ToLower(absExe)
	if strings.HasSuffix(lowExe, ".test.exe") {
		return false, nil
	}
	if tmpDir, terr := filepath.Abs(os.TempDir()); terr == nil {
		lowTmp := strings.ToLower(strings.TrimRight(tmpDir, `\`)) + `\`
		if strings.HasPrefix(lowExe, lowTmp) {
			return false, nil
		}
	}

	changed := false

	extKey, _, err := registry.CreateKey(registry.CURRENT_USER, extKeyPath, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return false, err
	}
	defer extKey.Close()
	if c, err := setRegStringIfChanged(extKey, "", progID); err != nil {
		return false, err
	} else if c {
		changed = true
	}
	if c, err := setRegStringIfChanged(extKey, "Content Type", contentType); err != nil {
		return false, err
	} else if c {
		changed = true
	}

	progKey, _, err := registry.CreateKey(registry.CURRENT_USER, progIDKeyPath, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return false, err
	}
	defer progKey.Close()
	if c, err := setRegStringIfChanged(progKey, "", "CraftDeck Server Package"); err != nil {
		return false, err
	} else if c {
		changed = true
	}

	iconKey, _, err := registry.CreateKey(registry.CURRENT_USER, progIDIconKeyPath, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return false, err
	}
	defer iconKey.Close()
	if c, err := setRegStringIfChanged(iconKey, "", fmt.Sprintf("%s,0", absExe)); err != nil {
		return false, err
	} else if c {
		changed = true
	}

	cmdKey, _, err := registry.CreateKey(registry.CURRENT_USER, progIDCmdKeyPath, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return false, err
	}
	defer cmdKey.Close()
	if c, err := setRegStringIfChanged(cmdKey, "", fmt.Sprintf("\"%s\" \"%%1\"", absExe)); err != nil {
		return false, err
	} else if c {
		changed = true
	}

	if changed {
		_, _, _ = procSHChangeNotify.Call(uintptr(shcneAssocChanged), uintptr(shcnfIDList), 0, 0)
	}
	return changed, nil
}
