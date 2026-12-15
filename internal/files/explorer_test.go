package files

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSafeFileExplorerAndTraversalProtection(t *testing.T) {
	dir := t.TempDir()
	cfgDir := filepath.Join(dir, "config")
	if err := os.MkdirAll(cfgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cfgDir, "paper.yml"), []byte("max-auto-save: 8\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	entries, err := ListDir(dir, "config")
	if err != nil || len(entries) != 1 || !entries[0].Editable {
		t.Fatalf("unexpected entries: %+v err=%v", entries, err)
	}

	content, err := ReadTextFile(dir, "config/paper.yml")
	if err != nil || content != "max-auto-save: 8\n" {
		t.Fatalf("unexpected read: %q err=%v", content, err)
	}

	if err := WriteTextFile(dir, "config/paper.yml", "max-auto-save: 12\n"); err != nil {
		t.Fatalf("WriteTextFile failed: %v", err)
	}

	// Path traversal MUST be blocked
	if _, err := ReadTextFile(dir, "../../Windows/win.ini"); err == nil {
		t.Fatal("expected traversal read to be blocked")
	}
	if err := WriteTextFile(dir, "../escape.yml", "evil"); err == nil {
		t.Fatal("expected traversal write to be blocked")
	}

	// Non-existent file inside a symlinked subdir must be blocked by ancestor symlink resolution
	outside := t.TempDir()
	linkSub := filepath.Join(dir, "symdir")
	if err := os.Symlink(outside, linkSub); err == nil {
		if err := WriteTextFile(dir, "symdir/newfile.yml", "pwned"); err == nil {
			t.Fatal("expected write through symlinked subdir to new file to be blocked")
		}
	}
}
