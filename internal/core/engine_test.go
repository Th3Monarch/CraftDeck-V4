// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Manuel Guia (Th3Monarch) <craftdeckv4@gmail.com>

package core

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestEngineRejectsFileAsDataDir(t *testing.T) {
	f := filepath.Join(t.TempDir(), "not-a-dir.txt")
	if err := os.WriteFile(f, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := New(context.Background(), Config{DataDir: f, ServersDir: t.TempDir()}); !errors.Is(err, ErrInvalidPath) {
		t.Fatalf("expected ErrInvalidPath for file DataDir, got %v", err)
	}
}

func TestEngineReadOnlyCorruptSettingsAndIsolation(t *testing.T) {
	dir := t.TempDir()
	corrupt := filepath.Join(dir, "settings.json")
	if err := os.WriteFile(corrupt, []byte("{bad"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := New(context.Background(), Config{DataDir: dir, ServersDir: t.TempDir(), ReadOnly: true}); err == nil {
		t.Fatal("expected error for corrupt settings.json")
	}

	goodDir := t.TempDir()
	srvDir := t.TempDir()
	eng, err := New(context.Background(), Config{DataDir: goodDir, ServersDir: srvDir, OwnerApp: "test", ReadOnly: true})
	if err != nil {
		t.Fatalf("New failed: %v", err)
	}
	if eng.RuntimesDir() != filepath.Join(eng.DataDir(), "runtimes") {
		t.Fatalf("unexpected runtimesDir: %s", eng.RuntimesDir())
	}
	if eng.Runner().RuntimesDir() != eng.RuntimesDir() {
		t.Fatalf("runner runtimesDir %q does not match engine runtimesDir %q", eng.Runner().RuntimesDir(), eng.RuntimesDir())
	}
	if info := eng.SystemInfo(); info.AppVersion == "" || info.TotalRAMMB <= 0 {
		t.Fatalf("unexpected SystemInfo: %+v", info)
	}
	if err := eng.Close(context.Background()); err != nil {
		t.Fatalf("Close failed: %v", err)
	}
	if !eng.IsClosed() {
		t.Fatal("expected IsClosed true after Close")
	}
}
