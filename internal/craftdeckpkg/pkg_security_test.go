// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Manuel Guia (Th3Monarch) <craftdeckv4@gmail.com>

package craftdeckpkg

import (
	"archive/zip"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/model"
)

func createPkgZip(t *testing.T, manifest model.CraftDeckManifest, files map[string]string) string {
	t.Helper()
	pkgPath := filepath.Join(t.TempDir(), "test.craftdeck")
	f, err := os.Create(pkgPath)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	mw, _ := zw.Create(ManifestFileName)
	if err := json.NewEncoder(mw).Encode(manifest); err != nil {
		t.Fatal(err)
	}
	for name, body := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	return pkgPath
}

func TestManifestValidationAndLaunchWarnings(t *testing.T) {
	// Rejects future schema version.
	futurePkg := createPkgZip(t, model.CraftDeckManifest{
		Format:     PackageFormat,
		Version:    PackageVersion + 10,
		Name:       "Future",
		ServerType: model.TypePaperMC,
		MCVersion:  "1.21.4",
	}, nil)
	if _, err := InspectPackage(futurePkg); err == nil {
		t.Fatal("expected future manifest version to be rejected")
	}

	// Rejects dangerous CustomArgs.
	evilPkg := createPkgZip(t, model.CraftDeckManifest{
		Format:     PackageFormat,
		Version:    PackageVersion,
		Name:       "Evil",
		ServerType: model.TypePaperMC,
		MCVersion:  "1.21.4",
		CustomArgs: "-XX:OnError=calc.exe",
	}, nil)
	if _, err := InspectPackage(evilPkg); err == nil {
		t.Fatal("expected dangerous CustomArgs in manifest to be rejected")
	}

	// Legitimate custom args succeed and emit launchWarnings for review.
	warnPkg := createPkgZip(t, model.CraftDeckManifest{
		Format:     PackageFormat,
		Version:    PackageVersion,
		Name:       "CustomJVM",
		ServerType: model.TypePaperMC,
		MCVersion:  "1.21.4",
		CustomArgs: "-Xmx4G -XX:+UseG1GC",
		QuickCommands: []model.QuickCommand{
			{Label: "Say", Command: "say hi"},
		},
	}, map[string]string{"server.properties": "motd=hi\n"})
	insp, err := InspectPackage(warnPkg)
	if err != nil {
		t.Fatalf("expected valid custom JVM manifest, got err: %v", err)
	}
	if len(insp.LaunchWarnings) < 2 {
		t.Fatalf("expected launch warnings for customArgs and quickCommands, got %v", insp.LaunchWarnings)
	}
}

func TestImportPackageTransactionalRollbackAndDuplicates(t *testing.T) {
	manifest := model.CraftDeckManifest{
		Format:     PackageFormat,
		Version:    PackageVersion,
		Name:       "TxServer",
		ServerType: model.TypeVanilla,
		MCVersion:  "1.21.4",
		Options:    model.ExportPackageOptions{IncludeWorlds: true},
	}

	t.Run("duplicate_case_collision_rejected", func(t *testing.T) {
		pkg := createPkgZip(t, manifest, map[string]string{
			"world/Level.dat": "a",
			"world/level.dat": "b",
		})
		dest := filepath.Join(t.TempDir(), "out")
		if _, _, err := ImportPackage(context.Background(), pkg, dest, "", "import-local", nil); err == nil {
			t.Fatal("expected case-colliding duplicate entries to be rejected")
		}
		if _, err := os.Stat(dest); !os.IsNotExist(err) {
			t.Fatal("dest must not be created on failed validation")
		}
	})

	t.Run("prepare_failure_rolls_back_staging_and_allows_retry", func(t *testing.T) {
		pkg := createPkgZip(t, manifest, map[string]string{
			"server.properties": "motd=tx\n",
		})
		dest := filepath.Join(t.TempDir(), "srv")
		if err := os.MkdirAll(dest, 0o755); err != nil {
			t.Fatal(err)
		}
		wantErr := errors.New("simulated engine download error")
		_, _, err := ImportPackageTransactional(context.Background(), pkg, dest, "", "import-local", nil, func(stagingDir string, _ *model.ServerInstance, _ model.CraftDeckManifest) error {
			return wantErr
		})
		if !errors.Is(err, wantErr) {
			t.Fatalf("expected %v, got %v", wantErr, err)
		}
		entries, _ := os.ReadDir(dest)
		if len(entries) != 0 {
			t.Fatalf("destDir should remain empty after rollback, got %d entries", len(entries))
		}
		// Retry must succeed cleanly.
		if _, _, err := ImportPackage(context.Background(), pkg, dest, "", "import-local", nil); err != nil {
			t.Fatalf("retry after rollback failed: %v", err)
		}
		if _, err := os.Stat(filepath.Join(dest, "server.properties")); err != nil {
			t.Fatalf("expected server.properties after retry: %v", err)
		}
	})

	t.Run("canceled_context_leaves_no_partial_dest", func(t *testing.T) {
		pkg := createPkgZip(t, manifest, map[string]string{
			"server.properties": "motd=tx\n",
		})
		dest := filepath.Join(t.TempDir(), "canceled")
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		if _, _, err := ImportPackage(ctx, pkg, dest, "", "import-local", nil); !errors.Is(err, context.Canceled) {
			t.Fatalf("expected context.Canceled, got %v", err)
		}
		if _, err := os.Stat(dest); !os.IsNotExist(err) {
			t.Fatal("dest should not exist after canceled import")
		}
	})

	t.Run("non_empty_dest_preserved", func(t *testing.T) {
		pkg := createPkgZip(t, manifest, map[string]string{"server.properties": "motd=new\n"})
		dest := t.TempDir()
		keep := filepath.Join(dest, "keep.txt")
		if err := os.WriteFile(keep, []byte("precious"), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, _, err := ImportPackage(context.Background(), pkg, dest, "", "import-local", nil); err == nil {
			t.Fatal("expected non-empty dest to be rejected")
		}
		got, _ := os.ReadFile(keep)
		if string(got) != "precious" {
			t.Fatalf("existing file disturbed: %q", got)
		}
	})
}
