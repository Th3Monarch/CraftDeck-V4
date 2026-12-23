// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Manuel Guia (Th3Monarch) <craftdeckv4@gmail.com>

package discord

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/model"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/safenet"
)

const (
	// DefaultClientID is CraftDeck's official public Discord Application ID.
	DefaultClientID = "1582125848331292769"
	// OAuthCallbackAddr is the loopback address used briefly during OAuth2 PKCE login.
	OAuthCallbackAddr = "127.0.0.1:42891"
	// OAuthRedirectURI must match the Redirect URI registered in Discord Developer Portal.
	OAuthRedirectURI = "http://127.0.0.1:42891/discord/callback"
	// LargeImageKey matches the Rich Presence asset uploaded to Discord Developer Portal.
	LargeImageKey = "craftdeck_logo"

	discordAuthorizeURL = "https://discord.com/api/oauth2/authorize"
	discordTokenURL     = "https://discord.com/api/oauth2/token"
	discordMeURL        = "https://discord.com/api/v10/users/@me"
)

// ActivitySnapshot captures live CraftDeck state used to build Discord Rich Presence.
type ActivitySnapshot struct {
	Language      string
	TotalServers  int
	RunningCount  int
	ServerName    string
	ServerType    string
	MCVersion     string
	PlayersOnline int
	MaxPlayers    int
	StartedAtUnix int64
}

// Hooks connects the Discord service to CraftDeck settings, browser launcher, and UI events.
type Hooks struct {
	GetSettings    func() model.AppSettings
	SaveSettings   func(model.AppSettings) (model.AppSettings, error)
	OpenBrowser    func(url string)
	BuildSnapshot  func() ActivitySnapshot
	OnStatusChange func(model.DiscordStatus)
}

// Service manages Discord OAuth2 PKCE login (profile) and local IPC Rich Presence (activity).
type Service struct {
	clientID   string
	hooks      Hooks
	httpClient *http.Client

	mu             sync.Mutex
	ipcConn        ipcTransport
	ipcConnected   bool
	lastPresence   model.DiscordPresenceState
	loginActive    bool
	syncCh         chan struct{}
	loopCancel     context.CancelFunc
	sessionStart   int64
	lastSentKey    string
}

// NewService constructs a Discord integration service using CraftDeck's public Application ID.
func NewService(hooks Hooks) *Service {
	return &Service{
		clientID: DefaultClientID,
		hooks:    hooks,
		httpClient: &http.Client{
			Timeout:       15 * time.Second,
			Transport:     safenet.NewSafeTransport(12 * time.Second),
			CheckRedirect: safenet.CheckRedirect([]string{"discord.com"}),
		},
		syncCh:       make(chan struct{}, 1),
		sessionStart: time.Now().Unix(),
	}
}

// BuildAvatarURL returns the Discord CDN avatar URL for a user (falling back to Discord's default embed avatar).
func BuildAvatarURL(userID, avatarHash string) string {
	id := strings.TrimSpace(userID)
	hash := strings.TrimSpace(avatarHash)
	if id != "" && hash != "" {
		return fmt.Sprintf("https://cdn.discordapp.com/avatars/%s/%s.png?size=128", id, hash)
	}
	idx := uint64(0)
	if n, err := strconv.ParseUint(id, 10, 64); err == nil {
		idx = (n >> 22) % 6
	}
	return fmt.Sprintf("https://cdn.discordapp.com/embed/avatars/%d.png", idx)
}

func engineLabel(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "papermc", "paper":
		return "PaperMC"
	case "purpur":
		return "Purpur"
	case "folia":
		return "Folia"
	case "spigot":
		return "Spigot"
	case "vanilla":
		return "Vanilla"
	case "fabric":
		return "Fabric"
	case "quilt":
		return "Quilt"
	case "forge":
		return "Forge"
	case "neoforge":
		return "NeoForge"
	case "arclight":
		return "Arclight"
	case "mohist":
		return "Mohist"
	default:
		if raw == "" {
			return "Minecraft"
		}
		return raw
	}
}

// FormatPresence produces localized, privacy-safe Discord Rich Presence strings (never includes IPs or tunnel URLs).
func FormatPresence(lang string, snap ActivitySnapshot, showServerName, showPlayers bool) (details, state, largeText string) {
	largeText = "CraftDeck"
	if snap.RunningCount > 0 {
		eng := engineLabel(snap.ServerType)
		ver := strings.TrimSpace(snap.MCVersion)
		engineVer := eng
		if ver != "" {
			engineVer = fmt.Sprintf("%s %s", eng, ver)
		}
		srvName := strings.TrimSpace(snap.ServerName)
		if len(srvName) > 48 {
			srvName = srvName[:48]
		}
		playerPart := ""
		if showPlayers && snap.MaxPlayers > 0 {
			switch lang {
			case "en":
				playerPart = fmt.Sprintf(" · %d/%d players", snap.PlayersOnline, snap.MaxPlayers)
			case "pt":
				playerPart = fmt.Sprintf(" · %d/%d jogadores", snap.PlayersOnline, snap.MaxPlayers)
			case "fr":
				playerPart = fmt.Sprintf(" · %d/%d joueurs", snap.PlayersOnline, snap.MaxPlayers)
			case "de":
				playerPart = fmt.Sprintf(" · %d/%d Spieler", snap.PlayersOnline, snap.MaxPlayers)
			default:
				playerPart = fmt.Sprintf(" · %d/%d jugadores", snap.PlayersOnline, snap.MaxPlayers)
			}
		}
		if showServerName && srvName != "" {
			switch lang {
			case "en":
				details = fmt.Sprintf("Hosting %s", srvName)
			case "pt":
				details = fmt.Sprintf("Gerenciando %s", srvName)
			case "fr":
				details = fmt.Sprintf("Héberge %s", srvName)
			case "de":
				details = fmt.Sprintf("Verwaltet %s", srvName)
			default:
				details = fmt.Sprintf("Administrando %s", srvName)
			}
		} else {
			switch lang {
			case "en":
				details = "Running a Minecraft server"
			case "pt":
				details = "Executando servidor Minecraft"
			case "fr":
				details = "Serveur Minecraft en ligne"
			case "de":
				details = "Minecraft-Server läuft"
			default:
				details = "Ejecutando servidor Minecraft"
			}
		}
		state = engineVer + playerPart
		largeText = "CraftDeck · " + engineVer
		return details, state, largeText
	}

	switch lang {
	case "en":
		details = "In CraftDeck"
		if snap.TotalServers == 1 {
			state = "1 server configured"
		} else if snap.TotalServers > 1 {
			state = fmt.Sprintf("%d servers configured", snap.TotalServers)
		} else {
			state = "Ready to create a server"
		}
	case "pt":
		details = "No CraftDeck"
		if snap.TotalServers == 1 {
			state = "1 servidor configurado"
		} else if snap.TotalServers > 1 {
			state = fmt.Sprintf("%d servidores configurados", snap.TotalServers)
		} else {
			state = "Pronto para criar um servidor"
		}
	case "fr":
		details = "Sur CraftDeck"
		if snap.TotalServers == 1 {
			state = "1 serveur configuré"
		} else if snap.TotalServers > 1 {
			state = fmt.Sprintf("%d serveurs configurés", snap.TotalServers)
		} else {
			state = "Prêt à créer un serveur"
		}
	case "de":
		details = "In CraftDeck"
		if snap.TotalServers == 1 {
			state = "1 Server eingerichtet"
		} else if snap.TotalServers > 1 {
			state = fmt.Sprintf("%d Server eingerichtet", snap.TotalServers)
		} else {
			state = "Bereit für einen neuen Server"
		}
	default:
		details = "En CraftDeck"
		if snap.TotalServers == 1 {
			state = "1 servidor configurado"
		} else if snap.TotalServers > 1 {
			state = fmt.Sprintf("%d servidores configurados", snap.TotalServers)
		} else {
			state = "Listo para crear un servidor"
		}
	}
	return details, state, largeText
}

// Status returns the current Discord login profile, privacy toggles, and live Rich Presence state.
func (s *Service) Status() model.DiscordStatus {
	var cfg model.AppSettings
	if s.hooks.GetSettings != nil {
		cfg = s.hooks.GetSettings()
	}
	s.mu.Lock()
	ipcConn := s.ipcConnected
	pres := s.lastPresence
	s.mu.Unlock()

	if pres.Details == "" && s.hooks.BuildSnapshot != nil {
		snap := s.hooks.BuildSnapshot()
		d, st, lt := FormatPresence(snap.Language, snap, cfg.DiscordShowServerName, cfg.DiscordShowPlayerCount)
		pres.Details = d
		pres.State = st
		pres.LargeImageText = lt
		pres.ServerName = snap.ServerName
		pres.PlayersOnline = snap.PlayersOnline
		pres.MaxPlayers = snap.MaxPlayers
		pres.StartTimestamp = snap.StartedAtUnix
	}
	pres.IPCConnected = ipcConn
	pres.Enabled = cfg.DiscordEnabled

	var profileCopy *model.DiscordProfile
	if cfg.DiscordProfile != nil {
		cp := *cfg.DiscordProfile
		profileCopy = &cp
	}

	return model.DiscordStatus{
		ClientID:        s.clientID,
		LoggedIn:        profileCopy != nil && profileCopy.ID != "",
		Profile:         profileCopy,
		Presence:        pres,
		Enabled:         cfg.DiscordEnabled,
		ShowServerName:  cfg.DiscordShowServerName,
		ShowPlayerCount: cfg.DiscordShowPlayerCount,
	}
}

func (s *Service) emitStatus() {
	if s.hooks.OnStatusChange != nil {
		s.hooks.OnStatusChange(s.Status())
	}
}

// Start launches the background Discord Desktop IPC watcher and Rich Presence updater.
func (s *Service) Start(ctx context.Context) {
	s.mu.Lock()
	if s.loopCancel != nil {
		s.mu.Unlock()
		return
	}
	loopCtx, cancel := context.WithCancel(ctx)
	s.loopCancel = cancel
	s.mu.Unlock()

	go s.runIPCLoop(loopCtx)
}

// SyncActivity wakes the background IPC loop immediately to publish the latest state.
func (s *Service) SyncActivity() {
	select {
	case s.syncCh <- struct{}{}:
	default:
	}
}

// Logout clears the stored Discord profile and clears active Rich Presence.
func (s *Service) Logout() error {
	if s.hooks.GetSettings != nil && s.hooks.SaveSettings != nil {
		cfg := s.hooks.GetSettings()
		cfg.DiscordProfile = nil
		if _, err := s.hooks.SaveSettings(cfg); err != nil {
			return err
		}
	}
	s.mu.Lock()
	conn := s.ipcConn
	s.lastSentKey = ""
	s.mu.Unlock()
	if conn != nil {
		_ = sendClearActivity(conn)
	}
	s.emitStatus()
	return nil
}

// Shutdown stops the IPC background loop, clears Rich Presence, and closes any open pipe/socket.
func (s *Service) Shutdown() {
	s.mu.Lock()
	cancel := s.loopCancel
	s.loopCancel = nil
	conn := s.ipcConn
	s.ipcConn = nil
	s.ipcConnected = false
	s.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	if conn != nil {
		_ = sendClearActivity(conn)
		_ = conn.Close()
	}
}
