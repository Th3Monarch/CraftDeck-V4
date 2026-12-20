//go:build windows

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Manuel Guia (Th3Monarch) <craftdeckv4@gmail.com>

package discord

import (
	"errors"
	"fmt"
	"os"
)

func dialDiscordIPC() (ipcTransport, error) {
	var lastErr error
	for i := 0; i < 10; i++ {
		pipePath := fmt.Sprintf(`\\.\pipe\discord-ipc-%d`, i)
		f, err := os.OpenFile(pipePath, os.O_RDWR, 0)
		if err == nil {
			return f, nil
		}
		lastErr = err
	}
	if lastErr == nil {
		lastErr = errors.New("Discord Desktop IPC pipe not found")
	}
	return nil, lastErr
}
