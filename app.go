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

	"github.com/shirou/gopsutil/v4/mem"
	"github.com/wailsapp/wails/v2/pkg/options"
	wailsRuntime "github.com/wailsapp/wails/v2/pkg/runtime"

	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/account"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/assistant"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/buildinfo"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/connect"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/core"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/craftdeckpkg"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/curseforge"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/discord"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/downloader"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/gdrive"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/java"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/media"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/model"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/modpacks"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/modrinth"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/network"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/runner"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/scheduler"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/serverfiles"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/store"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/tray"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/updater"
)

// App is the Wails-bound backend facade exposed to the TypeScript frontend.
type App struct {
	ctx        context.Context
	engine     *core.Engine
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
	a := &App{
		pendingPkgPath: craftdeckpkg.FindPackageArg(os.Args[1:]),
	}

	runnerCB := runner.EventCallbacks{
		OnConsole: func(ev model.ConsoleEvent) {
			if a.ctx != nil {
				wailsRuntime.EventsEmit(a.ctx, "server:console", ev)
			}
		},
		OnStatus: func(st model.ServerStatus) {
			if a.ctx != nil {
				wailsRuntime.EventsEmit(a.ctx, "server:status", st)
			}
			if a.network != nil {
				a.network.RefreshServerListening()
			}
			if a.discord != nil {
				a.discord.SyncActivity()
			}
		},
		OnExit: func(serverID string, intentional bool, exitErr error) {
			if a.connect != nil {
				a.connect.OnServerExited(serverID)
			}
			if a.scheduler != nil {
				a.scheduler.OnServerExited(serverID, intentional, exitErr)
			}
		},
	}

	eng, err := core.New(context.Background(), core.Config{
		OwnerApp:        "desktop",
		ReadOnly:        false,
		RunnerCallbacks: runnerCB,
	})
	if err == nil {
		a.engine = eng
		a.store = eng.Store()
		a.settings = eng.Settings()
		a.runner = eng.Runner()
	} else {
		storePath, serr := store.DefaultStorePath()
		if serr != nil {
			storePath = "instances.json"
		}
		st, lerr := store.New(storePath)
		if lerr != nil {
			st, _ = store.New(storePath + ".recovered")
		}
		settingsPath, serr := store.DefaultSettingsPath()
		if serr != nil {
			settingsPath = "settings.json"
		}
		a.store = st
		a.settings = store.NewSettingsStore(settingsPath)
		a.runner = runner.NewManager(runnerCB)
	}

	defaultProfileID := a.settings.EnsureProfilesReady()
	_ = a.store.AssignOrphanServers(defaultProfileID)

	mediaDir, err := media.DefaultMediaDir()
	if err != nil {
		mediaDir = "media"
	}
	a.media = media.NewStore(mediaDir)

	cfSvc := curseforge.NewService(func() string { return a.settings.Get().CurseForgeAPIKey })
	mrSvc := modrinth.NewService()
	dlSvc := downloader.NewService()
	a.downloader = dlSvc
	a.modrinth = mrSvc
	a.curseforge = cfSvc
	a.modpacks = modpacks.NewService(mrSvc, cfSvc, dlSvc)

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
			for _, j := range a.DetectJavaInstallations() {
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

func (a *App) shutdown(ctx context.Context) {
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
	if a.engine != nil {
		_ = a.engine.Close(ctx)
	} else {
		a.runner.StopAll()
	}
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
	if a.engine != nil {
		info := a.engine.SystemInfo()
		info.TraySupported = a.trayCtrl != nil && a.trayCtrl.IsSupported()
		info.ConnectLabEnabled = a.isConnectEnabled()
		return info
	}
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
		AppVersion:        buildinfo.Version,
		TotalRAMMB:        totalMB,
		RecommendedMaxMB:  recMax,
		DefaultBaseDir:    baseDir,
		Platform:          goruntime.GOOS,
		TraySupported:     a.trayCtrl != nil && a.trayCtrl.IsSupported(),
		ConnectLabEnabled: a.isConnectEnabled(),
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
	if a.engine != nil {
		return a.engine.DetectJava()
	}
	return java.DetectAll()
}

// CheckJavaForVersion checks whether the selected or best local Java meets a Minecraft version's requirement.
func (a *App) CheckJavaForVersion(mcVersion, preferredPath string) model.JavaCheckResult {
	if a.engine != nil {
		return a.engine.CheckJavaCompatibility(mcVersion, preferredPath)
	}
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

