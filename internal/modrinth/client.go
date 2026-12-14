package modrinth

import (
	"context"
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
	"strconv"
	"strings"
	"sync"
	"time"

	"minecraft-server-manager/internal/model"
)

const (
	baseURL          = "https://api.modrinth.com/v2"
	geyserAPIBaseURL = "https://download.geysermc.org/v2"
	userAgent        = "CraftDeck/4.0 (https://github.com/Th3Monarch/CraftDeck-V4)"
	apiCacheTTL      = 3 * time.Minute
	minReqInterval   = 150 * time.Millisecond
)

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

// NewService creates a Modrinth addon service.
func NewService() *Service {
	return &Service{
		client: &http.Client{
			Transport: &http.Transport{ResponseHeaderTimeout: 25 * time.Second},
		},
		cache: make(map[string]jsonCacheEntry),
	}
}

// FolderForType returns "plugins", "mods", or "" (unsupported/vanilla).
func FolderForType(t model.ServerType) string {
	switch t {
	case model.TypePaperMC, model.TypePurpur:
		return "plugins"
	case model.TypeFabric, model.TypeForge, model.TypeNeoForge:
		return "mods"
	default:
		return ""
	}
}

// ProjectTypeForServer returns "plugin" or "mod".
func ProjectTypeForServer(t model.ServerType) string {
	if FolderForType(t) == "plugins" {
		return "plugin"
	}
	return "mod"
}

// LoaderCategories returns the Modrinth loader tags compatible with serverType.
func LoaderCategories(t model.ServerType) []string {
	switch t {
	case model.TypePaperMC:
		return []string{"paper", "spigot", "bukkit"}
	case model.TypePurpur:
		return []string{"purpur", "paper", "spigot", "bukkit"}
	case model.TypeFabric:
		return []string{"fabric"}
	case model.TypeForge:
		return []string{"forge"}
	case model.TypeNeoForge:
		return []string{"neoforge"}
	default:
		return nil
	}
}

// BuildSearchFacets constructs the JSON-encoded Modrinth facets array.
func BuildSearchFacets(t model.ServerType, mcVersion string) string {
	pt := ProjectTypeForServer(t)
	facets := [][]string{
		{"project_type:" + pt},
	}
	if loaders := LoaderCategories(t); len(loaders) > 0 {
		catOr := make([]string, 0, len(loaders))
		for _, l := range loaders {
			catOr = append(catOr, "categories:"+l)
		}
		facets = append(facets, catOr)
	}
	if strings.TrimSpace(mcVersion) != "" {
		facets = append(facets, []string{"versions:" + strings.TrimSpace(mcVersion)})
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

// Search queries Modrinth for compatible mods or plugins.
func (s *Service) Search(ctx context.Context, serverType model.ServerType, mcVersion, query string, limit int) ([]model.AddonProject, error) {
	if FolderForType(serverType) == "" {
		return nil, errors.New("este tipo de servidor (Vanilla) no soporta mods ni plugins")
	}
	if limit <= 0 || limit > 40 {
		limit = 20
	}

	params := url.Values{}
	if strings.TrimSpace(query) != "" {
		params.Set("query", strings.TrimSpace(query))
	}
	params.Set("facets", BuildSearchFacets(serverType, mcVersion))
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
			IconURL:     h.IconURL,
			Downloads:   h.Downloads,
			Categories:  h.Categories,
			ProjectType: h.ProjectType,
		})
	}
	return out, nil
}

// Install downloads the latest compatible version of projectID (and required dependencies) into mods/ or plugins/.
func (s *Service) Install(ctx context.Context, inst model.ServerInstance, projectID string) (model.AddonInstallResult, error) {
	folder := FolderForType(inst.Type)
	if folder == "" {
		return model.AddonInstallResult{}, errors.New("Vanilla no soporta mods ni plugins")
	}
	destDir := filepath.Join(inst.Dir, folder)
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return model.AddonInstallResult{}, err
	}

	visited := make(map[string]bool)
	var depsInstalled []string
	mainFile, err := s.installRecursive(ctx, inst, destDir, projectID, 0, visited, &depsInstalled)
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

func (s *Service) installRecursive(
	ctx context.Context,
	inst model.ServerInstance,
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

	loadersJSON, _ := json.Marshal(LoaderCategories(inst.Type))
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
	if len(versions) == 0 && FolderForType(inst.Type) == "plugins" && inst.MCVersion != "" {
		fallbackParams := url.Values{}
		fallbackParams.Set("loaders", string(loadersJSON))
		fallbackURL := fmt.Sprintf("%s/project/%s/versions?%s", baseURL, url.PathEscape(projectID), fallbackParams.Encode())
		_ = s.fetchJSON(ctx, fallbackURL, &versions)
	}
	if len(versions) == 0 {
		return "", fmt.Errorf("no hay versión compatible de %s para %s %s", projectID, inst.Type, inst.MCVersion)
	}

	chosen := versions[0]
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

	safeName := filepath.Base(file.Filename)
	if safeName == "" || safeName == "." || safeName == ".." {
		return "", errors.New("nombre de archivo inválido en Modrinth")
	}
	destPath := filepath.Join(destDir, safeName)

	if err := s.downloadVerified(ctx, file.URL, destPath, "sha512", file.Hashes.SHA512); err != nil {
		return "", err
	}

	// Auto-install required dependencies (max depth 2)
	if depth < 2 {
		for _, dep := range chosen.Dependencies {
			if dep.DependencyType != "required" || dep.ProjectID == "" {
				continue
			}
			depFile, derr := s.installRecursive(ctx, inst, destDir, dep.ProjectID, depth+1, visited, depsOut)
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
// with SHA-256 verification into plugins/ for PaperMC/Purpur servers.
func (s *Service) InstallGeyserCrossplay(ctx context.Context, inst model.ServerInstance) ([]string, error) {
	if FolderForType(inst.Type) != "plugins" {
		return nil, errors.New("el atajo de GeyserMC + Floodgate es para servidores PaperMC o Purpur")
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
		fileName := filepath.Base(dlInfo.Name)
		if fileName == "" || fileName == "." || fileName == ".." {
			fileName = proj.defaultName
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

		body, readErr := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		cancel()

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
		s.cache[targetURL] = jsonCacheEntry{data: body, expiresAt: now.Add(apiCacheTTL)}
		s.mu.Unlock()
		return nil
	}

	return lastErr
}

func (s *Service) downloadVerified(ctx context.Context, targetURL, destPath, hashAlg, expectedHash string) error {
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
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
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

	tmpPath := destPath + ".part"
	out, err := os.Create(tmpPath)
	if err != nil {
		return false, err
	}

	var hasher hash.Hash
	var writer io.Writer = out
	if expectedHash != "" {
		switch strings.ToLower(hashAlg) {
		case "sha256":
			hasher = sha256.New()
		case "sha512":
			hasher = sha512.New()
		}
		if hasher != nil {
			writer = io.MultiWriter(out, hasher)
		}
	}

	_, copyErr := io.Copy(writer, resp.Body)
	closeErr := out.Close()
	if copyErr != nil || closeErr != nil {
		_ = os.Remove(tmpPath)
		if copyErr != nil {
			return true, copyErr
		}
		return false, closeErr
	}

	if hasher != nil && expectedHash != "" {
		got := hex.EncodeToString(hasher.Sum(nil))
		if !strings.EqualFold(got, expectedHash) {
			_ = os.Remove(tmpPath)
			return true, fmt.Errorf("falló la verificación de integridad %s del archivo descargado", strings.ToUpper(hashAlg))
		}
	}

	_ = os.Remove(destPath)
	return false, os.Rename(tmpPath, destPath)
}
