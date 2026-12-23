// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Manuel Guia (Th3Monarch) <craftdeckv4@gmail.com>

//go:build windows

package connect

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"unsafe"

	"golang.org/x/sys/windows"
)

const hostTokenDPAPIFile = "session.token.dpapi"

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

func dpapiProtectBytes(plain []byte) ([]byte, error) {
	if len(plain) == 0 {
		return nil, errors.New("payload vacío para DPAPI")
	}
	in := windows.DataBlob{Size: uint32(len(plain)), Data: &plain[0]}
	var out windows.DataBlob
	if err := windows.CryptProtectData(&in, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out); err != nil {
		return nil, err
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	buf := make([]byte, out.Size)
	copy(buf, unsafe.Slice(out.Data, out.Size))
	return buf, nil
}

func dpapiUnprotectBytes(cipher []byte) ([]byte, error) {
	if len(cipher) == 0 {
		return nil, errors.New("cifrado DPAPI vacío")
	}
	in := windows.DataBlob{Size: uint32(len(cipher)), Data: &cipher[0]}
	var out windows.DataBlob
	if err := windows.CryptUnprotectData(&in, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out); err != nil {
		return nil, err
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	buf := make([]byte, out.Size)
	copy(buf, unsafe.Slice(out.Data, out.Size))
	return buf, nil
}

// WriteHostToken stores the Windows host-pc relay token encrypted with user-scoped DPAPI
// (session.token.dpapi) protected by an owner-only NTFS DACL.
// Never call this for public-node/, because Linux nodes cannot decrypt Windows DPAPI blobs.
func WriteHostToken(hostDir string, token []byte) error {
	cipher, err := dpapiProtectBytes(token)
	if err != nil {
		return fmt.Errorf("error protegiendo el token del host con DPAPI: %w", err)
	}
	dpapiPath := filepath.Join(hostDir, hostTokenDPAPIFile)
	f, err := os.OpenFile(dpapiPath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, werr := f.Write(cipher)
	cerr := f.Close()
	if werr != nil {
		return werr
	}
	if cerr != nil {
		return cerr
	}
	return RestrictPrivatePath(dpapiPath, false)
}

// ReadHostToken reads the native relay host token, preferring DPAPI-protected session.token.dpapi
// on Windows and falling back to session.token when absent (e.g. lab/legacy profiles).
func ReadHostToken(hostDir string) (string, error) {
	dpapiPath := filepath.Join(hostDir, hostTokenDPAPIFile)
	if raw, err := os.ReadFile(dpapiPath); err == nil {
		plain, uerr := dpapiUnprotectBytes(raw)
		if uerr != nil {
			return "", fmt.Errorf("no se pudo descifrar %s con DPAPI del usuario actual: %w", hostTokenDPAPIFile, uerr)
		}
		return string(plain), nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	tokBytes, err := os.ReadFile(filepath.Join(hostDir, "session.token"))
	if err != nil {
		return "", err
	}
	return string(tokBytes), nil
}
