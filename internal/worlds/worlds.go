package worlds

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/image/draw"

	"minecraft-server-manager/internal/model"
	"minecraft-server-manager/internal/serverfiles"
)

// GetSummary computes disk sizes for world dimensions, backups, total folder, and reads server-icon.png if present.
func GetSummary(serverDir string) model.WorldSummary {
	props, _ := serverfiles.LoadProperties(serverDir)
	levelName := strings.TrimSpace(props["level-name"])
	if levelName == "" {
		levelName = "world"
	}

	owPath := filepath.Join(serverDir, levelName)
	netherPath := resolveDimensionPath(serverDir, levelName, "nether")
	endPath := resolveDimensionPath(serverDir, levelName, "end")
	bakPath := filepath.Join(serverDir, "backups")

	sum := model.WorldSummary{
		LevelName:    levelName,
		HasOverworld: dirExists(owPath),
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
	levelName := strings.TrimSpace(props["level-name"])
	if levelName == "" {
		levelName = "world"
	}

	target := resolveDimensionPath(serverDir, levelName, dim)
	if target == "" || !dirExists(target) {
		return fmt.Errorf("la dimensión %s aún no existe en este servidor", dim)
	}
	return os.RemoveAll(target)
}

// SetServerIcon reads any PNG/JPG/GIF image, center-crops it to square, resizes to 64x64 using CatmullRom,
// and writes server-icon.png in serverDir. Returns the base64 data URL.
func SetServerIcon(serverDir, sourceImagePath string) (string, error) {
	f, err := os.Open(sourceImagePath)
	if err != nil {
		return "", fmt.Errorf("no se pudo abrir la imagen: %w", err)
	}
	defer f.Close()

	srcImg, _, err := image.Decode(f)
	if err != nil {
		return "", fmt.Errorf("formato de imagen no soportado (usa PNG o JPG): %w", err)
	}

	bounds := srcImg.Bounds()
	w, h := bounds.Dx(), bounds.Dy()
	side := w
	if h < side {
		side = h
	}
	cropX := bounds.Min.X + (w-side)/2
	cropY := bounds.Min.Y + (h-side)/2
	cropRect := image.Rect(cropX, cropY, cropX+side, cropY+side)

	dst := image.NewRGBA(image.Rect(0, 0, 64, 64))
	draw.CatmullRom.Scale(dst, dst.Bounds(), srcImg, cropRect, draw.Over, nil)

	var buf bytes.Buffer
	if err := png.Encode(&buf, dst); err != nil {
		return "", err
	}

	outPath := filepath.Join(serverDir, "server-icon.png")
	if err := os.WriteFile(outPath, buf.Bytes(), 0o644); err != nil {
		return "", err
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes()), nil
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
		return copyFile(path, target)
	})
}

func resolveDimensionPath(serverDir, levelName, dim string) string {
	if dim == "nether" {
		// Paper/Purpur split into world_nether; Vanilla/Fabric/Forge store inside world/DIM-1
		split := filepath.Join(serverDir, levelName+"_nether")
		if dirExists(split) {
			return split
		}
		nested := filepath.Join(serverDir, levelName, "DIM-1")
		if dirExists(nested) {
			return nested
		}
		return ""
	}
	split := filepath.Join(serverDir, levelName+"_the_end")
	if dirExists(split) {
		return split
	}
	nested := filepath.Join(serverDir, levelName, "DIM1")
	if dirExists(nested) {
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
