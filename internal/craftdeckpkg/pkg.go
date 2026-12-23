// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Manuel Guia (Th3Monarch) <craftdeckv4@gmail.com>

package craftdeckpkg

import (
	"archive/zip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/shirou/gopsutil/v4/disk"

	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/model"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/safefs"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/serverfiles"
)

const (
	PackageFormat        = "craftdeck-server-package"
	PackageVersion       = 1
	ManifestFileName     = "craftdeck-manifest.json"
	maxManifestBytes     = 256 * 1024
	maxEntries           = 250000
	maxSingleFileBytes   = 8 * 1024 * 1024 * 1024  // 8 GB
	maxTotalExtractBytes = 64 * 1024 * 1024 * 1024 // 64 GB
)

// shouldStoreWithoutCompression reports whether ext is typically already compressed or binary media,
// allowing zip.Store to pack multi-GB Minecraft worlds and mods much faster with minimal CPU.
func shouldStoreWithoutCompression(ext string) bool {
	switch strings.ToLower(ext) {
	case ".jar", ".zip", ".gz", ".tgz", ".mca", ".mcr", ".mcc", ".nbt",
		".schem", ".litematic", ".png", ".jpg", ".jpeg", ".webp",
		".ogg", ".mp3", ".mp4", ".7z", ".rar", ".xz", ".bz2", ".zst", ".craftdeck":
		return true
	default:
		return false
	}
}

// ProgressFn receives throttled export/import progress updates.
type ProgressFn func(model.PackageProgress)

var (
	addonDirs = map[string]bool{
		"mods":           true,
		"plugins":        true,
		"config":         true,
		"defaultconfigs": true,
		"kubejs":         true,
		"datapacks":      true,
		"shaderpacks":    true,
		"resourcepacks":  true,
		"scripts":        true,
	}
	engineDirs = map[string]bool{
		"libraries": true,
		"versions":  true,
		"bundler":   true,
		"cache":     true,
		".fabric":   true,
	}
	engineRootFiles = map[string]bool{
		"run.txt":           true,
		"user_jvm_args.txt": true,
	}
	logDirs = map[string]bool{
		"logs":          true,
		"crash-reports": true,
	}
	alwaysSkipDirs = map[string]bool{
		"jre":     true,
		"runtime": true,
	}
	blockedOSExts = map[string]bool{
		".exe": true,
		".dll": true,
		".msi": true,
		".com": true,
		".scr": true,
		".vbs": true,
		".ps1": true,
		".bat": true,
		".cmd": true,
		".sh":  true,
	}
	coreRootFiles = map[string]bool{
		"server.properties": true,
		"eula.txt":          true,
		"whitelist.json":    true,
		"ops.json":          true,
		"banned-players.json": true,
		"banned-ips.json":   true,
		"usercache.json":    true,
		"bukkit.yml":        true,
		"spigot.yml":        true,
		"paper.yml":         true,
		"paper-global.yml":  true,
		"purpur.yml":        true,
		"commands.yml":      true,
		"permissions.yml":   true,
		"help.yml":          true,
		"server-icon.png":   true,
	}
)

type fileItem struct {
	absPath string
	relPath string
	info    os.FileInfo
}

// SuggestFileName creates a safe default filename ending in .craftdeck for a server instance.
func SuggestFileName(serverName string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(serverName)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		} else if r == ' ' || r == '-' || r == '_' {
			if b.Len() > 0 && b.String()[b.Len()-1] != '-' {
				b.WriteByte('-')
			}
		}
		if b.Len() >= 48 {
			break
		}
	}
	slug := strings.Trim(b.String(), "-")
	if slug == "" {
		slug = "miserver"
	}
	return slug + ".craftdeck"
}

// FindPackageArg inspects CLI arguments and returns the absolute path of the first existing .craftdeck file.
func FindPackageArg(args []string) string {
	for _, raw := range args {
		cand := strings.Trim(strings.TrimSpace(raw), `"`)
		if cand == "" || strings.HasPrefix(cand, "-") {
			continue
		}
		if !strings.HasSuffix(strings.ToLower(cand), ".craftdeck") {
			continue
		}
		abs, err := filepath.Abs(cand)
		if err != nil {
			continue
		}
		info, err := os.Stat(abs)
		if err != nil || info.IsDir() {
			continue
		}
		return abs
	}
	return ""
}

func isBlockedOSExt(name string) bool {
	return blockedOSExts[strings.ToLower(filepath.Ext(name))]
}

func isTempOrLockFile(name string) bool {
	low := strings.ToLower(name)
	return low == "session.lock" || strings.HasSuffix(low, ".tmp") || strings.HasSuffix(low, ".lock")
}

func isContainedPath(root, target string) bool {
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return false
	}
	absTarget, err := filepath.Abs(target)
	if err != nil {
		return false
	}
	realRoot, err := filepath.EvalSymlinks(absRoot)
	if err != nil {
		realRoot = absRoot
	}
	realTarget, err := filepath.EvalSymlinks(absTarget)
	if err != nil {
		cur := absTarget
		for {
			parent := filepath.Dir(cur)
			if parent == cur {
				return false
			}
			if r, rerr := filepath.EvalSymlinks(parent); rerr == nil {
				rel, relErr := filepath.Rel(parent, absTarget)
				if relErr != nil {
					return false
				}
				realTarget = filepath.Join(r, rel)
				break
			}
			cur = parent
		}
	}
	sep := string(os.PathSeparator)
	if runtime.GOOS == "windows" {
		rl := strings.ToLower(realRoot)
		tl := strings.ToLower(realTarget)
		return tl == rl || strings.HasPrefix(tl, rl+sep)
	}
	return realTarget == realRoot || strings.HasPrefix(realTarget, realRoot+sep)
}

func detectWorldDirs(serverDir string) map[string]bool {
	found := make(map[string]bool)
	props, _ := serverfiles.LoadProperties(serverDir)
	levelName := strings.TrimSpace(props["level-name"])
	if levelName == "" || levelName == "." || levelName == ".." || strings.ContainsAny(levelName, `/\:`+"\x00") {
		levelName = "world"
	}
	for _, cand := range []string{levelName, levelName + "_nether", levelName + "_the_end"} {
		p := filepath.Join(serverDir, cand)
		if info, err := os.Lstat(p); err == nil && info.Mode()&os.ModeSymlink == 0 && info.IsDir() {
			found[strings.ToLower(cand)] = true
		}
	}
	// Fallback: any top-level directory containing level.dat
	entries, err := os.ReadDir(serverDir)
	if err == nil {
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			name := e.Name()
			low := strings.ToLower(name)
			if addonDirs[low] || engineDirs[low] || logDirs[low] || alwaysSkipDirs[low] || low == "backups" || strings.HasPrefix(low, ".restore_") {
				continue
			}
			if _, serr := os.Stat(filepath.Join(serverDir, name, "level.dat")); serr == nil {
				found[low] = true
			}
		}
	}
	return found
}

func shouldIncludeTopDir(name string, worldDirs map[string]bool, opts model.ExportPackageOptions) bool {
	low := strings.ToLower(name)
	if alwaysSkipDirs[low] || strings.HasPrefix(low, ".restore_") {
		return false
	}
	if worldDirs[low] {
		return opts.IncludeWorlds
	}
	if addonDirs[low] {
		return opts.IncludeAddons
	}
	if engineDirs[low] {
		return opts.IncludeEngine
	}
	if logDirs[low] {
		return opts.IncludeLogs
	}
	if low == "backups" {
		return opts.IncludeBackups
	}
	// Custom unknown directories (e.g., modpack data/resource folders) follow addons toggle.
	return opts.IncludeAddons
}

func shouldIncludeRootFile(name string, inst model.ServerInstance, opts model.ExportPackageOptions) bool {
	if isBlockedOSExt(name) || isTempOrLockFile(name) {
		return false
	}
	low := strings.ToLower(name)
	if low == strings.ToLower(ManifestFileName) {
		return false
	}
	if strings.HasSuffix(low, ".jar") || engineRootFiles[low] {
		return opts.IncludeEngine
	}
	if inst.JarFile != "" && strings.EqualFold(name, filepath.Base(inst.JarFile)) {
		return opts.IncludeEngine
	}
	if coreRootFiles[low] {
		return true
	}
	// Include other small config files (e.g. .yml, .toml, .json, .properties, .txt, .png)
	ext := strings.ToLower(filepath.Ext(name))
	switch ext {
	case ".yml", ".yaml", ".toml", ".json", ".properties", ".cfg", ".conf", ".ini", ".txt", ".png", ".ico":
		return true
	default:
		return opts.IncludeAddons
	}
}

func buildManifest(inst model.ServerInstance, appVersion string, opts model.ExportPackageOptions, fileCount int, totalBytes int64) model.CraftDeckManifest {
	var tags []string
	if len(inst.Tags) > 0 {
		tags = append([]string(nil), inst.Tags...)
	}
	var macros []model.QuickCommand
	if len(inst.QuickCommands) > 0 {
		macros = append([]model.QuickCommand(nil), inst.QuickCommands...)
	}
	return model.CraftDeckManifest{
		Format:            PackageFormat,
		Version:           PackageVersion,
		AppVersion:        appVersion,
		CreatedAt:         time.Now().UTC().Format(time.RFC3339),
		Name:              strings.TrimSpace(inst.Name),
		Icon:              inst.Icon,
		AccentColor:       inst.AccentColor,
		Tags:              tags,
		ServerType:        inst.Type,
		MCVersion:         inst.MCVersion,
		Build:             inst.Build,
		LaunchMode:        inst.LaunchMode,
		JarFile:           inst.JarFile,
		ArgsFile:          inst.ArgsFile,
		Port:              inst.Port,
		MemoryMB:          inst.MemoryMB,
		JvmPreset:         inst.JvmPreset,
		CustomArgs:        inst.CustomArgs,
		QuickCommands:     macros,
		Options:           opts,
		FileCount:         fileCount,
		UncompressedBytes: totalBytes,
	}
}

// ExportPackage packs a managed server instance into a portable .craftdeck ZIP archive with a manifest.
func ExportPackage(
	ctx context.Context,
	inst model.ServerInstance,
	appVersion string,
	destPath string,
	opts model.ExportPackageOptions,
	operation string,
	onProgress ProgressFn,
) (model.CraftDeckManifest, int64, error) {
	if strings.TrimSpace(inst.Dir) == "" {
		return model.CraftDeckManifest{}, 0, errors.New("carpeta del servidor no válida")
	}
	if _, err := os.Stat(inst.Dir); err != nil {
		return model.CraftDeckManifest{}, 0, fmt.Errorf("no se pudo acceder a la carpeta del servidor: %w", err)
	}
	if operation == "" {
		operation = "export-local"
	}
	if onProgress != nil {
		onProgress(model.PackageProgress{
			Operation: operation,
			Phase:     "scanning",
			Message:   "Analizando archivos del servidor...",
			Percent:   -1,
		})
	}

	worldDirs := detectWorldDirs(inst.Dir)
	rootEntries, err := os.ReadDir(inst.Dir)
	if err != nil {
		return model.CraftDeckManifest{}, 0, err
	}

	var items []fileItem
	var totalBytes int64

	for _, entry := range rootEntries {
		if ctx.Err() != nil {
			return model.CraftDeckManifest{}, 0, ctx.Err()
		}
		name := entry.Name()
		fullPath := filepath.Join(inst.Dir, name)
		linfo, lerr := os.Lstat(fullPath)
		if lerr != nil || linfo.Mode()&os.ModeSymlink != 0 {
			continue
		}

		if linfo.IsDir() {
			if !shouldIncludeTopDir(name, worldDirs, opts) {
				continue
			}
			walkErr := filepath.Walk(fullPath, func(p string, info os.FileInfo, werr error) error {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				if werr != nil {
					return nil
				}
				li, liErr := os.Lstat(p)
				if liErr != nil {
					return nil
				}
				if li.Mode()&os.ModeSymlink != 0 {
					if li.IsDir() {
						return filepath.SkipDir
					}
					return nil
				}
				if li.IsDir() || !li.Mode().IsRegular() {
					return nil
				}
				if !isContainedPath(inst.Dir, p) {
					return nil
				}
				if isTempOrLockFile(li.Name()) || isBlockedOSExt(li.Name()) {
					return nil
				}
				rel, relErr := filepath.Rel(inst.Dir, p)
				if relErr != nil {
					return nil
				}
				relSlash := filepath.ToSlash(rel)
				if strings.EqualFold(relSlash, ManifestFileName) {
					return nil
				}
				if len(items) >= maxEntries {
					return fmt.Errorf("el servidor supera el límite de %d archivos", maxEntries)
				}
				items = append(items, fileItem{absPath: p, relPath: relSlash, info: li})
				totalBytes += li.Size()
				return nil
			})
			if walkErr != nil {
				return model.CraftDeckManifest{}, 0, walkErr
			}
			continue
		}

		if !linfo.Mode().IsRegular() {
			continue
		}
		if !shouldIncludeRootFile(name, inst, opts) {
			continue
		}
		if len(items) >= maxEntries {
			return model.CraftDeckManifest{}, 0, fmt.Errorf("el servidor supera el límite de %d archivos", maxEntries)
		}
		items = append(items, fileItem{absPath: fullPath, relPath: filepath.ToSlash(name), info: linfo})
		totalBytes += linfo.Size()
	}

	if err := os.MkdirAll(filepath.Dir(destPath), 0o755); err != nil {
		return model.CraftDeckManifest{}, 0, err
	}
	if usage, uerr := disk.Usage(filepath.Dir(destPath)); uerr == nil && usage != nil && usage.Free > 0 && totalBytes > 0 {
		needed := uint64(totalBytes) + 64*1024*1024
		if needed > usage.Free {
			return model.CraftDeckManifest{}, 0, fmt.Errorf(
				"espacio insuficiente en el disco para exportar (necesitas aprox. %.2f GB libres y hay %.2f GB disponibles)",
				float64(needed)/(1024*1024*1024),
				float64(usage.Free)/(1024*1024*1024),
			)
		}
	}
	outFile, err := os.CreateTemp(filepath.Dir(destPath), ".craftdeck-export-*.tmp")
	if err != nil {
		return model.CraftDeckManifest{}, 0, err
	}
	tmpPath := outFile.Name()

	cleanupTmp := func() {
		_ = outFile.Close()
		_ = os.Remove(tmpPath)
	}

	zw := zip.NewWriter(outFile)
	manifest := buildManifest(inst, appVersion, opts, len(items), totalBytes)
	manifestRaw, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		cleanupTmp()
		return model.CraftDeckManifest{}, 0, err
	}
	mw, err := zw.Create(ManifestFileName)
	if err != nil {
		cleanupTmp()
		return model.CraftDeckManifest{}, 0, err
	}
	if _, err := mw.Write(manifestRaw); err != nil {
		cleanupTmp()
		return model.CraftDeckManifest{}, 0, err
	}

	var processedBytes int64
	lastEmit := time.Now()
	startTime := time.Now()
	buf := make([]byte, 1024*1024)

	for i, it := range items {
		if ctx.Err() != nil {
			_ = zw.Close()
			cleanupTmp()
			return model.CraftDeckManifest{}, 0, ctx.Err()
		}

		src, oerr := os.Open(it.absPath)
		if oerr != nil {
			// Skip unreadable locked files BEFORE calling CreateHeader so we never emit 0-byte corrupt entries.
			continue
		}

		hdr, herr := zip.FileInfoHeader(it.info)
		if herr != nil {
			_ = src.Close()
			continue
		}
		hdr.Name = it.relPath
		// Store already-compressed archives, jars, worlds, and media to pack multi-GB servers rapidly.
		if shouldStoreWithoutCompression(filepath.Ext(it.relPath)) {
			hdr.Method = zip.Store
		} else {
			hdr.Method = zip.Deflate
		}

		ew, ewErr := zw.CreateHeader(hdr)
		if ewErr != nil {
			_ = src.Close()
			_ = zw.Close()
			cleanupTmp()
			return model.CraftDeckManifest{}, 0, ewErr
		}
		n, copyErr := io.CopyBuffer(ew, src, buf)
		_ = src.Close()
		if copyErr != nil {
			_ = zw.Close()
			cleanupTmp()
			return model.CraftDeckManifest{}, 0, copyErr
		}
		processedBytes += n

		if onProgress != nil && (time.Since(lastEmit) >= 120*time.Millisecond || i == len(items)-1) {
			lastEmit = time.Now()
			pct := 1.0
			if totalBytes > 0 {
				pct = float64(processedBytes) / float64(totalBytes)
				if pct > 1 {
					pct = 1
				}
			}
			elapsed := time.Since(startTime).Seconds()
			spd := 0.0
			if elapsed > 0.05 {
				spd = float64(processedBytes) / elapsed
			}
			onProgress(model.PackageProgress{
				Operation:      operation,
				Phase:          "packing",
				Message:        fmt.Sprintf("Empaquetando %d/%d archivos...", i+1, len(items)),
				Percent:        pct,
				ProcessedBytes: processedBytes,
				TotalBytes:     totalBytes,
				ProcessedFiles: i + 1,
				TotalFiles:     len(items),
				SpeedBps:       spd,
			})
		}
	}

	if err := zw.Close(); err != nil {
		cleanupTmp()
		return model.CraftDeckManifest{}, 0, err
	}
	if err := outFile.Sync(); err != nil {
		cleanupTmp()
		return model.CraftDeckManifest{}, 0, err
	}
	if err := outFile.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return model.CraftDeckManifest{}, 0, err
	}

	// Verify archive directory integrity before atomically replacing any existing destination file.
	if vr, verr := zip.OpenReader(tmpPath); verr != nil {
		_ = os.Remove(tmpPath)
		return model.CraftDeckManifest{}, 0, fmt.Errorf("el paquete generado no pasó la verificación ZIP: %w", verr)
	} else {
		_ = vr.Close()
	}

	if err := safefs.ReplaceFile(tmpPath, destPath); err != nil {
		_ = os.Remove(tmpPath)
		return model.CraftDeckManifest{}, 0, err
	}

	fi, err := os.Stat(destPath)
	if err != nil {
		return manifest, 0, nil
	}
	return manifest, fi.Size(), nil
}

func readManifestFromZip(zr *zip.ReadCloser) (model.CraftDeckManifest, error) {
	for _, f := range zr.File {
		if strings.EqualFold(filepath.ToSlash(f.Name), ManifestFileName) {
			rc, err := f.Open()
			if err != nil {
				return model.CraftDeckManifest{}, err
			}
			defer rc.Close()
			var m model.CraftDeckManifest
			if err := json.NewDecoder(io.LimitReader(rc, maxManifestBytes)).Decode(&m); err != nil {
				return model.CraftDeckManifest{}, fmt.Errorf("manifest de .craftdeck inválido: %w", err)
			}
			if m.Format != PackageFormat || m.Version < 1 || m.Version > PackageVersion {
				return model.CraftDeckManifest{}, errors.New("este archivo no es un paquete compatible de CraftDeck (.craftdeck)")
			}
			if verr := model.ValidateManifestLaunchConfig(m); verr != nil {
				return model.CraftDeckManifest{}, fmt.Errorf("configuración de lanzamiento inválida en .craftdeck: %w", verr)
			}
			return m, nil
		}
	}
	return model.CraftDeckManifest{}, errors.New("el archivo no contiene craftdeck-manifest.json")
}

// InspectPackage validates a .craftdeck archive and returns its manifest metadata and size.
func InspectPackage(pkgPath string) (model.PackageInspectResult, error) {
	fi, err := os.Stat(pkgPath)
	if err != nil {
		return model.PackageInspectResult{}, fmt.Errorf("no se pudo leer el archivo .craftdeck: %w", err)
	}
	zr, err := zip.OpenReader(pkgPath)
	if err != nil {
		return model.PackageInspectResult{}, fmt.Errorf("el archivo .craftdeck está dañado o no es un ZIP válido: %w", err)
	}
	defer zr.Close()

	manifest, err := readManifestFromZip(zr)
	if err != nil {
		return model.PackageInspectResult{}, err
	}
	if _, err := validateArchiveEntries(zr); err != nil {
		return model.PackageInspectResult{}, err
	}
	return model.PackageInspectResult{
		Path:           pkgPath,
		FileName:       filepath.Base(pkgPath),
		SizeBytes:      fi.Size(),
		Manifest:       manifest,
		LaunchWarnings: model.UntrustedLaunchWarnings(manifest),
	}, nil
}

func validateArchiveEntries(zr *zip.ReadCloser) (int64, error) {
	if len(zr.File) > maxEntries+10 {
		return 0, fmt.Errorf("el paquete supera el límite de %d archivos", maxEntries)
	}
	seenLower := make(map[string]string, len(zr.File))
	var totalUncompressed int64
	for _, f := range zr.File {
		if strings.EqualFold(filepath.ToSlash(f.Name), ManifestFileName) {
			continue
		}
		if f.Mode()&os.ModeSymlink != 0 {
			continue
		}
		relClean, verr := validateZipEntryPath(f.Name)
		if verr != nil {
			return 0, verr
		}
		if f.FileInfo().IsDir() {
			continue
		}
		low := strings.ToLower(filepath.ToSlash(relClean))
		if prev, dup := seenLower[low]; dup {
			return 0, fmt.Errorf("el paquete contiene entradas duplicadas o en colisión: %q y %q", prev, f.Name)
		}
		seenLower[low] = f.Name
		if f.UncompressedSize64 > maxSingleFileBytes {
			return 0, fmt.Errorf("archivo demasiado grande en el paquete: %s", f.Name)
		}
		totalUncompressed += int64(f.UncompressedSize64)
		if totalUncompressed > maxTotalExtractBytes {
			return 0, errors.New("el contenido descomprimido supera el límite de seguridad (64 GB)")
		}
	}
	return totalUncompressed, nil
}

func validateZipEntryPath(name string) (string, error) {
	rel, err := safefs.ValidateRelPath(name)
	if err != nil {
		return "", fmt.Errorf("ruta insegura (Zip-Slip) bloqueada (%s): %w", name, err)
	}
	return filepath.FromSlash(rel), nil
}

// ImportPackage validates and extracts a .craftdeck package transactionally into destDir.
func ImportPackage(
	ctx context.Context,
	pkgPath string,
	destDir string,
	overrideName string,
	operation string,
	onProgress ProgressFn,
) (model.ServerInstance, model.CraftDeckManifest, error) {
	return ImportPackageTransactional(ctx, pkgPath, destDir, overrideName, operation, onProgress, nil)
}

// ImportPackageTransactional validates all ZIP entries up front, extracts strictly inside an
// isolated staging directory using os.Root, runs optional prepareFn (e.g. engine reinstall),
// and commits to destDir only after every step succeeds. On error or cancellation, staging
// is removed and destDir is left completely untouched.
func ImportPackageTransactional(
	ctx context.Context,
	pkgPath string,
	destDir string,
	overrideName string,
	operation string,
	onProgress ProgressFn,
	prepareFn func(stagingDir string, inst *model.ServerInstance, manifest model.CraftDeckManifest) error,
) (model.ServerInstance, model.CraftDeckManifest, error) {
	destDir = filepath.Clean(strings.TrimSpace(destDir))
	if destDir == "" || destDir == "." || filepath.Dir(destDir) == destDir {
		return model.ServerInstance{}, model.CraftDeckManifest{}, errors.New("selecciona una carpeta destino válida")
	}
	destExistedEmpty := false
	if fi, serr := os.Lstat(destDir); serr == nil {
		if fi.Mode()&os.ModeSymlink != 0 {
			return model.ServerInstance{}, model.CraftDeckManifest{}, errors.New("la carpeta destino no puede ser un enlace simbólico")
		}
		if !fi.IsDir() {
			return model.ServerInstance{}, model.CraftDeckManifest{}, errors.New("la ruta destino ya existe y no es una carpeta")
		}
		entries, rerr := os.ReadDir(destDir)
		if rerr != nil {
			return model.ServerInstance{}, model.CraftDeckManifest{}, rerr
		}
		if len(entries) > 0 {
			return model.ServerInstance{}, model.CraftDeckManifest{}, errors.New("la carpeta destino debe estar vacía para importar un paquete .craftdeck")
		}
		destExistedEmpty = true
	} else if !errors.Is(serr, os.ErrNotExist) {
		return model.ServerInstance{}, model.CraftDeckManifest{}, serr
	}
	if operation == "" {
		operation = "import-local"
	}

	zr, err := zip.OpenReader(pkgPath)
	if err != nil {
		return model.ServerInstance{}, model.CraftDeckManifest{}, fmt.Errorf("no se pudo abrir el paquete .craftdeck: %w", err)
	}
	defer zr.Close()

	manifest, err := readManifestFromZip(zr)
	if err != nil {
		return model.ServerInstance{}, model.CraftDeckManifest{}, err
	}
	totalUncompressed, err := validateArchiveEntries(zr)
	if err != nil {
		return model.ServerInstance{}, model.CraftDeckManifest{}, err
	}

	parentDir := filepath.Dir(destDir)
	if err := os.MkdirAll(parentDir, 0o755); err != nil {
		return model.ServerInstance{}, model.CraftDeckManifest{}, fmt.Errorf("no se pudo crear el directorio padre: %w", err)
	}
	if usage, uerr := disk.Usage(parentDir); uerr == nil && usage != nil && usage.Free > 0 && totalUncompressed > 0 {
		needed := uint64(totalUncompressed) + 64*1024*1024
		if needed > usage.Free {
			return model.ServerInstance{}, model.CraftDeckManifest{}, fmt.Errorf(
				"espacio insuficiente para importar (necesitas aprox. %.2f GB libres y hay %.2f GB disponibles)",
				float64(needed)/(1024*1024*1024),
				float64(usage.Free)/(1024*1024*1024),
			)
		}
	}

	stagingDir, err := os.MkdirTemp(parentDir, ".craftdeck-stage-*")
	if err != nil {
		return model.ServerInstance{}, model.CraftDeckManifest{}, fmt.Errorf("no se pudo crear carpeta temporal de staging: %w", err)
	}
	committed := false
	defer func() {
		if !committed {
			_ = os.RemoveAll(stagingDir)
		}
	}()

	root, err := os.OpenRoot(stagingDir)
	if err != nil {
		return model.ServerInstance{}, model.CraftDeckManifest{}, err
	}

	var extractedBytes int64
	lastEmit := time.Now()
	startTime := time.Now()
	skipJars := !manifest.Options.IncludeEngine && !manifest.Options.IncludeAddons

	for i, f := range zr.File {
		if ctx.Err() != nil {
			_ = root.Close()
			return model.ServerInstance{}, model.CraftDeckManifest{}, ctx.Err()
		}
		if strings.EqualFold(filepath.ToSlash(f.Name), ManifestFileName) {
			continue
		}
		// Never extract symlinks.
		if f.Mode()&os.ModeSymlink != 0 {
			continue
		}
		relSlash, verr := safefs.ValidateRelPath(f.Name)
		if verr != nil {
			_ = root.Close()
			return model.ServerInstance{}, model.CraftDeckManifest{}, fmt.Errorf("ruta insegura (Zip-Slip) bloqueada: %s", f.Name)
		}
		if f.FileInfo().IsDir() {
			if err := safefs.MkdirAllInRoot(root, relSlash); err != nil {
				_ = root.Close()
				return model.ServerInstance{}, model.CraftDeckManifest{}, err
			}
			continue
		}

		// Always drop dangerous OS executables on import.
		if isBlockedOSExt(relSlash) {
			continue
		}
		if skipJars && strings.HasSuffix(strings.ToLower(relSlash), ".jar") {
			continue
		}

		rc, oerr := f.Open()
		if oerr != nil {
			_ = root.Close()
			return model.ServerInstance{}, model.CraftDeckManifest{}, oerr
		}
		n, copyErr := safefs.WriteFileAtomicInRoot(root, relSlash, rc, maxSingleFileBytes, 0o644)
		_ = rc.Close()
		if copyErr != nil {
			_ = root.Close()
			if errors.Is(copyErr, safefs.ErrFileTooLarge) {
				return model.ServerInstance{}, model.CraftDeckManifest{}, fmt.Errorf("archivo excede el límite de seguridad: %s", f.Name)
			}
			return model.ServerInstance{}, model.CraftDeckManifest{}, copyErr
		}
		extractedBytes += n
		if extractedBytes > maxTotalExtractBytes {
			_ = root.Close()
			return model.ServerInstance{}, model.CraftDeckManifest{}, errors.New("extracción cancelada: supera el límite de 64 GB")
		}

		if onProgress != nil && (time.Since(lastEmit) >= 120*time.Millisecond || i == len(zr.File)-1) {
			lastEmit = time.Now()
			pct := 1.0
			if totalUncompressed > 0 {
				pct = float64(extractedBytes) / float64(totalUncompressed)
				if pct > 1 {
					pct = 1
				}
			}
			elapsed := time.Since(startTime).Seconds()
			spd := 0.0
			if elapsed > 0.05 {
				spd = float64(extractedBytes) / elapsed
			}
			onProgress(model.PackageProgress{
				Operation:      operation,
				Phase:          "extracting",
				Message:        fmt.Sprintf("Extrayendo %d/%d archivos...", i+1, len(zr.File)),
				Percent:        pct,
				ProcessedBytes: extractedBytes,
				TotalBytes:     totalUncompressed,
				ProcessedFiles: i + 1,
				TotalFiles:     len(zr.File),
				SpeedBps:       spd,
			})
		}
	}
	if err := root.Close(); err != nil {
		return model.ServerInstance{}, model.CraftDeckManifest{}, err
	}

	name := strings.TrimSpace(overrideName)
	if name == "" {
		name = strings.TrimSpace(manifest.Name)
	}
	if name == "" {
		name = filepath.Base(destDir)
	}
	port := manifest.Port
	if port <= 0 || port > 65535 {
		port = 25565
	}
	mem := manifest.MemoryMB
	if mem < 512 {
		mem = 2048
	}
	preset := manifest.JvmPreset
	if preset == "" {
		preset = "default"
	}
	launchMode := manifest.LaunchMode
	if launchMode == "" {
		if manifest.ArgsFile != "" {
			launchMode = model.LaunchModeArgsFile
		} else {
			launchMode = model.LaunchModeJar
		}
	}

	inst := model.ServerInstance{
		Name:          name,
		Icon:          manifest.Icon,
		AccentColor:   manifest.AccentColor,
		Tags:          manifest.Tags,
		QuickCommands: manifest.QuickCommands,
		Dir:           stagingDir,
		Type:          manifest.ServerType,
		MCVersion:     manifest.MCVersion,
		Build:         manifest.Build,
		LaunchMode:    launchMode,
		JarFile:       manifest.JarFile,
		ArgsFile:      manifest.ArgsFile,
		Port:          port,
		MemoryMB:      mem,
		JvmPreset:     preset,
		CustomArgs:    manifest.CustomArgs,
		JavaPath:      "", // Always re-detect Java locally on the destination machine.
		CreatedAt:     time.Now().Format(time.RFC3339),
	}

	if prepareFn != nil {
		if err := prepareFn(stagingDir, &inst, manifest); err != nil {
			return model.ServerInstance{}, model.CraftDeckManifest{}, err
		}
	}

	if destExistedEmpty {
		entries, rerr := os.ReadDir(destDir)
		if rerr != nil {
			return model.ServerInstance{}, model.CraftDeckManifest{}, rerr
		}
		if len(entries) > 0 {
			return model.ServerInstance{}, model.CraftDeckManifest{}, errors.New("la carpeta destino dejó de estar vacía durante la importación")
		}
		if rerr := os.Remove(destDir); rerr != nil {
			return model.ServerInstance{}, model.CraftDeckManifest{}, rerr
		}
	}

	if err := os.Rename(stagingDir, destDir); err != nil {
		if destExistedEmpty {
			_ = os.MkdirAll(destDir, 0o755)
		}
		return model.ServerInstance{}, model.CraftDeckManifest{}, fmt.Errorf("no se pudo mover el servidor importado al destino final: %w", err)
	}
	committed = true
	inst.Dir = destDir
	return inst, manifest, nil
}
