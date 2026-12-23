// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Manuel Guia (Th3Monarch) <craftdeckv4@gmail.com>

package safefs

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// ErrLockBusy is returned when a cross-process file lock cannot be acquired before timeout.
var ErrLockBusy = errors.New("file lock busy")

// FileLock holds an exclusive OS-level advisory/mandatory lock on a sidecar file.
// The OS releases the lock automatically if the owning process terminates unexpectedly.
type FileLock struct {
	file *os.File
	path string
}

// AcquireFileLock acquires an exclusive cross-process lock at lockPath, retrying until
// the lock is obtained, ctx is canceled, or timeout elapses.
func AcquireFileLock(ctx context.Context, lockPath string, timeout time.Duration) (*FileLock, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	dir := filepath.Dir(lockPath)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	_ = RestrictPrivatePath(dir, true)

	f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}

	deadline := time.Now().Add(timeout)
	backoff := 15 * time.Millisecond
	for {
		locked, lerr := tryLockFile(f)
		if lerr != nil {
			_ = f.Close()
			return nil, lerr
		}
		if locked {
			// Restrict permissions only while holding the exclusive lock to avoid DACL races.
			_ = RestrictPrivatePath(lockPath, false)
			return &FileLock{file: f, path: lockPath}, nil
		}
		if err := ctx.Err(); err != nil {
			_ = f.Close()
			return nil, err
		}
		remaining := time.Until(deadline)
		if timeout <= 0 || remaining <= 0 {
			_ = f.Close()
			return nil, fmt.Errorf("%w: %s", ErrLockBusy, filepath.Base(lockPath))
		}
		wait := backoff
		if wait > remaining {
			wait = remaining
		}
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			_ = f.Close()
			return nil, ctx.Err()
		case <-timer.C:
		}
		if backoff < 50*time.Millisecond {
			backoff += 10 * time.Millisecond
		}
	}
}

// TryAcquireFileLock attempts a single non-blocking exclusive lock acquisition.
func TryAcquireFileLock(lockPath string) (*FileLock, error) {
	return AcquireFileLock(context.Background(), lockPath, 0)
}

// Unlock releases the lock and closes the file handle without unlinking the lock file
// (preserving inode identity on POSIX systems). Safe to call more than once.
func (l *FileLock) Unlock() error {
	if l == nil || l.file == nil {
		return nil
	}
	uerr := unlockFile(l.file)
	cerr := l.file.Close()
	l.file = nil
	if uerr != nil {
		return uerr
	}
	return cerr
}
