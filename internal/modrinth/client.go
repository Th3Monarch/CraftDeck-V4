package modrinth

import (
	"context"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"minecraft-server-manager/internal/model"
	"minecraft-server-manager/internal/safenet"
	"minecraft-server-manager/internal/version"
)

const (
	baseURL                 = "https://api.modrinth.com/v2"
	geyserAPIBaseURL        = "https://download.geysermc.org/v2"
	userAgent               = "CraftDeck/4.0 (https://github.com/Th3Monarch/CraftDeck-V4)"
	apiCacheTTL             = 3 * time.Minute
	minReqInterval          = 150 * time.Millisecond
	maxModrinthJSONBytes    = 10 * 1024 * 1024  // 10 MB API JSON cap
	maxModrinthCacheEntries = 128               // Bounded cache entries
	maxAddonDownloadBytes   = 256 * 1024 * 1024 // 256 MB JAR download cap
	maxTransitiveDeps       = 20                // Max auto-installed required dependencies per install
	addonDownloadTimeout    = 5 * time.Minute
)

var (
	modrinthAllowedHosts = []string{"api.modrinth.com", "cdn.modrinth.com", "download.geysermc.org"}
	modrinthHexRe        = regexp.MustCompile(`^[0-9a-fA-F]+$`)
)

func sanitizeModrinthIconURL(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	u, err := safenet.ValidateHTTPSURL(trimmed, []string{"cdn.modrinth.com"})
	if err != nil {
		return ""
	}
	return u.String()
}

type jsonCacheEntry struct {
	data      []byte
	expiresAt time.Time
}

// Service interacts with Modrinth API v2 and manages local mods/plugins folders.
type Service struct {
	client   *http.Client
	mu       sync.Mutex
	cache    map[string]jsonCacheEntry
	lastCall time.Time
}

// NewService creates a Modrinth addon service with HTTPS/SSRF redirect protection.
func NewService() *Service {
	return &Service{
		client: &http.Client{
			Transport:     safenet.NewSafeTransport(25 * time.Second),
			CheckRedirect: safenet.CheckRedirect(modrinthAllowedHosts),
		},
		cache: make(map[string]jsonCacheEntry),
	}
}

// IsHybrid returns true for server engines that run both mods and Bukkit/Spigot plugins.
func IsHybrid(t model.ServerType) bool {
	return t == model.TypeArclight || t == model.TypeMohist
}

// FolderForType returns the primary default folder ("plugins", "mods", or "" for vanilla/unknown).
func FolderForType(t model.ServerType) string {
	switch t {
	case model.TypePaperMC, model.TypePurpur, model.TypeFolia, model.TypeSpigot:
		return "plugins"
	case model.TypeFabric, model.TypeQuilt, model.TypeForge, model.TypeNeoForge, model.TypeArclight, model.TypeMohist:
		return "mods"
	default:
		return ""
	}
}

// DetectModSubLoader returns the exact Modrinth mod loader tag ("forge", "neoforge", "fabric", "quilt") for an instance.
func DetectModSubLoader(inst model.ServerInstance) string {
	switch inst.Type {
	case model.TypeFabric:
		return "fabric"
	case model.TypeQuilt:
		return "quilt"
	case model.TypeForge:
		return "forge"
	case model.TypeNeoForge:
		return "neoforge"
	case model.TypeArclight:
		sig := strings.ToLower(inst.Build + " " + inst.JarFile + " " + inst.ArgsFile)
		switch {
		case strings.Contains(sig, "neoforge"):
			return "neoforge"
		case strings.Contains(sig, "fabric"):
			return "fabric"
		case strings.Contains(sig, "forge"):
			return "forge"
		}
		if inst.Dir != "" {
			if _, err := os.Stat(filepath.Join(inst.Dir, "libraries", "net", "neoforged")); err == nil {
				return "neoforge"
			}
			if _, err := os.Stat(filepath.Join(inst.Dir, "libraries", "net", "fabricmc")); err == nil {
				return "fabric"
			}
		}
		return "forge"
	case model.TypeMohist:
		sig := strings.ToLower(inst.Build + " " + inst.JarFile)
		if strings.Contains(sig, "neoforge") || (inst.MCVersion != "" && version.Compare(inst.MCVersion, "1.21") >= 0) {
			return "neoforge"
		}
		return "forge"
	default:
		return ""
	}
}

// CapabilitiesFor reports exact mod/plugin support and active sub-loaders for an instance.
func CapabilitiesFor(inst model.ServerInstance) model.AddonCapabilities {
	switch inst.Type {
	case model.TypePaperMC:
		return model.AddonCapabilities{SupportsPlugins: true, PluginLoaders: []string{"paper", "spigot", "bukkit"}, SupportsGeyser: true}
	case model.TypePurpur:
		return model.AddonCapabilities{SupportsPlugins: true, PluginLoaders: []string{"purpur", "paper", "spigot", "bukkit"}, SupportsGeyser: true}
	case model.TypeFolia:
		return model.AddonCapabilities{SupportsPlugins: true, PluginLoaders: []string{"folia", "paper", "spigot", "bukkit"}, SupportsGeyser: true}
	case model.TypeSpigot:
		return model.AddonCapabilities{SupportsPlugins: true, PluginLoaders: []string{"spigot", "bukkit"}, SupportsGeyser: true}
	case model.TypeFabric, model.TypeQuilt, model.TypeForge, model.TypeNeoForge:
		return model.AddonCapabilities{SupportsMods: true, ModLoader: DetectModSubLoader(inst)}
	case model.TypeArclight, model.TypeMohist:
		return model.AddonCapabilities{
			SupportsMods:    true,
			SupportsPlugins: true,
			IsHybrid:        true,
			ModLoader:       DetectModSubLoader(inst),
			PluginLoaders:   []string{"spigot", "bukkit", "paper"},
			SupportsGeyser:  true,
		}
	default:
		return model.AddonCapabilities{}
	}
}

// ResolveFolder validates and resolves the target addon directory ("mods" or "plugins") for kind.
func ResolveFolder(inst model.ServerInstance, kind string) string {
	caps := CapabilitiesFor(inst)
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "plugins", "plugin":
		if caps.SupportsPlugins {
			return "plugins"
		}
		return ""
	case "mods", "mod":
		if caps.SupportsMods {
			return "mods"
		}
		return ""
	default:
		return FolderForType(inst.Type)
	}
}

// ProjectTypeForServer returns "plugin" or "mod".
func ProjectTypeForServer(t model.ServerType) string {
	if FolderForType(t) == "plugins" {
		return "plugin"
	}
	return "mod"
}

// LoaderCategories returns the default Modrinth loader tags compatible with serverType.
func LoaderCategories(t model.ServerType) []string {
	switch t {
	case model.TypePaperMC:
		return []string{"paper", "spigot", "bukkit"}
	case model.TypePurpur:
		return []string{"purpur", "paper", "spigot", "bukkit"}
	case model.TypeFolia:
		return []string{"folia", "paper", "spigot", "bukkit"}
	case model.TypeSpigot:
		return []string{"spigot", "bukkit"}
	case model.TypeFabric:
		return []string{"fabric"}
	case model.TypeQuilt:
		return []string{"quilt", "fabric"}
	case model.TypeForge:
		return []string{"forge"}
	case model.TypeNeoForge:
		return []string{"neoforge"}
	case model.TypeArclight, model.TypeMohist:
		return []string{"forge"}
	default:
		return nil
	}
}

// LoaderCategoriesFor returns the exact Modrinth loader tags for an instance and addon kind ("mods" | "plugins").
func LoaderCategoriesFor(inst model.ServerInstance, kind string) []string {
	folder := ResolveFolder(inst, kind)
	if folder == "" {
		return nil
	}
	caps := CapabilitiesFor(inst)
	if folder == "plugins" {
		return caps.PluginLoaders
	}
	if inst.Type == model.TypeQuilt {
		return []string{"quilt", "fabric"}
	}
	if caps.ModLoader != "" {
		return []string{caps.ModLoader}
	}
	return nil
}

// BuildSearchFacets constructs the JSON-encoded Modrinth facets array for a ServerType (kept for compatibility).
func BuildSearchFacets(t model.ServerType, mcVersion string) string {
	return BuildSearchFacetsForKind(model.ServerInstance{Type: t, MCVersion: mcVersion}, "")
}

// BuildSearchFacetsForKind constructs exact Modrinth search facets for an instance and addon kind ("mods" | "plugins").
func BuildSearchFacetsForKind(inst model.ServerInstance, kind string) string {
	folder := ResolveFolder(inst, kind)
	pt := "mod"
	if folder == "plugins" {
		pt = "plugin"
	}
	facets := [][]string{
		{"project_type:" + pt},
	}
	if loaders := LoaderCategoriesFor(inst, kind); len(loaders) > 0 {
		catOr := make([]string, 0, len(loaders))
		for _, l := range loaders {
			catOr = append(catOr, "categories:"+l)
		}
		facets = append(facets, catOr)
	}
	if strings.TrimSpace(inst.MCVersion) != "" {
		facets = append(facets, []string{"versions:" + strings.TrimSpace(inst.MCVersion)})
	}
	raw, _ := json.Marshal(facets)
	return string(raw)
}

type searchResponse struct {
	Hits []struct {
		ProjectID   string   `json:"project_id"`
		Slug        string   `json:"slug"`
		Title       string   `json:"title"`
		Description string   `json:"description"`
		Author      string   `json:"author"`
		IconURL     string   `json:"icon_url"`
		Downloads   int64    `json:"downloads"`
		Categories  []string `json:"categories"`
		ProjectType string   `json:"project_type"`
	} `json:"hits"`
}

type versionResponse struct {
	ID            string   `json:"id"`
	VersionNumber string   `json:"version_number"`
	GameVersions  []string `json:"game_versions"`
	Loaders       []string `json:"loaders"`
	Dependencies  []struct {
		ProjectID      string `json:"project_id"`
		VersionID      string `json:"version_id"`
		DependencyType string `json:"dependency_type"`
	} `json:"dependencies"`
	Files []struct {
		Hashes struct {
			SHA512 string `json:"sha512"`
			SHA1   string `json:"sha1"`
		} `json:"hashes"`
		URL      string `json:"url"`
		Filename string `json:"filename"`
		Primary  bool   `json:"primary"`
		Size     int64  `json:"size"`
	} `json:"files"`
}

// Search queries Modrinth for compatible mods or plugins (legacy signature).
func (s *Service) Search(ctx context.Context, serverType model.ServerType, mcVersion, query string, limit int) ([]model.AddonProject, error) {
	return s.SearchByKind(ctx, model.ServerInstance{Type: serverType, MCVersion: mcVersion}, "", query, limit)
}

// SearchByKind queries Modrinth strictly filtered to the server's exact sub-loader and addon kind ("mods" | "plugins").
func (s *Service) SearchByKind(ctx context.Context, inst model.ServerInstance, kind, query string, limit int) ([]model.AddonProject, error) {
	if ResolveFolder(inst, kind) == "" {
		return nil, errors.New("este tipo de servidor no soporta esta categoría de complementos")
	}
	if limit <= 0 || limit > 40 {
		limit = 20
	}

	params := url.Values{}
	if strings.TrimSpace(query) != "" {
		params.Set("query", strings.TrimSpace(query))
	}
	params.Set("facets", BuildSearchFacetsForKind(inst, kind))
	params.Set("limit", fmt.Sprintf("%d", limit))
	if strings.TrimSpace(query) == "" {
		params.Set("index", "downloads")
	}

	var parsed searchResponse
	if err := s.fetchJSON(ctx, baseURL+"/search?"+params.Encode(), &parsed); err != nil {
		return nil, err
	}

	out := make([]model.AddonProject, 0, len(parsed.Hits))
	for _, h := range parsed.Hits {
		out = append(out, model.AddonProject{
			ID:          h.ProjectID,
			Slug:        h.Slug,
			Title:       h.Title,
			Description: h.Description,
			Author:      h.Author,
			IconURL:     sanitizeModrinthIconURL(h.IconURL),
			Downloads:   h.Downloads,
			Categories:  h.Categories,
			ProjectType: h.ProjectType,
		})
	}
	return out, nil
}

// Install downloads the latest compatible version of projectID into the server's default addon folder.
func (s *Service) Install(ctx context.Context, inst model.ServerInstance, projectID string) (model.AddonInstallResult, error) {
	return s.InstallByKind(ctx, inst, "", projectID)
}

// InstallByKind downloads the latest compatible version of projectID (and required dependencies) into mods/ or plugins/.
func (s *Service) InstallByKind(ctx context.Context, inst model.ServerInstance, kind, projectID string) (model.AddonInstallResult, error) {
	folder := ResolveFolder(inst, kind)
	if folder == "" {
		return model.AddonInstallResult{}, errors.New("este tipo de servidor no soporta esa categoría de complementos")
	}
	destDir := filepath.Join(inst.Dir, folder)
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return model.AddonInstallResult{}, err
	}

	visited := make(map[string]bool)
	var depsInstalled []string
	mainFile, err := s.installRecursive(ctx, inst, folder, destDir, projectID, 0, visited, &depsInstalled)
	if err != nil {
		return model.AddonInstallResult{}, err
	}
	if depsInstalled == nil {
		depsInstalled = []string{}
	}
	return model.AddonInstallResult{
		FileName:     mainFile,
		Dependencies: depsInstalled,
	}, nil
}

func loaderMatchesAny(gotLoaders, expected []string) bool {
	if len(expected) == 0 {
		return true
	}
	for _, g := range gotLoaders {
		gl := strings.ToLower(strings.TrimSpace(g))
		for _, e := range expected {
			if gl == strings.ToLower(e) {
				return true
			}
		}
	}
	return false
}

func (s *Service) installRecursive(
	ctx context.Context,
	inst model.ServerInstance,
	folder string,
	destDir string,
	projectID string,
	depth int,
	visited map[string]bool,
	depsOut *[]string,
) (string, error) {
	if visited[projectID] {
		return "", nil
	}
	visited[projectID] = true

	expectedLoaders := LoaderCategoriesFor(inst, folder)
	loadersJSON, _ := json.Marshal(expectedLoaders)
	params := url.Values{}
	params.Set("loaders", string(loadersJSON))
	if inst.MCVersion != "" {
		gvJSON, _ := json.Marshal([]string{inst.MCVersion})
		params.Set("game_versions", string(gvJSON))
	}

	var versions []versionResponse
	endpoint := fmt.Sprintf("%s/project/%s/versions?%s", baseURL, url.PathEscape(projectID), params.Encode())
	if err := s.fetchJSON(ctx, endpoint, &versions); err != nil {
		return "", err
	}
	// Many Paper/Spigot plugins work across newer MC versions even before updating Modrinth tags.
	if len(versions) == 0 && folder == "plugins" && inst.MCVersion != "" {
		fallbackParams := url.Values{}
		fallbackParams.Set("loaders", string(loadersJSON))
		fallbackURL := fmt.Sprintf("%s/project/%s/versions?%s", baseURL, url.PathEscape(projectID), fallbackParams.Encode())
		_ = s.fetchJSON(ctx, fallbackURL, &versions)
	}

	// Strictly pick a version whose declared loaders match our exact target loader(s)
	var chosen *versionResponse
	for i := range versions {
		if loaderMatchesAny(versions[i].Loaders, expectedLoaders) {
			chosen = &versions[i]
			break
		}
	}
	if chosen == nil {
		return "", fmt.Errorf("no hay versión compatible de %s para %s (%s) %s", projectID, inst.Type, strings.Join(expectedLoaders, "/"), inst.MCVersion)
	}

	if len(chosen.Files) == 0 {
		return "", fmt.Errorf("la versión %s no contiene archivos descargables", chosen.VersionNumber)
	}
	file := chosen.Files[0]
	for _, f := range chosen.Files {
		if f.Primary {
			file = f
			break
		}
	}

	safeName, err := validateInstallableJarName(file.Filename)
	if err != nil {
		return "", fmt.Errorf("nombre de archivo inválido en Modrinth: %w", err)
	}
	destPath := filepath.Join(destDir, safeName)

	hashAlg, expectedHash := "", ""
	if strings.TrimSpace(file.Hashes.SHA512) != "" {
		hashAlg, expectedHash = "sha512", strings.TrimSpace(file.Hashes.SHA512)
	} else if strings.TrimSpace(file.Hashes.SHA1) != "" {
		hashAlg, expectedHash = "sha1", strings.TrimSpace(file.Hashes.SHA1)
	}
	if err := s.downloadVerified(ctx, file.URL, destPath, hashAlg, expectedHash); err != nil {
		return "", err
	}

	// Auto-install required dependencies (max depth 2, capped total dependency count)
	if depth < 2 {
		for _, dep := range chosen.Dependencies {
			if len(*depsOut) >= maxTransitiveDeps {
				break
			}
			if dep.DependencyType != "required" || dep.ProjectID == "" {
				continue
			}
			depFile, derr := s.installRecursive(ctx, inst, folder, destDir, dep.ProjectID, depth+1, visited, depsOut)
			if derr == nil && depFile != "" {
				*depsOut = append(*depsOut, depFile)
			}
		}
	}

	return safeName, nil
}

type geyserBuildInfo struct {
	Build     int `json:"build"`
	Downloads map[string]struct {
		Name   string `json:"name"`
		SHA256 string `json:"sha256"`
	} `json:"downloads"`
}

// InstallGeyserCrossplay downloads official Geyser-Spigot and Floodgate-Spigot JARs from download.geysermc.org/v2
// with SHA-256 verification into plugins/ for Spigot/Paper-family servers (including hybrids like Arclight/Mohist).
func (s *Service) InstallGeyserCrossplay(ctx context.Context, inst model.ServerInstance) ([]string, error) {
	supportsPlugins := FolderForType(inst.Type) == "plugins" || inst.Type == model.TypeArclight || inst.Type == model.TypeMohist
	if !supportsPlugins {
		return nil, errors.New("el atajo de GeyserMC + Floodgate es para servidores con soporte de plugins (Paper, Purpur, Folia, Spigot, Arclight o Mohist)")
	}
	pluginsDir := filepath.Join(inst.Dir, "plugins")
	if err := os.MkdirAll(pluginsDir, 0o755); err != nil {
		return nil, err
	}

	projects := []struct {
		id          string
		defaultName string
	}{
		{id: "geyser", defaultName: "Geyser-Spigot.jar"},
		{id: "floodgate", defaultName: "floodgate-spigot.jar"},
	}

	installed := make([]string, 0, len(projects))
	for _, proj := range projects {
		metaURL := fmt.Sprintf("%s/projects/%s/versions/latest/builds/latest", geyserAPIBaseURL, proj.id)
		var info geyserBuildInfo
		if err := s.fetchJSON(ctx, metaURL, &info); err != nil {
			return installed, fmt.Errorf("no se pudo consultar %s en GeyserMC: %w", proj.id, err)
		}
		dlInfo, ok := info.Downloads["spigot"]
		if !ok {
			return installed, fmt.Errorf("GeyserMC no dispone de descarga Spigot/Paper para %s", proj.id)
		}
		fileName, verr := validateInstallableJarName(dlInfo.Name)
		if verr != nil {
			fileName = proj.defaultName
		}
		if strings.TrimSpace(dlInfo.SHA256) == "" {
			return installed, fmt.Errorf("GeyserMC no incluyó hash SHA-256 para %s", proj.id)
		}
		dlURL := fmt.Sprintf("%s/projects/%s/versions/latest/builds/latest/downloads/spigot", geyserAPIBaseURL, proj.id)
		destPath := filepath.Join(pluginsDir, fileName)
		if err := s.downloadVerified(ctx, dlURL, destPath, "sha256", dlInfo.SHA256); err != nil {
			return installed, fmt.Errorf("error descargando %s: %w", proj.id, err)
		}
		installed = append(installed, fileName)
	}
	return installed, nil
}

func (s *Service) waitRateLimit(ctx context.Context) error {
	s.mu.Lock()
	wait := time.Until(s.lastCall.Add(minReqInterval))
	if wait <= 0 {
		s.lastCall = time.Now()
		s.mu.Unlock()
		return nil
	}
	s.lastCall = s.lastCall.Add(minReqInterval)
	s.mu.Unlock()

	t := time.NewTimer(wait)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

func (s *Service) fetchJSON(ctx context.Context, targetURL string, out any) error {
	if _, err := safenet.ValidateHTTPSURL(targetURL, modrinthAllowedHosts); err != nil {
		return err
	}
	s.mu.Lock()
	if entry, ok := s.cache[targetURL]; ok && time.Now().Before(entry.expiresAt) {
		s.mu.Unlock()
		return json.Unmarshal(entry.data, out)
	}
	s.mu.Unlock()

	var lastErr error
	for attempt := 0; attempt < 3; attempt++ {
		if err := s.waitRateLimit(ctx); err != nil {
			return err
		}

		reqCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
		req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, targetURL, nil)
		if err != nil {
			cancel()
			return err
		}
		req.Header.Set("User-Agent", userAgent)

		resp, err := s.client.Do(req)
		if err != nil {
			cancel()
			if errors.Is(err, context.Canceled) {
				return context.Canceled
			}
			lastErr = fmt.Errorf("error de red al consultar %s: %w", targetURL, err)
			t := time.NewTimer(time.Duration(attempt+1) * 600 * time.Millisecond)
			select {
			case <-ctx.Done():
				t.Stop()
				return ctx.Err()
			case <-t.C:
			}
			continue
		}

		body, readErr := io.ReadAll(io.LimitReader(resp.Body, maxModrinthJSONBytes+1))
		_ = resp.Body.Close()
		cancel()
		if len(body) > maxModrinthJSONBytes {
			return errors.New("la respuesta JSON de complementos supera el tamaño máximo permitido (10 MB)")
		}

		if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500 {
			lastErr = fmt.Errorf("el servidor respondió HTTP %d", resp.StatusCode)
			wait := time.Duration(attempt+1) * 800 * time.Millisecond
			if ra := resp.Header.Get("Retry-After"); ra != "" {
				if secs, perr := strconv.Atoi(strings.TrimSpace(ra)); perr == nil && secs > 0 && secs <= 10 {
					wait = time.Duration(secs) * time.Second
				}
			}
			t := time.NewTimer(wait)
			select {
			case <-ctx.Done():
				t.Stop()
				return ctx.Err()
			case <-t.C:
			}
			continue
		}

		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return fmt.Errorf("el servidor respondió HTTP %d", resp.StatusCode)
		}
		if readErr != nil {
			lastErr = readErr
			continue
		}

		if err := json.Unmarshal(body, out); err != nil {
			return err
		}

		s.mu.Lock()
		now := time.Now()
		for k, v := range s.cache {
			if now.After(v.expiresAt) {
				delete(s.cache, k)
			}
		}
		for len(s.cache) >= maxModrinthCacheEntries {
			var oldestKey string
			var oldestTime time.Time
			first := true
			for k, v := range s.cache {
				if first || v.expiresAt.Before(oldestTime) {
					oldestKey = k
					oldestTime = v.expiresAt
					first = false
				}
			}
			if oldestKey == "" {
				break
			}
			delete(s.cache, oldestKey)
		}
		s.cache[targetURL] = jsonCacheEntry{data: body, expiresAt: now.Add(apiCacheTTL)}
		s.mu.Unlock()
		return nil
	}

	return lastErr
}

func validateInstallableJarName(name string) (string, error) {
	clean, err := validateAddonFileName(name)
	if err != nil {
		return "", err
	}
	if !strings.HasSuffix(strings.ToLower(clean), ".jar") {
		return "", errors.New("solo se permiten archivos .jar")
	}
	return clean, nil
}

func newAddonHasher(hashAlg, expectedHash string) (hash.Hash, string, error) {
	alg := strings.ToLower(strings.TrimSpace(hashAlg))
	exp := strings.TrimSpace(expectedHash)
	if exp == "" || !modrinthHexRe.MatchString(exp) {
		return nil, "", errors.New("se requiere un hash criptográfico válido para verificar el complemento")
	}
	switch alg {
	case "sha512":
		if len(exp) != 128 {
			return nil, "", errors.New("hash SHA-512 debe tener 128 caracteres hexadecimales")
		}
		return sha512.New(), exp, nil
	case "sha256":
		if len(exp) != 64 {
			return nil, "", errors.New("hash SHA-256 debe tener 64 caracteres hexadecimales")
		}
		return sha256.New(), exp, nil
	case "sha1":
		if len(exp) != 40 {
			return nil, "", errors.New("hash SHA-1 debe tener 40 caracteres hexadecimales")
		}
		return sha1.New(), exp, nil
	default:
		return nil, "", fmt.Errorf("algoritmo de hash no soportado: %s", hashAlg)
	}
}

func (s *Service) downloadVerified(ctx context.Context, targetURL, destPath, hashAlg, expectedHash string) error {
	if _, _, err := newAddonHasher(hashAlg, expectedHash); err != nil {
		return err
	}
	if _, err := safenet.ValidateHTTPSURL(targetURL, modrinthAllowedHosts); err != nil {
		return err
	}
	var lastErr error
	for attempt := 0; attempt < 3; attempt++ {
		if attempt > 0 {
			t := time.NewTimer(time.Duration(attempt) * 800 * time.Millisecond)
			select {
			case <-ctx.Done():
				t.Stop()
				return ctx.Err()
			case <-t.C:
			}
		}
		retryable, err := s.downloadVerifiedOnce(ctx, targetURL, destPath, hashAlg, expectedHash)
		if err == nil {
			return nil
		}
		lastErr = err
		if !retryable || ctx.Err() != nil {
			break
		}
	}
	return lastErr
}

func (s *Service) downloadVerifiedOnce(ctx context.Context, targetURL, destPath, hashAlg, expectedHash string) (bool, error) {
	if _, err := safenet.ValidateHTTPSURL(targetURL, modrinthAllowedHosts); err != nil {
		return false, err
	}
	hasher, expHex, err := newAddonHasher(hashAlg, expectedHash)
	if err != nil {
		return false, err
	}

	dlCtx, cancel := context.WithTimeout(ctx, addonDownloadTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(dlCtx, http.MethodGet, targetURL, nil)
	if err != nil {
		return false, err
	}
	req.Header.Set("User-Agent", userAgent)

	resp, err := s.client.Do(req)
	if err != nil {
		if errors.Is(err, context.Canceled) {
			return false, context.Canceled
		}
		return true, fmt.Errorf("error descargando archivo: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		retryable := resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500
		return retryable, fmt.Errorf("error HTTP %d descargando archivo", resp.StatusCode)
	}

	out, err := os.CreateTemp(filepath.Dir(destPath), ".cd-addon-*.part")
	if err != nil {
		return false, err
	}
	tmpPath := out.Name()

	writer := io.MultiWriter(out, hasher)
	n, copyErr := io.Copy(writer, io.LimitReader(resp.Body, maxAddonDownloadBytes+1))
	closeErr := out.Close()
	if copyErr != nil || closeErr != nil {
		_ = os.Remove(tmpPath)
		if copyErr != nil {
			return true, copyErr
		}
		return false, closeErr
	}
	if n > maxAddonDownloadBytes {
		_ = os.Remove(tmpPath)
		return false, errors.New("el complemento descargado excede el límite máximo permitido (256 MB)")
	}

	got := hex.EncodeToString(hasher.Sum(nil))
	if !strings.EqualFold(got, expHex) {
		_ = os.Remove(tmpPath)
		return true, fmt.Errorf("falló la verificación de integridad %s del archivo descargado", strings.ToUpper(hashAlg))
	}

	_ = os.Remove(destPath)
	if err := os.Rename(tmpPath, destPath); err != nil {
		_ = os.Remove(tmpPath)
		return false, err
	}
	return false, nil
}
