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
	"strings"
	"time"

	"github.com/shirou/gopsutil/v4/disk"
	wailsRuntime "github.com/wailsapp/wails/v2/pkg/runtime"

	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/craftdeckpkg"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/gdrive"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/model"
)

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
	cleanDest := filepath.Clean(strings.TrimSpace(destDir))
	_, destStatErr := os.Stat(cleanDest)
	destExisted := destStatErr == nil

	inst, _, err := craftdeckpkg.ImportPackageTransactional(ctx, pkgPath, cleanDest, name, operation, a.emitPackageProgress, func(stagingDir string, stagedInst *model.ServerInstance, manifest model.CraftDeckManifest) error {
		// If the package was exported without the server engine, reinstall the exact version
		// inside staging while preserving imported server.properties and NEVER auto-accepting EULA.
		if !manifest.Options.IncludeEngine && isDownloadableEngine(manifest.ServerType) && strings.TrimSpace(manifest.MCVersion) != "" {
			propsPath := filepath.Join(stagingDir, "server.properties")
			eulaPath := filepath.Join(stagingDir, "eula.txt")
			origProps, propsErr := os.ReadFile(propsPath)
			origEula, eulaErr := os.ReadFile(eulaPath)

			a.emitPackageProgress(model.PackageProgress{
				Operation: operation,
				Phase:     "installing-engine",
				Message:   fmt.Sprintf("Instalando motor %s %s...", manifest.ServerType, manifest.MCVersion),
				Percent:   -1,
			})

			dlInst, dlErr := a.downloader.InstallServer(ctx, model.CreateServerRequest{
				Name:       stagedInst.Name,
				Icon:       stagedInst.Icon,
				Dir:        stagingDir,
				Type:       manifest.ServerType,
				MCVersion:  manifest.MCVersion,
				Build:      manifest.Build,
				Port:       stagedInst.Port,
				MemoryMB:   stagedInst.MemoryMB,
				JvmPreset:  stagedInst.JvmPreset,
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

			// Restore original server.properties & eula.txt verbatim; delete generated eula.txt if package had none.
			if propsErr == nil {
				_ = os.WriteFile(propsPath, origProps, 0o644)
			}
			if eulaErr == nil {
				_ = os.WriteFile(eulaPath, origEula, 0o644)
			} else {
				_ = os.Remove(eulaPath)
			}

			if dlErr != nil {
				return fmt.Errorf("falló la reinstalación del motor %s %s: %w", manifest.ServerType, manifest.MCVersion, dlErr)
			}
			stagedInst.LaunchMode = dlInst.LaunchMode
			stagedInst.JarFile = dlInst.JarFile
			stagedInst.ArgsFile = dlInst.ArgsFile
			stagedInst.Build = dlInst.Build
		}
		return nil
	})
	if err != nil {
		return model.ServerInstance{}, err
	}

	inst.ProfileID = a.settings.ActiveProfileID()
	saved, err := a.store.Add(inst)
	if err != nil {
		// Roll back extracted destination so no unregistered orphan remains on disk.
		_ = os.RemoveAll(cleanDest)
		if destExisted {
			_ = os.MkdirAll(cleanDest, 0o755)
		}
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

