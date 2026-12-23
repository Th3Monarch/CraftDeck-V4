// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Manuel Guia (Th3Monarch) <craftdeckv4@gmail.com>

// Package core provides the internal UI-neutral composition root shared by both
// CraftDeck Desktop (Wails) and the public pkg/craftdeck Go API facade.
package core

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"

	"github.com/shirou/gopsutil/v4/mem"

	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/buildinfo"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/diagnostics"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/java"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/model"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/paths"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/runner"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/store"
)

// Sentinel errors returned by Engine.
var (
	ErrInvalidPath = errors.New("core: invalid path")
	ErrClosed      = errors.New("core: engine is closed")
)

// Logger receives optional structured logs from Engine.
type Logger interface {
	Debugf(format string, args ...any)
	Infof(format string, args ...any)
	Warnf(format string, args ...any)
	Errorf(format string, args ...any)
}

// Config configures a shared Engine instance.
type Config struct {
	DataDir         string
	ServersDir      string
	OwnerApp        string
	ReadOnly        bool
	RunnerCallbacks runner.EventCallbacks
	Logger          Logger
}

// Engine owns the single Store, SettingsStore, Runner, Java, and Diagnostics
// instances for either Desktop or a headless pkg/craftdeck consumer.
type Engine struct {
	dataDir     string
	serversDir  string
	runtimesDir string
	leaseDir    string
	store       *store.Store
	settings    *store.SettingsStore
	runner      *runner.Manager
	logger      Logger
	closed      atomic.Bool
}

// New constructs a shared Engine rooted at cfg.DataDir (or paths.AppConfigDir()).
// When cfg.ReadOnly is true, no migration write, .bak backup, or .lock file is created.
func New(ctx context.Context, cfg Config) (*Engine, error) {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
	}

	dataDir, err := resolveDir(cfg.DataDir, paths.AppConfigDir, "data directory")
	if err != nil {
		return nil, err
	}
	serversDir, err := resolveDir(cfg.ServersDir, defaultServersDir, "servers directory")
	if err != nil {
		return nil, err
	}

	instancesPath := filepath.Join(dataDir, "instances.json")
	settingsPath := filepath.Join(dataDir, "settings.json")

	var st *store.Store
	if cfg.ReadOnly {
		st, err = store.NewReadOnly(instancesPath)
	} else {
		st, err = store.New(instancesPath)
	}
	if err != nil {
		return nil, err
	}

	ss, err := store.OpenSettingsStore(settingsPath, cfg.ReadOnly)
	if err != nil {
		return nil, err
	}

	ownerApp := strings.TrimSpace(cfg.OwnerApp)
	if ownerApp == "" {
		ownerApp = "core"
	}
	runtimesDir := filepath.Join(dataDir, "runtimes")
	leaseDir := filepath.Join(dataDir, "leases")
	rm := runner.NewManager(cfg.RunnerCallbacks)
	rm.SetLeaseConfig(leaseDir, ownerApp)
	rm.SetRuntimesDir(runtimesDir)

	eng := &Engine{
		dataDir:     dataDir,
		serversDir:  serversDir,
		runtimesDir: runtimesDir,
		leaseDir:    leaseDir,
		store:       st,
		settings:    ss,
		runner:      rm,
		logger:      cfg.Logger,
	}
	if eng.logger != nil {
		eng.logger.Debugf("core engine initialized (dataDir=%s readOnly=%v owner=%s)", dataDir, cfg.ReadOnly, ownerApp)
	}
	return eng, nil
}

// Close stops managed processes owned by this Engine, respecting ctx deadlines.
// Safe to call more than once.
func (e *Engine) Close(ctx context.Context) error {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return err
		}
	}
	if e.closed.Swap(true) {
		return nil
	}
	if e.logger != nil {
		e.logger.Debugf("core engine closing")
	}
	if e.runner != nil {
		return e.runner.StopAllContext(ctx)
	}
	return nil
}

// IsClosed reports whether Close has been called.
func (e *Engine) IsClosed() bool {
	return e.closed.Load()
}

// DataDir returns the resolved CraftDeck configuration/data directory.
func (e *Engine) DataDir() string { return e.dataDir }

// ServersDir returns the resolved default servers directory.
func (e *Engine) ServersDir() string { return e.serversDir }

// RuntimesDir returns the Engine-scoped managed Java runtimes directory.
func (e *Engine) RuntimesDir() string { return e.runtimesDir }

// LeaseDir returns the Engine-scoped cross-process server lease directory.
func (e *Engine) LeaseDir() string { return e.leaseDir }

// Store returns the single server instance store owned by this Engine.
func (e *Engine) Store() *store.Store { return e.store }

// Settings returns the single settings store owned by this Engine.
func (e *Engine) Settings() *store.SettingsStore { return e.settings }

// Runner returns the single process manager owned by this Engine.
func (e *Engine) Runner() *runner.Manager { return e.runner }

// SystemInfo returns host memory limits, build version, platform, and default base folder.
func (e *Engine) SystemInfo() model.SystemInfo {
	totalMB := 8192
	if vm, err := mem.VirtualMemory(); err == nil && vm != nil && vm.Total > 0 {
		totalMB = int(vm.Total / (1024 * 1024))
	}
	recMax := totalMB - 2048
	if recMax < 2048 {
		recMax = totalMB / 2
	}
	if recMax < 1024 {
		recMax = 1024
	}
	if recMax > 32768 {
		recMax = 32768
	}
	return model.SystemInfo{
		AppVersion:       buildinfo.Version,
		TotalRAMMB:       totalMB,
		RecommendedMaxMB: recMax,
		DefaultBaseDir:   e.serversDir,
		Platform:         runtime.GOOS,
	}
}

// DetectJava scans system Java installations plus this Engine's isolated RuntimesDir.
func (e *Engine) DetectJava() []model.JavaInstallation {
	return java.DetectAllIn(e.runtimesDir)
}

// CheckJavaCompatibility checks Java compatibility strictly within this Engine's RuntimesDir.
func (e *Engine) CheckJavaCompatibility(mcVersion, preferredPath string) model.JavaCheckResult {
	return java.CheckCompatibilityIn(mcVersion, preferredPath, e.runtimesDir)
}

// AnalyzeInstance scans console lines (and crash reports when stopped) using this Engine's Java detector.
func (e *Engine) AnalyzeInstance(inst model.ServerInstance, lines []model.ConsoleLine) []model.DiagnosticIssue {
	return diagnostics.AnalyzeServer(lines, inst.MCVersion, inst.Dir, e.runner.IsRunning(inst.ID), func() model.JavaCheckResult {
		return e.CheckJavaCompatibility(inst.MCVersion, inst.JavaPath)
	})
}

// ObserveServerStatus returns runtime metrics plus cross-process lease ownership.
func (e *Engine) ObserveServerStatus(inst model.ServerInstance) runner.ObservedStatus {
	return e.runner.ObserveStatus(inst.ID, inst.Dir, inst.MemoryMB)
}

// ServerStatus returns the Desktop-compatible model.ServerStatus for a server ID.
func (e *Engine) ServerStatus(serverID string) model.ServerStatus {
	if inst, ok := e.store.Get(serverID); ok {
		return e.runner.ObserveStatus(inst.ID, inst.Dir, inst.MemoryMB).ServerStatus
	}
	return e.runner.GetStatus(serverID, 2048)
}

// AllServerStatuses returns Desktop-compatible statuses keyed by server ID for all registered servers.
func (e *Engine) AllServerStatuses() map[string]model.ServerStatus {
	list := e.store.List()
	res := make(map[string]model.ServerStatus, len(list))
	for _, inst := range list {
		res[inst.ID] = e.runner.ObserveStatus(inst.ID, inst.Dir, inst.MemoryMB).ServerStatus
	}
	return res
}

func defaultServersDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil || strings.TrimSpace(home) == "" {
		return "", errors.New("cannot determine home directory for servers")
	}
	return filepath.Join(home, "MinecraftServers"), nil
}

func resolveDir(raw string, fallback func() (string, error), label string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		dir, err := fallback()
		if err != nil {
			return "", fmt.Errorf("%w: %s: %v", ErrInvalidPath, label, err)
		}
		trimmed = strings.TrimSpace(dir)
	}
	if trimmed == "" {
		return "", fmt.Errorf("%w: empty %s", ErrInvalidPath, label)
	}
	abs, err := filepath.Abs(trimmed)
	if err != nil {
		return "", fmt.Errorf("%w: %s: %v", ErrInvalidPath, label, err)
	}
	clean := filepath.Clean(abs)
	if fi, err := os.Stat(clean); err == nil && !fi.IsDir() {
		return "", fmt.Errorf("%w: %s points to a file: %s", ErrInvalidPath, label, clean)
	}
	return clean, nil
}
