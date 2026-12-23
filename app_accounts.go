// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Manuel Guia (Th3Monarch) <craftdeckv4@gmail.com>
//
// CraftDeck is free software: you can redistribute it and/or modify it under
// the terms of the GNU General Public License as published by the Free Software
// Foundation, either version 3 of the License, or (at your option) any later
// version. See LICENSE and TRADEMARK.md for terms and reserved brand assets.


package main

import (
	"context"
	"errors"
	"strings"

	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/account"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/discord"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/model"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/updater"
)

// ── Discord Profile (OAuth2 PKCE) & Rich Presence (IPC) ──

// GetDiscordStatus returns the connected Discord profile, privacy toggles, and live Rich Presence state.
func (a *App) GetDiscordStatus() model.DiscordStatus {
	if a.discord == nil {
		return model.DiscordStatus{ClientID: discord.DefaultClientID}
	}
	return a.discord.Status()
}

// LoginWithDiscord launches a browser-based OAuth2 PKCE login and stores the user's public Discord profile.
func (a *App) LoginWithDiscord() (model.DiscordProfile, error) {
	if a.discord == nil {
		return model.DiscordProfile{}, errors.New("servicio de Discord no inicializado")
	}
	ctx := a.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	return a.discord.Login(ctx)
}

// LogoutDiscord disconnects the stored Discord profile and clears active Rich Presence.
func (a *App) LogoutDiscord() error {
	if a.discord == nil {
		return nil
	}
	return a.discord.Logout()
}

// SyncDiscordPresence immediately pushes the latest server activity to Discord Desktop IPC.
func (a *App) SyncDiscordPresence() {
	if a.discord != nil {
		a.discord.SyncActivity()
	}
}

// ── CraftDeck Cloud Account (Supabase + OS Secure Storage) ──

// GetAccountStatus returns the current CraftDeck Cloud Account status and public profile.
func (a *App) GetAccountStatus() model.AccountStatus {
	if a.account == nil {
		return model.AccountStatus{PortalURL: account.DefaultPortalBaseURL + "/account"}
	}
	return a.account.Status()
}

// LoginWithCraftDeckAccount opens the official CraftDeck web login portal and completes the loopback handoff.
func (a *App) LoginWithCraftDeckAccount() (model.AccountStatus, error) {
	if a.account == nil {
		return model.AccountStatus{}, errors.New("servicio de cuenta no inicializado")
	}
	ctx := a.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	return a.account.Login(ctx)
}

// LogoutCraftDeckAccount signs out, clears OS secure storage, and resets the update channel to stable.
func (a *App) LogoutCraftDeckAccount() error {
	if a.account == nil {
		return nil
	}
	ctx := a.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	updater.ClearAppUpdateCache()
	return a.account.Logout(ctx)
}

// RefreshCraftDeckAccount reloads the user's profile and Cloud Sync timestamp from Supabase.
func (a *App) RefreshCraftDeckAccount() (model.AccountStatus, error) {
	if a.account == nil {
		return model.AccountStatus{}, errors.New("servicio de cuenta no inicializado")
	}
	ctx := a.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	return a.account.RefreshProfile(ctx)
}

// LinkMinecraftAccount verifies a Minecraft Java Edition username via Mojang API and links it to the account.
func (a *App) LinkMinecraftAccount(username string) (model.AccountStatus, error) {
	if a.account == nil {
		return model.AccountStatus{}, errors.New("servicio de cuenta no inicializado")
	}
	ctx := a.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	return a.account.LinkMinecraft(ctx, username)
}

// UnlinkMinecraftAccount removes the linked Minecraft profile from the user's CraftDeck account.
func (a *App) UnlinkMinecraftAccount() (model.AccountStatus, error) {
	if a.account == nil {
		return model.AccountStatus{}, errors.New("servicio de cuenta no inicializado")
	}
	ctx := a.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	return a.account.UnlinkMinecraft(ctx)
}

// SetUpdateChannel switches between "stable" and "beta" update channels (Beta requires a CraftDeck account).
func (a *App) SetUpdateChannel(channel string) (model.AccountStatus, error) {
	if a.account == nil {
		return model.AccountStatus{}, errors.New("servicio de cuenta no inicializado")
	}
	enabled := strings.EqualFold(strings.TrimSpace(channel), "beta")
	ctx := a.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	st, err := a.account.SetBetaChannel(ctx, enabled)
	if err != nil {
		return st, err
	}
	updater.ClearAppUpdateCache()
	return st, nil
}

// SyncCloudPreferences pushes ("push") or restores ("pull") lightweight cosmetic/UX preferences with Supabase.
func (a *App) SyncCloudPreferences(direction string) (model.CloudSyncResult, error) {
	if a.account == nil {
		return model.CloudSyncResult{}, errors.New("servicio de cuenta no inicializado")
	}
	ctx := a.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	return a.account.SyncPreferences(ctx, direction)
}
