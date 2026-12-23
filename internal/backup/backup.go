package backup

import (
	"archive/zip"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/model"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/safefs"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/serverfiles"
)

const (
	maxBackupZipEntries = 50000
	maxBackupFileBytes  = 512 * 1024 * 1024      // 512 MB per file
	maxBackupTotalBytes = 4 * 1024 * 1024 * 1024 // 4 GB total restore cap
)

var reservedNonWorldDirs = map[string]bool{
	"backups":       true,
	"plugins":       true,
	"mods":          true,
	"libraries":     true,
	"config":        true,
	"logs":          true,
	"crash-reports": true,
	"cache":         true,
	"versions":      true,
	"bundler":       true,
	"jre":           true,
	"runtime":       true,
}

var blockedBackupExts = map[string]bool{
	".jar":      true,
	".disabled": true,
	".exe":      true,
	".dll":      true,
	".bat":      true,
	".cmd":      true,
	".ps1":      true,
	".sh":       true,
	".vbs":      true,
	".com":      true,
	".msi":      true,
	".scr":      true,
	".class":    true,
}

func isValidWorldDirName(name string) bool {
	if name == "" || name == "." || name == ".." {
		return false
	}
	if strings.ContainsAny(name, `/\:`+"\x00") || filepath.Base(name) != name {
		return false
	}
	low := strings.ToLower(name)
	if reservedNonWorldDirs[low] || strings.HasPrefix(low, ".restore_") {
		return false
	}
	return true
}

func isBlockedBackupFileExt(name string) bool {
	ext := strings.ToLower(filepath.Ext(name))
	return blockedBackupExts[ext]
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
				realTarget = r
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

// ValidateBackupName ensures backupName is a plain filename inside backups/ (blocks path traversal).
func ValidateBackupName(name string) (string, error) {
	if name == "" || strings.ContainsAny(name, `/\`) || strings.Contains(name, "..") {
		return "", errors.New("nombre de backup inválido")
	}
	base := filepath.Base(name)
	if base != name || !strings.HasSuffix(strings.ToLower(base), ".zip") {
		return "", errors.New("nombre de backup inválido")
	}
	return base, nil
}

// SaveHooks optionally pauses autosave and flushes chunks when creating a backup while the server runs.
type SaveHooks struct {
	Prepare func()
	Resume  func()
}

// Create compresses the server world folders into backups/backup_YYYYMMDD_HHMMSS.zip.
func Create(serverDir string, hooks *SaveHooks) (model.BackupInfo, int, error) {
	worldDirs := detectWorldDirs(serverDir)
	if len(worldDirs) == 0 {
		return model.BackupInfo{}, 0, errors.New("no se encontraron carpetas de mundo para respaldar (inicia el servidor al menos una vez)")
	}

	backupDir := filepath.Join(serverDir, "backups")
	if err := os.MkdirAll(backupDir, 0o755); err != nil {
		return model.BackupInfo{}, 0, err
	}

	now := time.Now()
	name := fmt.Sprintf("backup_%s.zip", now.Format("20060102_150405"))
	destPath := filepath.Join(backupDir, name)

	if hooks != nil && hooks.Prepare != nil {
		hooks.Prepare()
		if hooks.Resume != nil {
			defer hooks.Resume()
		}
	}

	outFile, err := os.CreateTemp(backupDir, ".backup-*.tmp")
	if err != nil {
		return model.BackupInfo{}, 0, err
	}
	tmpPath := outFile.Name()

	zw := zip.NewWriter(outFile)
	skipped := 0

	for _, wd := range worldDirs {
		worldPath := filepath.Join(serverDir, wd)
		walkErr := filepath.Walk(worldPath, func(path string, info os.FileInfo, werr error) error {
			if werr != nil {
				skipped++
				return nil
			}
			// Never dereference symlinks or archive non-regular files.
			linfo, lerr := os.Lstat(path)
			if lerr != nil {
				skipped++
				return nil
			}
			if linfo.Mode()&os.ModeSymlink != 0 {
				skipped++
				if linfo.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			if info.IsDir() {
				return nil
			}
			if !linfo.Mode().IsRegular() {
				skipped++
				return nil
			}
			if !isContainedPath(serverDir, path) {
				skipped++
				return nil
			}
			// Skip session.lock which is locked by the JVM on Windows while running
			if strings.EqualFold(info.Name(), "session.lock") {
				return nil
			}
			rel, err := filepath.Rel(serverDir, path)
			if err != nil {
				skipped++
				return nil
			}
			rel = filepath.ToSlash(rel)

			src, err := os.Open(path)
			if err != nil {
				skipped++
				return nil
			}
			defer src.Close()

			hdr, err := zip.FileInfoHeader(info)
			if err != nil {
				skipped++
				return nil
			}
			hdr.Name = rel
			hdr.Method = zip.Deflate

			entryWriter, err := zw.CreateHeader(hdr)
			if err != nil {
				return err
			}
			if _, err := io.Copy(entryWriter, src); err != nil {
				return fmt.Errorf("error copiando %s al backup: %w", rel, err)
			}
			return nil
		})
		if walkErr != nil {
			_ = zw.Close()
			_ = outFile.Close()
			_ = os.Remove(tmpPath)
			return model.BackupInfo{}, skipped, walkErr
		}
	}

	if err := zw.Close(); err != nil {
		_ = outFile.Close()
		_ = os.Remove(tmpPath)
		return model.BackupInfo{}, skipped, err
	}
	if err := outFile.Sync(); err != nil {
		_ = outFile.Close()
		_ = os.Remove(tmpPath)
		return model.BackupInfo{}, skipped, err
	}
	if err := outFile.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return model.BackupInfo{}, skipped, err
	}

	if vr, verr := zip.OpenReader(tmpPath); verr != nil {
		_ = os.Remove(tmpPath)
		return model.BackupInfo{}, skipped, fmt.Errorf("el backup generado no pasó la verificación ZIP: %w", verr)
	} else {
		_ = vr.Close()
	}

	if err := safefs.ReplaceFile(tmpPath, destPath); err != nil {
		_ = os.Remove(tmpPath)
		return model.BackupInfo{}, skipped, err
	}

	stat, err := os.Stat(destPath)
	if err != nil {
		return model.BackupInfo{}, skipped, err
	}

	return model.BackupInfo{
		Name:        name,
		Size:        stat.Size(),
		SizeDisplay: formatSize(stat.Size()),
		Date:        now.Format("2006-01-02 15:04:05"),
	}, skipped, nil
}

// List returns all backups in serverDir/backups sorted newest first.
func List(serverDir string) []model.BackupInfo {
	backupDir := filepath.Join(serverDir, "backups")
	entries, err := os.ReadDir(backupDir)
	if err != nil {
		return []model.BackupInfo{}
	}

	out := make([]model.BackupInfo, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if !strings.HasSuffix(strings.ToLower(name), ".zip") {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		dateStr := info.ModTime().Format("2006-01-02 15:04:05")
		if strings.HasPrefix(name, "backup_") {
			ts := strings.TrimSuffix(strings.TrimPrefix(name, "backup_"), ".zip")
			if parsed, err := time.Parse("20060102_150405", ts); err == nil {
				dateStr = parsed.Format("2006-01-02 15:04:05")
			}
		}
		out = append(out, model.BackupInfo{
			Name:        name,
			Size:        info.Size(),
			SizeDisplay: formatSize(info.Size()),
			Date:        dateStr,
		})
	}

	sort.Slice(out, func(i, j int) bool {
		return out[i].Name > out[j].Name
	})
	return out
}

// Restore safely extracts backupName into serverDir with Zip Slip protection.
// Callers MUST verify the server is stopped before invoking Restore.
func Restore(serverDir, backupName string, serverRunning bool) error {
	if serverRunning {
		return errors.New("detén el servidor antes de restaurar un backup para evitar corrupción del mundo")
	}
	cleanName, err := ValidateBackupName(backupName)
	if err != nil {
		return err
	}

	backupPath := filepath.Join(serverDir, "backups", cleanName)
	zr, err := zip.OpenReader(backupPath)
	if err != nil {
		return fmt.Errorf("no se pudo abrir el backup: %w", err)
	}
	defer zr.Close()

	if len(zr.File) > maxBackupZipEntries {
		return fmt.Errorf("el backup supera el límite máximo de %d archivos", maxBackupZipEntries)
	}

	absServerDir, err := filepath.Abs(serverDir)
	if err != nil {
		return err
	}
	sep := string(os.PathSeparator)

	// Build allowlist of valid world directory roots: configured level-name(+_nether/_the_end),
	// standard world(+_nether/_the_end), plus top-level directories inside the ZIP that contain world data.
	allowedRoots := map[string]bool{
		"world":         true,
		"world_nether":  true,
		"world_the_end": true,
	}
	if props, perr := serverfiles.LoadProperties(serverDir); perr == nil {
		if ln := strings.TrimSpace(props["level-name"]); isValidWorldDirName(ln) {
			allowedRoots[strings.ToLower(ln)] = true
			allowedRoots[strings.ToLower(ln+"_nether")] = true
			allowedRoots[strings.ToLower(ln+"_the_end")] = true
		}
	}
	zipWorldRoots := make(map[string]bool)
	for _, f := range zr.File {
		slash := strings.TrimPrefix(filepath.ToSlash(f.Name), "/")
		slash = strings.TrimSuffix(slash, "/")
		parts := strings.Split(slash, "/")
		if len(parts) >= 2 && isValidWorldDirName(parts[0]) {
			sub := strings.ToLower(parts[1])
			if sub == "level.dat" || sub == "dim-1" || sub == "dim1" || sub == "region" {
				zipWorldRoots[strings.ToLower(parts[0])] = true
			}
		}
	}
	for k := range zipWorldRoots {
		allowedRoots[k] = true
	}

	// First pass: validate EVERY entry against Zip Slip, symlinks, and world allowlist BEFORE touching disk!
	topDirs := make(map[string]string)
	for _, f := range zr.File {
		rawSlash := filepath.ToSlash(f.Name)
		if strings.HasPrefix(rawSlash, "/") || strings.HasPrefix(f.Name, `\`) || strings.Contains(f.Name, ":") || strings.Contains(f.Name, "..") || strings.Contains(f.Name, "\x00") {
			return fmt.Errorf("archivo inseguro en el backup (Zip Slip bloqueado): %s", f.Name)
		}
		if f.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("archivo inseguro en el backup (enlace simbólico bloqueado): %s", f.Name)
		}
		targetPath := filepath.Join(absServerDir, filepath.FromSlash(f.Name))
		cleanTarget, err := filepath.Abs(targetPath)
		if err != nil {
			return fmt.Errorf("ruta fuera de la carpeta del servidor bloqueada: %s", f.Name)
		}
		var contained bool
		if runtime.GOOS == "windows" {
			contained = strings.HasPrefix(strings.ToLower(cleanTarget), strings.ToLower(absServerDir)+sep)
		} else {
			contained = strings.HasPrefix(cleanTarget, absServerDir+sep)
		}
		if !contained {
			return fmt.Errorf("ruta fuera de la carpeta del servidor bloqueada: %s", f.Name)
		}

		trimmed := strings.TrimSuffix(rawSlash, "/")
		parts := strings.Split(trimmed, "/")
		if len(parts) == 0 || !isValidWorldDirName(parts[0]) {
			return fmt.Errorf("entrada de backup fuera de carpeta de mundo permitida: %s", f.Name)
		}
		top := parts[0]
		if !allowedRoots[strings.ToLower(top)] {
			return fmt.Errorf("carpeta no reconocida como mundo en backup: %s", top)
		}
		if len(parts) == 1 && !f.FileInfo().IsDir() {
			return fmt.Errorf("archivo de nivel superior no permitido en backup de mundo: %s", f.Name)
		}
		if !f.FileInfo().IsDir() && isBlockedBackupFileExt(trimmed) {
			return fmt.Errorf("extensión de archivo ejecutable bloqueada en backup: %s", f.Name)
		}
		if existing, ok := topDirs[strings.ToLower(top)]; ok && existing != top {
			return fmt.Errorf("colisión de nombres de carpeta en backup: %s", top)
		}
		topDirs[strings.ToLower(top)] = top
	}
	if len(topDirs) == 0 {
		return errors.New("el backup no contiene carpetas de mundo válidas")
	}

	// Second pass: extract the entire archive into a staging directory first with zip-bomb bounds.
	// If the ZIP is corrupted or exceeds size caps, the live world remains 100% untouched.
	ts := time.Now().Format("20060102_150405.000")
	stagingDir := filepath.Join(absServerDir, ".restore_staging_"+ts)
	if err := os.MkdirAll(stagingDir, 0o755); err != nil {
		return fmt.Errorf("no se pudo crear carpeta temporal de restauración: %w", err)
	}
	defer os.RemoveAll(stagingDir)

	var totalWritten int64
	for _, f := range zr.File {
		stagedTarget := filepath.Join(stagingDir, filepath.FromSlash(f.Name))
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(stagedTarget, 0o755); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(stagedTarget), 0o755); err != nil {
			return err
		}
		remaining := maxBackupTotalBytes - totalWritten
		if remaining <= 0 {
			return errors.New("el backup supera el tamaño total máximo permitido al descomprimir")
		}
		entryCap := int64(maxBackupFileBytes)
		if remaining < entryCap {
			entryCap = remaining
		}

		src, err := f.Open()
		if err != nil {
			return fmt.Errorf("archivo dañado dentro del backup (%s): %w", f.Name, err)
		}
		dst, err := os.OpenFile(stagedTarget, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
		if err != nil {
			_ = src.Close()
			return err
		}
		n, copyErr := io.Copy(dst, io.LimitReader(src, entryCap+1))
		_ = src.Close()
		closeErr := dst.Close()
		if copyErr != nil {
			return fmt.Errorf("error extrayendo %s (backup posiblemente corrupto): %w", f.Name, copyErr)
		}
		if closeErr != nil {
			return closeErr
		}
		if n > entryCap {
			return fmt.Errorf("el archivo %s supera el límite de tamaño permitido en el backup", f.Name)
		}
		totalWritten += n
	}

	// Third pass: swap staged world folders into place with automatic rollback on failure.
	rollbackDir := filepath.Join(absServerDir, ".restore_rollback_"+ts)
	if err := os.MkdirAll(rollbackDir, 0o755); err != nil {
		return err
	}
	movedOld := make([]string, 0, len(topDirs))
	movedNew := make([]string, 0, len(topDirs))

	rollback := func() error {
		for _, d := range movedNew {
			_ = os.RemoveAll(filepath.Join(absServerDir, d))
		}
		var restoreErrs []string
		for _, d := range movedOld {
			if rerr := os.Rename(filepath.Join(rollbackDir, d), filepath.Join(absServerDir, d)); rerr != nil {
				restoreErrs = append(restoreErrs, fmt.Sprintf("%s: %v", d, rerr))
			}
		}
		if len(restoreErrs) > 0 {
			return fmt.Errorf("rollback incompleto (respaldo conservado en %s): %s", rollbackDir, strings.Join(restoreErrs, "; "))
		}
		_ = os.RemoveAll(rollbackDir)
		return nil
	}

	for _, dirName := range topDirs {
		livePath := filepath.Join(absServerDir, dirName)
		if info, err := os.Stat(livePath); err == nil && info.IsDir() {
			if err := os.Rename(livePath, filepath.Join(rollbackDir, dirName)); err != nil {
				if rbErr := rollback(); rbErr != nil {
					return fmt.Errorf("no se pudo respaldar %s antes de restaurar: %w (%v)", dirName, err, rbErr)
				}
				return fmt.Errorf("no se pudo respaldar %s antes de restaurar: %w", dirName, err)
			}
			movedOld = append(movedOld, dirName)
		}
	}

	// Move only validated world top-level directories into serverDir (never overwrite top-level files).
	stagedEntries, err := os.ReadDir(stagingDir)
	if err != nil {
		if rbErr := rollback(); rbErr != nil {
			return fmt.Errorf("%w (%v)", err, rbErr)
		}
		return err
	}
	for _, entry := range stagedEntries {
		name := entry.Name()
		if !entry.IsDir() || !isValidWorldDirName(name) {
			if rbErr := rollback(); rbErr != nil {
				return fmt.Errorf("entrada inesperada en staging de restauración: %s (%v)", name, rbErr)
			}
			return fmt.Errorf("entrada inesperada en staging de restauración: %s", name)
		}
		srcPath := filepath.Join(stagingDir, name)
		dstPath := filepath.Join(absServerDir, name)
		if err := os.Rename(srcPath, dstPath); err != nil {
			if rbErr := rollback(); rbErr != nil {
				return fmt.Errorf("no se pudo restaurar %s: %w (%v)", name, err, rbErr)
			}
			return fmt.Errorf("no se pudo restaurar %s: %w", name, err)
		}
		movedNew = append(movedNew, name)
	}

	_ = os.RemoveAll(rollbackDir)
	return nil
}

// Delete removes a validated backup zip from serverDir/backups.
func Delete(serverDir, backupName string) error {
	cleanName, err := ValidateBackupName(backupName)
	if err != nil {
		return err
	}
	backupPath := filepath.Join(serverDir, "backups", cleanName)
	if err := os.Remove(backupPath); err != nil {
		if os.IsNotExist(err) {
			return errors.New("el backup no existe")
		}
		return err
	}
	return nil
}

func detectWorldDirs(serverDir string) []string {
	props, _ := serverfiles.LoadProperties(serverDir)
	levelName := strings.TrimSpace(props["level-name"])
	if !isValidWorldDirName(levelName) {
		levelName = "world"
	}

	candidates := []string{
		levelName,
		levelName + "_nether",
		levelName + "_the_end",
	}

	var found []string
	seen := make(map[string]bool)
	for _, name := range candidates {
		if !isValidWorldDirName(name) {
			continue
		}
		p := filepath.Join(serverDir, name)
		if linfo, err := os.Lstat(p); err == nil && linfo.Mode()&os.ModeSymlink == 0 && linfo.IsDir() && isContainedPath(serverDir, p) && !seen[name] {
			seen[name] = true
			found = append(found, name)
		}
	}

	// Fallback: any directory containing level.dat
	if len(found) == 0 {
		entries, err := os.ReadDir(serverDir)
		if err == nil {
			for _, e := range entries {
				name := e.Name()
				if !isValidWorldDirName(name) || strings.HasPrefix(name, ".") {
					continue
				}
				cand := filepath.Join(serverDir, name)
				if linfo, lerr := os.Lstat(cand); lerr != nil || linfo.Mode()&os.ModeSymlink != 0 || !linfo.IsDir() || !isContainedPath(serverDir, cand) {
					continue
				}
				if _, err := os.Stat(filepath.Join(cand, "level.dat")); err == nil {
					found = append(found, name)
				}
			}
		}
	}

	return found
}

func formatSize(size int64) string {
	switch {
	case size >= 1024*1024*1024:
		return fmt.Sprintf("%.2f GB", float64(size)/(1024*1024*1024))
	case size >= 1024*1024:
		return fmt.Sprintf("%.1f MB", float64(size)/(1024*1024))
	default:
		return fmt.Sprintf("%.1f KB", float64(size)/1024)
	}
}
