package java

import (
	"archive/zip"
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
