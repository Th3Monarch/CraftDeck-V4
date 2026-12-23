package downloader

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/model"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/safenet"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/version"
)

// PaperMC Fill v3 API (v2 was sunset on July 1, 2026)
const paperV3BaseURL = "https://fill.papermc.io/v3/projects/paper"

type paperV3Project struct {
	Versions map[string][]string `json:"versions"`
}

type paperV3Build struct {
	ID        int    `json:"id"`
	Channel   string `json:"channel"`
	Downloads map[string]struct {
		Name      string `json:"name"`
		Checksums struct {
			SHA256 string `json:"sha256"`
		} `json:"checksums"`
		Size int64  `json:"size"`
		URL  string `json:"url"`
	} `json:"downloads"`
}

func (s *Service) getPaperVersions(ctx context.Context) ([]model.VersionEntry, error) {
	var proj paperV3Project
	if err := s.client.FetchJSON(ctx, paperV3BaseURL, true, &proj); err != nil {
		return nil, err
	}

	seen := make(map[string]bool)
	rawVersions := make([]string, 0, 64)
	for _, list := range proj.Versions {
		for _, v := range list {
			if !seen[v] {
				seen[v] = true
				rawVersions = append(rawVersions, v)
			}
		}
	}

	version.SortDesc(rawVersions)

	out := make([]model.VersionEntry, 0, len(rawVersions))
	for _, v := range rawVersions {
		vType := "release"
		if strings.Contains(v, "-") {
			vType = "snapshot"
		}
		minJ, recJ := version.JavaRequirement(v)
		out = append(out, model.VersionEntry{
			ID:      v,
			Type:    vType,
			MinJava: minJ,
			RecJava: recJ,
		})
	}
	return out, nil
}

func (s *Service) fetchPaperBuildsRaw(ctx context.Context, mcVersion string) ([]paperV3Build, error) {
	safeVer, err := validateSafeIdent(mcVersion)
	if err != nil {
		return nil, err
	}
	endpoint := fmt.Sprintf("%s/versions/%s/builds", paperV3BaseURL, url.PathEscape(safeVer))
	var builds []paperV3Build
	if err := s.client.FetchJSON(ctx, endpoint, true, &builds); err != nil {
		return nil, err
	}
	return builds, nil
}

func (s *Service) getPaperBuilds(ctx context.Context, mcVersion string) ([]model.BuildEntry, error) {
	raw, err := s.fetchPaperBuildsRaw(ctx, mcVersion)
	if err != nil {
		return nil, err
	}

	out := make([]model.BuildEntry, 0, len(raw))
	recommendedMarked := false
	// Fill v3 returns newest builds first.
	for _, b := range raw {
		if _, ok := b.Downloads["server:default"]; !ok {
			continue
		}
		ch := strings.ToLower(b.Channel)
		if ch == "" {
			ch = "stable"
		}
		idStr := strconv.Itoa(b.ID)
		label := fmt.Sprintf("Build #%d", b.ID)
		if ch != "stable" && ch != "default" {
			label = fmt.Sprintf("Build #%d (%s)", b.ID, strings.ToUpper(ch))
		}
		rec := false
		if !recommendedMarked && (ch == "stable" || ch == "default") {
			rec = true
			recommendedMarked = true
		}
		out = append(out, model.BuildEntry{
			ID:          idStr,
			Label:       label,
			Channel:     ch,
			Recommended: rec,
		})
	}
	// If no stable build exists (e.g. brand new MC release in ALPHA/BETA), mark newest build as recommended.
	if !recommendedMarked && len(out) > 0 {
		out[0].Recommended = true
	}
	return out, nil
}

func (s *Service) installPaper(ctx context.Context, req model.CreateServerRequest, onProgress ProgressFn) (installResult, error) {
	raw, err := s.fetchPaperBuildsRaw(ctx, req.MCVersion)
	if err != nil {
		return installResult{}, err
	}
	if len(raw) == 0 {
		return installResult{}, fmt.Errorf("no hay builds disponibles de PaperMC para %s", req.MCVersion)
	}

	var chosen *paperV3Build
	if req.Build == "" || strings.EqualFold(req.Build, "latest") {
		for i := range raw {
			ch := strings.ToUpper(raw[i].Channel)
			if _, ok := raw[i].Downloads["server:default"]; ok && (ch == "STABLE" || ch == "DEFAULT") {
				chosen = &raw[i]
				break
			}
		}
		if chosen == nil {
			chosen = &raw[0]
		}
	} else {
		wantID, _ := strconv.Atoi(req.Build)
		for i := range raw {
			if raw[i].ID == wantID {
				chosen = &raw[i]
				break
			}
		}
	}

	if chosen == nil {
		return installResult{}, fmt.Errorf("build #%s de PaperMC no encontrado para %s", req.Build, req.MCVersion)
	}

	safeVer, err := validateSafeIdent(req.MCVersion)
	if err != nil {
		return installResult{}, err
	}
	dl, ok := chosen.Downloads["server:default"]
	if !ok || dl.URL == "" {
		return installResult{}, fmt.Errorf("el build #%d no tiene enlace server:default", chosen.ID)
	}
	if _, err := safenet.ValidateHTTPSURL(dl.URL, allowedDownloaderHosts); err != nil {
		return installResult{}, fmt.Errorf("URL de descarga PaperMC no permitida: %w", err)
	}

	jarName := dl.Name
	if jarName == "" {
		jarName = fmt.Sprintf("paper-%s-%d.jar", safeVer, chosen.ID)
	}
	safeJar, err := validateSafeJarName(jarName)
	if err != nil {
		return installResult{}, fmt.Errorf("nombre de archivo PaperMC inválido: %w", err)
	}
	destPath, err := safeResolveInDir(req.Dir, safeJar)
	if err != nil {
		return installResult{}, err
	}
	if strings.TrimSpace(dl.Checksums.SHA256) == "" {
		return installResult{}, fmt.Errorf("el build #%d de PaperMC no incluye checksum SHA-256", chosen.ID)
	}
	csum := &ChecksumSpec{Algorithm: "sha256", Expected: dl.Checksums.SHA256}

	if err := s.client.DownloadFile(ctx, dl.URL, destPath, safeJar, csum, onProgress); err != nil {
		return installResult{}, err
	}

	return installResult{
		LaunchMode: model.LaunchModeJar,
		JarFile:    safeJar,
		Build:      strconv.Itoa(chosen.ID),
	}, nil
}
