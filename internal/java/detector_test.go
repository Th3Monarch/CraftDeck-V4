package java

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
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

func writeTestTarGz(t *testing.T, path string, entries []struct {
	name     string
	body     string
	mode     int64
	typeflag byte
	linkname string
}) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	gw := gzip.NewWriter(f)
	tw := tar.NewWriter(gw)
	for _, e := range entries {
		tf := e.typeflag
		if tf == 0 {
			tf = tar.TypeReg
		}
		mode := e.mode
		if mode == 0 {
			mode = 0o644
		}
		hdr := &tar.Header{
			Name:     e.name,
			Mode:     mode,
			Size:     int64(len(e.body)),
			Typeflag: tf,
			Linkname: e.linkname,
		}
		if tf != tar.TypeReg {
			hdr.Size = 0
		}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if tf == tar.TypeReg && len(e.body) > 0 {
			if _, err := tw.Write([]byte(e.body)); err != nil {
				t.Fatal(err)
			}
		}
	}
	_ = tw.Close()
	_ = gw.Close()
	_ = f.Close()
}

func TestExtractTarGzSafeValidAndBlocksTarSlip(t *testing.T) {
	dir := t.TempDir()
	goodPath := filepath.Join(dir, "good.tar.gz")
	writeTestTarGz(t, goodPath, []struct {
		name     string
		body     string
		mode     int64
		typeflag byte
		linkname string
	}{
		{name: "jdk-21/bin/", typeflag: tar.TypeDir, mode: 0o755},
		{name: "jdk-21/bin/java", body: "#!/bin/sh\n", mode: 0o755},
	})

	goodOut := filepath.Join(dir, "out-good")
	if err := extractTarGzSafe(goodPath, goodOut); err != nil {
		t.Fatalf("extractTarGzSafe valid failed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(goodOut, "jdk-21", "bin", "java")); err != nil {
		t.Fatalf("expected extracted java binary: %v", err)
	}

	badPath := filepath.Join(dir, "bad.tar.gz")
	writeTestTarGz(t, badPath, []struct {
		name     string
		body     string
		mode     int64
		typeflag byte
		linkname string
	}{
		{name: "../../evil.sh", body: "bad", mode: 0o755},
	})
	if err := extractTarGzSafe(badPath, filepath.Join(dir, "out-bad")); err == nil || !strings.Contains(err.Error(), "Tar Slip") {
		t.Fatalf("expected Tar Slip error, got %v", err)
	}

	symPath := filepath.Join(dir, "sym.tar.gz")
	writeTestTarGz(t, symPath, []struct {
		name     string
		body     string
		mode     int64
		typeflag byte
		linkname string
	}{
		{name: "jdk-21/escape", typeflag: tar.TypeSymlink, linkname: "../../../etc/passwd"},
	})
	if err := extractTarGzSafe(symPath, filepath.Join(dir, "out-sym")); err == nil {
		t.Fatal("expected escaping symlink in tar.gz to be blocked")
	}
}

func TestDetectAllInIgnoresGlobalCraftDeckHome(t *testing.T) {
	globalHome := t.TempDir()
	t.Setenv("CRAFTDECK_HOME", globalHome)
	fakeGlobalDir := filepath.Join(globalHome, "runtimes", "temurin-global", "bin")
	if err := os.MkdirAll(fakeGlobalDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS == "windows" {
		javaPath, err := exec.LookPath("java")
		if err != nil {
			t.Skip("no system java on PATH")
		}
		raw, err := os.ReadFile(javaPath)
		if err != nil || len(raw) == 0 {
			t.Skip("could not read system java binary")
		}
		if err := os.WriteFile(filepath.Join(fakeGlobalDir, filepath.Base(javaPath)), raw, 0o755); err != nil {
			t.Fatal(err)
		}
	} else {
		script := "#!/bin/sh\necho 'openjdk version \"21.0.5\" 2024-10-15' >&2\necho 'OpenJDK Runtime Environment Temurin-21.0.5+11' >&2\n"
		if err := os.WriteFile(filepath.Join(fakeGlobalDir, "java"), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
	}

	isolatedRuntimes := filepath.Join(t.TempDir(), "runtimes")
	found := DetectAllIn(isolatedRuntimes)
	globalPrefix := strings.ToLower(filepath.Join(globalHome, "runtimes"))
	for _, j := range found {
		if strings.HasPrefix(strings.ToLower(j.Path), globalPrefix) {
			t.Fatalf("DetectAllIn leaked runtime from CRAFTDECK_HOME: %s", j.Path)
		}
	}
}
