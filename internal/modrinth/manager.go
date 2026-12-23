package modrinth

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/model"
)

func validateAddonFileName(name string) (string, error) {
	if name == "" || strings.ContainsAny(name, `/\`) || strings.Contains(name, "..") {
		return "", errors.New("nombre de archivo inválido")
	}
	base := filepath.Base(name)
	lower := strings.ToLower(base)
	if base != name || (!strings.HasSuffix(lower, ".jar") && !strings.HasSuffix(lower, ".jar.disabled")) {
		return "", errors.New("solo se permiten archivos .jar o .jar.disabled")
	}
	return base, nil
}

// ListInstalled returns all .jar and .jar.disabled addons in the server's default mods/ or plugins/ directory.
func ListInstalled(inst model.ServerInstance) ([]model.InstalledAddon, error) {
	return ListInstalledByKind(inst, "")
}

// ListInstalledByKind returns all .jar and .jar.disabled addons in mods/ or plugins/ according to kind.
func ListInstalledByKind(inst model.ServerInstance, kind string) ([]model.InstalledAddon, error) {
	folder := ResolveFolder(inst, kind)
	if folder == "" {
		return []model.InstalledAddon{}, nil
	}
	dir := filepath.Join(inst.Dir, folder)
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
		if strings.HasSuffix(lower, ".jar") {
			enabled = true
			display = name[:len(name)-4]
		} else if strings.HasSuffix(lower, ".jar.disabled") {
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
			SizeDisplay: formatAddonSize(info.Size()),
			ModifiedAt:  info.ModTime().Format("2006-01-02 15:04"),
			Folder:      folder,
		})
	}

	sort.Slice(out, func(i, j int) bool {
		return strings.ToLower(out[i].DisplayName) < strings.ToLower(out[j].DisplayName)
	})
	return out, nil
}

// ToggleAddon switches an addon between .jar and .jar.disabled in the default folder.
func ToggleAddon(inst model.ServerInstance, fileName string) (string, error) {
	return ToggleAddonByKind(inst, "", fileName)
}

// ToggleAddonByKind switches an addon between .jar and .jar.disabled in mods/ or plugins/.
func ToggleAddonByKind(inst model.ServerInstance, kind, fileName string) (string, error) {
	folder := ResolveFolder(inst, kind)
	if folder == "" {
		return "", errors.New("este servidor no soporta mods ni plugins")
	}
	clean, err := validateAddonFileName(fileName)
	if err != nil {
		return "", err
	}
	dir := filepath.Join(inst.Dir, folder)
	oldPath := filepath.Join(dir, clean)

	var newName string
	if strings.HasSuffix(strings.ToLower(clean), ".jar.disabled") {
		newName = clean[:len(clean)-9] // strip ".disabled"
	} else {
		newName = clean + ".disabled"
	}
	newPath := filepath.Join(dir, newName)
	if err := os.Rename(oldPath, newPath); err != nil {
		return "", fmt.Errorf("no se pudo cambiar el estado (si está en uso, detén el servidor): %w", err)
	}
	return newName, nil
}

// DeleteAddon removes a validated addon file from the default folder.
func DeleteAddon(inst model.ServerInstance, fileName string) error {
	return DeleteAddonByKind(inst, "", fileName)
}

// DeleteAddonByKind removes a validated addon file from mods/ or plugins/.
func DeleteAddonByKind(inst model.ServerInstance, kind, fileName string) error {
	folder := ResolveFolder(inst, kind)
	if folder == "" {
		return errors.New("este servidor no soporta mods ni plugins")
	}
	clean, err := validateAddonFileName(fileName)
	if err != nil {
		return err
	}
	path := filepath.Join(inst.Dir, folder, clean)
	if err := os.Remove(path); err != nil {
		return fmt.Errorf("no se pudo eliminar %s: %w", clean, err)
	}
	return nil
}

// ImportLocalAddon copies a user-selected .jar file into the server's default folder.
func ImportLocalAddon(inst model.ServerInstance, sourcePath string) (string, error) {
	return ImportLocalAddonByKind(inst, "", sourcePath)
}

// ImportLocalAddonByKind copies a user-selected .jar file into mods/ or plugins/.
func ImportLocalAddonByKind(inst model.ServerInstance, kind, sourcePath string) (string, error) {
	folder := ResolveFolder(inst, kind)
	if folder == "" {
		return "", errors.New("este servidor no soporta mods ni plugins")
	}
	base := filepath.Base(sourcePath)
	if !strings.HasSuffix(strings.ToLower(base), ".jar") {
		return "", errors.New("selecciona un archivo .jar válido")
	}
	destDir := filepath.Join(inst.Dir, folder)
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return "", err
	}
	src, err := os.Open(sourcePath)
	if err != nil {
		return "", err
	}
	defer src.Close()

	destPath := filepath.Join(destDir, base)
	dst, err := os.Create(destPath)
	if err != nil {
		return "", err
	}
	_, copyErr := io.Copy(dst, src)
	closeErr := dst.Close()
	if copyErr != nil {
		return "", copyErr
	}
	if closeErr != nil {
		return "", closeErr
	}
	return base, nil
}

func formatAddonSize(size int64) string {
	if size >= 1024*1024 {
		return fmt.Sprintf("%.1f MB", float64(size)/(1024*1024))
	}
	return fmt.Sprintf("%.1f KB", float64(size)/1024)
}
