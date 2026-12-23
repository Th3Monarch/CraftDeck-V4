// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Manuel Guia (Th3Monarch) <craftdeckv4@gmail.com>

package runner

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"

	"github.com/shirou/gopsutil/v4/process"

	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/model"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/safefs"
)

// LeaseSchemaVersion is the on-disk schema version for per-server lease files.
const LeaseSchemaVersion = 1

const createTimeToleranceMs int64 = 2000

// ProcessOwnership identifies which process controls a running server.
type ProcessOwnership string

const (
	OwnerStopped  ProcessOwnership = "stopped"
	OwnerManaged  ProcessOwnership = "managed"
	OwnerExternal ProcessOwnership = "external"
	OwnerOrphaned ProcessOwnership = "orphaned"
)

// ErrAlreadyRunning is returned when a server is already running locally or held by another CraftDeck instance.
var ErrAlreadyRunning = errors.New("el servidor ya está en ejecución")

var safeLeaseIDRe = regexp.MustCompile(`[^a-zA-Z0-9._-]+`)

// ServerLease records persistent process identity so independent CraftDeck processes
// can detect active servers, prevent duplicate starts, and recover stale leases safely.
type ServerLease struct {
	SchemaVersion     int    `json:"schemaVersion"`
	ServerID          string `json:"serverId"`
	CanonicalDir      string `json:"canonicalDir"`
	OwnerApp          string `json:"ownerApp"`
	OwnerPID          int32  `json:"ownerPid"`
	OwnerCreateTimeMs int64  `json:"ownerCreateTimeMs,omitempty"`
	JavaPID           int32  `json:"javaPid"`
	JavaCreateTimeMs  int64  `json:"javaCreateTimeMs"`
	JavaExe           string `json:"javaExe,omitempty"`
	CmdlineHash       string `json:"cmdlineHash,omitempty"`
	StartedAt         string `json:"startedAt"`
	LogFile           string `json:"logFile,omitempty"`
}

// ObservedStatus extends model.ServerStatus with cross-process ownership metadata
// without altering the existing Wails/frontend ServerStatus contract.
type ObservedStatus struct {
	model.ServerStatus
	Ownership ProcessOwnership
	OwnerApp  string
}

// ProcessSnapshot captures OS process identity and metrics for verification.
type ProcessSnapshot struct {
	PID            int32
	Running        bool
	CreateTimeMs   int64
	Exe            string
	Cmdline        string
	CPUPercent     float64
	MemoryRSSBytes uint64
}

// ProcessInspector abstracts OS process lookup for deterministic unit testing.
type ProcessInspector interface {
	Inspect(pid int32) (ProcessSnapshot, bool)
}

type gopsutilInspector struct{}

func (gopsutilInspector) Inspect(pid int32) (ProcessSnapshot, bool) {
	if pid <= 0 {
		return ProcessSnapshot{}, false
	}
	p, err := process.NewProcess(pid)
	if err != nil {
		return ProcessSnapshot{}, false
	}
	running, err := p.IsRunning()
	if err != nil || !running {
		return ProcessSnapshot{}, false
	}
	snap := ProcessSnapshot{
		PID:     pid,
		Running: true,
	}
	if ct, err := p.CreateTime(); err == nil {
		snap.CreateTimeMs = ct
	}
	if exe, err := p.Exe(); err == nil {
		snap.Exe = exe
	}
	if cmd, err := p.Cmdline(); err == nil {
		snap.Cmdline = cmd
	}
	if cpuPct, err := p.CPUPercent(); err == nil {
		snap.CPUPercent = cpuPct
	}
	if memInfo, err := p.MemoryInfo(); err == nil && memInfo != nil {
		snap.MemoryRSSBytes = memInfo.RSS
	}
	return snap, true
}

// VerifyProcessIdentity confirms a live OS process matches a recorded lease using
// PID liveness, creation timestamp, executable path, and command-line SHA-256 hash.
// Never relies on PID existence alone.
func VerifyProcessIdentity(snap ProcessSnapshot, expectedCreateMs int64, expectedExe, expectedCmdHash string) bool {
	if !snap.Running || snap.PID <= 0 {
		return false
	}
	if expectedCreateMs <= 0 || snap.CreateTimeMs <= 0 {
		return false
	}
	diff := snap.CreateTimeMs - expectedCreateMs
	if diff < 0 {
		diff = -diff
	}
	if diff > createTimeToleranceMs {
		return false
	}
	if strings.TrimSpace(expectedExe) != "" && strings.TrimSpace(snap.Exe) != "" {
		ea := filepath.Clean(expectedExe)
		sa := filepath.Clean(snap.Exe)
		if runtime.GOOS == "windows" {
			if !strings.EqualFold(ea, sa) {
				return false
			}
		} else if ea != sa {
			return false
		}
	}
	if strings.TrimSpace(expectedCmdHash) != "" && strings.TrimSpace(snap.Cmdline) != "" {
		if sha256Hex(snap.Cmdline) != expectedCmdHash {
			return false
		}
	}
	return true
}

func sha256Hex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func canonicalServerDir(dir string) string {
	trimmed := strings.TrimSpace(dir)
	if trimmed == "" {
		return ""
	}
	abs, err := filepath.Abs(trimmed)
	if err != nil {
		abs = filepath.Clean(trimmed)
	}
	if resolved, rerr := filepath.EvalSymlinks(abs); rerr == nil {
		abs = resolved
	}
	return filepath.Clean(abs)
}

func sameCanonicalDir(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	ca := filepath.Clean(a)
	cb := filepath.Clean(b)
	if runtime.GOOS == "windows" {
		return strings.EqualFold(ca, cb)
	}
	return ca == cb
}

func dirLockPath(leaseDir, canonDir string) string {
	key := canonDir
	if runtime.GOOS == "windows" {
		key = strings.ToLower(key)
	}
	sum := sha256Hex(key)
	return filepath.Join(leaseDir, "dir-"+sum[:16]+".lock")
}

func leaseFilePath(leaseDir, serverID string) string {
	clean := safeLeaseIDRe.ReplaceAllString(strings.TrimSpace(serverID), "_")
	if clean == "" {
		clean = "unknown"
	}
	if len(clean) > 64 {
		clean = clean[:64]
	}
	hash := sha256Hex(serverID)
	return filepath.Join(leaseDir, fmt.Sprintf("%s-%s.lease.json", clean, hash[:8]))
}

func writeLeaseAtomic(path string, lease ServerLease) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	_ = safefs.RestrictPrivatePath(dir, true)
	raw, err := json.MarshalIndent(lease, "", "  ")
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".lease-*.tmp")
	if err != nil {
		return err
	}
	tmp := f.Name()
	_ = safefs.RestrictPrivatePath(tmp, false)
	if _, err := f.Write(raw); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := safefs.ReplaceFile(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	_ = safefs.RestrictPrivatePath(path, false)
	return nil
}

func readLease(path string) (ServerLease, bool) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return ServerLease{}, false
	}
	var l ServerLease
	if err := json.Unmarshal(raw, &l); err != nil {
		return ServerLease{}, false
	}
	if l.JavaPID <= 0 || l.JavaCreateTimeMs <= 0 {
		return ServerLease{}, false
	}
	return l, true
}

func findMatchingLease(leaseDir, serverID, canonDir string) (string, ServerLease, bool) {
	if leaseDir == "" {
		return "", ServerLease{}, false
	}
	if serverID != "" {
		p := leaseFilePath(leaseDir, serverID)
		if l, ok := readLease(p); ok {
			return p, l, true
		}
	}
	if canonDir == "" {
		return "", ServerLease{}, false
	}
	entries, err := os.ReadDir(leaseDir)
	if err != nil {
		return "", ServerLease{}, false
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".lease.json") {
			continue
		}
		p := filepath.Join(leaseDir, e.Name())
		if l, ok := readLease(p); ok && sameCanonicalDir(l.CanonicalDir, canonDir) {
			return p, l, true
		}
	}
	return "", ServerLease{}, false
}
