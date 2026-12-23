// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Manuel Guia (Th3Monarch) <craftdeckv4@gmail.com>

//go:build windows

package account

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/paths"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/safefs"
)

type osSessionStore struct {
	filePath string
}

func newDefaultSessionStore() sessionStore {
	dir, err := paths.AppConfigDir()
	if err != nil {
		return &osSessionStore{filePath: "account.session.dpapi"}
	}
	return &osSessionStore{filePath: filepath.Join(dir, "account.session.dpapi")}
}

func (s *osSessionStore) BackendName() string {
	return "Windows DPAPI"
}

func (s *osSessionStore) StorageWarning() string {
	return ""
}

func dpapiProtect(plain []byte) ([]byte, error) {
	if len(plain) == 0 {
		return nil, errors.New("empty payload")
	}
	in := windows.DataBlob{
		Size: uint32(len(plain)),
		Data: &plain[0],
	}
	var out windows.DataBlob
	if err := windows.CryptProtectData(&in, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out); err != nil {
		return nil, err
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	buf := make([]byte, out.Size)
	copy(buf, unsafe.Slice(out.Data, out.Size))
	return buf, nil
}

func dpapiUnprotect(cipher []byte) ([]byte, error) {
	if len(cipher) == 0 {
		return nil, errors.New("empty cipher")
	}
	in := windows.DataBlob{
		Size: uint32(len(cipher)),
		Data: &cipher[0],
	}
	var out windows.DataBlob
	if err := windows.CryptUnprotectData(&in, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out); err != nil {
		return nil, err
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	buf := make([]byte, out.Size)
	copy(buf, unsafe.Slice(out.Data, out.Size))
	return buf, nil
}

func (s *osSessionStore) Load() (*storedSession, error) {
	raw, err := os.ReadFile(s.filePath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	plain, err := dpapiUnprotect(raw)
	if err != nil {
		return nil, err
	}
	var sess storedSession
	if err := json.Unmarshal(plain, &sess); err != nil {
		return nil, err
	}
	if sess.RefreshToken == "" {
		return nil, nil
	}
	return &sess, nil
}

func (s *osSessionStore) Save(sess storedSession) error {
	plain, err := json.Marshal(sess)
	if err != nil {
		return err
	}
	cipher, err := dpapiProtect(plain)
	if err != nil {
		return err
	}
	dir := filepath.Dir(s.filePath)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	_ = safefs.RestrictPrivatePath(dir, true)
	f, err := os.CreateTemp(dir, ".account-session-*.tmp")
	if err != nil {
		return err
	}
	tmp := f.Name()
	_ = safefs.RestrictPrivatePath(tmp, false)
	if _, err := f.Write(cipher); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := safefs.ReplaceFile(tmp, s.filePath); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return safefs.RestrictPrivatePath(s.filePath, false)
}

func (s *osSessionStore) Clear() error {
	err := os.Remove(s.filePath)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}
