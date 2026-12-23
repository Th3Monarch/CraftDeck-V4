// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Manuel Guia (Th3Monarch) <craftdeckv4@gmail.com>

package safefs

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSealAndOpenLocalSecret(t *testing.T) {
	dir := t.TempDir()
	keyPath := filepath.Join(dir, ".session.key")
	plain := []byte(`{"refresh_token":"super-secret-token"}`)

	sealed, err := SealLocalSecret(keyPath, plain)
	if err != nil {
		t.Fatalf("SealLocalSecret failed: %v", err)
	}
	if strings.Contains(string(sealed), "super-secret-token") {
		t.Fatal("sealed payload leaked plaintext secret!")
	}
	got, wasEnc, err := OpenLocalSecret(keyPath, sealed)
	if err != nil || !wasEnc || string(got) != string(plain) {
		t.Fatalf("OpenLocalSecret failed: wasEnc=%v err=%v got=%q", wasEnc, err, got)
	}

	// Legacy plaintext JSON must remain readable without data loss.
	legacy, wasEnc, err := OpenLocalSecret(keyPath, plain)
	if err != nil || wasEnc || string(legacy) != string(plain) {
		t.Fatalf("legacy OpenLocalSecret failed: wasEnc=%v err=%v got=%q", wasEnc, err, legacy)
	}

	// Key file exists.
	if _, err := os.Stat(keyPath); err != nil {
		t.Fatalf("expected key file at %s: %v", keyPath, err)
	}
}
