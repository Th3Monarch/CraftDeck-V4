package worlds

import (
	"archive/zip"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/model"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/serverfiles"
)

const (
	maxDataPackZipBytes   = 256 * 1024 * 1024
	maxDataPackZipEntries = 20000
)

// ValidateDataPackFileName validates a datapack archive filename inside datapacks/ (blocks path traversal).
func ValidateDataPackFileName(name string) (string, error) {
	if name == "" || strings.ContainsAny(name, `/\:`+"\x00") || strings.Contains(name, "..") {
		return "", errors.New("nombre de datapack inválido")
	}
	base := filepath.Base(name)
	low := strings.ToLower(base)
	if base != name || (!strings.HasSuffix(low, ".zip") && !strings.HasSuffix(low, ".zip.disabled")) {
		return "", errors.New("solo se permiten archivos .zip o .zip.disabled")
	}
	return base, nil
}

// ResolveDataPacksDir safely resolves <serverDir>/<level-name>/datapacks without following symlinks outside serverDir.
func ResolveDataPacksDir(serverDir string) (string, string, error) {
	if strings.TrimSpace(serverDir) == "" {
		return "", "", errors.New("carpeta del servidor vacía")
	}
	absRoot, err := filepath.Abs(serverDir)
	if err != nil {
		return "", "", err
	}
	realRoot, err := filepath.EvalSymlinks(absRoot)
	if err != nil {
		return "", "", err
	}

	props, _ := serverfiles.LoadProperties(absRoot)
	levelName := "world"
	if raw := strings.TrimSpace(props["level-name"]); raw != "" {
		valid, verr := validateLevelName(raw)
		if verr != nil {
			return "", "", verr
		}
		levelName = valid
	}

	levelDir := filepath.Join(realRoot, levelName)
	if info, lerr := os.Lstat(levelDir); lerr == nil && info.Mode()&os.ModeSymlink != 0 {
		return "", "", errors.New("la carpeta del mundo es un enlace simbólico no permitido")
	}
	dpDir := filepath.Join(levelDir, "datapacks")
	if info, derr := os.Lstat(dpDir); derr == nil && info.Mode()&os.ModeSymlink != 0 {
		return "", "", errors.New("la carpeta datapacks es un enlace simbólico no permitido")
	}
	return dpDir, levelName, nil
}

// ValidateDataPackZip checks that zipPath is a valid DataPack archive (<= 256 MB, contains pack.mcmeta, no traversal).
func ValidateDataPackZip(zipPath string) error {
	info, err := os.Stat(zipPath)
	if err != nil {
		return fmt.Errorf("no se pudo leer el archivo DataPack: %w", err)
	}
	if info.IsDir() {
		return errors.New("el DataPack debe ser un archivo .zip, no una carpeta")
	}
	if info.Size() <= 0 || info.Size() > maxDataPackZipBytes {
		return errors.New("el archivo DataPack excede el límite permitido (256 MB)")
	}

	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return fmt.Errorf("el archivo .zip del DataPack no es válido: %w", err)
	}
	defer zr.Close()

	if len(zr.File) > maxDataPackZipEntries {
		return errors.New("el DataPack contiene demasiados archivos")
	}

	hasMcmeta := false
	for _, f := range zr.File {
		clean := strings.TrimPrefix(strings.ReplaceAll(f.Name, "\\", "/"), "./")
		if clean == "" || strings.HasPrefix(clean, "/") || strings.Contains(clean, "..") {
			return errors.New("el archivo .zip del DataPack contiene rutas inválidas")
		}
		if strings.EqualFold(clean, "pack.mcmeta") {
			hasMcmeta = true
		}
	}
	if !hasMcmeta {
		return errors.New("el archivo .zip no es un DataPack válido (falta pack.mcmeta en la raíz)")
	}
	return nil
}

// ListDataPacks lists all .zip and .zip.disabled datapacks inside <level-name>/datapacks/.
func ListDataPacks(serverDir string) ([]model.InstalledAddon, error) {
	dir, _, err := ResolveDataPacksDir(serverDir)
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return []model.InstalledAddon{}, nil
		}
		return nil, err
	}

	out := make([]model.InstalledAddon, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		lower := strings.ToLower(name)
		enabled := false
		display := name
		if strings.HasSuffix(lower, ".zip") {
			enabled = true
			display = name[:len(name)-4]
		} else if strings.HasSuffix(lower, ".zip.disabled") {
			enabled = false
			display = name[:len(name)-13]
		} else {
			continue
		}

		info, err := e.Info()
		if err != nil {
			continue
		}
		out = append(out, model.InstalledAddon{
			FileName:    name,
			DisplayName: display,
			Enabled:     enabled,
			Size:        info.Size(),
			SizeDisplay: formatDataPackSize(info.Size()),
			ModifiedAt:  info.ModTime().Format("2006-01-02 15:04"),
			Folder:      "datapacks",
		})
	}

	sort.Slice(out, func(i, j int) bool {
		return strings.ToLower(out[i].DisplayName) < strings.ToLower(out[j].DisplayName)
	})
	return out, nil
}

// ToggleDataPack switches a datapack between .zip and .zip.disabled inside <level-name>/datapacks/.
func ToggleDataPack(serverDir, fileName string) (string, error) {
	dir, _, err := ResolveDataPacksDir(serverDir)
	if err != nil {
		return "", err
	}
	clean, err := ValidateDataPackFileName(fileName)
	if err != nil {
		return "", err
	}

	oldPath := filepath.Join(dir, clean)
	var newName string
	if strings.HasSuffix(strings.ToLower(clean), ".zip.disabled") {
		newName = clean[:len(clean)-9]
	} else {
		newName = clean + ".disabled"
	}
	newPath := filepath.Join(dir, newName)
	if err := os.Rename(oldPath, newPath); err != nil {
		return "", fmt.Errorf("no se pudo cambiar el estado del DataPack (si está bloqueado, detén el servidor): %w", err)
	}
	return newName, nil
}

// DeleteDataPack permanently deletes a validated datapack file from <level-name>/datapacks/.
func DeleteDataPack(serverDir, fileName string) error {
	dir, _, err := ResolveDataPacksDir(serverDir)
	if err != nil {
		return err
	}
	clean, err := ValidateDataPackFileName(fileName)
	if err != nil {
		return err
	}
	target := filepath.Join(dir, clean)
	if err := os.Remove(target); err != nil {
		return fmt.Errorf("no se pudo eliminar el DataPack: %w", err)
	}
	return nil
}

// ImportLocalDataPack validates a local .zip datapack and copies it atomically into <level-name>/datapacks/.
func ImportLocalDataPack(serverDir, srcPath string) (string, error) {
	base := filepath.Base(strings.TrimSpace(srcPath))
	if !strings.HasSuffix(strings.ToLower(base), ".zip") {
		return "", errors.New("solo se permiten archivos .zip para DataPacks")
	}
	if _, err := ValidateDataPackFileName(base); err != nil {
		return "", err
	}
	if err := ValidateDataPackZip(srcPath); err != nil {
		return "", err
	}

	dir, _, err := ResolveDataPacksDir(serverDir)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}

	in, err := os.Open(srcPath)
	if err != nil {
		return "", err
	}
	defer in.Close()

	out, err := os.CreateTemp(dir, ".cd-dp-*.part")
	if err != nil {
		return "", err
	}
	tmpPath := out.Name()
	if _, err := io.Copy(out, io.LimitReader(in, maxDataPackZipBytes+1)); err != nil {
		_ = out.Close()
		_ = os.Remove(tmpPath)
		return "", err
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return "", err
	}

	destPath := filepath.Join(dir, base)
	_ = os.Remove(destPath)
	if err := os.Rename(tmpPath, destPath); err != nil {
		_ = os.Remove(tmpPath)
		return "", err
	}
	return base, nil
}

func formatDataPackSize(bytes int64) string {
	if bytes < 1024 {
		return fmt.Sprintf("%d B", bytes)
	}
	kb := float64(bytes) / 1024.0
	if kb < 1024 {
		return fmt.Sprintf("%.1f KB", kb)
	}
	return fmt.Sprintf("%.2f MB", kb/1024.0)
}
