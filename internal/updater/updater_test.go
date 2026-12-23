package updater

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"minecraft-server-manager/internal/model"
)

func TestParseSHA256Sums(t *testing.T) {
	goodHash := strings.Repeat("a", 64)
	body := "# comment\n" + goodHash + "  *CraftDeck-Setup-v4.0.4.exe\n" + strings.Repeat("b", 64) + "  CraftDeck-Portable-v4.0.4.exe\n"

	got, ok := ParseSHA256Sums(body, "CraftDeck-Setup-v4.0.4.exe")
	if !ok || got != goodHash {
		t.Fatalf("expected valid hash %s, got %q ok=%v", goodHash, got, ok)
	}

	if _, ok := ParseSHA256Sums(body, "missing.exe"); ok {
		t.Fatal("expected false for missing file")
	}
	if _, ok := ParseSHA256Sums("not-a-hex  CraftDeck-Setup-v4.0.4.exe", "CraftDeck-Setup-v4.0.4.exe"); ok {
		t.Fatal("expected false for malformed hash")
	}
}

func TestDownloadVerifiedAppInstaller(t *testing.T) {
	payload := []byte("MZ-dummy-nsis-installer-payload")
	sum := sha256.Sum256(payload)
	goodHex := hex.EncodeToString(sum[:])

	var srvURL string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/sums-ok":
			_, _ = w.Write([]byte(goodHex + "  CraftDeck-Setup-v4.0.4.exe\n"))
		case "/sums-bad":
			_, _ = w.Write([]byte(strings.Repeat("0", 64) + "  CraftDeck-Setup-v4.0.4.exe\n"))
		case "/sums-missing":
			_, _ = w.Write([]byte(goodHex + "  OtherFile.exe\n"))
		case "/installer.exe":
			_, _ = w.Write(payload)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	srvURL = srv.URL

	// 1) Valid hash succeeds
	outPath, err := downloadVerifiedAppInstallerWithClient(
		context.Background(),
		srv.Client(),
		true,
		model.AppUpdateInfo{
			InstallerName: "CraftDeck-Setup-v4.0.4.exe",
			InstallerURL:  srvURL + "/installer.exe",
			ChecksumsURL:  srvURL + "/sums-ok",
		},
		nil,
	)
	if err != nil {
		t.Fatalf("expected valid download to succeed, got %v", err)
	}
	defer os.Remove(outPath)
	gotBytes, rerr := os.ReadFile(outPath)
	if rerr != nil || string(gotBytes) != string(payload) {
		t.Fatalf("unexpected downloaded bytes: err=%v len=%d", rerr, len(gotBytes))
	}

	// 2) Mismatched hash fails closed and deletes temp file
	badPath, err := downloadVerifiedAppInstallerWithClient(
		context.Background(),
		srv.Client(),
		true,
		model.AppUpdateInfo{
			InstallerName: "CraftDeck-Setup-v4.0.4.exe",
			InstallerURL:  srvURL + "/installer.exe",
			ChecksumsURL:  srvURL + "/sums-bad",
		},
		nil,
	)
	if err == nil || badPath != "" {
		t.Fatalf("expected checksum mismatch error, got path=%q err=%v", badPath, err)
	}

	// 3) Missing entry in SHA256SUMS.txt fails closed
	_, err = downloadVerifiedAppInstallerWithClient(
		context.Background(),
		srv.Client(),
		true,
		model.AppUpdateInfo{
			InstallerName: "CraftDeck-Setup-v4.0.4.exe",
			InstallerURL:  srvURL + "/installer.exe",
			ChecksumsURL:  srvURL + "/sums-missing",
		},
		nil,
	)
	if err == nil {
		t.Fatal("expected error when SHA256SUMS.txt lacks target file entry")
	}
}

func TestSelectUpdateAssetsByPlatform(t *testing.T) {
	assets := []releaseAssetLite{
		{Name: "CraftDeck-Setup-v4.0.5.exe", BrowserDownloadURL: "https://github.com/x/setup.exe"},
		{Name: "CraftDeck-Portable-v4.0.5.exe", BrowserDownloadURL: "https://github.com/x/portable.exe"},
		{Name: "CraftDeck-v4.0.5-linux-arm64.AppImage", BrowserDownloadURL: "https://github.com/x/arm64.AppImage"},
		{Name: "CraftDeck-v4.0.5-linux-x86_64.AppImage", BrowserDownloadURL: "https://github.com/x/x86_64.AppImage"},
		{Name: "CraftDeck-v4.0.5-linux-amd64.deb", BrowserDownloadURL: "https://github.com/x/amd64.deb"},
		{Name: "SHA256SUMS.txt", BrowserDownloadURL: "https://github.com/x/SHA256SUMS.txt"},
	}

	var win model.AppUpdateInfo
	selectUpdateAssets(&win, assets, "windows")
	if IsNSISInstalled() {
		if win.InstallerName != "CraftDeck-Setup-v4.0.5.exe" || win.UpdateMode != "nsis" || win.ChecksumsURL == "" {
			t.Fatalf("unexpected windows NSIS asset selection: %+v", win)
		}
	} else {
		if win.InstallerName != "CraftDeck-Portable-v4.0.5.exe" || win.UpdateMode != "portable" || win.ChecksumsURL == "" {
			t.Fatalf("unexpected windows portable asset selection: %+v", win)
		}
	}

	var lin model.AppUpdateInfo
	selectUpdateAssets(&lin, assets, "linux")
	if lin.InstallerName != "CraftDeck-v4.0.5-linux-x86_64.AppImage" || lin.UpdateMode != "appimage" || lin.ChecksumsURL == "" {
		t.Fatalf("unexpected linux asset selection: %+v", lin)
	}
}

func TestSwapPortableExeFiles(t *testing.T) {
	dir := t.TempDir()
	curExe := dir + string(os.PathSeparator) + "CraftDeck.exe"
	newExe := dir + string(os.PathSeparator) + "downloaded.exe"
	if err := os.WriteFile(curExe, []byte("OLD_BINARY"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(newExe, []byte("NEW_BINARY"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := swapPortableExeFiles(curExe, newExe); err != nil {
		t.Fatalf("swapPortableExeFiles failed: %v", err)
	}
	got, err := os.ReadFile(curExe)
	if err != nil || string(got) != "NEW_BINARY" {
		t.Fatalf("expected NEW_BINARY at currentExe, got %q err=%v", string(got), err)
	}
	oldBak, err := os.ReadFile(curExe + ".old")
	if err != nil || string(oldBak) != "OLD_BINARY" {
		t.Fatalf("expected OLD_BINARY at .old backup, got %q err=%v", string(oldBak), err)
	}
	if _, err := os.Stat(newExe); err == nil {
		t.Fatal("expected downloaded temp file to be removed after swap")
	}
}

func TestParseCraftDeckUpdatesManifest(t *testing.T) {
	mf := craftDeckUpdatesManifest{
		Channel:      "beta",
		Version:      "99.0.0-beta.1",
		Tag:          "v99.0.0-beta.1",
		Prerelease:   true,
		ReleaseURL:   "https://github.com/Th3Monarch/CraftDeck-V4/releases/tag/v99.0.0-beta.1",
		ChecksumsURL: "https://github.com/Th3Monarch/CraftDeck-V4/releases/download/v99.0.0-beta.1/SHA256SUMS.txt",
	}
	mf.Assets.WindowsSetup = &craftDeckUpdateAsset{Name: "CraftDeck-Setup-v99.0.0-beta.1.exe", URL: "https://github.com/x/setup.exe"}
	mf.Assets.LinuxAppImage = &craftDeckUpdateAsset{Name: "CraftDeck-v99.0.0-beta.1-linux-x86_64.AppImage", URL: "https://github.com/x/app.AppImage"}

	var win model.AppUpdateInfo
	applyCraftDeckManifest(&win, mf, "windows")
	if !win.HasUpdate || win.Channel != "beta" || !win.IsPrerelease || win.InstallerName != "CraftDeck-Setup-v99.0.0-beta.1.exe" {
		t.Fatalf("unexpected windows manifest result: %+v", win)
	}

	var lin model.AppUpdateInfo
	applyCraftDeckManifest(&lin, mf, "linux")
	if !lin.HasUpdate || lin.Channel != "beta" || !lin.IsPrerelease || lin.InstallerName != "CraftDeck-v99.0.0-beta.1-linux-x86_64.AppImage" {
		t.Fatalf("unexpected linux manifest result: %+v", lin)
	}
}
