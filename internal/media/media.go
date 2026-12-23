package media

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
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
	_ "golang.org/x/image/webp"

	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/model"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/paths"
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

// DefaultMediaDir returns the platform config path for custom media.
func DefaultMediaDir() (string, error) {
	dir, err := paths.AppConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "media"), nil
}

// NewStore creates a media Store rooted at dir.
func NewStore(dir string) *Store {
	return &Store{dir: dir}
}

func (s *Store) ensureDir() error {
	return os.MkdirAll(s.dir, 0o700)
}

func readJPEGExifOrientation(path string) int {
	f, err := os.Open(path)
	if err != nil {
		return 1
	}
	defer f.Close()

	// EXIF APP1 is normally within the first 256 KB of a JPEG.
	buf := make([]byte, 256*1024)
	n, _ := io.ReadFull(f, buf)
	data := buf[:n]
	if len(data) < 4 || data[0] != 0xFF || data[1] != 0xD8 {
		return 1
	}

	pos := 2
	for pos+4 <= len(data) {
		if data[pos] != 0xFF {
			break
		}
		for pos < len(data) && data[pos] == 0xFF {
			pos++
		}
		if pos >= len(data) {
			break
		}
		marker := data[pos]
		pos++
		if marker == 0xD9 || marker == 0xDA { // EOI / SOS
			break
		}
		if marker == 0x01 || (marker >= 0xD0 && marker <= 0xD7) { // standalone markers
			continue
		}
		if pos+2 > len(data) {
			break
		}
		segLen := int(binary.BigEndian.Uint16(data[pos : pos+2]))
		if segLen < 2 || pos+segLen > len(data) {
			break
		}
		seg := data[pos+2 : pos+segLen]
		pos += segLen

		if marker == 0xE1 && len(seg) >= 14 && string(seg[:6]) == "Exif\x00\x00" {
			tiff := seg[6:]
			var bo binary.ByteOrder
			if string(tiff[:2]) == "II" {
				bo = binary.LittleEndian
			} else if string(tiff[:2]) == "MM" {
				bo = binary.BigEndian
			} else {
				return 1
			}
			if bo.Uint16(tiff[2:4]) != 42 {
				return 1
			}
			ifdOff := int(bo.Uint32(tiff[4:8]))
			if ifdOff < 0 || ifdOff+2 > len(tiff) {
				return 1
			}
			count := int(bo.Uint16(tiff[ifdOff : ifdOff+2]))
			entPos := ifdOff + 2
			for i := 0; i < count && entPos+12 <= len(tiff); i++ {
				tag := bo.Uint16(tiff[entPos : entPos+2])
				fieldType := bo.Uint16(tiff[entPos+2 : entPos+4])
				numVals := bo.Uint32(tiff[entPos+4 : entPos+8])
				if tag == 0x0112 && fieldType == 3 && numVals >= 1 {
					orient := int(bo.Uint16(tiff[entPos+8 : entPos+10]))
					if orient >= 1 && orient <= 8 {
						return orient
					}
					return 1
				}
				entPos += 12
			}
			return 1
		}
	}
	return 1
}

// applyImageTransform applies clockwise rotation (0, 90, 180, 270 deg) followed by optional horizontal/vertical flip.
func applyImageTransform(src image.Image, rotateDeg int, flipH, flipV bool) image.Image {
	rot := (((rotateDeg % 360) + 360) % 360 / 90) * 90
	if rot == 0 && !flipH && !flipV {
		return src
	}
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	dstW, dstH := w, h
	if rot == 90 || rot == 270 {
		dstW, dstH = h, w
	}
	dst := image.NewRGBA(image.Rect(0, 0, dstW, dstH))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			var dx, dy int
			switch rot {
			case 90:
				dx, dy = h-1-y, x
			case 180:
				dx, dy = w-1-x, h-1-y
			case 270:
				dx, dy = y, w-1-x
			default:
				dx, dy = x, y
			}
			if flipH {
				dx = dstW - 1 - dx
			}
			if flipV {
				dy = dstH - 1 - dy
			}
			dst.Set(dx, dy, src.At(b.Min.X+x, b.Min.Y+y))
		}
	}
	return dst
}

func applyExifOrientation(src image.Image, orient int) image.Image {
	switch orient {
	case 2:
		return applyImageTransform(src, 0, true, false)
	case 3:
		return applyImageTransform(src, 180, false, false)
	case 4:
		return applyImageTransform(src, 0, false, true)
	case 5:
		return applyImageTransform(src, 90, true, false)
	case 6:
		return applyImageTransform(src, 90, false, false)
	case 7:
		return applyImageTransform(src, 270, true, false)
	case 8:
		return applyImageTransform(src, 270, false, false)
	default:
		return src
	}
}

func decodeLocalImageWithMeta(srcPath string) (image.Image, string, error) {
	info, err := os.Stat(srcPath)
	if err != nil {
		return nil, "", fmt.Errorf("no se pudo abrir la imagen: %w", err)
	}
	if info.IsDir() {
		return nil, "", errors.New("la ruta seleccionada es una carpeta")
	}
	if info.Size() > maxUploadBytes {
		return nil, "", errors.New("la imagen supera el límite de 15 MB")
	}
	f, err := os.Open(srcPath)
	if err != nil {
		return nil, "", fmt.Errorf("no se pudo abrir la imagen: %w", err)
	}
	defer f.Close()

	cfg, format, err := image.DecodeConfig(io.LimitReader(f, maxUploadBytes+1))
	if err != nil {
		return nil, "", fmt.Errorf("formato de imagen no soportado (usa PNG, JPG, WebP o GIF): %w", err)
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > maxImageDim || cfg.Height > maxImageDim || int64(cfg.Width)*int64(cfg.Height) > maxImagePixels {
		return nil, "", fmt.Errorf("dimensiones de imagen fuera de los límites seguros (%dx%d)", cfg.Width, cfg.Height)
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return nil, "", fmt.Errorf("no se pudo leer la imagen: %w", err)
	}

	img, _, err := image.Decode(io.LimitReader(f, maxUploadBytes))
	if err != nil {
		return nil, "", fmt.Errorf("formato de imagen no soportado (usa PNG, JPG, WebP o GIF): %w", err)
	}
	if img.Bounds().Dx() <= 0 || img.Bounds().Dy() <= 0 {
		return nil, "", errors.New("imagen vacía o sin píxeles válidos")
	}
	fmtLower := strings.ToLower(format)
	if fmtLower == "jpeg" {
		if orient := readJPEGExifOrientation(srcPath); orient > 1 {
			img = applyExifOrientation(img, orient)
		}
	}
	return img, fmtLower, nil
}

func decodeLocalImage(srcPath string) (image.Image, error) {
	img, _, err := decodeLocalImageWithMeta(srcPath)
	return img, err
}

// InspectImage reads image dimensions, format, and byte size safely without decoding the full bitmap.
func InspectImage(srcPath string) (model.IconInspectResult, error) {
	info, err := os.Stat(srcPath)
	if err != nil {
		return model.IconInspectResult{}, fmt.Errorf("no se pudo abrir la imagen: %w", err)
	}
	if info.IsDir() {
		return model.IconInspectResult{}, errors.New("la ruta seleccionada es una carpeta")
	}
	if info.Size() > maxUploadBytes {
		return model.IconInspectResult{}, errors.New("la imagen supera el límite de 15 MB")
	}
	f, err := os.Open(srcPath)
	if err != nil {
		return model.IconInspectResult{}, fmt.Errorf("no se pudo abrir la imagen: %w", err)
	}
	defer f.Close()

	cfg, format, err := image.DecodeConfig(io.LimitReader(f, maxUploadBytes+1))
	if err != nil {
		return model.IconInspectResult{}, fmt.Errorf("formato de imagen no soportado (usa PNG, JPG, WebP o GIF): %w", err)
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > maxImageDim || cfg.Height > maxImageDim || int64(cfg.Width)*int64(cfg.Height) > maxImagePixels {
		return model.IconInspectResult{}, fmt.Errorf("dimensiones de imagen fuera de los límites seguros (%dx%d)", cfg.Width, cfg.Height)
	}
	w, h := cfg.Width, cfg.Height
	if strings.EqualFold(format, "jpeg") {
		orient := readJPEGExifOrientation(srcPath)
		if orient >= 5 && orient <= 8 {
			w, h = h, w
		}
	}
	return model.IconInspectResult{
		Path:      srcPath,
		FileName:  filepath.Base(srcPath),
		Width:     w,
		Height:    h,
		Format:    strings.ToUpper(format),
		SizeBytes: info.Size(),
	}, nil
}

// ConvertImageToSquarePNGTransformed converts a PNG, JPG, WebP, or GIF (first frame) into an exact square PNG
// with optional clockwise rotation (multiples of 90 deg) and horizontal/vertical flip applied before framing.
// fitMode: "cover" center-crops to fill the square; "contain" fits proportionally with transparent margins.
// pixelArt: true uses NearestNeighbor for crisp Minecraft icons/sprites; false uses CatmullRom.
func ConvertImageToSquarePNGTransformed(srcPath string, targetSize int, fitMode string, pixelArt bool, rotateDeg int, flipH, flipV bool) ([]byte, int, int, string, error) {
	if targetSize < 16 || targetSize > 512 {
		targetSize = 64
	}
	srcImg, format, err := decodeLocalImageWithMeta(srcPath)
	if err != nil {
		return nil, 0, 0, "", err
	}
	srcImg = applyImageTransform(srcImg, rotateDeg, flipH, flipV)
	b := srcImg.Bounds()
	w, h := b.Dx(), b.Dy()
	dst := image.NewRGBA(image.Rect(0, 0, targetSize, targetSize))

	var scaler draw.Interpolator = draw.CatmullRom
	if pixelArt {
		scaler = draw.NearestNeighbor
	}

	if strings.EqualFold(strings.TrimSpace(fitMode), "contain") {
		dstW, dstH := targetSize, targetSize
		if w > h {
			dstH = h * targetSize / w
			if dstH < 1 {
				dstH = 1
			}
		} else if h > w {
			dstW = w * targetSize / h
			if dstW < 1 {
				dstW = 1
			}
		}
		offX := (targetSize - dstW) / 2
		offY := (targetSize - dstH) / 2
		dstRect := image.Rect(offX, offY, offX+dstW, offY+dstH)
		scaler.Scale(dst, dstRect, srcImg, b, draw.Over, nil)
	} else {
		side := w
		if h < side {
			side = h
		}
		cropX := b.Min.X + (w-side)/2
		cropY := b.Min.Y + (h-side)/2
		cropRect := image.Rect(cropX, cropY, cropX+side, cropY+side)
		scaler.Scale(dst, dst.Bounds(), srcImg, cropRect, draw.Over, nil)
	}

	var buf bytes.Buffer
	if err := png.Encode(&buf, dst); err != nil {
		return nil, 0, 0, "", err
	}
	return buf.Bytes(), w, h, format, nil
}

// ConvertImageToSquarePNG converts a PNG, JPG, WebP, or GIF (first frame) into an exact square PNG.
func ConvertImageToSquarePNG(srcPath string, targetSize int, fitMode string, pixelArt bool) ([]byte, int, int, string, error) {
	return ConvertImageToSquarePNGTransformed(srcPath, targetSize, fitMode, pixelArt, 0, false, false)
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

// SaveServerIconTransformed converts an image with optional rotation/flip into a 256x256 HD PNG icon.
func (s *Store) SaveServerIconTransformed(serverID, srcPath, fitMode string, pixelArt bool, rotateDeg int, flipH, flipV bool) (fileName string, dataURL string, err error) {
	pngBytes, _, _, _, err := ConvertImageToSquarePNGTransformed(srcPath, 256, fitMode, pixelArt, rotateDeg, flipH, flipV)
	if err != nil {
		return "", "", err
	}
	if err := s.ensureDir(); err != nil {
		return "", "", err
	}

	cleanID := sanitizeID(serverID)
	fileName = fmt.Sprintf("srv_%s_icon.png", cleanID)
	outPath := filepath.Join(s.dir, fileName)
	if err := os.WriteFile(outPath, pngBytes, 0o600); err != nil {
		return "", "", err
	}
	return fileName, "data:image/png;base64," + base64.StdEncoding.EncodeToString(pngBytes), nil
}

// SaveServerIconWithOptions converts an image to a 256x256 HD PNG for a CraftDeck server profile icon.
func (s *Store) SaveServerIconWithOptions(serverID, srcPath, fitMode string, pixelArt bool) (fileName string, dataURL string, err error) {
	return s.SaveServerIconTransformed(serverID, srcPath, fitMode, pixelArt, 0, false, false)
}

// SaveServerIcon center-crops an image to a 256x256 PNG for a server profile icon.
func (s *Store) SaveServerIcon(serverID, srcPath string) (fileName string, dataURL string, err error) {
	return s.SaveServerIconWithOptions(serverID, srcPath, "cover", false)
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
