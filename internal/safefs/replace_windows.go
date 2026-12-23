// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Manuel Guia (Th3Monarch) <craftdeckv4@gmail.com>

//go:build windows

package safefs

import (
	"fmt"
	"path/filepath"

	"golang.org/x/sys/windows"
)

// ReplaceFile atomically replaces destPath with tmpPath on Windows without deleting
// destPath beforehand. If the move fails, destPath remains untouched.
func ReplaceFile(tmpPath, destPath string) error {
	from, err := windows.UTF16PtrFromString(tmpPath)
	if err != nil {
		return err
	}
	to, err := windows.UTF16PtrFromString(destPath)
	if err != nil {
		return err
	}
	return windows.MoveFileEx(from, to, windows.MOVEFILE_REPLACE_EXISTING|windows.MOVEFILE_WRITE_THROUGH)
}

// RestrictPrivatePath applies a protected owner-only NTFS DACL granting access exclusively
// to the current Windows user SID, removing inheritance and all other user/group ACEs.
func RestrictPrivatePath(path string, isDir bool) error {
	absPath, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	token := windows.GetCurrentProcessToken()
	user, err := token.GetTokenUser()
	if err != nil {
		return fmt.Errorf("no se pudo obtener el SID del usuario actual: %w", err)
	}
	var inherit uint32 = windows.NO_INHERITANCE
	if isDir {
		inherit = windows.SUB_CONTAINERS_AND_OBJECTS_INHERIT
	}
	entries := []windows.EXPLICIT_ACCESS{
		{
			AccessPermissions: windows.GENERIC_ALL,
			AccessMode:        windows.SET_ACCESS,
			Inheritance:       inherit,
			Trustee: windows.TRUSTEE{
				TrusteeForm:  windows.TRUSTEE_IS_SID,
				TrusteeType:  windows.TRUSTEE_IS_USER,
				TrusteeValue: windows.TrusteeValueFromSID(user.User.Sid),
			},
		},
	}
	acl, err := windows.ACLFromEntries(entries, nil)
	if err != nil {
		return fmt.Errorf("no se pudo construir la DACL restrictiva: %w", err)
	}
	err = windows.SetNamedSecurityInfo(
		absPath,
		windows.SE_FILE_OBJECT,
		windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION,
		nil,
		nil,
		acl,
		nil,
	)
	if err != nil {
		return fmt.Errorf("no se pudo aplicar la DACL restrictiva en %s: %w", filepath.Base(absPath), err)
	}
	return nil
}
