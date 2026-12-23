// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Manuel Guia (Th3Monarch) <craftdeckv4@gmail.com>

package safefs

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestValidateRelPath(t *testing.T) {
	valid := []struct {
		in   string
		want string
	}{
		{"mods/a.jar", "mods/a.jar"},
		{"./config/foo.toml", "config/foo.toml"},
		{".\\mods\\bar.jar", "mods/bar.jar"},
		{"world/region/r.0.0.mca", "world/region/r.0.0.mca"},
		{"mods/sub/", "mods/sub"},
	}
	for _, tc := range valid {
		got, err := ValidateRelPath(tc.in)
		if err != nil {
			t.Fatalf("ValidateRelPath(%q) unexpected error: %v", tc.in, err)
		}
		if got != tc.want {
			t.Fatalf("ValidateRelPath(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}

	invalid := []string{
		"",
		".",
		"..",
		"../evil.jar",
		"mods/../../evil.jar",
		"/etc/passwd",
		"\\Windows\\System32\\cmd.exe",
		"C:/Windows/win.ini",
		"C:\\evil.txt",
		"mods/file.jar:ads",
		"mods/bad\x00name.jar",
		"mods/./a.jar",
	}
	for _, in := range invalid {
		if got, err := ValidateRelPath(in); err == nil {
			t.Fatalf("ValidateRelPath(%q) succeeded with %q, want error", in, got)
		}
	}
}

func skipIfSymlinkUnsupported(t *testing.T, err error) {
	t.Helper()
	if err == nil {
		return
	}
	if runtime.GOOS == "windows" && strings.Contains(strings.ToLower(err.Error()), "privilege") {
		t.Skipf("symlink creation requires elevated privilege on this Windows host: %v", err)
	}
	t.Fatalf("os.Symlink failed: %v", err)
}

func TestCheckNoSymlinkPathAndWriteAtomic(t *testing.T) {
	rootDir := t.TempDir()
	outsideDir := t.TempDir()
	outsideFile := filepath.Join(outsideDir, "secret.txt")
	if err := os.WriteFile(outsideFile, []byte("original"), 0o644); err != nil {
		t.Fatal(err)
	}

	root, err := os.OpenRoot(rootDir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()

	// Normal write + overwrite + maxBytes enforcement.
	n, err := WriteFileAtomicInRoot(root, "mods/ok.jar", strings.NewReader("hello"), 10, 0o644)
	if err != nil || n != 5 {
		t.Fatalf("WriteFileAtomicInRoot failed: n=%d err=%v", n, err)
	}
	_, err = WriteFileAtomicInRoot(root, "mods/ok.jar", strings.NewReader("updated"), 10, 0o644)
	if err != nil {
		t.Fatalf("overwrite failed: %v", err)
	}
	got, _ := os.ReadFile(filepath.Join(rootDir, "mods", "ok.jar"))
	if string(got) != "updated" {
		t.Fatalf("got %q, want updated", got)
	}
	_, err = WriteFileAtomicInRoot(root, "mods/big.jar", strings.NewReader("0123456789ABCDEF"), 5, 0o644)
	if !errors.Is(err, ErrFileTooLarge) {
		t.Fatalf("expected ErrFileTooLarge, got %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(rootDir, "mods", "big.jar")); !os.IsNotExist(statErr) {
		t.Fatalf("oversized file should not exist")
	}

	// Symlink directory escape.
	symDir := filepath.Join(rootDir, "linked_mods")
	skipIfSymlinkUnsupported(t, os.Symlink(outsideDir, symDir))
	if _, err := CheckNoSymlinkPath(rootDir, "linked_mods/evil.jar"); err == nil {
		t.Fatal("expected symlink directory to be rejected")
	}
	if _, err := WriteFileAtomicInRoot(root, "linked_mods/evil.jar", strings.NewReader("x"), 100, 0o644); err == nil {
		t.Fatal("expected WriteFileAtomicInRoot to reject symlink directory")
	}

	// Symlink file target.
	symFile := filepath.Join(rootDir, "mods", "link.jar")
	skipIfSymlinkUnsupported(t, os.Symlink(outsideFile, symFile))
	if _, err := CheckNoSymlinkPath(rootDir, "mods/link.jar"); err == nil {
		t.Fatal("expected symlink file target to be rejected")
	}
	if _, err := WriteFileAtomicInRoot(root, "mods/link.jar", strings.NewReader("pwn"), 100, 0o644); err == nil {
		t.Fatal("expected WriteFileAtomicInRoot to reject symlink target")
	}
	still, _ := os.ReadFile(outsideFile)
	if string(still) != "original" {
		t.Fatalf("outside file was modified: %q", still)
	}

	// Dangling symlink.
	dangling := filepath.Join(rootDir, "eula.txt")
	skipIfSymlinkUnsupported(t, os.Symlink(filepath.Join(outsideDir, "nonexistent.txt"), dangling))
	if _, err := CheckNoSymlinkPath(rootDir, "eula.txt"); err == nil {
		t.Fatal("expected dangling symlink to be rejected")
	}
}

func TestReplaceFilePreservesOriginalOnFailure(t *testing.T) {
	dir := t.TempDir()
	dest := filepath.Join(dir, "data.zip")
	if err := os.WriteFile(dest, []byte("old-content"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Missing tmpPath must fail without harming dest.
	if err := ReplaceFile(filepath.Join(dir, "missing.tmp"), dest); err == nil {
		t.Fatal("expected ReplaceFile to fail on missing source")
	}
	got, err := os.ReadFile(dest)
	if err != nil || string(got) != "old-content" {
		t.Fatalf("dest altered after failed ReplaceFile: %q err=%v", got, err)
	}

	// Valid tmpPath atomically replaces dest.
	tmp := filepath.Join(dir, "new.tmp")
	if err := os.WriteFile(tmp, []byte("new-content"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := ReplaceFile(tmp, dest); err != nil {
		t.Fatalf("ReplaceFile failed: %v", err)
	}
	got, err = os.ReadFile(dest)
	if err != nil || string(got) != "new-content" {
		t.Fatalf("dest = %q, want new-content (err=%v)", got, err)
	}
}
