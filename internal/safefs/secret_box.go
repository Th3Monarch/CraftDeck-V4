// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Manuel Guia (Th3Monarch) <craftdeckv4@gmail.com>

package safefs

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"io"
	"os"
	"path/filepath"
)

const localSecretPrefix = "cdenc1:"

func loadOrCreateKey(keyPath string, create bool) ([]byte, error) {
	if raw, err := os.ReadFile(keyPath); err == nil && len(raw) == 32 {
		return raw, nil
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if !create {
		return nil, os.ErrNotExist
	}
	dir := filepath.Dir(keyPath)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	_ = RestrictPrivatePath(dir, true)
	key := make([]byte, 32)
	if _, err := io.ReadFull(rand.Reader, key); err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	if _, err := WriteFileAtomicInRoot(root, filepath.Base(keyPath), bytes.NewReader(key), 64, 0o600); err != nil {
		return nil, err
	}
	_ = RestrictPrivatePath(keyPath, false)
	return key, nil
}

// SealLocalSecret encrypts plain with AES-256-GCM using a per-user 0600 key stored beside keyPath.
// Used only as an honest, protected fallback when no OS keyring (DPAPI / secret-tool) is available.
func SealLocalSecret(keyPath string, plain []byte) ([]byte, error) {
	key, err := loadOrCreateKey(keyPath, true)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, err
	}
	sealed := gcm.Seal(nonce, nonce, plain, nil)
	return []byte(localSecretPrefix + base64.StdEncoding.EncodeToString(sealed)), nil
}

// OpenLocalSecret decrypts payloads produced by SealLocalSecret.
// Returns (raw, false, nil) for legacy plaintext JSON payloads so upgrades never lose sessions.
func OpenLocalSecret(keyPath string, raw []byte) ([]byte, bool, error) {
	if !bytes.HasPrefix(raw, []byte(localSecretPrefix)) {
		return raw, false, nil
	}
	key, err := loadOrCreateKey(keyPath, false)
	if err != nil {
		return nil, true, err
	}
	b64 := string(bytes.TrimSpace(bytes.TrimPrefix(raw, []byte(localSecretPrefix))))
	sealed, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		return nil, true, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, true, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, true, err
	}
	if len(sealed) < gcm.NonceSize() {
		return nil, true, errors.New("payload cifrado local truncado")
	}
	nonce, ct := sealed[:gcm.NonceSize()], sealed[gcm.NonceSize():]
	plain, err := gcm.Open(nil, nonce, ct, nil)
	if err != nil {
		return nil, true, err
	}
	return plain, true, nil
}
