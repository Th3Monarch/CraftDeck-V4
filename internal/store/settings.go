package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"

	"minecraft-server-manager/internal/model"
)

const SettingsSchemaVersion = 3

var hexColorRe = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

type persistedSettings struct {
	SchemaVersion int `json:"schemaVersion"`
	model.AppSettings
}

// ThemeExportProfile is a safe, portable cosmetic subset of AppSettings (excludes macros, paths & secrets).
type ThemeExportProfile struct {
	Format           string `json:"format"`
	Version          int    `json:"version"`
	Theme            string `json:"theme"`
	CustomAccent     string `json:"customAccent,omitempty"`
	WallpaperPreset  string `json:"wallpaperPreset,omitempty"`
	WallpaperBlur    int    `json:"wallpaperBlur"`
	WallpaperOpacity int    `json:"wallpaperOpacity"`
	CornerStyle      string `json:"cornerStyle"`
	Density          string `json:"density"`
	ConsoleFontSize  int    `json:"consoleFontSize"`
	ReduceMotion     bool   `json:"reduceMotion"`
	DashboardTitle   string `json:"dashboardTitle,omitempty"`
}

// SettingsStore persists global app settings (theme, language, appearance, alerts, tray, updates).
type SettingsStore struct {
	mu       sync.RWMutex
	filePath string
	settings model.AppSettings
}

// DefaultSettingsPath returns %APPDATA%/MinecraftServerManager/settings.json.
func DefaultSettingsPath() (string, error) {
	cfgDir, err := os.UserConfigDir()
	if err != nil {
		home, herr := os.UserHomeDir()
		if herr != nil {
			return "", err
		}
		cfgDir = filepath.Join(home, ".config")
	}
	return filepath.Join(cfgDir, "MinecraftServerManager", "settings.json"), nil
}

// DefaultSettings returns sane defaults for first-time users.
func DefaultSettings() model.AppSettings {
	return model.AppSettings{
		Language:           "es",
		Theme:              "emerald",
		MinimizeToTray:     true,
		CheckUpdates:       true,
		CustomAccent:       "",
		WallpaperFile:      "",
		WallpaperBlur:      8,
		WallpaperOpacity:   30,
		CornerStyle:        "rounded",
		Density:            "comfortable",
		ConsoleFontSize:    13,
		ReduceMotion:       false,
		UserNickname:       "",
		DashboardTitle:     "",
		SoundEnabled:       true,
		NotifyOnStart:      true,
		NotifyOnPlayerJoin: true,
		NotifyOnCrash:      true,
		GlobalMacros:       nil,
	}
}

// NewSettingsStore opens or initializes SettingsStore.
func NewSettingsStore(filePath string) *SettingsStore {
	ss := &SettingsStore{
		filePath: filePath,
		settings: DefaultSettings(),
	}
	_ = ss.load()
	return ss
}

// SanitizeHexColor validates and normalizes a #RRGGBB color string, returning "" if invalid.
func SanitizeHexColor(raw string) string {
	s := strings.TrimSpace(raw)
	if hexColorRe.MatchString(s) {
		return strings.ToLower(s)
	}
	return ""
}

// SanitizeQuickCommands cleans and bounds user-defined single-line console macros.
func SanitizeQuickCommands(list []model.QuickCommand) []model.QuickCommand {
	if len(list) == 0 {
		return nil
	}
	ctrlReplacer := strings.NewReplacer("\r", "", "\n", "", "\x00", "")
	out := make([]model.QuickCommand, 0, len(list))
	for i, item := range list {
		if len(out) >= 24 {
			break
		}
		if strings.ContainsAny(item.Command, "\r\n\x00") {
			continue
		}
		label := strings.TrimSpace(ctrlReplacer.Replace(item.Label))
		cmd := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(item.Command), "/"))
		if label == "" || cmd == "" {
			continue
		}
		if len(label) > 36 {
			label = label[:36]
		}
		if len(cmd) > 256 {
			cmd = cmd[:256]
		}
		id := strings.TrimSpace(item.ID)
		if id == "" {
			id = fmt.Sprintf("macro-%d", i+1)
		}
		ico := strings.TrimSpace(item.Icon)
		if ico == "" {
			ico = "terminal"
		}
		out = append(out, model.QuickCommand{
			ID:      id,
			Label:   label,
			Command: cmd,
			Icon:    ico,
		})
	}
	return out
}

func sanitizeSettings(s *model.AppSettings) {
	if s.Language != "es" && s.Language != "en" {
		s.Language = "es"
	}
	switch s.Theme {
	case "emerald", "amethyst", "redstone", "diamond", "netherite", "oled", "light":
	default:
		s.Theme = "emerald"
	}
	if strings.EqualFold(strings.TrimSpace(s.CustomAccent), "wallpaper") {
		s.CustomAccent = "wallpaper"
	} else {
		s.CustomAccent = SanitizeHexColor(s.CustomAccent)
	}
	if s.WallpaperBlur < 0 {
		s.WallpaperBlur = 0
	}
	if s.WallpaperBlur > 24 {
		s.WallpaperBlur = 24
	}
	if s.WallpaperOpacity < 10 {
		s.WallpaperOpacity = 10
	}
	if s.WallpaperOpacity > 85 {
		s.WallpaperOpacity = 85
	}
	switch s.CornerStyle {
	case "rounded", "sharp", "pill":
	default:
		s.CornerStyle = "rounded"
	}
	switch s.Density {
	case "comfortable", "compact":
	default:
		s.Density = "comfortable"
	}
	if s.ConsoleFontSize < 11 {
		s.ConsoleFontSize = 11
	}
	if s.ConsoleFontSize > 18 {
		s.ConsoleFontSize = 18
	}
	s.UserNickname = strings.TrimSpace(s.UserNickname)
	if len(s.UserNickname) > 24 {
		s.UserNickname = s.UserNickname[:24]
	}
	s.DashboardTitle = strings.TrimSpace(s.DashboardTitle)
	if len(s.DashboardTitle) > 64 {
		s.DashboardTitle = s.DashboardTitle[:64]
	}
	ctrlReplacer := strings.NewReplacer("\r", "", "\n", "", "\x00", "")
	s.CurseForgeAPIKey = strings.TrimSpace(ctrlReplacer.Replace(s.CurseForgeAPIKey))
	if len(s.CurseForgeAPIKey) > 256 {
		s.CurseForgeAPIKey = s.CurseForgeAPIKey[:256]
	}
	s.GlobalMacros = SanitizeQuickCommands(s.GlobalMacros)
}

func (ss *SettingsStore) load() error {
	raw, err := os.ReadFile(ss.filePath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	parsed := persistedSettings{AppSettings: DefaultSettings()}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return err
	}
	sanitizeSettings(&parsed.AppSettings)
	ss.settings = parsed.AppSettings
	if parsed.SchemaVersion < SettingsSchemaVersion {
		bakPath := fmt.Sprintf("%s.v%d.bak", ss.filePath, parsed.SchemaVersion)
		_ = os.WriteFile(bakPath, raw, 0o600)
		_, _ = ss.Save(ss.settings)
	}
	return nil
}

// Get returns current global settings.
func (ss *SettingsStore) Get() model.AppSettings {
	ss.mu.RLock()
	defer ss.mu.RUnlock()
	return ss.settings
}

// Save validates and persists updated settings.
func (ss *SettingsStore) Save(next model.AppSettings) (model.AppSettings, error) {
	ss.mu.Lock()
	defer ss.mu.Unlock()

	sanitizeSettings(&next)

	if err := os.MkdirAll(filepath.Dir(ss.filePath), 0o700); err != nil {
		return ss.settings, err
	}
	payload := persistedSettings{
		SchemaVersion: SettingsSchemaVersion,
		AppSettings:   next,
	}
	raw, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return ss.settings, err
	}
	tmp := ss.filePath + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return ss.settings, err
	}
	_ = os.Remove(ss.filePath)
	if err := os.Rename(tmp, ss.filePath); err != nil {
		return ss.settings, err
	}
	ss.settings = next
	return ss.settings, nil
}

// ExportThemeProfileJSON builds a portable JSON profile containing appearance settings.
func (ss *SettingsStore) ExportThemeProfileJSON() ([]byte, error) {
	cur := ss.Get()
	wpPreset := ""
	if strings.HasPrefix(cur.WallpaperFile, "preset:") {
		wpPreset = cur.WallpaperFile
	}
	prof := ThemeExportProfile{
		Format:           "craftdeck-theme",
		Version:          1,
		Theme:            cur.Theme,
		CustomAccent:     cur.CustomAccent,
		WallpaperPreset:  wpPreset,
		WallpaperBlur:    cur.WallpaperBlur,
		WallpaperOpacity: cur.WallpaperOpacity,
		CornerStyle:      cur.CornerStyle,
		Density:          cur.Density,
		ConsoleFontSize:  cur.ConsoleFontSize,
		ReduceMotion:     cur.ReduceMotion,
		DashboardTitle:   cur.DashboardTitle,
	}
	return json.MarshalIndent(prof, "", "  ")
}

// ImportThemeProfileJSON validates a portable theme profile JSON and merges it into AppSettings.
func (ss *SettingsStore) ImportThemeProfileJSON(raw []byte) (model.AppSettings, error) {
	if len(raw) > 256*1024 {
		return ss.Get(), errors.New("el archivo de tema supera el tamaño permitido")
	}
	var prof ThemeExportProfile
	if err := json.Unmarshal(raw, &prof); err != nil {
		return ss.Get(), errors.New("el archivo JSON no tiene un formato válido")
	}
	if prof.Format != "craftdeck-theme" {
		return ss.Get(), errors.New("este archivo no es un perfil de apariencia de CraftDeck")
	}
	next := ss.Get()
	next.Theme = prof.Theme
	next.CustomAccent = prof.CustomAccent
	if strings.HasPrefix(prof.WallpaperPreset, "preset:") {
		next.WallpaperFile = prof.WallpaperPreset
	}
	if prof.WallpaperBlur > 0 || prof.WallpaperOpacity > 0 {
		next.WallpaperBlur = prof.WallpaperBlur
		next.WallpaperOpacity = prof.WallpaperOpacity
	}
	next.CornerStyle = prof.CornerStyle
	next.Density = prof.Density
	if prof.ConsoleFontSize > 0 {
		next.ConsoleFontSize = prof.ConsoleFontSize
	}
	next.ReduceMotion = prof.ReduceMotion
	if prof.DashboardTitle != "" {
		next.DashboardTitle = prof.DashboardTitle
	}
	// Security: theme profiles are strictly cosmetic and never overwrite executable GlobalMacros.
	return ss.Save(next)
}
