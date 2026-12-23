package downloader

import (
	"context"
	"encoding/xml"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/model"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/store"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/version"
)

const neoForgeMavenURL = "https://maven.neoforged.net/releases/net/neoforged/neoforge"

type mavenMetadata struct {
	Versioning struct {
		Versions struct {
			Version []string `xml:"version"`
		} `xml:"versions"`
	} `xml:"versioning"`
}

// neoForgeVersionToMC maps a NeoForge Maven version to its target Minecraft version.
// Examples:
//   - "20.4.237"        -> "1.20.4"
//   - "21.0.167"        -> "1.21"
//   - "21.1.219"        -> "1.21.1"
//   - "26.1.0.10-beta"  -> "26.1"
//   - "26.1.2.11"       -> "26.1.2"
//   - "26.4.0.31-beta"  -> "26.4"
func neoForgeVersionToMC(nfVer string) string {
	// Strip pre-release suffix (-beta, -alpha, +snapshot)
	base := nfVer
	if idx := strings.IndexAny(base, "-+"); idx > 0 {
		base = base[:idx]
	}
	parts := strings.Split(base, ".")
	if len(parts) < 3 {
		return ""
	}
	first, err := strconv.Atoi(parts[0])
	if err != nil || first == 0 {
		return ""
	}

	// CalVer 26.x+ format: <year>.<release>.<hotfix>.<nfBuild>
	if first >= 26 && len(parts) >= 4 {
		if parts[2] == "0" {
			return fmt.Sprintf("%s.%s", parts[0], parts[1])
		}
		return fmt.Sprintf("%s.%s.%s", parts[0], parts[1], parts[2])
	}

	// Legacy NeoForge 20.x–21.x format: <mcMinor>.<mcPatch>.<nfBuild>
	if parts[1] == "0" {
		return fmt.Sprintf("1.%s", parts[0])
	}
	return fmt.Sprintf("1.%s.%s", parts[0], parts[1])
}

func (s *Service) fetchNeoForgeAllVersions(ctx context.Context) ([]string, error) {
	raw, err := s.client.FetchBytes(ctx, neoForgeMavenURL+"/maven-metadata.xml", true)
	if err != nil {
		return nil, err
	}
	var meta mavenMetadata
	if err := xml.Unmarshal(raw, &meta); err != nil {
		return nil, fmt.Errorf("XML de NeoForge inválido: %w", err)
	}
	return meta.Versioning.Versions.Version, nil
}

func (s *Service) getNeoForgeVersions(ctx context.Context) ([]model.VersionEntry, error) {
	all, err := s.fetchNeoForgeAllVersions(ctx)
	if err != nil {
		return nil, err
	}

	seen := make(map[string]bool)
	mcList := make([]string, 0, 32)
	for _, nfVer := range all {
		mc := neoForgeVersionToMC(nfVer)
		if mc == "" || seen[mc] {
			continue
		}
		seen[mc] = true
		mcList = append(mcList, mc)
	}

	version.SortDesc(mcList)

	out := make([]model.VersionEntry, 0, len(mcList))
	for _, v := range mcList {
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

func (s *Service) getNeoForgeBuilds(ctx context.Context, mcVersion string) ([]model.BuildEntry, error) {
	all, err := s.fetchNeoForgeAllVersions(ctx)
	if err != nil {
		return nil, err
	}

	matched := make([]string, 0, 32)
	for _, nfVer := range all {
		if neoForgeVersionToMC(nfVer) == mcVersion {
			matched = append(matched, nfVer)
		}
	}

	// Maven lists oldest -> newest; reverse so newest is first.
	out := make([]model.BuildEntry, 0, len(matched))
	recMarked := false
	for i := len(matched) - 1; i >= 0; i-- {
		v := matched[i]
		lower := strings.ToLower(v)
		ch := "stable"
		if strings.Contains(lower, "alpha") {
			ch = "alpha"
		} else if strings.Contains(lower, "beta") || strings.Contains(lower, "snapshot") {
			ch = "beta"
		}
		rec := false
		if !recMarked && ch == "stable" {
			rec = true
			recMarked = true
		}
		label := v
		if ch != "stable" {
			label = fmt.Sprintf("%s (%s)", v, strings.ToUpper(ch))
		}
		out = append(out, model.BuildEntry{
			ID:          v,
			Label:       label,
			Channel:     ch,
			Recommended: rec,
		})
		// Cap list to latest 50 builds to keep UI snappy
		if len(out) >= 50 {
			break
		}
	}
	if !recMarked && len(out) > 0 {
		out[0].Recommended = true
	}
	return out, nil
}

func (s *Service) installNeoForge(ctx context.Context, req model.CreateServerRequest, onProgress ProgressFn) (installResult, error) {
	safeVer, err := validateSafeIdent(req.MCVersion)
	if err != nil {
		return installResult{}, err
	}
	nfVer := strings.TrimSpace(req.Build)
	if nfVer == "" || strings.EqualFold(nfVer, "latest") {
		builds, err := s.getNeoForgeBuilds(ctx, safeVer)
		if err != nil || len(builds) == 0 {
			return installResult{}, fmt.Errorf("no hay builds de NeoForge para %s", safeVer)
		}
		nfVer = builds[0].ID
		for _, b := range builds {
			if b.Recommended {
				nfVer = b.ID
				break
			}
		}
	}
	safeNFVer, err := validateSafeIdent(nfVer)
	if err != nil {
		return installResult{}, err
	}

	installerName := fmt.Sprintf("neoforge-%s-installer.jar", safeNFVer)
	installerPath, err := safeResolveInDir(req.Dir, installerName)
	if err != nil {
		return installResult{}, err
	}
	installerURL := fmt.Sprintf("%s/%s/%s", neoForgeMavenURL, safeNFVer, installerName)
	csum, err := s.fetchMavenChecksum(ctx, installerURL)
	if err != nil {
		return installResult{}, err
	}

	if err := s.client.DownloadFile(ctx, installerURL, installerPath, installerName, csum, onProgress); err != nil {
		return installResult{}, err
	}
	defer func() {
		_ = os.Remove(installerPath)
		_ = os.Remove(installerPath + ".log")
	}()

	javaBin, err := resolveJavaBinary(req.MCVersion, req.JavaPath)
	if err != nil {
		return installResult{}, err
	}

	if err := runServerInstaller(ctx, javaBin, installerPath, req.Dir, "NeoForge", onProgress); err != nil {
		return installResult{}, err
	}

	if argsFile, _, _ := store.FindModernArgsFile(req.Dir); argsFile != "" {
		return installResult{
			LaunchMode: model.LaunchModeArgsFile,
			ArgsFile:   argsFile,
			Build:      nfVer,
		}, nil
	}

	return installResult{}, fmt.Errorf("el instalador de NeoForge finalizó pero no se encontró win_args.txt en %s", req.Dir)
}
