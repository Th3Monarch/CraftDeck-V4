//go:build !windows

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Manuel Guia (Th3Monarch) <craftdeckv4@gmail.com>

package discord

import (
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"time"
)

func dialDiscordIPC() (ipcTransport, error) {
	var dirs []string
	seen := make(map[string]bool)
	addDir := func(d string) {
		if d == "" || seen[d] {
			return
		}
		seen[d] = true
		dirs = append(dirs, d)
	}

	xdg := os.Getenv("XDG_RUNTIME_DIR")
	addDir(xdg)
	if xdg != "" {
		addDir(filepath.Join(xdg, "app", "com.discordapp.Discord"))
		addDir(filepath.Join(xdg, "snap.discord"))
	}
	addDir(os.Getenv("TMPDIR"))
	addDir(os.Getenv("TMP"))
	addDir(os.Getenv("TEMP"))
	addDir("/tmp")

	var lastErr error
	for _, dir := range dirs {
		for i := 0; i < 10; i++ {
			sock := filepath.Join(dir, fmt.Sprintf("discord-ipc-%d", i))
			conn, err := net.DialTimeout("unix", sock, 2*time.Second)
			if err == nil {
				return conn, nil
			}
			lastErr = err
		}
	}
	if lastErr == nil {
		lastErr = errors.New("Discord Desktop IPC socket not found")
	}
	return nil, lastErr
}
