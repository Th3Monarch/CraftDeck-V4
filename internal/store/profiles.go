// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Manuel Guia (Th3Monarch) <craftdeckv4@gmail.com>

package store

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/model"
)

const (
	MaxWorkspaceProfiles  = 8
	DefaultOwnerProfileID = "default"
	DefaultProfileAvatar  = "nb_cube3d"
	DefaultProfileAccent  = "#22c55e"
)

var allowedProfileAvatars = map[string]struct{}{
	"nb_cube3d":    {},
	"nb_forest":    {},
	"nb_amethyst":  {},
	"nb_crimson":   {},
	"nb_glacier":   {},
	"nb_sakura":    {},
	"nb_cyberpunk": {},
	"nb_deepdark":  {},
	"nb_aether":    {},
	"nb_lush":      {},
	"nb_ocean":     {},
	"nb_volcano":   {},
	"nb_aurora":    {},
	"nb_desert":    {},
	"nb_steampunk": {},
	"nb_medieval":  {},
	"nb_synthwave": {},
	"emerald":      {},
	"dragon":       {},
	"crown":        {},
	"sword":        {},
	"grass":        {},
	"nether":       {},
	"compass":      {},
	"heart":        {},
	"skyblock":     {},
	"mc":           {},
	"account":      {},
}

func generateProfileID() string {
	b := make([]byte, 4)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("prof-%d", time.Now().UnixNano())
	}
	return "prof-" + hex.EncodeToString(b)
}

func extractProfilePrefs(s model.AppSettings) model.WorkspaceProfilePrefs {
	var macros []model.QuickCommand
	if len(s.GlobalMacros) > 0 {
		macros = append([]model.QuickCommand(nil), s.GlobalMacros...)
	}
	var motdTpls []model.MotdTemplate
	if len(s.MotdTemplates) > 0 {
		motdTpls = append([]model.MotdTemplate(nil), s.MotdTemplates...)
	}
	return model.WorkspaceProfilePrefs{
		Language:           s.Language,
		Theme:              s.Theme,
		CustomAccent:       s.CustomAccent,
		WallpaperFile:      s.WallpaperFile,
		WallpaperBlur:      s.WallpaperBlur,
		WallpaperOpacity:   s.WallpaperOpacity,
		CornerStyle:        s.CornerStyle,
		Density:            s.Density,
		ConsoleFontSize:    s.ConsoleFontSize,
		ReduceMotion:       s.ReduceMotion,
		DashboardTitle:     s.DashboardTitle,
		SoundEnabled:        s.SoundEnabled,
		SoundVolume:         s.SoundVolume,
		NotifyOnStart:       s.NotifyOnStart,
		NotifyOnStop:        s.NotifyOnStop,
		NotifyOnPlayerJoin:  s.NotifyOnPlayerJoin,
		NotifyOnPlayerLeave: s.NotifyOnPlayerLeave,
		NotifyOnChat:        s.NotifyOnChat,
		NotifyOnError:       s.NotifyOnError,
		NotifyOnWarn:        s.NotifyOnWarn,
		NotifyOnLag:         s.NotifyOnLag,
		NotifyOnCommand:     s.NotifyOnCommand,
		NotifyOnCrash:       s.NotifyOnCrash,
		GlobalMacros:        macros,
		MotdTemplates:       motdTpls,
	}
}

func applyProfilePrefs(dst *model.AppSettings, p model.WorkspaceProfilePrefs, mcNick string) {
	if p.Language != "" {
		dst.Language = p.Language
	}
	if p.Theme != "" {
		dst.Theme = p.Theme
	}
	dst.CustomAccent = p.CustomAccent
	dst.WallpaperFile = p.WallpaperFile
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
	if p.SoundVolume > 0 {
		dst.SoundVolume = p.SoundVolume
	} else {
		dst.SoundVolume = 70
	}
	dst.NotifyOnStart = p.NotifyOnStart
	dst.NotifyOnStop = p.NotifyOnStop
	dst.NotifyOnPlayerJoin = p.NotifyOnPlayerJoin
	dst.NotifyOnPlayerLeave = p.NotifyOnPlayerLeave
	dst.NotifyOnChat = p.NotifyOnChat
	dst.NotifyOnError = p.NotifyOnError
	dst.NotifyOnWarn = p.NotifyOnWarn
	dst.NotifyOnLag = p.NotifyOnLag
	dst.NotifyOnCommand = p.NotifyOnCommand
	dst.NotifyOnCrash = p.NotifyOnCrash
	if len(p.GlobalMacros) > 0 {
		dst.GlobalMacros = append([]model.QuickCommand(nil), p.GlobalMacros...)
	} else {
		dst.GlobalMacros = nil
	}
	if len(p.MotdTemplates) > 0 {
		dst.MotdTemplates = append([]model.MotdTemplate(nil), p.MotdTemplates...)
	} else {
		dst.MotdTemplates = nil
	}
	dst.UserNickname = strings.TrimSpace(mcNick)
}

func sanitizeProfileAvatar(raw string) string {
	key := strings.TrimSpace(raw)
	if _, ok := allowedProfileAvatars[key]; ok {
		return key
	}
	return DefaultProfileAvatar
}

func sanitizeWorkspaceProfilePrefs(p *model.WorkspaceProfilePrefs, fallback model.AppSettings) {
	ctrlReplacer := strings.NewReplacer("\r", "", "\n", "", "\x00", "")
	switch p.Language {
	case "es", "en", "pt", "fr", "de":
	default:
		if fallback.Language != "" {
			p.Language = fallback.Language
		} else {
			p.Language = "es"
		}
	}
	switch p.Theme {
	case "emerald", "amethyst", "redstone", "diamond", "netherite", "oled", "light":
	default:
		if fallback.Theme != "" {
			p.Theme = fallback.Theme
		} else {
			p.Theme = "emerald"
		}
	}
	if strings.EqualFold(strings.TrimSpace(p.CustomAccent), "wallpaper") {
		p.CustomAccent = "wallpaper"
	} else {
		p.CustomAccent = SanitizeHexColor(p.CustomAccent)
	}
	p.WallpaperFile = strings.TrimSpace(ctrlReplacer.Replace(p.WallpaperFile))
	if p.WallpaperBlur < 0 {
		p.WallpaperBlur = 0
	}
	if p.WallpaperBlur > 24 {
		p.WallpaperBlur = 24
	}
	if p.WallpaperOpacity == 0 {
		p.WallpaperOpacity = 30
	} else if p.WallpaperOpacity < 10 {
		p.WallpaperOpacity = 10
	} else if p.WallpaperOpacity > 85 {
		p.WallpaperOpacity = 85
	}
	switch p.CornerStyle {
	case "rounded", "sharp", "pill":
	default:
		p.CornerStyle = "rounded"
	}
	switch p.Density {
	case "comfortable", "compact":
	default:
		p.Density = "comfortable"
	}
	if p.ConsoleFontSize == 0 {
		p.ConsoleFontSize = 13
	} else if p.ConsoleFontSize < 11 {
		p.ConsoleFontSize = 11
	} else if p.ConsoleFontSize > 18 {
		p.ConsoleFontSize = 18
	}
	if p.SoundVolume == 0 {
		if fallback.SoundVolume > 0 {
			p.SoundVolume = fallback.SoundVolume
		} else {
			p.SoundVolume = 70
		}
		p.NotifyOnStop = true
		p.NotifyOnPlayerLeave = true
		p.NotifyOnChat = true
		p.NotifyOnError = true
		p.NotifyOnWarn = false
		p.NotifyOnLag = true
		p.NotifyOnCommand = true
	} else if p.SoundVolume < 5 {
		p.SoundVolume = 5
	} else if p.SoundVolume > 100 {
		p.SoundVolume = 100
	}
	p.DashboardTitle = strings.TrimSpace(ctrlReplacer.Replace(p.DashboardTitle))
	if len(p.DashboardTitle) > 64 {
		p.DashboardTitle = p.DashboardTitle[:64]
	}
	p.GlobalMacros = SanitizeQuickCommands(p.GlobalMacros)
	p.MotdTemplates = SanitizeMotdTemplates(p.MotdTemplates)
}

func clampUTF8(s string, maxChars int) string {
	r := []rune(s)
	if len(r) > maxChars {
		return string(r[:maxChars])
	}
	return s
}

func sanitizeWorkspaceProfile(p *model.WorkspaceProfile, fallback model.AppSettings) {
	ctrlReplacer := strings.NewReplacer("\r", "", "\n", "", "\x00", "")
	p.ID = strings.TrimSpace(ctrlReplacer.Replace(p.ID))
	if p.ID == "" {
		p.ID = generateProfileID()
	}
	if len(p.ID) > 48 {
		p.ID = p.ID[:48]
	}
	p.Name = clampUTF8(strings.TrimSpace(ctrlReplacer.Replace(p.Name)), 24)
	if p.Name == "" {
		p.Name = "Perfil"
	}
	p.Avatar = sanitizeProfileAvatar(p.Avatar)
	p.AccentColor = SanitizeHexColor(p.AccentColor)
	if p.AccentColor == "" {
		p.AccentColor = DefaultProfileAccent
	}
	p.MinecraftNick = clampUTF8(strings.TrimSpace(ctrlReplacer.Replace(p.MinecraftNick)), 24)
	if strings.TrimSpace(p.CreatedAt) == "" {
		p.CreatedAt = time.Now().UTC().Format(time.RFC3339)
	}
	sanitizeWorkspaceProfilePrefs(&p.Prefs, fallback)
}

func defaultOwnerDisplayName(s *model.AppSettings) string {
	if s.AccountProfile != nil {
		if n := strings.TrimSpace(s.AccountProfile.DisplayName); n != "" {
			return clampUTF8(n, 24)
		}
		if n := strings.TrimSpace(s.AccountProfile.MinecraftUsername); n != "" {
			return clampUTF8(n, 24)
		}
		if n := strings.TrimSpace(s.AccountProfile.Username); n != "" {
			return clampUTF8(n, 24)
		}
	}
	if s.DiscordProfile != nil {
		if n := strings.TrimSpace(s.DiscordProfile.GlobalName); n != "" {
			return clampUTF8(n, 24)
		}
		if n := strings.TrimSpace(s.DiscordProfile.Username); n != "" {
			return clampUTF8(n, 24)
		}
	}
	if n := strings.TrimSpace(s.UserNickname); n != "" {
		return clampUTF8(n, 24)
	}
	return "Principal"
}

func ensureProfilesInSettings(s *model.AppSettings) {
	now := time.Now().UTC().Format(time.RFC3339)
	if len(s.Profiles) == 0 {
		s.Profiles = []model.WorkspaceProfile{
			{
				ID:            DefaultOwnerProfileID,
				Name:          defaultOwnerDisplayName(s),
				Avatar:        DefaultProfileAvatar,
				AccentColor:   DefaultProfileAccent,
				MinecraftNick: strings.TrimSpace(s.UserNickname),
				IsOwner:       true,
				CreatedAt:     now,
				LastUsedAt:    now,
				Prefs:         extractProfilePrefs(*s),
			},
		}
		s.ActiveProfileID = DefaultOwnerProfileID
		return
	}

	seen := make(map[string]struct{}, len(s.Profiles))
	cleaned := make([]model.WorkspaceProfile, 0, len(s.Profiles))
	hasOwner := false
	for i := range s.Profiles {
		if len(cleaned) >= MaxWorkspaceProfiles {
			break
		}
		p := s.Profiles[i]
		sanitizeWorkspaceProfile(&p, *s)
		if _, dup := seen[p.ID]; dup {
			p.ID = generateProfileID()
		}
		seen[p.ID] = struct{}{}
		if p.IsOwner {
			hasOwner = true
		}
		cleaned = append(cleaned, p)
	}
	if !hasOwner && len(cleaned) > 0 {
		cleaned[0].IsOwner = true
	}
	s.Profiles = cleaned

	activeFound := false
	for _, p := range s.Profiles {
		if p.ID == s.ActiveProfileID {
			activeFound = true
			break
		}
	}
	if !activeFound && len(s.Profiles) > 0 {
		s.ActiveProfileID = s.Profiles[0].ID
	}
}

func cloneProfiles(in []model.WorkspaceProfile) []model.WorkspaceProfile {
	if len(in) == 0 {
		return nil
	}
	out := make([]model.WorkspaceProfile, len(in))
	for i, p := range in {
		cp := p
		if len(p.Prefs.GlobalMacros) > 0 {
			cp.Prefs.GlobalMacros = append([]model.QuickCommand(nil), p.Prefs.GlobalMacros...)
		}
		if len(p.Prefs.MotdTemplates) > 0 {
			cp.Prefs.MotdTemplates = append([]model.MotdTemplate(nil), p.Prefs.MotdTemplates...)
		}
		out[i] = cp
	}
	return out
}

func findProfileIndex(profiles []model.WorkspaceProfile, id string) int {
	for i := range profiles {
		if profiles[i].ID == id {
			return i
		}
	}
	return -1
}

// EnsureProfilesReady ensures at least one valid workspace profile exists and persists it if migrated.
func (ss *SettingsStore) EnsureProfilesReady() string {
	var active string
	_ = ss.withWriteLock(func() error {
		beforeLen := len(ss.settings.Profiles)
		beforeActive := ss.settings.ActiveProfileID
		ensureProfilesInSettings(&ss.settings)
		if beforeLen != len(ss.settings.Profiles) || beforeActive != ss.settings.ActiveProfileID {
			_ = ss.writeLocked(ss.settings)
		}
		active = ss.settings.ActiveProfileID
		return nil
	})
	if active == "" {
		return ss.ActiveProfileID()
	}
	return active
}

// ActiveProfileID returns the ID of the currently selected workspace profile.
func (ss *SettingsStore) ActiveProfileID() string {
	ss.reloadIfChanged()
	ss.mu.RLock()
	defer ss.mu.RUnlock()
	return ss.settings.ActiveProfileID
}

// SwitchProfile snapshots the outgoing profile's prefs, activates profileID, and applies its prefs.
func (ss *SettingsStore) SwitchProfile(profileID string) (model.WorkspaceProfile, model.AppSettings, error) {
	var outProf model.WorkspaceProfile
	var outSettings model.AppSettings
	err := ss.withWriteLock(func() error {
		ensureProfilesInSettings(&ss.settings)
		next := ss.settings
		next.Profiles = cloneProfiles(ss.settings.Profiles)

		targetIdx := findProfileIndex(next.Profiles, strings.TrimSpace(profileID))
		if targetIdx < 0 {
			outSettings = cloneAppSettings(ss.settings)
			return fmt.Errorf("perfil no encontrado: %s", profileID)
		}

		// Snapshot current top-level preferences into the currently active profile before switching away.
		if oldIdx := findProfileIndex(next.Profiles, next.ActiveProfileID); oldIdx >= 0 {
			next.Profiles[oldIdx].Prefs = extractProfilePrefs(next)
			next.Profiles[oldIdx].MinecraftNick = strings.TrimSpace(next.UserNickname)
		}

		now := time.Now().UTC().Format(time.RFC3339)
		next.ActiveProfileID = next.Profiles[targetIdx].ID
		next.Profiles[targetIdx].LastUsedAt = now
		applyProfilePrefs(&next, next.Profiles[targetIdx].Prefs, next.Profiles[targetIdx].MinecraftNick)
		sanitizeSettings(&next)

		if err := ss.writeLocked(next); err != nil {
			outSettings = cloneAppSettings(ss.settings)
			return err
		}
		ss.settings = next
		outProf = next.Profiles[targetIdx]
		outSettings = cloneAppSettings(next)
		return nil
	})
	return outProf, outSettings, err
}

// CreateProfile adds a new workspace sub-profile (up to MaxWorkspaceProfiles).
func (ss *SettingsStore) CreateProfile(req model.CreateWorkspaceProfileRequest) (model.WorkspaceProfile, model.AppSettings, error) {
	var outProf model.WorkspaceProfile
	var outSettings model.AppSettings
	err := ss.withWriteLock(func() error {
		ensureProfilesInSettings(&ss.settings)
		name := clampUTF8(strings.TrimSpace(req.Name), 24)
		if name == "" {
			outSettings = cloneAppSettings(ss.settings)
			return errors.New("escribe un nombre para el perfil")
		}
		if len(ss.settings.Profiles) >= MaxWorkspaceProfiles {
			outSettings = cloneAppSettings(ss.settings)
			return fmt.Errorf("máximo %d perfiles permitidos", MaxWorkspaceProfiles)
		}

		next := ss.settings
		next.Profiles = cloneProfiles(ss.settings.Profiles)

		defaults := DefaultSettings()
		prefs := extractProfilePrefs(defaults)
		if strings.TrimSpace(req.Theme) != "" {
			prefs.Theme = strings.TrimSpace(req.Theme)
		}
		if strings.TrimSpace(req.Language) != "" {
			prefs.Language = strings.TrimSpace(req.Language)
		} else if next.Language != "" {
			prefs.Language = next.Language
		}

		now := time.Now().UTC().Format(time.RFC3339)
		prof := model.WorkspaceProfile{
			ID:            generateProfileID(),
			Name:          name,
			Avatar:        req.Avatar,
			AccentColor:   req.AccentColor,
			MinecraftNick: req.MinecraftNick,
			IsOwner:       false,
			CreatedAt:     now,
			LastUsedAt:    now,
			Prefs:         prefs,
		}
		sanitizeWorkspaceProfile(&prof, next)
		next.Profiles = append(next.Profiles, prof)

		if err := ss.writeLocked(next); err != nil {
			outSettings = cloneAppSettings(ss.settings)
			return err
		}
		ss.settings = next
		outProf = prof
		outSettings = cloneAppSettings(next)
		return nil
	})
	return outProf, outSettings, err
}

// UpdateProfile edits an existing profile's display metadata (name, avatar, accent, Minecraft nick).
func (ss *SettingsStore) UpdateProfile(req model.UpdateWorkspaceProfileRequest) (model.WorkspaceProfile, model.AppSettings, error) {
	var outProf model.WorkspaceProfile
	var outSettings model.AppSettings
	err := ss.withWriteLock(func() error {
		ensureProfilesInSettings(&ss.settings)
		next := ss.settings
		next.Profiles = cloneProfiles(ss.settings.Profiles)

		idx := findProfileIndex(next.Profiles, strings.TrimSpace(req.ID))
		if idx < 0 {
			outSettings = cloneAppSettings(ss.settings)
			return fmt.Errorf("perfil no encontrado: %s", req.ID)
		}
		if strings.TrimSpace(req.Name) == "" {
			outSettings = cloneAppSettings(ss.settings)
			return errors.New("el nombre del perfil no puede estar vacío")
		}

		p := next.Profiles[idx]
		p.Name = req.Name
		p.Avatar = req.Avatar
		p.AccentColor = req.AccentColor
		p.MinecraftNick = req.MinecraftNick
		sanitizeWorkspaceProfile(&p, next)
		next.Profiles[idx] = p

		if next.ActiveProfileID == p.ID {
			next.UserNickname = p.MinecraftNick
		}

		if err := ss.writeLocked(next); err != nil {
			outSettings = cloneAppSettings(ss.settings)
			return err
		}
		ss.settings = next
		outProf = p
		outSettings = cloneAppSettings(next)
		return nil
	})
	return outProf, outSettings, err
}

// DeleteProfile removes a profile (requires at least 1 remaining) and returns the fallback profile ID.
func (ss *SettingsStore) DeleteProfile(profileID string) (string, model.AppSettings, error) {
	var fallbackID string
	var outSettings model.AppSettings
	err := ss.withWriteLock(func() error {
		ensureProfilesInSettings(&ss.settings)
		if len(ss.settings.Profiles) <= 1 {
			outSettings = cloneAppSettings(ss.settings)
			return errors.New("debe existir al menos un perfil")
		}

		targetID := strings.TrimSpace(profileID)
		idx := findProfileIndex(ss.settings.Profiles, targetID)
		if idx < 0 {
			outSettings = cloneAppSettings(ss.settings)
			return fmt.Errorf("perfil no encontrado: %s", profileID)
		}

		next := ss.settings
		orig := cloneProfiles(ss.settings.Profiles)
		filtered := make([]model.WorkspaceProfile, 0, len(orig)-1)
		hasOwner := false
		for _, p := range orig {
			if p.ID == targetID {
				continue
			}
			if p.IsOwner {
				hasOwner = true
			}
			filtered = append(filtered, p)
		}
		if !hasOwner {
			filtered[0].IsOwner = true
		}

		fb := filtered[0].ID
		for _, p := range filtered {
			if p.IsOwner {
				fb = p.ID
				break
			}
		}

		next.Profiles = filtered
		if next.ActiveProfileID == targetID {
			next.ActiveProfileID = fb
			if fIdx := findProfileIndex(next.Profiles, fb); fIdx >= 0 {
				applyProfilePrefs(&next, next.Profiles[fIdx].Prefs, next.Profiles[fIdx].MinecraftNick)
			}
			sanitizeSettings(&next)
		}

		if err := ss.writeLocked(next); err != nil {
			outSettings = cloneAppSettings(ss.settings)
			return err
		}
		ss.settings = next
		fallbackID = fb
		outSettings = cloneAppSettings(next)
		return nil
	})
	return fallbackID, outSettings, err
}

func cloneAppSettings(s model.AppSettings) model.AppSettings {
	cp := s
	cp.Profiles = cloneProfiles(s.Profiles)
	if len(s.GlobalMacros) > 0 {
		cp.GlobalMacros = append([]model.QuickCommand(nil), s.GlobalMacros...)
	}
	if len(s.MotdTemplates) > 0 {
		cp.MotdTemplates = append([]model.MotdTemplate(nil), s.MotdTemplates...)
	}
	return cp
}
