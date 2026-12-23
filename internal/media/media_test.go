package media

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func createTestPNG(t *testing.T, dir string, w, h int) string {
	t.Helper()
	p := filepath.Join(dir, "sample.png")
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{R: 34, G: 197, B: 94, A: 255})
		}
	}
	f, err := os.Create(p)
	if err != nil {
		t.Fatalf("create sample png: %v", err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}
	return p
}

func TestSaveWallpaperIconBannerAndValidation(t *testing.T) {
	tmp := t.TempDir()
	src := createTestPNG(t, tmp, 2000, 1200)
	ms := NewStore(filepath.Join(tmp, "media"))

	wpFile, wpURL, err := ms.SaveWallpaper(src)
	if err != nil {
		t.Fatalf("SaveWallpaper failed: %v", err)
	}
	if !strings.HasPrefix(wpURL, "data:image/jpeg;base64,") {
		t.Fatalf("expected jpeg data URL, got prefix: %s", wpURL[:30])
	}
	if !IsValidFileName(wpFile) {
		t.Fatalf("expected valid filename, got %s", wpFile)
	}

	iconFile, iconURL, err := ms.SaveServerIcon("srv-1", src)
	if err != nil {
		t.Fatalf("SaveServerIcon failed: %v", err)
	}
	if !strings.HasPrefix(iconURL, "data:image/png;base64,") {
		t.Fatalf("expected png data URL")
	}

	bannerFile, bannerURL, err := ms.SaveServerBanner("srv-1", src)
	if err != nil {
		t.Fatalf("SaveServerBanner failed: %v", err)
	}
	if !strings.HasPrefix(bannerURL, "data:image/jpeg;base64,") {
		t.Fatalf("expected jpeg data URL for banner")
	}

	all := ms.ListAllDataURLs()
	if len(all) != 3 {
		t.Fatalf("expected 3 media files, got %d", len(all))
	}
	if all[iconFile] != iconURL || all[bannerFile] != bannerURL {
		t.Fatalf("loaded data URLs did not match saved URLs")
	}

	// Path traversal protection
	if _, err := ms.LoadDataURL("../secret.png"); err == nil {
		t.Fatalf("expected path traversal rejection")
	}
	if IsValidFileName("..\\foo.jpg") || IsValidFileName("foo.svg") {
		t.Fatalf("expected invalid filename rejection")
	}

	ms.Delete(iconFile)
	if _, err := ms.LoadDataURL(iconFile); err == nil {
		t.Fatalf("expected error loading deleted file")
	}
}

func TestDecodeDimensionBombAndNarrowBanner(t *testing.T) {
	tmp := t.TempDir()
	ms := NewStore(filepath.Join(tmp, "media"))

	// Narrow 2x100 banner must not panic or hit empty cropRect
	narrow := createTestPNG(t, tmp, 2, 100)
	if _, _, err := ms.SaveServerBanner("narrow", narrow); err != nil {
		t.Fatalf("SaveServerBanner on narrow image failed: %v", err)
	}

	// Craft minimal PNG IHDR claiming 65000x65000 pixels (<100 bytes file, >8192x8192)
	bombPath := filepath.Join(tmp, "bomb.png")
	// 8-byte signature + length(13) + "IHDR" + width(65000=0x0000FDE8) + height(65000) + rest
	ihdr := []byte{
		0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n',
		0x00, 0x00, 0x00, 0x0d, 'I', 'H', 'D', 'R',
		0x00, 0x00, 0xfd, 0xe8, // width 65000
		0x00, 0x00, 0xfd, 0xe8, // height 65000
		8, 6, 0, 0, 0,
		0x00, 0x00, 0x00, 0x00,
	}
	if err := os.WriteFile(bombPath, ihdr, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := decodeLocalImage(bombPath); err == nil {
		t.Fatal("expected DecodeConfig to reject 65000x65000 decompression bomb")
	}
}

func TestConvertImageToSquarePNGCoverAndContain(t *testing.T) {
	tmp := t.TempDir()
	src := createTestPNG(t, tmp, 200, 100)

	meta, err := InspectImage(src)
	if err != nil {
		t.Fatalf("InspectImage failed: %v", err)
	}
	if meta.Width != 200 || meta.Height != 100 || meta.Format != "PNG" {
		t.Fatalf("unexpected InspectImage metadata: %+v", meta)
	}

	// Cover: corners must be opaque
	coverBytes, w, h, fmtName, err := ConvertImageToSquarePNG(src, 64, "cover", false)
	if err != nil || w != 200 || h != 100 || fmtName != "png" {
		t.Fatalf("cover conversion failed: w=%d h=%d fmt=%q err=%v", w, h, fmtName, err)
	}
	coverImg, err := png.Decode(bytes.NewReader(coverBytes))
	if err != nil {
		t.Fatal(err)
	}
	if coverImg.Bounds().Dx() != 64 || coverImg.Bounds().Dy() != 64 {
		t.Fatalf("expected 64x64 cover output, got %dx%d", coverImg.Bounds().Dx(), coverImg.Bounds().Dy())
	}
	_, _, _, a := coverImg.At(0, 0).RGBA()
	if a == 0 {
		t.Fatal("expected opaque corner in cover mode")
	}

	// Contain: top margin must be transparent for a 200x100 wide image
	containBytes, _, _, _, err := ConvertImageToSquarePNG(src, 64, "contain", true)
	if err != nil {
		t.Fatalf("contain pixelArt conversion failed: %v", err)
	}
	containImg, err := png.Decode(bytes.NewReader(containBytes))
	if err != nil {
		t.Fatal(err)
	}
	if containImg.Bounds().Dx() != 64 || containImg.Bounds().Dy() != 64 {
		t.Fatalf("expected 64x64 contain output, got %dx%d", containImg.Bounds().Dx(), containImg.Bounds().Dy())
	}
	_, _, _, topA := containImg.At(32, 2).RGBA()
	_, _, _, midA := containImg.At(32, 32).RGBA()
	if topA != 0 || midA == 0 {
		t.Fatalf("expected transparent top margin and opaque center in contain mode, topA=%d midA=%d", topA, midA)
	}
}

func TestSaveServerIconWithOptionsProduces256PNG(t *testing.T) {
	tmp := t.TempDir()
	src := createTestPNG(t, tmp, 400, 300)
	ms := NewStore(filepath.Join(tmp, "media"))

	fileName, dataURL, err := ms.SaveServerIconWithOptions("srv-hd", src, "contain", false)
	if err != nil {
		t.Fatalf("SaveServerIconWithOptions failed: %v", err)
	}
	if !strings.HasPrefix(dataURL, "data:image/png;base64,") {
		t.Fatalf("expected PNG data URL")
	}
	f, err := os.Open(filepath.Join(tmp, "media", fileName))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	cfg, format, err := image.DecodeConfig(f)
	if err != nil {
		t.Fatal(err)
	}
	if format != "png" || cfg.Width != 256 || cfg.Height != 256 {
		t.Fatalf("expected 256x256 PNG, got %dx%d %s", cfg.Width, cfg.Height, format)
	}
}

func createFourQuadrantPNG(t *testing.T, dir string) string {
	t.Helper()
	// TL=Red, TR=Green, BL=Blue, BR=Yellow
	img := image.NewRGBA(image.Rect(0, 0, 64, 64))
	for y := 0; y < 64; y++ {
		for x := 0; x < 64; x++ {
			var c color.RGBA
			switch {
			case x < 32 && y < 32:
				c = color.RGBA{R: 255, G: 0, B: 0, A: 255}
			case x >= 32 && y < 32:
				c = color.RGBA{R: 0, G: 255, B: 0, A: 255}
			case x < 32 && y >= 32:
				c = color.RGBA{R: 0, G: 0, B: 255, A: 255}
			default:
				c = color.RGBA{R: 255, G: 255, B: 0, A: 255}
			}
			img.SetRGBA(x, y, c)
		}
	}
	p := filepath.Join(dir, "quad.png")
	f, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestConvertImageToSquarePNGTransformed(t *testing.T) {
	tmp := t.TempDir()
	src := createFourQuadrantPNG(t, tmp)

	// Pixel check helper at top-left quadrant (10,10)
	checkTL := func(name string, rot int, flipH, flipV bool, wantR, wantG, wantB uint8) {
		t.Helper()
		b, _, _, _, err := ConvertImageToSquarePNGTransformed(src, 64, "cover", true, rot, flipH, flipV)
		if err != nil {
			t.Fatalf("%s failed: %v", name, err)
		}
		out, err := png.Decode(bytes.NewReader(b))
		if err != nil {
			t.Fatal(err)
		}
		got := color.RGBAModel.Convert(out.At(10, 10)).(color.RGBA)
		if got.R != wantR || got.G != wantG || got.B != wantB {
			t.Fatalf("%s: TL pixel = %+v, want RGB(%d,%d,%d)", name, got, wantR, wantG, wantB)
		}
	}

	checkTL("rot90", 90, false, false, 0, 0, 255)      // BL(Blue) moves to TL
	checkTL("rot180", 180, false, false, 255, 255, 0)  // BR(Yellow) moves to TL
	checkTL("rot270", 270, false, false, 0, 255, 0)    // TR(Green) moves to TL
	checkTL("flipH", 0, true, false, 0, 255, 0)        // TR(Green) moves to TL
	checkTL("flipV", 0, false, true, 0, 0, 255)        // BL(Blue) moves to TL
}

func TestJPEGExifOrientationAutoFix(t *testing.T) {
	// 40x20 image with left half Red and right half Blue, tagged with EXIF Orientation 6 (90° CW).
	img := image.NewRGBA(image.Rect(0, 0, 40, 20))
	for y := 0; y < 20; y++ {
		for x := 0; x < 40; x++ {
			if x < 20 {
				img.SetRGBA(x, y, color.RGBA{R: 255, G: 0, B: 0, A: 255})
			} else {
				img.SetRGBA(x, y, color.RGBA{R: 0, G: 0, B: 255, A: 255})
			}
		}
	}
	var jpgBuf bytes.Buffer
	if err := jpeg.Encode(&jpgBuf, img, &jpeg.Options{Quality: 98}); err != nil {
		t.Fatal(err)
	}
	raw := jpgBuf.Bytes()
	// Build minimal APP1 EXIF segment (little-endian TIFF with 1 IFD0 entry: tag 0x0112 SHORT val=6)
	exifSeg := []byte{
		0xFF, 0xE1, 0x00, 0x20, // APP1 length 32 bytes (2 + 6 + 8 + 2 + 12 + 2)
		'E', 'x', 'i', 'f', 0x00, 0x00,
		'I', 'I', 0x2A, 0x00, 0x08, 0x00, 0x00, 0x00,
		0x01, 0x00, // 1 entry
		0x12, 0x01, // tag 0x0112 (Orientation)
		0x03, 0x00, // type SHORT
		0x01, 0x00, 0x00, 0x00, // count 1
		0x06, 0x00, 0x00, 0x00, // value 6 (90° CW)
		0x00, 0x00, // padding / next IFD trimmed safely by bounds
	}
	var withExif bytes.Buffer
	withExif.Write(raw[:2]) // SOI
	withExif.Write(exifSeg)
	withExif.Write(raw[2:])

	tmp := t.TempDir()
	p := filepath.Join(tmp, "rotated.jpg")
	if err := os.WriteFile(p, withExif.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}

	info, err := InspectImage(p)
	if err != nil {
		t.Fatalf("InspectImage failed: %v", err)
	}
	if info.Width != 20 || info.Height != 40 {
		t.Fatalf("expected swapped dimensions 20x40 after EXIF orient 6, got %dx%d", info.Width, info.Height)
	}

	pngBytes, _, _, _, err := ConvertImageToSquarePNG(p, 64, "contain", true)
	if err != nil {
		t.Fatalf("ConvertImageToSquarePNG failed: %v", err)
	}
	out, err := png.Decode(bytes.NewReader(pngBytes))
	if err != nil {
		t.Fatal(err)
	}
	// After 90° CW rotation, left half (Red) is now at the top and right half (Blue) at the bottom.
	top := color.RGBAModel.Convert(out.At(32, 16)).(color.RGBA)
	bot := color.RGBAModel.Convert(out.At(32, 48)).(color.RGBA)
	if top.R < 180 || top.B > 80 || bot.B < 180 || bot.R > 80 {
		t.Fatalf("expected Red top and Blue bottom after EXIF 6 auto-fix, got top=%+v bot=%+v", top, bot)
	}
}
