package backup

import (
	"archive/zip"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCreateListRestoreDeleteBackup(t *testing.T) {
	dir := t.TempDir()
	worldDir := filepath.Join(dir, "world")
	if err := os.MkdirAll(worldDir, 0o755); err != nil {
		t.Fatal(err)
	}
	levelDat := filepath.Join(worldDir, "level.dat")
	if err := os.WriteFile(levelDat, []byte("original-world-data"), 0o644); err != nil {
		t.Fatal(err)
	}
	// session.lock should be skipped cleanly
	if err := os.WriteFile(filepath.Join(worldDir, "session.lock"), []byte("lock"), 0o644); err != nil {
		t.Fatal(err)
	}

	info, skipped, err := Create(dir, nil)
	if err != nil {
		t.Fatalf("Create failed: %v", err)
	}
	if skipped != 0 {
		t.Fatalf("expected 0 skipped files, got %d", skipped)
	}

	list := List(dir)
	if len(list) != 1 || list[0].Name != info.Name {
		t.Fatalf("unexpected backup list: %+v", list)
	}

	// Restore MUST fail if server is running
	if err := Restore(dir, info.Name, true); err == nil {
		t.Fatal("expected Restore to fail when serverRunning=true")
	}

	// Mutate world and restore when stopped
	if err := os.WriteFile(levelDat, []byte("corrupted"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Restore(dir, info.Name, false); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	got, err := os.ReadFile(levelDat)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "original-world-data" {
		t.Fatalf("restored data mismatch: got %q", string(got))
	}

	// Delete backup
	if err := Delete(dir, info.Name); err != nil {
		t.Fatalf("Delete failed: %v", err)
	}
	if len(List(dir)) != 0 {
		t.Fatal("expected empty backup list after Delete")
	}
}

func TestPathTraversalAndZipSlipBlocked(t *testing.T) {
	dir := t.TempDir()
	backupDir := filepath.Join(dir, "backups")
	if err := os.MkdirAll(backupDir, 0o755); err != nil {
		t.Fatal(err)
	}

	// Path traversal in backup name
	badNames := []string{"../evil.zip", "..\\evil.zip", "sub/backup.zip", "notazip.txt"}
	for _, bad := range badNames {
		if err := Delete(dir, bad); err == nil {
			t.Errorf("Delete should reject %q", bad)
		}
		if err := Restore(dir, bad, false); err == nil {
			t.Errorf("Restore should reject %q", bad)
		}
	}

	// Zip Slip payload inside a legitimate backup filename
	maliciousZip := filepath.Join(backupDir, "backup_20260101_000000.zip")
	f, err := os.Create(maliciousZip)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	w, err := zw.Create("../../escaped.txt")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = w.Write([]byte("pwned"))
	_ = zw.Close()
	_ = f.Close()

	err = Restore(dir, "backup_20260101_000000.zip", false)
	if err == nil || !strings.Contains(err.Error(), "Zip Slip") {
		t.Fatalf("expected Zip Slip error, got: %v", err)
	}
}

func TestCorruptBackupPreservesLiveWorld(t *testing.T) {
	dir := t.TempDir()
	worldDir := filepath.Join(dir, "world")
	backupDir := filepath.Join(dir, "backups")
	if err := os.MkdirAll(worldDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(backupDir, 0o755); err != nil {
		t.Fatal(err)
	}
	levelDat := filepath.Join(worldDir, "level.dat")
	if err := os.WriteFile(levelDat, []byte("precious-live-world"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Write a truncated/corrupt ZIP file
	corruptZip := filepath.Join(backupDir, "backup_20260102_000000.zip")
	if err := os.WriteFile(corruptZip, []byte("PK\x03\x04corrupted-garbage"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := Restore(dir, "backup_20260102_000000.zip", false); err == nil {
		t.Fatal("expected Restore to fail on corrupt ZIP")
	}

	// Live world MUST remain 100% untouched
	got, err := os.ReadFile(levelDat)
	if err != nil {
		t.Fatalf("live world was deleted on corrupt restore: %v", err)
	}
	if string(got) != "precious-live-world" {
		t.Fatalf("live world corrupted: got %q", string(got))
	}
}

func TestRestoreBlocksNonWorldEntriesExecutablesAndCaseBackups(t *testing.T) {
	dir := t.TempDir()
	backupDir := filepath.Join(dir, "backups")
	if err := os.MkdirAll(backupDir, 0o755); err != nil {
		t.Fatal(err)
	}
	serverJar := filepath.Join(dir, "server.jar")
	if err := os.WriteFile(serverJar, []byte("legit-jar"), 0o644); err != nil {
		t.Fatal(err)
	}

	badPayloads := []struct {
		name  string
		files map[string]string
	}{
		{"topfile", map[string]string{"server.jar": "pwned", "world/level.dat": "ok"}},
		{"plugins", map[string]string{"plugins/evil.jar": "pwned", "world/level.dat": "ok"}},
		{"backups_case", map[string]string{"BACKUPS/wipe.txt": "pwned", "world/level.dat": "ok"}},
		{"jar_in_world", map[string]string{"world/payload.jar": "pwned"}},
	}

	for _, tc := range badPayloads {
		zipName := "backup_" + tc.name + ".zip"
		zp := filepath.Join(backupDir, zipName)
		f, err := os.Create(zp)
		if err != nil {
			t.Fatal(err)
		}
		zw := zip.NewWriter(f)
		for k, v := range tc.files {
			w, _ := zw.Create(k)
			_, _ = w.Write([]byte(v))
		}
		_ = zw.Close()
		_ = f.Close()

		if err := Restore(dir, zipName, false); err == nil {
			t.Errorf("Restore(%s) should have been rejected", tc.name)
		}
	}

	got, _ := os.ReadFile(serverJar)
	if string(got) != "legit-jar" {
		t.Fatalf("server.jar was modified: %q", string(got))
	}
}

func TestCreateRejectsLevelNameTraversalAndSymlinks(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "server.properties"), []byte("level-name=../../etc\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Without a valid world dir inside serverDir, Create must not walk ../../etc
	if _, _, err := Create(dir, nil); err == nil {
		t.Fatal("expected Create to reject traversal level-name with no valid local world")
	}

	// Create valid world dir with an extra outside-target symlink (skipped or ignored)
	worldDir := filepath.Join(dir, "world")
	if err := os.MkdirAll(worldDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(worldDir, "level.dat"), []byte("safe"), 0o644); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), "secret.txt")
	_ = os.WriteFile(outside, []byte("top-secret"), 0o600)
	symPath := filepath.Join(worldDir, "leak.txt")
	if err := os.Symlink(outside, symPath); err == nil {
		info, skipped, err := Create(dir, nil)
		if err != nil {
			t.Fatalf("Create failed: %v", err)
		}
		if skipped < 1 {
			t.Fatalf("expected symlink to be skipped, skipped=%d", skipped)
		}
		zr, err := zip.OpenReader(filepath.Join(dir, "backups", info.Name))
		if err != nil {
			t.Fatal(err)
		}
		defer zr.Close()
		for _, f := range zr.File {
			if strings.Contains(f.Name, "leak.txt") {
				t.Fatalf("symlink target %q was archived into backup!", f.Name)
			}
		}
	}
}
