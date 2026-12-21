package updater

import (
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

	"minecraft-server-manager/internal/backup"
	"minecraft-server-manager/internal/downloader"
	"minecraft-server-manager/internal/model"
	"minecraft-server-manager/internal/safenet"
	"minecraft-server-manager/internal/version"
)

// AppVersion holds the running CraftDeck build version (overridden via -ldflags in release builds).
var AppVersion = "4.1.1"

const (
	githubReleaseAPI  = "https://api.github.com/repos/Th3Monarch/CraftDeck-V4/releases/latest"
	updateCacheTTL    = 10 * time.Minute
	maxChecksumsBytes = 256 * 1024
	maxInstallerBytes = 150 * 1024 * 1024
)

var (
	updateAllowedHosts = []string{
		"api.github.com",
		"github.com",
		"objects.githubusercontent.com",
		"release-assets.githubusercontent.com",
	}
	sha256HexRe = regexp.MustCompile(`^[0-9a-fA-F]{64}$`)
)

var (
	updateCacheMu   sync.Mutex
	updateCacheVal  model.AppUpdateInfo
	updateCacheTill time.Time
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

	// Preserve existing server.properties by not overwriting them during update:
	// Save a copy of server.properties bytes and restore them after InstallServer.
	propsPath := filepath.Join(inst.Dir, "server.properties")
	savedProps, hadProps := os.ReadFile(propsPath)

	updated, err := dl.InstallServer(ctx, req, onProgress)
	if err != nil {
		return inst, err
	}
	if hadProps == nil {
		_ = os.WriteFile(propsPath, savedProps, 0o644)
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

// CheckAppUpdate queries GitHub Releases (with a 10-minute TTL cache) to check whether a newer CraftDeck release exists.
func CheckAppUpdate(ctx context.Context) model.AppUpdateInfo {
	updateCacheMu.Lock()
	if time.Now().Before(updateCacheTill) {
		cached := updateCacheVal
		updateCacheMu.Unlock()
		return cached
	}
	updateCacheMu.Unlock()

	res := model.AppUpdateInfo{
		CurrentVersion: AppVersion,
		LatestVersion:  AppVersion,
		ReleaseURL:     "https://github.com/Th3Monarch/CraftDeck-V4/releases",
	}

	reqCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, githubReleaseAPI, nil)
	if err != nil {
		return res
	}
	req.Header.Set("User-Agent", "CraftDeck/"+AppVersion)

	client := newUpdateHTTPClient()
	resp, err := client.Do(req)
	if err != nil {
		return res
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return res
	}

	var rel struct {
		TagName string `json:"tag_name"`
		HTMLURL string `json:"html_url"`
		Body    string `json:"body"`
		Assets  []releaseAssetLite `json:"assets"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 2*1024*1024)).Decode(&rel); err != nil || rel.TagName == "" {
		return res
	}

	cleanLatest := strings.TrimPrefix(strings.TrimSpace(rel.TagName), "v")
	res.LatestVersion = cleanLatest
	if rel.HTMLURL != "" {
		res.ReleaseURL = rel.HTMLURL
	}
	res.ReleaseNotes = rel.Body
	if version.Compare(cleanLatest, AppVersion) > 0 {
		res.HasUpdate = true
	}

	selectUpdateAssets(&res, rel.Assets, runtime.GOOS)
	res.CanAutoUpdate = res.HasUpdate && res.InstallerURL != "" && res.ChecksumsURL != "" && CanAutoUpdatePlatform()

	updateCacheMu.Lock()
	updateCacheVal = res
	updateCacheTill = time.Now().Add(updateCacheTTL)
	updateCacheMu.Unlock()
	return res
}

type releaseAssetLite struct {
	Name               string `json:"name"`
	BrowserDownloadURL string `json:"browser_download_url"`
}

func selectUpdateAssets(res *model.AppUpdateInfo, assets []releaseAssetLite, goos string) {
	for _, a := range assets {
		low := strings.ToLower(strings.TrimSpace(a.Name))
		dlURL := strings.TrimSpace(a.BrowserDownloadURL)
		if dlURL == "" {
			continue
		}
		if low == "sha256sums.txt" {
			res.ChecksumsURL = dlURL
			continue
		}
		if res.InstallerURL != "" {
			continue
		}
		switch goos {
		case "windows":
			if strings.Contains(low, "setup") && strings.HasSuffix(low, ".exe") {
				res.InstallerName = strings.TrimSpace(a.Name)
				res.InstallerURL = dlURL
			}
		case "linux":
			if strings.HasSuffix(low, ".appimage") && !strings.Contains(low, "arm64") && !strings.Contains(low, "aarch64") {
				res.InstallerName = strings.TrimSpace(a.Name)
				res.InstallerURL = dlURL
			}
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
	sumReq.Header.Set("User-Agent", "CraftDeck/"+AppVersion)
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
	dlReq.Header.Set("User-Agent", "CraftDeck/"+AppVersion)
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
