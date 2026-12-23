// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Manuel Guia (Th3Monarch) <craftdeckv4@gmail.com>

//go:build !windows

package main

import (
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/connect"
)

func startTokenReloadListener(srv *connect.NativeRelayServer) func() {
	ch := make(chan os.Signal, 1)
	signal.Notify(ch, syscall.SIGHUP)
	done := make(chan struct{})
	go func() {
		for {
			select {
			case <-done:
				return
			case <-ch:
				if err := srv.ReloadToken(); err != nil {
					fmt.Fprintf(os.Stderr, "%s failed to reload session.token: %v\n", time.Now().UTC().Format(time.RFC3339), err)
				} else {
					fmt.Printf("%s reloaded session.token\n", time.Now().UTC().Format(time.RFC3339))
				}
			}
		}
	}()
	return func() {
		signal.Stop(ch)
		close(done)
	}
}
