// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Manuel Guia (Th3Monarch) <craftdeckv4@gmail.com>

package craftdeck_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/Th3Monarch/CraftDeck-V4/v4/pkg/craftdeck"
)

type captureLogger struct {
	mu   sync.Mutex
	logs []string
}

func (l *captureLogger) add(level, format string, args ...any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.logs = append(l.logs, level+": "+fmt.Sprintf(format, args...))
}
func (l *captureLogger) Debugf(f string, a ...any) { l.add("DEBUG", f, a...) }
func (l *captureLogger) Infof(f string, a ...any)  { l.add("INFO", f, a...) }
func (l *captureLogger) Warnf(f string, a ...any)  { l.add("WARN", f, a...) }
func (l *captureLogger) Errorf(f string, a ...any) { l.add("ERROR", f, a...) }
func (l *captureLogger) count() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.logs)
}

func TestCoreReadOnlyLifecycleAndLogger(t *testing.T) {
	dataDir := t.TempDir()
	serversDir := t.TempDir()
	srv1Dir := filepath.Join(serversDir, "survival")
	srv2Dir := filepath.Join(serversDir, "creative")
	srv3Dir := filepath.Join(serversDir, "orphan")
	for _, d := range []string{
		filepath.Join(srv1Dir, "crash-reports"),
		srv2Dir,
		srv3Dir,
	} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	crashPath := filepath.Join(srv1Dir, "crash-reports", "crash-2026-01-01_00.00.00-server.txt")
	if err := os.WriteFile(crashPath, []byte("java.net.BindException: Address already in use\nfailed to bind to port 25565\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	instancesJSON := []byte(`{
  "version": 5,
  "instances": [
    {
      "id": "srv-1",
      "profileId": "prof-a",
      "name": "Survival",
      "dir": "` + filepath.ToSlash(srv1Dir) + `",
      "type": "papermc",
      "mcVersion": "1.21.4",
      "build": "100",
      "launchMode": "jar",
      "jarFile": "server.jar",
      "port": 25565,
      "memoryMB": 4096,
      "jvmPreset": "aikar",
      "tags": ["smp"],
      "createdAt": "2026-01-01T00:00:00Z"
    },
    {
      "id": "srv-2",
      "profileId": "prof-b",
      "name": "Creative",
      "dir": "` + filepath.ToSlash(srv2Dir) + `",
      "type": "vanilla",
      "mcVersion": "1.21.4",
      "launchMode": "jar",
      "jarFile": "server.jar",
      "port": 25566,
      "memoryMB": 2048,
      "jvmPreset": "default",
      "createdAt": "2026-01-02T00:00:00Z"
    },
    {
      "id": "srv-3",
      "name": "Orphan",
      "dir": "` + filepath.ToSlash(srv3Dir) + `",
      "type": "fabric",
      "mcVersion": "1.21.4",
      "launchMode": "jar",
      "jarFile": "server.jar",
      "port": 25567,
      "memoryMB": 2048,
      "jvmPreset": "default",
      "createdAt": "2026-01-03T00:00:00Z"
    }
  ]
}`)
	settingsJSON := []byte(`{
  "schemaVersion": 8,
  "language": "es",
  "theme": "emerald",
  "activeProfileId": "prof-a",
  "profiles": [
    {
      "id": "prof-a",
      "name": "Principal",
      "avatar": "nb_cube3d",
      "accentColor": "#22c55e",
      "isOwner": true,
      "createdAt": "2026-01-01T00:00:00Z",
      "prefs": { "language": "es", "theme": "emerald" }
    },
    {
      "id": "prof-b",
      "name": "Secundario",
      "avatar": "nb_forest",
      "accentColor": "#3b82f6",
      "createdAt": "2026-01-02T00:00:00Z",
      "prefs": { "language": "es", "theme": "emerald" }
    }
  ]
}`)

	instancesPath := filepath.Join(dataDir, "instances.json")
	settingsPath := filepath.Join(dataDir, "settings.json")
	if err := os.WriteFile(instancesPath, instancesJSON, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(settingsPath, settingsJSON, 0o600); err != nil {
		t.Fatal(err)
	}

	logger := &captureLogger{}
	ctx := context.Background()
	app, err := craftdeck.New(ctx, craftdeck.Options{
		DataDir:    dataDir,
		ServersDir: serversDir,
		Logger:     logger,
		Events: craftdeck.EventHandlerFunc(func(_ context.Context, _ craftdeck.Event) {
			panic("boom")
		}),
	})
	if err != nil {
		t.Fatalf("craftdeck.New: %v", err)
	}
	defer func() { _ = app.Close(context.Background()) }()

	list, err := app.Servers().List(ctx)
	if err != nil || len(list) != 2 {
		t.Fatalf("List len = %d, err=%v (want 2)", len(list), err)
	}
	all, err := app.Servers().ListAll(ctx)
	if err != nil || len(all) != 3 {
		t.Fatalf("ListAll len = %d, err=%v (want 3)", len(all), err)
	}
	if _, err := app.Servers().Get(ctx, "missing"); !errors.Is(err, craftdeck.ErrNotFound) {
		t.Fatalf("Get missing err = %v, want ErrNotFound", err)
	}
	st, err := app.Servers().Status(ctx, "srv-1")
	if err != nil || st.Ownership != craftdeck.OwnerStopped || st.Running {
		t.Fatalf("unexpected status: %+v err=%v", st, err)
	}
	issues, err := app.Diagnostics().AnalyzeServer(ctx, "srv-1")
	if err != nil {
		t.Fatalf("AnalyzeServer: %v", err)
	}
	foundPort := false
	for _, iss := range issues {
		if iss.ID == "port_in_use" {
			foundPort = true
			break
		}
	}
	if !foundPort {
		t.Fatalf("expected port_in_use diagnostic, got %+v", issues)
	}

	// Opening and querying Core must never mutate user persistence files.
	if afterInst, _ := os.ReadFile(instancesPath); !bytes.Equal(instancesJSON, afterInst) {
		t.Fatal("instances.json mutated")
	}
	if afterSet, _ := os.ReadFile(settingsPath); !bytes.Equal(settingsJSON, afterSet) {
		t.Fatal("settings.json mutated")
	}

	// Canceled context
	cctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := app.Servers().List(cctx); !errors.Is(err, craftdeck.ErrOperationCanceled) || !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled List err = %v", err)
	}

	// Close idempotency + ErrClosed
	if err := app.Close(ctx); err != nil {
		t.Fatalf("first Close: %v", err)
	}
	if err := app.Close(ctx); err != nil {
		t.Fatalf("second Close: %v", err)
	}
	if _, err := app.Servers().List(ctx); !errors.Is(err, craftdeck.ErrClosed) {
		t.Fatalf("List after Close err = %v, want ErrClosed", err)
	}
	if logger.count() == 0 {
		t.Fatal("expected Logger to receive lifecycle log messages")
	}
}

func TestCoreRejectsFileAsDataDirAndCorruptSettings(t *testing.T) {
	fileAsDir := filepath.Join(t.TempDir(), "not-a-dir.txt")
	if err := os.WriteFile(fileAsDir, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := craftdeck.New(context.Background(), craftdeck.Options{
		DataDir:    fileAsDir,
		ServersDir: t.TempDir(),
	}); !errors.Is(err, craftdeck.ErrInvalidPath) {
		t.Fatalf("expected ErrInvalidPath for file DataDir, got %v", err)
	}

	corruptDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(corruptDir, "settings.json"), []byte("{bad"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := craftdeck.New(context.Background(), craftdeck.Options{
		DataDir:    corruptDir,
		ServersDir: t.TempDir(),
	}); err == nil {
		t.Fatal("expected error for corrupt settings.json")
	}
}

func TestCoreReadOnlyDoesNotMigrateOrBackupOldSchemas(t *testing.T) {
	dataDir := t.TempDir()
	oldInst := []byte(`{"version":4,"instances":[]}`)
	oldSet := []byte(`{"schemaVersion":7,"language":"en","theme":"emerald"}`)
	instPath := filepath.Join(dataDir, "instances.json")
	setPath := filepath.Join(dataDir, "settings.json")
	if err := os.WriteFile(instPath, oldInst, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(setPath, oldSet, 0o600); err != nil {
		t.Fatal(err)
	}

	app, err := craftdeck.New(context.Background(), craftdeck.Options{
		DataDir:    dataDir,
		ServersDir: t.TempDir(),
	})
	if err != nil {
		t.Fatalf("craftdeck.New: %v", err)
	}
	_ = app.Close(context.Background())

	if got, _ := os.ReadFile(instPath); !bytes.Equal(oldInst, got) {
		t.Fatal("instances.json was mutated during read-only New")
	}
	if got, _ := os.ReadFile(setPath); !bytes.Equal(oldSet, got) {
		t.Fatal("settings.json was mutated during read-only New")
	}
	for _, bak := range []string{instPath + ".v4.bak", setPath + ".v7.bak", instPath + ".lock", setPath + ".lock"} {
		if _, err := os.Stat(bak); !os.IsNotExist(err) {
			t.Fatalf("unexpected sidecar file created during read-only New: %s", bak)
		}
	}
}

func TestTwoCoreInstancesObserveDiskUpdates(t *testing.T) {
	dataDir := t.TempDir()
	serversDir := t.TempDir()
	instPath := filepath.Join(dataDir, "instances.json")
	initial := map[string]any{
		"version": 5,
		"instances": []map[string]any{
			{
				"id": "s1", "name": "One", "dir": filepath.ToSlash(filepath.Join(serversDir, "s1")),
				"type": "papermc", "mcVersion": "1.21.4", "launchMode": "jar", "jarFile": "server.jar",
				"port": 25565, "memoryMB": 2048, "jvmPreset": "default", "createdAt": "2026-01-01T00:00:00Z",
			},
		},
	}
	raw, _ := json.MarshalIndent(initial, "", "  ")
	if err := os.WriteFile(instPath, raw, 0o600); err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	appA, err := craftdeck.New(ctx, craftdeck.Options{DataDir: dataDir, ServersDir: serversDir})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = appA.Close(ctx) }()

	appB, err := craftdeck.New(ctx, craftdeck.Options{DataDir: dataDir, ServersDir: serversDir})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = appB.Close(ctx) }()

	initial["instances"] = append(initial["instances"].([]map[string]any), map[string]any{
		"id": "s2", "name": "Two", "dir": filepath.ToSlash(filepath.Join(serversDir, "s2")),
		"type": "vanilla", "mcVersion": "1.21.4", "launchMode": "jar", "jarFile": "server.jar",
		"port": 25566, "memoryMB": 2048, "jvmPreset": "default", "createdAt": "2026-01-02T00:00:00Z",
	})
	updated, _ := json.MarshalIndent(initial, "", "  ")
	if err := os.WriteFile(instPath, updated, 0o600); err != nil {
		t.Fatal(err)
	}

	gotB, err := appB.Servers().ListAll(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(gotB) != 2 {
		t.Fatalf("appB.ListAll len = %d, want 2 after disk update", len(gotB))
	}
}

func TestPublicCoreHasNoDesktopOrUpdaterDependencies(t *testing.T) {
	cmd := exec.Command("go", "list", "-deps", ".")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go list -deps . failed: %v\n%s", err, string(out))
	}
	forbidden := []string{
		"github.com/wailsapp/wails",
		"/internal/tray",
		"/internal/updater",
		"/internal/backup",
		"/internal/downloader",
		"/internal/serverfiles",
		"github.com/godbus/dbus",
	}
	for _, line := range strings.Split(string(out), "\n") {
		dep := strings.TrimSpace(line)
		for _, f := range forbidden {
			if strings.Contains(dep, f) {
				t.Fatalf("public Core depends on forbidden package %q: %s", f, dep)
			}
		}
	}
}
