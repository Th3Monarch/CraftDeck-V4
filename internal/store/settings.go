package store

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/model"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/paths"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/safefs"
)

const SettingsSchemaVersion = 8

var (
	hexColorRe     = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)
	cfCloudModelRe = regexp.MustCompile(`^@cf/[a-zA-Z0-9._-]+/[a-zA-Z0-9._-]+$`)
)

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
	mu                 sync.RWMutex
	filePath           string
	readOnly           bool
	lockTimeout        time.Duration
	lastHash           [32]byte
	hasFile            bool
	newerSchemaVersion int
	settings           model.AppSettings
}

// DefaultSettingsPath returns the platform config path for settings.json.
func DefaultSettingsPath() (string, error) {
	dir, err := paths.AppConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "settings.json"), nil
}

// DefaultSettings returns sane defaults for first-time users.
func DefaultSettings() model.AppSettings {
	return model.AppSettings{
		Language:               DetectDefaultLanguage(),
		Theme:                  "emerald",
		MinimizeToTray:         true,
		CheckUpdates:           true,
		CustomAccent:           "",
		WallpaperFile:          "",
		WallpaperBlur:          8,
		WallpaperOpacity:       30,
		CornerStyle:            "rounded",
		Density:                "comfortable",
		ConsoleFontSize:        13,
		ReduceMotion:           false,
		UserNickname:           "",
		DashboardTitle:         "",
		SoundEnabled:           true,
		SoundVolume:            70,
		NotifyOnStart:          true,
		NotifyOnStop:           true,
		NotifyOnPlayerJoin:     true,
		NotifyOnPlayerLeave:    true,
		NotifyOnChat:           true,
		NotifyOnError:          true,
		NotifyOnWarn:           false,
		NotifyOnLag:            true,
		NotifyOnCommand:        true,
		NotifyOnCrash:          true,
		GlobalMacros:           nil,
		AssistantMode:          "cloud",
		AssistantModelID:       "@cf/meta/llama-4-scout-17b-16e-instruct",
		DiscordEnabled:         true,
		DiscordShowServerName:  true,
		DiscordShowPlayerCount: true,
		UpdateChannel:          "stable",
		ShowLegacyTunnels:      true,
	}
}

// OpenSettingsStore opens SettingsStore returning any IO or JSON parse error.
// When readOnly is true, no migration write, .bak backup, or .lock file is ever created.
func OpenSettingsStore(filePath string, readOnly bool) (*SettingsStore, error) {
	ss := &SettingsStore{
		filePath:    filePath,
		readOnly:    readOnly,
		lockTimeout: defaultLockTimeout,
		settings:    DefaultSettings(),
	}
	if err := ss.loadFromDiskLocked(!readOnly); err != nil {
		return nil, err
	}
	return ss, nil
}

// NewSettingsStore opens or initializes SettingsStore (falling back to defaults on error).
func NewSettingsStore(filePath string) *SettingsStore {
	ss, err := OpenSettingsStore(filePath, false)
	if err != nil {
		return &SettingsStore{
			filePath:    filePath,
			lockTimeout: defaultLockTimeout,
			settings:    DefaultSettings(),
		}
	}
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

// SanitizeMotdTemplates cleans and bounds user-defined reusable MOTD templates.
func SanitizeMotdTemplates(list []model.MotdTemplate) []model.MotdTemplate {
	if len(list) == 0 {
		return nil
	}
	nameRepl := strings.NewReplacer("\r", "", "\n", "", "\x00", "")
	contentRepl := strings.NewReplacer("\r\n", "\n", "\r", "\n", "\x00", "")
	out := make([]model.MotdTemplate, 0, len(list))
	for i, item := range list {
		if len(out) >= 30 {
			break
		}
		name := clampUTF8(strings.TrimSpace(nameRepl.Replace(item.Name)), 36)
		rawContent := strings.TrimSpace(contentRepl.Replace(item.Content))
		if rawContent != "" {
			parts := strings.Split(rawContent, "\n")
			if len(parts) > 2 {
				rawContent = strings.Join(parts[:2], "\n")
			}
		}
		content := clampUTF8(rawContent, 300)
		if name == "" || content == "" {
			continue
		}
		id := strings.TrimSpace(nameRepl.Replace(item.ID))
		if id == "" {
			id = fmt.Sprintf("motd-%d", i+1)
		}
		if len(id) > 48 {
			id = id[:48]
		}
		out = append(out, model.MotdTemplate{
			ID:      id,
			Name:    name,
			Content: content,
		})
	}
	if len(out) == 0 {
		return nil
	}
	return out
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
	switch s.Language {
	case "es", "en", "pt", "fr", "de":
	default:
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
	if s.SoundVolume == 0 {
		s.SoundVolume = 70
	} else if s.SoundVolume < 5 {
		s.SoundVolume = 5
	} else if s.SoundVolume > 100 {
		s.SoundVolume = 100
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
	s.MotdTemplates = SanitizeMotdTemplates(s.MotdTemplates)

	switch s.AssistantMode {
	case "cloud", "instant", "external":
	default:
		// Migrate legacy "local" or empty mode to lightweight cloud mode (0 MB RAM).
		s.AssistantMode = "cloud"
	}
	modelID := strings.TrimSpace(s.AssistantModelID)
	if cfCloudModelRe.MatchString(modelID) {
		s.AssistantModelID = modelID
	} else {
		s.AssistantModelID = "@cf/meta/llama-4-scout-17b-16e-instruct"
	}
	s.AssistantExternalURL = SanitizeLoopbackURL(s.AssistantExternalURL)
	s.AssistantExternalModel = strings.TrimSpace(ctrlReplacer.Replace(s.AssistantExternalModel))
	if len(s.AssistantExternalModel) > 128 {
		s.AssistantExternalModel = s.AssistantExternalModel[:128]
	}
	if s.DiscordProfile != nil {
		p := *s.DiscordProfile
		p.ID = strings.TrimSpace(ctrlReplacer.Replace(p.ID))
		p.Username = strings.TrimSpace(ctrlReplacer.Replace(p.Username))
		p.GlobalName = strings.TrimSpace(ctrlReplacer.Replace(p.GlobalName))
		p.AvatarHash = strings.TrimSpace(ctrlReplacer.Replace(p.AvatarHash))
		p.AvatarURL = strings.TrimSpace(ctrlReplacer.Replace(p.AvatarURL))
		p.ConnectedVia = strings.TrimSpace(ctrlReplacer.Replace(p.ConnectedVia))
		p.ConnectedAt = strings.TrimSpace(ctrlReplacer.Replace(p.ConnectedAt))
		if len(p.ID) > 32 {
			p.ID = p.ID[:32]
		}
		if len(p.Username) > 64 {
			p.Username = p.Username[:64]
		}
		if len(p.GlobalName) > 64 {
			p.GlobalName = p.GlobalName[:64]
		}
		if len(p.AvatarHash) > 128 {
			p.AvatarHash = p.AvatarHash[:128]
		}
		if p.AvatarURL != "" && !strings.HasPrefix(p.AvatarURL, "https://cdn.discordapp.com/") {
			p.AvatarURL = ""
		}
		if p.ConnectedVia != "oauth" && p.ConnectedVia != "ipc" {
			p.ConnectedVia = ""
		}
		if p.ID == "" || p.Username == "" {
			s.DiscordProfile = nil
		} else {
			s.DiscordProfile = &p
		}
	}
	if s.AccountProfile != nil {
		ap := *s.AccountProfile
		ap.ID = strings.TrimSpace(ctrlReplacer.Replace(ap.ID))
		ap.Email = strings.TrimSpace(ctrlReplacer.Replace(ap.Email))
		ap.Username = strings.TrimSpace(ctrlReplacer.Replace(ap.Username))
		ap.DisplayName = strings.TrimSpace(ctrlReplacer.Replace(ap.DisplayName))
		ap.AvatarURL = strings.TrimSpace(ctrlReplacer.Replace(ap.AvatarURL))
		ap.MinecraftUUID = strings.TrimSpace(ctrlReplacer.Replace(ap.MinecraftUUID))
		ap.MinecraftUsername = strings.TrimSpace(ctrlReplacer.Replace(ap.MinecraftUsername))
		ap.DiscordID = strings.TrimSpace(ctrlReplacer.Replace(ap.DiscordID))
		ap.DiscordUsername = strings.TrimSpace(ctrlReplacer.Replace(ap.DiscordUsername))
		ap.Role = strings.TrimSpace(ctrlReplacer.Replace(ap.Role))
		ap.Plan = strings.TrimSpace(ctrlReplacer.Replace(ap.Plan))
		ap.AIQuotaTier = strings.TrimSpace(ctrlReplacer.Replace(ap.AIQuotaTier))
		ap.LastSyncAt = strings.TrimSpace(ctrlReplacer.Replace(ap.LastSyncAt))
		if len(ap.ID) > 64 {
			ap.ID = ap.ID[:64]
		}
		if len(ap.DisplayName) > 64 {
			ap.DisplayName = ap.DisplayName[:64]
		}
		if ap.AvatarURL != "" && !strings.HasPrefix(ap.AvatarURL, "https://") {
			ap.AvatarURL = ""
		}
		if ap.ID == "" {
			s.AccountProfile = nil
		} else {
			s.AccountProfile = &ap
		}
	}
	if strings.EqualFold(strings.TrimSpace(s.UpdateChannel), "beta") && s.AccountProfile != nil && s.AccountProfile.ID != "" {
		s.UpdateChannel = "beta"
	} else {
		s.UpdateChannel = "stable"
	}
	ensureProfilesInSettings(s)
}

// SanitizeLoopbackURL ensures an external local AI endpoint URL strictly targets loopback (127.0.0.1, localhost, or ::1).
func SanitizeLoopbackURL(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return ""
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return ""
	}
	if u.User != nil {
		return ""
	}
	host := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	if host != "127.0.0.1" && host != "localhost" && host != "::1" {
		return ""
	}
	u.Path = strings.TrimRight(u.Path, "/")
	u.RawQuery = ""
	u.Fragment = ""
	return u.String()
}

func (ss *SettingsStore) effectiveLockTimeout() time.Duration {
	if ss.lockTimeout > 0 {
		return ss.lockTimeout
	}
	return defaultLockTimeout
}

func (ss *SettingsStore) loadFromDiskLocked(allowMigrateWrite bool) error {
	raw, err := readFileWithRetry(ss.filePath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			ss.settings = DefaultSettings()
			ss.hasFile = false
			ss.lastHash = [32]byte{}
			ss.newerSchemaVersion = 0
			return nil
		}
		return err
	}
	parsed := persistedSettings{AppSettings: DefaultSettings()}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return err
	}
	migrated := false
	if parsed.SchemaVersion > SettingsSchemaVersion {
		// Refuse to downgrade or strip unknown fields from a newer Desktop/CLI version.
		ss.newerSchemaVersion = parsed.SchemaVersion
	} else {
		ss.newerSchemaVersion = 0
	}
	if parsed.SchemaVersion < SettingsSchemaVersion {
		if allowMigrateWrite && !ss.readOnly {
			fl, lerr := safefs.AcquireFileLock(context.Background(), ss.filePath+".lock", ss.effectiveLockTimeout())
			if lerr != nil {
				return lerr
			}
			defer func() { _ = fl.Unlock() }()
			if latestRaw, rerr := readFileWithRetry(ss.filePath); rerr == nil {
				latestParsed := persistedSettings{AppSettings: DefaultSettings()}
				if json.Unmarshal(latestRaw, &latestParsed) == nil {
					raw = latestRaw
					parsed = latestParsed
				}
			}
			if parsed.SchemaVersion > SettingsSchemaVersion {
				ss.newerSchemaVersion = parsed.SchemaVersion
			} else if parsed.SchemaVersion < SettingsSchemaVersion {
				bakPath := fmt.Sprintf("%s.v%d.bak", ss.filePath, parsed.SchemaVersion)
				_ = os.WriteFile(bakPath, raw, 0o600)
				migrated = true
			}
		}
	}
	sanitizeSettings(&parsed.AppSettings)
	ss.settings = parsed.AppSettings
	ss.lastHash = sha256.Sum256(raw)
	ss.hasFile = true
	if migrated {
		_ = ss.writeLocked(ss.settings)
	}
	return nil
}

func (ss *SettingsStore) reloadIfChanged() {
	raw, err := readFileWithRetry(ss.filePath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			ss.mu.RLock()
			hadFile := ss.hasFile
			ss.mu.RUnlock()
			if hadFile {
				ss.mu.Lock()
				if _, serr := os.Stat(ss.filePath); errors.Is(serr, os.ErrNotExist) {
					ss.settings = DefaultSettings()
					ss.hasFile = false
					ss.lastHash = [32]byte{}
				}
				ss.mu.Unlock()
			}
		}
		return
	}
	sum := sha256.Sum256(raw)

	ss.mu.RLock()
	unchanged := ss.hasFile && sum == ss.lastHash
	ss.mu.RUnlock()
	if unchanged {
		return
	}

	ss.mu.Lock()
	defer ss.mu.Unlock()
	if ss.hasFile && sum == ss.lastHash {
		return
	}
	parsed := persistedSettings{AppSettings: DefaultSettings()}
	if json.Unmarshal(raw, &parsed) != nil {
		return
	}
	if parsed.SchemaVersion > SettingsSchemaVersion {
		ss.newerSchemaVersion = parsed.SchemaVersion
	} else {
		ss.newerSchemaVersion = 0
	}
	sanitizeSettings(&parsed.AppSettings)
	ss.settings = parsed.AppSettings
	ss.lastHash = sum
	ss.hasFile = true
}

func (ss *SettingsStore) withWriteLock(fn func() error) error {
	if ss.readOnly {
		return errors.New("settings store is read-only")
	}
	ss.mu.Lock()
	defer ss.mu.Unlock()
	fl, err := safefs.AcquireFileLock(context.Background(), ss.filePath+".lock", ss.effectiveLockTimeout())
	if err != nil {
		return err
	}
	defer func() { _ = fl.Unlock() }()
	if lerr := ss.loadFromDiskLocked(false); lerr != nil && !errors.Is(lerr, os.ErrNotExist) {
		return lerr
	}
	if ss.newerSchemaVersion > SettingsSchemaVersion {
		return fmt.Errorf("%w: settings.json schemaVersion %d exceeds supported %d", ErrUnsupportedSchema, ss.newerSchemaVersion, SettingsSchemaVersion)
	}
	return fn()
}

// Get returns current global settings.
func (ss *SettingsStore) Get() model.AppSettings {
	ss.reloadIfChanged()
	ss.mu.RLock()
	defer ss.mu.RUnlock()
	return cloneAppSettings(ss.settings)
}

func (ss *SettingsStore) writeLocked(next model.AppSettings) error {
	dir := filepath.Dir(ss.filePath)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	_ = safefs.RestrictPrivatePath(dir, true)
	payload := persistedSettings{
		SchemaVersion: SettingsSchemaVersion,
		AppSettings:   next,
	}
	raw, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".settings-*.tmp")
	if err != nil {
		return err
	}
	tmp := f.Name()
	_ = safefs.RestrictPrivatePath(tmp, false)
	if _, err := f.Write(raw); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := safefs.ReplaceFile(tmp, ss.filePath); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	_ = safefs.RestrictPrivatePath(ss.filePath, false)
	ss.lastHash = sha256.Sum256(raw)
	ss.hasFile = true
	return nil
}

// Save validates and persists updated settings.
func (ss *SettingsStore) Save(next model.AppSettings) (model.AppSettings, error) {
	var saved model.AppSettings
	err := ss.withWriteLock(func() error {
		if len(next.Profiles) == 0 && len(ss.settings.Profiles) > 0 {
			next.Profiles = cloneProfiles(ss.settings.Profiles)
			next.ActiveProfileID = ss.settings.ActiveProfileID
		} else {
			next.Profiles = cloneProfiles(next.Profiles)
		}

		sanitizeSettings(&next)

		// Mirror top-level cosmetic/language/alert/macro/nickname fields into the active profile.
		if idx := findProfileIndex(next.Profiles, next.ActiveProfileID); idx >= 0 {
			next.Profiles[idx].Prefs = extractProfilePrefs(next)
			next.Profiles[idx].MinecraftNick = strings.TrimSpace(next.UserNickname)
		}

		if err := ss.writeLocked(next); err != nil {
			saved = cloneAppSettings(ss.settings)
			return err
		}
		ss.settings = next
		saved = cloneAppSettings(ss.settings)
		return nil
	})
	if err != nil {
		return saved, err
	}
	return saved, nil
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
