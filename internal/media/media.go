package media

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"golang.org/x/image/draw"
)

const (
	maxUploadBytes = 15 * 1024 * 1024 // 15 MB safety cap
	maxImageDim    = 8192
	maxImagePixels = 40_000_000
)

var (
	safeFileRe = regexp.MustCompile(`^[a-zA-Z0-9_-]+\.(jpg|png)$`)
	safeIDRe   = regexp.MustCompile(`[^a-zA-Z0-9_-]+`)
)

// Store manages resized local customization images inside a user-scoped media directory.
type Store struct {
	dir string
}

// DefaultMediaDir returns %APPDATA%/MinecraftServerManager/media.
func DefaultMediaDir() (string, error) {
	cfgDir, err := os.UserConfigDir()
	if err != nil {
		home, herr := os.UserHomeDir()
		if herr != nil {
			return "", err
		}
		cfgDir = filepath.Join(home, ".config")
	}
	return filepath.Join(cfgDir, "MinecraftServerManager", "media"), nil
}

// NewStore creates a media Store rooted at dir.
func NewStore(dir string) *Store {
	return &Store{dir: dir}
}

func (s *Store) ensureDir() error {
	return os.MkdirAll(s.dir, 0o700)
}

func decodeLocalImage(srcPath string) (image.Image, error) {
	info, err := os.Stat(srcPath)
	if err != nil {
		return nil, fmt.Errorf("no se pudo abrir la imagen: %w", err)
	}
	if info.IsDir() {
		return nil, errors.New("la ruta seleccionada es una carpeta")
	}
	if info.Size() > maxUploadBytes {
		return nil, errors.New("la imagen supera el límite de 15 MB")
	}
	f, err := os.Open(srcPath)
	if err != nil {
		return nil, fmt.Errorf("no se pudo abrir la imagen: %w", err)
	}
	defer f.Close()

	cfg, _, err := image.DecodeConfig(io.LimitReader(f, maxUploadBytes+1))
	if err != nil {
		return nil, fmt.Errorf("formato de imagen no soportado (usa PNG, JPG o GIF): %w", err)
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > maxImageDim || cfg.Height > maxImageDim || int64(cfg.Width)*int64(cfg.Height) > maxImagePixels {
		return nil, fmt.Errorf("dimensiones de imagen fuera de los límites seguros (%dx%d)", cfg.Width, cfg.Height)
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return nil, fmt.Errorf("no se pudo leer la imagen: %w", err)
	}

	img, _, err := image.Decode(io.LimitReader(f, maxUploadBytes))
	if err != nil {
		return nil, fmt.Errorf("formato de imagen no soportado (usa PNG, JPG o GIF): %w", err)
	}
	if img.Bounds().Dx() <= 0 || img.Bounds().Dy() <= 0 {
		return nil, errors.New("imagen vacía o sin píxeles válidos")
	}
	return img, nil
}

// SaveWallpaper scales an uploaded image to at most 1600px wide and stores it as an optimized JPEG.
func (s *Store) SaveWallpaper(srcPath string) (fileName string, dataURL string, err error) {
	srcImg, err := decodeLocalImage(srcPath)
	if err != nil {
		return "", "", err
	}
	if err := s.ensureDir(); err != nil {
		return "", "", err
	}

	b := srcImg.Bounds()
	w, h := b.Dx(), b.Dy()
	const maxW, maxH = 1600, 1000
	dstW, dstH := w, h
	if dstW > maxW {
		dstH = dstH * maxW / dstW
		dstW = maxW
	}
	if dstH > maxH {
		dstW = dstW * maxH / dstH
		dstH = maxH
	}
	if dstW < 1 {
		dstW = 1
	}
	if dstH < 1 {
		dstH = 1
	}

	dst := image.NewRGBA(image.Rect(0, 0, dstW, dstH))
	draw.CatmullRom.Scale(dst, dst.Bounds(), srcImg, b, draw.Over, nil)

	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, dst, &jpeg.Options{Quality: 84}); err != nil {
		return "", "", err
	}

	// Clean up previous wallpaper files to prevent disk buildup
	if entries, rerr := os.ReadDir(s.dir); rerr == nil {
		for _, e := range entries {
			if !e.IsDir() && strings.HasPrefix(e.Name(), "wallpaper_") && strings.HasSuffix(e.Name(), ".jpg") {
				_ = os.Remove(filepath.Join(s.dir, e.Name()))
			}
		}
	}

	fileName = fmt.Sprintf("wallpaper_%d.jpg", time.Now().Unix())
	outPath := filepath.Join(s.dir, fileName)
	if err := os.WriteFile(outPath, buf.Bytes(), 0o600); err != nil {
		return "", "", err
	}
	return fileName, "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(buf.Bytes()), nil
}

// SaveServerIcon center-crops an image to a 128x128 PNG for a server profile icon.
func (s *Store) SaveServerIcon(serverID, srcPath string) (fileName string, dataURL string, err error) {
	srcImg, err := decodeLocalImage(srcPath)
	if err != nil {
		return "", "", err
	}
	if err := s.ensureDir(); err != nil {
		return "", "", err
	}

	b := srcImg.Bounds()
	w, h := b.Dx(), b.Dy()
	side := w
	if h < side {
		side = h
	}
	cropX := b.Min.X + (w-side)/2
	cropY := b.Min.Y + (h-side)/2
	cropRect := image.Rect(cropX, cropY, cropX+side, cropY+side)

	dst := image.NewRGBA(image.Rect(0, 0, 128, 128))
	draw.CatmullRom.Scale(dst, dst.Bounds(), srcImg, cropRect, draw.Over, nil)

	var buf bytes.Buffer
	if err := png.Encode(&buf, dst); err != nil {
		return "", "", err
	}

	cleanID := sanitizeID(serverID)
	fileName = fmt.Sprintf("srv_%s_icon.png", cleanID)
	outPath := filepath.Join(s.dir, fileName)
	if err := os.WriteFile(outPath, buf.Bytes(), 0o600); err != nil {
		return "", "", err
	}
	return fileName, "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes()), nil
}

// SaveServerBanner center-crops an image to a 720x225 (16:5) JPEG banner for server cards.
func (s *Store) SaveServerBanner(serverID, srcPath string) (fileName string, dataURL string, err error) {
	srcImg, err := decodeLocalImage(srcPath)
	if err != nil {
		return "", "", err
	}
	if err := s.ensureDir(); err != nil {
		return "", "", err
	}

	const targetW, targetH = 720, 225
	targetRatio := float64(targetW) / float64(targetH)
	b := srcImg.Bounds()
	w, h := b.Dx(), b.Dy()
	srcRatio := float64(w) / float64(h)

	var cropRect image.Rectangle
	if srcRatio > targetRatio {
		cropW := int(float64(h) * targetRatio)
		if cropW < 1 {
			cropW = 1
		}
		if cropW > w {
			cropW = w
		}
		cropX := b.Min.X + (w-cropW)/2
		cropRect = image.Rect(cropX, b.Min.Y, cropX+cropW, b.Max.Y)
	} else {
		cropH := int(float64(w) / targetRatio)
		if cropH < 1 {
			cropH = 1
		}
		if cropH > h {
			cropH = h
		}
		cropY := b.Min.Y + (h-cropH)/2
		cropRect = image.Rect(b.Min.X, cropY, b.Max.X, cropY+cropH)
	}

	dst := image.NewRGBA(image.Rect(0, 0, targetW, targetH))
	draw.CatmullRom.Scale(dst, dst.Bounds(), srcImg, cropRect, draw.Over, nil)

	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, dst, &jpeg.Options{Quality: 84}); err != nil {
		return "", "", err
	}

	cleanID := sanitizeID(serverID)
	fileName = fmt.Sprintf("srv_%s_banner.jpg", cleanID)
	outPath := filepath.Join(s.dir, fileName)
	if err := os.WriteFile(outPath, buf.Bytes(), 0o600); err != nil {
		return "", "", err
	}
	return fileName, "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(buf.Bytes()), nil
}

// LoadDataURL safely reads a stored media file by validated filename and returns its data URL.
func (s *Store) LoadDataURL(fileName string) (string, error) {
	if !IsValidFileName(fileName) {
		return "", errors.New("nombre de archivo multimedia no válido")
	}
	raw, err := os.ReadFile(filepath.Join(s.dir, fileName))
	if err != nil {
		return "", err
	}
	mime := "image/jpeg"
	if strings.HasSuffix(fileName, ".png") {
		mime = "image/png"
	}
	return fmt.Sprintf("data:%s;base64,%s", mime, base64.StdEncoding.EncodeToString(raw)), nil
}

// ListAllDataURLs loads every valid stored customization image into a filename -> dataURL map.
func (s *Store) ListAllDataURLs() map[string]string {
	out := make(map[string]string)
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return out
	}
	for _, e := range entries {
		if e.IsDir() || !IsValidFileName(e.Name()) {
			continue
		}
		if url, err := s.LoadDataURL(e.Name()); err == nil {
			out[e.Name()] = url
		}
	}
	return out
}

// Delete removes a stored customization image safely.
func (s *Store) Delete(fileName string) {
	if !IsValidFileName(fileName) {
		return
	}
	_ = os.Remove(filepath.Join(s.dir, fileName))
}

// IsValidFileName ensures no path traversal or unexpected extensions.
func IsValidFileName(fileName string) bool {
	return safeFileRe.MatchString(fileName)
}

func sanitizeID(id string) string {
	clean := safeIDRe.ReplaceAllString(strings.TrimSpace(id), "")
	if clean == "" {
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}
	if len(clean) > 32 {
		clean = clean[:32]
	}
	return clean
}
