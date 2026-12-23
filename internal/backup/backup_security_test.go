// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Manuel Guia (Th3Monarch) <craftdeckv4@gmail.com>

package backup

import (
	"archive/zip"
	"os"
	"path/filepath"
	"testing"
)

func TestCreateBackupVerifiesZipIntegrity(t *testing.T) {
	srvDir := t.TempDir()
	worldDir := filepath.Join(srvDir, "world")
	if err := os.MkdirAll(worldDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(worldDir, "level.dat"), []byte("leveldata"), 0o644); err != nil {
		t.Fatal(err)
	}
	info, skipped, err := Create(srvDir, nil)
	if err != nil {
		t.Fatalf("Create failed: %v", err)
	}
	if skipped != 0 {
		t.Fatalf("unexpected skipped=%d", skipped)
	}
	zr, err := zip.OpenReader(filepath.Join(srvDir, "backups", info.Name))
	if err != nil {
		t.Fatalf("backup ZIP invalid: %v", err)
	}
	defer zr.Close()
	if len(zr.File) != 1 || zr.File[0].Name != "world/level.dat" {
		t.Fatalf("unexpected backup contents: %+v", zr.File)
	}
}
