package downloader

import (
	"context"
	"fmt"
	"sort"

	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/model"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/safenet"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/version"
)

const mojangManifestURL = "https://launchermeta.mojang.com/mc/game/version_manifest_v2.json"

type mojangManifest struct {
	Versions []mojangVersionEntry `json:"versions"`
}

type mojangVersionEntry struct {
	ID          string `json:"id"`
	Type        string `json:"type"`
	URL         string `json:"url"`
	ReleaseTime string `json:"releaseTime"`
}

type mojangVersionDetail struct {
	Downloads struct {
		Server *mojangArtifact `json:"server"`
		Client *mojangArtifact `json:"client"`
	} `json:"downloads"`
}

type mojangArtifact struct {
	SHA1 string `json:"sha1"`
	Size int64  `json:"size"`
	URL  string `json:"url"`
}

func (s *Service) getVanillaVersions(ctx context.Context) ([]model.VersionEntry, error) {
	var manifest mojangManifest
	if err := s.client.FetchJSON(ctx, mojangManifestURL, true, &manifest); err != nil {
		return nil, err
	}

	sort.SliceStable(manifest.Versions, func(i, j int) bool {
		return manifest.Versions[i].ReleaseTime > manifest.Versions[j].ReleaseTime
	})

	out := make([]model.VersionEntry, 0, len(manifest.Versions))
	for _, v := range manifest.Versions {
		minJ, recJ := version.JavaRequirement(v.ID)
		out = append(out, model.VersionEntry{
			ID:      v.ID,
			Type:    v.Type,
			MinJava: minJ,
			RecJava: recJ,
		})
	}
	return out, nil
}

func (s *Service) getVanillaDetail(ctx context.Context, mcVersion string) (*mojangVersionDetail, error) {
	var manifest mojangManifest
	if err := s.client.FetchJSON(ctx, mojangManifestURL, true, &manifest); err != nil {
		return nil, err
	}
	for _, entry := range manifest.Versions {
		if entry.ID == mcVersion {
			if _, uerr := safenet.ValidateHTTPSURL(entry.URL, allowedDownloaderHosts); uerr != nil {
				return nil, fmt.Errorf("URL de manifiesto Mojang no permitida: %w", uerr)
			}
			var detail mojangVersionDetail
			if err := s.client.FetchJSON(ctx, entry.URL, true, &detail); err != nil {
				return nil, err
			}
			return &detail, nil
		}
	}
	return nil, fmt.Errorf("versión Vanilla no encontrada: %s", mcVersion)
}

func (s *Service) installVanilla(ctx context.Context, req model.CreateServerRequest, onProgress ProgressFn) (installResult, error) {
	safeVer, err := validateSafeIdent(req.MCVersion)
	if err != nil {
		return installResult{}, err
	}
	detail, err := s.getVanillaDetail(ctx, safeVer)
	if err != nil {
		return installResult{}, err
	}
	if detail.Downloads.Server == nil || detail.Downloads.Server.URL == "" {
		return installResult{}, fmt.Errorf("Mojang no dispone de servidor descargable para %s", safeVer)
	}
	if detail.Downloads.Server.SHA1 == "" {
		return installResult{}, fmt.Errorf("Mojang no incluye hash SHA-1 para el servidor %s", safeVer)
	}

	jarName := fmt.Sprintf("minecraft_server_%s.jar", safeVer)
	destPath, err := safeResolveInDir(req.Dir, jarName)
	if err != nil {
		return installResult{}, err
	}
	csum := &ChecksumSpec{Algorithm: "sha1", Expected: detail.Downloads.Server.SHA1}

	if err := s.client.DownloadFile(ctx, detail.Downloads.Server.URL, destPath, jarName, csum, onProgress); err != nil {
		return installResult{}, err
	}

	if req.DownloadCli && detail.Downloads.Client != nil && detail.Downloads.Client.URL != "" && detail.Downloads.Client.SHA1 != "" {
		cliName := fmt.Sprintf("minecraft_client_%s.jar", safeVer)
		if cliPath, perr := safeResolveInDir(req.Dir, cliName); perr == nil {
			cliSum := &ChecksumSpec{Algorithm: "sha1", Expected: detail.Downloads.Client.SHA1}
			_ = s.client.DownloadFile(ctx, detail.Downloads.Client.URL, cliPath, cliName, cliSum, onProgress)
		}
	}

	return installResult{
		LaunchMode: model.LaunchModeJar,
		JarFile:    jarName,
		Build:      "official",
	}, nil
}
