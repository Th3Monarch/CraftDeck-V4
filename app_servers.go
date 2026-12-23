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
	"fmt"
	"os"
	"path/filepath"
	goruntime "runtime"
	"strconv"
	"strings"
	"time"

	wailsRuntime "github.com/wailsapp/wails/v2/pkg/runtime"

	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/backup"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/diagnostics"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/files"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/java"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/model"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/modrinth"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/network"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/paths"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/runner"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/safefs"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/serverfiles"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/store"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/updater"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/worlds"
)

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
	if existing.JvmPreset == "custom" && strings.TrimSpace(inst.CustomArgs) != "" {
		if _, err := model.ParseAndValidateCustomArgs(inst.CustomArgs); err != nil {
			return model.ServerInstance{}, fmt.Errorf("argumentos JVM inválidos: %w", err)
		}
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

func validateSafeDeleteDir(inst model.ServerInstance, all []model.ServerInstance, defaultBaseDir, appConfigDir string) (string, error) {
	raw := strings.TrimSpace(inst.Dir)
	if raw == "" {
		return "", errors.New("ruta del servidor vacía")
	}
	absDir, err := filepath.Abs(raw)
	if err != nil {
		return "", err
	}
	absDir = filepath.Clean(absDir)
	if filepath.Dir(absDir) == absDir {
		return "", errors.New("se bloqueó la eliminación de una ruta raíz del sistema")
	}
	if fi, lerr := os.Lstat(absDir); lerr == nil && fi.Mode()&os.ModeSymlink != 0 {
		return "", errors.New("se bloqueó la eliminación de un enlace simbólico como carpeta del servidor")
	}
	sameOrNested := func(aPath, bPath string) bool {
		if aPath == "" || bPath == "" {
			return false
		}
		aa, aerr := filepath.Abs(aPath)
		bb, berr := filepath.Abs(bPath)
		if aerr != nil || berr != nil {
			return false
		}
		aa, bb = filepath.Clean(aa), filepath.Clean(bb)
		if goruntime.GOOS == "windows" {
			return strings.EqualFold(aa, bb) || safefs.SamePathPrefix(aa, bb) || safefs.SamePathPrefix(bb, aa)
		}
		return aa == bb || safefs.SamePathPrefix(aa, bb) || safefs.SamePathPrefix(bb, aa)
	}
	if home, herr := os.UserHomeDir(); herr == nil && home != "" {
		absHome, _ := filepath.Abs(home)
		if (goruntime.GOOS == "windows" && strings.EqualFold(absDir, absHome)) || absDir == absHome {
			return "", errors.New("se bloqueó la eliminación del directorio personal del usuario")
		}
	}
	if defaultBaseDir != "" {
		absBase, _ := filepath.Abs(defaultBaseDir)
		if (goruntime.GOOS == "windows" && strings.EqualFold(absDir, absBase)) || absDir == absBase {
			return "", errors.New("se bloqueó la eliminación de la carpeta base de servidores")
		}
	}
	if sameOrNested(appConfigDir, absDir) {
		return "", errors.New("se bloqueó la eliminación de la carpeta de configuración de CraftDeck")
	}
	for _, other := range all {
		if other.ID == inst.ID || strings.TrimSpace(other.Dir) == "" {
			continue
		}
		if sameOrNested(other.Dir, absDir) {
			return "", fmt.Errorf("la carpeta está compartida o anidada con otro servidor (%s)", other.Name)
		}
	}
	return absDir, nil
}

// DeleteServer removes a server profile and optionally deletes its folder on disk reversibly.
func (a *App) DeleteServer(serverID string, deleteFiles bool) error {
	done, err := a.beginOp("delete:"+serverID, "el servidor ya se está eliminando")
	if err != nil {
		return err
	}
	defer done()

	if a.runner.IsRunning(serverID) {
		return errors.New("detén el servidor antes de eliminarlo")
	}
	inst, ok := a.store.Get(serverID)
	if !ok {
		return errors.New("servidor no encontrado")
	}
	javaPort, bedrockPort, geyser := a.resolveServerPorts(inst)

	var absDir, trashDir string
	if deleteFiles && strings.TrimSpace(inst.Dir) != "" {
		home, _ := os.UserHomeDir()
		defaultBaseDir := ""
		if home != "" {
			defaultBaseDir = filepath.Join(home, "MinecraftServers")
		}
		appCfgDir, _ := paths.AppConfigDir()
		validated, verr := validateSafeDeleteDir(inst, a.store.List(), defaultBaseDir, appCfgDir)
		if verr != nil {
			return verr
		}
		absDir = validated
		if _, serr := os.Lstat(absDir); serr == nil {
			trashDir = filepath.Join(filepath.Dir(absDir), fmt.Sprintf(".craftdeck-deleting-%s-%d", serverID, time.Now().UnixNano()))
			if rerr := os.Rename(absDir, trashDir); rerr != nil {
				return fmt.Errorf("no se pudo mover la carpeta del servidor para eliminarla (¿archivos en uso?): %w", rerr)
			}
		}
	}

	// Stop active Connect session or tunnel only after validating delete preconditions.
	if a.isConnectEnabled() && a.connect != nil {
		_ = a.connect.Stop(serverID)
	}

	if err := a.store.Delete(serverID); err != nil {
		if trashDir != "" {
			_ = os.Rename(trashDir, absDir)
		}
		return err
	}

	if trashDir != "" {
		if rerr := os.RemoveAll(trashDir); rerr != nil {
			// Roll back both folder and DB record so the server remains recoverable.
			_ = os.Rename(trashDir, absDir)
			_ = a.store.Restore(inst)
			return fmt.Errorf("no se pudo eliminar la carpeta del servidor (estado restaurado): %w", rerr)
		}
	}

	if inst.CustomIcon != "" && !strings.HasPrefix(inst.CustomIcon, "preset:") {
		a.media.Delete(inst.CustomIcon)
	}
	if inst.CustomBanner != "" && !strings.HasPrefix(inst.CustomBanner, "preset:") {
		a.media.Delete(inst.CustomBanner)
	}
	a.runner.Forget(serverID)
	javaInUse := false
	bedrockInUse := false
	for _, other := range a.store.List() {
		oj, ob, og := a.resolveServerPorts(other)
		if oj == javaPort {
			javaInUse = true
		}
		if geyser && og && ob == bedrockPort {
			bedrockInUse = true
		}
	}
	if !javaInUse || (geyser && !bedrockInUse) {
		rmJava := javaPort
		if javaInUse {
			rmJava = 0
		}
		rmBedrock := bedrockPort
		if !geyser || bedrockInUse {
			rmBedrock = 0
		}
		_ = network.RemoveFirewallPorts(rmJava, rmBedrock, geyser && !bedrockInUse)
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

// AcceptServerEULA explicitly records user acceptance of the Minecraft EULA for a server.
func (a *App) AcceptServerEULA(serverID string) error {
	inst, ok := a.store.Get(serverID)
	if !ok {
		return errors.New("servidor no encontrado")
	}
	return runner.WriteEULAAccepted(inst.Dir)
}

func (a *App) StartServer(serverID string) error {
	inst, ok := a.store.Get(serverID)
	if !ok {
		return errors.New("servidor no encontrado")
	}
	var extraArgs []string
	if a.isConnectEnabled() && a.connect != nil {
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
	if a.isConnectEnabled() && a.connect != nil {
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
	if a.engine != nil {
		return a.engine.ServerStatus(serverID)
	}
	alloc := 2048
	if inst, ok := a.store.Get(serverID); ok {
		alloc = inst.MemoryMB
	}
	return a.runner.GetStatus(serverID, alloc)
}

func (a *App) GetAllStatuses() map[string]model.ServerStatus {
	if a.engine != nil {
		return a.engine.AllServerStatuses()
	}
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
	if a.engine != nil {
		return a.engine.AnalyzeInstance(inst, lines)
	}
	return diagnostics.AnalyzeServer(lines, inst.MCVersion, inst.Dir, a.runner.IsRunning(inst.ID), func() model.JavaCheckResult {
		return java.CheckCompatibility(inst.MCVersion, inst.JavaPath)
	})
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


