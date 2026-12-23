package worlds

import (
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/media"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/model"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/serverfiles"
)

func validateLevelName(raw string) (string, error) {
	name := strings.TrimSpace(raw)
	if name == "" || name == "." || name == ".." {
		return "", errors.New("level-name inválido")
	}
	if strings.ContainsAny(name, `/\:`+"\x00") || filepath.Base(name) != name {
		return "", errors.New("level-name contiene caracteres o separadores de ruta no permitidos")
	}
	return name, nil
}

func resolveContainedDir(serverDir string, segments ...string) (string, bool) {
	absRoot, err := filepath.Abs(serverDir)
	if err != nil {
		return "", false
	}
	realRoot, err := filepath.EvalSymlinks(absRoot)
	if err != nil {
		return "", false
	}
	cand := absRoot
	for _, s := range segments {
		if s == "" || s == "." || s == ".." || strings.ContainsAny(s, `/\:`+"\x00") {
			return "", false
		}
		cand = filepath.Join(cand, s)
	}
	realCand, err := filepath.EvalSymlinks(cand)
	if err != nil {
		return "", false
	}
	sep := string(os.PathSeparator)
	if runtime.GOOS == "windows" {
		if !strings.HasPrefix(strings.ToLower(realCand), strings.ToLower(realRoot)+sep) {
			return "", false
		}
	} else {
		if !strings.HasPrefix(realCand, realRoot+sep) {
			return "", false
		}
	}
	return realCand, true
}

// GetSummary computes disk sizes for world dimensions, backups, total folder, and reads server-icon.png if present.
func GetSummary(serverDir string) model.WorldSummary {
	props, _ := serverfiles.LoadProperties(serverDir)
	levelName, err := validateLevelName(props["level-name"])
	if err != nil {
		levelName = "world"
	}

	owPath, _ := resolveContainedDir(serverDir, levelName)
	netherPath := resolveDimensionPath(serverDir, levelName, "nether")
	endPath := resolveDimensionPath(serverDir, levelName, "end")
	bakPath, _ := resolveContainedDir(serverDir, "backups")

	sum := model.WorldSummary{
		LevelName:    levelName,
		HasOverworld: owPath != "" && dirExists(owPath),
		HasNether:    netherPath != "" && dirExists(netherPath),
		HasEnd:       endPath != "" && dirExists(endPath),
		OverworldMB:  bytesToMB(dirSize(owPath)),
		NetherMB:     bytesToMB(dirSize(netherPath)),
		EndMB:        bytesToMB(dirSize(endPath)),
		BackupsMB:    bytesToMB(dirSize(bakPath)),
		TotalMB:      bytesToMB(dirSize(serverDir)),
	}

	iconPath := filepath.Join(serverDir, "server-icon.png")
	if raw, err := os.ReadFile(iconPath); err == nil && len(raw) > 0 && len(raw) <= 512*1024 {
		sum.IconDataURL = "data:image/png;base64," + base64.StdEncoding.EncodeToString(raw)
	}
	return sum
}

// ResetDimension deletes Nether or End dimension folders so Minecraft regenerates them cleanly on next start.
func ResetDimension(serverDir, dimension string, serverRunning bool) error {
	if serverRunning {
		return errors.New("detén el servidor antes de reiniciar una dimensión")
	}
	dim := strings.ToLower(strings.TrimSpace(dimension))
	if dim != "nether" && dim != "end" {
		return errors.New("dimensión no válida (usa 'nether' o 'end')")
	}
	props, _ := serverfiles.LoadProperties(serverDir)
	rawLevel := strings.TrimSpace(props["level-name"])
	levelName := "world"
	if rawLevel != "" {
		valid, err := validateLevelName(rawLevel)
		if err != nil {
			return fmt.Errorf("configuración insegura en level-name: %w", err)
		}
		levelName = valid
	}

	target := resolveDimensionPath(serverDir, levelName, dim)
	if target == "" || !dirExists(target) {
		return fmt.Errorf("la dimensión %s aún no existe en este servidor", dim)
	}
	return os.RemoveAll(target)
}

// SetServerIcon reads any PNG/JPG/GIF image (bounded by file size & pixel dimensions), center-crops it to square,
// resizes to 64x64 using CatmullRom, and writes server-icon.png in serverDir. Returns the base64 data URL.
// SetServerIconTransformed converts an image (PNG, JPG, WebP, GIF) with optional rotation/flip into an exact 64x64 server-icon.png.
func SetServerIconTransformed(serverDir, sourceImagePath, fitMode string, pixelArt bool, rotateDeg int, flipH, flipV bool) (string, error) {
	pngBytes, _, _, _, err := media.ConvertImageToSquarePNGTransformed(sourceImagePath, 64, fitMode, pixelArt, rotateDeg, flipH, flipV)
	if err != nil {
		return "", err
	}
	outPath := filepath.Join(serverDir, "server-icon.png")
	if err := os.WriteFile(outPath, pngBytes, 0o644); err != nil {
		return "", err
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(pngBytes), nil
}

// SetServerIconWithOptions converts an image (PNG, JPG, WebP, GIF) into an exact 64x64 server-icon.png.
func SetServerIconWithOptions(serverDir, sourceImagePath, fitMode string, pixelArt bool) (string, error) {
	return SetServerIconTransformed(serverDir, sourceImagePath, fitMode, pixelArt, 0, false, false)
}

// SetServerIcon converts any image into an exact 64x64 PNG saved at <serverDir>/server-icon.png.
func SetServerIcon(serverDir, sourceImagePath string) (string, error) {
	return SetServerIconWithOptions(serverDir, sourceImagePath, "cover", false)
}

// ClearServerIcon removes server-icon.png from the server folder if present.
func ClearServerIcon(serverDir string) error {
	err := os.Remove(filepath.Join(serverDir, "server-icon.png"))
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// CloneDirectory copies a server folder to destDir (optionally skipping backups/ and session.lock).
func CloneDirectory(srcDir, destDir string, includeBackups bool) error {
	absSrc, err := filepath.Abs(srcDir)
	if err != nil {
		return err
	}
	absDst, err := filepath.Abs(destDir)
	if err != nil {
		return err
	}
	if strings.EqualFold(absSrc, absDst) || strings.HasPrefix(strings.ToLower(absDst), strings.ToLower(absSrc)+string(os.PathSeparator)) {
		return errors.New("la carpeta destino no puede estar dentro del servidor original")
	}
	if err := os.MkdirAll(absDst, 0o755); err != nil {
		return err
	}

	return filepath.WalkDir(absSrc, func(path string, d os.DirEntry, werr error) error {
		if werr != nil {
			return nil
		}
		// Never dereference symlinks or copy non-regular files.
		if d.Type()&os.ModeSymlink != 0 {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		rel, err := filepath.Rel(absSrc, path)
		if err != nil || rel == "." {
			return nil
		}
		top := strings.Split(filepath.ToSlash(rel), "/")[0]
		if !includeBackups && strings.EqualFold(top, "backups") {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.IsDir() && strings.EqualFold(d.Name(), "session.lock") {
			return nil
		}

		target := filepath.Join(absDst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		if !d.Type().IsRegular() {
			return nil
		}
		return copyFile(path, target)
	})
}

func resolveDimensionPath(serverDir, levelName, dim string) string {
	if _, err := validateLevelName(levelName); err != nil {
		return ""
	}
	if dim == "nether" {
		// Paper/Purpur split into world_nether; Vanilla/Fabric/Forge store inside world/DIM-1
		if split, ok := resolveContainedDir(serverDir, levelName+"_nether"); ok && dirExists(split) {
			return split
		}
		if nested, ok := resolveContainedDir(serverDir, levelName, "DIM-1"); ok && dirExists(nested) {
			return nested
		}
		return ""
	}
	if split, ok := resolveContainedDir(serverDir, levelName+"_the_end"); ok && dirExists(split) {
		return split
	}
	if nested, ok := resolveContainedDir(serverDir, levelName, "DIM1"); ok && dirExists(nested) {
		return nested
	}
	return ""
}

func dirExists(p string) bool {
	if p == "" {
		return false
	}
	info, err := os.Stat(p)
	return err == nil && info.IsDir()
}

func dirSize(root string) int64 {
	if !dirExists(root) {
		return 0
	}
	var total int64
	_ = filepath.WalkDir(root, func(_ string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if info, ierr := d.Info(); ierr == nil {
			total += info.Size()
		}
		return nil
	})
	return total
}

func bytesToMB(b int64) float64 {
	return float64(b) / (1024 * 1024)
}

func copyFile(src, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(out, in)
	closeErr := out.Close()
	if copyErr != nil {
		return copyErr
	}
	return closeErr
}
