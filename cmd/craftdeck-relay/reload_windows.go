// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Manuel Guia (Th3Monarch) <craftdeckv4@gmail.com>

//go:build windows

package main

import "minecraft-server-manager/internal/connect"

func startTokenReloadListener(_ *connect.NativeRelayServer) func() {
	return func() {}
}
