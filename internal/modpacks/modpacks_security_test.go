// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Manuel Guia (Th3Monarch) <craftdeckv4@gmail.com>

package modpacks

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
)

func buildSecurityTestZip(t *testing.T, entries []struct {
	name string
	body string
	mode os.FileMode
}) *zip.Reader {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, e := range entries {
		hdr := &zip.FileHeader{Name: e.name, Method: zip.Deflate}
		if e.mode != 0 {
			hdr.SetMode(e.mode)
		}
		w, err := zw.CreateHeader(hdr)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(e.body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	zr, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatal(err)
	}
	return zr
}

func skipSymlinkIfUnprivileged(t *testing.T, err error) {
	t.Helper()
	if err == nil {
		return
	}
	if runtime.GOOS == "windows" && strings.Contains(strings.ToLower(err.Error()), "privilege") {
		t.Skipf("symlink creation requires elevated privilege on Windows: %v", err)
	}
	t.Fatalf("os.Symlink failed: %v", err)
}

func TestResolveSafeChildPathRejectsUnsafeInputs(t *testing.T) {
	root := t.TempDir()
	cases := []string{
		"../evil.txt",
		"mods/../../evil.txt",
		"/etc/passwd",
		"\\Windows\\System32\\cmd.exe",
		"C:\\evil.txt",
		"mods/file.jar:stream",
		"mods/bad\x00.jar",
		"mods/evil.exe",
		"mods/run.sh",
		"mods/start.bat",
	}
	for _, raw := range cases {
		if got, err := resolveSafeChildPath(root, raw); err == nil {
			t.Fatalf("resolveSafeChildPath(%q) succeeded with %q, want error", raw, got)
		}
	}
}

func TestExtractArchiveBlocksZipSlipAndTraversal(t *testing.T) {
	cases := []struct {
		name  string
		entry string
	}{
		{"zip_slip", "../outside.txt"},
		{"nested_traversal", "mods/../../outside.txt"},
		{"abs_unix", "/etc/evil.txt"},
		{"abs_windows", "C:/evil.txt"},
		{"ntfs_ads", "mods/a.jar:ads"},
		{"blocked_ext_with_traversal", "../../evil.exe"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dest := t.TempDir()
			zr := buildSecurityTestZip(t, []struct {
				name string
				body string
				mode os.FileMode
			}{{name: tc.entry, body: "pwn"}})
			if _, err := extractArchiveEntries(zr, dest, nil, false); err == nil {
				t.Fatalf("expected error for malicious entry %q", tc.entry)
			}
		})
	}
}

func TestExtractArchiveSkipsZipSymlinkEntries(t *testing.T) {
	dest := t.TempDir()
	zr := buildSecurityTestZip(t, []struct {
		name string
		body string
		mode os.FileMode
	}{
		{name: "mods/link.jar", body: "/etc/passwd", mode: os.ModeSymlink | 0o777},
		{name: "mods/safe.jar", body: "ok"},
	})
	applied, err := extractArchiveEntries(zr, dest, nil, false)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if applied != 1 {
		t.Fatalf("applied = %d, want 1", applied)
	}
	if _, err := os.Lstat(filepath.Join(dest, "mods", "link.jar")); !os.IsNotExist(err) {
		t.Fatalf("symlink entry should never be extracted")
	}
}

func TestExtractArchiveBlocksSymlinkEscapesInDest(t *testing.T) {
	t.Run("symlink_dir", func(t *testing.T) {
		dest := t.TempDir()
		outside := t.TempDir()
		skipSymlinkIfUnprivileged(t, os.Symlink(outside, filepath.Join(dest, "mods")))

		zr := buildSecurityTestZip(t, []struct {
			name string
			body string
			mode os.FileMode
		}{{name: "mods/escape.jar", body: "pwn"}})
		if _, err := extractArchiveEntries(zr, dest, nil, false); err == nil {
			t.Fatal("expected symlink directory escape to fail")
		}
		if _, err := os.Stat(filepath.Join(outside, "escape.jar")); !os.IsNotExist(err) {
			t.Fatal("file was written outside server dir via symlink dir!")
		}
	})

	t.Run("nested_symlink_dir", func(t *testing.T) {
		dest := t.TempDir()
		outside := t.TempDir()
		if err := os.MkdirAll(filepath.Join(dest, "config"), 0o755); err != nil {
			t.Fatal(err)
		}
		skipSymlinkIfUnprivileged(t, os.Symlink(outside, filepath.Join(dest, "config", "sub")))

		zr := buildSecurityTestZip(t, []struct {
			name string
			body string
			mode os.FileMode
		}{{name: "config/sub/pwn.toml", body: "pwn"}})
		if _, err := extractArchiveEntries(zr, dest, nil, false); err == nil {
			t.Fatal("expected nested symlink directory escape to fail")
		}
	})

	t.Run("symlink_target_file", func(t *testing.T) {
		dest := t.TempDir()
		outside := t.TempDir()
		secret := filepath.Join(outside, "secret.txt")
		if err := os.WriteFile(secret, []byte("keep-me"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(dest, "mods"), 0o755); err != nil {
			t.Fatal(err)
		}
		skipSymlinkIfUnprivileged(t, os.Symlink(secret, filepath.Join(dest, "mods", "x.jar")))

		zr := buildSecurityTestZip(t, []struct {
			name string
			body string
			mode os.FileMode
		}{{name: "mods/x.jar", body: "overwritten"}})
		if _, err := extractArchiveEntries(zr, dest, nil, false); err == nil {
			t.Fatal("expected symlink target overwrite to fail")
		}
		got, _ := os.ReadFile(secret)
		if string(got) != "keep-me" {
			t.Fatalf("external file overwritten: %q", got)
		}
	})

	t.Run("dangling_protected_cfg_symlink", func(t *testing.T) {
		dest := t.TempDir()
		outside := t.TempDir()
		target := filepath.Join(outside, "created.txt")
		skipSymlinkIfUnprivileged(t, os.Symlink(target, filepath.Join(dest, "eula.txt")))

		zr := buildSecurityTestZip(t, []struct {
			name string
			body string
			mode os.FileMode
		}{{name: "eula.txt", body: "eula=true\n"}})
		if _, err := extractArchiveEntries(zr, dest, nil, false); err == nil {
			t.Fatal("expected dangling symlink at eula.txt to fail")
		}
		if _, err := os.Stat(target); !os.IsNotExist(err) {
			t.Fatal("dangling symlink target was created outside server dir!")
		}
	})
}

func TestExtractArchiveConcurrentSymlinkSwapNeverEscapes(t *testing.T) {
	dest := t.TempDir()
	outside := t.TempDir()
	outsideFile := filepath.Join(outside, "canary.txt")
	if err := os.WriteFile(outsideFile, []byte("intact"), 0o644); err != nil {
		t.Fatal(err)
	}
	modsDir := filepath.Join(dest, "mods")
	if err := os.MkdirAll(modsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	testLink := filepath.Join(dest, ".probe_link")
	skipSymlinkIfUnprivileged(t, os.Symlink(outside, testLink))
	_ = os.Remove(testLink)

	zr := buildSecurityTestZip(t, []struct {
		name string
		body string
		mode os.FileMode
	}{
		{name: "mods/a.jar", body: "aaaa"},
		{name: "mods/b.jar", body: "bbbb"},
		{name: "mods/c.jar", body: "cccc"},
	})

	stop := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		target := filepath.Join(modsDir, "a.jar")
		for {
			select {
			case <-stop:
				return
			default:
				_ = os.Remove(target)
				_ = os.Symlink(outsideFile, target)
				_ = os.Remove(target)
			}
		}
	}()

	for i := 0; i < 40; i++ {
		_, _ = extractArchiveEntries(zr, dest, nil, false)
	}
	close(stop)
	wg.Wait()

	got, err := os.ReadFile(outsideFile)
	if err != nil || string(got) != "intact" {
		t.Fatalf("external canary file corrupted during race: %q err=%v", got, err)
	}
}
