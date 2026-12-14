package backup

import (
	"archive/zip"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"minecraft-server-manager/internal/model"
	"minecraft-server-manager/internal/serverfiles"
)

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
	tmpPath := destPath + ".tmp"

	if hooks != nil && hooks.Prepare != nil {
		hooks.Prepare()
		if hooks.Resume != nil {
			defer hooks.Resume()
		}
	}

	outFile, err := os.Create(tmpPath)
	if err != nil {
		return model.BackupInfo{}, 0, err
	}

	zw := zip.NewWriter(outFile)
	skipped := 0

	for _, wd := range worldDirs {
		worldPath := filepath.Join(serverDir, wd)
		walkErr := filepath.Walk(worldPath, func(path string, info os.FileInfo, werr error) error {
			if werr != nil {
				skipped++
				return nil
			}
			if info.IsDir() {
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
				skipped++
				return nil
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
	if err := outFile.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return model.BackupInfo{}, skipped, err
	}

	_ = os.Remove(destPath)
	if err := os.Rename(tmpPath, destPath); err != nil {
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

	absServerDir, err := filepath.Abs(serverDir)
	if err != nil {
		return err
	}
	prefix := absServerDir + string(os.PathSeparator)

	// First pass: validate EVERY entry against Zip Slip BEFORE touching disk!
	topDirs := make(map[string]bool)
	for _, f := range zr.File {
		if strings.Contains(f.Name, "..") {
			return fmt.Errorf("archivo inseguro en el backup (Zip Slip bloqueado): %s", f.Name)
		}
		targetPath := filepath.Join(absServerDir, filepath.FromSlash(f.Name))
		cleanTarget, err := filepath.Abs(targetPath)
		if err != nil || (!strings.HasPrefix(cleanTarget, prefix) && cleanTarget != absServerDir) {
			return fmt.Errorf("ruta fuera de la carpeta del servidor bloqueada: %s", f.Name)
		}
		slashName := strings.TrimPrefix(filepath.ToSlash(f.Name), "/")
		parts := strings.Split(slashName, "/")
		if len(parts) > 1 && parts[0] != "" && parts[0] != "backups" {
			topDirs[parts[0]] = true
		}
	}

	// Second pass: extract the entire archive into a staging directory first.
	// If the ZIP is corrupted or unreadable, the live world remains 100% untouched.
	ts := time.Now().Format("20060102_150405.000")
	stagingDir := filepath.Join(absServerDir, ".restore_staging_"+ts)
	if err := os.MkdirAll(stagingDir, 0o755); err != nil {
		return fmt.Errorf("no se pudo crear carpeta temporal de restauración: %w", err)
	}
	defer os.RemoveAll(stagingDir)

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
		src, err := f.Open()
		if err != nil {
			return fmt.Errorf("archivo dañado dentro del backup (%s): %w", f.Name, err)
		}
		dst, err := os.OpenFile(stagedTarget, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
		if err != nil {
			_ = src.Close()
			return err
		}
		_, copyErr := io.Copy(dst, src)
		_ = src.Close()
		_ = dst.Close()
		if copyErr != nil {
			return fmt.Errorf("error extrayendo %s (backup posiblemente corrupto): %w", f.Name, copyErr)
		}
	}

	// Third pass: swap staged folders into place with automatic rollback on failure.
	rollbackDir := filepath.Join(absServerDir, ".restore_rollback_"+ts)
	if err := os.MkdirAll(rollbackDir, 0o755); err != nil {
		return err
	}
	movedOld := make([]string, 0, len(topDirs))
	movedNew := make([]string, 0, len(topDirs))

	rollback := func() {
		for _, d := range movedNew {
			_ = os.RemoveAll(filepath.Join(absServerDir, d))
		}
		for _, d := range movedOld {
			_ = os.Rename(filepath.Join(rollbackDir, d), filepath.Join(absServerDir, d))
		}
		_ = os.RemoveAll(rollbackDir)
	}

	for dirName := range topDirs {
		livePath := filepath.Join(absServerDir, dirName)
		if info, err := os.Stat(livePath); err == nil && info.IsDir() {
			if err := os.Rename(livePath, filepath.Join(rollbackDir, dirName)); err != nil {
				rollback()
				return fmt.Errorf("no se pudo respaldar %s antes de restaurar: %w", dirName, err)
			}
			movedOld = append(movedOld, dirName)
		}
	}

	// Move staged top-level entries into serverDir
	stagedEntries, err := os.ReadDir(stagingDir)
	if err != nil {
		rollback()
		return err
	}
	for _, entry := range stagedEntries {
		name := entry.Name()
		srcPath := filepath.Join(stagingDir, name)
		dstPath := filepath.Join(absServerDir, name)
		if entry.IsDir() {
			if err := os.Rename(srcPath, dstPath); err != nil {
				rollback()
				return fmt.Errorf("no se pudo restaurar %s: %w", name, err)
			}
			movedNew = append(movedNew, name)
		} else {
			_ = os.Remove(dstPath)
			if err := os.Rename(srcPath, dstPath); err != nil {
				rollback()
				return fmt.Errorf("no se pudo restaurar archivo %s: %w", name, err)
			}
		}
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
	if levelName == "" {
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
		p := filepath.Join(serverDir, name)
		if info, err := os.Stat(p); err == nil && info.IsDir() && !seen[name] {
			seen[name] = true
			found = append(found, name)
		}
	}

	// Fallback: any directory containing level.dat
	if len(found) == 0 {
		entries, err := os.ReadDir(serverDir)
		if err == nil {
			for _, e := range entries {
				if !e.IsDir() || e.Name() == "backups" || strings.HasPrefix(e.Name(), ".") {
					continue
				}
				if _, err := os.Stat(filepath.Join(serverDir, e.Name(), "level.dat")); err == nil {
					found = append(found, e.Name())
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
