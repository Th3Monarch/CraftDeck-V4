package worlds

import (
	"archive/zip"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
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
	cfg, format, err := image.DecodeConfig(outFile)
	_ = outFile.Close()
	if err != nil {
		t.Fatal(err)
	}
	if format != "png" || cfg.Width != 64 || cfg.Height != 64 {
		t.Fatalf("expected 64x64 png, got %dx%d %s", cfg.Width, cfg.Height, format)
	}

	if err := ClearServerIcon(dir); err != nil {
		t.Fatalf("ClearServerIcon failed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "server-icon.png")); !os.IsNotExist(err) {
		t.Fatal("expected server-icon.png to be removed after ClearServerIcon")
	}
	if err := ClearServerIcon(dir); err != nil {
		t.Fatalf("ClearServerIcon should ignore missing file: %v", err)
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

func TestWorldsSecurityTraversalBombAndSymlinkClone(t *testing.T) {
	parent := t.TempDir()
	otherNether := filepath.Join(parent, "OtherServer", "world_nether")
	if err := os.MkdirAll(otherNether, 0o755); err != nil {
		t.Fatal(err)
	}
	srvDir := filepath.Join(parent, "CurrentServer")
	if err := os.MkdirAll(srvDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srvDir, "server.properties"), []byte("level-name=../OtherServer/world\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := ResetDimension(srvDir, "nether", false); err == nil {
		t.Fatal("expected ResetDimension to reject level-name traversal")
	}
	if _, err := os.Stat(otherNether); err != nil {
		t.Fatalf("OtherServer/world_nether should still exist: %v", err)
	}

	// SetServerIcon must reject huge dimensions before decoding full bitmap
	bombPath := filepath.Join(parent, "bomb.png")
	ihdr := []byte{
		0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n',
		0x00, 0x00, 0x00, 0x0d, 'I', 'H', 'D', 'R',
		0x00, 0x00, 0xfd, 0xe8,
		0x00, 0x00, 0xfd, 0xe8,
		8, 6, 0, 0, 0,
		0x00, 0x00, 0x00, 0x00,
	}
	_ = os.WriteFile(bombPath, ihdr, 0o644)
	if _, err := SetServerIcon(srvDir, bombPath); err == nil {
		t.Fatal("expected SetServerIcon to reject oversized image dimensions")
	}

	// CloneDirectory must skip symlinks
	secretFile := filepath.Join(parent, "secret.txt")
	_ = os.WriteFile(secretFile, []byte("top-secret"), 0o600)
	_ = os.WriteFile(filepath.Join(srvDir, "normal.txt"), []byte("ok"), 0o644)
	if err := os.Symlink(secretFile, filepath.Join(srvDir, "leaked.txt")); err == nil {
		cloneDir := filepath.Join(parent, "Cloned")
		if err := CloneDirectory(srvDir, cloneDir, false); err != nil {
			t.Fatalf("CloneDirectory failed: %v", err)
		}
		if _, err := os.Stat(filepath.Join(cloneDir, "leaked.txt")); !os.IsNotExist(err) {
			t.Fatal("CloneDirectory should NOT copy symlinked files")
		}
		if _, err := os.Stat(filepath.Join(cloneDir, "normal.txt")); err != nil {
			t.Fatalf("CloneDirectory missed regular file: %v", err)
		}
	}
}

func TestDataPacksLifecycleAndValidation(t *testing.T) {
	srvDir := t.TempDir()
	_ = os.WriteFile(filepath.Join(srvDir, "server.properties"), []byte("level-name=mi_mundo\n"), 0o644)

	dpDir, levelName, err := ResolveDataPacksDir(srvDir)
	if err != nil || levelName != "mi_mundo" {
		t.Fatalf("ResolveDataPacksDir failed: dir=%q level=%q err=%v", dpDir, levelName, err)
	}

	tmpSrc := t.TempDir()
	validZip := filepath.Join(tmpSrc, "terralith.zip")
	f, _ := os.Create(validZip)
	zw := zip.NewWriter(f)
	w, _ := zw.Create("pack.mcmeta")
	_, _ = w.Write([]byte(`{"pack":{"pack_format":48,"description":"test"}}`))
	_ = zw.Close()
	_ = f.Close()

	badZip := filepath.Join(tmpSrc, "not_a_datapack.zip")
	f2, _ := os.Create(badZip)
	zw2 := zip.NewWriter(f2)
	w2, _ := zw2.Create("readme.txt")
	_, _ = w2.Write([]byte("missing pack.mcmeta"))
	_ = zw2.Close()
	_ = f2.Close()

	if _, err := ImportLocalDataPack(srvDir, badZip); err == nil || !strings.Contains(err.Error(), "pack.mcmeta") {
		t.Fatalf("expected invalid datapack without pack.mcmeta to fail, got %v", err)
	}

	imported, err := ImportLocalDataPack(srvDir, validZip)
	if err != nil || imported != "terralith.zip" {
		t.Fatalf("ImportLocalDataPack failed: %q err=%v", imported, err)
	}

	list, err := ListDataPacks(srvDir)
	if err != nil || len(list) != 1 || !list[0].Enabled || list[0].Folder != "datapacks" {
		t.Fatalf("unexpected ListDataPacks: %+v err=%v", list, err)
	}

	newName, err := ToggleDataPack(srvDir, "terralith.zip")
	if err != nil || newName != "terralith.zip.disabled" {
		t.Fatalf("ToggleDataPack disable failed: %q err=%v", newName, err)
	}

	if err := DeleteDataPack(srvDir, "../escape.zip"); err == nil {
		t.Fatal("expected traversal delete to fail")
	}
	if err := DeleteDataPack(srvDir, "terralith.zip.disabled"); err != nil {
		t.Fatalf("DeleteDataPack failed: %v", err)
	}
}
