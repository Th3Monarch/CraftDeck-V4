package downloader

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"strings"

	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/model"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/version"
)

const fabricMetaURL = "https://meta.fabricmc.net/v2"

type fabricGameVersion struct {
	Version string `json:"version"`
	Stable  bool   `json:"stable"`
}

type fabricLoaderEntry struct {
	Loader struct {
		Version string `json:"version"`
		Stable  bool   `json:"stable"`
	} `json:"loader"`
}

type fabricInstallerEntry struct {
	Version string `json:"version"`
	Stable  bool   `json:"stable"`
}

func (s *Service) getFabricVersions(ctx context.Context) ([]model.VersionEntry, error) {
	var data []fabricGameVersion
	if err := s.client.FetchJSON(ctx, fabricMetaURL+"/versions/game", true, &data); err != nil {
		return nil, err
	}

	out := make([]model.VersionEntry, 0, len(data))
	seen := make(map[string]bool)
	for _, entry := range data {
		if seen[entry.Version] {
			continue
		}
		seen[entry.Version] = true
		vType := "snapshot"
		if entry.Stable {
			vType = "release"
		}
		minJ, recJ := version.JavaRequirement(entry.Version)
		out = append(out, model.VersionEntry{
			ID:      entry.Version,
			Type:    vType,
			MinJava: minJ,
			RecJava: recJ,
		})
	}
	return out, nil
}

func (s *Service) getFabricBuilds(ctx context.Context, mcVersion string) ([]model.BuildEntry, error) {
	safeVer, err := validateSafeIdent(mcVersion)
	if err != nil {
		return nil, err
	}
	var data []fabricLoaderEntry
	endpoint := fmt.Sprintf("%s/versions/loader/%s", fabricMetaURL, url.PathEscape(safeVer))
	if err := s.client.FetchJSON(ctx, endpoint, true, &data); err != nil {
		return nil, err
	}

	out := make([]model.BuildEntry, 0, len(data))
	seen := make(map[string]bool)
	recMarked := false
	for _, entry := range data {
		lv := entry.Loader.Version
		if seen[lv] {
			continue
		}
		seen[lv] = true
		ch := "beta"
		if entry.Loader.Stable {
			ch = "stable"
		}
		rec := false
		if !recMarked && entry.Loader.Stable {
			rec = true
			recMarked = true
		}
		out = append(out, model.BuildEntry{
			ID:          lv,
			Label:       fmt.Sprintf("Loader %s", lv),
			Channel:     ch,
			Recommended: rec,
		})
	}
	if !recMarked && len(out) > 0 {
		out[0].Recommended = true
	}
	return out, nil
}

func (s *Service) getLatestFabricInstaller(ctx context.Context) (string, error) {
	var list []fabricInstallerEntry
	if err := s.client.FetchJSON(ctx, fabricMetaURL+"/versions/installer", true, &list); err != nil {
		return "1.1.2", nil
	}
	for _, item := range list {
		if item.Stable {
			return item.Version, nil
		}
	}
	if len(list) > 0 {
		return list[0].Version, nil
	}
	return "1.1.2", nil
}

func (s *Service) installFabric(ctx context.Context, req model.CreateServerRequest, onProgress ProgressFn) (installResult, error) {
	safeVer, err := validateSafeIdent(req.MCVersion)
	if err != nil {
		return installResult{}, err
	}
	loaderVer := strings.TrimSpace(req.Build)
	if loaderVer == "" || strings.EqualFold(loaderVer, "latest") {
		builds, err := s.getFabricBuilds(ctx, safeVer)
		if err != nil || len(builds) == 0 {
			return installResult{}, fmt.Errorf("no se encontraron loaders de Fabric para %s", safeVer)
		}
		loaderVer = builds[0].ID
	}
	safeLoaderVer, err := validateSafeIdent(loaderVer)
	if err != nil {
		return installResult{}, err
	}

	installerVer, _ := s.getLatestFabricInstaller(ctx)
	safeInstVer, err := validateSafeIdent(installerVer)
	if err != nil {
		return installResult{}, err
	}
	jarName := fmt.Sprintf("fabric-server-mc.%s-loader.%s-launcher.%s.jar", safeVer, safeLoaderVer, safeInstVer)
	destPath, err := safeResolveInDir(req.Dir, jarName)
	if err != nil {
		return installResult{}, err
	}

	// Fabric Meta API provides a direct executable server launcher JAR without a published digest
	directURL := fmt.Sprintf("%s/versions/loader/%s/%s/%s/server/jar", fabricMetaURL, url.PathEscape(safeVer), url.PathEscape(safeLoaderVer), url.PathEscape(safeInstVer))
	if err := s.client.DownloadFileUnverifiedSize(ctx, directURL, destPath, jarName, 0, onProgress); err != nil {
		return installResult{}, err
	}
	if err := verifyFabricLauncherJarVersion(destPath, safeVer); err != nil {
		_ = os.Remove(destPath)
		return installResult{}, err
	}

	return installResult{
		LaunchMode: model.LaunchModeJar,
		JarFile:    jarName,
		Build:      safeLoaderVer,
	}, nil
}
