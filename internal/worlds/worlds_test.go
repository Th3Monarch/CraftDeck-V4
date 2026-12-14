package worlds

import (
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

func TestSetServerIconResizesTo64x64PNG(t *testing.T) {
	dir := t.TempDir()
	srcPath := filepath.Join(dir, "big.png")

	// Create a 200x120 non-square source image
	img := image.NewRGBA(image.Rect(0, 0, 200, 120))
	for y := 0; y < 120; y++ {
		for x := 0; x < 200; x++ {
			img.Set(x, y, color.RGBA{R: 34, G: 197, B: 94, A: 255})
		}
	}
	f, err := os.Create(srcPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
	_ = f.Close()

	dataURL, err := SetServerIcon(dir, srcPath)
	if err != nil {
		t.Fatalf("SetServerIcon failed: %v", err)
	}
	if len(dataURL) < 30 {
		t.Fatalf("unexpected dataURL: %q", dataURL)
	}

	outFile, err := os.Open(filepath.Join(dir, "server-icon.png"))
	if err != nil {
		t.Fatal(err)
	}
	defer outFile.Close()
	cfg, format, err := image.DecodeConfig(outFile)
	if err != nil {
		t.Fatal(err)
	}
	if format != "png" || cfg.Width != 64 || cfg.Height != 64 {
		t.Fatalf("expected 64x64 png, got %dx%d %s", cfg.Width, cfg.Height, format)
	}
}

func TestResetDimensionGuardsRunningServer(t *testing.T) {
	dir := t.TempDir()
	netherDir := filepath.Join(dir, "world_nether")
	if err := os.MkdirAll(netherDir, 0o755); err != nil {
		t.Fatal(err)
	}

	if err := ResetDimension(dir, "nether", true); err == nil {
		t.Fatal("expected ResetDimension to block when server is running")
	}
	if err := ResetDimension(dir, "nether", false); err != nil {
		t.Fatalf("ResetDimension failed: %v", err)
	}
	if _, err := os.Stat(netherDir); !os.IsNotExist(err) {
		t.Fatal("expected world_nether to be removed")
	}
}
