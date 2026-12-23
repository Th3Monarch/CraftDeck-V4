// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Manuel Guia (Th3Monarch) <craftdeckv4@gmail.com>

package account

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/model"
)

const currentSyncSchemaVersion = 1

// SyncedWorkspaceProfile is the portable, secret-free representation of a workspace sub-profile synced to Supabase.
type SyncedWorkspaceProfile struct {
	ID            string            `json:"id"`
	Name          string            `json:"name"`
	Avatar        string            `json:"avatar"`
	AccentColor   string            `json:"accentColor"`
	MinecraftNick string            `json:"minecraftNick,omitempty"`
	IsOwner       bool              `json:"isOwner,omitempty"`
	CreatedAt     string            `json:"createdAt"`
	LastUsedAt    string            `json:"lastUsedAt,omitempty"`
	Prefs         SyncedPreferences `json:"prefs"`
}

// SyncedPreferences is the strict allowlist of lightweight cosmetic/UX preferences stored in Supabase.
// Explicitly excludes API keys, local filesystem paths, custom media filenames, loopback URLs, and tokens.
type SyncedPreferences struct {
	Language               string                   `json:"language"`
	Theme                  string                   `json:"theme"`
	CustomAccent           string                   `json:"customAccent,omitempty"`
	WallpaperPreset        string                   `json:"wallpaperPreset,omitempty"`
	WallpaperBlur          int                      `json:"wallpaperBlur"`
	WallpaperOpacity       int                      `json:"wallpaperOpacity"`
	CornerStyle            string                   `json:"cornerStyle"`
	Density                string                   `json:"density"`
	ConsoleFontSize        int                      `json:"consoleFontSize"`
	ReduceMotion           bool                     `json:"reduceMotion"`
	DashboardTitle         string                   `json:"dashboardTitle,omitempty"`
	SoundEnabled           bool                     `json:"soundEnabled"`
	SoundVolume            int                      `json:"soundVolume,omitempty"`
	NotifyOnStart          bool                     `json:"notifyOnStart"`
	NotifyOnStop           bool                     `json:"notifyOnStop"`
	NotifyOnPlayerJoin     bool                     `json:"notifyOnPlayerJoin"`
	NotifyOnPlayerLeave    bool                     `json:"notifyOnPlayerLeave"`
	NotifyOnChat           bool                     `json:"notifyOnChat"`
	NotifyOnError          bool                     `json:"notifyOnError"`
	NotifyOnWarn           bool                     `json:"notifyOnWarn"`
	NotifyOnLag            bool                     `json:"notifyOnLag"`
	NotifyOnCommand        bool                     `json:"notifyOnCommand"`
	NotifyOnCrash          bool                     `json:"notifyOnCrash"`
	GlobalMacros           []model.QuickCommand     `json:"globalMacros,omitempty"`
	MotdTemplates          []model.MotdTemplate     `json:"motdTemplates,omitempty"`
	AssistantMode          string                   `json:"assistantMode,omitempty"`
	AssistantModelID       string                   `json:"assistantModelId,omitempty"`
	DiscordEnabled         bool                     `json:"discordEnabled"`
	DiscordShowServerName  bool                     `json:"discordShowServerName"`
	DiscordShowPlayerCount bool                     `json:"discordShowPlayerCount"`
	ActiveProfileID        string                   `json:"activeProfileId,omitempty"`
	Profiles               []SyncedWorkspaceProfile `json:"profiles,omitempty"`
}

func buildSyncedProfilePrefs(p model.WorkspaceProfilePrefs) SyncedPreferences {
	preset := ""
	if strings.HasPrefix(strings.TrimSpace(p.WallpaperFile), "preset:") {
		preset = strings.TrimSpace(p.WallpaperFile)
	}
	var macros []model.QuickCommand
	if len(p.GlobalMacros) > 0 {
		macros = append([]model.QuickCommand(nil), p.GlobalMacros...)
	}
	var motdTpls []model.MotdTemplate
	if len(p.MotdTemplates) > 0 {
		motdTpls = append([]model.MotdTemplate(nil), p.MotdTemplates...)
	}
	return SyncedPreferences{
		Language:           p.Language,
		Theme:              p.Theme,
		CustomAccent:       p.CustomAccent,
		WallpaperPreset:    preset,
		WallpaperBlur:      p.WallpaperBlur,
		WallpaperOpacity:   p.WallpaperOpacity,
		CornerStyle:        p.CornerStyle,
		Density:            p.Density,
		ConsoleFontSize:    p.ConsoleFontSize,
		ReduceMotion:       p.ReduceMotion,
		DashboardTitle:     p.DashboardTitle,
		SoundEnabled:        p.SoundEnabled,
		SoundVolume:         p.SoundVolume,
		NotifyOnStart:       p.NotifyOnStart,
		NotifyOnStop:        p.NotifyOnStop,
		NotifyOnPlayerJoin:  p.NotifyOnPlayerJoin,
		NotifyOnPlayerLeave: p.NotifyOnPlayerLeave,
		NotifyOnChat:        p.NotifyOnChat,
		NotifyOnError:       p.NotifyOnError,
		NotifyOnWarn:        p.NotifyOnWarn,
		NotifyOnLag:         p.NotifyOnLag,
		NotifyOnCommand:     p.NotifyOnCommand,
		NotifyOnCrash:       p.NotifyOnCrash,
		GlobalMacros:       macros,
		MotdTemplates:      motdTpls,
	}
}

func mergeProfilePrefsFromSync(existing model.WorkspaceProfilePrefs, remote SyncedPreferences) model.WorkspaceProfilePrefs {
	out := existing
	if remote.Language != "" {
		out.Language = remote.Language
	}
	if remote.Theme != "" {
		out.Theme = remote.Theme
	}
	out.CustomAccent = remote.CustomAccent
	if strings.HasPrefix(strings.TrimSpace(remote.WallpaperPreset), "preset:") {
		out.WallpaperFile = strings.TrimSpace(remote.WallpaperPreset)
	} else if remote.WallpaperPreset == "" && strings.HasPrefix(strings.TrimSpace(out.WallpaperFile), "preset:") {
		out.WallpaperFile = ""
	}
	out.WallpaperBlur = remote.WallpaperBlur
	out.WallpaperOpacity = remote.WallpaperOpacity
	if remote.CornerStyle != "" {
		out.CornerStyle = remote.CornerStyle
	}
	if remote.Density != "" {
		out.Density = remote.Density
	}
	if remote.ConsoleFontSize >= 11 && remote.ConsoleFontSize <= 18 {
		out.ConsoleFontSize = remote.ConsoleFontSize
	}
	out.ReduceMotion = remote.ReduceMotion
	out.DashboardTitle = remote.DashboardTitle
	out.SoundEnabled = remote.SoundEnabled
	out.NotifyOnStart = remote.NotifyOnStart
	out.NotifyOnPlayerJoin = remote.NotifyOnPlayerJoin
	out.NotifyOnCrash = remote.NotifyOnCrash
	if remote.SoundVolume > 0 {
		out.SoundVolume = remote.SoundVolume
		out.NotifyOnStop = remote.NotifyOnStop
		out.NotifyOnPlayerLeave = remote.NotifyOnPlayerLeave
		out.NotifyOnChat = remote.NotifyOnChat
		out.NotifyOnError = remote.NotifyOnError
		out.NotifyOnWarn = remote.NotifyOnWarn
		out.NotifyOnLag = remote.NotifyOnLag
		out.NotifyOnCommand = remote.NotifyOnCommand
	}
	if len(remote.GlobalMacros) > 0 {
		out.GlobalMacros = append([]model.QuickCommand(nil), remote.GlobalMacros...)
	}
	if len(remote.MotdTemplates) > 0 {
		out.MotdTemplates = append([]model.MotdTemplate(nil), remote.MotdTemplates...)
	}
	return out
}

// BuildSyncPayload extracts only safe, portable preferences from AppSettings.
func BuildSyncPayload(s model.AppSettings) SyncedPreferences {
	preset := ""
	if strings.HasPrefix(strings.TrimSpace(s.WallpaperFile), "preset:") {
		preset = strings.TrimSpace(s.WallpaperFile)
	}
	mode := s.AssistantMode
	if mode == "external" {
		// Do not sync local machine loopback configurations.
		mode = "cloud"
	}
	var macros []model.QuickCommand
	if len(s.GlobalMacros) > 0 {
		macros = append([]model.QuickCommand(nil), s.GlobalMacros...)
	}
	var motdTpls []model.MotdTemplate
	if len(s.MotdTemplates) > 0 {
		motdTpls = append([]model.MotdTemplate(nil), s.MotdTemplates...)
	}
	var syncedProfiles []SyncedWorkspaceProfile
	if len(s.Profiles) > 0 {
		limit := len(s.Profiles)
		if limit > 8 {
			limit = 8
		}
		syncedProfiles = make([]SyncedWorkspaceProfile, 0, limit)
		for _, prof := range s.Profiles[:limit] {
			syncedProfiles = append(syncedProfiles, SyncedWorkspaceProfile{
				ID:            prof.ID,
				Name:          prof.Name,
				Avatar:        prof.Avatar,
				AccentColor:   prof.AccentColor,
				MinecraftNick: prof.MinecraftNick,
				IsOwner:       prof.IsOwner,
				CreatedAt:     prof.CreatedAt,
				LastUsedAt:    prof.LastUsedAt,
				Prefs:         buildSyncedProfilePrefs(prof.Prefs),
			})
		}
	}
	return SyncedPreferences{
		Language:               s.Language,
		Theme:                  s.Theme,
		CustomAccent:           s.CustomAccent,
		WallpaperPreset:        preset,
		WallpaperBlur:          s.WallpaperBlur,
		WallpaperOpacity:       s.WallpaperOpacity,
		CornerStyle:            s.CornerStyle,
		Density:                s.Density,
		ConsoleFontSize:        s.ConsoleFontSize,
		ReduceMotion:           s.ReduceMotion,
		DashboardTitle:         s.DashboardTitle,
		SoundEnabled:           s.SoundEnabled,
		SoundVolume:            s.SoundVolume,
		NotifyOnStart:          s.NotifyOnStart,
		NotifyOnStop:           s.NotifyOnStop,
		NotifyOnPlayerJoin:     s.NotifyOnPlayerJoin,
		NotifyOnPlayerLeave:    s.NotifyOnPlayerLeave,
		NotifyOnChat:           s.NotifyOnChat,
		NotifyOnError:          s.NotifyOnError,
		NotifyOnWarn:           s.NotifyOnWarn,
		NotifyOnLag:            s.NotifyOnLag,
		NotifyOnCommand:        s.NotifyOnCommand,
		NotifyOnCrash:          s.NotifyOnCrash,
		GlobalMacros:           macros,
		MotdTemplates:          motdTpls,
		AssistantMode:          mode,
		AssistantModelID:       s.AssistantModelID,
		DiscordEnabled:         s.DiscordEnabled,
		DiscordShowServerName:  s.DiscordShowServerName,
		DiscordShowPlayerCount: s.DiscordShowPlayerCount,
		ActiveProfileID:        s.ActiveProfileID,
		Profiles:               syncedProfiles,
	}
}

// ApplySyncPayload merges synced cloud preferences into local AppSettings without touching secrets or local files.
func ApplySyncPayload(dst model.AppSettings, p SyncedPreferences) model.AppSettings {
	if p.Language != "" {
		dst.Language = p.Language
	}
	if p.Theme != "" {
		dst.Theme = p.Theme
	}
	dst.CustomAccent = p.CustomAccent
	if strings.HasPrefix(strings.TrimSpace(p.WallpaperPreset), "preset:") {
		dst.WallpaperFile = strings.TrimSpace(p.WallpaperPreset)
	} else if p.WallpaperPreset == "" && strings.HasPrefix(strings.TrimSpace(dst.WallpaperFile), "preset:") {
		dst.WallpaperFile = ""
	}
	dst.WallpaperBlur = p.WallpaperBlur
	dst.WallpaperOpacity = p.WallpaperOpacity
	if p.CornerStyle != "" {
		dst.CornerStyle = p.CornerStyle
	}
	if p.Density != "" {
		dst.Density = p.Density
	}
	if p.ConsoleFontSize >= 11 && p.ConsoleFontSize <= 18 {
		dst.ConsoleFontSize = p.ConsoleFontSize
	}
	dst.ReduceMotion = p.ReduceMotion
	dst.DashboardTitle = p.DashboardTitle
	dst.SoundEnabled = p.SoundEnabled
	dst.NotifyOnStart = p.NotifyOnStart
	dst.NotifyOnPlayerJoin = p.NotifyOnPlayerJoin
	dst.NotifyOnCrash = p.NotifyOnCrash
	if p.SoundVolume > 0 {
		dst.SoundVolume = p.SoundVolume
		dst.NotifyOnStop = p.NotifyOnStop
		dst.NotifyOnPlayerLeave = p.NotifyOnPlayerLeave
		dst.NotifyOnChat = p.NotifyOnChat
		dst.NotifyOnError = p.NotifyOnError
		dst.NotifyOnWarn = p.NotifyOnWarn
		dst.NotifyOnLag = p.NotifyOnLag
		dst.NotifyOnCommand = p.NotifyOnCommand
	}
	if len(p.GlobalMacros) > 0 {
		dst.GlobalMacros = append([]model.QuickCommand(nil), p.GlobalMacros...)
	}
	if len(p.MotdTemplates) > 0 {
		dst.MotdTemplates = append([]model.MotdTemplate(nil), p.MotdTemplates...)
	}
	if p.AssistantMode == "cloud" || p.AssistantMode == "instant" {
		dst.AssistantMode = p.AssistantMode
	}
	if strings.TrimSpace(p.AssistantModelID) != "" {
		dst.AssistantModelID = p.AssistantModelID
	}
	dst.DiscordEnabled = p.DiscordEnabled
	dst.DiscordShowServerName = p.DiscordShowServerName
	dst.DiscordShowPlayerCount = p.DiscordShowPlayerCount

	if len(p.Profiles) > 0 {
		merged := make([]model.WorkspaceProfile, 0, 8)
		byID := make(map[string]int, len(dst.Profiles))
		for _, local := range dst.Profiles {
			cp := local
			if len(local.Prefs.GlobalMacros) > 0 {
				cp.Prefs.GlobalMacros = append([]model.QuickCommand(nil), local.Prefs.GlobalMacros...)
			}
			if len(local.Prefs.MotdTemplates) > 0 {
				cp.Prefs.MotdTemplates = append([]model.MotdTemplate(nil), local.Prefs.MotdTemplates...)
			}
			byID[cp.ID] = len(merged)
			merged = append(merged, cp)
		}
		for _, rp := range p.Profiles {
			id := strings.TrimSpace(rp.ID)
			if id == "" {
				continue
			}
			if idx, exists := byID[id]; exists {
				// Preserve local non-preset uploaded WallpaperFile while updating synced metadata & safe prefs.
				merged[idx].Name = rp.Name
				merged[idx].Avatar = rp.Avatar
				merged[idx].AccentColor = rp.AccentColor
				merged[idx].MinecraftNick = rp.MinecraftNick
				merged[idx].IsOwner = rp.IsOwner || merged[idx].IsOwner
				if rp.LastUsedAt != "" {
					merged[idx].LastUsedAt = rp.LastUsedAt
				}
				merged[idx].Prefs = mergeProfilePrefsFromSync(merged[idx].Prefs, rp.Prefs)
			} else if len(merged) < 8 {
				byID[id] = len(merged)
				merged = append(merged, model.WorkspaceProfile{
					ID:            id,
					Name:          rp.Name,
					Avatar:        rp.Avatar,
					AccentColor:   rp.AccentColor,
					MinecraftNick: rp.MinecraftNick,
					IsOwner:       rp.IsOwner,
					CreatedAt:     rp.CreatedAt,
					LastUsedAt:    rp.LastUsedAt,
					Prefs:         mergeProfilePrefsFromSync(model.WorkspaceProfilePrefs{}, rp.Prefs),
				})
			}
		}
		dst.Profiles = merged
		activeExists := false
		for _, mp := range dst.Profiles {
			if mp.ID == dst.ActiveProfileID {
				activeExists = true
				break
			}
		}
		if !activeExists {
			if p.ActiveProfileID != "" {
				dst.ActiveProfileID = p.ActiveProfileID
			} else if len(dst.Profiles) > 0 {
				dst.ActiveProfileID = dst.Profiles[0].ID
			}
		}
		// Ensure top-level cosmetic/UX fields match dst's active profile when pulling from a device using a different profile.
		if p.ActiveProfileID != "" && dst.ActiveProfileID != p.ActiveProfileID {
			for _, mp := range dst.Profiles {
				if mp.ID == dst.ActiveProfileID {
					dst.Language = mp.Prefs.Language
					dst.Theme = mp.Prefs.Theme
					dst.CustomAccent = mp.Prefs.CustomAccent
					dst.WallpaperFile = mp.Prefs.WallpaperFile
					dst.WallpaperBlur = mp.Prefs.WallpaperBlur
					dst.WallpaperOpacity = mp.Prefs.WallpaperOpacity
					dst.CornerStyle = mp.Prefs.CornerStyle
					dst.Density = mp.Prefs.Density
					dst.ConsoleFontSize = mp.Prefs.ConsoleFontSize
					dst.ReduceMotion = mp.Prefs.ReduceMotion
					dst.DashboardTitle = mp.Prefs.DashboardTitle
					dst.SoundEnabled = mp.Prefs.SoundEnabled
					if mp.Prefs.SoundVolume > 0 {
						dst.SoundVolume = mp.Prefs.SoundVolume
					} else {
						dst.SoundVolume = 70
					}
					dst.NotifyOnStart = mp.Prefs.NotifyOnStart
					dst.NotifyOnStop = mp.Prefs.NotifyOnStop
					dst.NotifyOnPlayerJoin = mp.Prefs.NotifyOnPlayerJoin
					dst.NotifyOnPlayerLeave = mp.Prefs.NotifyOnPlayerLeave
					dst.NotifyOnChat = mp.Prefs.NotifyOnChat
					dst.NotifyOnError = mp.Prefs.NotifyOnError
					dst.NotifyOnWarn = mp.Prefs.NotifyOnWarn
					dst.NotifyOnLag = mp.Prefs.NotifyOnLag
					dst.NotifyOnCommand = mp.Prefs.NotifyOnCommand
					dst.NotifyOnCrash = mp.Prefs.NotifyOnCrash
					dst.GlobalMacros = mp.Prefs.GlobalMacros
					dst.MotdTemplates = mp.Prefs.MotdTemplates
					dst.UserNickname = mp.MinecraftNick
					break
				}
			}
		}
	}
	return dst
}

func (s *Service) fetchLastSyncTimestamp(ctx context.Context, supaURL, pubKey, accessToken, userID string) string {
	endpoint := fmt.Sprintf("%s/rest/v1/user_preferences_sync?user_id=eq.%s&select=updated_at", supaURL, url.QueryEscape(userID))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return ""
	}
	req.Header.Set("apikey", pubKey)
	req.Header.Set("Authorization", "Bearer "+accessToken)
	resp, err := s.httpClient.Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return ""
	}
	var rows []struct {
		UpdatedAt string `json:"updated_at"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 16*1024)).Decode(&rows); err != nil || len(rows) == 0 {
		return ""
	}
	return rows[0].UpdatedAt
}

// SyncPreferences pushes local safe preferences to Supabase or pulls them back into local settings.
func (s *Service) SyncPreferences(ctx context.Context, direction string) (model.CloudSyncResult, error) {
	dir := strings.ToLower(strings.TrimSpace(direction))
	if dir != "push" && dir != "pull" {
		return model.CloudSyncResult{}, errors.New("dirección de sincronización inválida (usa 'push' o 'pull')")
	}
	if s.hooks.GetSettings == nil || s.hooks.SaveSettings == nil {
		return model.CloudSyncResult{}, errors.New("almacenamiento de ajustes no disponible")
	}

	token, userID, err := s.GetAccessToken(ctx)
	if err != nil {
		return model.CloudSyncResult{}, err
	}
	supaURL, pubKey := s.ensureConfig(ctx)
	curSettings := s.hooks.GetSettings()

	if dir == "push" {
		nowStr := time.Now().UTC().Format(time.RFC3339)
		payload := map[string]any{
			"user_id":        userID,
			"schema_version": currentSyncSchemaVersion,
			"settings_json":  BuildSyncPayload(curSettings),
			"updated_at":     nowStr,
		}
		rawBody, err := json.Marshal(payload)
		if err != nil {
			return model.CloudSyncResult{}, err
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, supaURL+"/rest/v1/user_preferences_sync?on_conflict=user_id", bytes.NewReader(rawBody))
		if err != nil {
			return model.CloudSyncResult{}, err
		}
		req.Header.Set("apikey", pubKey)
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Prefer", "resolution=merge-duplicates,return=representation")

		resp, err := s.httpClient.Do(req)
		if err != nil {
			return model.CloudSyncResult{}, err
		}
		defer resp.Body.Close()
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
			return model.CloudSyncResult{}, fmt.Errorf("error subiendo preferencias (HTTP %d): %s", resp.StatusCode, strings.TrimSpace(string(raw)))
		}
		s.updateLastSync(nowStr)
		return model.CloudSyncResult{
			Direction: "push",
			SyncedAt:  nowStr,
			Settings:  s.hooks.GetSettings(),
		}, nil
	}

	endpoint := fmt.Sprintf("%s/rest/v1/user_preferences_sync?user_id=eq.%s&select=schema_version,settings_json,updated_at", supaURL, url.QueryEscape(userID))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return model.CloudSyncResult{}, err
	}
	req.Header.Set("apikey", pubKey)
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")

	resp, err := s.httpClient.Do(req)
	if err != nil {
		return model.CloudSyncResult{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return model.CloudSyncResult{}, fmt.Errorf("error descargando preferencias (HTTP %d)", resp.StatusCode)
	}
	var rows []struct {
		SchemaVersion int               `json:"schema_version"`
		SettingsJSON  SyncedPreferences `json:"settings_json"`
		UpdatedAt     string            `json:"updated_at"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxAPIResponseBytes)).Decode(&rows); err != nil {
		return model.CloudSyncResult{}, err
	}
	if len(rows) == 0 {
		return model.CloudSyncResult{}, errors.New("aún no tienes preferencias guardadas en la nube")
	}

	merged := ApplySyncPayload(curSettings, rows[0].SettingsJSON)
	saved, err := s.hooks.SaveSettings(merged)
	if err != nil {
		return model.CloudSyncResult{}, err
	}
	s.updateLastSync(rows[0].UpdatedAt)
	return model.CloudSyncResult{
		Direction: "pull",
		SyncedAt:  rows[0].UpdatedAt,
		Settings:  saved,
	}, nil
}

func (s *Service) updateLastSync(ts string) {
	s.mu.Lock()
	s.lastSyncAt = ts
	if s.profile != nil {
		s.profile.LastSyncAt = ts
	}
	prof := s.profile
	s.mu.Unlock()

	if s.hooks.GetSettings != nil && s.hooks.SaveSettings != nil && prof != nil {
		cfg := s.hooks.GetSettings()
		cp := *prof
		cfg.AccountProfile = &cp
		_, _ = s.hooks.SaveSettings(cfg)
	}
	s.emitStatus()
}
