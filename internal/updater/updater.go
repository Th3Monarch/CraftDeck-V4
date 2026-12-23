package updater

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/backup"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/buildinfo"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/downloader"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/model"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/safenet"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/version"
)

// AppVersion is kept as a read-only alias source in buildinfo.Version for release tooling.

const (
	craftDeckUpdatesAPI = "https://craftdeck.space/api/updates"
	githubReleaseAPI    = "https://api.github.com/repos/Th3Monarch/CraftDeck-V4/releases/latest"
	updateCacheTTL      = 10 * time.Minute
	maxChecksumsBytes   = 256 * 1024
	maxInstallerBytes   = 150 * 1024 * 1024
)

var (
	updateAllowedHosts = []string{
		"craftdeck.space",
		"craftdeck-minecraft.vercel.app",
		"api.github.com",
		"github.com",
		"objects.githubusercontent.com",
		"release-assets.githubusercontent.com",
	}
	sha256HexRe = regexp.MustCompile(`^[0-9a-fA-F]{64}$`)
)

type updateCacheEntry struct {
	val   model.AppUpdateInfo
	until time.Time
}

var (
	updateCacheMu sync.Mutex
	updateCaches  = map[string]updateCacheEntry{}
)

// CheckServerUpdate compares an instance's current version/build against the latest official release.
func CheckServerUpdate(ctx context.Context, dl *downloader.Service, inst model.ServerInstance) (model.ServerUpdateInfo, error) {
	info := model.ServerUpdateInfo{
		CurrentVersion: inst.MCVersion,
		CurrentBuild:   inst.Build,
	}
	if inst.Type == model.TypeUnknown {
		info.Message = "Actualización automática no disponible para servidores importados de tipo desconocido."
		return info, nil
	}
	info.Supported = true

	// First check newer build for the SAME Minecraft version (safest update path)
	if inst.Type != model.TypeVanilla && inst.MCVersion != "" {
		builds, err := dl.GetBuilds(ctx, inst.Type, inst.MCVersion)
		if err == nil && len(builds) > 0 {
			rec := builds[0]
			for _, b := range builds {
				if b.Recommended {
					rec = b
					break
				}
			}
			info.LatestVersion = inst.MCVersion
			info.LatestBuild = rec.ID
			if inst.Build != "" && inst.Build != rec.ID {
				info.HasUpdate = true
				info.Message = fmt.Sprintf("Nuevo build disponible para %s: %s (actual: %s)", inst.MCVersion, rec.ID, inst.Build)
				return info, nil
			}
		}
	}

	// Check newer stable Minecraft version
	vers, err := dl.GetVersions(ctx, inst.Type)
	if err != nil {
		return info, err
	}
	for _, v := range vers {
		if v.Type != "release" {
			continue
		}
		info.LatestVersion = v.ID
		if inst.Type != model.TypeVanilla {
			if builds, berr := dl.GetBuilds(ctx, inst.Type, v.ID); berr == nil && len(builds) > 0 {
				info.LatestBuild = builds[0].ID
				for _, b := range builds {
					if b.Recommended {
						info.LatestBuild = b.ID
						break
					}
				}
			}
		} else {
			info.LatestBuild = "official"
		}
		if inst.MCVersion != "" && version.Compare(v.ID, inst.MCVersion) > 0 {
			info.HasUpdate = true
			info.Message = fmt.Sprintf("Nueva versión estable disponible: %s (actual: %s)", v.ID, inst.MCVersion)
			return info, nil
		}
		break
	}

	info.Message = "Tu servidor ya está en la versión y build más recientes."
	return info, nil
}

// ApplyServerUpdate safely backs up worlds, downloads the updated server binary/loader, cleans up the old JAR,
// and returns the updated ServerInstance metadata.
func ApplyServerUpdate(
	ctx context.Context,
	dl *downloader.Service,
	inst model.ServerInstance,
	targetVersion string,
	targetBuild string,
	serverRunning bool,
	onProgress downloader.ProgressFn,
) (model.ServerInstance, error) {
	if serverRunning {
		return inst, errors.New("detén el servidor antes de actualizarlo")
	}
	if targetVersion == "" {
		targetVersion = inst.MCVersion
	}

	// Preventive world backup if worlds exist (non-fatal if fresh server without worlds)
	if onProgress != nil {
		onProgress(model.DownloadProgress{
			Phase:    "configuring",
			Message:  "Creando backup preventivo del mundo antes de actualizar...",
			Progress: 0.05,
		})
	}
	_, _, _ = backup.Create(inst.Dir, nil)

	oldJar := inst.JarFile

	req := model.CreateServerRequest{
		Name:       inst.Name,
		Icon:       inst.Icon,
		Dir:        inst.Dir,
		Type:       inst.Type,
		MCVersion:  targetVersion,
		Build:      targetBuild,
		MemoryMB:   inst.MemoryMB,
		JvmPreset:  inst.JvmPreset,
		JavaPath:   inst.JavaPath,
		Port:       inst.Port,
		OnlineMode: true,
		AcceptEULA: true,
	}

	// Preserve existing server.properties and eula.txt verbatim during update (never auto-accept EULA).
	propsPath := filepath.Join(inst.Dir, "server.properties")
	savedProps, hadProps := os.ReadFile(propsPath)
	eulaPath := filepath.Join(inst.Dir, "eula.txt")
	savedEula, hadEula := os.ReadFile(eulaPath)

	updated, err := dl.InstallServer(ctx, req, onProgress)
	if err != nil {
		return inst, err
	}
	if hadProps == nil {
		_ = os.WriteFile(propsPath, savedProps, 0o644)
	}
	if hadEula == nil {
		_ = os.WriteFile(eulaPath, savedEula, 0o644)
	} else {
		_ = os.Remove(eulaPath)
	}

	// Remove old JAR if replaced by a new filename
	if oldJar != "" && updated.JarFile != "" && oldJar != updated.JarFile {
		_ = os.Remove(filepath.Join(inst.Dir, oldJar))
	}

	inst.MCVersion = updated.MCVersion
	inst.Build = updated.Build
	inst.LaunchMode = updated.LaunchMode
	inst.JarFile = updated.JarFile
	inst.ArgsFile = updated.ArgsFile
	return inst, nil
}

// IsNSISInstalled returns true when CraftDeck is running from an NSIS installation (Uninstall.exe beside executable).
func IsNSISInstalled() bool {
	if runtime.GOOS != "windows" {
		return false
	}
	exePath, err := os.Executable()
	if err != nil || exePath == "" {
		return false
	}
	uninstaller := filepath.Join(filepath.Dir(exePath), "Uninstall.exe")
	info, err := os.Stat(uninstaller)
	return err == nil && !info.IsDir()
}

// ParseSHA256Sums extracts the expected lowercase SHA-256 hex digest for targetFile from a SHA256SUMS.txt payload.
func ParseSHA256Sums(body, targetFile string) (string, bool) {
	want := strings.ToLower(strings.TrimSpace(filepath.Base(targetFile)))
	if want == "" {
		return "", false
	}
	for _, rawLine := range strings.Split(body, "\n") {
		line := strings.TrimSpace(strings.TrimPrefix(rawLine, "\xef\xbb\xbf"))
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		hash := strings.TrimSpace(fields[0])
		if !sha256HexRe.MatchString(hash) {
			continue
		}
		name := strings.TrimPrefix(strings.TrimSpace(fields[1]), "*")
		if strings.EqualFold(filepath.Base(name), want) {
			return strings.ToLower(hash), true
		}
	}
	return "", false
}

func newUpdateHTTPClient() *http.Client {
	return &http.Client{
		Transport:     safenet.NewSafeTransport(30 * time.Second),
		CheckRedirect: safenet.CheckRedirect(updateAllowedHosts),
	}
}

// ClearAppUpdateCache clears cached update manifests for all channels.
func ClearAppUpdateCache() {
	updateCacheMu.Lock()
	updateCaches = map[string]updateCacheEntry{}
	updateCacheMu.Unlock()
}

type craftDeckUpdateAsset struct {
	Name string `json:"name"`
	URL  string `json:"url"`
}

type craftDeckUpdatesManifest struct {
	Channel      string `json:"channel"`
	Version      string `json:"version"`
	Tag          string `json:"tag"`
	Prerelease   bool   `json:"prerelease"`
	ReleaseURL   string `json:"releaseUrl"`
	ReleaseNotes string `json:"releaseNotes"`
	ChecksumsURL string `json:"checksumsUrl"`
	Assets       struct {
		WindowsSetup    *craftDeckUpdateAsset `json:"windowsSetup"`
		WindowsPortable *craftDeckUpdateAsset `json:"windowsPortable"`
		LinuxAppImage   *craftDeckUpdateAsset `json:"linuxAppImage"`
	} `json:"assets"`
}

func applyCraftDeckManifest(res *model.AppUpdateInfo, mf craftDeckUpdatesManifest, goos string) {
	cleanLatest := strings.TrimPrefix(strings.TrimSpace(mf.Version), "v")
	if cleanLatest == "" {
		cleanLatest = strings.TrimPrefix(strings.TrimSpace(mf.Tag), "v")
	}
	if cleanLatest != "" {
		res.LatestVersion = cleanLatest
	}
	if mf.Channel != "" {
		res.Channel = mf.Channel
	}
	res.IsPrerelease = mf.Prerelease
	if mf.ReleaseURL != "" {
		res.ReleaseURL = mf.ReleaseURL
	}
	res.ReleaseNotes = mf.ReleaseNotes
	res.ChecksumsURL = mf.ChecksumsURL
	if version.Compare(res.LatestVersion, buildinfo.Version) > 0 {
		res.HasUpdate = true
	}
	res.UpdateMode = "manual"
	switch goos {
	case "windows":
		if IsNSISInstalled() && mf.Assets.WindowsSetup != nil && mf.Assets.WindowsSetup.URL != "" {
			res.InstallerName = mf.Assets.WindowsSetup.Name
			res.InstallerURL = mf.Assets.WindowsSetup.URL
			res.UpdateMode = "nsis"
		} else if mf.Assets.WindowsPortable != nil && mf.Assets.WindowsPortable.URL != "" {
			res.InstallerName = mf.Assets.WindowsPortable.Name
			res.InstallerURL = mf.Assets.WindowsPortable.URL
			res.UpdateMode = "portable"
		} else if mf.Assets.WindowsSetup != nil && mf.Assets.WindowsSetup.URL != "" {
			res.InstallerName = mf.Assets.WindowsSetup.Name
			res.InstallerURL = mf.Assets.WindowsSetup.URL
			res.UpdateMode = "nsis"
		}
	case "linux":
		if mf.Assets.LinuxAppImage != nil && mf.Assets.LinuxAppImage.URL != "" {
			res.InstallerName = mf.Assets.LinuxAppImage.Name
			res.InstallerURL = mf.Assets.LinuxAppImage.URL
			res.UpdateMode = "appimage"
		}
	}
	res.CanAutoUpdate = res.HasUpdate && res.InstallerURL != "" && res.ChecksumsURL != "" && CanAutoUpdatePlatform()
}

// CheckAppUpdate queries the stable release channel.
func CheckAppUpdate(ctx context.Context) model.AppUpdateInfo {
	return CheckAppUpdateForChannel(ctx, "stable")
}

// CheckAppUpdateForChannel queries CraftDeck's /api/updates endpoint for the selected channel ("stable" | "beta")
// and falls back automatically to GitHub Releases if unavailable.
func CheckAppUpdateForChannel(ctx context.Context, channel string) model.AppUpdateInfo {
	normChannel := "stable"
	if strings.EqualFold(strings.TrimSpace(channel), "beta") {
		normChannel = "beta"
	}

	updateCacheMu.Lock()
	if entry, ok := updateCaches[normChannel]; ok && time.Now().Before(entry.until) {
		cached := entry.val
		updateCacheMu.Unlock()
		return cached
	}
	updateCacheMu.Unlock()

	res := model.AppUpdateInfo{
		CurrentVersion: buildinfo.Version,
		LatestVersion:  buildinfo.Version,
		ReleaseURL:     "https://github.com/Th3Monarch/CraftDeck-V4/releases",
		Channel:        normChannel,
	}

	client := newUpdateHTTPClient()

	// 1. Primary: CraftDeck /api/updates (supports Stable/Beta channels + aggregate telemetry stats)
	apiURL := fmt.Sprintf("%s?channel=%s&os=%s", craftDeckUpdatesAPI, normChannel, runtime.GOOS)
	apiCtx, apiCancel := context.WithTimeout(ctx, 6*time.Second)
	apiReq, err := http.NewRequestWithContext(apiCtx, http.MethodGet, apiURL, nil)
	if err == nil {
		apiReq.Header.Set("User-Agent", "CraftDeck/"+buildinfo.Version)
		if apiResp, derr := client.Do(apiReq); derr == nil {
			if apiResp.StatusCode == http.StatusOK {
				var mf craftDeckUpdatesManifest
				if jerr := json.NewDecoder(io.LimitReader(apiResp.Body, 2*1024*1024)).Decode(&mf); jerr == nil && (mf.Version != "" || mf.Tag != "") {
					_ = apiResp.Body.Close()
					apiCancel()
					applyCraftDeckManifest(&res, mf, runtime.GOOS)
					updateCacheMu.Lock()
					updateCaches[normChannel] = updateCacheEntry{val: res, until: time.Now().Add(updateCacheTTL)}
					updateCacheMu.Unlock()
					return res
				}
			}
			_ = apiResp.Body.Close()
		}
	}
	apiCancel()

	// 2. Fallback: direct GitHub Releases API
	reqCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, githubReleaseAPI, nil)
	if err != nil {
		return res
	}
	req.Header.Set("User-Agent", "CraftDeck/"+buildinfo.Version)

	resp, err := client.Do(req)
	if err != nil {
		return res
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return res
	}

	var rel struct {
		TagName    string             `json:"tag_name"`
		HTMLURL    string             `json:"html_url"`
		Body       string             `json:"body"`
		Prerelease bool               `json:"prerelease"`
		Assets     []releaseAssetLite `json:"assets"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 2*1024*1024)).Decode(&rel); err != nil || rel.TagName == "" {
		return res
	}

	cleanLatest := strings.TrimPrefix(strings.TrimSpace(rel.TagName), "v")
	res.LatestVersion = cleanLatest
	res.IsPrerelease = rel.Prerelease
	if rel.HTMLURL != "" {
		res.ReleaseURL = rel.HTMLURL
	}
	res.ReleaseNotes = rel.Body
	if version.Compare(cleanLatest, buildinfo.Version) > 0 {
		res.HasUpdate = true
	}

	selectUpdateAssets(&res, rel.Assets, runtime.GOOS)
	res.CanAutoUpdate = res.HasUpdate && res.InstallerURL != "" && res.ChecksumsURL != "" && CanAutoUpdatePlatform()

	updateCacheMu.Lock()
	updateCaches[normChannel] = updateCacheEntry{val: res, until: time.Now().Add(updateCacheTTL)}
	updateCacheMu.Unlock()
	return res
}

// RecordAppUpdateDownload sends an anonymous download/update event to /api/updates (best-effort, non-blocking).
func RecordAppUpdateDownload(ctx context.Context, versionStr, channel, assetKind string) {
	if strings.TrimSpace(versionStr) == "" {
		return
	}
	normChannel := "stable"
	if strings.EqualFold(strings.TrimSpace(channel), "beta") {
		normChannel = "beta"
	}
	payload := map[string]string{
		"version":   strings.TrimPrefix(strings.TrimSpace(versionStr), "v"),
		"channel":   normChannel,
		"platform":  runtime.GOOS,
		"assetKind": assetKind,
		"source":    "app",
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return
	}
	reqCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, craftDeckUpdatesAPI, bytes.NewReader(body))
	if err != nil {
		return
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "CraftDeck/"+buildinfo.Version)
	client := newUpdateHTTPClient()
	if resp, derr := client.Do(req); derr == nil {
		_ = resp.Body.Close()
	}
}

type releaseAssetLite struct {
	Name               string `json:"name"`
	BrowserDownloadURL string `json:"browser_download_url"`
}

func selectUpdateAssets(res *model.AppUpdateInfo, assets []releaseAssetLite, goos string) {
	var setupAsset, portableAsset, appImageAsset *releaseAssetLite
	for i := range assets {
		a := &assets[i]
		low := strings.ToLower(strings.TrimSpace(a.Name))
		dlURL := strings.TrimSpace(a.BrowserDownloadURL)
		if dlURL == "" {
			continue
		}
		if low == "sha256sums.txt" {
			res.ChecksumsURL = dlURL
			continue
		}
		switch goos {
		case "windows":
			if setupAsset == nil && strings.Contains(low, "setup") && strings.HasSuffix(low, ".exe") {
				setupAsset = a
			} else if portableAsset == nil && strings.Contains(low, "portable") && strings.HasSuffix(low, ".exe") {
				portableAsset = a
			}
		case "linux":
			if appImageAsset == nil && strings.HasSuffix(low, ".appimage") && !strings.Contains(low, "arm64") && !strings.Contains(low, "aarch64") {
				appImageAsset = a
			}
		}
	}
	res.UpdateMode = "manual"
	switch goos {
	case "windows":
		if IsNSISInstalled() && setupAsset != nil {
			res.InstallerName = strings.TrimSpace(setupAsset.Name)
			res.InstallerURL = strings.TrimSpace(setupAsset.BrowserDownloadURL)
			res.UpdateMode = "nsis"
		} else if portableAsset != nil {
			res.InstallerName = strings.TrimSpace(portableAsset.Name)
			res.InstallerURL = strings.TrimSpace(portableAsset.BrowserDownloadURL)
			res.UpdateMode = "portable"
		} else if setupAsset != nil {
			res.InstallerName = strings.TrimSpace(setupAsset.Name)
			res.InstallerURL = strings.TrimSpace(setupAsset.BrowserDownloadURL)
			res.UpdateMode = "nsis"
		}
	case "linux":
		if appImageAsset != nil {
			res.InstallerName = strings.TrimSpace(appImageAsset.Name)
			res.InstallerURL = strings.TrimSpace(appImageAsset.BrowserDownloadURL)
			res.UpdateMode = "appimage"
		}
	}
}

// DownloadVerifiedAppInstaller downloads the NSIS update installer and enforces SHA-256 verification against SHA256SUMS.txt.
func DownloadVerifiedAppInstaller(ctx context.Context, info model.AppUpdateInfo, onProgress downloader.ProgressFn) (string, error) {
	return downloadVerifiedAppInstallerWithClient(ctx, newUpdateHTTPClient(), false, info, onProgress)
}

func downloadVerifiedAppInstallerWithClient(
	ctx context.Context,
	client *http.Client,
	skipHostCheck bool,
	info model.AppUpdateInfo,
	onProgress downloader.ProgressFn,
) (string, error) {
	if strings.TrimSpace(info.InstallerURL) == "" || strings.TrimSpace(info.InstallerName) == "" {
		return "", errors.New("este release no incluye instalador NSIS automático")
	}
	if strings.TrimSpace(info.ChecksumsURL) == "" {
		return "", errors.New("este release no incluye archivo SHA256SUMS.txt")
	}
	if !skipHostCheck {
		if _, err := safenet.ValidateHTTPSURL(info.ChecksumsURL, updateAllowedHosts); err != nil {
			return "", fmt.Errorf("URL de checksums no permitida: %w", err)
		}
		if _, err := safenet.ValidateHTTPSURL(info.InstallerURL, updateAllowedHosts); err != nil {
			return "", fmt.Errorf("URL de instalador no permitida: %w", err)
		}
	}

	if onProgress != nil {
		onProgress(model.DownloadProgress{Phase: "downloading", Message: "Verificando SHA256SUMS.txt...", Progress: 0.05})
	}

	sumReqCtx, sumCancel := context.WithTimeout(ctx, 20*time.Second)
	sumReq, err := http.NewRequestWithContext(sumReqCtx, http.MethodGet, info.ChecksumsURL, nil)
	if err != nil {
		sumCancel()
		return "", err
	}
	sumReq.Header.Set("User-Agent", "CraftDeck/"+buildinfo.Version)
	sumResp, err := client.Do(sumReq)
	if err != nil {
		sumCancel()
		return "", fmt.Errorf("no se pudo descargar SHA256SUMS.txt: %w", err)
	}
	sumBytes, readErr := io.ReadAll(io.LimitReader(sumResp.Body, maxChecksumsBytes+1))
	_ = sumResp.Body.Close()
	sumCancel()
	if sumResp.StatusCode != http.StatusOK || readErr != nil || len(sumBytes) > maxChecksumsBytes {
		return "", fmt.Errorf("SHA256SUMS.txt inválido (HTTP %d)", sumResp.StatusCode)
	}

	expectedHash, ok := ParseSHA256Sums(string(sumBytes), info.InstallerName)
	if !ok {
		return "", fmt.Errorf("SHA256SUMS.txt no contiene hash para %s", info.InstallerName)
	}

	dlReqCtx, dlCancel := context.WithTimeout(ctx, 5*time.Minute)
	defer dlCancel()
	dlReq, err := http.NewRequestWithContext(dlReqCtx, http.MethodGet, info.InstallerURL, nil)
	if err != nil {
		return "", err
	}
	dlReq.Header.Set("User-Agent", "CraftDeck/"+buildinfo.Version)
	dlResp, err := client.Do(dlReq)
	if err != nil {
		return "", fmt.Errorf("error descargando instalador: %w", err)
	}
	defer dlResp.Body.Close()
	if dlResp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("error descargando instalador (HTTP %d)", dlResp.StatusCode)
	}

	safeName := filepath.Base(strings.TrimSpace(info.InstallerName))
	if safeName == "" || safeName == "." || safeName == ".." {
		safeName = "CraftDeck-Setup.exe"
	}
	tmpPath := filepath.Join(os.TempDir(), "CraftDeck-Update-"+safeName)
	f, err := os.Create(tmpPath)
	if err != nil {
		return "", err
	}

	h := sha256.New()
	total := dlResp.ContentLength
	var downloaded int64
	buf := make([]byte, 32*1024)
	lastEmit := time.Now()
	var writeErr error

	for {
		n, rerr := dlResp.Body.Read(buf)
		if n > 0 {
			downloaded += int64(n)
			if downloaded > maxInstallerBytes {
				writeErr = errors.New("el instalador supera el límite máximo permitido (150 MB)")
				break
			}
			if _, werr := h.Write(buf[:n]); werr != nil {
				writeErr = werr
				break
			}
			if _, werr := f.Write(buf[:n]); werr != nil {
				writeErr = werr
				break
			}
			if onProgress != nil && time.Since(lastEmit) > 150*time.Millisecond {
				prog := 0.5
				if total > 0 {
					prog = 0.1 + 0.85*(float64(downloaded)/float64(total))
				}
				onProgress(model.DownloadProgress{
					Phase:      "downloading",
					Message:    fmt.Sprintf("Descargando %s...", safeName),
					Progress:   prog,
					Downloaded: downloaded,
					Total:      total,
				})
				lastEmit = time.Now()
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			writeErr = rerr
			break
		}
	}
	_ = f.Close()
	if writeErr != nil {
		_ = os.Remove(tmpPath)
		return "", writeErr
	}

	actualHash := strings.ToLower(hex.EncodeToString(h.Sum(nil)))
	if !strings.EqualFold(actualHash, expectedHash) {
		_ = os.Remove(tmpPath)
		return "", fmt.Errorf("verificación SHA-256 fallida para %s (esperado %s, recibido %s)", safeName, expectedHash, actualHash)
	}

	if onProgress != nil {
		onProgress(model.DownloadProgress{Phase: "done", Message: "Actualización verificada. Iniciando instalador...", Progress: 1.0})
	}
	return tmpPath, nil
}
