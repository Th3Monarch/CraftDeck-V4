package java

import (
	"archive/zip"
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseMajorVersion(t *testing.T) {
	cases := map[string]int{
		"1.8.0_402":   8,
		"17.0.12":     17,
		"21.0.5+11":   21,
		"25.0.4":      25,
		"21-ea":       21,
		"":            0,
		"notaversion": 0,
	}
	for input, want := range cases {
		if got := ParseMajorVersion(input); got != want {
			t.Errorf("ParseMajorVersion(%q) = %d, want %d", input, got, want)
		}
	}
}

func TestExtractZipSafeBlocksZipSlip(t *testing.T) {
	dir := t.TempDir()
	zipPath := filepath.Join(dir, "bad.zip")
	f, err := os.Create(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	w, _ := zw.Create("../../evil.exe")
	_, _ = w.Write([]byte("bad"))
	_ = zw.Close()
	_ = f.Close()

	err = extractZipSafe(zipPath, filepath.Join(dir, "out"))
	if err == nil || !strings.Contains(err.Error(), "Zip Slip") {
		t.Fatalf("expected Zip Slip error, got %v", err)
	}
}

func TestDownloadAndVerifySHA256FailsClosed(t *testing.T) {
	dir := t.TempDir()
	dest := filepath.Join(dir, "jre.zip")
	client := &http.Client{}
	ctx := context.Background()

	for _, badSum := range []string{"", "short", "zzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzz"} {
		if err := downloadAndVerifySHA256(ctx, client, "https://github.com/adoptium/a.zip", dest, badSum, 21, nil); err == nil {
			t.Errorf("expected downloadAndVerifySHA256 to fail closed for checksum %q", badSum)
		}
	}
	validSum := strings.Repeat("a", 64)
	if err := downloadAndVerifySHA256(ctx, client, "http://127.0.0.1/a.zip", dest, validSum, 21, nil); err == nil {
		t.Fatal("expected http/loopback Adoptium download URL to be blocked")
	}
}
