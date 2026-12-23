// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Manuel Guia (Th3Monarch) <craftdeckv4@gmail.com>

package craftdeckpkg

import (
	"archive/zip"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/model"
)

func mustWriteFile(t *testing.T, p string, data string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestExportInspectAndImportRoundTrip(t *testing.T) {
	srcDir := t.TempDir()
	mustWriteFile(t, filepath.Join(srcDir, "server.properties"), "level-name=survival\nserver-port=25565\nmotd=Hola\n")
	mustWriteFile(t, filepath.Join(srcDir, "eula.txt"), "eula=true\n")
	mustWriteFile(t, filepath.Join(srcDir, "paper-1.21.4.jar"), "fakejar")
	mustWriteFile(t, filepath.Join(srcDir, "survival", "level.dat"), "leveldata")
	mustWriteFile(t, filepath.Join(srcDir, "survival", "session.lock"), "locked")
	mustWriteFile(t, filepath.Join(srcDir, "plugins", "Geyser.jar"), "fakeplugin")
	mustWriteFile(t, filepath.Join(srcDir, "logs", "latest.log"), "logline")
	mustWriteFile(t, filepath.Join(srcDir, "backups", "old.zip"), "oldbackup")
	mustWriteFile(t, filepath.Join(srcDir, "malware.exe"), "nope")

	inst := model.ServerInstance{
		ID:        "srv-1",
		ProfileID: "prof-owner",
		Name:      "Mi Survival",
		Icon:      "emerald",
		Dir:       srcDir,
		Type:      model.TypePaperMC,
		MCVersion: "1.21.4",
		Build:     "120",
		LaunchMode: model.LaunchModeJar,
		JarFile:   "paper-1.21.4.jar",
		Port:      25565,
		MemoryMB:  4096,
		JavaPath:  "C:\\Secret\\java.exe",
		Automation: model.AutomationConfig{
			DiscordWebhookURL: "https://discord.com/api/webhooks/SECRET/TOKEN",
		},
	}

	pkgPath := filepath.Join(t.TempDir(), SuggestFileName(inst.Name))
	manifest, sizeBytes, err := ExportPackage(context.Background(), inst, "4.2.0", pkgPath, model.ExportPackageOptions{
		IncludeWorlds:  true,
		IncludeAddons:  true,
		IncludeEngine:  false, // lightweight
		IncludeLogs:    false,
		IncludeBackups: false,
	}, "export-local", nil)
	if err != nil {
		t.Fatalf("ExportPackage failed: %v", err)
	}
	if sizeBytes <= 0 || manifest.Format != PackageFormat {
		t.Fatalf("unexpected export result: size=%d manifest=%+v", sizeBytes, manifest)
	}

	// Ensure secrets and local paths never leaked into manifest JSON.
	rawManifest, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	s := string(rawManifest)
	if strings.Contains(s, "SECRET") || strings.Contains(s, "Secret") || strings.Contains(s, "prof-owner") || strings.Contains(s, srcDir) {
		t.Fatalf("manifest leaked private field: %s", s)
	}

	// Inspect
	insp, err := InspectPackage(pkgPath)
	if err != nil {
		t.Fatalf("InspectPackage failed: %v", err)
	}
	if insp.Manifest.Name != "Mi Survival" || insp.Manifest.ServerType != model.TypePaperMC {
		t.Fatalf("unexpected inspected manifest: %+v", insp.Manifest)
	}

	// Import into empty directory
	destDir := filepath.Join(t.TempDir(), "imported")
	imported, _, err := ImportPackage(context.Background(), pkgPath, destDir, "Survival Nuevo", "import-local", nil)
	if err != nil {
		t.Fatalf("ImportPackage failed: %v", err)
	}
	if imported.Name != "Survival Nuevo" || imported.JavaPath != "" || imported.ProfileID != "" {
		t.Fatalf("unexpected imported instance: %+v", imported)
	}
	if _, err := os.Stat(filepath.Join(destDir, "survival", "level.dat")); err != nil {
		t.Fatalf("expected world file extracted: %v", err)
	}
	if _, err := os.Stat(filepath.Join(destDir, "plugins", "Geyser.jar")); err != nil {
		t.Fatalf("expected plugin jar extracted: %v", err)
	}
	// Excluded files must NOT exist
	for _, absent := range []string{
		"paper-1.21.4.jar",
		"logs/latest.log",
		"backups/old.zip",
		"survival/session.lock",
		"malware.exe",
	} {
		if _, err := os.Stat(filepath.Join(destDir, filepath.FromSlash(absent))); err == nil {
			t.Fatalf("expected %s to be excluded from package", absent)
		}
	}
}

func TestImportBlocksZipSlipAndDangerousExecutables(t *testing.T) {
	pkgPath := filepath.Join(t.TempDir(), "evil.craftdeck")
	f, err := os.Create(pkgPath)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	mw, _ := zw.Create(ManifestFileName)
	_ = json.NewEncoder(mw).Encode(model.CraftDeckManifest{
		Format:     PackageFormat,
		Version:    PackageVersion,
		Name:       "Evil",
		ServerType: model.TypePaperMC,
		MCVersion:  "1.21.4",
		Options:    model.ExportPackageOptions{IncludeWorlds: true, IncludeAddons: true, IncludeEngine: true},
	})
	ew, _ := zw.Create("../escape.txt")
	_, _ = ew.Write([]byte("pwned"))
	_ = zw.Close()
	_ = f.Close()

	destDir := filepath.Join(t.TempDir(), "safe")
	if _, _, err := ImportPackage(context.Background(), pkgPath, destDir, "", "import-local", nil); err == nil {
		t.Fatal("expected Zip-Slip entry to be rejected")
	}

	// Verify dangerous OS executables are skipped silently on import.
	pkg2 := filepath.Join(t.TempDir(), "script.craftdeck")
	f2, err := os.Create(pkg2)
	if err != nil {
		t.Fatal(err)
	}
	zw2 := zip.NewWriter(f2)
	mw2, _ := zw2.Create(ManifestFileName)
	_ = json.NewEncoder(mw2).Encode(model.CraftDeckManifest{
		Format:     PackageFormat,
		Version:    PackageVersion,
		Name:       "SafeCheck",
		ServerType: model.TypeVanilla,
		MCVersion:  "1.21.4",
		Options:    model.ExportPackageOptions{IncludeWorlds: true},
	})
	bw, _ := zw2.Create("run.bat")
	_, _ = bw.Write([]byte("echo hi"))
	sw, _ := zw2.Create("server.properties")
	_, _ = sw.Write([]byte("motd=ok\n"))
	_ = zw2.Close()
	_ = f2.Close()

	dest2 := filepath.Join(t.TempDir(), "safe2")
	if _, _, err := ImportPackage(context.Background(), pkg2, dest2, "", "import-local", nil); err != nil {
		t.Fatalf("expected safe import skipping run.bat, got err: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dest2, "run.bat")); err == nil {
		t.Fatal("run.bat must NOT be extracted")
	}
	if _, err := os.Stat(filepath.Join(dest2, "server.properties")); err != nil {
		t.Fatal("server.properties should have been extracted")
	}
}

func TestFindPackageArg(t *testing.T) {
	dir := t.TempDir()
	pkg := filepath.Join(dir, "mi-server.craftdeck")
	if err := os.WriteFile(pkg, []byte("zip"), 0o644); err != nil {
		t.Fatal(err)
	}
	subDir := filepath.Join(dir, "carpeta.craftdeck")
	if err := os.MkdirAll(subDir, 0o755); err != nil {
		t.Fatal(err)
	}

	got := FindPackageArg([]string{"--flag", filepath.Join(dir, "no-existe.craftdeck"), subDir, `"` + pkg + `"`})
	want, _ := filepath.Abs(pkg)
	if got != want {
		t.Fatalf("FindPackageArg = %q, want %q", got, want)
	}
	if empty := FindPackageArg([]string{"--silent", "other.zip"}); empty != "" {
		t.Fatalf("expected empty for non-.craftdeck args, got %q", empty)
	}
}
