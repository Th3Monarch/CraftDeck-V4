package downloader

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/model"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/store"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/version"
)

const (
	forgePromosURL = "https://files.minecraftforge.net/net/minecraftforge/forge/promotions_slim.json"
	forgeMavenURL  = "https://maven.minecraftforge.net/net/minecraftforge/forge"
)

type forgePromos struct {
	Promos map[string]string `json:"promos"`
}

func (s *Service) getForgeVersions(ctx context.Context) ([]model.VersionEntry, error) {
	var data forgePromos
	if err := s.client.FetchJSON(ctx, forgePromosURL, true, &data); err != nil {
		return nil, err
	}

	seen := make(map[string]bool)
	vers := make([]string, 0, len(data.Promos))
	for key := range data.Promos {
		idx := strings.LastIndex(key, "-")
		if idx <= 0 {
			continue
		}
		mcVer := key[:idx]
		p := version.Parse(mcVer)
		if !p.Valid {
			continue
		}
		if !seen[mcVer] {
			seen[mcVer] = true
			vers = append(vers, mcVer)
		}
	}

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

func (s *Service) getForgeBuilds(ctx context.Context, mcVersion string) ([]model.BuildEntry, error) {
	var data forgePromos
	if err := s.client.FetchJSON(ctx, forgePromosURL, true, &data); err != nil {
		return nil, err
	}

	var out []model.BuildEntry
	recKey := mcVersion + "-recommended"
	latKey := mcVersion + "-latest"

	if recVer, ok := data.Promos[recKey]; ok {
		out = append(out, model.BuildEntry{
			ID:          recVer,
			Label:       fmt.Sprintf("Recomendado (%s)", recVer),
			Channel:     "recommended",
			Recommended: true,
		})
	}
	if latVer, ok := data.Promos[latKey]; ok {
		// Avoid duplicate if recommended == latest
		if len(out) == 0 || out[0].ID != latVer {
			out = append(out, model.BuildEntry{
				ID:          latVer,
				Label:       fmt.Sprintf("Último (%s)", latVer),
				Channel:     "latest",
				Recommended: len(out) == 0,
			})
		}
	}
	return out, nil
}

func (s *Service) installForge(ctx context.Context, req model.CreateServerRequest, onProgress ProgressFn) (installResult, error) {
	safeVer, err := validateSafeIdent(req.MCVersion)
	if err != nil {
		return installResult{}, err
	}
	forgeVer := strings.TrimSpace(req.Build)
	if forgeVer == "" || strings.EqualFold(forgeVer, "latest") {
		builds, err := s.getForgeBuilds(ctx, safeVer)
		if err != nil || len(builds) == 0 {
			return installResult{}, fmt.Errorf("no hay builds de Forge para %s", safeVer)
		}
		forgeVer = builds[0].ID
	}
	safeForgeVer, err := validateSafeIdent(forgeVer)
	if err != nil {
		return installResult{}, err
	}

	fullVer := fmt.Sprintf("%s-%s", safeVer, safeForgeVer)
	installerName := fmt.Sprintf("forge-%s-installer.jar", fullVer)
	installerPath, err := safeResolveInDir(req.Dir, installerName)
	if err != nil {
		return installResult{}, err
	}
	installerURL := fmt.Sprintf("%s/%s/%s", forgeMavenURL, fullVer, installerName)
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

	if err := runServerInstaller(ctx, javaBin, installerPath, req.Dir, "Forge", onProgress); err != nil {
		return installResult{}, err
	}

	// Modern Forge (1.17+ / 26.x) generates libraries/.../win_args.txt
	if argsFile, _, _ := store.FindModernArgsFile(req.Dir); argsFile != "" {
		return installResult{
			LaunchMode: model.LaunchModeArgsFile,
			ArgsFile:   argsFile,
			Build:      forgeVer,
		}, nil
	}

	// Legacy Forge (<= 1.16.5) generates forge-<fullVer>.jar or universal jar in server dir
	jarFile := store.FindServerJar(req.Dir)
	if jarFile == "" {
		return installResult{}, fmt.Errorf("el instalador de Forge finalizó pero no se encontró el archivo de arranque en %s", req.Dir)
	}
	return installResult{
		LaunchMode: model.LaunchModeJar,
		JarFile:    jarFile,
		Build:      forgeVer,
	}, nil
}
