package main

import (
	"context"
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
	wailsRuntime "github.com/wailsapp/wails/v2/pkg/runtime"

	"minecraft-server-manager/internal/backup"
	"minecraft-server-manager/internal/diagnostics"
	"minecraft-server-manager/internal/downloader"
	"minecraft-server-manager/internal/files"
	"minecraft-server-manager/internal/java"
	"minecraft-server-manager/internal/model"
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
	downloader *downloader.Service
	modrinth   *modrinth.Service
	network    *network.Manager
	runner     *runner.Manager
	scheduler  *scheduler.Service
	trayCtrl   *tray.Controller
	forceQuit  atomic.Bool

	dlMu     sync.Mutex
	dlCancel context.CancelFunc
	dlActive bool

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

	a := &App{
		store:      st,
		settings:   settingsStore,
		downloader: downloader.NewService(),
		modrinth:   modrinth.NewService(),
	}

	a.network = network.NewManager(func(ts model.TunnelStatus) {
		if a.ctx != nil {
			wailsRuntime.EventsEmit(a.ctx, "tunnel:status", ts)
		}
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
		},
		OnExit: func(serverID string, intentional bool, exitErr error) {
			a.scheduler.OnServerExited(serverID, intentional, exitErr)
		},
	})

	return a
}

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
	a.scheduler.Start()
	a.trayCtrl = tray.Start("CraftDeck — Minecraft Server Manager", tray.Callbacks{
		OnShow: func() {
			a.runner.SetWindowHidden(false)
			if a.ctx != nil {
				wailsRuntime.WindowShow(a.ctx)
				wailsRuntime.WindowUnminimise(a.ctx)
			}
		},
		OnQuit: func() {
			a.forceQuit.Store(true)
			if a.ctx != nil {
				wailsRuntime.Quit(a.ctx)
			}
		},
	})
}

func (a *App) beforeClose(ctx context.Context) bool {
	if a.forceQuit.Load() {
		return false
	}
	cfg := a.settings.Get()
	if cfg.MinimizeToTray && a.runner.HasRunningServers() {
		a.runner.SetWindowHidden(true)
		wailsRuntime.WindowHide(ctx)
		return true // Prevent app exit; keep servers alive in System Tray
	}
	return false
}

func (a *App) shutdown(_ context.Context) {
	a.CancelInstall()
	a.scheduler.Stop()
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
	return a.settings.Save(next)
}

// CheckAppUpdate checks GitHub Releases for a newer version of CraftDeck.
func (a *App) CheckAppUpdate() model.AppUpdateInfo {
	return updater.CheckAppUpdate(a.ctx)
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

// ListServers returns all saved server profiles.
func (a *App) ListServers() []model.ServerInstance {
	return a.store.List()
}

// ImportServer inspects an existing folder and adds it to the instance list.
func (a *App) ImportServer(name, dir string) (model.ServerInstance, error) {
	detected, err := store.DetectExistingServer(name, dir)
	if err != nil {
		return model.ServerInstance{}, err
	}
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
	existing.CustomArgs = inst.CustomArgs
	existing.JavaPath = inst.JavaPath
	existing.Automation = inst.Automation

	if err := a.store.Update(existing); err != nil {
		return model.ServerInstance{}, err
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
	a.runner.Forget(serverID)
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
	cloned.Name = strings.TrimSpace(newName)
	cloned.Dir = filepath.Clean(destDir)
	cloned.CreatedAt = time.Now().Format(time.RFC3339)
	return a.store.Add(cloned)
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
	if err := a.runner.Start(inst); err != nil {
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
	if err := a.runner.Restart(inst); err != nil {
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

// AnalyzeServerDiagnostics scans console output and crash-reports for actionable issues.
func (a *App) AnalyzeServerDiagnostics(serverID string) []model.DiagnosticIssue {
	inst, ok := a.store.Get(serverID)
	if !ok {
		return []model.DiagnosticIssue{}
	}
	lines := a.runner.GetConsoleLines(serverID)
	return diagnostics.Analyze(lines, inst.MCVersion, inst.Dir)
}

// ── Modrinth Mods & Plugins ───────────────────────────────

func (a *App) SearchAddons(serverID, query string) ([]model.AddonProject, error) {
	inst, ok := a.store.Get(serverID)
	if !ok {
		return nil, errors.New("servidor no encontrado")
	}
	return a.modrinth.Search(a.ctx, inst.Type, inst.MCVersion, query, 24)
}

func (a *App) ListInstalledAddons(serverID string) ([]model.InstalledAddon, error) {
	inst, ok := a.store.Get(serverID)
	if !ok {
		return nil, errors.New("servidor no encontrado")
	}
	return modrinth.ListInstalled(inst)
}

func (a *App) InstallAddon(serverID, projectID string) (model.AddonInstallResult, error) {
	done, err := a.beginOp("addon:"+serverID+":"+projectID, "este mod/plugin ya se está instalando")
	if err != nil {
		return model.AddonInstallResult{}, err
	}
	defer done()

	inst, ok := a.store.Get(serverID)
	if !ok {
		return model.AddonInstallResult{}, errors.New("servidor no encontrado")
	}
	return a.modrinth.Install(a.ctx, inst, projectID)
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

func (a *App) ToggleAddon(serverID, fileName string) (string, error) {
	inst, ok := a.store.Get(serverID)
	if !ok {
		return "", errors.New("servidor no encontrado")
	}
	return modrinth.ToggleAddon(inst, fileName)
}

func (a *App) DeleteAddon(serverID, fileName string) error {
	inst, ok := a.store.Get(serverID)
	if !ok {
		return errors.New("servidor no encontrado")
	}
	return modrinth.DeleteAddon(inst, fileName)
}

func (a *App) ImportLocalAddon(serverID string) (string, error) {
	inst, ok := a.store.Get(serverID)
	if !ok {
		return "", errors.New("servidor no encontrado")
	}
	picked, err := a.BrowseFile("Seleccionar Mod o Plugin (.jar)", "Archivos JAR (*.jar)", "*.jar")
	if err != nil || picked == "" {
		return "", err
	}
	return modrinth.ImportLocalAddon(inst, picked)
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

func (a *App) PickAndSetServerIcon(serverID string) (string, error) {
	inst, ok := a.store.Get(serverID)
	if !ok {
		return "", errors.New("servidor no encontrado")
	}
	picked, err := a.BrowseFile("Elegir imagen para server-icon.png (64x64)", "Imágenes (*.png;*.jpg;*.jpeg)", "*.png;*.jpg;*.jpeg")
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

func (a *App) GetNetworkInfo(serverID string) (model.NetworkInfo, error) {
	inst, ok := a.store.Get(serverID)
	if !ok {
		return model.NetworkInfo{}, errors.New("servidor no encontrado")
	}
	return a.network.GetNetworkInfo(inst.Port), nil
}

func (a *App) OpenUPnPPort(serverID string) (string, error) {
	inst, ok := a.store.Get(serverID)
	if !ok {
		return "", errors.New("servidor no encontrado")
	}
	return a.network.OpenUPnP(a.ctx, inst.Port)
}

func (a *App) CloseUPnPPort(serverID string) error {
	inst, ok := a.store.Get(serverID)
	if !ok {
		return errors.New("servidor no encontrado")
	}
	return a.network.CloseUPnP(a.ctx, inst.Port)
}

func (a *App) GetTunnelStatus() model.TunnelStatus {
	return a.network.Tunnel().Status()
}

func (a *App) DownloadPlayitAgent() error {
	return a.network.Tunnel().Download(a.ctx)
}

func (a *App) StartPlayitTunnel() error {
	return a.network.Tunnel().Start()
}

func (a *App) StopPlayitTunnel() {
	a.network.Tunnel().Stop()
}

func (a *App) TestDiscordWebhook(webhookURL, serverName string) error {
	return scheduler.SendDiscordEmbed(
		a.ctx,
		webhookURL,
		fmt.Sprintf("✅ Conexión exitosa · %s", serverName),
		"CraftDeck enviará alertas automáticas de este servidor aquí.",
		scheduler.ColorGreen,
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
	inst, ok := a.store.Get(serverID)
	if !ok {
		return errors.New("servidor no encontrado")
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
	if a.runner.IsRunning(serverID) {
		_ = a.runner.SendCommand(serverID, "whitelist remove "+strings.TrimSpace(name))
		time.Sleep(250 * time.Millisecond)
		_ = serverfiles.RemoveWhitelist(inst.Dir, name)
		return nil
	}
	return serverfiles.RemoveWhitelist(inst.Dir, name)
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
	if a.runner.IsRunning(serverID) {
		_ = a.runner.SendCommand(serverID, "deop "+strings.TrimSpace(name))
		time.Sleep(250 * time.Millisecond)
		_ = serverfiles.RemoveOp(inst.Dir, name)
		return nil
	}
	return serverfiles.RemoveOp(inst.Dir, name)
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
	if a.runner.IsRunning(serverID) {
		cmd := "ban " + clean
		if strings.TrimSpace(reason) != "" {
			cmd += " " + strings.TrimSpace(reason)
		}
		_ = a.runner.SendCommand(serverID, cmd)
		time.Sleep(250 * time.Millisecond)
		_ = serverfiles.BanPlayer(a.ctx, inst.Dir, clean, reason)
		return nil
	}
	return serverfiles.BanPlayer(a.ctx, inst.Dir, clean, reason)
}

func (a *App) PardonPlayer(serverID, name string) error {
	inst, ok := a.store.Get(serverID)
	if !ok {
		return errors.New("servidor no encontrado")
	}
	if a.runner.IsRunning(serverID) {
		_ = a.runner.SendCommand(serverID, "pardon "+strings.TrimSpace(name))
		time.Sleep(250 * time.Millisecond)
		_ = serverfiles.PardonPlayer(inst.Dir, name)
		return nil
	}
	return serverfiles.PardonPlayer(inst.Dir, name)
}

func (a *App) KickPlayer(serverID, name, reason string) error {
	clean, err := serverfiles.ValidatePlayerName(name)
	if err != nil {
		return err
	}
	cmd := "kick " + clean
	if strings.TrimSpace(reason) != "" {
		cmd += " " + strings.TrimSpace(reason)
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
