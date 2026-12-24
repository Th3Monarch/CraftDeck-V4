// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Manuel Guia (Th3Monarch) <craftdeckv4@gmail.com>

// Package craftdeck exposes the UI-neutral public Go API for CraftDeck Core.
//
// External consumers (such as CraftDeckCLI) must import only this package and
// never internal/* packages or Wails runtime dependencies.
package craftdeck

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"runtime/debug"
	"strings"
	"time"

	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/core"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/model"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/runner"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/store"
)

// Sentinel errors returned by the public Core API.
var (
	ErrNotFound             = errors.New("craftdeck: not found")
	ErrInvalidPath          = errors.New("craftdeck: invalid path")
	ErrAlreadyRunning       = errors.New("craftdeck: server already running")
	ErrNotRunning           = errors.New("craftdeck: server not running")
	ErrBusy                 = errors.New("craftdeck: busy")
	ErrConfirmationRequired = errors.New("craftdeck: confirmation required")
	ErrUnsupportedPlatform  = errors.New("craftdeck: unsupported platform")
	ErrUnsupportedSchema    = errors.New("craftdeck: unsupported newer schema version")
	ErrOperationCanceled    = errors.New("craftdeck: operation canceled")
	ErrClosed               = errors.New("craftdeck: core app is closed")
)

// Process ownership constants returned in ServerStatus.Ownership.
const (
	OwnerStopped  = "stopped"
	OwnerManaged  = "managed"
	OwnerExternal = "external"
	OwnerOrphaned = "orphaned"
)

// Logger receives structured technical log messages from Core without writing to stdout/stderr.
type Logger interface {
	Debugf(format string, args ...any)
	Infof(format string, args ...any)
	Warnf(format string, args ...any)
	Errorf(format string, args ...any)
}

// EventType identifies a domain event emitted by Core.
type EventType string

const (
	EventServerConsole    EventType = "server.console"
	EventServerStatus     EventType = "server.status"
	EventServerExit       EventType = "server.exit"
	EventDownloadProgress EventType = "download.progress"
)

// Progress carries typed progress metadata for long-running operations.
type Progress struct {
	Phase      string  `json:"phase"`
	Message    string  `json:"message"`
	Progress   float64 `json:"progress"`
	Downloaded int64   `json:"downloaded"`
	Total      int64   `json:"total"`
	SpeedBps   float64 `json:"speedBps"`
}

// Event is a UI-neutral domain event emitted to desktop or CLI adapters.
type Event struct {
	Type      EventType     `json:"type"`
	Timestamp time.Time     `json:"timestamp"`
	ServerID  string        `json:"serverId,omitempty"`
	Operation string        `json:"operation,omitempty"`
	Progress  *Progress     `json:"progress,omitempty"`
	Status    *ServerStatus `json:"status,omitempty"`
	Console   []ConsoleLine `json:"console,omitempty"`
	Message   string        `json:"message,omitempty"`
}

// EventHandler receives UI-neutral domain events from Core.
type EventHandler interface {
	HandleEvent(ctx context.Context, event Event)
}

// EventHandlerFunc adapts a function to EventHandler.
type EventHandlerFunc func(ctx context.Context, event Event)

// HandleEvent calls f(ctx, event).
func (f EventHandlerFunc) HandleEvent(ctx context.Context, event Event) {
	if f != nil {
		f(ctx, event)
	}
}

// Options configures a Core App instance.
type Options struct {
	// DataDir overrides the directory holding instances.json, settings.json, runtimes, and leases.
	// When empty, paths.AppConfigDir() (which honors CRAFTDECK_HOME) is used.
	DataDir string
	// ServersDir overrides the default directory used for Minecraft server folders.
	// When empty, ~/MinecraftServers is used.
	ServersDir string
	// OwnerApp identifies this consumer in cross-process ServerLease metadata (e.g. "cli").
	OwnerApp string
	// Logger receives optional technical logs. Nil disables logging.
	Logger Logger
	// Events receives optional UI-neutral domain events. Nil disables event delivery.
	Events EventHandler
}

// App is the public, UI-neutral facade over internal/core.Engine.
// This phase exposes read-only queries strictly (no mutating or migration writes on disk).
type App struct {
	engine     *core.Engine
	events     EventHandler
	logger     Logger
	baseCtx    context.Context
	baseCancel context.CancelFunc

	servers     *ServerService
	java        *JavaService
	diagnostics *DiagnosticsService
}

// New initializes a strictly read-only Core App without mutating existing user configuration files.
func New(ctx context.Context, opts Options) (*App, error) {
	if err := checkContext(ctx, false); err != nil {
		return nil, err
	}

	baseCtx, baseCancel := context.WithCancel(context.Background())
	owner := strings.TrimSpace(opts.OwnerApp)
	if owner == "" {
		owner = "cli"
	}

	a := &App{
		events:     opts.Events,
		logger:     opts.Logger,
		baseCtx:    baseCtx,
		baseCancel: baseCancel,
	}

	eng, err := core.New(ctx, core.Config{
		DataDir:    opts.DataDir,
		ServersDir: opts.ServersDir,
		OwnerApp:   owner,
		ReadOnly:   true,
		Logger:     opts.Logger,
		RunnerCallbacks: runner.EventCallbacks{
			OnConsole: func(ev model.ConsoleEvent) {
				a.emit(Event{
					Type:      EventServerConsole,
					Timestamp: time.Now().UTC(),
					ServerID:  ev.ServerID,
					Console:   consoleLinesFromModel(ev.Lines),
				})
			},
			OnStatus: func(st model.ServerStatus) {
				mapped := serverStatusFromModel(st, OwnerManaged, owner)
				a.emit(Event{
					Type:      EventServerStatus,
					Timestamp: time.Now().UTC(),
					ServerID:  st.ServerID,
					Status:    &mapped,
				})
			},
			OnExit: func(serverID string, intentional bool, exitErr error) {
				msg := ""
				if exitErr != nil {
					msg = exitErr.Error()
				} else if intentional {
					msg = "stopped"
				}
				a.emit(Event{
					Type:      EventServerExit,
					Timestamp: time.Now().UTC(),
					ServerID:  serverID,
					Message:   msg,
				})
			},
		},
	})
	if err != nil {
		baseCancel()
		if opts.Logger != nil {
			opts.Logger.Errorf("craftdeck.New failed: %v", err)
		}
		return nil, mapError(err)
	}

	a.engine = eng
	a.servers = &ServerService{app: a}
	a.java = &JavaService{app: a}
	a.diagnostics = &DiagnosticsService{app: a}

	if a.logger != nil {
		a.logger.Infof("craftdeck core ready (dataDir=%s)", eng.DataDir())
	}
	return a, nil
}

// Close cancels the Core event context and stops any managed processes within ctx.
// It is safe to call more than once.
func (a *App) Close(ctx context.Context) error {
	if err := checkContext(ctx, false); err != nil {
		return err
	}
	if a.engine.IsClosed() {
		return nil
	}
	if a.logger != nil {
		a.logger.Infof("closing craftdeck core")
	}
	a.baseCancel()
	if err := a.engine.Close(ctx); err != nil {
		return mapError(err)
	}
	return nil
}

// DataDir returns the resolved CraftDeck data/configuration directory.
func (a *App) DataDir() string {
	return a.engine.DataDir()
}

// ServersDir returns the resolved default directory for server instances.
func (a *App) ServersDir() string {
	return a.engine.ServersDir()
}

// Servers returns the read-only server query service.
func (a *App) Servers() *ServerService {
	return a.servers
}

// Java returns the Java detection and compatibility service.
func (a *App) Java() *JavaService {
	return a.java
}

// Diagnostics returns the server diagnostics service.
func (a *App) Diagnostics() *DiagnosticsService {
	return a.diagnostics
}

// SystemInfo reports host memory, default servers directory, platform, and Core version.
func (a *App) SystemInfo(ctx context.Context) (SystemInfo, error) {
	if err := checkContext(ctx, a.engine.IsClosed()); err != nil {
		return SystemInfo{}, err
	}
	info := a.engine.SystemInfo()
	return SystemInfo{
		CoreVersion:      resolveCoreVersion(info.AppVersion),
		TotalRAMMB:       info.TotalRAMMB,
		RecommendedMaxMB: info.RecommendedMaxMB,
		ServersDir:       info.DefaultBaseDir,
		Platform:         info.Platform,
		Arch:             runtime.GOARCH,
	}, nil
}

const coreModulePath = "github.com/Th3Monarch/CraftDeck-V4/v4"

func resolveCoreVersion(fallback string) string {
	bi, ok := debug.ReadBuildInfo()
	if !ok {
		return fallback
	}
	return coreVersionFromBuildInfo(bi, fallback)
}

func coreVersionFromBuildInfo(bi *debug.BuildInfo, fallback string) string {
	if bi == nil || bi.Main.Path == coreModulePath {
		return fallback
	}
	for _, dep := range bi.Deps {
		if dep == nil || dep.Path != coreModulePath {
			continue
		}
		if dep.Replace != nil {
			rv := strings.TrimSpace(dep.Replace.Version)
			if rv == "" || rv == "(devel)" {
				return devCoreVersion(fallback)
			}
			return strings.TrimPrefix(rv, "v")
		}
		v := strings.TrimSpace(dep.Version)
		if v == "(devel)" {
			return devCoreVersion(fallback)
		}
		if v == "" {
			return fallback
		}
		return strings.TrimPrefix(v, "v")
	}
	return fallback
}

func devCoreVersion(fallback string) string {
	fb := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(fallback), "v"))
	if fb == "" {
		return "devel"
	}
	if strings.HasSuffix(fb, "-dev") || strings.HasSuffix(fb, ".dev") {
		return fb
	}
	if strings.Contains(fb, "-") {
		return fb + ".dev"
	}
	return fb + "-dev"
}

func (a *App) emit(ev Event) {
	if a.events == nil {
		return
	}
	defer func() {
		if r := recover(); r != nil && a.logger != nil {
			a.logger.Errorf("event handler panicked on %s: %v", ev.Type, r)
		}
	}()
	a.events.HandleEvent(a.baseCtx, ev)
}

func mapError(err error) error {
	if err == nil {
		return nil
	}
	switch {
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return fmt.Errorf("%w: %w", ErrOperationCanceled, err)
	case errors.Is(err, core.ErrInvalidPath):
		return fmt.Errorf("%w: %v", ErrInvalidPath, err)
	case errors.Is(err, core.ErrClosed):
		return ErrClosed
	case errors.Is(err, store.ErrStoreBusy):
		return fmt.Errorf("%w: %v", ErrBusy, err)
	case errors.Is(err, store.ErrUnsupportedSchema):
		return fmt.Errorf("%w: %v", ErrUnsupportedSchema, err)
	case errors.Is(err, runner.ErrAlreadyRunning):
		return fmt.Errorf("%w: %v", ErrAlreadyRunning, err)
	default:
		return err
	}
}

func checkContext(ctx context.Context, closed bool) error {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("%w: %w", ErrOperationCanceled, err)
		}
	}
	if closed {
		return ErrClosed
	}
	return nil
}
