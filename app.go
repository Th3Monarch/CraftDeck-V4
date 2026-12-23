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
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	goruntime "runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/shirou/gopsutil/v4/disk"
	"github.com/shirou/gopsutil/v4/mem"
	"github.com/wailsapp/wails/v2/pkg/options"
	wailsRuntime "github.com/wailsapp/wails/v2/pkg/runtime"

	"minecraft-server-manager/internal/account"
	"minecraft-server-manager/internal/assistant"
	"minecraft-server-manager/internal/backup"
	"minecraft-server-manager/internal/connect"
	"minecraft-server-manager/internal/craftdeckpkg"
	"minecraft-server-manager/internal/curseforge"
	"minecraft-server-manager/internal/diagnostics"
	"minecraft-server-manager/internal/discord"
	"minecraft-server-manager/internal/downloader"
	"minecraft-server-manager/internal/files"
	"minecraft-server-manager/internal/gdrive"
	"minecraft-server-manager/internal/java"
	"minecraft-server-manager/internal/media"
	"minecraft-server-manager/internal/model"
	"minecraft-server-manager/internal/modpacks"
	"minecraft-server-manager/internal/modrinth"
	"minecraft-server-manager/internal/network"
	"minecraft-server-manager/internal/runner"
	"minecraft-server-manager/internal/scheduler"
	"minecraft-server-manager/internal/serverfiles"
	"minecraft-server-manager/internal/store"
	"minecraft-server-manager/internal/tray"
	"minecraft-server-manager/internal/updater"
	"minecraft-server-manager/internal/worlds"
)

// App is the Wails-bound backend facade exposed to the TypeScript frontend.
type App struct {
	ctx        context.Context
	store      *store.Store
	settings   *store.SettingsStore
	media      *media.Store
	downloader *downloader.Service
	modrinth   *modrinth.Service
	curseforge *curseforge.Service
	modpacks   *modpacks.Service
	network    *network.Manager
	connect    *connect.Service
	runner     *runner.Manager
	scheduler  *scheduler.Service
	assistant  *assistant.Service
	account    *account.Service
	gdrive     *gdrive.Service
	discord    *discord.Service
	trayCtrl        *tray.Controller
	trayNoticeShown atomic.Bool
	forceQuit       atomic.Bool

	dlMu     sync.Mutex
	dlCancel context.CancelFunc
	dlActive bool

	pkgMu     sync.Mutex
	pkgCancel context.CancelFunc
	pkgActive bool

	pendingPkgMu   sync.Mutex
	pendingPkgPath string

	opMu      sync.Mutex
	activeOps map[string]bool
}

func (a *App) beginOp(key, busyMsg string) (func(), error) {
	a.opMu.Lock()
	if a.activeOps == nil {
		a.activeOps = make(map[string]bool)
	}
	if a.activeOps[key] {
		a.opMu.Unlock()
		return nil, errors.New(busyMsg)
	}
	a.activeOps[key] = true
	a.opMu.Unlock()
	return func() {
		a.opMu.Lock()
		delete(a.activeOps, key)
		a.opMu.Unlock()
	}, nil
}

// NewApp constructs the application backend.
func NewApp() *App {
	storePath, err := store.DefaultStorePath()
	if err != nil {
		storePath = "instances.json"
	}
	st, err := store.New(storePath)
	if err != nil {
		st, _ = store.New(storePath + ".recovered")
	}

	settingsPath, err := store.DefaultSettingsPath()
	if err != nil {
		settingsPath = "settings.json"
	}
	settingsStore := store.NewSettingsStore(settingsPath)
	defaultProfileID := settingsStore.EnsureProfilesReady()
	_ = st.AssignOrphanServers(defaultProfileID)

	mediaDir, err := media.DefaultMediaDir()
	if err != nil {
		mediaDir = "media"
	}
	mediaStore := media.NewStore(mediaDir)

	cfSvc := curseforge.NewService(func() string { return settingsStore.Get().CurseForgeAPIKey })
	mrSvc := modrinth.NewService()
	dlSvc := downloader.NewService()
	a := &App{
		store:          st,
		settings:       settingsStore,
		media:          mediaStore,
		downloader:     dlSvc,
		modrinth:       mrSvc,
		curseforge:     cfSvc,
		modpacks:       modpacks.NewService(mrSvc, cfSvc, dlSvc),
		pendingPkgPath: craftdeckpkg.FindPackageArg(os.Args[1:]),
	}

	a.network = network.NewManager(func(ts model.TunnelStatus) {
		if a.ctx != nil {
			wailsRuntime.EventsEmit(a.ctx, "tunnel:status", ts)
		}
	})

	a.connect = connect.NewService(connect.Hooks{
		GetServer:    a.store.Get,
		SaveServer:   a.store.Update,
		ResolvePorts: a.resolveServerPorts,
		GetServerStatus: func(id string) model.ServerStatus {
			return a.GetServerStatus(id)
		},
		OnEvent: func(ev model.ConnectEvent) {
			if a.ctx != nil {
				wailsRuntime.EventsEmit(a.ctx, "connect:event", ev)
			}
		},
	})

	a.scheduler = scheduler.New(scheduler.Hooks{
		ListServers: a.store.List,
		GetServer:   a.store.Get,
		IsRunning:   func(id string) bool { return a.runner.IsRunning(id) },
		StartServer: a.StartServer,
		CreateBackup: func(id string) (model.BackupInfo, error) {
			return a.CreateBackup(id)
		},
		NotifyUI: func(level, msg string) {
			if a.ctx != nil {
				wailsRuntime.EventsEmit(a.ctx, "app:notify", map[string]string{
					"level":   level,
					"message": msg,
				})
			}
		},
	})

	a.runner = runner.NewManager(runner.EventCallbacks{
		OnConsole: func(ev model.ConsoleEvent) {
			if a.ctx != nil {
				wailsRuntime.EventsEmit(a.ctx, "server:console", ev)
			}
		},
		OnStatus: func(st model.ServerStatus) {
			if a.ctx != nil {
				wailsRuntime.EventsEmit(a.ctx, "server:status", st)
			}
			a.network.RefreshServerListening()
			if a.discord != nil {
				a.discord.SyncActivity()
			}
		},
		OnExit: func(serverID string, intentional bool, exitErr error) {
			if a.connect != nil {
				a.connect.OnServerExited(serverID)
			}
			a.scheduler.OnServerExited(serverID, intentional, exitErr)
		},
	})

	a.assistant = assistant.NewService(assistant.Hooks{
		GetSettings:  a.settings.Get,
		SaveSettings: a.settings.Save,
		BuildContext: func(serverID, activeTab string) assistant.RuntimeSnapshot {
			snap := assistant.RuntimeSnapshot{ActiveTab: activeTab, ServerID: serverID}
			sys := a.GetSystemInfo()
			snap.TotalRAMMB = sys.TotalRAMMB
			snap.RecommendedMaxMB = sys.RecommendedMaxMB
			snap.CPUCores = goruntime.NumCPU()
			snap.DefaultBaseDir = sys.DefaultBaseDir
			snap.DesktopDir = assistant.UserKnownFolder("desktop")
			snap.DownloadsDir = assistant.UserKnownFolder("downloads")
			snap.DocumentsDir = assistant.UserKnownFolder("documents")
			snap.DriveConnected = a.gdrive != nil && a.gdrive.Status().Connected
			if vm, verr := mem.VirtualMemory(); verr == nil && vm != nil {
				snap.AvailRAMMB = int(vm.Available / (1024 * 1024))
			}
			seenMajors := make(map[int]bool)
			for _, j := range java.DetectAll() {
				if j.MajorVersion > 0 && !seenMajors[j.MajorVersion] {
					seenMajors[j.MajorVersion] = true
					snap.JavaMajors = append(snap.JavaMajors, j.MajorVersion)
				}
			}
			ts := a.network.ActiveTunnelStatus()
			snap.TunnelProvider = ts.Provider
			snap.TunnelPublicAddr = ts.PublicAddress
			snap.TunnelRunning = ts.Running

			for _, s := range a.store.ListByProfile(a.settings.ActiveProfileID()) {
				snap.Servers = append(snap.Servers, assistant.ServerBrief{
					ID:        s.ID,
					Name:      s.Name,
					Type:      string(s.Type),
					MCVersion: s.MCVersion,
					Running:   a.runner.IsRunning(s.ID),
					MemoryMB:  s.MemoryMB,
					Port:      s.Port,
				})
			}

			if serverID != "" {
				if inst, ok := a.store.Get(serverID); ok {
					snap.ServerID = inst.ID
					snap.ServerSelected = true
					snap.ServerName = inst.Name
					snap.ServerType = string(inst.Type)
					snap.MCVersion = inst.MCVersion
					snap.MemoryMB = inst.MemoryMB
					snap.Port = inst.Port
					snap.JvmPreset = inst.JvmPreset
					st := a.runner.GetStatus(serverID, inst.MemoryMB)
					snap.Running = st.Running
					snap.ExitMessage = st.ExitMessage
					snap.CPUPercent = st.CPUPercent
					snap.MemoryUsedMB = int(st.MemoryUsedMB)
					snap.PlayerCount = st.PlayerCount
					snap.Players = st.Players
					snap.UptimeSec = st.UptimeSec
					snap.ModCount = countJarFilesInDir(filepath.Join(inst.Dir, "mods"))
					snap.PluginCount = countJarFilesInDir(filepath.Join(inst.Dir, "plugins"))
					if props, perr := serverfiles.LoadProperties(inst.Dir); perr == nil && len(props) > 0 {
						filtered := make(map[string]string, len(props))
						for k, v := range props {
							if assistant.IsAllowedPropertyKey(k) {
								filtered[strings.ToLower(strings.TrimSpace(k))] = v
							}
						}
						snap.Properties = filtered
					}
					lines := a.runner.GetConsoleLines(serverID)
					snap.Diagnostics = a.analyzeInstanceDiagnostics(inst, lines)
					snap.RecentErrorLines = assistant.SanitizeConsoleExcerpts(lines, 20)
				}
			}
			return snap
		},
		GetAuthToken: func(ctx context.Context) string {
			if a.account == nil || !a.account.IsLoggedIn() {
				return ""
			}
			tok, _, err := a.account.GetAccessToken(ctx)
			if err != nil {
				return ""
			}
			return tok
		},
		OnChunk: func(ev model.AssistantChunkEvent) {
			if a.ctx != nil {
				wailsRuntime.EventsEmit(a.ctx, "assistant:chunk", ev)
			}
		},
		OnStatusChange: func(st model.AssistantStatus) {
			if a.ctx != nil {
				wailsRuntime.EventsEmit(a.ctx, "assistant:status", st)
			}
		},
	})

	a.discord = discord.NewService(discord.Hooks{
		GetSettings:  a.settings.Get,
		SaveSettings: a.settings.Save,
		OpenBrowser: func(url string) {
			if a.ctx != nil {
				wailsRuntime.BrowserOpenURL(a.ctx, url)
			}
		},
		BuildSnapshot: func() discord.ActivitySnapshot {
			cfg := a.settings.Get()
			servers := a.store.List()
			snap := discord.ActivitySnapshot{
				Language:     cfg.Language,
				TotalServers: len(servers),
			}
			for _, inst := range servers {
				st := a.runner.GetStatus(inst.ID, inst.MemoryMB)
				if !st.Running {
					continue
				}
				snap.RunningCount++
				if snap.ServerName == "" {
					snap.ServerName = inst.Name
					snap.ServerType = string(inst.Type)
					snap.MCVersion = inst.MCVersion
					snap.PlayersOnline = st.PlayerCount
					if props, perr := serverfiles.LoadProperties(inst.Dir); perr == nil {
						if mp, merr := strconv.Atoi(strings.TrimSpace(props["max-players"])); merr == nil && mp > 0 {
							snap.MaxPlayers = mp
						}
					}
					if st.UptimeSec > 0 {
						snap.StartedAtUnix = time.Now().Unix() - st.UptimeSec
					}
				}
			}
			return snap
		},
		OnStatusChange: func(st model.DiscordStatus) {
			if a.ctx != nil {
				wailsRuntime.EventsEmit(a.ctx, "discord:status", st)
			}
		},
	})

	a.account = account.NewService(account.Hooks{
		GetSettings:  a.settings.Get,
		SaveSettings: a.settings.Save,
		OpenBrowser: func(url string) {
			if a.ctx != nil {
				wailsRuntime.BrowserOpenURL(a.ctx, url)
			}
		},
		OnStatusChange: func(st model.AccountStatus) {
			if a.assistant != nil {
				a.assistant.ClearQuotaCache()
			}
			if a.ctx != nil {
				wailsRuntime.EventsEmit(a.ctx, "account:status", st)
			}
		},
	})

	a.gdrive = gdrive.NewService(gdrive.Hooks{
		OpenBrowser: func(url string) {
			if a.ctx != nil {
				wailsRuntime.BrowserOpenURL(a.ctx, url)
			}
		},
		GetLanguage: func() string {
			return a.settings.Get().Language
		},
		OnStatusChange: func(st model.GoogleDriveStatus) {
			if a.ctx != nil {
				wailsRuntime.EventsEmit(a.ctx, "gdrive:status", st)
			}
		},
	})

	return a
}

func (a *App) showWindow() {
	a.runner.SetWindowHidden(false)
	if a.ctx == nil {
		return
	}
	wailsRuntime.WindowShow(a.ctx)
	if wailsRuntime.WindowIsMinimised(a.ctx) {
		wailsRuntime.WindowUnminimise(a.ctx)
	}
	wailsRuntime.WindowSetAlwaysOnTop(a.ctx, true)
	wailsRuntime.WindowSetAlwaysOnTop(a.ctx, false)
}

func (a *App) quitApp() {
	a.forceQuit.Store(true)
	if a.ctx != nil {
		wailsRuntime.Quit(a.ctx)
	}
}

func (a *App) onSecondInstanceLaunch(data options.SecondInstanceData) {
	a.showWindow()
	if pkgPath := craftdeckpkg.FindPackageArg(data.Args); pkgPath != "" {
		a.pendingPkgMu.Lock()
		a.pendingPkgPath = pkgPath
		a.pendingPkgMu.Unlock()
		if a.ctx != nil {
			wailsRuntime.EventsEmit(a.ctx, "package:open-file", pkgPath)
		}
	}
}

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
	go updater.CleanupOldPortableExe()
	go func() {
		_, _ = craftdeckpkg.RegisterFileAssociation("")
	}()
	a.scheduler.Start()
	if a.discord != nil {
		a.discord.Start(ctx)
	}
	if a.account != nil {
		a.account.Start(ctx)
	}
	if a.gdrive != nil {
		a.gdrive.Start(ctx)
	}
	a.trayCtrl = tray.Start("CraftDeck — Minecraft Server Manager", tray.Callbacks{
		OnShow: a.showWindow,
		OnQuit: a.quitApp,
	})
}

func (a *App) beforeClose(ctx context.Context) bool {
	if a.forceQuit.Load() {
		return false
	}
	cfg := a.settings.Get()
	if cfg.MinimizeToTray && a.runner.HasRunningServers() {
		if a.trayCtrl != nil && a.trayCtrl.IsSupported() {
			a.runner.SetWindowHidden(true)
			wailsRuntime.WindowHide(ctx)
			if a.trayNoticeShown.CompareAndSwap(false, true) {
				var msg string
				switch cfg.Language {
				case "en":
					msg = "CraftDeck is still running in the system tray with your server active"
				case "pt":
					msg = "CraftDeck continua ativo na bandeja do sistema com seu servidor ligado"
				case "fr":
					msg = "CraftDeck reste actif dans la zone de notification avec votre serveur en ligne"
				case "de":
					msg = "CraftDeck läuft weiterhin im Infobereich mit deinem aktiven Server"
				default:
					msg = "CraftDeck sigue activo en la bandeja con tu servidor encendido"
				}
				go a.trayCtrl.Notify("CraftDeck", msg)
			}
			return true // Prevent app exit; keep servers alive in System Tray
		}
		// No tray icon available (e.g. Linux GNOME without AppIndicator): confirm before stopping servers.
		title, msg, yesBtn, noBtn := "¿Cerrar CraftDeck?", "Tienes un servidor encendido y tu escritorio no tiene icono de bandeja del sistema.\n\n¿Quieres detener tus servidores y cerrar CraftDeck?", "Sí", "No"
		switch cfg.Language {
		case "en":
			title = "Close CraftDeck?"
			msg = "You have a running server and your desktop does not expose a system tray icon.\n\nStop your servers and close CraftDeck?"
			yesBtn, noBtn = "Yes", "No"
		case "pt":
			title = "Fechar CraftDeck?"
			msg = "Você tem um servidor ligado e sua área de trabalho não tem ícone na bandeja.\n\nDeseja parar os servidores e fechar o CraftDeck?"
			yesBtn, noBtn = "Sim", "Não"
		case "fr":
			title = "Fermer CraftDeck ?"
			msg = "Un serveur est en ligne et votre bureau n'expose pas d'icône dans la barre système.\n\nArrêter les serveurs et fermer CraftDeck ?"
			yesBtn, noBtn = "Oui", "Non"
		case "de":
			title = "CraftDeck schließen?"
			msg = "Ein Server läuft noch und dein Desktop bietet kein Infobereichssymbol.\n\nServer stoppen und CraftDeck schließen?"
			yesBtn, noBtn = "Ja", "Nein"
		}
		res, err := wailsRuntime.MessageDialog(ctx, wailsRuntime.MessageDialogOptions{
			Type:          wailsRuntime.QuestionDialog,
			Title:         title,
			Message:       msg,
			Buttons:       []string{yesBtn, noBtn},
			DefaultButton: noBtn,
			CancelButton:  noBtn,
		})
		if err != nil {
			return false
		}
		if res == noBtn || res == "No" || res == "Cancel" {
			return true
		}
	}
	return false
}

func (a *App) shutdown(_ context.Context) {
	a.CancelInstall()
	a.CancelPackageOp()
	if a.assistant != nil {
		a.assistant.Shutdown()
	}
	if a.discord != nil {
		a.discord.Shutdown()
	}
	if a.account != nil {
		a.account.Shutdown()
	}
	if a.gdrive != nil {
		a.gdrive.Shutdown()
	}
	a.scheduler.Stop()
	if a.connect != nil {
		a.connect.Shutdown()
	}
	a.network.Shutdown()
	a.runner.StopAll()
	if a.trayCtrl != nil {
		a.trayCtrl.Stop()
	}
}

// ── Global App Settings & Updates ─────────────────────────

// GetAppSettings returns global preferences (theme, language, tray, updates).
func (a *App) GetAppSettings() model.AppSettings {
	return a.settings.Get()
}

// SaveAppSettings updates and persists global preferences.
func (a *App) SaveAppSettings(next model.AppSettings) (model.AppSettings, error) {
	saved, err := a.settings.Save(next)
	if err == nil && a.discord != nil {
		a.discord.SyncActivity()
	}
	return saved, err
}

// ── Workspace Profiles (Netflix-style sub-profiles) ───────

func (a *App) buildWorkspaceProfilesState() model.WorkspaceProfilesState {
	cfg := a.settings.Get()
	allServers := a.store.List()
	serverCounts := make(map[string]int, len(cfg.Profiles))
	runningCounts := make(map[string]int, len(cfg.Profiles))
	for _, inst := range allServers {
		serverCounts[inst.ProfileID]++
		if a.runner != nil && a.runner.IsRunning(inst.ID) {
			runningCounts[inst.ProfileID]++
		}
	}

	summaries := make([]model.WorkspaceProfileSummary, 0, len(cfg.Profiles))
	for _, p := range cfg.Profiles {
		summaries = append(summaries, model.WorkspaceProfileSummary{
			WorkspaceProfile: p,
			ServerCount:      serverCounts[p.ID],
			RunningCount:     runningCounts[p.ID],
		})
	}

	state := model.WorkspaceProfilesState{
		ActiveProfileID: cfg.ActiveProfileID,
		Profiles:        summaries,
	}
	if a.account != nil {
		acc := a.account.Status()
		state.AccountLoggedIn = acc.LoggedIn
		if acc.Profile != nil {
			state.AccountEmail = acc.Profile.Email
			state.AccountAvatar = acc.Profile.AvatarURL
			if strings.TrimSpace(acc.Profile.DisplayName) != "" {
				state.AccountName = acc.Profile.DisplayName
			} else if strings.TrimSpace(acc.Profile.MinecraftUsername) != "" {
				state.AccountName = acc.Profile.MinecraftUsername
			} else if strings.TrimSpace(acc.Profile.Username) != "" {
				state.AccountName = acc.Profile.Username
			} else {
				state.AccountName = acc.Profile.Email
			}
		}
	}
	return state
}

func (a *App) emitProfilesChanged() model.WorkspaceProfilesState {
	st := a.buildWorkspaceProfilesState()
	if a.ctx != nil {
		wailsRuntime.EventsEmit(a.ctx, "profiles:changed", st)
	}
	return st
}

// GetWorkspaceProfiles returns all workspace sub-profiles with live server counts and CraftDeck Cloud header info.
func (a *App) GetWorkspaceProfiles() model.WorkspaceProfilesState {
	return a.buildWorkspaceProfilesState()
}

// SwitchWorkspaceProfile activates a different workspace profile and returns its settings and servers.
func (a *App) SwitchWorkspaceProfile(profileID string) (model.WorkspaceSwitchResult, error) {
	prof, settings, err := a.settings.SwitchProfile(profileID)
	if err != nil {
		return model.WorkspaceSwitchResult{}, err
	}
	if a.discord != nil {
		a.discord.SyncActivity()
	}
	st := a.emitProfilesChanged()
	return model.WorkspaceSwitchResult{
		Profile:  prof,
		Settings: settings,
		Servers:  a.store.ListByProfile(prof.ID),
		State:    st,
	}, nil
}

// CreateWorkspaceProfile adds a new sub-profile under the shared CraftDeck Cloud account.
func (a *App) CreateWorkspaceProfile(req model.CreateWorkspaceProfileRequest) (model.WorkspaceProfilesState, error) {
	if _, _, err := a.settings.CreateProfile(req); err != nil {
		return a.buildWorkspaceProfilesState(), err
	}
	return a.emitProfilesChanged(), nil
}

// UpdateWorkspaceProfile edits an existing sub-profile's metadata.
func (a *App) UpdateWorkspaceProfile(req model.UpdateWorkspaceProfileRequest) (model.WorkspaceProfilesState, error) {
	if _, _, err := a.settings.UpdateProfile(req); err != nil {
		return a.buildWorkspaceProfilesState(), err
	}
	return a.emitProfilesChanged(), nil
}

// DeleteWorkspaceProfile deletes a sub-profile and reassigns its servers to the primary profile without deleting files.
func (a *App) DeleteWorkspaceProfile(profileID string) (model.WorkspaceProfilesState, error) {
	for _, inst := range a.store.ListByProfile(profileID) {
		if a.runner != nil && a.runner.IsRunning(inst.ID) {
			return a.buildWorkspaceProfilesState(), fmt.Errorf("detén el servidor %q antes de eliminar este perfil", inst.Name)
		}
	}
	fallbackID, _, err := a.settings.DeleteProfile(profileID)
	if err != nil {
		return a.buildWorkspaceProfilesState(), err
	}
	if _, err := a.store.ReassignProfileServers(profileID, fallbackID); err != nil {
		return a.buildWorkspaceProfilesState(), err
	}
	if a.discord != nil {
		a.discord.SyncActivity()
	}
	return a.emitProfilesChanged(), nil
}

// GetAllCustomMedia returns all locally stored customization images as filename -> dataURL.
func (a *App) GetAllCustomMedia() map[string]string {
	return a.media.ListAllDataURLs()
}

// UploadAppWallpaper opens an image picker, optimizes the chosen wallpaper, and saves it to settings.
func (a *App) UploadAppWallpaper() (model.MediaUploadResult, error) {
	src, err := wailsRuntime.OpenFileDialog(a.ctx, wailsRuntime.OpenDialogOptions{
		Title: "Seleccionar fondo de pantalla",
		Filters: []wailsRuntime.FileFilter{
			{DisplayName: "Imágenes (PNG, JPG, GIF)", Pattern: "*.png;*.jpg;*.jpeg;*.gif"},
		},
	})
	if err != nil || src == "" {
		return model.MediaUploadResult{}, err
	}
	fileName, dataURL, err := a.media.SaveWallpaper(src)
	if err != nil {
		return model.MediaUploadResult{}, err
	}
	cur := a.settings.Get()
	cur.WallpaperFile = fileName
	if _, err := a.settings.Save(cur); err != nil {
		return model.MediaUploadResult{}, err
	}
	return model.MediaUploadResult{FileName: fileName, DataURL: dataURL}, nil
}

// ClearAppWallpaper removes the active wallpaper (and deletes uploaded local media if applicable).
func (a *App) ClearAppWallpaper() (model.AppSettings, error) {
	cur := a.settings.Get()
	if cur.WallpaperFile != "" && !strings.HasPrefix(cur.WallpaperFile, "preset:") {
		a.media.Delete(cur.WallpaperFile)
	}
	cur.WallpaperFile = ""
	return a.settings.Save(cur)
}

// PickImageForIcon opens a file dialog (PNG, JPG, WebP, GIF) and inspects its dimensions/format before conversion.
func (a *App) PickImageForIcon() (model.IconInspectResult, error) {
	picked, err := wailsRuntime.OpenFileDialog(a.ctx, wailsRuntime.OpenDialogOptions{
		Title: "Seleccionar imagen para el icono",
		Filters: []wailsRuntime.FileFilter{
			{DisplayName: "Imágenes (PNG, JPG, WebP, GIF)", Pattern: "*.png;*.jpg;*.jpeg;*.webp;*.gif"},
		},
	})
	if err != nil || picked == "" {
		return model.IconInspectResult{}, err
	}
	return media.InspectImage(picked)
}

// PreviewConvertedIcon converts srcPath to a square PNG preview (64x64 for Minecraft or 256x256 for CraftDeck)
// with optional clockwise rotation (multiples of 90 deg) and horizontal/vertical flip.
func (a *App) PreviewConvertedIcon(srcPath string, targetSize int, fitMode string, pixelArt bool, rotateDeg int, flipH bool, flipV bool) (model.IconConvertPreview, error) {
	if targetSize != 64 {
		targetSize = 256
	}
	mode := "cover"
	if strings.EqualFold(strings.TrimSpace(fitMode), "contain") {
		mode = "contain"
	}
	pngBytes, _, _, _, err := media.ConvertImageToSquarePNGTransformed(srcPath, targetSize, mode, pixelArt, rotateDeg, flipH, flipV)
	if err != nil {
		return model.IconConvertPreview{}, err
	}
	return model.IconConvertPreview{
		TargetSize: targetSize,
		FitMode:    mode,
		PixelArt:   pixelArt,
		DataURL:    "data:image/png;base64," + base64.StdEncoding.EncodeToString(pngBytes),
		OutBytes:   len(pngBytes),
	}, nil
}

// ApplyServerCustomIcon saves a converted 256x256 PNG icon for a CraftDeck server profile.
func (a *App) ApplyServerCustomIcon(serverID, srcPath, fitMode string, pixelArt bool, rotateDeg int, flipH bool, flipV bool) (model.MediaUploadResult, error) {
	inst, ok := a.store.Get(serverID)
	if !ok {
		return model.MediaUploadResult{}, errors.New("servidor no encontrado")
	}
	mode := "cover"
	if strings.EqualFold(strings.TrimSpace(fitMode), "contain") {
		mode = "contain"
	}
	fileName, dataURL, err := a.media.SaveServerIconTransformed(serverID, srcPath, mode, pixelArt, rotateDeg, flipH, flipV)
	if err != nil {
		return model.MediaUploadResult{}, err
	}
	inst.CustomIcon = fileName
	if err := a.store.Update(inst); err != nil {
		return model.MediaUploadResult{}, err
	}
	return model.MediaUploadResult{FileName: fileName, DataURL: dataURL}, nil
}

// UploadServerCustomIcon uploads and resizes a custom 256x256 PNG icon for a server profile.
func (a *App) UploadServerCustomIcon(serverID string) (model.MediaUploadResult, error) {
	inst, ok := a.store.Get(serverID)
	if !ok {
		return model.MediaUploadResult{}, errors.New("servidor no encontrado")
	}
	src, err := wailsRuntime.OpenFileDialog(a.ctx, wailsRuntime.OpenDialogOptions{
		Title: "Seleccionar ícono personalizado",
		Filters: []wailsRuntime.FileFilter{
			{DisplayName: "Imágenes (PNG, JPG, WebP, GIF)", Pattern: "*.png;*.jpg;*.jpeg;*.webp;*.gif"},
		},
	})
	if err != nil || src == "" {
		return model.MediaUploadResult{}, err
	}
	fileName, dataURL, err := a.media.SaveServerIcon(serverID, src)
	if err != nil {
		return model.MediaUploadResult{}, err
	}
	inst.CustomIcon = fileName
	if err := a.store.Update(inst); err != nil {
		return model.MediaUploadResult{}, err
	}
	return model.MediaUploadResult{FileName: fileName, DataURL: dataURL}, nil
}

// ClearServerCustomIcon removes a server's uploaded custom icon and reverts to its SVG emblem.
func (a *App) ClearServerCustomIcon(serverID string) (model.ServerInstance, error) {
	inst, ok := a.store.Get(serverID)
	if !ok {
		return model.ServerInstance{}, errors.New("servidor no encontrado")
	}
	if inst.CustomIcon != "" {
		a.media.Delete(inst.CustomIcon)
		inst.CustomIcon = ""
	}
	if err := a.store.Update(inst); err != nil {
		return model.ServerInstance{}, err
	}
	return inst, nil
}

// UploadServerBanner uploads and crops a 720x225 custom banner image for a server card.
func (a *App) UploadServerBanner(serverID string) (model.MediaUploadResult, error) {
	inst, ok := a.store.Get(serverID)
	if !ok {
		return model.MediaUploadResult{}, errors.New("servidor no encontrado")
	}
	src, err := wailsRuntime.OpenFileDialog(a.ctx, wailsRuntime.OpenDialogOptions{
		Title: "Seleccionar banner del servidor",
		Filters: []wailsRuntime.FileFilter{
			{DisplayName: "Imágenes (PNG, JPG, WebP, GIF)", Pattern: "*.png;*.jpg;*.jpeg;*.webp;*.gif"},
		},
	})
	if err != nil || src == "" {
		return model.MediaUploadResult{}, err
	}
	fileName, dataURL, err := a.media.SaveServerBanner(serverID, src)
	if err != nil {
		return model.MediaUploadResult{}, err
	}
	inst.CustomBanner = fileName
	if err := a.store.Update(inst); err != nil {
		return model.MediaUploadResult{}, err
	}
	return model.MediaUploadResult{FileName: fileName, DataURL: dataURL}, nil
}

// ClearServerBanner removes a server's active banner (deleting local uploaded media if not a built-in preset).
func (a *App) ClearServerBanner(serverID string) (model.ServerInstance, error) {
	inst, ok := a.store.Get(serverID)
	if !ok {
		return model.ServerInstance{}, errors.New("servidor no encontrado")
	}
	if inst.CustomBanner != "" && !strings.HasPrefix(inst.CustomBanner, "preset:") {
		a.media.Delete(inst.CustomBanner)
	}
	inst.CustomBanner = ""
	if err := a.store.Update(inst); err != nil {
		return model.ServerInstance{}, err
	}
	return inst, nil
}

// ExportThemeProfile saves the user's current appearance settings to a shareable JSON file.
func (a *App) ExportThemeProfile() (string, error) {
	dest, err := wailsRuntime.SaveFileDialog(a.ctx, wailsRuntime.SaveDialogOptions{
		Title:           "Exportar apariencia de CraftDeck",
		DefaultFilename: "craftdeck-theme.json",
		Filters: []wailsRuntime.FileFilter{
			{DisplayName: "Perfil de CraftDeck (*.json)", Pattern: "*.json"},
		},
	})
	if err != nil || dest == "" {
		return "", err
	}
	raw, err := a.settings.ExportThemeProfileJSON()
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(dest, raw, 0o600); err != nil {
		return "", err
	}
	return dest, nil
}

// ImportThemeProfile loads a shareable CraftDeck appearance JSON file and applies it.
func (a *App) ImportThemeProfile() (model.AppSettings, error) {
	src, err := wailsRuntime.OpenFileDialog(a.ctx, wailsRuntime.OpenDialogOptions{
		Title: "Importar apariencia de CraftDeck",
		Filters: []wailsRuntime.FileFilter{
			{DisplayName: "Perfil de CraftDeck (*.json)", Pattern: "*.json"},
		},
	})
	if err != nil || src == "" {
		return a.settings.Get(), err
	}
	raw, err := os.ReadFile(src)
	if err != nil {
		return a.settings.Get(), err
	}
	return a.settings.ImportThemeProfileJSON(raw)
}

func (a *App) activeUpdateChannel() string {
	cfg := a.settings.Get()
	if strings.EqualFold(strings.TrimSpace(cfg.UpdateChannel), "beta") && a.account != nil && a.account.IsLoggedIn() {
		return "beta"
	}
	return "stable"
}

// CheckAppUpdate checks CraftDeck Cloud (/api/updates) or GitHub Releases for a newer version on the active channel.
func (a *App) CheckAppUpdate() model.AppUpdateInfo {
	return updater.CheckAppUpdateForChannel(a.ctx, a.activeUpdateChannel())
}

// InstallAppUpdate verifies SHA-256 and launches the NSIS updater silently, then exits CraftDeck cleanly.
func (a *App) InstallAppUpdate() error {
	done, err := a.beginOp("app:update", "ya hay una actualización de CraftDeck en curso")
	if err != nil {
		return err
	}
	defer done()

	if a.runner.HasRunningServers() {
		return errors.New("detén tus servidores activos antes de actualizar CraftDeck")
	}

	channel := a.activeUpdateChannel()
	info := updater.CheckAppUpdateForChannel(a.ctx, channel)
	if !info.HasUpdate {
		return errors.New("CraftDeck ya está en la versión más reciente")
	}
	if !info.CanAutoUpdate {
		if goruntime.GOOS == "linux" {
			return errors.New("actualización automática en Linux disponible solo para AppImage (para .deb descarga el release)")
		}
		return errors.New("actualización automática disponible solo cuando instalas CraftDeck con el instalador NSIS")
	}

	emit := func(p model.DownloadProgress) {
		if a.ctx != nil {
			wailsRuntime.EventsEmit(a.ctx, "app:update-progress", p)
		}
	}
	installerPath, err := updater.DownloadVerifiedAppInstaller(a.ctx, info, emit)
	if err != nil {
		return err
	}
	assetKind := "setup"
	if goruntime.GOOS == "linux" {
		assetKind = "appimage"
	} else if info.UpdateMode == "portable" {
		assetKind = "portable"
	}
	go updater.RecordAppUpdateDownload(context.Background(), info.LatestVersion, channel, assetKind)
	if goruntime.GOOS == "linux" {
		if err := updater.ApplyAppImageUpdate(installerPath); err != nil {
			return fmt.Errorf("no se pudo aplicar la actualización AppImage: %w", err)
		}
	} else if info.UpdateMode == "portable" {
		if err := updater.ApplyPortableExeUpdate(installerPath); err != nil {
			return fmt.Errorf("no se pudo aplicar la actualización portable: %w", err)
		}
	} else {
		if err := updater.LaunchNSISUpdate(installerPath); err != nil {
			return fmt.Errorf("no se pudo iniciar el instalador: %w", err)
		}
	}

	a.forceQuit.Store(true)
	go func() {
		time.Sleep(350 * time.Millisecond)
		a.quitApp()
	}()
	return nil
}

// OpenExternalURL opens an HTTPS URL in the user's default browser.
func (a *App) OpenExternalURL(rawURL string) error {
	if !strings.HasPrefix(rawURL, "https://") && !strings.HasPrefix(rawURL, "http://") {
		return errors.New("URL no válida")
	}
	wailsRuntime.BrowserOpenURL(a.ctx, rawURL)
	return nil
}

// ── System & Native Dialogs ───────────────────────────────

// GetSystemInfo returns host memory limits, app version, and default base folder.
func (a *App) GetSystemInfo() model.SystemInfo {
	totalMB := 8192
	if vm, err := mem.VirtualMemory(); err == nil && vm.Total > 0 {
		totalMB = int(vm.Total / (1024 * 1024))
	}
	recMax := totalMB - 2048
	if recMax < 2048 {
		recMax = totalMB / 2
	}
	if recMax < 1024 {
		recMax = 1024
	}
	if recMax > 32768 {
		recMax = 32768
	}

	home, _ := os.UserHomeDir()
	baseDir := filepath.Join(home, "MinecraftServers")
	return model.SystemInfo{
		AppVersion:       updater.AppVersion,
		TotalRAMMB:       totalMB,
		RecommendedMaxMB: recMax,
		DefaultBaseDir:   baseDir,
		Platform:          goruntime.GOOS,
		TraySupported:     a.trayCtrl != nil && a.trayCtrl.IsSupported(),
		ConnectLabEnabled: strings.TrimSpace(os.Getenv("CRAFTDECK_ENABLE_CONNECT")) == "1",
	}
}

// BrowseDirectory opens the native OS folder picker dialog.
func (a *App) BrowseDirectory(title, defaultDir string) (string, error) {
	if defaultDir != "" {
		if _, err := os.Stat(defaultDir); err != nil {
			defaultDir = ""
		}
	}
	if title == "" {
		title = "Seleccionar carpeta"
	}
	return wailsRuntime.OpenDirectoryDialog(a.ctx, wailsRuntime.OpenDialogOptions{
		Title:            title,
		DefaultDirectory: defaultDir,
	})
}

// BrowseFile opens a native OS file picker dialog with a friendly filter.
func (a *App) BrowseFile(title, filterName, pattern string) (string, error) {
	opts := wailsRuntime.OpenDialogOptions{Title: title}
	if pattern != "" {
		opts.Filters = []wailsRuntime.FileFilter{{DisplayName: filterName, Pattern: pattern}}
	}
	return wailsRuntime.OpenFileDialog(a.ctx, opts)
}

// OpenServerFolder opens the instance folder in the OS file explorer.
func (a *App) OpenServerFolder(serverID string) error {
	inst, ok := a.store.Get(serverID)
	if !ok {
		return errors.New("servidor no encontrado")
	}
	if _, err := os.Stat(inst.Dir); err != nil {
		return errors.New("la carpeta del servidor no existe")
	}

	var cmd *exec.Cmd
	switch goruntime.GOOS {
	case "windows":
		cmd = exec.Command("explorer", inst.Dir)
	case "darwin":
		cmd = exec.Command("open", inst.Dir)
	default:
		cmd = exec.Command("xdg-open", inst.Dir)
	}
	return cmd.Start()
}

// ── Java Detection & Portable Installer ───────────────────

// DetectJavaInstallations lists all local Java binaries detected on the machine (including CraftDeck portable JREs).
func (a *App) DetectJavaInstallations() []model.JavaInstallation {
	return java.DetectAll()
}

// CheckJavaForVersion checks whether the selected or best local Java meets a Minecraft version's requirement.
func (a *App) CheckJavaForVersion(mcVersion, preferredPath string) model.JavaCheckResult {
	return java.CheckCompatibility(mcVersion, preferredPath)
}

// InstallPortableJava downloads and installs an Eclipse Temurin JRE (8, 17, 21, or 25) without admin privileges.
func (a *App) InstallPortableJava(major int) (model.JavaInstallation, error) {
	done, err := a.beginOp(fmt.Sprintf("java:%d", major), fmt.Sprintf("Java %d ya se está instalando", major))
	if err != nil {
		return model.JavaInstallation{}, err
	}
	defer done()

	emit := func(p model.DownloadProgress) {
		if a.ctx != nil {
			wailsRuntime.EventsEmit(a.ctx, "java:install-progress", p)
		}
	}
	inst, err := java.InstallPortableJRE(a.ctx, major, emit)
	if err != nil {
		emit(model.DownloadProgress{Phase: "error", Message: err.Error(), Progress: 0})
		return model.JavaInstallation{}, err
	}
	return inst, nil
}

// RemovePortableJava deletes a managed portable JRE runtime.
func (a *App) RemovePortableJava(major int) error {
	return java.RemovePortableJRE(major)
}

// ── Instances CRUD & Updater ──────────────────────────────

// ListServers returns saved server profiles belonging to the active workspace profile.
func (a *App) ListServers() []model.ServerInstance {
	return a.store.ListByProfile(a.settings.ActiveProfileID())
}

// ImportServer inspects an existing folder and adds it to the instance list.
func (a *App) ImportServer(name, dir string) (model.ServerInstance, error) {
	detected, err := store.DetectExistingServer(name, dir)
	if err != nil {
		return model.ServerInstance{}, err
	}
	detected.ProfileID = a.settings.ActiveProfileID()
	return a.store.Add(detected)
}

// UpdateServerConfig saves changes to an instance's name, icon, RAM, JVM preset/args, Java binary, or automation settings.
func (a *App) UpdateServerConfig(inst model.ServerInstance) (model.ServerInstance, error) {
	existing, ok := a.store.Get(inst.ID)
	if !ok {
		return model.ServerInstance{}, errors.New("servidor no encontrado")
	}
	if strings.TrimSpace(inst.Name) != "" {
		existing.Name = strings.TrimSpace(inst.Name)
	}
	if strings.TrimSpace(inst.Icon) != "" {
		existing.Icon = strings.TrimSpace(inst.Icon)
	}
	if inst.Port > 0 && inst.Port <= 65535 {
		existing.Port = inst.Port
	}
	if inst.MemoryMB >= 512 {
		existing.MemoryMB = inst.MemoryMB
	}
	if inst.JvmPreset != "" {
		existing.JvmPreset = inst.JvmPreset
	}
	existing.CustomIcon = inst.CustomIcon
	existing.CustomBanner = inst.CustomBanner
	existing.AccentColor = inst.AccentColor
	existing.Tags = inst.Tags
	existing.QuickCommands = inst.QuickCommands
	existing.CustomArgs = inst.CustomArgs
	existing.JavaPath = inst.JavaPath
	existing.Automation = inst.Automation

	if err := a.store.Update(existing); err != nil {
		return model.ServerInstance{}, err
	}
	if updated, ok := a.store.Get(existing.ID); ok {
		return updated, nil
	}
	return existing, nil
}

// DeleteServer removes a server profile and optionally deletes its folder on disk.
func (a *App) DeleteServer(serverID string, deleteFiles bool) error {
	if a.runner.IsRunning(serverID) {
		return errors.New("detén el servidor antes de eliminarlo")
	}
	inst, ok := a.store.Get(serverID)
	if !ok {
		return errors.New("servidor no encontrado")
	}
	if err := a.store.Delete(serverID); err != nil {
		return err
	}
	if inst.CustomIcon != "" {
		a.media.Delete(inst.CustomIcon)
	}
	if inst.CustomBanner != "" {
		a.media.Delete(inst.CustomBanner)
	}
	a.runner.Forget(serverID)
	javaPort, bedrockPort, geyser := a.resolveServerPorts(inst)
	portInUseElsewhere := false
	for _, other := range a.store.List() {
		if other.Port == javaPort {
			portInUseElsewhere = true
			break
		}
	}
	if !portInUseElsewhere {
		_ = network.RemoveFirewallPorts(javaPort, bedrockPort, geyser)
	}
	if deleteFiles && inst.Dir != "" {
		if err := os.RemoveAll(inst.Dir); err != nil {
			return fmt.Errorf("perfil eliminado, pero no se pudo borrar la carpeta: %w", err)
		}
	}
	return nil
}

// CheckServerUpdate checks if a newer build or Minecraft version is available for a server.
func (a *App) CheckServerUpdate(serverID string) (model.ServerUpdateInfo, error) {
	inst, ok := a.store.Get(serverID)
	if !ok {
		return model.ServerUpdateInfo{}, errors.New("servidor no encontrado")
	}
	return updater.CheckServerUpdate(a.ctx, a.downloader, inst)
}

// ApplyServerUpdate safely backs up and updates a server to targetVersion/targetBuild.
func (a *App) ApplyServerUpdate(serverID, targetVersion, targetBuild string) (model.ServerInstance, error) {
	done, err := a.beginOp("update:"+serverID, "ya hay una actualización en curso para este servidor")
	if err != nil {
		return model.ServerInstance{}, err
	}
	defer done()

	inst, ok := a.store.Get(serverID)
	if !ok {
		return model.ServerInstance{}, errors.New("servidor no encontrado")
	}
	emit := func(p model.DownloadProgress) {
		if a.ctx != nil {
			wailsRuntime.EventsEmit(a.ctx, "download:progress", p)
		}
	}
	updated, err := updater.ApplyServerUpdate(a.ctx, a.downloader, inst, targetVersion, targetBuild, a.runner.IsRunning(serverID), emit)
	if err != nil {
		return model.ServerInstance{}, err
	}
	if err := a.store.Update(updated); err != nil {
		return model.ServerInstance{}, err
	}
	return updated, nil
}

// CloneServer duplicates a server instance into a new directory and registers it.
func (a *App) CloneServer(serverID, newName, destDir string, includeBackups bool) (model.ServerInstance, error) {
	done, err := a.beginOp("clone:"+serverID, "ya hay una clonación en curso para este servidor")
	if err != nil {
		return model.ServerInstance{}, err
	}
	defer done()

	if a.runner.IsRunning(serverID) {
		return model.ServerInstance{}, errors.New("detén el servidor antes de clonarlo")
	}
	inst, ok := a.store.Get(serverID)
	if !ok {
		return model.ServerInstance{}, errors.New("servidor no encontrado")
	}
	if strings.TrimSpace(newName) == "" || strings.TrimSpace(destDir) == "" {
		return model.ServerInstance{}, errors.New("indica un nombre y carpeta destino para el clon")
	}
	if err := worlds.CloneDirectory(inst.Dir, destDir, includeBackups); err != nil {
		return model.ServerInstance{}, err
	}
	cloned := inst
	cloned.ID = ""
	cloned.ProfileID = a.settings.ActiveProfileID()
	cloned.Name = strings.TrimSpace(newName)
	cloned.Dir = filepath.Clean(destDir)
	cloned.CreatedAt = time.Now().Format(time.RFC3339)
	return a.store.Add(cloned)
}

// ── Portable .craftdeck Packages & Google Drive ───────────

func (a *App) emitPackageProgress(p model.PackageProgress) {
	if a.ctx != nil {
		wailsRuntime.EventsEmit(a.ctx, "package:progress", p)
	}
}

func (a *App) beginPackageOp() (context.Context, func(), error) {
	a.pkgMu.Lock()
	if a.pkgActive {
		a.pkgMu.Unlock()
		return nil, nil, errors.New("ya hay una exportación o importación en curso")
	}
	ctx, cancel := context.WithCancel(a.ctx)
	a.pkgCancel = cancel
	a.pkgActive = true
	a.pkgMu.Unlock()
	return ctx, func() {
		cancel()
		a.pkgMu.Lock()
		a.pkgActive = false
		a.pkgCancel = nil
		a.pkgMu.Unlock()
	}, nil
}

// CancelPackageOp cancels any running .craftdeck export, import, or Google Drive transfer.
func (a *App) CancelPackageOp() {
	a.pkgMu.Lock()
	cancel := a.pkgCancel
	a.pkgMu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// GetGoogleDriveStatus returns the direct Google Drive OAuth2 connection state.
func (a *App) GetGoogleDriveStatus() model.GoogleDriveStatus {
	if a.gdrive == nil {
		return model.GoogleDriveStatus{FolderName: gdrive.FolderName}
	}
	return a.gdrive.Status()
}

// SaveGoogleDriveClientConfig saves optional user-provided Google Cloud Desktop OAuth credentials in OS secure storage.
func (a *App) SaveGoogleDriveClientConfig(clientID, clientSecret string) (model.GoogleDriveStatus, error) {
	if a.gdrive == nil {
		return model.GoogleDriveStatus{}, errors.New("servicio de Google Drive no disponible")
	}
	return a.gdrive.SaveClientConfig(clientID, clientSecret)
}

// LoginGoogleDrive opens Google's OAuth2 consent screen (scope: drive.file) and stores the refresh token securely.
func (a *App) LoginGoogleDrive() (model.GoogleDriveStatus, error) {
	if a.gdrive == nil {
		return model.GoogleDriveStatus{}, errors.New("servicio de Google Drive no disponible")
	}
	return a.gdrive.Login(a.ctx)
}

// LogoutGoogleDrive revokes the Google Drive session while preserving any custom OAuth Client ID/Secret.
func (a *App) LogoutGoogleDrive() error {
	if a.gdrive == nil {
		return nil
	}
	return a.gdrive.Logout(a.ctx)
}

// ListGoogleDrivePackages lists .craftdeck packages inside the user's CraftDeck Servers Drive folder.
func (a *App) ListGoogleDrivePackages() ([]model.DrivePackageFile, error) {
	if a.gdrive == nil {
		return nil, errors.New("servicio de Google Drive no disponible")
	}
	return a.gdrive.ListPackages(a.ctx)
}

// DeleteGoogleDrivePackage deletes a .craftdeck package from the user's Google Drive.
func (a *App) DeleteGoogleDrivePackage(fileID string) error {
	if a.gdrive == nil {
		return errors.New("servicio de Google Drive no disponible")
	}
	return a.gdrive.DeletePackage(a.ctx, fileID)
}

func countJarFilesInDir(dir string) int {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0
	}
	count := 0
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(strings.ToLower(e.Name()), ".jar") {
			count++
		}
	}
	return count
}

func (a *App) exportServerPackageToPath(serverID, destPath string, opts model.ExportPackageOptions) (model.PackageExportResult, error) {
	if a.runner.IsRunning(serverID) {
		return model.PackageExportResult{}, errors.New("detén el servidor antes de exportarlo")
	}
	inst, ok := a.store.Get(serverID)
	if !ok {
		return model.PackageExportResult{}, errors.New("servidor no encontrado")
	}
	if !strings.HasSuffix(strings.ToLower(destPath), ".craftdeck") {
		destPath += ".craftdeck"
	}
	if err := os.MkdirAll(filepath.Dir(destPath), 0o755); err != nil {
		return model.PackageExportResult{}, err
	}

	ctx, done, err := a.beginPackageOp()
	if err != nil {
		return model.PackageExportResult{}, err
	}
	defer done()

	manifest, sizeBytes, err := craftdeckpkg.ExportPackage(
		ctx,
		inst,
		a.GetSystemInfo().AppVersion,
		destPath,
		opts,
		"export-local",
		a.emitPackageProgress,
	)
	if err != nil {
		phase := "error"
		if errors.Is(err, context.Canceled) {
			phase = "canceled"
		}
		a.emitPackageProgress(model.PackageProgress{Operation: "export-local", Phase: phase, Message: err.Error()})
		return model.PackageExportResult{}, err
	}
	a.emitPackageProgress(model.PackageProgress{
		Operation:      "export-local",
		Phase:          "done",
		Message:        "Paquete exportado correctamente.",
		Percent:        1,
		ProcessedBytes: sizeBytes,
		TotalBytes:     sizeBytes,
		ProcessedFiles: manifest.FileCount,
		TotalFiles:     manifest.FileCount,
	})
	go func() {
		_, _ = craftdeckpkg.RegisterFileAssociation("")
	}()
	return model.PackageExportResult{
		Destination: "local",
		LocalPath:   destPath,
		FileName:    filepath.Base(destPath),
		SizeBytes:   sizeBytes,
		FileCount:   manifest.FileCount,
	}, nil
}

// ExportServerPackageLocal packs a stopped server into a local .craftdeck archive chosen via SaveFileDialog.
func (a *App) ExportServerPackageLocal(serverID string, opts model.ExportPackageOptions) (model.PackageExportResult, error) {
	if a.runner.IsRunning(serverID) {
		return model.PackageExportResult{}, errors.New("detén el servidor antes de exportarlo")
	}
	inst, ok := a.store.Get(serverID)
	if !ok {
		return model.PackageExportResult{}, errors.New("servidor no encontrado")
	}
	defaultName := craftdeckpkg.SuggestFileName(inst.Name)
	destPath, err := wailsRuntime.SaveFileDialog(a.ctx, wailsRuntime.SaveDialogOptions{
		Title:           "Exportar servidor CraftDeck",
		DefaultFilename: defaultName,
		Filters: []wailsRuntime.FileFilter{
			{DisplayName: "Paquete de servidor CraftDeck (*.craftdeck)", Pattern: "*.craftdeck"},
		},
	})
	if err != nil || destPath == "" {
		return model.PackageExportResult{}, err
	}
	return a.exportServerPackageToPath(serverID, destPath, opts)
}

func createSmartTempDir(preferredBaseDir, prefix string) (string, error) {
	if preferredBaseDir != "" {
		prefUsage, prefErr := disk.Usage(preferredBaseDir)
		sysUsage, sysErr := disk.Usage(os.TempDir())
		usePreferred := prefErr == nil && prefUsage != nil && (sysErr != nil || sysUsage == nil || prefUsage.Free >= sysUsage.Free)
		if usePreferred {
			if dir, err := os.MkdirTemp(preferredBaseDir, prefix); err == nil {
				return dir, nil
			}
		}
	}
	return os.MkdirTemp("", prefix)
}

// GetGoogleDriveQuota returns the authenticated user's Google Drive storage quota and available free space.
func (a *App) GetGoogleDriveQuota() (model.DriveStorageQuota, error) {
	if a.gdrive == nil || !a.gdrive.Status().Connected {
		return model.DriveStorageQuota{}, errors.New("Google Drive no conectado")
	}
	ctx, cancel := context.WithTimeout(a.ctx, 15*time.Second)
	defer cancel()
	return a.gdrive.GetStorageQuota(ctx)
}

// ExportServerPackageToDrive packs a stopped server into a temporary .craftdeck archive and uploads it to Google Drive.
func (a *App) ExportServerPackageToDrive(serverID string, opts model.ExportPackageOptions) (model.PackageExportResult, error) {
	if a.gdrive == nil || !a.gdrive.Status().Connected {
		return model.PackageExportResult{}, errors.New("conecta tu cuenta de Google Drive primero en Ajustes → Cuentas")
	}
	if a.runner.IsRunning(serverID) {
		return model.PackageExportResult{}, errors.New("detén el servidor antes de exportarlo a Google Drive")
	}
	inst, ok := a.store.Get(serverID)
	if !ok {
		return model.PackageExportResult{}, errors.New("servidor no encontrado")
	}

	ctx, done, err := a.beginPackageOp()
	if err != nil {
		return model.PackageExportResult{}, err
	}
	defer done()

	tmpDir, err := createSmartTempDir(filepath.Dir(inst.Dir), ".craftdeck-export-*")
	if err != nil {
		return model.PackageExportResult{}, err
	}
	defer os.RemoveAll(tmpDir)

	fileName := craftdeckpkg.SuggestFileName(inst.Name)
	tmpPkgPath := filepath.Join(tmpDir, fileName)

	manifest, sizeBytes, err := craftdeckpkg.ExportPackage(
		ctx,
		inst,
		a.GetSystemInfo().AppVersion,
		tmpPkgPath,
		opts,
		"export-drive",
		a.emitPackageProgress,
	)
	if err != nil {
		phase := "error"
		if errors.Is(err, context.Canceled) {
			phase = "canceled"
		}
		a.emitPackageProgress(model.PackageProgress{Operation: "export-drive", Phase: phase, Message: err.Error()})
		return model.PackageExportResult{}, err
	}

	if quota, qerr := a.gdrive.GetStorageQuota(ctx); qerr == nil && quota.AvailableBytes >= 0 && sizeBytes > quota.AvailableBytes {
		errMsg := fmt.Sprintf(
			"espacio insuficiente en Google Drive: el paquete pesa %.2f GB y solo tienes %.2f GB libres (prueba desactivar «Incluir motor del servidor» o libera espacio)",
			float64(sizeBytes)/(1024*1024*1024),
			float64(quota.AvailableBytes)/(1024*1024*1024),
		)
		a.emitPackageProgress(model.PackageProgress{Operation: "export-drive", Phase: "error", Message: errMsg})
		return model.PackageExportResult{}, errors.New(errMsg)
	}

	a.emitPackageProgress(model.PackageProgress{
		Operation:  "export-drive",
		Phase:      "uploading",
		Message:    "Subiendo a Google Drive...",
		Percent:    0,
		TotalBytes: sizeBytes,
	})
	uploaded, err := a.gdrive.UploadPackage(ctx, tmpPkgPath, manifest, func(doneBytes, totalBytes int64, speedBps float64) {
		pct := 0.0
		if totalBytes > 0 {
			pct = float64(doneBytes) / float64(totalBytes)
			if pct > 1 {
				pct = 1
			}
		}
		a.emitPackageProgress(model.PackageProgress{
			Operation:      "export-drive",
			Phase:          "uploading",
			Message:        "Subiendo a Google Drive...",
			Percent:        pct,
			ProcessedBytes: doneBytes,
			TotalBytes:     totalBytes,
			SpeedBps:       speedBps,
		})
	})
	if err != nil {
		phase := "error"
		if errors.Is(err, context.Canceled) {
			phase = "canceled"
		}
		a.emitPackageProgress(model.PackageProgress{Operation: "export-drive", Phase: phase, Message: err.Error()})
		return model.PackageExportResult{}, err
	}
	a.emitPackageProgress(model.PackageProgress{
		Operation:      "export-drive",
		Phase:          "done",
		Message:        "Subido a Google Drive.",
		Percent:        1,
		ProcessedBytes: sizeBytes,
		TotalBytes:     sizeBytes,
		ProcessedFiles: manifest.FileCount,
		TotalFiles:     manifest.FileCount,
	})
	return model.PackageExportResult{
		Destination:  "drive",
		DriveFileID:  uploaded.ID,
		DriveWebLink: uploaded.WebViewLink,
		FileName:     uploaded.Name,
		SizeBytes:    sizeBytes,
		FileCount:    manifest.FileCount,
	}, nil
}

// ConsumePendingPackagePath returns and clears a .craftdeck file passed via double-click / CLI args.
func (a *App) ConsumePendingPackagePath() string {
	a.pendingPkgMu.Lock()
	defer a.pendingPkgMu.Unlock()
	p := a.pendingPkgPath
	a.pendingPkgPath = ""
	return p
}

// InspectCraftDeckPackage validates a .craftdeck archive path from disk (used when double-clicked in Explorer).
func (a *App) InspectCraftDeckPackage(pkgPath string) (model.PackageInspectResult, error) {
	clean := strings.Trim(strings.TrimSpace(pkgPath), `"`)
	if clean == "" || !strings.HasSuffix(strings.ToLower(clean), ".craftdeck") {
		return model.PackageInspectResult{}, errors.New("archivo .craftdeck inválido")
	}
	return craftdeckpkg.InspectPackage(clean)
}

// PickCraftDeckPackage opens a file dialog for a .craftdeck package and returns its preview metadata.
func (a *App) PickCraftDeckPackage() (model.PackageInspectResult, error) {
	src, err := wailsRuntime.OpenFileDialog(a.ctx, wailsRuntime.OpenDialogOptions{
		Title: "Seleccionar paquete CraftDeck",
		Filters: []wailsRuntime.FileFilter{
			{DisplayName: "Paquete de servidor CraftDeck (*.craftdeck)", Pattern: "*.craftdeck"},
		},
	})
	if err != nil || src == "" {
		return model.PackageInspectResult{}, err
	}
	return craftdeckpkg.InspectPackage(src)
}

func isDownloadableEngine(t model.ServerType) bool {
	switch t {
	case model.TypeVanilla, model.TypePaperMC, model.TypePurpur, model.TypeFolia,
		model.TypeSpigot, model.TypeFabric, model.TypeQuilt, model.TypeForge, model.TypeNeoForge:
		return true
	default:
		return false
	}
}

func (a *App) importCraftDeckFromPath(ctx context.Context, pkgPath, name, destDir, operation string) (model.ServerInstance, error) {
	inst, manifest, err := craftdeckpkg.ImportPackage(ctx, pkgPath, destDir, name, operation, a.emitPackageProgress)
	if err != nil {
		return model.ServerInstance{}, err
	}

	// If the package was exported without the server engine, reinstall the exact version
	// while preserving the imported server.properties and eula.txt verbatim.
	if !manifest.Options.IncludeEngine && isDownloadableEngine(manifest.ServerType) && strings.TrimSpace(manifest.MCVersion) != "" {
		propsPath := filepath.Join(inst.Dir, "server.properties")
		eulaPath := filepath.Join(inst.Dir, "eula.txt")
		origProps, propsErr := os.ReadFile(propsPath)
		origEula, eulaErr := os.ReadFile(eulaPath)

		a.emitPackageProgress(model.PackageProgress{
			Operation: operation,
			Phase:     "installing-engine",
			Message:   fmt.Sprintf("Instalando motor %s %s...", manifest.ServerType, manifest.MCVersion),
			Percent:   -1,
		})

		dlInst, dlErr := a.downloader.InstallServer(ctx, model.CreateServerRequest{
			Name:       inst.Name,
			Icon:       inst.Icon,
			Dir:        inst.Dir,
			Type:       manifest.ServerType,
			MCVersion:  manifest.MCVersion,
			Build:      manifest.Build,
			Port:       inst.Port,
			MemoryMB:   inst.MemoryMB,
			JvmPreset:  inst.JvmPreset,
			AcceptEULA: true,
			OnlineMode: true,
		}, func(dp model.DownloadProgress) {
			a.emitPackageProgress(model.PackageProgress{
				Operation:      operation,
				Phase:          "installing-engine",
				Message:        dp.Message,
				Percent:        dp.Progress,
				ProcessedBytes: dp.Downloaded,
				TotalBytes:     dp.Total,
				SpeedBps:       dp.SpeedBps,
			})
		})

		// Restore original server.properties & eula.txt even if downloader wrote defaults.
		if propsErr == nil {
			_ = os.WriteFile(propsPath, origProps, 0o644)
		}
		if eulaErr == nil {
			_ = os.WriteFile(eulaPath, origEula, 0o644)
		}

		if dlErr != nil {
			return model.ServerInstance{}, fmt.Errorf("archivos extraídos, pero falló la reinstalación del motor %s %s: %w", manifest.ServerType, manifest.MCVersion, dlErr)
		}
		inst.LaunchMode = dlInst.LaunchMode
		inst.JarFile = dlInst.JarFile
		inst.ArgsFile = dlInst.ArgsFile
		inst.Build = dlInst.Build
	}

	inst.ProfileID = a.settings.ActiveProfileID()
	saved, err := a.store.Add(inst)
	if err != nil {
		return model.ServerInstance{}, err
	}
	a.emitPackageProgress(model.PackageProgress{
		Operation: operation,
		Phase:     "done",
		Message:   fmt.Sprintf("Servidor %q importado correctamente.", saved.Name),
		Percent:   1,
	})
	return saved, nil
}

// ImportServerPackageLocal extracts a local .craftdeck package into an empty folder and registers it in the active profile.
func (a *App) ImportServerPackageLocal(pkgPath, name, destDir string) (model.ServerInstance, error) {
	ctx, done, err := a.beginPackageOp()
	if err != nil {
		return model.ServerInstance{}, err
	}
	defer done()

	saved, err := a.importCraftDeckFromPath(ctx, pkgPath, name, destDir, "import-local")
	if err != nil {
		phase := "error"
		if errors.Is(err, context.Canceled) {
			phase = "canceled"
		}
		a.emitPackageProgress(model.PackageProgress{Operation: "import-local", Phase: phase, Message: err.Error()})
		return model.ServerInstance{}, err
	}
	return saved, nil
}

// ImportServerPackageFromDrive downloads a .craftdeck package from Google Drive, extracts it, and registers it in the active profile.
func (a *App) ImportServerPackageFromDrive(fileID, fileName, name, destDir string) (model.ServerInstance, error) {
	if a.gdrive == nil || !a.gdrive.Status().Connected {
		return model.ServerInstance{}, errors.New("conecta tu cuenta de Google Drive primero en Ajustes → Cuentas")
	}
	ctx, done, err := a.beginPackageOp()
	if err != nil {
		return model.ServerInstance{}, err
	}
	defer done()

	tmpDir, err := createSmartTempDir(filepath.Dir(destDir), ".craftdeck-import-*")
	if err != nil {
		return model.ServerInstance{}, err
	}
	defer os.RemoveAll(tmpDir)

	safeName := filepath.Base(strings.TrimSpace(fileName))
	if safeName == "" || safeName == "." {
		safeName = "server.craftdeck"
	}
	tmpPkgPath := filepath.Join(tmpDir, safeName)

	a.emitPackageProgress(model.PackageProgress{
		Operation: "import-drive",
		Phase:     "downloading",
		Message:   "Descargando desde Google Drive...",
		Percent:   0,
	})
	if _, err := a.gdrive.DownloadPackage(ctx, fileID, tmpPkgPath, func(doneBytes, totalBytes int64, speedBps float64) {
		pct := -1.0
		if totalBytes > 0 {
			pct = float64(doneBytes) / float64(totalBytes)
			if pct > 1 {
				pct = 1
			}
		}
		a.emitPackageProgress(model.PackageProgress{
			Operation:      "import-drive",
			Phase:          "downloading",
			Message:        "Descargando desde Google Drive...",
			Percent:        pct,
			ProcessedBytes: doneBytes,
			TotalBytes:     totalBytes,
			SpeedBps:       speedBps,
		})
	}); err != nil {
		phase := "error"
		if errors.Is(err, context.Canceled) {
			phase = "canceled"
		}
		a.emitPackageProgress(model.PackageProgress{Operation: "import-drive", Phase: phase, Message: err.Error()})
		return model.ServerInstance{}, err
	}

	saved, err := a.importCraftDeckFromPath(ctx, tmpPkgPath, name, destDir, "import-drive")
	if err != nil {
		phase := "error"
		if errors.Is(err, context.Canceled) {
			phase = "canceled"
		}
		a.emitPackageProgress(model.PackageProgress{Operation: "import-drive", Phase: phase, Message: err.Error()})
		return model.ServerInstance{}, err
	}
	return saved, nil
}

// ── Downloader / Installer Wizard ─────────────────────────

func (a *App) GetVersions(serverType string) ([]model.VersionEntry, error) {
	return a.downloader.GetVersions(a.ctx, model.ServerType(serverType))
}

func (a *App) GetBuilds(serverType, mcVersion string) ([]model.BuildEntry, error) {
	return a.downloader.GetBuilds(a.ctx, model.ServerType(serverType), mcVersion)
}

func (a *App) RefreshVersionCache() {
	a.downloader.ClearCache()
}

func (a *App) CreateServer(req model.CreateServerRequest) (model.ServerInstance, error) {
	a.dlMu.Lock()
	if a.dlActive {
		a.dlMu.Unlock()
		return model.ServerInstance{}, errors.New("ya hay una instalación en curso")
	}
	dlCtx, cancel := context.WithCancel(a.ctx)
	a.dlCancel = cancel
	a.dlActive = true
	a.dlMu.Unlock()

	defer func() {
		cancel()
		a.dlMu.Lock()
		a.dlActive = false
		a.dlCancel = nil
		a.dlMu.Unlock()
	}()

	emit := func(p model.DownloadProgress) {
		if a.ctx != nil {
			wailsRuntime.EventsEmit(a.ctx, "download:progress", p)
		}
	}

	inst, err := a.downloader.InstallServer(dlCtx, req, emit)
	if err != nil {
		if errors.Is(err, context.Canceled) {
			emit(model.DownloadProgress{Phase: "canceled", Message: "Instalación cancelada por el usuario.", Progress: 0})
			return model.ServerInstance{}, errors.New("instalación cancelada")
		}
		emit(model.DownloadProgress{Phase: "error", Message: err.Error(), Progress: 0})
		return model.ServerInstance{}, err
	}

	inst.ProfileID = a.settings.ActiveProfileID()
	return a.store.Add(inst)
}

func (a *App) CancelInstall() {
	a.dlMu.Lock()
	cancel := a.dlCancel
	a.dlMu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// ── Server Runtime Control, Console & Diagnostics ─────────

func (a *App) StartServer(serverID string) error {
	inst, ok := a.store.Get(serverID)
	if !ok {
		return errors.New("servidor no encontrado")
	}
	var extraArgs []string
	if a.connect != nil {
		extraArgs = a.connect.PrepareLaunchJVMArgs(inst)
	}
	if err := a.runner.StartWithExtraArgs(inst, extraArgs); err != nil {
		return err
	}
	a.scheduler.OnServerStarted(inst)
	return nil
}

func (a *App) StopServer(serverID string, force bool) error {
	return a.runner.Stop(serverID, force)
}

func (a *App) RestartServer(serverID string) error {
	inst, ok := a.store.Get(serverID)
	if !ok {
		return errors.New("servidor no encontrado")
	}
	var extraArgs []string
	if a.connect != nil {
		extraArgs = a.connect.PrepareLaunchJVMArgs(inst)
	}
	if err := a.runner.RestartWithExtraArgs(inst, extraArgs); err != nil {
		return err
	}
	a.scheduler.OnServerStarted(inst)
	return nil
}

func (a *App) SendCommand(serverID, command string) error {
	return a.runner.SendCommand(serverID, command)
}

func (a *App) GetServerStatus(serverID string) model.ServerStatus {
	alloc := 2048
	if inst, ok := a.store.Get(serverID); ok {
		alloc = inst.MemoryMB
	}
	return a.runner.GetStatus(serverID, alloc)
}

func (a *App) GetAllStatuses() map[string]model.ServerStatus {
	list := a.store.List()
	res := make(map[string]model.ServerStatus, len(list))
	for _, inst := range list {
		res[inst.ID] = a.runner.GetStatus(inst.ID, inst.MemoryMB)
	}
	return res
}

func (a *App) GetConsoleHistory(serverID string) []model.ConsoleLine {
	return a.runner.GetConsoleLines(serverID)
}

func (a *App) ClearConsole(serverID string) {
	a.runner.ClearConsole(serverID)
}

func (a *App) analyzeInstanceDiagnostics(inst model.ServerInstance, lines []model.ConsoleLine) []model.DiagnosticIssue {
	crashDir := inst.Dir
	if a.runner.IsRunning(inst.ID) {
		crashDir = ""
	}
	issues := diagnostics.Analyze(lines, inst.MCVersion, crashDir)
	for _, iss := range issues {
		if iss.ID == "java_version_mismatch" {
			jc := java.CheckCompatibility(inst.MCVersion, inst.JavaPath)
			issues = diagnostics.ReconcileJavaMismatch(issues, jc)
			break
		}
	}
	return issues
}

// AnalyzeServerDiagnostics scans console output and crash-reports for actionable issues.
func (a *App) AnalyzeServerDiagnostics(serverID string) []model.DiagnosticIssue {
	inst, ok := a.store.Get(serverID)
	if !ok {
		return []model.DiagnosticIssue{}
	}
	lines := a.runner.GetConsoleLines(serverID)
	return a.analyzeInstanceDiagnostics(inst, lines)
}

// ── Modrinth & CurseForge Mods / Plugins ──────────────────

func (a *App) GetAddonCapabilities(serverID string) (model.AddonCapabilities, error) {
	inst, ok := a.store.Get(serverID)
	if !ok {
		return model.AddonCapabilities{}, errors.New("servidor no encontrado")
	}
	return modrinth.CapabilitiesFor(inst), nil
}

func (a *App) SearchAddons(serverID, kind, query string) ([]model.AddonProject, error) {
	return a.SearchAddonsFrom(serverID, "modrinth", kind, query)
}

func (a *App) SearchAddonsFrom(serverID, source, kind, query string) ([]model.AddonProject, error) {
	inst, ok := a.store.Get(serverID)
	if !ok {
		return nil, errors.New("servidor no encontrado")
	}
	if strings.EqualFold(strings.TrimSpace(source), "curseforge") {
		return a.curseforge.SearchByKind(a.ctx, inst, kind, query, 24)
	}
	return a.modrinth.SearchByKind(a.ctx, inst, kind, query, 24)
}

func (a *App) ListInstalledAddons(serverID, kind string) ([]model.InstalledAddon, error) {
	inst, ok := a.store.Get(serverID)
	if !ok {
		return nil, errors.New("servidor no encontrado")
	}
	return modrinth.ListInstalledByKind(inst, kind)
}

func (a *App) InstallAddon(serverID, kind, projectID string) (model.AddonInstallResult, error) {
	return a.InstallAddonFrom(serverID, "modrinth", kind, projectID)
}

func (a *App) InstallAddonFrom(serverID, source, kind, projectID string) (model.AddonInstallResult, error) {
	src := strings.ToLower(strings.TrimSpace(source))
	if src == "" {
		src = "modrinth"
	}
	done, err := a.beginOp("addon:"+serverID+":"+src+":"+kind+":"+projectID, "este mod/plugin ya se está instalando")
	if err != nil {
		return model.AddonInstallResult{}, err
	}
	defer done()

	inst, ok := a.store.Get(serverID)
	if !ok {
		return model.AddonInstallResult{}, errors.New("servidor no encontrado")
	}
	if src == "curseforge" {
		return a.curseforge.InstallByKind(a.ctx, inst, kind, projectID)
	}
	return a.modrinth.InstallByKind(a.ctx, inst, kind, projectID)
}

func (a *App) InstallGeyserCrossplay(serverID string) ([]string, error) {
	done, err := a.beginOp("geyser:"+serverID, "GeyserMC + Floodgate ya se está instalando")
	if err != nil {
		return nil, err
	}
	defer done()

	inst, ok := a.store.Get(serverID)
	if !ok {
		return nil, errors.New("servidor no encontrado")
	}
	return a.modrinth.InstallGeyserCrossplay(a.ctx, inst)
}

func (a *App) ToggleAddon(serverID, kind, fileName string) (string, error) {
	inst, ok := a.store.Get(serverID)
	if !ok {
		return "", errors.New("servidor no encontrado")
	}
	return modrinth.ToggleAddonByKind(inst, kind, fileName)
}

func (a *App) DeleteAddon(serverID, kind, fileName string) error {
	inst, ok := a.store.Get(serverID)
	if !ok {
		return errors.New("servidor no encontrado")
	}
	return modrinth.DeleteAddonByKind(inst, kind, fileName)
}

func (a *App) ImportLocalAddon(serverID, kind string) (string, error) {
	inst, ok := a.store.Get(serverID)
	if !ok {
		return "", errors.New("servidor no encontrado")
	}
	picked, err := a.BrowseFile("Seleccionar Mod o Plugin (.jar)", "Archivos JAR (*.jar)", "*.jar")
	if err != nil || picked == "" {
		return "", err
	}
	return modrinth.ImportLocalAddonByKind(inst, kind, picked)
}

// ── DataPacks & Modpacks ──────────────────────────────────

func (a *App) ListDataPacks(serverID string) ([]model.InstalledAddon, error) {
	inst, ok := a.store.Get(serverID)
	if !ok {
		return nil, errors.New("servidor no encontrado")
	}
	return worlds.ListDataPacks(inst.Dir)
}

func (a *App) ToggleDataPack(serverID, fileName string) (string, error) {
	inst, ok := a.store.Get(serverID)
	if !ok {
		return "", errors.New("servidor no encontrado")
	}
	return worlds.ToggleDataPack(inst.Dir, fileName)
}

func (a *App) DeleteDataPack(serverID, fileName string) error {
	inst, ok := a.store.Get(serverID)
	if !ok {
		return errors.New("servidor no encontrado")
	}
	return worlds.DeleteDataPack(inst.Dir, fileName)
}

func (a *App) ImportLocalDataPack(serverID string) (string, error) {
	inst, ok := a.store.Get(serverID)
	if !ok {
		return "", errors.New("servidor no encontrado")
	}
	picked, err := a.BrowseFile("Seleccionar DataPack (.zip)", "Archivos ZIP (*.zip)", "*.zip")
	if err != nil || picked == "" {
		return "", err
	}
	return worlds.ImportLocalDataPack(inst.Dir, picked)
}

func (a *App) SearchDataPacksFrom(serverID, source, query string) ([]model.AddonProject, error) {
	inst, ok := a.store.Get(serverID)
	if !ok {
		return nil, errors.New("servidor no encontrado")
	}
	if strings.EqualFold(strings.TrimSpace(source), "curseforge") {
		return a.curseforge.SearchDataPacks(a.ctx, inst.MCVersion, query, 24)
	}
	return a.modrinth.SearchDataPacks(a.ctx, inst.MCVersion, query, 24)
}

func (a *App) InstallDataPackFrom(serverID, source, projectID string) (model.AddonInstallResult, error) {
	src := strings.ToLower(strings.TrimSpace(source))
	if src == "" {
		src = "modrinth"
	}
	done, err := a.beginOp("datapack:"+serverID+":"+src+":"+projectID, "este DataPack ya se está instalando")
	if err != nil {
		return model.AddonInstallResult{}, err
	}
	defer done()

	inst, ok := a.store.Get(serverID)
	if !ok {
		return model.AddonInstallResult{}, errors.New("servidor no encontrado")
	}
	if src == "curseforge" {
		return a.curseforge.InstallDataPack(a.ctx, inst, projectID)
	}
	return a.modrinth.InstallDataPack(a.ctx, inst, projectID)
}

func (a *App) PickLocalModpackFile() (string, error) {
	return a.BrowseFile("Seleccionar Modpack (.mrpack o .zip)", "Modpacks (*.mrpack, *.zip)", "*.mrpack;*.zip")
}

func (a *App) SearchModpacks(source, query, loader, mcVersion string) ([]model.AddonProject, error) {
	return a.modpacks.SearchModpacks(a.ctx, source, query, loader, mcVersion, 24)
}

func (a *App) SearchModpacksPage(source, query, loader, mcVersion string, offset int) (model.ModpackSearchPage, error) {
	return a.modpacks.SearchModpacksPage(a.ctx, source, query, loader, mcVersion, 24, offset)
}

func (a *App) InspectLocalModpack(filePath string) (model.ModpackMeta, error) {
	return a.modpacks.InspectLocal(filePath)
}

func (a *App) InspectRemoteModpack(source, projectID string) (model.ModpackMeta, error) {
	return a.modpacks.InspectRemote(a.ctx, source, projectID)
}

func (a *App) InspectRemoteModpackFor(source, projectID, loader, mcVersion string) (model.ModpackMeta, error) {
	return a.modpacks.InspectRemoteFor(a.ctx, source, projectID, loader, mcVersion)
}

func (a *App) CreateServerFromModpack(req model.CreateFromModpackRequest) (model.ModpackInstallResult, error) {
	a.dlMu.Lock()
	if a.dlActive {
		a.dlMu.Unlock()
		return model.ModpackInstallResult{}, errors.New("ya hay una instalación en curso")
	}
	dlCtx, cancel := context.WithCancel(a.ctx)
	a.dlCancel = cancel
	a.dlActive = true
	a.dlMu.Unlock()

	defer func() {
		cancel()
		a.dlMu.Lock()
		a.dlActive = false
		a.dlCancel = nil
		a.dlMu.Unlock()
	}()

	emit := func(p model.DownloadProgress) {
		if a.ctx != nil {
			wailsRuntime.EventsEmit(a.ctx, "download:progress", p)
		}
	}

	res, err := a.modpacks.CreateServerFromModpack(dlCtx, req, emit)
	if err != nil {
		if errors.Is(err, context.Canceled) {
			emit(model.DownloadProgress{Phase: "canceled", Message: "Instalación cancelada por el usuario.", Progress: 0})
			return model.ModpackInstallResult{}, errors.New("instalación cancelada")
		}
		emit(model.DownloadProgress{Phase: "error", Message: err.Error(), Progress: 0})
		return model.ModpackInstallResult{}, err
	}

	if res.Instance != nil {
		res.Instance.ProfileID = a.settings.ActiveProfileID()
		saved, addErr := a.store.Add(*res.Instance)
		if addErr != nil {
			return model.ModpackInstallResult{}, addErr
		}
		res.Instance = &saved
	}
	return res, nil
}

func (a *App) ApplyModpackToServer(serverID, source, projectID, localPath string) (model.ModpackInstallResult, error) {
	return a.ApplyModpackVersionToServer(serverID, source, projectID, "", localPath)
}

func (a *App) ApplyModpackVersionToServer(serverID, source, projectID, versionID, localPath string) (model.ModpackInstallResult, error) {
	done, err := a.beginOp("modpack:"+serverID, "ya hay un Modpack instalándose en este servidor")
	if err != nil {
		return model.ModpackInstallResult{}, err
	}
	defer done()

	inst, ok := a.store.Get(serverID)
	if !ok {
		return model.ModpackInstallResult{}, errors.New("servidor no encontrado")
	}
	emit := func(p model.DownloadProgress) {
		if a.ctx != nil {
			wailsRuntime.EventsEmit(a.ctx, "modpack:progress", p)
		}
	}
	return a.modpacks.ApplyVersionToExistingServer(a.ctx, inst, source, projectID, versionID, localPath, a.runner.IsRunning(serverID), emit)
}

// ── Worlds & File Explorer ────────────────────────────────

func (a *App) GetWorldSummary(serverID string) (model.WorldSummary, error) {
	inst, ok := a.store.Get(serverID)
	if !ok {
		return model.WorldSummary{}, errors.New("servidor no encontrado")
	}
	return worlds.GetSummary(inst.Dir), nil
}

func (a *App) ResetWorldDimension(serverID, dimension string, createPreBackup bool) error {
	done, err := a.beginOp("world:"+serverID, "ya hay una operación de mundo en curso")
	if err != nil {
		return err
	}
	defer done()

	inst, ok := a.store.Get(serverID)
	if !ok {
		return errors.New("servidor no encontrado")
	}
	if a.runner.IsRunning(serverID) {
		return errors.New("detén el servidor antes de reiniciar una dimensión")
	}
	if createPreBackup {
		_, _, _ = backup.Create(inst.Dir, nil)
	}
	return worlds.ResetDimension(inst.Dir, dimension, false)
}

// ApplyServerWorldIcon converts an image to exact 64x64 server-icon.png in the server folder.
func (a *App) ApplyServerWorldIcon(serverID, srcPath, fitMode string, pixelArt bool, rotateDeg int, flipH bool, flipV bool) (string, error) {
	inst, ok := a.store.Get(serverID)
	if !ok {
		return "", errors.New("servidor no encontrado")
	}
	mode := "cover"
	if strings.EqualFold(strings.TrimSpace(fitMode), "contain") {
		mode = "contain"
	}
	return worlds.SetServerIconTransformed(inst.Dir, srcPath, mode, pixelArt, rotateDeg, flipH, flipV)
}

// ClearServerWorldIcon removes server-icon.png from the server folder.
func (a *App) ClearServerWorldIcon(serverID string) error {
	inst, ok := a.store.Get(serverID)
	if !ok {
		return errors.New("servidor no encontrado")
	}
	return worlds.ClearServerIcon(inst.Dir)
}

func (a *App) PickAndSetServerIcon(serverID string) (string, error) {
	inst, ok := a.store.Get(serverID)
	if !ok {
		return "", errors.New("servidor no encontrado")
	}
	picked, err := a.BrowseFile("Elegir imagen para server-icon.png (64x64)", "Imágenes (*.png;*.jpg;*.jpeg;*.webp;*.gif)", "*.png;*.jpg;*.jpeg;*.webp;*.gif")
	if err != nil || picked == "" {
		return "", err
	}
	return worlds.SetServerIcon(inst.Dir, picked)
}

func (a *App) ListServerFiles(serverID, relPath string) ([]model.FileEntry, error) {
	inst, ok := a.store.Get(serverID)
	if !ok {
		return nil, errors.New("servidor no encontrado")
	}
	return files.ListDir(inst.Dir, relPath)
}

func (a *App) ReadServerFile(serverID, relPath string) (string, error) {
	inst, ok := a.store.Get(serverID)
	if !ok {
		return "", errors.New("servidor no encontrado")
	}
	return files.ReadTextFile(inst.Dir, relPath)
}

func (a *App) WriteServerFile(serverID, relPath, content string) error {
	inst, ok := a.store.Get(serverID)
	if !ok {
		return errors.New("servidor no encontrado")
	}
	return files.WriteTextFile(inst.Dir, relPath, content)
}

// ── Network, UPnP, playit.gg & Discord ────────────────────

// resolveServerPorts reads the live server-port from server.properties (syncing inst.Port if drifted)
// and detects GeyserMC Bedrock UDP port (default 19132) if installed in plugins/.
func (a *App) resolveServerPorts(inst model.ServerInstance) (javaPort int, bedrockPort int, geyserDetected bool) {
	javaPort = inst.Port
	if javaPort <= 0 || javaPort > 65535 {
		javaPort = 25565
	}
	if props, err := serverfiles.LoadProperties(inst.Dir); err == nil {
		if rawPort := strings.TrimSpace(props["server-port"]); rawPort != "" {
			if p, perr := strconv.Atoi(rawPort); perr == nil && p > 0 && p <= 65535 {
				javaPort = p
				if inst.Port != p {
					inst.Port = p
					_ = a.store.Update(inst)
				}
			}
		}
	}

	bedrockPort = 19132
	pluginsDir := filepath.Join(inst.Dir, "plugins")
	if entries, err := os.ReadDir(pluginsDir); err == nil {
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			low := strings.ToLower(e.Name())
			if strings.Contains(low, "geyser") && strings.HasSuffix(low, ".jar") {
				geyserDetected = true
				break
			}
		}
	}
	if geyserDetected {
		if rawCfg, err := os.ReadFile(filepath.Join(pluginsDir, "Geyser-Spigot", "config.yml")); err == nil {
			inBedrock := false
			for _, line := range strings.Split(string(rawCfg), "\n") {
				trimmed := strings.TrimSpace(line)
				if trimmed == "" || strings.HasPrefix(trimmed, "#") {
					continue
				}
				if !strings.HasPrefix(line, " ") && !strings.HasPrefix(line, "\t") {
					inBedrock = strings.HasPrefix(trimmed, "bedrock:")
					continue
				}
				if inBedrock && strings.HasPrefix(trimmed, "port:") {
					val := strings.TrimSpace(strings.TrimPrefix(trimmed, "port:"))
					if idx := strings.Index(val, "#"); idx >= 0 {
						val = strings.TrimSpace(val[:idx])
					}
					if bp, berr := strconv.Atoi(val); berr == nil && bp > 0 && bp <= 65535 {
						bedrockPort = bp
					}
					break
				}
			}
		}
	}
	return javaPort, bedrockPort, geyserDetected
}

func (a *App) GetNetworkInfo(serverID string) (model.NetworkInfo, error) {
	inst, ok := a.store.Get(serverID)
	if !ok {
		return model.NetworkInfo{}, errors.New("servidor no encontrado")
	}
	javaPort, bedrockPort, geyser := a.resolveServerPorts(inst)
	return a.network.GetNetworkInfo(javaPort, bedrockPort, geyser), nil
}

func (a *App) OpenUPnPPort(serverID string) (string, error) {
	inst, ok := a.store.Get(serverID)
	if !ok {
		return "", errors.New("servidor no encontrado")
	}
	javaPort, _, _ := a.resolveServerPorts(inst)
	return a.network.OpenUPnP(a.ctx, javaPort)
}

func (a *App) CloseUPnPPort(serverID string) error {
	inst, ok := a.store.Get(serverID)
	if !ok {
		return errors.New("servidor no encontrado")
	}
	javaPort, _, _ := a.resolveServerPorts(inst)
	return a.network.CloseUPnP(a.ctx, javaPort)
}

// ── CraftDeck Connect ─────────────────────────────────────

func (a *App) GetConnectStatus(serverID string) model.ConnectSessionStatus {
	return a.connect.GetStatus(serverID)
}

func (a *App) DiagnoseConnect(serverID, customGateway string) (model.ConnectNetworkReport, error) {
	return a.connect.Diagnose(a.ctx, serverID, customGateway)
}

func (a *App) ShareServerConnect(req model.ConnectShareRequest) (model.ConnectSessionStatus, error) {
	return a.connect.Share(a.ctx, req)
}

func (a *App) StopServerConnect(serverID string) model.ConnectSessionStatus {
	return a.connect.Stop(serverID)
}

func (a *App) SaveConnectConfig(serverID string, cfg model.ConnectServerConfig) (model.ServerInstance, error) {
	inst, ok := a.store.Get(serverID)
	if !ok {
		return model.ServerInstance{}, errors.New("servidor no encontrado")
	}
	clean := connect.SanitizeConfig(cfg)
	inst.Connect = &clean
	if err := a.store.Update(inst); err != nil {
		return model.ServerInstance{}, err
	}
	return inst, nil
}

func (a *App) GetConnectCompatibilityMatrix() []model.ConnectEngineSupport {
	return connect.CompatibilityMatrix()
}

func (a *App) InstallConnectCompatPlugin(serverID, plugin string) (string, error) {
	done, err := a.beginOp("connect-compat:"+serverID+":"+plugin, "el plugin de compatibilidad ya se está instalando")
	if err != nil {
		return "", err
	}
	defer done()

	inst, ok := a.store.Get(serverID)
	if !ok {
		return "", errors.New("servidor no encontrado")
	}
	support := connect.EngineSupportFor(inst.Type)
	key := strings.ToLower(strings.TrimSpace(plugin))
	switch key {
	case "geyser":
		if !support.CrossplaySupported || support.GeyserMethod != "plugin" {
			return "", fmt.Errorf("%s no soporta Geyser como plugin de Paper/Spigot (%s)", support.Label, support.Notes)
		}
		files, err := a.modrinth.InstallGeyserCrossplay(a.ctx, inst)
		if err != nil {
			return "", err
		}
		return strings.Join(files, ", "), nil
	case "viaversion", "viabackwards", "viarewind":
		if key == "viaversion" && !support.ViaVersionSupported {
			return "", fmt.Errorf("%s no soporta el plugin ViaVersion", support.Label)
		}
		if key == "viabackwards" && !support.ViaBackwardsSupported {
			return "", fmt.Errorf("%s no soporta el plugin ViaBackwards", support.Label)
		}
		if key == "viarewind" && !support.ViaRewindSupported {
			return "", fmt.Errorf("%s no soporta el plugin ViaRewind", support.Label)
		}
		res, err := a.modrinth.InstallByKind(a.ctx, inst, "plugins", key)
		if err != nil {
			return "", err
		}
		return res.FileName, nil
	default:
		return "", fmt.Errorf("plugin de compatibilidad no reconocido: %s", plugin)
	}
}

func (a *App) ProvisionConnectRelay(serverID, publicIP string, controlPort int) (model.ConnectRelayConfig, error) {
	inst, ok := a.store.Get(serverID)
	if !ok {
		return model.ConnectRelayConfig{}, errors.New("servidor no encontrado")
	}
	cfg := connect.DefaultConfig()
	if inst.Connect != nil {
		cfg = connect.SanitizeConfig(*inst.Connect)
	}
	jp, bp, _ := a.resolveServerPorts(inst)
	ports := connect.RequiredPorts(cfg.Edition, jp, bp, cfg.Transport)
	baseDir, err := os.UserConfigDir()
	if err != nil {
		return model.ConnectRelayConfig{}, err
	}
	outDir := filepath.Join(baseDir, "MinecraftServerManager", "connect-relay", fmt.Sprintf("%s-%d", serverID, time.Now().Unix()))
	res, err := connect.ProvisionRelayProfiles(publicIP, controlPort, ports, outDir)
	if err != nil {
		return model.ConnectRelayConfig{}, err
	}
	cfg.Relay.Enabled = true
	cfg.Relay.ServerAddr = strings.TrimSpace(publicIP)
	if controlPort <= 0 || controlPort > 65535 {
		controlPort = connect.DefaultRelayPort
	}
	cfg.Relay.ServerPort = controlPort
	cfg.Relay.ProfileDir = res.RootDir
	cfg.Relay.CertExpiresAt = res.CertExpiresAt.UTC().Format(time.RFC3339)
	cfg.Relay.CertValid = true
	inst.Connect = &cfg
	_ = a.store.Update(inst)
	return cfg.Relay, nil
}

func (a *App) VerifyConnectRelayBinary(serverID, binaryPath string) (string, error) {
	inst, ok := a.store.Get(serverID)
	if !ok {
		return "", errors.New("servidor no encontrado")
	}
	if inst.Connect == nil || inst.Connect.Relay.ProfileDir == "" {
		return "", errors.New("genera primero los perfiles privados de CraftDeck Relay")
	}
	return connect.VerifyFRPConfig(a.ctx, inst.Connect.Relay.ProfileDir, binaryPath)
}

func (a *App) DownloadOfficialFRPBinary() (string, error) {
	baseDir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	dest := filepath.Join(baseDir, "MinecraftServerManager", "tools", "frp")
	frpcPath, _, err := connect.DownloadOfficialFRP(a.ctx, dest)
	return frpcPath, err
}

func (a *App) AnalyzeConnectPilotCSV(csvContent string) (model.ConnectPilotReport, error) {
	return connect.AnalyzePilotCSV(strings.NewReader(csvContent))
}

func (a *App) ConfirmConnectExternalJoin(serverID, edition string) model.ConnectSessionStatus {
	return a.connect.MarkExternalVerified(serverID, edition)
}

func (a *App) GetTunnelStatus() model.TunnelStatus {
	return a.network.ActiveTunnelStatus()
}

func (a *App) ListTunnelProviders() []model.TunnelProviderInfo {
	return a.network.ListTunnelProviders()
}

func (a *App) InstallTunnelProvider(provider string) error {
	done, err := a.beginOp("tunnel-install:"+provider, "el proveedor de túnel ya se está instalando")
	if err != nil {
		return err
	}
	defer done()
	return a.network.InstallTunnelProvider(a.ctx, provider)
}

func (a *App) StartTunnel(provider string, serverID string) error {
	port := 25565
	serverName := ""
	if inst, ok := a.store.Get(serverID); ok {
		port, _, _ = a.resolveServerPorts(inst)
		serverName = inst.Name
	}
	return a.network.StartTunnel(provider, serverID, serverName, port)
}

func (a *App) StopTunnel() {
	a.network.StopAllTunnels()
}

func (a *App) ResetPlayitLink() error {
	return a.network.ResetPlayitLink()
}

func (a *App) DownloadPlayitAgent() error {
	return a.InstallTunnelProvider("playit")
}

func (a *App) StartPlayitTunnel() error {
	return a.network.StartTunnel("playit", "", "", 25565)
}

func (a *App) StopPlayitTunnel() {
	a.network.StopAllTunnels()
}

// ── Private Mesh VPN (Tailscale / Radmin VPN) & Windows Firewall ──

func (a *App) GetVPNOverview(serverID string) (model.VPNOverview, error) {
	inst, ok := a.store.Get(serverID)
	if !ok {
		return model.VPNOverview{}, errors.New("servidor no encontrado")
	}
	javaPort, bedrockPort, geyser := a.resolveServerPorts(inst)
	return a.network.GetVPNOverview(javaPort, bedrockPort, geyser), nil
}

func (a *App) ConnectTailscale() (string, error) {
	done, err := a.beginOp("vpn:tailscale-connect", "Tailscale ya se está conectando")
	if err != nil {
		return "", err
	}
	defer done()
	return network.ConnectTailscale()
}

func (a *App) DisconnectTailscale() error {
	return network.DisconnectTailscale()
}

func (a *App) LaunchRadminVPN() error {
	return network.LaunchRadminVPN()
}

func (a *App) InstallVPNProvider(provider string) error {
	done, err := a.beginOp("vpn:install:"+provider, "esta VPN ya se está instalando")
	if err != nil {
		return err
	}
	defer done()
	return network.InstallVPNProvider(a.ctx, provider)
}

func (a *App) AllowServerFirewall(serverID string) (model.FirewallStatus, error) {
	done, err := a.beginOp("firewall:"+serverID, "ya se están configurando las reglas del Firewall")
	if err != nil {
		return model.FirewallStatus{}, err
	}
	defer done()
	inst, ok := a.store.Get(serverID)
	if !ok {
		return model.FirewallStatus{}, errors.New("servidor no encontrado")
	}
	javaPort, bedrockPort, geyser := a.resolveServerPorts(inst)
	javaCheck := java.CheckCompatibility(inst.MCVersion, inst.JavaPath)
	if err := network.AllowFirewallPorts(javaPort, bedrockPort, geyser, javaCheck.SelectedPath); err != nil {
		return model.FirewallStatus{}, err
	}
	return network.CheckFirewallRules(javaPort, bedrockPort, geyser), nil
}

func (a *App) TestVPNPort(ip string, port int) bool {
	return network.IsAddrListening(ip, port)
}

func (a *App) TestDiscordWebhook(webhookURL, serverName, botName, avatarURL, colorHex string) error {
	return scheduler.SendDiscordEmbedCustom(
		a.ctx,
		webhookURL,
		fmt.Sprintf("✅ Conexión exitosa · %s", serverName),
		"CraftDeck enviará alertas automáticas de este servidor aquí.",
		scheduler.ColorGreen,
		scheduler.DiscordEmbedOptions{
			Username:  botName,
			AvatarURL: avatarURL,
			ColorHex:  colorHex,
		},
	)
}

// ── server.properties ─────────────────────────────────────

func (a *App) GetProperties(serverID string) (map[string]string, error) {
	inst, ok := a.store.Get(serverID)
	if !ok {
		return nil, errors.New("servidor no encontrado")
	}
	return serverfiles.LoadProperties(inst.Dir)
}

func (a *App) SaveProperties(serverID string, props map[string]string) error {
	return a.SavePropertiesAndRestart(serverID, props, false)
}

// SavePropertiesAndRestart persists server.properties safely. When restartIfRunning is true and the server is online,
// it stops the server FIRST so Minecraft cannot overwrite server.properties on shutdown, writes the new values, then starts it again.
func (a *App) SavePropertiesAndRestart(serverID string, props map[string]string, restartIfRunning bool) error {
	done, err := a.beginOp("props:"+serverID, "ya se está guardando server.properties")
	if err != nil {
		return err
	}
	defer done()

	inst, ok := a.store.Get(serverID)
	if !ok {
		return errors.New("servidor no encontrado")
	}

	wasRunning := a.runner.IsRunning(serverID)
	if restartIfRunning && wasRunning {
		if err := a.runner.Stop(serverID, false); err != nil {
			return fmt.Errorf("no se pudo detener el servidor antes de guardar: %w", err)
		}
		time.Sleep(500 * time.Millisecond)
	}

	if err := serverfiles.SaveProperties(inst.Dir, props); err != nil {
		return err
	}
	if portStr, exists := props["server-port"]; exists {
		if p, err := strconv.Atoi(strings.TrimSpace(portStr)); err == nil && p > 0 && p <= 65535 {
			inst.Port = p
			_ = a.store.Update(inst)
		}
	}

	if restartIfRunning && wasRunning {
		return a.StartServer(serverID)
	}
	return nil
}

// ── Players (Whitelist, Ops, Bans, Live Actions) ──────────

func (a *App) GetPlayerLists(serverID string) (model.PlayerLists, error) {
	inst, ok := a.store.Get(serverID)
	if !ok {
		return model.PlayerLists{}, errors.New("servidor no encontrado")
	}
	return serverfiles.GetPlayerLists(inst.Dir), nil
}

func (a *App) AddWhitelist(serverID, name string) error {
	inst, ok := a.store.Get(serverID)
	if !ok {
		return errors.New("servidor no encontrado")
	}
	clean, err := serverfiles.ValidatePlayerName(name)
	if err != nil {
		return err
	}
	if a.runner.IsRunning(serverID) {
		_ = a.runner.SendCommand(serverID, "whitelist add "+clean)
		time.Sleep(250 * time.Millisecond)
		_ = serverfiles.AddWhitelist(a.ctx, inst.Dir, clean)
		return nil
	}
	return serverfiles.AddWhitelist(a.ctx, inst.Dir, clean)
}

func (a *App) RemoveWhitelist(serverID, name string) error {
	inst, ok := a.store.Get(serverID)
	if !ok {
		return errors.New("servidor no encontrado")
	}
	clean, err := serverfiles.ValidatePlayerName(name)
	if err != nil {
		return err
	}
	if a.runner.IsRunning(serverID) {
		_ = a.runner.SendCommand(serverID, "whitelist remove "+clean)
		time.Sleep(250 * time.Millisecond)
		_ = serverfiles.RemoveWhitelist(inst.Dir, clean)
		return nil
	}
	return serverfiles.RemoveWhitelist(inst.Dir, clean)
}

func (a *App) AddOp(serverID, name string, level int) error {
	inst, ok := a.store.Get(serverID)
	if !ok {
		return errors.New("servidor no encontrado")
	}
	clean, err := serverfiles.ValidatePlayerName(name)
	if err != nil {
		return err
	}
	if a.runner.IsRunning(serverID) {
		_ = a.runner.SendCommand(serverID, "op "+clean)
		time.Sleep(250 * time.Millisecond)
		_ = serverfiles.AddOp(a.ctx, inst.Dir, clean, level)
		return nil
	}
	return serverfiles.AddOp(a.ctx, inst.Dir, clean, level)
}

func (a *App) RemoveOp(serverID, name string) error {
	inst, ok := a.store.Get(serverID)
	if !ok {
		return errors.New("servidor no encontrado")
	}
	clean, err := serverfiles.ValidatePlayerName(name)
	if err != nil {
		return err
	}
	if a.runner.IsRunning(serverID) {
		_ = a.runner.SendCommand(serverID, "deop "+clean)
		time.Sleep(250 * time.Millisecond)
		_ = serverfiles.RemoveOp(inst.Dir, clean)
		return nil
	}
	return serverfiles.RemoveOp(inst.Dir, clean)
}

func sanitizeInlineReason(reason string) string {
	r := strings.NewReplacer("\r", " ", "\n", " ", "\x00", "")
	return strings.TrimSpace(r.Replace(reason))
}

func (a *App) BanPlayer(serverID, name, reason string) error {
	inst, ok := a.store.Get(serverID)
	if !ok {
		return errors.New("servidor no encontrado")
	}
	clean, err := serverfiles.ValidatePlayerName(name)
	if err != nil {
		return err
	}
	safeReason := sanitizeInlineReason(reason)
	if a.runner.IsRunning(serverID) {
		cmd := "ban " + clean
		if safeReason != "" {
			cmd += " " + safeReason
		}
		_ = a.runner.SendCommand(serverID, cmd)
		time.Sleep(250 * time.Millisecond)
		_ = serverfiles.BanPlayer(a.ctx, inst.Dir, clean, safeReason)
		return nil
	}
	return serverfiles.BanPlayer(a.ctx, inst.Dir, clean, safeReason)
}

func (a *App) PardonPlayer(serverID, name string) error {
	inst, ok := a.store.Get(serverID)
	if !ok {
		return errors.New("servidor no encontrado")
	}
	clean, err := serverfiles.ValidatePlayerName(name)
	if err != nil {
		return err
	}
	if a.runner.IsRunning(serverID) {
		_ = a.runner.SendCommand(serverID, "pardon "+clean)
		time.Sleep(250 * time.Millisecond)
		_ = serverfiles.PardonPlayer(inst.Dir, clean)
		return nil
	}
	return serverfiles.PardonPlayer(inst.Dir, clean)
}

func (a *App) KickPlayer(serverID, name, reason string) error {
	clean, err := serverfiles.ValidatePlayerName(name)
	if err != nil {
		return err
	}
	safeReason := sanitizeInlineReason(reason)
	cmd := "kick " + clean
	if safeReason != "" {
		cmd += " " + safeReason
	}
	return a.runner.SendCommand(serverID, cmd)
}

// ── Backups ───────────────────────────────────────────────

func (a *App) ListBackups(serverID string) ([]model.BackupInfo, error) {
	inst, ok := a.store.Get(serverID)
	if !ok {
		return nil, errors.New("servidor no encontrado")
	}
	return backup.List(inst.Dir), nil
}

func (a *App) CreateBackup(serverID string) (model.BackupInfo, error) {
	done, err := a.beginOp("backup:"+serverID, "ya hay un backup o restauración en curso para este servidor")
	if err != nil {
		return model.BackupInfo{}, err
	}
	defer done()

	inst, ok := a.store.Get(serverID)
	if !ok {
		return model.BackupInfo{}, errors.New("servidor no encontrado")
	}

	var hooks *backup.SaveHooks
	if a.runner.IsRunning(serverID) {
		hooks = &backup.SaveHooks{
			Prepare: func() {
				_ = a.runner.SendCommand(serverID, "save-off")
				_ = a.runner.SendCommand(serverID, "save-all flush")
				time.Sleep(1500 * time.Millisecond)
			},
			Resume: func() {
				_ = a.runner.SendCommand(serverID, "save-on")
			},
		}
	}

	info, _, err := backup.Create(inst.Dir, hooks)
	return info, err
}

func (a *App) RestoreBackup(serverID, backupName string) error {
	done, err := a.beginOp("backup:"+serverID, "ya hay un backup o restauración en curso para este servidor")
	if err != nil {
		return err
	}
	defer done()

	inst, ok := a.store.Get(serverID)
	if !ok {
		return errors.New("servidor no encontrado")
	}
	return backup.Restore(inst.Dir, backupName, a.runner.IsRunning(serverID))
}

func (a *App) DeleteBackup(serverID, backupName string) error {
	inst, ok := a.store.Get(serverID)
	if !ok {
		return errors.New("servidor no encontrado")
	}
	return backup.Delete(inst.Dir, backupName)
}

// ── Lightweight AI Assistant (Cloudflare Workers AI + Instant Guide) ──

// GetAssistantStatus returns the active mode, selected Cloudflare AI model, and legacy cache bytes.
func (a *App) GetAssistantStatus() model.AssistantStatus {
	return a.assistant.Status()
}

// ListAssistantFreeModels returns curated Cloudflare Workers AI models (or fallback list when offline).
func (a *App) ListAssistantFreeModels(forceRefresh bool) []model.AssistantFreeModel {
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	return a.assistant.ListFreeModels(ctx, forceRefresh)
}

// DetectAssistantProviders probes loopback Ollama (11434) and LM Studio (1234) servers for local models.
func (a *App) DetectAssistantProviders() []model.AssistantLocalProvider {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	return a.assistant.DetectLocalProviders(ctx)
}

// ClearLegacyAssistantCache deletes leftover files from the old local llama-server runtime in tools/ai.
func (a *App) ClearLegacyAssistantCache() error {
	return a.assistant.ClearLegacyCache()
}

// SendAssistantMessage sends a user prompt to Cloudflare Workers AI, Instant Guide, or loopback Ollama/LM Studio.
func (a *App) SendAssistantMessage(req model.AssistantChatRequest) error {
	ctx := a.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	return a.assistant.SendMessage(ctx, req)
}

// CancelAssistantGeneration cancels an in-flight assistant reply.
func (a *App) CancelAssistantGeneration() {
	a.assistant.CancelGeneration()
}

func sanitizeAssistantFolderSlug(name string) string {
	var b strings.Builder
	for _, r := range name {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' || r == '.':
			b.WriteRune(r)
		case r == ' ':
			b.WriteByte('-')
		}
	}
	slug := strings.Trim(b.String(), ".- ")
	slug = strings.ReplaceAll(slug, "..", "")
	if slug == "" {
		slug = "server"
	}
	if len(slug) > 40 {
		slug = slug[:40]
	}
	return slug
}

// ExecuteAssistantProposal executes a user-confirmed AssistantProposal after strictly re-validating
// every parameter server-side. Never called automatically by the LLM.
func appTr(lang, es, en, pt, fr, de string) string {
	switch lang {
	case "en":
		return en
	case "pt":
		return pt
	case "fr":
		return fr
	case "de":
		return de
	default:
		return es
	}
}

func (a *App) ExecuteAssistantProposal(prop model.AssistantProposal) (model.AssistantExecutionResult, error) {
	params := prop.Params
	if params == nil {
		params = map[string]string{}
	}

	switch strings.ToLower(strings.TrimSpace(prop.Kind)) {
	case "create_server":
		st, ok := assistant.NormalizeServerType(params["type"])
		if !ok {
			return model.AssistantExecutionResult{}, fmt.Errorf("motor de servidor inválido: %s", params["type"])
		}
		mcVer := strings.TrimSpace(params["mcVersion"])
		if mcVer == "" {
			return model.AssistantExecutionResult{}, errors.New("versión de Minecraft vacía")
		}
		sys := a.GetSystemInfo()
		maxRAM := sys.RecommendedMaxMB
		if maxRAM < 1024 {
			maxRAM = 4096
		}
		ramMB, _ := strconv.Atoi(params["memoryMB"])
		if ramMB < 512 {
			ramMB = min(4096, maxRAM)
		}
		if ramMB > maxRAM {
			ramMB = maxRAM
		}
		port, _ := strconv.Atoi(params["port"])
		if port < 1024 || port > 65535 {
			port = 25565
		}
		onlineMode := params["onlineMode"] != "false"
		name := strings.TrimSpace(params["name"])
		if name == "" {
			name = fmt.Sprintf("%s %s", assistant.ServerTypeDisplay(st), mcVer)
		}

		// Ensure a collision-free folder strictly inside DefaultBaseDir.
		baseSlug := sanitizeAssistantFolderSlug(name)
		targetDir := filepath.Join(sys.DefaultBaseDir, baseSlug)
		for i := 2; i <= 50; i++ {
			if _, err := os.Stat(targetDir); os.IsNotExist(err) {
				break
			}
			targetDir = filepath.Join(sys.DefaultBaseDir, fmt.Sprintf("%s-%d", baseSlug, i))
		}

		// Ensure compatible Java exists (auto-install portable JRE if missing).
		javaPath := ""
		jc := a.CheckJavaForVersion(mcVer, "")
		if !jc.Compatible {
			targetMajor := 21
			switch {
			case jc.RecJava >= 25:
				targetMajor = 25
			case jc.RecJava >= 21:
				targetMajor = 21
			case jc.RecJava >= 17:
				targetMajor = 17
			default:
				targetMajor = 8
			}
			installed, jerr := a.InstallPortableJava(targetMajor)
			if jerr != nil {
				return model.AssistantExecutionResult{}, fmt.Errorf("no se pudo instalar Java %d: %w", targetMajor, jerr)
			}
			javaPath = installed.Path
		}

		buildID := ""
		if st != model.TypeVanilla {
			if builds, berr := a.GetBuilds(string(st), mcVer); berr == nil && len(builds) > 0 {
				buildID = builds[0].ID
				for _, b := range builds {
					if b.Recommended {
						buildID = b.ID
						break
					}
				}
			}
		}

		created, err := a.CreateServer(model.CreateServerRequest{
			Name:       name,
			Icon:       string(st),
			Dir:        targetDir,
			Type:       st,
			MCVersion:  mcVer,
			Build:      buildID,
			MemoryMB:   ramMB,
			JvmPreset:  "default",
			JavaPath:   javaPath,
			Port:       port,
			OnlineMode: onlineMode,
			AcceptEULA: true,
		})
		if err != nil {
			return model.AssistantExecutionResult{}, err
		}
		lang := a.settings.Get().Language
		return model.AssistantExecutionResult{
			OK: true,
			Message: fmt.Sprintf(
				appTr(
					lang,
					"Servidor %q (%s %s) creado y listo.",
					"Server %q (%s %s) created and ready.",
					"Servidor %q (%s %s) criado e pronto.",
					"Serveur %q (%s %s) créé et prêt.",
					"Server %q (%s %s) erstellt und bereit.",
				),
				created.Name, assistant.ServerTypeDisplay(created.Type), created.MCVersion,
			),
			CreatedServer:  &created,
			RefreshServers: true,
			SelectServerID: created.ID,
			NavigateTab:    "console",
		}, nil

	case "server_power":
		lang := a.settings.Get().Language
		serverID := strings.TrimSpace(params["serverId"])
		act := strings.ToLower(strings.TrimSpace(params["action"]))
		switch act {
		case "start":
			if err := a.StartServer(serverID); err != nil {
				return model.AssistantExecutionResult{}, err
			}
			return model.AssistantExecutionResult{
				OK:            true,
				Message:       appTr(lang, "Servidor iniciado.", "Server started.", "Servidor iniciado.", "Serveur démarré.", "Server gestartet."),
				RefreshActive: true,
				NavigateTab:   "console",
			}, nil
		case "stop":
			if err := a.StopServer(serverID, false); err != nil {
				return model.AssistantExecutionResult{}, err
			}
			return model.AssistantExecutionResult{
				OK:            true,
				Message:       appTr(lang, "Deteniendo servidor...", "Stopping server...", "Parando servidor...", "Arrêt du serveur...", "Server wird gestoppt..."),
				RefreshActive: true,
			}, nil
		case "restart":
			if err := a.RestartServer(serverID); err != nil {
				return model.AssistantExecutionResult{}, err
			}
			return model.AssistantExecutionResult{
				OK:            true,
				Message:       appTr(lang, "Servidor reiniciándose...", "Restarting server...", "Reiniciando servidor...", "Redémarrage du serveur...", "Server wird neu gestartet..."),
				RefreshActive: true,
				NavigateTab:   "console",
			}, nil
		default:
			return model.AssistantExecutionResult{}, errors.New("acción de energía inválida")
		}

	case "update_properties":
		serverID := strings.TrimSpace(params["serverId"])
		props, err := a.GetProperties(serverID)
		if err != nil {
			return model.AssistantExecutionResult{}, err
		}
		if props == nil {
			props = map[string]string{}
		}
		applied := 0
		for k, v := range params {
			if !strings.HasPrefix(k, "prop:") {
				continue
			}
			propKey := strings.ToLower(strings.TrimPrefix(k, "prop:"))
			if !assistant.IsAllowedPropertyKey(propKey) {
				continue
			}
			props[propKey] = strings.NewReplacer("\r", "", "\n", "", "\x00", "").Replace(v)
			applied++
		}
		if applied == 0 {
			return model.AssistantExecutionResult{}, errors.New("no hay propiedades válidas para cambiar")
		}
		restart := params["restartIfRunning"] != "false"
		if err := a.SavePropertiesAndRestart(serverID, props, restart); err != nil {
			return model.AssistantExecutionResult{}, err
		}
		lang := a.settings.Get().Language
		return model.AssistantExecutionResult{
			OK: true,
			Message: fmt.Sprintf(
				appTr(
					lang,
					"Se aplicaron %d cambio(s) en server.properties.",
					"Applied %d change(s) to server.properties.",
					"%d alteração(ões) aplicada(s) em server.properties.",
					"%d modification(s) appliquée(s) à server.properties.",
					"%d Änderung(en) an server.properties übernommen.",
				),
				applied,
			),
			RefreshActive: true,
			NavigateTab:   "config",
		}, nil

	case "update_server_config":
		serverID := strings.TrimSpace(params["serverId"])
		inst, ok := a.store.Get(serverID)
		if !ok {
			return model.AssistantExecutionResult{}, errors.New("servidor no encontrado")
		}
		sys := a.GetSystemInfo()
		maxRAM := sys.RecommendedMaxMB
		if maxRAM < 1024 {
			maxRAM = 4096
		}
		if name := strings.TrimSpace(strings.NewReplacer("\r", "", "\n", "", "\x00", "").Replace(params["name"])); name != "" {
			if len(name) > 40 {
				name = name[:40]
			}
			inst.Name = name
		}
		if rawRAM, exists := params["memoryMB"]; exists {
			if ram, err := strconv.Atoi(rawRAM); err == nil && ram >= 512 && ram <= maxRAM {
				inst.MemoryMB = ram
			}
		}
		if rawPort, exists := params["port"]; exists {
			if p, err := strconv.Atoi(rawPort); err == nil && p >= 1024 && p <= 65535 {
				inst.Port = p
			}
		}
		if preset := strings.ToLower(strings.TrimSpace(params["jvmPreset"])); preset == "default" || preset == "aikar" {
			inst.JvmPreset = preset
		}
		updated, err := a.UpdateServerConfig(inst)
		if err != nil {
			return model.AssistantExecutionResult{}, err
		}
		lang := a.settings.Get().Language
		return model.AssistantExecutionResult{
			OK: true,
			Message: fmt.Sprintf(
				appTr(
					lang,
					"Configuración de %q actualizada.",
					"Configuration for %q updated.",
					"Configuração de %q atualizada.",
					"Configuration de %q mise à jour.",
					"Konfiguration für %q aktualisiert.",
				),
				updated.Name,
			),
			RefreshServers: true,
			RefreshActive:  true,
		}, nil

	case "optimize_server":
		serverID := strings.TrimSpace(params["serverId"])
		inst, ok := a.store.Get(serverID)
		if !ok {
			return model.AssistantExecutionResult{}, errors.New("servidor no encontrado")
		}
		sys := a.GetSystemInfo()
		maxRAM := sys.RecommendedMaxMB
		if maxRAM < 1024 {
			maxRAM = 4096
		}
		cfgChanged := false
		if preset := strings.ToLower(strings.TrimSpace(params["jvmPreset"])); preset == "default" || preset == "aikar" {
			inst.JvmPreset = preset
			cfgChanged = true
		}
		if rawRAM, exists := params["memoryMB"]; exists {
			if ram, err := strconv.Atoi(rawRAM); err == nil && ram >= 512 && ram <= maxRAM {
				inst.MemoryMB = ram
				cfgChanged = true
			}
		}
		if cfgChanged {
			if _, err := a.UpdateServerConfig(inst); err != nil {
				return model.AssistantExecutionResult{}, err
			}
		}
		props := map[string]string{}
		if v := strings.TrimSpace(params["viewDistance"]); v != "" {
			if n, err := strconv.Atoi(v); err == nil && n >= 4 && n <= 16 {
				props["view-distance"] = strconv.Itoa(n)
			}
		}
		if v := strings.TrimSpace(params["simulationDistance"]); v != "" {
			if n, err := strconv.Atoi(v); err == nil && n >= 3 && n <= 12 {
				props["simulation-distance"] = strconv.Itoa(n)
			}
		}
		if v := strings.TrimSpace(params["entityBroadcastRange"]); v != "" {
			if n, err := strconv.Atoi(v); err == nil && n >= 50 && n <= 100 {
				props["entity-broadcast-range-percentage"] = strconv.Itoa(n)
			}
		}
		if len(props) > 0 {
			if err := a.SavePropertiesAndRestart(serverID, props, true); err != nil {
				return model.AssistantExecutionResult{}, err
			}
		}
		lang := a.settings.Get().Language
		return model.AssistantExecutionResult{
			OK: true,
			Message: fmt.Sprintf(
				appTr(
					lang,
					"Optimización aplicada a %q.",
					"Optimization applied to %q.",
					"Otimização aplicada a %q.",
					"Optimisation appliquée à %q.",
					"Optimierung auf %q angewendet.",
				),
				inst.Name,
			),
			RefreshServers: true,
			RefreshActive:  true,
			NavigateTab:    "config",
		}, nil

	case "export_package":
		lang := a.settings.Get().Language
		serverID := strings.TrimSpace(params["serverId"])
		inst, ok := a.store.Get(serverID)
		if !ok {
			return model.AssistantExecutionResult{}, errors.New("servidor no encontrado")
		}
		opts := model.ExportPackageOptions{
			IncludeWorlds:  params["includeWorld"] != "false",
			IncludeAddons:  params["includeAddons"] != "false",
			IncludeEngine:  params["includeEngine"] != "false",
			IncludeLogs:    false,
			IncludeBackups: false,
		}
		dest := strings.ToLower(strings.TrimSpace(params["destination"]))
		if dest == "drive" {
			res, err := a.ExportServerPackageToDrive(serverID, opts)
			if err != nil {
				return model.AssistantExecutionResult{}, err
			}
			return model.AssistantExecutionResult{
				OK: true,
				Message: fmt.Sprintf(
					appTr(
						lang,
						"Exportado a Google Drive: %s (%.1f MB).",
						"Exported to Google Drive: %s (%.1f MB).",
						"Exportado para o Google Drive: %s (%.1f MB).",
						"Exporté vers Google Drive : %s (%.1f Mo).",
						"Nach Google Drive exportiert: %s (%.1f MB).",
					),
					res.FileName,
					float64(res.SizeBytes)/(1024*1024),
				),
			}, nil
		}
		targetDir, err := assistant.ResolveSafeExportDir(dest, params["dir"])
		if err != nil {
			return model.AssistantExecutionResult{}, err
		}
		finalName := craftdeckpkg.SuggestFileName(inst.Name)
		if customName := strings.TrimSpace(filepath.Base(strings.NewReplacer("\r", "", "\n", "", "\x00", "").Replace(params["fileName"]))); customName != "" && customName != "." && customName != ".." {
			if !strings.HasSuffix(strings.ToLower(customName), ".craftdeck") {
				customName += ".craftdeck"
			}
			finalName = customName
		}
		destPath := filepath.Join(targetDir, finalName)
		res, err := a.exportServerPackageToPath(serverID, destPath, opts)
		if err != nil {
			return model.AssistantExecutionResult{}, err
		}
		return model.AssistantExecutionResult{
			OK: true,
			Message: fmt.Sprintf(
				appTr(
					lang,
					"Paquete guardado en %s (%.1f MB).",
					"Package saved to %s (%.1f MB).",
					"Pacote salvo em %s (%.1f MB).",
					"Paquet enregistré dans %s (%.1f Mo).",
					"Paket gespeichert unter %s (%.1f MB).",
				),
				res.LocalPath,
				float64(res.SizeBytes)/(1024*1024),
			),
		}, nil

	case "manage_player":
		serverID := strings.TrimSpace(params["serverId"])
		player := strings.TrimSpace(params["player"])
		reason := strings.TrimSpace(params["reason"])
		act := strings.ToLower(strings.TrimSpace(params["action"]))
		var err error
		switch act {
		case "op":
			err = a.AddOp(serverID, player, 4)
		case "deop":
			err = a.RemoveOp(serverID, player)
		case "whitelist_add":
			err = a.AddWhitelist(serverID, player)
		case "whitelist_remove":
			err = a.RemoveWhitelist(serverID, player)
		case "kick":
			err = a.KickPlayer(serverID, player, reason)
		case "ban":
			err = a.BanPlayer(serverID, player, reason)
		case "pardon":
			err = a.PardonPlayer(serverID, player)
		default:
			return model.AssistantExecutionResult{}, errors.New("acción de jugador inválida")
		}
		if err != nil {
			return model.AssistantExecutionResult{}, err
		}
		lang := a.settings.Get().Language
		return model.AssistantExecutionResult{
			OK: true,
			Message: fmt.Sprintf(
				appTr(
					lang,
					"Acción %s aplicada a %s.",
					"Action %s applied to %s.",
					"Ação %s aplicada a %s.",
					"Action %s appliquée à %s.",
					"Aktion %s auf %s angewendet.",
				),
				act, player,
			),
			RefreshActive: true,
			NavigateTab:   "players",
		}, nil

	case "tunnel_control":
		lang := a.settings.Get().Language
		serverID := strings.TrimSpace(params["serverId"])
		act := strings.ToLower(strings.TrimSpace(params["action"]))
		prov := strings.ToLower(strings.TrimSpace(params["provider"]))
		if prov != "playit" {
			prov = "pinggy"
		}
		if act == "stop" {
			a.StopTunnel()
			return model.AssistantExecutionResult{
				OK:          true,
				Message:     appTr(lang, "Túnel detenido.", "Tunnel stopped.", "Túnel parado.", "Tunnel arrêté.", "Tunnel gestoppt."),
				NavigateTab: "network",
			}, nil
		}
		if err := a.StartTunnel(prov, serverID); err != nil {
			return model.AssistantExecutionResult{}, err
		}
		return model.AssistantExecutionResult{
			OK: true,
			Message: fmt.Sprintf(
				appTr(lang, "Iniciando túnel %s...", "Starting %s tunnel...", "Iniciando túnel %s...", "Démarrage du tunnel %s...", "Tunnel %s wird gestartet..."),
				prov,
			),
			NavigateTab: "network",
		}, nil

	case "create_backup":
		lang := a.settings.Get().Language
		serverID := strings.TrimSpace(params["serverId"])
		info, err := a.CreateBackup(serverID)
		if err != nil {
			return model.AssistantExecutionResult{}, err
		}
		return model.AssistantExecutionResult{
			OK: true,
			Message: fmt.Sprintf(
				appTr(
					lang,
					"Backup creado: %s (%s).",
					"Backup created: %s (%s).",
					"Backup criado: %s (%s).",
					"Sauvegarde créée : %s (%s).",
					"Backup erstellt: %s (%s).",
				),
				info.Name, info.SizeDisplay,
			),
			RefreshActive: true,
			NavigateTab:   "worlds",
		}, nil

	case "send_command":
		lang := a.settings.Get().Language
		serverID := strings.TrimSpace(params["serverId"])
		if !a.runner.IsRunning(serverID) {
			return model.AssistantExecutionResult{}, errors.New("el servidor debe estar encendido para enviar comandos")
		}
		cmd, ok := assistant.SanitizeConsoleCommand(params["command"])
		if !ok {
			return model.AssistantExecutionResult{}, errors.New("comando inválido")
		}
		if err := a.SendCommand(serverID, cmd); err != nil {
			return model.AssistantExecutionResult{}, err
		}
		return model.AssistantExecutionResult{
			OK: true,
			Message: fmt.Sprintf(
				appTr(
					lang,
					"Comando /%s enviado.",
					"Command /%s sent.",
					"Comando /%s enviado.",
					"Commande /%s envoyée.",
					"Befehl /%s gesendet.",
				),
				cmd,
			),
			NavigateTab: "console",
		}, nil
	}

	return model.AssistantExecutionResult{}, fmt.Errorf("acción no soportada: %s", prop.Kind)
}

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
