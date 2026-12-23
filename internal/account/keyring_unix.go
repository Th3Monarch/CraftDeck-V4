// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Manuel Guia (Th3Monarch) <craftdeckv4@gmail.com>

//go:build !windows

package account

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"minecraft-server-manager/internal/paths"
)

const (
	secretToolService = "craftdeck"
	secretToolAccount = "supabase_session"
)

type osSessionStore struct {
	filePath      string
	useSecretTool bool
}

func newDefaultSessionStore() sessionStore {
	_, err := exec.LookPath("secret-tool")
	dir, derr := paths.AppConfigDir()
	fp := "account.session"
	if derr == nil {
		fp = filepath.Join(dir, "account.session")
	}
	return &osSessionStore{
		filePath:      fp,
		useSecretTool: err == nil,
	}
}

func (s *osSessionStore) BackendName() string {
	if s.useSecretTool {
		return "Linux Keyring"
	}
	return "Local (0600)"
}

func (s *osSessionStore) Load() (*storedSession, error) {
	if s.useSecretTool {
		cmd := exec.Command("secret-tool", "lookup", "service", secretToolService, "account", secretToolAccount)
		out, err := cmd.Output()
		if err == nil {
			trimmed := strings.TrimSpace(string(out))
			if trimmed != "" {
				var sess storedSession
				if uerr := json.Unmarshal([]byte(trimmed), &sess); uerr == nil && sess.RefreshToken != "" {
					return &sess, nil
				}
			}
		}
	}
	raw, err := os.ReadFile(s.filePath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	var sess storedSession
	if err := json.Unmarshal(raw, &sess); err != nil {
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
	if s.useSecretTool {
		cmd := exec.Command("secret-tool", "store", "--label=CraftDeck Account Session", "service", secretToolService, "account", secretToolAccount)
		cmd.Stdin = bytes.NewReader(plain)
		if err := cmd.Run(); err == nil {
			_ = os.Remove(s.filePath)
			return nil
		}
	}
	if err := os.MkdirAll(filepath.Dir(s.filePath), 0o700); err != nil {
		return err
	}
	tmp := s.filePath + ".tmp"
	if err := os.WriteFile(tmp, plain, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.filePath)
}

func (s *osSessionStore) Clear() error {
	if s.useSecretTool {
		_ = exec.Command("secret-tool", "clear", "service", secretToolService, "account", secretToolAccount).Run()
	}
	err := os.Remove(s.filePath)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}
