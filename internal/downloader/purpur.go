package downloader

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"minecraft-server-manager/internal/model"
	"minecraft-server-manager/internal/version"
)

const purpurBaseURL = "https://api.purpurmc.org/v2/purpur"

type purpurProject struct {
	Versions []string `json:"versions"`
}

type purpurVersionInfo struct {
	Builds struct {
		Latest string   `json:"latest"`
		All    []string `json:"all"`
	} `json:"builds"`
}

func (s *Service) getPurpurVersions(ctx context.Context) ([]model.VersionEntry, error) {
	var proj purpurProject
	if err := s.client.FetchJSON(ctx, purpurBaseURL, true, &proj); err != nil {
		return nil, err
	}

	vers := make([]string, len(proj.Versions))
	copy(vers, proj.Versions)
	version.SortDesc(vers)

	out := make([]model.VersionEntry, 0, len(vers))
	for _, v := range vers {
		minJ, recJ := version.JavaRequirement(v)
		out = append(out, model.VersionEntry{
			ID:      v,
			Type:    "release",
			MinJava: minJ,
			RecJava: recJ,
		})
	}
	return out, nil
}

func (s *Service) getPurpurBuilds(ctx context.Context, mcVersion string) ([]model.BuildEntry, error) {
	var info purpurVersionInfo
	url := fmt.Sprintf("%s/%s", purpurBaseURL, mcVersion)
	if err := s.client.FetchJSON(ctx, url, true, &info); err != nil {
		return nil, err
	}

	out := make([]model.BuildEntry, 0, len(info.Builds.All))
	// Reverse so newest build is first
	for i := len(info.Builds.All) - 1; i >= 0; i-- {
		b := info.Builds.All[i]
		rec := b == info.Builds.Latest || (info.Builds.Latest == "" && i == len(info.Builds.All)-1)
		out = append(out, model.BuildEntry{
			ID:          b,
			Label:       fmt.Sprintf("Build #%s", b),
			Channel:     "stable",
			Recommended: rec,
		})
	}
	if len(out) == 0 {
		out = append(out, model.BuildEntry{
			ID:          "latest",
			Label:       "Último build (latest)",
			Channel:     "latest",
			Recommended: true,
		})
	}
	return out, nil
}

func (s *Service) installPurpur(ctx context.Context, req model.CreateServerRequest, onProgress ProgressFn) (installResult, error) {
	build := strings.TrimSpace(req.Build)
	if build == "" {
		build = "latest"
	}
	jarName := fmt.Sprintf("purpur-%s-%s.jar", req.MCVersion, build)
	destPath := filepath.Join(req.Dir, jarName)
	url := fmt.Sprintf("%s/%s/%s/download", purpurBaseURL, req.MCVersion, build)

	if err := s.client.DownloadFile(ctx, url, destPath, jarName, nil, onProgress); err != nil {
		return installResult{}, err
	}

	return installResult{
		LaunchMode: model.LaunchModeJar,
		JarFile:    jarName,
		Build:      build,
	}, nil
}
