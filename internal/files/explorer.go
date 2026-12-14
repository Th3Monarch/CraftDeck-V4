package files

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"minecraft-server-manager/internal/model"
)

const maxEditableSize = 2 * 1024 * 1024 // 2 MB

var editableExts = map[string]bool{
	".yml":        true,
	".yaml":       true,
	".toml":       true,
	".json":       true,
	".properties": true,
	".txt":        true,
	".log":        true,
	".cfg":        true,
	".conf":       true,
	".ini":        true,
	".mcmeta":     true,
}

// ResolveSafePath resolves relPath strictly inside serverDir, blocking path traversal and symlink escapes.
func ResolveSafePath(serverDir, relPath string) (string, error) {
	absRoot, err := filepath.Abs(serverDir)
	if err != nil {
		return "", err
	}
	cleanRel := filepath.FromSlash(strings.TrimPrefix(strings.TrimSpace(relPath), "/"))
	if strings.Contains(cleanRel, "..") {
		return "", errors.New("ruta fuera de la carpeta del servidor bloqueada")
	}

	target := absRoot
	if cleanRel != "" && cleanRel != "." {
		target = filepath.Join(absRoot, cleanRel)
	}
	absTarget, err := filepath.Abs(target)
	if err != nil {
		return "", err
	}

	rootLower := strings.ToLower(absRoot)
	targetLower := strings.ToLower(absTarget)
	sep := string(os.PathSeparator)
	if targetLower != rootLower && !strings.HasPrefix(targetLower, rootLower+sep) {
		return "", errors.New("acceso denegado fuera de la carpeta del servidor")
	}

	// If target exists, verify symlink resolution stays inside root
	if realTarget, err := filepath.EvalSymlinks(absTarget); err == nil {
		if realRoot, rerr := filepath.EvalSymlinks(absRoot); rerr == nil {
			rl := strings.ToLower(realRoot)
			tl := strings.ToLower(realTarget)
			if tl != rl && !strings.HasPrefix(tl, rl+sep) {
				return "", errors.New("enlace simbólico fuera de la carpeta del servidor bloqueado")
			}
		}
	}

	return absTarget, nil
}

// ListDir lists entries in a subdirectory inside serverDir (directories first, alphabetically).
func ListDir(serverDir, relPath string) ([]model.FileEntry, error) {
	absDir, err := ResolveSafePath(serverDir, relPath)
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(absDir)
	if err != nil {
		return nil, err
	}

	absRoot, _ := filepath.Abs(serverDir)
	out := make([]model.FileEntry, 0, len(entries))
	for _, e := range entries {
		info, err := e.Info()
		if err != nil {
			continue
		}
		full := filepath.Join(absDir, e.Name())
		rel, _ := filepath.Rel(absRoot, full)
		rel = filepath.ToSlash(rel)

		ext := strings.ToLower(filepath.Ext(e.Name()))
		editable := !e.IsDir() && editableExts[ext] && info.Size() <= maxEditableSize

		out = append(out, model.FileEntry{
			Name:        e.Name(),
			RelPath:     rel,
			IsDir:       e.IsDir(),
			Size:        info.Size(),
			SizeDisplay: formatSize(info.Size()),
			ModifiedAt:  info.ModTime().Format("2006-01-02 15:04"),
			Editable:    editable,
		})
	}

	sort.Slice(out, func(i, j int) bool {
		if out[i].IsDir != out[j].IsDir {
			return out[i].IsDir
		}
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out, nil
}

// ReadTextFile reads a text/config/log file inside serverDir (max 2 MB; large .log files return the tail 256 KB).
func ReadTextFile(serverDir, relPath string) (string, error) {
	absFile, err := ResolveSafePath(serverDir, relPath)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(absFile)
	if err != nil {
		return "", err
	}
	if info.IsDir() {
		return "", errors.New("la ruta es una carpeta, no un archivo")
	}

	ext := strings.ToLower(filepath.Ext(absFile))
	if !editableExts[ext] {
		return "", errors.New("este tipo de archivo es binario o no editable como texto")
	}

	if info.Size() > maxEditableSize {
		if ext == ".log" || ext == ".txt" {
			f, err := os.Open(absFile)
			if err != nil {
				return "", err
			}
			defer f.Close()
			const tailBytes = 256 * 1024
			_, _ = f.Seek(info.Size()-tailBytes, 0)
			buf := make([]byte, tailBytes)
			n, _ := f.Read(buf)
			return "[... archivo grande: mostrando los últimos 256 KB ...]\n" + string(buf[:n]), nil
		}
		return "", errors.New("el archivo supera el límite de 2 MB para edición integrada")
	}

	raw, err := os.ReadFile(absFile)
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

// WriteTextFile atomically saves an edited config file inside serverDir.
func WriteTextFile(serverDir, relPath, content string) error {
	absFile, err := ResolveSafePath(serverDir, relPath)
	if err != nil {
		return err
	}
	ext := strings.ToLower(filepath.Ext(absFile))
	if !editableExts[ext] || ext == ".log" {
		return errors.New("este archivo es de solo lectura o no editable")
	}
	if len(content) > maxEditableSize {
		return errors.New("el contenido excede el tamaño máximo permitido (2 MB)")
	}
	tmp := absFile + ".tmp"
	if err := os.WriteFile(tmp, []byte(content), 0o644); err != nil {
		return err
	}
	_ = os.Remove(absFile)
	return os.Rename(tmp, absFile)
}

func formatSize(size int64) string {
	switch {
	case size >= 1024*1024:
		return fmt.Sprintf("%.1f MB", float64(size)/(1024*1024))
	case size >= 1024:
		return fmt.Sprintf("%.1f KB", float64(size)/1024)
	default:
		return fmt.Sprintf("%d B", size)
	}
}
