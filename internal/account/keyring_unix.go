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
	"sync"

	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/paths"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/safefs"
)

const (
	secretToolService      = "craftdeck"
	secretToolAccount      = "supabase_session"
	localNoKeyringWarning  = "El keyring del sistema (secret-tool) no está disponible o está bloqueado; la sesión se guarda localmente cifrada con permisos 0600."
	localLegacyFileWarning = "Sesión cargada desde archivo local sin cifrar (0600); se protegerá al volver a guardarse."
)

type osSessionStore struct {
	mu             sync.Mutex
	filePath       string
	useSecretTool  bool
	secretToolBin  string
	activeBackend  string
	storageWarning string
}

func newDefaultSessionStore() sessionStore {
	binPath, err := exec.LookPath("secret-tool")
	dir, derr := paths.AppConfigDir()
	fp := "account.session"
	if derr == nil {
		fp = filepath.Join(dir, "account.session")
	}
	st := &osSessionStore{
		filePath:      fp,
		useSecretTool: err == nil,
		secretToolBin: binPath,
	}
	if err == nil {
		st.activeBackend = "Linux Keyring"
	} else {
		st.activeBackend = "Local cifrado (0600 · sin keyring)"
		st.storageWarning = localNoKeyringWarning
	}
	return st
}

func (s *osSessionStore) keyPath() string {
	return filepath.Join(filepath.Dir(s.filePath), "."+filepath.Base(s.filePath)+".key")
}

func (s *osSessionStore) toolBin() string {
	if s.secretToolBin != "" {
		return s.secretToolBin
	}
	return "secret-tool"
}

func (s *osSessionStore) BackendName() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.activeBackend != "" {
		return s.activeBackend
	}
	if s.useSecretTool {
		return "Linux Keyring"
	}
	return "Local cifrado (0600 · sin keyring)"
}

func (s *osSessionStore) StorageWarning() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.activeBackend == "" && !s.useSecretTool {
		return localNoKeyringWarning
	}
	return s.storageWarning
}

func (s *osSessionStore) Load() (*storedSession, error) {
	if s.useSecretTool {
		cmd := exec.Command(s.toolBin(), "lookup", "service", secretToolService, "account", secretToolAccount)
		out, err := cmd.Output()
		if err == nil {
			trimmed := strings.TrimSpace(string(out))
			if trimmed != "" {
				var sess storedSession
				if uerr := json.Unmarshal([]byte(trimmed), &sess); uerr == nil && sess.RefreshToken != "" {
					s.mu.Lock()
					s.activeBackend = "Linux Keyring"
					s.storageWarning = ""
					s.mu.Unlock()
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
	plain, wasEncrypted, err := safefs.OpenLocalSecret(s.keyPath(), raw)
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
	s.mu.Lock()
	if wasEncrypted {
		s.activeBackend = "Local cifrado (0600 · sin keyring)"
		s.storageWarning = localNoKeyringWarning
	} else {
		s.activeBackend = "Local (0600 · legado sin cifrar)"
		s.storageWarning = localLegacyFileWarning
	}
	s.mu.Unlock()
	return &sess, nil
}

func (s *osSessionStore) Save(sess storedSession) error {
	plain, err := json.Marshal(sess)
	if err != nil {
		return err
	}
	if s.useSecretTool {
		cmd := exec.Command(s.toolBin(), "store", "--label=CraftDeck Account Session", "service", secretToolService, "account", secretToolAccount)
		cmd.Stdin = bytes.NewReader(plain)
		if err := cmd.Run(); err == nil {
			_ = os.Remove(s.filePath)
			s.mu.Lock()
			s.activeBackend = "Linux Keyring"
			s.storageWarning = ""
			s.mu.Unlock()
			return nil
		}
	}
	sealed, err := safefs.SealLocalSecret(s.keyPath(), plain)
	if err != nil {
		return err
	}
	dir := filepath.Dir(s.filePath)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	_ = safefs.RestrictPrivatePath(dir, true)
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	if _, err := safefs.WriteFileAtomicInRoot(root, filepath.Base(s.filePath), bytes.NewReader(sealed), 1024*1024, 0o600); err != nil {
		return err
	}
	_ = safefs.RestrictPrivatePath(s.filePath, false)
	s.mu.Lock()
	s.activeBackend = "Local cifrado (0600 · sin keyring)"
	s.storageWarning = localNoKeyringWarning
	s.mu.Unlock()
	return nil
}

func (s *osSessionStore) Clear() error {
	if s.useSecretTool {
		_ = exec.Command(s.toolBin(), "clear", "service", secretToolService, "account", secretToolAccount).Run()
	}
	err := os.Remove(s.filePath)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}
