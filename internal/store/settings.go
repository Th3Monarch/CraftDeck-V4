package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"minecraft-server-manager/internal/model"
)

const SettingsSchemaVersion = 2

type persistedSettings struct {
	SchemaVersion int `json:"schemaVersion"`
	model.AppSettings
}

// SettingsStore persists global app settings (theme, language, tray, updates).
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
		Language:       "es",
		Theme:          "emerald",
		MinimizeToTray: true,
		CheckUpdates:   true,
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
	if parsed.Language != "es" && parsed.Language != "en" {
		parsed.Language = "es"
	}
	switch parsed.Theme {
	case "emerald", "amethyst", "redstone", "light":
	default:
		parsed.Theme = "emerald"
	}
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

	if next.Language != "es" && next.Language != "en" {
		next.Language = "es"
	}
	switch next.Theme {
	case "emerald", "amethyst", "redstone", "light":
	default:
		next.Theme = "emerald"
	}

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
