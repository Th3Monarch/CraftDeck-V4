package downloader

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"

	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/model"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/safenet"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/store"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/version"
)

const (
	mcjarsAPIBase       = "https://mcjars.app/api/v2"
	maxUnzipTotalBytes  = 2 * 1024 * 1024 * 1024 // 2 GB zip-bomb safety cap
	maxUnzipFileEntries = 20000
	maxMCJarsStages     = 10
	maxMCJarsSteps      = 50
)

var (
	paperObjectSHA256Re  = regexp.MustCompile(`^/v1/objects/([0-9a-fA-F]{64})/`)
	mojangObjectSHA1Re   = regexp.MustCompile(`^/v1/objects/([0-9a-fA-F]{40})/`)
	purpurDownloadPathRe = regexp.MustCompile(`^/v2/purpur/([^/]+)/([^/]+)/download$`)
)

func extractEmbeddedHashFromURL(rawURL string) *ChecksumSpec {
	u, err := url.Parse(rawURL)
	if err != nil {
		return nil
	}
	host := strings.ToLower(u.Hostname())
	if host == "fill-data.papermc.io" {
		if m := paperObjectSHA256Re.FindStringSubmatch(u.Path); m != nil {
			return &ChecksumSpec{Algorithm: "sha256", Expected: m[1]}
		}
	}
	if host == "piston-data.mojang.com" || host == "launcher.mojang.com" {
		if m := mojangObjectSHA1Re.FindStringSubmatch(u.Path); m != nil {
			return &ChecksumSpec{Algorithm: "sha1", Expected: m[1]}
		}
	}
	return nil
}

type mcjarsVersionsResponse struct {
	Success bool                         `json:"success"`
	Builds  map[string]mcjarsVersionMeta `json:"builds"`
}

type mcjarsVersionMeta struct {
	Type      string       `json:"type"` // "RELEASE" | "SNAPSHOT"
	Supported bool         `json:"supported"`
	Java      int          `json:"java"`
	Builds    int          `json:"builds"`
	Created   string       `json:"created"`
	Latest    *mcjarsBuild `json:"latest"`
}

type mcjarsBuildsResponse struct {
	Success bool          `json:"success"`
	Builds  []mcjarsBuild `json:"builds"`
}

type mcjarsBuild struct {
	ID               int                  `json:"id"`
	UUID             string               `json:"uuid"`
	VersionID        string               `json:"versionId"`
	ProjectVersionID string               `json:"projectVersionId"`
	Type             string               `json:"type"`
	Experimental     bool                 `json:"experimental"`
	Name             string               `json:"name"`
	BuildNumber      int                  `json:"buildNumber"`
	Java             *int                 `json:"java"`
	JarURL           string               `json:"jarUrl"`
	JarSize          int64                `json:"jarSize"`
	ZipURL           string               `json:"zipUrl"`
	ZipSize          int64                `json:"zipSize"`
	Installation     [][]mcjarsInstallStep `json:"installation"`
	Changes          []string             `json:"changes"`
	Created          string               `json:"created"`
}

type mcjarsInstallStep struct {
	Type     string `json:"type"`     // "download" | "unzip" | "remove"
	URL      string `json:"url"`      // download
	File     string `json:"file"`     // download, unzip
	Size     int64  `json:"size"`     // download
	Location string `json:"location"` // unzip, remove
}

// mcjarsTypeFor maps CraftDeck's internal ServerType to the official MCJars API v2 type identifier.
func mcjarsTypeFor(t model.ServerType) (string, bool) {
	switch t {
	case model.TypeVanilla:
		return "VANILLA", true
	case model.TypePaperMC:
		return "PAPER", true
	case model.TypePurpur:
		return "PURPUR", true
	case model.TypeFolia:
		return "FOLIA", true
	case model.TypeSpigot:
		return "SPIGOT", true
	case model.TypeFabric:
		return "FABRIC", true
	case model.TypeQuilt:
		return "QUILT", true
	case model.TypeForge:
		return "FORGE", true
	case model.TypeNeoForge:
		return "NEOFORGE", true
	case model.TypeArclight:
		return "ARCLIGHT", true
	case model.TypeMohist:
		return "MOHIST", true
	default:
		return "", false
	}
}

func mcjarsBuildID(b mcjarsBuild) string {
	if s := strings.TrimSpace(b.ProjectVersionID); s != "" {
		return s
	}
	if b.BuildNumber > 0 && (b.Type == "PAPER" || b.Type == "PURPUR" || b.Type == "FOLIA" || b.Type == "SPIGOT") {
		return strconv.Itoa(b.BuildNumber)
	}
	if s := strings.TrimPrefix(strings.TrimSpace(b.Name), "#"); s != "" {
		return s
	}
	if b.BuildNumber > 0 {
		return strconv.Itoa(b.BuildNumber)
	}
	return strconv.Itoa(b.ID)
}

func arclightSubLoaderOf(id string) string {
	low := strings.ToLower(id)
	switch {
	case strings.Contains(low, "neoforge"):
		return "neoforge"
	case strings.Contains(low, "fabric"):
		return "fabric"
	default:
		return "forge"
	}
}

func mcjarsBuildLabel(b mcjarsBuild) string {
	name := strings.TrimSpace(b.Name)
	id := mcjarsBuildID(b)
	switch b.Type {
	case "PAPER", "PURPUR", "FOLIA", "SPIGOT":
		if strings.HasPrefix(name, "#") {
			return "Build " + name
		}
		return "Build #" + id
	case "FABRIC":
		return "Fabric " + id
	case "QUILT":
		return "Quilt " + id
	case "FORGE":
		return "Forge " + id
	case "NEOFORGE":
		return "NeoForge " + id
	case "ARCLIGHT":
		switch arclightSubLoaderOf(id) {
		case "fabric":
			return "Arclight [Fabric] " + id
		case "neoforge":
			return "Arclight [NeoForge] " + id
		default:
			return "Arclight [Forge] " + id
		}
	case "MOHIST":
		return "Mohist " + id
	default:
		if name != "" {
			return name
		}
		return "Build " + id
	}
}

func (s *Service) getMCJarsVersions(ctx context.Context, serverType model.ServerType) ([]model.VersionEntry, error) {
	apiType, ok := mcjarsTypeFor(serverType)
	if !ok {
		return nil, fmt.Errorf("tipo no soportado por MCJars: %s", serverType)
	}
	endpoint := fmt.Sprintf("%s/builds/%s", mcjarsAPIBase, apiType)
	var resp mcjarsVersionsResponse
	if err := s.client.FetchJSON(ctx, endpoint, true, &resp); err != nil {
		return nil, err
	}
	if !resp.Success || len(resp.Builds) == 0 {
		return nil, fmt.Errorf("MCJars no devolvió versiones para %s", apiType)
	}

	out := make([]model.VersionEntry, 0, len(resp.Builds))
	for verID, meta := range resp.Builds {
		if strings.TrimSpace(verID) == "" || meta.Builds <= 0 {
			continue
		}
		vType := "release"
		if !strings.EqualFold(meta.Type, "RELEASE") {
			vType = "snapshot"
		}
		minJ, recJ := version.JavaRequirement(verID)
		if meta.Java > 0 {
			if meta.Java > recJ {
				recJ = meta.Java
			}
			if meta.Java > minJ {
				minJ = meta.Java
			}
		}
		out = append(out, model.VersionEntry{
			ID:      verID,
			Type:    vType,
			MinJava: minJ,
			RecJava: recJ,
		})
	}

	sort.Slice(out, func(i, j int) bool {
		return version.Compare(out[i].ID, out[j].ID) > 0
	})
	return out, nil
}

func (s *Service) fetchMCJarsBuildsRaw(ctx context.Context, serverType model.ServerType, mcVersion string) ([]mcjarsBuild, error) {
	safeVer, err := validateSafeIdent(mcVersion)
	if err != nil {
		return nil, err
	}
	apiType, ok := mcjarsTypeFor(serverType)
	if !ok {
		return nil, fmt.Errorf("tipo no soportado por MCJars: %s", serverType)
	}
	endpoint := fmt.Sprintf("%s/builds/%s/%s", mcjarsAPIBase, apiType, url.PathEscape(safeVer))
	var resp mcjarsBuildsResponse
	if err := s.client.FetchJSON(ctx, endpoint, true, &resp); err != nil {
		return nil, err
	}
	if !resp.Success || len(resp.Builds) == 0 {
		return nil, fmt.Errorf("no hay builds disponibles en MCJars para %s %s", apiType, mcVersion)
	}
	return resp.Builds, nil
}

func (s *Service) getMCJarsBuilds(ctx context.Context, serverType model.ServerType, mcVersion string) ([]model.BuildEntry, error) {
	raw, err := s.fetchMCJarsBuildsRaw(ctx, serverType, mcVersion)
	if err != nil {
		return nil, err
	}

	seen := make(map[string]struct{}, len(raw))
	out := make([]model.BuildEntry, 0, len(raw))
	recommendedSet := false
	subCounts := make(map[string]int)
	subRecommended := make(map[string]bool)

	for _, b := range raw {
		id := mcjarsBuildID(b)
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}

		channel := "stable"
		if b.Experimental {
			channel = "beta"
		}

		rec := false
		if serverType == model.TypeArclight {
			sub := arclightSubLoaderOf(id)
			if subCounts[sub] >= 20 {
				continue
			}
			subCounts[sub]++
			if !subRecommended[sub] && !b.Experimental {
				rec = true
				subRecommended[sub] = true
			}
			out = append(out, model.BuildEntry{
				ID:          id,
				Label:       mcjarsBuildLabel(b),
				Channel:     channel,
				Recommended: rec,
			})
			if len(out) >= 60 {
				break
			}
			continue
		}

		if !recommendedSet && !b.Experimental {
			rec = true
			recommendedSet = true
		}

		out = append(out, model.BuildEntry{
			ID:          id,
			Label:       mcjarsBuildLabel(b),
			Channel:     channel,
			Recommended: rec,
		})
		if len(out) >= 40 {
			break
		}
	}

	if serverType == model.TypeArclight {
		// If all builds for a sub-loader are experimental/SNAPSHOT (e.g., 1.21.1, 26.3), mark the newest one as recommended.
		for i := range out {
			sub := arclightSubLoaderOf(out[i].ID)
			if !subRecommended[sub] {
				out[i].Recommended = true
				subRecommended[sub] = true
			}
		}
	} else if !recommendedSet && len(out) > 0 {
		out[0].Recommended = true
	}
	return out, nil
}

func (s *Service) installFromMCJars(ctx context.Context, req model.CreateServerRequest, onProgress ProgressFn) (installResult, error) {
	builds, err := s.fetchMCJarsBuildsRaw(ctx, req.Type, req.MCVersion)
	if err != nil {
		return installResult{}, err
	}

	chosen := builds[0]
	wantBuild := strings.TrimSpace(req.Build)
	if wantBuild == "" || strings.EqualFold(wantBuild, "latest") || strings.EqualFold(wantBuild, "official") {
		// Prefer newest non-experimental build when available
		for _, b := range builds {
			if !b.Experimental {
				chosen = b
				break
			}
		}
	} else {
		found := false
		for _, b := range builds {
			if strings.EqualFold(mcjarsBuildID(b), wantBuild) ||
				strings.EqualFold(strings.TrimPrefix(b.Name, "#"), wantBuild) ||
				strconv.Itoa(b.ID) == wantBuild {
				chosen = b
				found = true
				break
			}
		}
		if !found {
			return installResult{}, fmt.Errorf("build %q no encontrado en MCJars para %s %s", wantBuild, req.Type, req.MCVersion)
		}
	}

	if err := validateMCJarsBuildVersion(chosen, req.MCVersion); err != nil {
		return installResult{}, err
	}

	if err := s.executeMCJarsInstallation(ctx, req.Dir, chosen, onProgress); err != nil {
		return installResult{}, err
	}

	buildID := mcjarsBuildID(chosen)
	if req.Type == model.TypeVanilla {
		buildID = "official"
	}

	// Determine launch mode cleanly after installation
	serverJarPath := filepath.Join(req.Dir, "server.jar")
	if st, err := os.Stat(serverJarPath); err == nil && !st.IsDir() && st.Size() > 0 {
		if req.Type == model.TypeFabric {
			if err := verifyFabricLauncherJarVersion(serverJarPath, req.MCVersion); err != nil {
				_ = os.Remove(serverJarPath)
				return installResult{}, err
			}
		}
		return installResult{
			LaunchMode: model.LaunchModeJar,
			JarFile:    "server.jar",
			Build:      buildID,
		}, nil
	}

	if argsFile, _, _ := store.FindModernArgsFile(req.Dir); argsFile != "" {
		return installResult{
			LaunchMode: model.LaunchModeArgsFile,
			ArgsFile:   argsFile,
			Build:      buildID,
		}, nil
	}

	if jarFile := store.FindServerJar(req.Dir); jarFile != "" {
		if req.Type == model.TypeFabric {
			jarPath := filepath.Join(req.Dir, jarFile)
			if err := verifyFabricLauncherJarVersion(jarPath, req.MCVersion); err != nil {
				_ = os.Remove(jarPath)
				return installResult{}, err
			}
		}
		return installResult{
			LaunchMode: model.LaunchModeJar,
			JarFile:    jarFile,
			Build:      buildID,
		}, nil
	}

	return installResult{}, errors.New("la instalación desde MCJars terminó pero no se encontró server.jar ni win_args.txt")
}

func validateMCJarsBuildVersion(chosen mcjarsBuild, expectedMCVersion string) error {
	got := strings.TrimSpace(chosen.VersionID)
	want := strings.TrimSpace(expectedMCVersion)
	if got != "" && want != "" && !strings.EqualFold(got, want) {
		return fmt.Errorf("MCJars devolvió versión %q en lugar de %q", got, want)
	}
	return nil
}

func verifyFabricLauncherJarVersion(jarPath, expectedMCVersion string) error {
	want := strings.TrimSpace(expectedMCVersion)
	if want == "" {
		return nil
	}
	zr, err := zip.OpenReader(jarPath)
	if err != nil {
		return nil
	}
	defer zr.Close()

	for _, f := range zr.File {
		if !strings.EqualFold(strings.TrimSpace(f.Name), "install.properties") {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return nil
		}
		raw, rerr := io.ReadAll(io.LimitReader(rc, 64*1024))
		_ = rc.Close()
		if rerr != nil {
			return nil
		}
		for _, line := range strings.Split(string(raw), "\n") {
			trimmed := strings.TrimSpace(strings.TrimPrefix(line, "\xef\xbb\xbf"))
			if trimmed == "" || strings.HasPrefix(trimmed, "#") {
				continue
			}
			k, v, ok := strings.Cut(trimmed, "=")
			if !ok {
				continue
			}
			if strings.EqualFold(strings.TrimSpace(k), "game-version") {
				got := strings.TrimSpace(v)
				if got != "" && !strings.EqualFold(got, want) {
					return fmt.Errorf("el JAR de Fabric descargado corresponde a Minecraft %s en lugar de %s", got, want)
				}
				return nil
			}
		}
		return nil
	}
	return nil
}

func (s *Service) executeMCJarsInstallation(ctx context.Context, serverDir string, build mcjarsBuild, onProgress ProgressFn) error {
	stages := build.Installation
	if len(stages) == 0 {
		if build.JarURL != "" {
			stages = [][]mcjarsInstallStep{{{
				Type: "download",
				URL:  build.JarURL,
				File: "server.jar",
				Size: build.JarSize,
			}}}
		} else if build.ZipURL != "" {
			stages = [][]mcjarsInstallStep{
				{{Type: "download", URL: build.ZipURL, File: "mcvapi.server.jar.zip", Size: build.ZipSize}},
				{{Type: "unzip", File: "mcvapi.server.jar.zip", Location: "."}},
				{{Type: "remove", Location: "mcvapi.server.jar.zip"}},
			}
		} else {
			return errors.New("el build de MCJars no incluye enlaces de descarga")
		}
	}

	if len(stages) > maxMCJarsStages {
		return errors.New("el paquete MCJars contiene demasiadas etapas de instalación")
	}

	totalSteps := 0
	var cumulativeExtracted int64

	for _, stage := range stages {
		for _, step := range stage {
			totalSteps++
			if totalSteps > maxMCJarsSteps {
				return errors.New("el paquete MCJars supera el límite máximo de pasos de instalación")
			}
			if ctx.Err() != nil {
				return context.Canceled
			}
			switch strings.ToLower(strings.TrimSpace(step.Type)) {
			case "download":
				if _, err := safenet.ValidateHTTPSURL(step.URL, allowedDownloaderHosts); err != nil {
					return fmt.Errorf("URL de descarga no autorizada en MCJars (%s): %w", step.URL, err)
				}
				dest, err := safeResolveInDir(serverDir, step.File)
				if err != nil {
					return fmt.Errorf("ruta de archivo inválida en MCJars (%s): %w", step.File, err)
				}
				label := fmt.Sprintf("%s %s (%s)", build.Type, build.VersionID, filepath.Base(dest))
				csum := extractEmbeddedHashFromURL(step.URL)
				if csum == nil {
					if u, uerr := url.Parse(step.URL); uerr == nil && strings.EqualFold(u.Hostname(), "api.purpurmc.org") {
						if m := purpurDownloadPathRe.FindStringSubmatch(u.Path); m != nil {
							if md5Hex, merr := s.fetchPurpurBuildMD5(ctx, m[1], m[2]); merr == nil && md5Hex != "" {
								csum = &ChecksumSpec{Algorithm: "md5", Expected: md5Hex}
							}
						}
					}
				}
				if csum != nil {
					if err := s.client.DownloadFile(ctx, step.URL, dest, label, csum, onProgress); err != nil {
						return err
					}
				} else {
					if err := s.client.DownloadFileUnverifiedSize(ctx, step.URL, dest, label, step.Size, onProgress); err != nil {
						return err
					}
				}

			case "unzip":
				zipPath, err := safeResolveInDir(serverDir, step.File)
				if err != nil {
					return fmt.Errorf("archivo ZIP inválido (%s): %w", step.File, err)
				}
				destDir := serverDir
				if loc := strings.TrimSpace(step.Location); loc != "" && loc != "." {
					destDir, err = safeResolveInDir(serverDir, loc)
					if err != nil {
						return fmt.Errorf("destino ZIP inválido (%s): %w", loc, err)
					}
				}
				if onProgress != nil {
					onProgress(model.DownloadProgress{
						Phase:    "installing",
						Message:  fmt.Sprintf("Extrayendo paquete %s %s...", build.Type, build.VersionID),
						Progress: -1,
					})
				}
				if err := extractZipSafelyWithTotal(ctx, zipPath, destDir, &cumulativeExtracted); err != nil {
					return fmt.Errorf("error extrayendo paquete MCJars: %w", err)
				}

			case "remove":
				loc := strings.TrimSpace(step.Location)
				if !isAllowedMCJarsRemoveTarget(loc) {
					continue
				}
				target, err := safeResolveInDir(serverDir, loc)
				if err != nil || target == filepath.Clean(serverDir) {
					continue
				}
				_ = os.RemoveAll(target)
			}
		}
	}
	return nil
}

func samePathPrefix(base, target string) bool {
	sep := string(os.PathSeparator)
	if runtime.GOOS == "windows" {
		bl := strings.ToLower(base)
		tl := strings.ToLower(target)
		return tl == bl || strings.HasPrefix(tl, bl+sep)
	}
	return target == base || strings.HasPrefix(target, base+sep)
}

func verifyAncestorNotSymlinkEscape(baseDir, targetPath string) error {
	realBase, err := filepath.EvalSymlinks(baseDir)
	if err != nil {
		return err
	}
	if fi, lerr := os.Lstat(targetPath); lerr == nil && fi.Mode()&os.ModeSymlink != 0 {
		return errors.New("enlace simbólico en destino bloqueado por seguridad")
	}
	cur := targetPath
	for {
		if fi, lerr := os.Lstat(cur); lerr == nil {
			if fi.Mode()&os.ModeSymlink != 0 {
				return errors.New("enlace simbólico en ruta destino bloqueado por seguridad")
			}
			realCur, rerr := filepath.EvalSymlinks(cur)
			if rerr != nil {
				return rerr
			}
			if !samePathPrefix(realBase, realCur) {
				return errors.New("enlace simbólico fuera de la carpeta permitida bloqueado")
			}
			return nil
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return errors.New("ruta fuera de la carpeta permitida")
		}
		cur = parent
	}
}

// safeResolveInDir guarantees relPath resolves strictly inside baseDir (no path traversal, no root '.', no symlink escape).
func safeResolveInDir(baseDir, relPath string) (string, error) {
	cleanBase, err := filepath.Abs(baseDir)
	if err != nil {
		return "", err
	}
	trimmed := strings.TrimSpace(relPath)
	if trimmed == "" || trimmed == "." || filepath.IsAbs(trimmed) || strings.Contains(trimmed, "..") || strings.Contains(trimmed, ":") || strings.Contains(trimmed, "\x00") {
		return "", errors.New("ruta relativa vacía, absoluta o con traversal")
	}
	joined := filepath.Clean(filepath.Join(cleanBase, filepath.FromSlash(trimmed)))
	if !samePathPrefix(cleanBase, joined) || strings.EqualFold(joined, cleanBase) {
		return "", errors.New("la ruta escapa de la carpeta del servidor")
	}
	if err := verifyAncestorNotSymlinkEscape(cleanBase, joined); err != nil {
		return "", err
	}
	return joined, nil
}

// isAllowedMCJarsRemoveTarget whitelists only safe loader/temporary cleanup locations, never user worlds or configs.
func isAllowedMCJarsRemoveTarget(loc string) bool {
	norm := strings.ToLower(strings.Trim(filepath.ToSlash(strings.TrimSpace(loc)), "/"))
	if norm == "" || norm == "." || strings.Contains(norm, "..") {
		return false
	}
	if norm == "libraries" || norm == "mcvapi.server.jar.zip" || norm == "server.jar.zip" {
		return true
	}
	if strings.HasSuffix(norm, ".zip") && !strings.Contains(norm, "/") {
		return true
	}
	return false
}

// extractZipSafely unpacks a ZIP archive strictly inside destDir with Zip-Slip, symlink, and size-bomb protection.
func extractZipSafely(ctx context.Context, zipPath, destDir string) error {
	var totalWritten int64
	return extractZipSafelyWithTotal(ctx, zipPath, destDir, &totalWritten)
}

func extractZipSafelyWithTotal(ctx context.Context, zipPath, destDir string, totalWritten *int64) error {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return err
	}
	defer zr.Close()

	if len(zr.File) > maxUnzipFileEntries {
		return errors.New("el paquete ZIP contiene demasiados archivos")
	}

	cleanDest, err := filepath.Abs(destDir)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(cleanDest, 0o755); err != nil {
		return err
	}

	for _, f := range zr.File {
		if ctx.Err() != nil {
			return context.Canceled
		}
		if f.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("enlace simbólico bloqueado en ZIP: %s", f.Name)
		}
		if strings.Contains(f.Name, "..") || strings.Contains(f.Name, ":") || strings.Contains(f.Name, "\x00") {
			return fmt.Errorf("entrada ZIP insegura bloqueada: %s", f.Name)
		}
		target := filepath.Clean(filepath.Join(cleanDest, filepath.FromSlash(f.Name)))
		if !samePathPrefix(cleanDest, target) {
			return fmt.Errorf("entrada ZIP insegura bloqueada: %s", f.Name)
		}
		if err := verifyAncestorNotSymlinkEscape(cleanDest, target); err != nil {
			return fmt.Errorf("entrada ZIP insegura bloqueada (%s): %w", f.Name, err)
		}

		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
			continue
		}

		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		out, err := os.Create(target)
		if err != nil {
			_ = rc.Close()
			return err
		}
		remaining := maxUnzipTotalBytes - *totalWritten
		if remaining <= 0 {
			_ = out.Close()
			_ = rc.Close()
			return errors.New("el paquete ZIP supera el tamaño máximo permitido")
		}
		n, copyErr := io.Copy(out, io.LimitReader(rc, remaining+1))
		closeErr := out.Close()
		_ = rc.Close()
		if copyErr != nil {
			return copyErr
		}
		if closeErr != nil {
			return closeErr
		}
		*totalWritten += n
		if *totalWritten > maxUnzipTotalBytes {
			return errors.New("el paquete ZIP supera el tamaño máximo permitido")
		}
	}
	return nil
}
