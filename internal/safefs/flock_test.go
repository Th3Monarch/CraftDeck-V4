// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Manuel Guia (Th3Monarch) <craftdeckv4@gmail.com>

package safefs

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestMain(m *testing.M) {
	if os.Getenv("CRAFTDECK_FLOCK_HELPER") == "1" {
		lockPath := os.Getenv("CRAFTDECK_FLOCK_PATH")
		fl, err := TryAcquireFileLock(lockPath)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
		fmt.Println("LOCKED")
		// Hold lock until abruptly killed by parent test (validates OS crash recovery).
		time.Sleep(30 * time.Second)
		_ = fl.Unlock()
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func TestFileLockAcrossOSProcessesAndCrashRecovery(t *testing.T) {
	lockPath := filepath.Join(t.TempDir(), "crossproc.lock")
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(exe)
	cmd.Env = append(os.Environ(), "CRAFTDECK_FLOCK_HELPER=1", "CRAFTDECK_FLOCK_PATH="+lockPath)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	scanner := bufio.NewScanner(stdout)
	if !scanner.Scan() || scanner.Text() != "LOCKED" {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		t.Fatalf("helper failed to acquire lock (output=%q)", scanner.Text())
	}

	if _, err := TryAcquireFileLock(lockPath); !errors.Is(err, ErrLockBusy) {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		t.Fatalf("expected ErrLockBusy while child process holds lock, got %v", err)
	}

	// Simulate abrupt crash of lock owner.
	if err := cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = cmd.Wait()

	// OS must release the lock automatically after crash.
	fl, err := AcquireFileLock(context.Background(), lockPath, 2*time.Second)
	if err != nil {
		t.Fatalf("expected lock to recover after child crash, got %v", err)
	}
	_ = fl.Unlock()
}

func TestFileLockContentionTimeoutAndRelease(t *testing.T) {
	lockPath := filepath.Join(t.TempDir(), "state.json.lock")

	l1, err := TryAcquireFileLock(lockPath)
	if err != nil {
		t.Fatalf("first TryAcquireFileLock failed: %v", err)
	}

	if _, err := TryAcquireFileLock(lockPath); !errors.Is(err, ErrLockBusy) {
		t.Fatalf("second TryAcquireFileLock err = %v, want ErrLockBusy", err)
	}

	if _, err := AcquireFileLock(context.Background(), lockPath, 80*time.Millisecond); !errors.Is(err, ErrLockBusy) {
		t.Fatalf("AcquireFileLock timeout err = %v, want ErrLockBusy", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := AcquireFileLock(ctx, lockPath, time.Second); !errors.Is(err, context.Canceled) {
		t.Fatalf("AcquireFileLock canceled err = %v, want context.Canceled", err)
	}

	if err := l1.Unlock(); err != nil {
		t.Fatalf("Unlock failed: %v", err)
	}
	// Idempotent unlock.
	if err := l1.Unlock(); err != nil {
		t.Fatalf("second Unlock failed: %v", err)
	}

	l2, err := TryAcquireFileLock(lockPath)
	if err != nil {
		t.Fatalf("re-acquire after unlock failed: %v", err)
	}
	_ = l2.Unlock()
}
