// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Manuel Guia (Th3Monarch) <craftdeckv4@gmail.com>

package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/connect"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/core"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/media"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/model"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/runner"
)

func newTestApp(t *testing.T) (*App, string) {
	t.Helper()
	cfgDir := t.TempDir()
	eng, err := core.New(context.Background(), core.Config{
		DataDir:    cfgDir,
		ServersDir: t.TempDir(),
		OwnerApp:   "desktop",
	})
	if err != nil {
		t.Fatalf("core.New: %v", err)
	}
	ms := media.NewStore(filepath.Join(cfgDir, "media"))
	cs := connect.NewService(connect.Hooks{})
	return &App{
		engine:    eng,
		store:     eng.Store(),
		settings:  eng.Settings(),
		media:     ms,
		runner:    eng.Runner(),
		connect:   cs,
		activeOps: make(map[string]bool),
	}, cfgDir
}

func TestDesktopUsesSingleCoreEngineInstance(t *testing.T) {
	a, _ := newTestApp(t)
	if a.engine == nil {
		t.Fatal("expected non-nil Core Engine")
	}
	if a.store != a.engine.Store() {
		t.Fatal("Desktop store does not match Engine.Store()")
	}
	if a.settings != a.engine.Settings() {
		t.Fatal("Desktop settings does not match Engine.Settings()")
	}
	if a.runner != a.engine.Runner() {
		t.Fatal("Desktop runner does not match Engine.Runner()")
	}
}

func TestConnectBackendGating(t *testing.T) {
	a, _ := newTestApp(t)

	// Disabled (default).
	t.Setenv("CRAFTDECK_ENABLE_CONNECT", "")
	if a.isConnectEnabled() {
		t.Fatal("expected Connect disabled")
	}
	if st := a.GetConnectStatus("s1"); st.State != "disabled" || st.Active {
		t.Fatalf("GetConnectStatus when disabled = %+v", st)
	}
	if st := a.StopServerConnect("s1"); st.State != "disabled" {
		t.Fatalf("StopServerConnect when disabled = %+v", st)
	}
	if st := a.ConfirmConnectExternalJoin("s1", "java"); st.State != "disabled" {
		t.Fatalf("ConfirmConnectExternalJoin when disabled = %+v", st)
	}
	if m := a.GetConnectCompatibilityMatrix(); m != nil {
		t.Fatalf("expected nil matrix when disabled, got %d entries", len(m))
	}
	if _, err := a.DiagnoseConnect("s1", ""); !errors.Is(err, errConnectDisabled) {
		t.Fatalf("DiagnoseConnect err = %v, want errConnectDisabled", err)
	}
	if _, err := a.ShareServerConnect(model.ConnectShareRequest{ServerID: "s1"}); !errors.Is(err, errConnectDisabled) {
		t.Fatalf("ShareServerConnect err = %v, want errConnectDisabled", err)
	}
	if _, err := a.SaveConnectConfig("s1", connect.DefaultConfig()); !errors.Is(err, errConnectDisabled) {
		t.Fatalf("SaveConnectConfig err = %v, want errConnectDisabled", err)
	}
	if _, err := a.InstallConnectCompatPlugin("s1", "geyser"); !errors.Is(err, errConnectDisabled) {
		t.Fatalf("InstallConnectCompatPlugin err = %v, want errConnectDisabled", err)
	}
	if _, err := a.ProvisionConnectRelay("s1", "1.2.3.4", 7000); !errors.Is(err, errConnectDisabled) {
		t.Fatalf("ProvisionConnectRelay err = %v, want errConnectDisabled", err)
	}
	if _, err := a.VerifyConnectRelayBinary("s1", "frpc"); !errors.Is(err, errConnectDisabled) {
		t.Fatalf("VerifyConnectRelayBinary err = %v, want errConnectDisabled", err)
	}
	if _, err := a.DownloadOfficialFRPBinary(); !errors.Is(err, errConnectDisabled) {
		t.Fatalf("DownloadOfficialFRPBinary err = %v, want errConnectDisabled", err)
	}
	if _, err := a.AnalyzeConnectPilotCSV("h,m\n"); !errors.Is(err, errConnectDisabled) {
		t.Fatalf("AnalyzeConnectPilotCSV err = %v, want errConnectDisabled", err)
	}

	// Enabled.
	t.Setenv("CRAFTDECK_ENABLE_CONNECT", "1")
	if !a.isConnectEnabled() {
		t.Fatal("expected Connect enabled")
	}
	if m := a.GetConnectCompatibilityMatrix(); len(m) == 0 {
		t.Fatal("expected non-empty compatibility matrix when enabled")
	}
}

func TestAcceptServerEULAAndStartGate(t *testing.T) {
	a, _ := newTestApp(t)
	srvDir := t.TempDir()
	inst, err := a.store.Add(model.ServerInstance{
		Name:       "EulaSrv",
		Dir:        srvDir,
		Type:       model.TypePaperMC,
		MCVersion:  "1.21.4",
		LaunchMode: model.LaunchModeJar,
		JarFile:    "server.jar",
		Port:       25565,
		MemoryMB:   1024,
	})
	if err != nil {
		t.Fatal(err)
	}

	if err := a.StartServer(inst.ID); !errors.Is(err, runner.ErrEULANotAccepted) {
		t.Fatalf("expected ErrEULANotAccepted, got %v", err)
	}
	if err := a.AcceptServerEULA(inst.ID); err != nil {
		t.Fatalf("AcceptServerEULA failed: %v", err)
	}
	ok, err := runner.IsEULAAccepted(srvDir)
	if err != nil || !ok {
		t.Fatalf("expected EULA accepted after AcceptServerEULA: ok=%v err=%v", ok, err)
	}
}

func TestDeleteServerSafeDirValidationAndCleanup(t *testing.T) {
	a, _ := newTestApp(t)
	rootDir := t.TempDir()
	sharedDir := filepath.Join(rootDir, "shared")
	_ = os.MkdirAll(sharedDir, 0o755)
	_ = os.WriteFile(filepath.Join(sharedDir, "world.dat"), []byte("keep"), 0o644)

	s1, err := a.store.Add(model.ServerInstance{Name: "S1", Dir: sharedDir, Type: model.TypePaperMC, MCVersion: "1.21.4", Port: 25565})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.store.Add(model.ServerInstance{Name: "S2", Dir: sharedDir, Type: model.TypePaperMC, MCVersion: "1.21.4", Port: 25566}); err != nil {
		t.Fatal(err)
	}
	// Shared dir must be rejected without deleting DB record or folder.
	if err := a.DeleteServer(s1.ID, true); err == nil {
		t.Fatal("expected deleting shared dir to fail")
	}
	if _, ok := a.store.Get(s1.ID); !ok {
		t.Fatal("server record must remain intact when dir validation fails")
	}

	// Root & home validation checks.
	fsRoot := "/"
	if runtime.GOOS == "windows" {
		fsRoot = `C:\`
	}
	if _, err := validateSafeDeleteDir(model.ServerInstance{ID: "r", Dir: fsRoot}, nil, "", ""); err == nil {
		t.Fatal("expected filesystem root deletion to be blocked")
	}
	if home, herr := os.UserHomeDir(); herr == nil && home != "" {
		if _, err := validateSafeDeleteDir(model.ServerInstance{ID: "h", Dir: home}, nil, "", ""); err == nil {
			t.Fatal("expected home dir deletion to be blocked")
		}
	}

	// Symlink server dir must be rejected.
	outside := t.TempDir()
	symSrv := filepath.Join(rootDir, "sym_srv")
	if err := os.Symlink(outside, symSrv); err == nil {
		if _, verr := validateSafeDeleteDir(model.ServerInstance{ID: "sym", Dir: symSrv}, nil, "", ""); verr == nil {
			t.Fatal("expected symlink server dir deletion to be blocked")
		}
	} else if runtime.GOOS != "windows" || !strings.Contains(strings.ToLower(err.Error()), "privilege") {
		t.Fatal(err)
	}

	// Normal standalone deletion removes folder and record cleanly.
	loneDir := filepath.Join(rootDir, "lone")
	_ = os.MkdirAll(loneDir, 0o755)
	_ = os.WriteFile(filepath.Join(loneDir, "server.properties"), []byte("motd=bye\n"), 0o644)
	s3, err := a.store.Add(model.ServerInstance{Name: "S3", Dir: loneDir, Type: model.TypePaperMC, MCVersion: "1.21.4", Port: 25567})
	if err != nil {
		t.Fatal(err)
	}
	if err := a.DeleteServer(s3.ID, true); err != nil {
		t.Fatalf("DeleteServer failed: %v", err)
	}
	if _, ok := a.store.Get(s3.ID); ok {
		t.Fatal("expected S3 record deleted")
	}
	if _, err := os.Stat(loneDir); !os.IsNotExist(err) {
		t.Fatal("expected loneDir deleted")
	}
}

func TestUpdateServerConfigRejectsUnsafeCustomArgs(t *testing.T) {
	a, _ := newTestApp(t)
	inst, err := a.store.Add(model.ServerInstance{Name: "Cfg", Dir: t.TempDir(), Type: model.TypePaperMC, MCVersion: "1.21.4", Port: 25565})
	if err != nil {
		t.Fatal(err)
	}
	bad := inst
	bad.JvmPreset = "custom"
	bad.CustomArgs = "-XX:OnError=calc.exe"
	if _, err := a.UpdateServerConfig(bad); err == nil {
		t.Fatal("expected unsafe CustomArgs to be rejected")
	}

	good := inst
	good.JvmPreset = "custom"
	good.CustomArgs = "-Xmx4G -XX:+UseG1GC"
	updated, err := a.UpdateServerConfig(good)
	if err != nil {
		t.Fatalf("expected valid CustomArgs to succeed, got %v", err)
	}
	if updated.CustomArgs != "-Xmx4G -XX:+UseG1GC" {
		t.Fatalf("unexpected CustomArgs: %q", updated.CustomArgs)
	}
}

func TestAnalyzeServerDiagnosticsContract(t *testing.T) {
	a, _ := newTestApp(t)
	if got := a.AnalyzeServerDiagnostics("does-not-exist"); len(got) != 0 {
		t.Fatalf("expected empty diagnostics for missing server, got %+v", got)
	}

	srvDir := t.TempDir()
	crashDir := filepath.Join(srvDir, "crash-reports")
	if err := os.MkdirAll(crashDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(crashDir, "crash-2026-01-01_00.00.00-server.txt"), []byte("failed to bind to port 25565\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	inst, err := a.store.Add(model.ServerInstance{
		Name:      "DiagSrv",
		Dir:       srvDir,
		Type:      model.TypePaperMC,
		MCVersion: "1.21.4",
		Port:      25565,
	})
	if err != nil {
		t.Fatal(err)
	}

	issues := a.AnalyzeServerDiagnostics(inst.ID)
	found := false
	for _, iss := range issues {
		if iss.ID == "port_in_use" {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected port_in_use issue, got %+v", issues)
	}
}

func TestGetSystemInfoContract(t *testing.T) {
	a, _ := newTestApp(t)
	info := a.GetSystemInfo()
	if info.TotalRAMMB <= 0 || info.RecommendedMaxMB <= 0 {
		t.Fatalf("expected positive RAM values, got %+v", info)
	}
	if info.DefaultBaseDir == "" || info.Platform == "" || info.AppVersion == "" {
		t.Fatalf("expected populated metadata in SystemInfo, got %+v", info)
	}
}
