package media

import (
	"image"
	"image/color"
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
