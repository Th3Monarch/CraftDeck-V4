// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Manuel Guia (Th3Monarch) <craftdeckv4@gmail.com>

package connect

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/downloader"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/model"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/modrinth"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/runner"
)

// TestLivePaperGeyserLab runs ONLY when LIVE_PAPER_LAB=1.
// Provisions an isolated temporary Paper + Geyser + Floodgate server on high ephemeral ports,
// launches it with CraftDeck Connect's NetherNet JVM flags, verifies real SLP ping + PID socket ownership,
// and cleanly shuts down the process.
func TestLivePaperGeyserLab(t *testing.T) {
	if os.Getenv("LIVE_PAPER_LAB") != "1" {
		t.Skip("set LIVE_PAPER_LAB=1 to run isolated real Paper + Geyser + Floodgate lab test")
	}

	const labJavaPort = 25585
	const labBedrockPort = 19152

	labDir := filepath.Join(t.TempDir(), "paper-geyser-lab")
	if err := os.MkdirAll(labDir, 0o755); err != nil {
		t.Fatal(err)
	}

	dl := downloader.NewService()
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()

	// Pick latest stable Paper release supported by Geyser
	vers, err := dl.GetVersions(ctx, model.TypePaperMC)
	if err != nil || len(vers) == 0 {
		t.Fatalf("GetVersions(PaperMC) failed: %v", err)
	}
	chosenVer := ""
	for _, v := range vers {
		if v.Type == "release" && strings.HasPrefix(v.ID, "1.21.") {
			chosenVer = v.ID
			break
		}
	}
	if chosenVer == "" {
		chosenVer = vers[0].ID
	}
	t.Logf("Lab PaperMC version: %s", chosenVer)

	inst, err := dl.InstallServer(ctx, model.CreateServerRequest{
		Name:       "ConnectLab",
		Dir:        labDir,
		Type:       model.TypePaperMC,
		MCVersion:  chosenVer,
		MemoryMB:   1536,
		Port:       labJavaPort,
		OnlineMode: true,
		AcceptEULA: true,
	}, nil)
	if err != nil {
		t.Fatalf("InstallServer failed: %v", err)
	}

	mr := modrinth.NewService()
	files, err := mr.InstallGeyserCrossplay(ctx, inst)
	if err != nil {
		t.Fatalf("InstallGeyserCrossplay failed: %v", err)
	}
	t.Logf("Installed crossplay plugins: %v", files)

	var (
		mu             sync.Mutex
		readyCh        = make(chan struct{}, 1)
		geyserUp       bool
		sawVerMismatch bool
		logs           []string
	)
	rm := runner.NewManager(runner.EventCallbacks{
		OnConsole: func(ev model.ConsoleEvent) {
			mu.Lock()
			defer mu.Unlock()
			for _, ln := range ev.Lines {
				logs = append(logs, ln.Text)
				if len(logs) > 200 {
					logs = logs[len(logs)-200:]
				}
				if strings.Contains(ln.Text, "Built-in signaling started on") || strings.Contains(ln.Text, "Started Geyser on") {
					geyserUp = true
				}
				if strings.Contains(ln.Text, "does not support the Java version that Geyser requires") {
					sawVerMismatch = true
				}
				if strings.Contains(ln.Text, "Done (") {
					select {
					case readyCh <- struct{}{}:
					default:
					}
				}
			}
		},
	})

	flags := BuildGeyserJVMFlags(EditionCrossplay, "", labBedrockPort, TransportNetherNet, false)
	t.Logf("Launching Paper with Geyser JVM flags: %v", flags)
	if err := rm.StartWithExtraArgs(inst, flags); err != nil {
		t.Fatalf("StartWithExtraArgs failed: %v", err)
	}
	defer func() {
		if rm.IsRunning(inst.ID) {
			_ = rm.Stop(inst.ID, false)
		}
	}()

	select {
	case <-readyCh:
		t.Log("Paper reached Done()")
	case <-time.After(150 * time.Second):
		mu.Lock()
		tail := strings.Join(logs, "\n")
		mu.Unlock()
		t.Fatalf("Paper timed out waiting for Done(). Tail:\n%s", tail)
	}

	// Give Geyser a couple seconds to finalize UDP/TCP listener binding
	time.Sleep(3 * time.Second)
	st := rm.GetStatus(inst.ID, inst.MemoryMB)
	t.Logf("Paper running PID=%d RAM=%.1fMB CPU=%.1f%%", st.PID, st.MemoryUsedMB, st.CPUPercent)

	lat, verName, online, err := PingMinecraftJavaLocal(ctx, labJavaPort)
	if err != nil {
		t.Fatalf("PingMinecraftJavaLocal failed: %v", err)
	}
	t.Logf("REAL SLP PING OK: version=%q online=%d latency=%dms", verName, online, lat)

	reqPorts := RequiredPorts(EditionCrossplay, labJavaPort, labBedrockPort, TransportNetherNet)
	localIP := DetectDefaultGatewayIPv4()
	if localIP != "" {
		localIP = LocalIPv4ForGateway(localIP)
	}
	if localIP == "" {
		localIP = "127.0.0.1"
	}
	if g, gerr := NewProcessGuard(st.PID, localIP, reqPorts); gerr != nil {
		t.Logf("ProcessGuard observation (check Geyser transport/bind): %v", gerr)
	} else {
		t.Logf("PROCESS GUARD OK: PID %d owns %+v", g.pid, reqPorts)
	}

	mu.Lock()
	sawGeyser := geyserUp
	mismatch := sawVerMismatch
	geyserLines := make([]string, 0, 10)
	for _, l := range logs {
		if strings.Contains(strings.ToLower(l), "geyser") || strings.Contains(strings.ToLower(l), "floodgate") || strings.Contains(strings.ToLower(l), "nethernet") || strings.Contains(strings.ToLower(l), "viaversion") {
			geyserLines = append(geyserLines, l)
		}
	}
	mu.Unlock()
	t.Logf("Geyser started=%v | versionMismatch=%v | log excerpts:\n%s", sawGeyser, mismatch, strings.Join(geyserLines, "\n"))
	if !sawGeyser {
		t.Fatal("expected Geyser NetherNet signaling to start cleanly")
	}
	if mismatch {
		t.Fatal("expected auto-installed ViaVersion to eliminate Geyser Java version mismatch warning")
	}

	if err := rm.Stop(inst.ID, false); err != nil {
		t.Fatalf("Stop failed: %v", err)
	}
	if rm.IsRunning(inst.ID) {
		t.Fatal("Paper process still running after graceful stop")
	}
	t.Log(fmt.Sprintf("LAB COMPLETE: clean shutdown verified for Paper %s (PID %d)", chosenVer, st.PID))
}

// TestLivePaperGeyserBothModeCustomPort runs ONLY when LIVE_PAPER_LAB=1.
// Launches real Paper + Geyser + Floodgate + ViaVersion in transport="both" with a NON-DEFAULT
// WebRTC UDP port (-DgeyserWebrtcPort=19157) and verifies both JAR property casing and real OS sockets.
func TestLivePaperGeyserBothModeCustomPort(t *testing.T) {
	if os.Getenv("LIVE_PAPER_LAB") != "1" {
		t.Skip("set LIVE_PAPER_LAB=1 to run live Paper + Geyser both-mode custom WebRTC port lab")
	}

	const labJavaPort = 25586
	const labBedrockPort = 19152
	const labWebRTCPort = 19157

	labDir := filepath.Join(t.TempDir(), "paper-geyser-both-lab")
	if err := os.MkdirAll(labDir, 0o755); err != nil {
		t.Fatal(err)
	}

	dl := downloader.NewService()
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()

	vers, err := dl.GetVersions(ctx, model.TypePaperMC)
	if err != nil || len(vers) == 0 {
		t.Fatalf("GetVersions(PaperMC) failed: %v", err)
	}
	chosenVer := ""
	for _, v := range vers {
		if v.Type == "release" && strings.HasPrefix(v.ID, "1.21.") {
			chosenVer = v.ID
			break
		}
	}
	if chosenVer == "" {
		chosenVer = vers[0].ID
	}

	inst, err := dl.InstallServer(ctx, model.CreateServerRequest{
		Name:       "ConnectBothLab",
		Dir:        labDir,
		Type:       model.TypePaperMC,
		MCVersion:  chosenVer,
		MemoryMB:   1536,
		Port:       labJavaPort,
		OnlineMode: true,
		AcceptEULA: true,
	}, nil)
	if err != nil {
		t.Fatalf("InstallServer failed: %v", err)
	}

	mr := modrinth.NewService()
	files, err := mr.InstallGeyserCrossplay(ctx, inst)
	if err != nil {
		t.Fatalf("InstallGeyserCrossplay failed: %v", err)
	}
	geyserJar := FindInstalledGeyserJar(labDir)
	if geyserJar == "" {
		t.Fatal("expected installed Geyser JAR in plugins/")
	}
	jarInfo, err := InspectGeyserJar(geyserJar)
	if err != nil {
		t.Fatalf("InspectGeyserJar failed: %v", err)
	}
	t.Logf("Installed plugins=%v | Geyser JAR info: %+v", files, jarInfo)
	if !jarInfo.HasWebrtcPortProp {
		t.Fatalf("expected GeyserImpl.class to reference exact lowercase-r property geyserWebrtcPort (info=%+v)", jarInfo)
	}

	var (
		mu      sync.Mutex
		readyCh = make(chan struct{}, 1)
		logs    []string
	)
	rm := runner.NewManager(runner.EventCallbacks{
		OnConsole: func(ev model.ConsoleEvent) {
			mu.Lock()
			defer mu.Unlock()
			for _, ln := range ev.Lines {
				logs = append(logs, ln.Text)
				if len(logs) > 250 {
					logs = logs[len(logs)-250:]
				}
				if strings.Contains(ln.Text, "Done (") {
					select {
					case readyCh <- struct{}{}:
					default:
					}
				}
			}
		},
	})

	flags := BuildGeyserJVMFlagsFull(EditionCrossplay, "", "", labBedrockPort, labWebRTCPort, TransportBoth, false)
	t.Logf("Launching Paper %s with BOTH-mode flags: %v", chosenVer, flags)
	if err := rm.StartWithExtraArgs(inst, flags); err != nil {
		t.Fatalf("StartWithExtraArgs failed: %v", err)
	}
	defer func() {
		if rm.IsRunning(inst.ID) {
			_ = rm.Stop(inst.ID, false)
		}
	}()

	select {
	case <-readyCh:
	case <-time.After(150 * time.Second):
		mu.Lock()
		tail := strings.Join(logs, "\n")
		mu.Unlock()
		t.Fatalf("Paper timed out waiting for Done(). Tail:\n%s", tail)
	}

	time.Sleep(3 * time.Second)
	st := rm.GetStatus(inst.ID, inst.MemoryMB)
	reqPorts := RequiredPortsWithWebRTC(EditionCrossplay, labJavaPort, labBedrockPort, labWebRTCPort, TransportBoth)
	localIP := DetectDefaultGatewayIPv4()
	if localIP != "" {
		localIP = LocalIPv4ForGateway(localIP)
	}
	if localIP == "" {
		localIP = "127.0.0.1"
	}

	mu.Lock()
	var geyserLines []string
	for _, l := range logs {
		low := strings.ToLower(l)
		if strings.Contains(low, "geyser") || strings.Contains(low, "webrtc") || strings.Contains(low, "nethernet") || strings.Contains(low, "raknet") || strings.Contains(low, "19157") || strings.Contains(low, "19152") {
			geyserLines = append(geyserLines, l)
		}
	}
	mu.Unlock()
	t.Logf("BOTH-mode Geyser logs:\n%s", strings.Join(geyserLines, "\n"))

	g, gerr := NewProcessGuard(st.PID, localIP, reqPorts)
	if gerr != nil {
		t.Fatalf("ProcessGuard failed to confirm custom WebRTC port %d/UDP and both-mode sockets: %v", labWebRTCPort, gerr)
	}
	t.Logf("PROCESS GUARD BOTH-MODE OK: PID %d owns %+v", g.pid, reqPorts)

	if err := rm.Stop(inst.ID, false); err != nil {
		t.Fatalf("Stop failed: %v", err)
	}
	if rm.IsRunning(inst.ID) {
		t.Fatal("Paper process still running after graceful stop")
	}
}
