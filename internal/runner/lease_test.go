// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Manuel Guia (Th3Monarch) <craftdeckv4@gmail.com>

package runner

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/model"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/safefs"
)

type fakeInspector struct {
	procs map[int32]ProcessSnapshot
}

func (f fakeInspector) Inspect(pid int32) (ProcessSnapshot, bool) {
	snap, ok := f.procs[pid]
	return snap, ok
}

func TestVerifyProcessIdentity(t *testing.T) {
	cmdline := "java -Xmx2G -jar server.jar nogui"
	hash := sha256Hex(cmdline)
	base := ProcessSnapshot{
		PID:          4242,
		Running:      true,
		CreateTimeMs: 1700000000000,
		Exe:          "/usr/bin/java",
		Cmdline:      cmdline,
	}

	if !VerifyProcessIdentity(base, 1700000000500, "/usr/bin/java", hash) {
		t.Fatal("expected matching identity within tolerance to pass")
	}
	// PID reuse: different creation time.
	if VerifyProcessIdentity(base, 1700000050000, "/usr/bin/java", hash) {
		t.Fatal("expected mismatched CreateTimeMs (PID reuse) to fail")
	}
	// Executable mismatch.
	if VerifyProcessIdentity(base, 1700000000000, "/usr/bin/python3", hash) {
		t.Fatal("expected mismatched exe to fail")
	}
	// Cmdline hash mismatch.
	if VerifyProcessIdentity(base, 1700000000000, "/usr/bin/java", sha256Hex("other")) {
		t.Fatal("expected mismatched cmdline hash to fail")
	}
	// Stopped process.
	stopped := base
	stopped.Running = false
	if VerifyProcessIdentity(stopped, 1700000000000, "/usr/bin/java", hash) {
		t.Fatal("expected stopped process to fail")
	}
}

func TestObserveStatusExternalOrphanedAndStaleLease(t *testing.T) {
	leaseDir := t.TempDir()
	srvDir := t.TempDir()
	canonDir := canonicalServerDir(srvDir)
	cmdline := "java -Xmx2G -jar server.jar nogui"
	createMs := time.Now().Add(-10 * time.Second).UnixMilli()

	snap := ProcessSnapshot{
		PID:            9999,
		Running:        true,
		CreateTimeMs:   createMs,
		Exe:            "/opt/java/bin/java",
		Cmdline:        cmdline,
		CPUPercent:     12.5,
		MemoryRSSBytes: 512 * 1024 * 1024,
	}
	lp := leaseFilePath(leaseDir, "srv-1")
	if err := writeLeaseAtomic(lp, ServerLease{
		SchemaVersion:    LeaseSchemaVersion,
		ServerID:         "srv-1",
		CanonicalDir:     canonDir,
		OwnerApp:         "desktop",
		OwnerPID:         1234,
		JavaPID:          9999,
		JavaCreateTimeMs: createMs,
		JavaExe:          "/opt/java/bin/java",
		CmdlineHash:      sha256Hex(cmdline),
		StartedAt:        time.Now().Add(-10 * time.Second).UTC().Format(time.RFC3339),
	}); err != nil {
		t.Fatal(err)
	}

	mgr := NewManager(EventCallbacks{})
	mgr.SetLeaseConfig(leaseDir, "cli")
	mgr.SetProcessInspector(fakeInspector{procs: map[int32]ProcessSnapshot{9999: snap}})

	// 1. Lock held + verified alive => OwnerExternal.
	fl, err := safefs.TryAcquireFileLock(dirLockPath(leaseDir, canonDir))
	if err != nil {
		t.Fatal(err)
	}
	obs := mgr.ObserveStatus("srv-1", srvDir, 2048)
	if !obs.Running || obs.Ownership != OwnerExternal || obs.OwnerApp != "desktop" || obs.PID != 9999 {
		t.Fatalf("expected OwnerExternal running status, got %+v", obs)
	}

	// 2. Lock released (controller exited) + Java still alive => OwnerOrphaned.
	_ = fl.Unlock()
	obs = mgr.ObserveStatus("srv-1", srvDir, 2048)
	if !obs.Running || obs.Ownership != OwnerOrphaned || obs.OwnerApp != "desktop" {
		t.Fatalf("expected OwnerOrphaned running status, got %+v", obs)
	}

	// 3. Stale lease (PID reused with different CreateTimeMs) => OwnerStopped + lease cleaned up.
	reused := snap
	reused.CreateTimeMs = createMs + 60000
	mgr.SetProcessInspector(fakeInspector{procs: map[int32]ProcessSnapshot{9999: reused}})
	obs = mgr.ObserveStatus("srv-1", srvDir, 2048)
	if obs.Running || obs.Ownership != OwnerStopped {
		t.Fatalf("expected OwnerStopped on stale lease, got %+v", obs)
	}
	if _, err := os.Stat(lp); !os.IsNotExist(err) {
		t.Fatal("expected stale lease file to be removed")
	}
}

func TestTwoManagersPreventDuplicateStart(t *testing.T) {
	leaseDir := t.TempDir()
	srvDir := t.TempDir()
	canonDir := canonicalServerDir(srvDir)

	// Simulate Manager A holding the directory lock for srvDir.
	fl, err := safefs.TryAcquireFileLock(dirLockPath(leaseDir, canonDir))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = fl.Unlock() }()

	mgrB := NewManager(EventCallbacks{})
	mgrB.SetLeaseConfig(leaseDir, "cli")

	err = mgrB.Start(model.ServerInstance{
		ID:         "srv-dup",
		Name:       "Dup",
		Dir:        srvDir,
		Type:       model.TypePaperMC,
		MCVersion:  "1.21.4",
		LaunchMode: model.LaunchModeJar,
		JarFile:    "server.jar",
		Port:       25565,
		MemoryMB:   1024,
	})
	if !errors.Is(err, ErrAlreadyRunning) {
		t.Fatalf("expected ErrAlreadyRunning when dir lock held, got %v", err)
	}
}

func TestStartWithExtraArgsUsesConfiguredRuntimesDir(t *testing.T) {
	javaPath, err := exec.LookPath("java")
	if err != nil {
		t.Skip("no system java on PATH")
	}
	raw, err := os.ReadFile(javaPath)
	if err != nil || len(raw) == 0 {
		t.Skip("could not read system java binary")
	}

	globalHome := t.TempDir()
	t.Setenv("CRAFTDECK_HOME", globalHome)
	globalBin := filepath.Join(globalHome, "runtimes", "temurin-global", "bin")
	if err := os.MkdirAll(globalBin, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(globalBin, filepath.Base(javaPath)), raw, 0o755); err != nil {
		t.Fatal(err)
	}

	isolated := t.TempDir()
	localBin := filepath.Join(isolated, "temurin-local", "bin")
	if err := os.MkdirAll(localBin, 0o755); err != nil {
		t.Fatal(err)
	}
	localExe := filepath.Join(localBin, filepath.Base(javaPath))
	if err := os.WriteFile(localExe, raw, 0o755); err != nil {
		t.Fatal(err)
	}

	mgr := NewManager(EventCallbacks{})
	mgr.SetRuntimesDir(isolated)
	if mgr.RuntimesDir() != isolated {
		t.Fatalf("RuntimesDir = %q, want %q", mgr.RuntimesDir(), isolated)
	}

	res := checkJavaForLaunch("1.21.4", "", mgr.RuntimesDir())
	globalPrefix := strings.ToLower(filepath.Join(globalHome, "runtimes"))
	localPrefix := strings.ToLower(isolated)
	sawLocal := false
	for _, inst := range res.Installations {
		low := strings.ToLower(inst.Path)
		if strings.HasPrefix(low, globalPrefix) {
			t.Fatalf("checkJavaForLaunch leaked runtime from CRAFTDECK_HOME: %s", inst.Path)
		}
		if strings.HasPrefix(low, localPrefix) && inst.IsManaged {
			sawLocal = true
		}
	}
	if !sawLocal {
		t.Fatalf("expected managed runtime from isolated runtimesDir (%s), got %+v", isolated, res.Installations)
	}
}

func TestDifferentServerFoldersIndependentAndSameFolderBlockedAcrossIDs(t *testing.T) {
	leaseDir := t.TempDir()
	dirA := t.TempDir()
	dirB := t.TempDir()
	canonA := canonicalServerDir(dirA)
	cmdline := "java -Xmx2G -jar server.jar nogui"
	createMs := time.Now().Add(-5 * time.Second).UnixMilli()

	snap := ProcessSnapshot{
		PID:          8888,
		Running:      true,
		CreateTimeMs: createMs,
		Exe:          "/opt/java/bin/java",
		Cmdline:      cmdline,
	}
	if err := writeLeaseAtomic(leaseFilePath(leaseDir, "id-a"), ServerLease{
		SchemaVersion:    LeaseSchemaVersion,
		ServerID:         "id-a",
		CanonicalDir:     canonA,
		OwnerApp:         "desktop",
		OwnerPID:         1111,
		JavaPID:          8888,
		JavaCreateTimeMs: createMs,
		JavaExe:          "/opt/java/bin/java",
		CmdlineHash:      sha256Hex(cmdline),
		StartedAt:        time.Now().Add(-5 * time.Second).UTC().Format(time.RFC3339),
	}); err != nil {
		t.Fatal(err)
	}

	flA, err := safefs.TryAcquireFileLock(dirLockPath(leaseDir, canonA))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = flA.Unlock() }()

	mgr := NewManager(EventCallbacks{})
	mgr.SetLeaseConfig(leaseDir, "cli")
	mgr.SetProcessInspector(fakeInspector{procs: map[int32]ProcessSnapshot{8888: snap}})

	// Different folder dirB must stay completely unaffected.
	obsB := mgr.ObserveStatus("id-b", dirB, 2048)
	if obsB.Running || obsB.Ownership != OwnerStopped {
		t.Fatalf("expected dirB stopped/independent, got %+v", obsB)
	}
	flB, err := safefs.TryAcquireFileLock(dirLockPath(leaseDir, canonicalServerDir(dirB)))
	if err != nil {
		t.Fatalf("expected dirB lock to be acquirable: %v", err)
	}
	_ = flB.Unlock()

	// Alias server ID pointing to the same canonical dirA must detect external server and block Start.
	obsAlias := mgr.ObserveStatus("id-a-alias", dirA, 2048)
	if !obsAlias.Running || obsAlias.Ownership != OwnerExternal || obsAlias.PID != 8888 {
		t.Fatalf("expected alias on dirA to detect external PID 8888, got %+v", obsAlias)
	}
	err = mgr.Start(model.ServerInstance{
		ID:         "id-a-alias",
		Name:       "Alias",
		Dir:        dirA,
		Type:       model.TypePaperMC,
		MCVersion:  "1.21.4",
		LaunchMode: model.LaunchModeJar,
		JarFile:    "server.jar",
		Port:       25565,
		MemoryMB:   1024,
	})
	if !errors.Is(err, ErrAlreadyRunning) {
		t.Fatalf("expected ErrAlreadyRunning for alias on dirA, got %v", err)
	}
}

func TestConcurrentStartInSameProcessBlocked(t *testing.T) {
	srvDir := t.TempDir()
	_ = WriteEULAAccepted(srvDir)
	_ = os.WriteFile(srvDir+"/server.jar", []byte("fake"), 0o644)
	mgr := NewManager(EventCallbacks{})
	mgr.SetRuntimesDir(t.TempDir())

	inst := model.ServerInstance{
		ID:         "srv-race",
		Name:       "Race",
		Dir:        srvDir,
		Type:       model.TypePaperMC,
		MCVersion:  "1.21.4",
		LaunchMode: model.LaunchModeJar,
		JarFile:    "server.jar",
		Port:       25565,
		MemoryMB:   1024,
	}

	mgr.mu.Lock()
	mgr.starting[inst.ID] = true
	mgr.mu.Unlock()

	var wg sync.WaitGroup
	errs := make(chan error, 4)
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs <- mgr.Start(inst)
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if !errors.Is(err, ErrAlreadyRunning) {
			t.Fatalf("expected ErrAlreadyRunning for concurrent start, got %v", err)
		}
	}
}
