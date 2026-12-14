package downloader

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"minecraft-server-manager/internal/model"
	"minecraft-server-manager/internal/version"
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
	var data []fabricLoaderEntry
	url := fmt.Sprintf("%s/versions/loader/%s", fabricMetaURL, mcVersion)
	if err := s.client.FetchJSON(ctx, url, true, &data); err != nil {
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
	loaderVer := strings.TrimSpace(req.Build)
	if loaderVer == "" || strings.EqualFold(loaderVer, "latest") {
		builds, err := s.getFabricBuilds(ctx, req.MCVersion)
		if err != nil || len(builds) == 0 {
			return installResult{}, fmt.Errorf("no se encontraron loaders de Fabric para %s", req.MCVersion)
		}
		loaderVer = builds[0].ID
	}

	installerVer, _ := s.getLatestFabricInstaller(ctx)
	jarName := fmt.Sprintf("fabric-server-mc.%s-loader.%s-launcher.%s.jar", req.MCVersion, loaderVer, installerVer)
	destPath := filepath.Join(req.Dir, jarName)

	// Fabric Meta API provides a direct executable server launcher JAR (downloads MC server on first launch)
	directURL := fmt.Sprintf("%s/versions/loader/%s/%s/%s/server/jar", fabricMetaURL, req.MCVersion, loaderVer, installerVer)
	if err := s.client.DownloadFile(ctx, directURL, destPath, jarName, nil, onProgress); err != nil {
		return installResult{}, err
	}

	return installResult{
		LaunchMode: model.LaunchModeJar,
		JarFile:    jarName,
		Build:      loaderVer,
	}, nil
}
