package updater

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"minecraft-server-manager/internal/backup"
	"minecraft-server-manager/internal/downloader"
	"minecraft-server-manager/internal/model"
	"minecraft-server-manager/internal/version"
)

const (
	AppVersion       = "4.0.2"
	githubReleaseAPI = "https://api.github.com/repos/Th3Monarch/CraftDeck-V4/releases/latest"
	updateCacheTTL   = 10 * time.Minute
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

	resp, err := http.DefaultClient.Do(req)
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
	}
	if err := json.NewDecoder(resp.Body).Decode(&rel); err != nil || rel.TagName == "" {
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

	updateCacheMu.Lock()
	updateCacheVal = res
	updateCacheTill = time.Now().Add(updateCacheTTL)
	updateCacheMu.Unlock()
	return res
}
