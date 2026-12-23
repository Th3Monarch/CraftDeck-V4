package downloader

import (
	"context"
	"fmt"
	"net/url"
	"strings"

	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/model"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/version"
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
	safeVer, err := validateSafeIdent(mcVersion)
	if err != nil {
		return nil, err
	}
	var info purpurVersionInfo
	endpoint := fmt.Sprintf("%s/%s", purpurBaseURL, url.PathEscape(safeVer))
	if err := s.client.FetchJSON(ctx, endpoint, true, &info); err != nil {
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
	safeVer, err := validateSafeIdent(req.MCVersion)
	if err != nil {
		return installResult{}, err
	}
	build := strings.TrimSpace(req.Build)
	if build == "" {
		build = "latest"
	}
	safeBuild, err := validateSafeIdent(build)
	if err != nil {
		return installResult{}, err
	}
	md5Hex, err := s.fetchPurpurBuildMD5(ctx, safeVer, safeBuild)
	if err != nil {
		return installResult{}, err
	}
	jarName := fmt.Sprintf("purpur-%s-%s.jar", safeVer, safeBuild)
	destPath, err := safeResolveInDir(req.Dir, jarName)
	if err != nil {
		return installResult{}, err
	}
	dlURL := fmt.Sprintf("%s/%s/%s/download", purpurBaseURL, url.PathEscape(safeVer), url.PathEscape(safeBuild))
	csum := &ChecksumSpec{Algorithm: "md5", Expected: md5Hex}

	if err := s.client.DownloadFile(ctx, dlURL, destPath, jarName, csum, onProgress); err != nil {
		return installResult{}, err
	}

	return installResult{
		LaunchMode: model.LaunchModeJar,
		JarFile:    jarName,
		Build:      safeBuild,
	}, nil
}
