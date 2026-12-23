// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Manuel Guia (Th3Monarch) <craftdeckv4@gmail.com>

package runner

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/model"
)

func TestEULARequiredAndExplicitAcceptance(t *testing.T) {
	t.Run("missing_eula_does_not_start_or_create_file", func(t *testing.T) {
		dir := t.TempDir()
		mgr := NewManager(EventCallbacks{})
		inst := model.ServerInstance{ID: "s1", Name: "Test", Dir: dir, JarFile: "server.jar", LaunchMode: model.LaunchModeJar}
		err := mgr.Start(inst)
		if !errors.Is(err, ErrEULANotAccepted) {
			t.Fatalf("expected ErrEULANotAccepted, got %v", err)
		}
		if _, statErr := os.Stat(filepath.Join(dir, "eula.txt")); !os.IsNotExist(statErr) {
			t.Fatal("eula.txt must NOT be auto-created on start")
		}
	})

	t.Run("eula_false_does_not_start_or_change", func(t *testing.T) {
		dir := t.TempDir()
		eulaPath := filepath.Join(dir, "eula.txt")
		orig := "# Minecraft EULA\neula=false\n"
		if err := os.WriteFile(eulaPath, []byte(orig), 0o644); err != nil {
			t.Fatal(err)
		}
		mgr := NewManager(EventCallbacks{})
		inst := model.ServerInstance{ID: "s2", Name: "Test", Dir: dir, JarFile: "server.jar", LaunchMode: model.LaunchModeJar}
		err := mgr.Start(inst)
		if !errors.Is(err, ErrEULANotAccepted) {
			t.Fatalf("expected ErrEULANotAccepted, got %v", err)
		}
		got, _ := os.ReadFile(eulaPath)
		if string(got) != orig {
			t.Fatalf("eula.txt was unexpectedly modified: %q", got)
		}
	})

	t.Run("commented_eula_true_rejected", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "eula.txt"), []byte("# eula=true\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		ok, err := IsEULAAccepted(dir)
		if err != nil || ok {
			t.Fatalf("commented eula=true must not be accepted: ok=%v err=%v", ok, err)
		}
	})

	t.Run("last_assignment_wins", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "eula.txt"), []byte("eula=true\neula=false\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		ok, err := IsEULAAccepted(dir)
		if err != nil || ok {
			t.Fatalf("expected false when later line sets eula=false: ok=%v err=%v", ok, err)
		}
	})

	t.Run("existing_eula_true_preserved", func(t *testing.T) {
		dir := t.TempDir()
		eulaPath := filepath.Join(dir, "eula.txt")
		orig := "# Custom comment\neula=true\n"
		if err := os.WriteFile(eulaPath, []byte(orig), 0o644); err != nil {
			t.Fatal(err)
		}
		ok, err := IsEULAAccepted(dir)
		if err != nil || !ok {
			t.Fatalf("expected true, got ok=%v err=%v", ok, err)
		}
		got, _ := os.ReadFile(eulaPath)
		if string(got) != orig {
			t.Fatalf("existing eula=true file modified: %q", got)
		}
	})

	t.Run("explicit_write_accepts_eula", func(t *testing.T) {
		dir := t.TempDir()
		if err := WriteEULAAccepted(dir); err != nil {
			t.Fatalf("WriteEULAAccepted failed: %v", err)
		}
		ok, err := IsEULAAccepted(dir)
		if err != nil || !ok {
			t.Fatalf("expected true after WriteEULAAccepted: ok=%v err=%v", ok, err)
		}
	})

	t.Run("symlink_eula_rejected", func(t *testing.T) {
		dir := t.TempDir()
		outside := t.TempDir()
		extFile := filepath.Join(outside, "eula.txt")
		if err := os.WriteFile(extFile, []byte("eula=true\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(extFile, filepath.Join(dir, "eula.txt")); err != nil {
			if runtime.GOOS == "windows" && strings.Contains(strings.ToLower(err.Error()), "privilege") {
				t.Skipf("symlink requires privilege on Windows: %v", err)
			}
			t.Fatal(err)
		}
		if _, err := IsEULAAccepted(dir); err == nil {
			t.Fatal("expected symlink eula.txt to be rejected")
		}
		if err := WriteEULAAccepted(dir); err == nil {
			t.Fatal("expected WriteEULAAccepted to reject symlink eula.txt")
		}
	})
}
