package files

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/model"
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

func sameSubpath(root, target string) bool {
	sep := string(os.PathSeparator)
	if runtime.GOOS == "windows" {
		rl := strings.ToLower(root)
		tl := strings.ToLower(target)
		return tl == rl || strings.HasPrefix(tl, rl+sep)
	}
	return target == root || strings.HasPrefix(target, root+sep)
}

// ResolveSafePath resolves relPath strictly inside serverDir, blocking path traversal and symlink escapes
// even when intermediate or leaf paths do not exist yet.
func ResolveSafePath(serverDir, relPath string) (string, error) {
	absRoot, err := filepath.Abs(serverDir)
	if err != nil {
		return "", err
	}
	cleanRel := filepath.FromSlash(strings.TrimPrefix(strings.TrimSpace(relPath), "/"))
	if strings.Contains(cleanRel, "..") || strings.Contains(cleanRel, "\x00") {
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

	if !sameSubpath(absRoot, absTarget) {
		return "", errors.New("acceso denegado fuera de la carpeta del servidor")
	}

	realRoot, err := filepath.EvalSymlinks(absRoot)
	if err != nil {
		return "", fmt.Errorf("no se pudo verificar la carpeta del servidor: %w", err)
	}

	// Walk up to deepest existing ancestor and verify its resolved real path stays strictly inside realRoot.
	cur := absTarget
	for {
		if _, lerr := os.Lstat(cur); lerr == nil {
			realCur, rerr := filepath.EvalSymlinks(cur)
			if rerr != nil {
				return "", fmt.Errorf("no se pudo resolver enlace simbólico: %w", rerr)
			}
			if !sameSubpath(realRoot, realCur) {
				return "", errors.New("enlace simbólico fuera de la carpeta del servidor bloqueado")
			}
			break
		} else if !errors.Is(lerr, os.ErrNotExist) {
			return "", lerr
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return "", errors.New("acceso denegado fuera de la carpeta del servidor")
		}
		cur = parent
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
	tmpFile, err := os.CreateTemp(filepath.Dir(absFile), ".cd-edit-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmpFile.Name()
	if _, werr := tmpFile.WriteString(content); werr != nil {
		_ = tmpFile.Close()
		_ = os.Remove(tmpPath)
		return werr
	}
	if cerr := tmpFile.Close(); cerr != nil {
		_ = os.Remove(tmpPath)
		return cerr
	}
	_ = os.Remove(absFile)
	if err := os.Rename(tmpPath, absFile); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	return nil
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
