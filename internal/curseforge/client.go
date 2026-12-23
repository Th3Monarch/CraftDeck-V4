package curseforge

import (
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/model"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/modrinth"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/safenet"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/worlds"
)

const (
	DefaultProxyURL       = "https://craftdeck.space/api/cf"
	DirectAPIBase         = "https://api.curseforge.com/v1"
	minecraftGameID       = 432
	classIDBukkitPlugins  = 5
	classIDMods           = 6
	classIDModpacks       = 4471
	classIDDataPacks      = 6945
	userAgent                  = "CraftDeck/4.0 (https://github.com/Th3Monarch/CraftDeck-V4)"
	apiCacheTTL                = 3 * time.Minute
	minReqInterval             = 150 * time.Millisecond
	maxCurseJSONBytes          = 10 * 1024 * 1024       // 10 MB API JSON cap
	maxCacheEntries            = 2048                   // Bounded cache entries (supports 700+ modpacks)
	batchChunkSize             = 50                     // Safe batch size per POST request
	maxAddonDownloadBytes      = 256 * 1024 * 1024      // 256 MB JAR download cap
	maxServerPackDownloadBytes = 4 * 1024 * 1024 * 1024 // 4 GB Server Pack archive cap
	maxTransitiveDeps          = 20
	addonDownloadTimeout       = 5 * time.Minute
	serverPackDownloadTimeout  = 30 * time.Minute
)

var (
	cfAPIAllowedHosts      = []string{"craftdeck.space", "craftdeck-minecraft.vercel.app", "api.curseforge.com"}
	cfDownloadAllowedHosts = []string{"edge.forgecdn.net", "mediafilez.forgecdn.net", ".forgecdn.net"}
	cfIconAllowedHosts     = []string{"media.forgecdn.net"}
	cfWebAllowedHosts      = []string{"www.curseforge.com", "curseforge.com"}
	numericIDRe            = regexp.MustCompile(`^\d{1,10}$`)
	sha1HexRe              = regexp.MustCompile(`^[0-9a-fA-F]{40}$`)
	mcVerTokenRe           = regexp.MustCompile(`^(?:1\.\d+(?:\.\d+)?|2\d\.\d+(?:\.\d+)?)$`)

	errManualDownloadOnly = errors.New("el autor deshabilitó la descarga automática desde apps externas en CurseForge")
	// ErrBatchUnsupported signals that an older proxy/mock does not support POST batch actions.
	ErrBatchUnsupported = errors.New("curseforge proxy does not support batch endpoint")
)

type jsonCacheEntry struct {
	data      []byte
	expiresAt time.Time
}

// Service interacts with CurseForge (via CraftDeck's Vercel proxy by default or direct BYOK API key).
type Service struct {
	proxyURL       string
	directBase     string
	apiKeyProvider func() string
	client         *http.Client
	testSkipHosts  bool

	mu             sync.Mutex
	cache          map[string]jsonCacheEntry
	lastCall       time.Time
	rateLimitUntil time.Time
}

// NewTestClient creates a mock-friendly Service strictly restricted to `go test` execution.
func NewTestClient(proxyURL string, client *http.Client) *Service {
	if !testing.Testing() {
		panic("NewTestClient is only allowed under go test")
	}
	return &Service{
		proxyURL:      proxyURL,
		directBase:    proxyURL,
		client:        client,
		testSkipHosts: true,
		cache:         make(map[string]jsonCacheEntry),
	}
}

// NewService creates a CurseForge addon service with HTTPS/SSRF redirect protection.
func NewService(apiKeyProvider func() string) *Service {
	allAllowed := make([]string, 0, len(cfAPIAllowedHosts)+len(cfDownloadAllowedHosts))
	allAllowed = append(allAllowed, cfAPIAllowedHosts...)
	allAllowed = append(allAllowed, cfDownloadAllowedHosts...)
	return &Service{
		proxyURL:       DefaultProxyURL,
		directBase:     DirectAPIBase,
		apiKeyProvider: apiKeyProvider,
		client: &http.Client{
			Transport:     safenet.NewSafeTransport(25 * time.Second),
			CheckRedirect: safenet.CheckRedirect(allAllowed),
		},
		cache: make(map[string]jsonCacheEntry),
	}
}

func modLoaderTypeFor(loader string) (int, string) {
	switch strings.ToLower(strings.TrimSpace(loader)) {
	case "forge":
		return 1, "Forge"
	case "fabric":
		return 4, "Fabric"
	case "quilt":
		return 5, "Quilt"
	case "neoforge":
		return 6, "NeoForge"
	default:
		return 0, ""
	}
}

type cfAuthor struct {
	Name string `json:"name"`
}

type cfCategory struct {
	Name string `json:"name"`
}

type cfHash struct {
	Value string `json:"value"`
	Algo  int    `json:"algo"` // 1 = SHA-1, 2 = MD5
}

type cfDependency struct {
	ModID        int `json:"modId"`
	RelationType int `json:"relationType"` // 3 = RequiredDependency
}

type cfFile struct {
	ID               int            `json:"id"`
	ModID            int            `json:"modId"`
	FileName         string         `json:"fileName"`
	FileLength       int64          `json:"fileLength"`
	ReleaseType      int            `json:"releaseType"` // 1 = Release, 2 = Beta, 3 = Alpha
	FileStatus       int            `json:"fileStatus"`
	DownloadURL      string         `json:"downloadUrl"`
	FileDate         string         `json:"fileDate"`
	IsServerPack     bool           `json:"isServerPack"`
	ServerPackFileID int            `json:"serverPackFileId"`
	Hashes           []cfHash       `json:"hashes"`
	GameVersions     []string       `json:"gameVersions"`
	Dependencies     []cfDependency `json:"dependencies"`
}

// RemoteFile exposes CurseForge file metadata for Modpacks and DataPacks.
type RemoteFile struct {
	ID               int
	ModID            int
	FileName         string
	FileLength       int64
	DownloadURL      string
	ReleaseType      int
	FileDate         string
	SHA1             string
	GameVersions     []string
	IsServerPack     bool
	ServerPackFileID int
}

// RemoteMod exposes CurseForge project metadata for Modpacks and DataPacks.
type RemoteMod struct {
	ID                int
	ClassID           int
	Name              string
	Slug              string
	Summary           string
	WebsiteURL        string
	IconURL           string
	AllowDistribution bool
	LatestFiles       []RemoteFile
}

type cfFileIndex struct {
	GameVersion string `json:"gameVersion"`
	ModLoader   int    `json:"modLoader"`
}

type cfMod struct {
	ID                   int           `json:"id"`
	GameID               int           `json:"gameId"`
	ClassID              int           `json:"classId"`
	Name                 string        `json:"name"`
	Slug                 string        `json:"slug"`
	Summary              string        `json:"summary"`
	DownloadCount        float64       `json:"downloadCount"`
	AllowModDistribution *bool         `json:"allowModDistribution"`
	Authors              []cfAuthor    `json:"authors"`
	Categories           []cfCategory  `json:"categories"`
	LatestFiles          []cfFile      `json:"latestFiles"`
	LatestFilesIndexes   []cfFileIndex `json:"latestFilesIndexes"`
	Logo                 struct {
		ThumbnailURL string `json:"thumbnailUrl"`
		URL          string `json:"url"`
	} `json:"logo"`
	Links struct {
		WebsiteURL string `json:"websiteUrl"`
	} `json:"links"`
}

type cfPagination struct {
	Index       int `json:"index"`
	PageSize    int `json:"pageSize"`
	ResultCount int `json:"resultCount"`
	TotalCount  int `json:"totalCount"`
}

type cfSearchResponse struct {
	Data       []cfMod      `json:"data"`
	Pagination cfPagination `json:"pagination"`
}

type cfModResponse struct {
	Data cfMod `json:"data"`
}

type cfFilesResponse struct {
	Data []cfFile `json:"data"`
}

func (s *Service) currentAPIKey() string {
	if s.apiKeyProvider == nil {
		return ""
	}
	return strings.TrimSpace(s.apiKeyProvider())
}

func sanitizeCurseForgeIconURL(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	u, err := safenet.ValidateHTTPSURL(trimmed, cfIconAllowedHosts)
	if err != nil {
		return ""
	}
	return u.String()
}

func sanitizeCurseForgeWebsiteURL(raw, slug, folder string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed != "" {
		if u, err := safenet.ValidateHTTPSURL(trimmed, cfWebAllowedHosts); err == nil {
			return u.String()
		}
	}
	if strings.TrimSpace(slug) != "" {
		seg := "mc-mods"
		switch folder {
		case "plugins":
			seg = "bukkit-plugins"
		case "datapacks":
			seg = "data-packs"
		case "modpacks":
			seg = "modpacks"
		}
		return "https://www.curseforge.com/minecraft/" + seg + "/" + url.PathEscape(strings.TrimSpace(slug))
	}
	return "https://www.curseforge.com/minecraft"
}

func extractMCVersionHint(m cfMod, preferredMC string) string {
	preferredMC = strings.TrimSpace(preferredMC)
	var fallback string
	for _, idx := range m.LatestFilesIndexes {
		gv := strings.TrimSpace(idx.GameVersion)
		if gv == "" {
			continue
		}
		if preferredMC != "" && gv == preferredMC {
			return gv
		}
		if fallback == "" && mcVerTokenRe.MatchString(gv) {
			fallback = gv
		}
	}
	for _, f := range m.LatestFiles {
		for _, gv := range f.GameVersions {
			g := strings.TrimSpace(gv)
			if preferredMC != "" && g == preferredMC {
				return g
			}
			if fallback == "" && mcVerTokenRe.MatchString(g) {
				fallback = g
			}
		}
	}
	return fallback
}

func isDistributionBlocked(m cfMod, targetMC string, loaderID int, folder string) bool {
	if m.AllowModDistribution != nil && !*m.AllowModDistribution {
		return true
	}
	if len(m.LatestFiles) == 0 {
		return false
	}
	// If any matching latest file (or any latest file if no version/loader filter) has a non-empty DownloadURL, 1-click works.
	for _, f := range m.LatestFiles {
		if strings.TrimSpace(f.DownloadURL) == "" {
			continue
		}
		if folder == "mods" && !fileMatchesMC(f, targetMC) {
			continue
		}
		if folder == "mods" && loaderID > 0 && !fileMatchesLoader(f, loaderID) {
			continue
		}
		return false
	}
	// Check if there were ANY latest files mentioning this version/loader whose DownloadURL was empty.
	sawRelevant := false
	for _, f := range m.LatestFiles {
		if folder == "mods" && (!fileMatchesMC(f, targetMC) || (loaderID > 0 && !fileMatchesLoader(f, loaderID))) {
			continue
		}
		sawRelevant = true
		if strings.TrimSpace(f.DownloadURL) != "" {
			return false
		}
	}
	if sawRelevant {
		return true
	}
	// If none of LatestFiles had a DownloadURL at all, treat as manual download only.
	for _, f := range m.LatestFiles {
		if strings.TrimSpace(f.DownloadURL) != "" {
			return false
		}
	}
	return true
}

func (s *Service) modToAddonProject(m cfMod, folder, targetMC string, loaderID int) model.AddonProject {
	author := "CurseForge"
	if len(m.Authors) > 0 && strings.TrimSpace(m.Authors[0].Name) != "" {
		author = strings.TrimSpace(m.Authors[0].Name)
	}
	cats := make([]string, 0, len(m.Categories))
	for _, c := range m.Categories {
		if strings.TrimSpace(c.Name) != "" {
			cats = append(cats, strings.TrimSpace(c.Name))
		}
	}
	pt := "mod"
	switch folder {
	case "plugins":
		pt = "plugin"
	case "datapacks":
		pt = "datapack"
	case "modpacks":
		pt = "modpack"
	}
	iconRaw := m.Logo.ThumbnailURL
	if iconRaw == "" {
		iconRaw = m.Logo.URL
	}
	return model.AddonProject{
		ID:                 strconv.Itoa(m.ID),
		Slug:               m.Slug,
		Title:              m.Name,
		Description:        m.Summary,
		Author:             author,
		IconURL:            sanitizeCurseForgeIconURL(iconRaw),
		Downloads:          int64(m.DownloadCount),
		Categories:         cats,
		ProjectType:        pt,
		Source:             "curseforge",
		WebsiteURL:         sanitizeCurseForgeWebsiteURL(m.Links.WebsiteURL, m.Slug, folder),
		ManualDownloadOnly: isDistributionBlocked(m, targetMC, loaderID, folder),
		GameVersionHint:    extractMCVersionHint(m, targetMC),
	}
}

// SearchByKind queries CurseForge for mods (strict MC version + loader) or plugins (MC version + Bukkit fallback).
func (s *Service) SearchByKind(ctx context.Context, inst model.ServerInstance, kind, query string, limit int) ([]model.AddonProject, error) {
	folder := modrinth.ResolveFolder(inst, kind)
	if folder == "" {
		return nil, errors.New("este tipo de servidor no soporta esta categoría de complementos")
	}
	if limit <= 0 || limit > 40 {
		limit = 24
	}

	classID := classIDMods
	loaderID := 0
	if folder == "plugins" {
		classID = classIDBukkitPlugins
	} else {
		loaderID, _ = modLoaderTypeFor(modrinth.DetectModSubLoader(inst))
	}

	qTrim := strings.TrimSpace(query)
	mcVer := strings.TrimSpace(inst.MCVersion)

	hits, err := s.searchRaw(ctx, classID, mcVer, loaderID, qTrim, limit)
	if err != nil {
		return nil, err
	}

	// For Bukkit Plugins, CurseForge projects often lack exact latest MCVersion tags: fall back to general Bukkit search.
	if folder == "plugins" && len(hits) < 3 && mcVer != "" {
		extra, err := s.searchRaw(ctx, classID, "", 0, qTrim, limit)
		if err == nil {
			seen := make(map[int]bool, len(hits))
			for _, h := range hits {
				seen[h.ID] = true
			}
			for _, h := range extra {
				if seen[h.ID] {
					continue
				}
				seen[h.ID] = true
				hits = append(hits, h)
				if len(hits) >= limit {
					break
				}
			}
		} else if len(hits) == 0 {
			return nil, err
		}
	}

	out := make([]model.AddonProject, 0, len(hits))
	for _, m := range hits {
		if !isProjectCompatibleWithFolder(m, folder) {
			continue
		}
		out = append(out, s.modToAddonProject(m, folder, mcVer, loaderID))
	}
	return out, nil
}

func (s *Service) searchRaw(ctx context.Context, classID int, mcVersion string, loaderID int, query string, limit int) ([]cfMod, error) {
	hits, _, err := s.searchRawPage(ctx, classID, mcVersion, loaderID, query, limit, 0)
	return hits, err
}

func (s *Service) searchRawPage(ctx context.Context, classID int, mcVersion string, loaderID int, query string, limit, offset int) ([]cfMod, int, error) {
	apiKey := s.currentAPIKey()
	if offset < 0 {
		offset = 0
	}
	if apiKey == "" && offset > 500 {
		return nil, 0, nil
	}

	params := url.Values{}
	var endpoint string

	sortField := "2"
	if strings.TrimSpace(query) != "" {
		sortField = "6"
	}

	if apiKey != "" {
		params.Set("gameId", strconv.Itoa(minecraftGameID))
		params.Set("classId", strconv.Itoa(classID))
		params.Set("sortField", sortField)
		params.Set("sortOrder", "desc")
		params.Set("pageSize", strconv.Itoa(limit))
		if offset > 0 {
			params.Set("index", strconv.Itoa(offset))
		}
		if query != "" {
			params.Set("searchFilter", query)
		}
		if mcVersion != "" {
			params.Set("gameVersion", mcVersion)
		}
		if (classID == classIDMods || classID == classIDModpacks) && loaderID > 0 {
			params.Set("modLoaderType", strconv.Itoa(loaderID))
		}
		endpoint = s.directBase + "/mods/search?" + params.Encode()
	} else {
		params.Set("action", "search")
		params.Set("classId", strconv.Itoa(classID))
		params.Set("sortField", sortField)
		params.Set("pageSize", strconv.Itoa(limit))
		if offset > 0 {
			params.Set("index", strconv.Itoa(offset))
		}
		if query != "" {
			params.Set("searchFilter", query)
		}
		if mcVersion != "" {
			params.Set("gameVersion", mcVersion)
		}
		if (classID == classIDMods || classID == classIDModpacks) && loaderID > 0 {
			params.Set("modLoaderType", strconv.Itoa(loaderID))
		}
		endpoint = s.proxyURL + "?" + params.Encode()
	}

	var parsed cfSearchResponse
	if err := s.fetchJSON(ctx, endpoint, apiKey, &parsed); err != nil {
		return nil, 0, err
	}
	return parsed.Data, parsed.Pagination.TotalCount, nil
}

func (s *Service) fetchModInfo(ctx context.Context, modID string) (cfMod, error) {
	apiKey := s.currentAPIKey()
	var endpoint string
	if apiKey != "" {
		endpoint = s.directBase + "/mods/" + url.PathEscape(modID)
	} else {
		endpoint = s.proxyURL + "?action=mod&modId=" + url.QueryEscape(modID)
	}
	var parsed cfModResponse
	if err := s.fetchJSON(ctx, endpoint, apiKey, &parsed); err != nil {
		return cfMod{}, err
	}
	return parsed.Data, nil
}

func (s *Service) fetchModFiles(ctx context.Context, modID, mcVersion string, loaderID int) ([]cfFile, error) {
	apiKey := s.currentAPIKey()
	params := url.Values{}
	var endpoint string

	if apiKey != "" {
		params.Set("pageSize", "50")
		if mcVersion != "" {
			params.Set("gameVersion", mcVersion)
		}
		if loaderID > 0 {
			params.Set("modLoaderType", strconv.Itoa(loaderID))
		}
		endpoint = s.directBase + "/mods/" + url.PathEscape(modID) + "/files?" + params.Encode()
	} else {
		params.Set("action", "files")
		params.Set("modId", modID)
		params.Set("pageSize", "50")
		if mcVersion != "" {
			params.Set("gameVersion", mcVersion)
		}
		if loaderID > 0 {
			params.Set("modLoaderType", strconv.Itoa(loaderID))
		}
		endpoint = s.proxyURL + "?" + params.Encode()
	}

	var parsed cfFilesResponse
	if err := s.fetchJSON(ctx, endpoint, apiKey, &parsed); err != nil {
		return nil, err
	}
	return parsed.Data, nil
}

type cfSingleFileResponse struct {
	Data cfFile `json:"data"`
}

func (s *Service) fetchSingleFile(ctx context.Context, modID, fileID string) (cfFile, error) {
	apiKey := s.currentAPIKey()
	var endpoint string
	if apiKey != "" {
		endpoint = s.directBase + "/mods/" + url.PathEscape(modID) + "/files/" + url.PathEscape(fileID)
	} else {
		params := url.Values{}
		params.Set("action", "file")
		params.Set("modId", modID)
		params.Set("fileId", fileID)
		endpoint = s.proxyURL + "?" + params.Encode()
	}
	var parsed cfSingleFileResponse
	if err := s.fetchJSON(ctx, endpoint, apiKey, &parsed); err != nil {
		return cfFile{}, err
	}
	return parsed.Data, nil
}

func toRemoteFile(f cfFile) RemoteFile {
	return RemoteFile{
		ID:               f.ID,
		ModID:            f.ModID,
		FileName:         f.FileName,
		FileLength:       f.FileLength,
		DownloadURL:      strings.TrimSpace(f.DownloadURL),
		ReleaseType:      f.ReleaseType,
		FileDate:         f.FileDate,
		SHA1:             extractSHA1(f.Hashes),
		GameVersions:     f.GameVersions,
		IsServerPack:     f.IsServerPack,
		ServerPackFileID: f.ServerPackFileID,
	}
}

func toRemoteMod(m cfMod) RemoteMod {
	allowDist := true
	if m.AllowModDistribution != nil {
		allowDist = *m.AllowModDistribution
	}
	folder := "modpacks"
	if m.ClassID == classIDDataPacks {
		folder = "datapacks"
	} else if m.ClassID == classIDMods {
		folder = "mods"
	} else if m.ClassID == classIDBukkitPlugins {
		folder = "plugins"
	}
	iconRaw := m.Logo.ThumbnailURL
	if iconRaw == "" {
		iconRaw = m.Logo.URL
	}
	files := make([]RemoteFile, 0, len(m.LatestFiles))
	for _, f := range m.LatestFiles {
		files = append(files, toRemoteFile(f))
	}
	return RemoteMod{
		ID:                m.ID,
		ClassID:           m.ClassID,
		Name:              m.Name,
		Slug:              m.Slug,
		Summary:           m.Summary,
		WebsiteURL:        sanitizeCurseForgeWebsiteURL(m.Links.WebsiteURL, m.Slug, folder),
		IconURL:           sanitizeCurseForgeIconURL(iconRaw),
		AllowDistribution: allowDist,
		LatestFiles:       files,
	}
}

// FetchRemoteMod returns sanitized CurseForge metadata for a modpack or datapack project.
func (s *Service) FetchRemoteMod(ctx context.Context, modID string) (RemoteMod, error) {
	cleanID := strings.TrimSpace(modID)
	if !numericIDRe.MatchString(cleanID) {
		return RemoteMod{}, errors.New("ID de proyecto CurseForge inválido")
	}
	m, err := s.fetchModInfo(ctx, cleanID)
	if err != nil {
		return RemoteMod{}, err
	}
	return toRemoteMod(m), nil
}

func dedupePositiveInts(ids []int) []int {
	seen := make(map[int]struct{}, len(ids))
	out := make([]int, 0, len(ids))
	for _, id := range ids {
		if id <= 0 {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	return out
}

// FetchRemoteFilesBatch resolves metadata for many CurseForge file IDs in chunks of 50.
func (s *Service) FetchRemoteFilesBatch(ctx context.Context, fileIDs []int, onChunkDone func(done, total int)) (map[int]RemoteFile, error) {
	unique := dedupePositiveInts(fileIDs)
	out := make(map[int]RemoteFile, len(unique))
	if len(unique) == 0 {
		return out, nil
	}

	apiKey := s.currentAPIKey()
	endpoint := s.proxyURL + "?action=filesBatch"
	if apiKey != "" {
		endpoint = s.directBase + "/mods/files"
	}

	for start := 0; start < len(unique); start += batchChunkSize {
		if err := ctx.Err(); err != nil {
			return out, err
		}
		end := start + batchChunkSize
		if end > len(unique) {
			end = len(unique)
		}
		chunk := unique[start:end]
		payload, err := json.Marshal(struct {
			FileIDs []int `json:"fileIds"`
		}{FileIDs: chunk})
		if err != nil {
			return out, err
		}

		var parsed cfFilesResponse
		if err := s.doJSONRequest(ctx, http.MethodPost, endpoint, apiKey, payload, &parsed); err != nil {
			return out, err
		}
		for _, f := range parsed.Data {
			if f.ID > 0 {
				out[f.ID] = toRemoteFile(f)
			}
		}
		if onChunkDone != nil {
			onChunkDone(end, len(unique))
		}
	}
	return out, nil
}

// FetchRemoteModsBatch resolves sanitized metadata for many CurseForge project IDs in chunks of 50.
func (s *Service) FetchRemoteModsBatch(ctx context.Context, modIDs []int) (map[int]RemoteMod, error) {
	unique := dedupePositiveInts(modIDs)
	out := make(map[int]RemoteMod, len(unique))
	if len(unique) == 0 {
		return out, nil
	}

	apiKey := s.currentAPIKey()
	endpoint := s.proxyURL + "?action=modsBatch"
	if apiKey != "" {
		endpoint = s.directBase + "/mods"
	}

	for start := 0; start < len(unique); start += batchChunkSize {
		if err := ctx.Err(); err != nil {
			return out, err
		}
		end := start + batchChunkSize
		if end > len(unique) {
			end = len(unique)
		}
		chunk := unique[start:end]
		payload, err := json.Marshal(struct {
			ModIDs []int `json:"modIds"`
		}{ModIDs: chunk})
		if err != nil {
			return out, err
		}

		var parsed struct {
			Data []cfMod `json:"data"`
		}
		if err := s.doJSONRequest(ctx, http.MethodPost, endpoint, apiKey, payload, &parsed); err != nil {
			return out, err
		}
		for _, m := range parsed.Data {
			if m.ID > 0 {
				out[m.ID] = toRemoteMod(m)
			}
		}
	}
	return out, nil
}

// FetchRemoteModFiles returns published CurseForge files for modID filtered by optional mcVersion and loaderID.
func (s *Service) FetchRemoteModFiles(ctx context.Context, modID, mcVersion string, loaderID int) ([]RemoteFile, error) {
	cleanID := strings.TrimSpace(modID)
	if !numericIDRe.MatchString(cleanID) {
		return nil, errors.New("ID de proyecto CurseForge inválido")
	}
	raw, err := s.fetchModFiles(ctx, cleanID, strings.TrimSpace(mcVersion), loaderID)
	if err != nil {
		return nil, err
	}
	out := make([]RemoteFile, 0, len(raw))
	for _, f := range raw {
		out = append(out, toRemoteFile(f))
	}
	return out, nil
}

// FetchRemoteFile fetches exact metadata (including downloadUrl and SHA-1) for one CurseForge file.
func (s *Service) FetchRemoteFile(ctx context.Context, modID, fileID string) (RemoteFile, error) {
	cleanMod := strings.TrimSpace(modID)
	cleanFile := strings.TrimSpace(fileID)
	if !numericIDRe.MatchString(cleanMod) || !numericIDRe.MatchString(cleanFile) {
		return RemoteFile{}, errors.New("identificador de archivo CurseForge inválido")
	}
	f, err := s.fetchSingleFile(ctx, cleanMod, cleanFile)
	if err != nil {
		return RemoteFile{}, err
	}
	return toRemoteFile(f), nil
}

// DownloadVerifiedFile downloads a CurseForge CDN file strictly verifying its SHA-1 checksum.
func (s *Service) DownloadVerifiedFile(ctx context.Context, targetURL, destPath, expectedSHA1 string) error {
	return s.downloadVerifiedWithOptions(ctx, targetURL, destPath, expectedSHA1, maxAddonDownloadBytes, addonDownloadTimeout, 4, nil)
}

// DownloadVerifiedArchive downloads a large CurseForge Server Pack archive with SHA-1 verification and progress updates.
func (s *Service) DownloadVerifiedArchive(ctx context.Context, targetURL, destPath, expectedSHA1 string, maxBytes int64, onProgress func(downloaded, total int64)) error {
	if maxBytes <= 0 {
		maxBytes = maxServerPackDownloadBytes
	}
	return s.downloadVerifiedWithOptions(ctx, targetURL, destPath, expectedSHA1, maxBytes, serverPackDownloadTimeout, 3, onProgress)
}

// SearchDataPacks searches CurseForge (classId=6945) for Minecraft DataPacks.
func (s *Service) SearchDataPacks(ctx context.Context, mcVersion, query string, limit int) ([]model.AddonProject, error) {
	if limit <= 0 || limit > 40 {
		limit = 24
	}
	qTrim := strings.TrimSpace(query)
	mcVer := strings.TrimSpace(mcVersion)
	hits, err := s.searchRaw(ctx, classIDDataPacks, mcVer, 0, qTrim, limit)
	if err != nil {
		return nil, err
	}
	if len(hits) < 3 && mcVer != "" {
		if extra, fbErr := s.searchRaw(ctx, classIDDataPacks, "", 0, qTrim, limit); fbErr == nil {
			seen := make(map[int]bool, len(hits))
			for _, h := range hits {
				seen[h.ID] = true
			}
			for _, h := range extra {
				if !seen[h.ID] {
					seen[h.ID] = true
					hits = append(hits, h)
					if len(hits) >= limit {
						break
					}
				}
			}
		}
	}
	out := make([]model.AddonProject, 0, len(hits))
	for _, m := range hits {
		if m.ClassID != 0 && m.ClassID != classIDDataPacks {
			continue
		}
		p := s.modToAddonProject(m, "datapacks", mcVer, 0)
		if len(m.LatestFiles) > 0 {
			hasZip := false
			for _, f := range m.LatestFiles {
				if strings.HasSuffix(strings.ToLower(strings.TrimSpace(f.FileName)), ".zip") && strings.TrimSpace(f.DownloadURL) != "" {
					hasZip = true
					break
				}
			}
			if !hasZip {
				p.ManualDownloadOnly = true
			}
		}
		out = append(out, p)
	}
	return out, nil
}

// InstallDataPack downloads and validates a CurseForge DataPack (.zip) with SHA-1 verification into <level-name>/datapacks/.
func (s *Service) InstallDataPack(ctx context.Context, inst model.ServerInstance, projectID string) (model.AddonInstallResult, error) {
	cleanID := strings.TrimSpace(projectID)
	if !numericIDRe.MatchString(cleanID) {
		return model.AddonInstallResult{}, errors.New("ID de proyecto CurseForge inválido")
	}
	dpDir, _, err := worlds.ResolveDataPacksDir(inst.Dir)
	if err != nil {
		return model.AddonInstallResult{}, err
	}
	if err := os.MkdirAll(dpDir, 0o755); err != nil {
		return model.AddonInstallResult{}, err
	}

	info, merr := s.fetchModInfo(ctx, cleanID)
	if merr == nil && info.ClassID != 0 && info.ClassID != classIDDataPacks {
		return model.AddonInstallResult{}, errors.New("este proyecto de CurseForge no pertenece a DataPacks")
	}

	mcVer := strings.TrimSpace(inst.MCVersion)
	files, err := s.fetchModFiles(ctx, cleanID, mcVer, 0)
	if err != nil {
		return model.AddonInstallResult{}, err
	}
	if len(files) == 0 && mcVer != "" {
		if fb, fbErr := s.fetchModFiles(ctx, cleanID, "", 0); fbErr == nil {
			files = fb
		}
	}

	var zips []cfFile
	for _, f := range files {
		if strings.HasSuffix(strings.ToLower(strings.TrimSpace(f.FileName)), ".zip") {
			zips = append(zips, f)
		}
	}
	if len(zips) == 0 {
		return model.AddonInstallResult{}, errors.New("no hay archivo .zip disponible para este DataPack en CurseForge")
	}
	sort.SliceStable(zips, func(i, j int) bool {
		a, b := zips[i], zips[j]
		aURL := strings.TrimSpace(a.DownloadURL) != ""
		bURL := strings.TrimSpace(b.DownloadURL) != ""
		if aURL != bURL {
			return aURL
		}
		if a.ReleaseType != b.ReleaseType {
			return releaseRank(a.ReleaseType) < releaseRank(b.ReleaseType)
		}
		return a.FileDate > b.FileDate
	})
	selected := zips[0]
	if strings.TrimSpace(selected.DownloadURL) == "" {
		webURL := sanitizeCurseForgeWebsiteURL(info.Links.WebsiteURL, info.Slug, "datapacks")
		return model.AddonInstallResult{}, fmt.Errorf("%w: descarga manualmente desde %s e impórtalo con 'Importar .zip'", errManualDownloadOnly, webURL)
	}
	safeName, err := worlds.ValidateDataPackFileName(selected.FileName)
	if err != nil {
		return model.AddonInstallResult{}, err
	}
	sha1Hex := extractSHA1(selected.Hashes)
	if sha1Hex == "" {
		return model.AddonInstallResult{}, fmt.Errorf("el archivo %s de CurseForge no incluye hash SHA-1 verificable", safeName)
	}
	destPath := filepath.Join(dpDir, safeName)
	if err := s.downloadVerified(ctx, selected.DownloadURL, destPath, sha1Hex); err != nil {
		return model.AddonInstallResult{}, err
	}
	if err := worlds.ValidateDataPackZip(destPath); err != nil {
		_ = os.Remove(destPath)
		return model.AddonInstallResult{}, err
	}
	return model.AddonInstallResult{
		FileName:     safeName,
		Dependencies: []string{},
	}, nil
}

// SearchModpacks searches CurseForge (classId=4471) for Minecraft Modpacks.
func (s *Service) SearchModpacks(ctx context.Context, mcVersion, loader, query string, limit int) ([]model.AddonProject, error) {
	page, err := s.SearchModpacksPage(ctx, mcVersion, loader, query, limit, 0)
	if err != nil {
		return nil, err
	}
	return page.Items, nil
}

// SearchModpacksPage searches a paginated slice of CurseForge (classId=4471) Modpacks.
func (s *Service) SearchModpacksPage(ctx context.Context, mcVersion, loader, query string, limit, offset int) (model.ModpackSearchPage, error) {
	if limit <= 0 || limit > 40 {
		limit = 24
	}
	if offset < 0 {
		offset = 0
	}
	loaderID, _ := modLoaderTypeFor(loader)
	qTrim := strings.TrimSpace(query)
	mcVer := strings.TrimSpace(mcVersion)
	hits, totalCount, err := s.searchRawPage(ctx, classIDModpacks, mcVer, loaderID, qTrim, limit, offset)
	if err != nil {
		return model.ModpackSearchPage{}, err
	}
	out := make([]model.AddonProject, 0, len(hits))
	for _, m := range hits {
		if m.ClassID != 0 && m.ClassID != classIDModpacks {
			continue
		}
		p := s.modToAddonProject(m, "modpacks", mcVer, loaderID)
		p.ManualDownloadOnly = false // Modpacks with empty latestFiles downloadUrls can still resolve server packs or individual manifest files
		if m.AllowModDistribution != nil && !*m.AllowModDistribution && len(m.LatestFiles) > 0 && strings.TrimSpace(m.LatestFiles[0].DownloadURL) == "" && m.LatestFiles[0].ServerPackFileID == 0 {
			p.ManualDownloadOnly = true
		}
		out = append(out, p)
	}
	total := totalCount
	if total < offset+len(out) {
		total = offset + len(out)
	}
	nextOffset := offset + len(hits)
	hasMore := len(hits) >= limit && nextOffset < total && (s.currentAPIKey() != "" || nextOffset <= 500)
	return model.ModpackSearchPage{
		Items:   out,
		Total:   total,
		Offset:  offset,
		HasMore: hasMore,
	}, nil
}

// InstallByKind downloads the latest compatible version of projectID (and required dependencies) from CurseForge into mods/ or plugins/.
func (s *Service) InstallByKind(ctx context.Context, inst model.ServerInstance, kind, projectID string) (model.AddonInstallResult, error) {
	folder := modrinth.ResolveFolder(inst, kind)
	if folder == "" {
		return model.AddonInstallResult{}, errors.New("este tipo de servidor no soporta esa categoría de complementos")
	}
	cleanID := strings.TrimSpace(projectID)
	if !numericIDRe.MatchString(cleanID) {
		return model.AddonInstallResult{}, errors.New("ID de proyecto CurseForge inválido")
	}

	destDir := filepath.Join(inst.Dir, folder)
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return model.AddonInstallResult{}, err
	}

	visited := make(map[string]bool)
	var depsInstalled []string
	var manualDeps []model.ManualDependency
	mainFile, err := s.installRecursive(ctx, inst, folder, destDir, cleanID, 0, visited, &depsInstalled, &manualDeps)
	if err != nil {
		return model.AddonInstallResult{}, err
	}
	if depsInstalled == nil {
		depsInstalled = []string{}
	}
	return model.AddonInstallResult{
		FileName:           mainFile,
		Dependencies:       depsInstalled,
		ManualDependencies: manualDeps,
	}, nil
}

func (s *Service) installRecursive(
	ctx context.Context,
	inst model.ServerInstance,
	folder string,
	destDir string,
	modID string,
	depth int,
	visited map[string]bool,
	depsOut *[]string,
	manualDepsOut *[]model.ManualDependency,
) (string, error) {
	if visited[modID] {
		return "", nil
	}
	visited[modID] = true

	loaderID := 0
	var loaderName string
	if folder == "mods" {
		loaderID, loaderName = modLoaderTypeFor(modrinth.DetectModSubLoader(inst))
	}

	mcVer := strings.TrimSpace(inst.MCVersion)
	files, err := s.fetchModFiles(ctx, modID, mcVer, loaderID)
	if err != nil {
		return "", err
	}
	if folder == "plugins" && len(files) == 0 && mcVer != "" {
		files, err = s.fetchModFiles(ctx, modID, "", 0)
		if err != nil {
			return "", err
		}
	}

	// If author disabled external distribution completely, fail fast with helpful message.
	var modMeta cfMod
	hasMeta := false
	getMeta := func() cfMod {
		if hasMeta {
			return modMeta
		}
		if info, merr := s.fetchModInfo(ctx, modID); merr == nil {
			modMeta = info
			hasMeta = true
		}
		return modMeta
	}

	if folder == "plugins" || depth == 0 {
		info := getMeta()
		if folder == "plugins" && info.ClassID != 0 && info.ClassID != classIDBukkitPlugins {
			return "", errors.New("este proyecto de CurseForge es un mod (no un plugin Bukkit/Paper) y no es compatible con este servidor")
		}
		if folder == "mods" && info.ClassID != 0 && info.ClassID != classIDMods {
			return "", errors.New("este proyecto de CurseForge es un plugin Bukkit/Paper (no un mod) y no es compatible con este cargador de mods")
		}
	}

	selected, selErr := pickBestCurseFile(files, mcVer, loaderID, folder)
	if selErr != nil {
		if errors.Is(selErr, errManualDownloadOnly) {
			info := getMeta()
			webURL := sanitizeCurseForgeWebsiteURL(info.Links.WebsiteURL, info.Slug, folder)
			return "", fmt.Errorf("%w: descarga manualmente desde %s e impórtalo con 'Importar .jar'", errManualDownloadOnly, webURL)
		}
		if loaderName == "" {
			loaderName = folder
		}
		return "", fmt.Errorf("no hay versión compatible en CurseForge para Minecraft %s (%s): %w", mcVer, loaderName, selErr)
	}

	fileName, err := validateInstallableJarName(selected.FileName)
	if err != nil {
		return "", fmt.Errorf("archivo de complemento inválido en CurseForge (%q): %w", selected.FileName, err)
	}

	sha1Hex := extractSHA1(selected.Hashes)
	if sha1Hex == "" {
		return "", fmt.Errorf("el archivo %s de CurseForge no incluye hash SHA-1 verificable", fileName)
	}

	destPath := filepath.Join(destDir, fileName)
	if _, statErr := os.Stat(destPath); statErr != nil {
		if err := s.downloadVerified(ctx, selected.DownloadURL, destPath, sha1Hex); err != nil {
			return "", err
		}
	}

	if depth > 0 {
		*depsOut = append(*depsOut, fileName)
	}

	if depth < 2 {
		for _, dep := range selected.Dependencies {
			if dep.RelationType != 3 || dep.ModID <= 0 { // 3 = RequiredDependency
				continue
			}
			if len(*depsOut) >= maxTransitiveDeps {
				break
			}
			depID := strconv.Itoa(dep.ModID)
			if visited[depID] {
				continue
			}
			if _, derr := s.installRecursive(ctx, inst, folder, destDir, depID, depth+1, visited, depsOut, manualDepsOut); derr != nil {
				if errors.Is(derr, errManualDownloadOnly) {
					depInfo, _ := s.fetchModInfo(ctx, depID)
					depName := strings.TrimSpace(depInfo.Name)
					if depName == "" {
						if folder == "plugins" {
							depName = "Plugin #" + depID
						} else {
							depName = "Mod #" + depID
						}
					}
					*manualDepsOut = append(*manualDepsOut, model.ManualDependency{
						Name: depName,
						URL:  sanitizeCurseForgeWebsiteURL(depInfo.Links.WebsiteURL, depInfo.Slug, folder),
					})
					continue
				}
				return fileName, fmt.Errorf("error instalando dependencia requerida #%s: %w", depID, derr)
			}
		}
	}

	return fileName, nil
}

func fileMatchesMC(f cfFile, targetMC string) bool {
	if targetMC == "" {
		return true
	}
	for _, gv := range f.GameVersions {
		if strings.EqualFold(strings.TrimSpace(gv), targetMC) {
			return true
		}
	}
	return false
}

func fileMatchesLoader(f cfFile, loaderID int) bool {
	if loaderID <= 0 {
		return true
	}
	_, loaderName := modLoaderTypeForByID(loaderID)
	if loaderName == "" {
		return true
	}
	hasAnyLoaderTag := false
	for _, gv := range f.GameVersions {
		low := strings.ToLower(strings.TrimSpace(gv))
		switch low {
		case "forge", "fabric", "quilt", "neoforge":
			hasAnyLoaderTag = true
			if low == strings.ToLower(loaderName) {
				return true
			}
		}
	}
	// If the CurseForge endpoint already filtered by modLoaderType and omitted the loader string in gameVersions, accept it.
	return !hasAnyLoaderTag
}

func modLoaderTypeForByID(id int) (int, string) {
	switch id {
	case 1:
		return 1, "Forge"
	case 4:
		return 4, "Fabric"
	case 5:
		return 5, "Quilt"
	case 6:
		return 6, "NeoForge"
	default:
		return 0, ""
	}
}

func isModOnlyFile(f cfFile) bool {
	hasModLoader := false
	hasPluginLoader := false
	for _, gv := range f.GameVersions {
		switch strings.ToLower(strings.TrimSpace(gv)) {
		case "forge", "fabric", "neoforge", "quilt":
			hasModLoader = true
		case "bukkit", "spigot", "paper", "purpur", "folia":
			hasPluginLoader = true
		}
	}
	if hasModLoader && !hasPluginLoader {
		return true
	}
	lowName := strings.ToLower(strings.TrimSpace(f.FileName))
	if lowName != "" {
		hasNamePlugin := strings.Contains(lowName, "bukkit") ||
			strings.Contains(lowName, "spigot") ||
			strings.Contains(lowName, "paper") ||
			strings.Contains(lowName, "purpur") ||
			strings.Contains(lowName, "folia")
		hasNameMod := strings.Contains(lowName, "-fabric") ||
			strings.Contains(lowName, "_fabric") ||
			strings.Contains(lowName, "-forge") ||
			strings.Contains(lowName, "_forge") ||
			strings.Contains(lowName, "-neoforge") ||
			strings.Contains(lowName, "_neoforge") ||
			strings.Contains(lowName, "-quilt") ||
			strings.Contains(lowName, "_quilt")
		if hasNameMod && !hasNamePlugin {
			return true
		}
	}
	return false
}

func isProjectCompatibleWithFolder(m cfMod, folder string) bool {
	if folder == "plugins" {
		if m.ClassID != 0 && m.ClassID != classIDBukkitPlugins {
			return false
		}
		if len(m.LatestFiles) > 0 {
			hasUsablePluginJar := false
			for _, f := range m.LatestFiles {
				if strings.HasSuffix(strings.ToLower(strings.TrimSpace(f.FileName)), ".jar") && !isModOnlyFile(f) {
					hasUsablePluginJar = true
					break
				}
			}
			if !hasUsablePluginJar {
				return false
			}
		}
		return true
	}
	if folder == "mods" {
		if m.ClassID != 0 && m.ClassID != classIDMods {
			return false
		}
	}
	return true
}

func pickBestCurseFile(files []cfFile, mcVer string, loaderID int, folder string) (cfFile, error) {
	if len(files) == 0 {
		return cfFile{}, errors.New("sin archivos publicados")
	}

	jars := make([]cfFile, 0, len(files))
	for _, f := range files {
		if !strings.HasSuffix(strings.ToLower(strings.TrimSpace(f.FileName)), ".jar") {
			continue
		}
		if folder == "plugins" && isModOnlyFile(f) {
			continue
		}
		if folder == "mods" {
			if !fileMatchesMC(f, mcVer) || !fileMatchesLoader(f, loaderID) {
				continue
			}
		}
		jars = append(jars, f)
	}
	if len(jars) == 0 {
		return cfFile{}, errors.New("ningún archivo .jar compatible")
	}

	sort.SliceStable(jars, func(i, j int) bool {
		a, b := jars[i], jars[j]
		aHasURL := strings.TrimSpace(a.DownloadURL) != ""
		bHasURL := strings.TrimSpace(b.DownloadURL) != ""
		if aHasURL != bHasURL {
			return aHasURL
		}
		if mcVer != "" {
			aExact := fileMatchesMC(a, mcVer)
			bExact := fileMatchesMC(b, mcVer)
			if aExact != bExact {
				return aExact
			}
		}
		if a.ReleaseType != b.ReleaseType {
			return releaseRank(a.ReleaseType) < releaseRank(b.ReleaseType)
		}
		if a.FileDate != b.FileDate {
			return a.FileDate > b.FileDate
		}
		return a.ID > b.ID
	})

	if strings.TrimSpace(jars[0].DownloadURL) == "" {
		return cfFile{}, errManualDownloadOnly
	}
	return jars[0], nil
}

func releaseRank(rt int) int {
	switch rt {
	case 1: // Release
		return 0
	case 2: // Beta
		return 1
	default: // Alpha / other
		return 2
	}
}

func extractSHA1(hashes []cfHash) string {
	for _, h := range hashes {
		if h.Algo == 1 {
			v := strings.TrimSpace(h.Value)
			if sha1HexRe.MatchString(v) {
				return strings.ToLower(v)
			}
		}
	}
	return ""
}

func validateInstallableJarName(name string) (string, error) {
	if name == "" || strings.ContainsAny(name, `/\`) || strings.Contains(name, "..") {
		return "", errors.New("nombre de archivo inválido")
	}
	base := filepath.Base(name)
	if base != name || !strings.HasSuffix(strings.ToLower(base), ".jar") {
		return "", errors.New("solo se permiten archivos .jar")
	}
	return base, nil
}

func parseRetryAfter(raw string, maxSeconds int) (time.Duration, bool) {
	if maxSeconds <= 0 {
		return 0, false
	}
	secs, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || secs <= 0 {
		return 0, false
	}
	if secs > maxSeconds {
		secs = maxSeconds
	}
	return time.Duration(secs) * time.Second, true
}

func exponentialRetryBackoff(attempt int) time.Duration {
	switch attempt {
	case 0:
		return 1 * time.Second
	case 1:
		return 2 * time.Second
	case 2:
		return 4 * time.Second
	case 3:
		return 8 * time.Second
	default:
		return 15 * time.Second
	}
}

func (s *Service) noteRateLimit(wait time.Duration) {
	if wait <= 0 {
		return
	}
	until := time.Now().Add(wait)
	s.mu.Lock()
	if until.After(s.rateLimitUntil) {
		s.rateLimitUntil = until
	}
	s.mu.Unlock()
}

func (s *Service) waitRateLimit(ctx context.Context) error {
	s.mu.Lock()
	now := time.Now()
	nextSlot := s.lastCall.Add(minReqInterval)
	if nextSlot.Before(now) {
		nextSlot = now
	}
	if s.rateLimitUntil.After(nextSlot) {
		nextSlot = s.rateLimitUntil
	}
	s.lastCall = nextSlot
	wait := time.Until(nextSlot)
	s.mu.Unlock()

	if wait <= 0 {
		return nil
	}
	t := time.NewTimer(wait)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

func (s *Service) fetchJSON(ctx context.Context, targetURL, apiKey string, out any) error {
	return s.doJSONRequest(ctx, http.MethodGet, targetURL, apiKey, nil, out)
}

func (s *Service) doJSONRequest(ctx context.Context, method, targetURL, apiKey string, reqBody []byte, out any) error {
	if !s.testSkipHosts {
		if _, err := safenet.ValidateHTTPSURL(targetURL, cfAPIAllowedHosts); err != nil {
			return err
		}
	}

	isGET := method == http.MethodGet
	cacheKey := targetURL
	if apiKey != "" {
		cacheKey = "byok|" + targetURL
	}

	if isGET {
		s.mu.Lock()
		if entry, ok := s.cache[cacheKey]; ok && time.Now().Before(entry.expiresAt) {
			s.mu.Unlock()
			return json.Unmarshal(entry.data, out)
		}
		s.mu.Unlock()
	}

	var lastErr error
	const maxAttempts = 5
	for attempt := 0; attempt < maxAttempts; attempt++ {
		if err := s.waitRateLimit(ctx); err != nil {
			return err
		}

		reqCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
		var bodyReader io.Reader
		if reqBody != nil {
			bodyReader = bytes.NewReader(reqBody)
		}
		req, err := http.NewRequestWithContext(reqCtx, method, targetURL, bodyReader)
		if err != nil {
			cancel()
			return err
		}
		req.Header.Set("User-Agent", userAgent)
		req.Header.Set("Accept", "application/json")
		if reqBody != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if apiKey != "" {
			req.Header.Set("x-api-key", apiKey)
		}

		resp, err := s.client.Do(req)
		if err != nil {
			cancel()
			if errors.Is(err, context.Canceled) {
				return context.Canceled
			}
			lastErr = fmt.Errorf("error de red al consultar CurseForge: %w", err)
			if attempt == maxAttempts-1 {
				break
			}
			t := time.NewTimer(exponentialRetryBackoff(attempt))
			select {
			case <-ctx.Done():
				t.Stop()
				return ctx.Err()
			case <-t.C:
			}
			continue
		}

		body, readErr := io.ReadAll(io.LimitReader(resp.Body, maxCurseJSONBytes+1))
		_ = resp.Body.Close()
		cancel()
		if len(body) > maxCurseJSONBytes {
			return errors.New("la respuesta JSON de CurseForge supera el tamaño máximo permitido (10 MB)")
		}

		if resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusUnauthorized {
			if apiKey != "" {
				return errors.New("la API key de CurseForge fue rechazada (HTTP 401/403). Revisa tu clave en Ajustes globales")
			}
			return fmt.Errorf("el servidor de CurseForge respondió HTTP %d", resp.StatusCode)
		}
		if resp.StatusCode == http.StatusServiceUnavailable && apiKey == "" {
			return errors.New("el proxy de CurseForge en CraftDeck aún no está configurado en el servidor; puedes agregar tu API key en Ajustes globales mientras tanto")
		}
		if method == http.MethodPost && apiKey == "" &&
			(resp.StatusCode == http.StatusBadRequest || resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusMethodNotAllowed) {
			return ErrBatchUnsupported
		}

		if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500 {
			lastErr = fmt.Errorf("CurseForge respondió HTTP %d", resp.StatusCode)
			wait := exponentialRetryBackoff(attempt)
			if d, ok := parseRetryAfter(resp.Header.Get("Retry-After"), 65); ok {
				wait = d
			}
			if resp.StatusCode == http.StatusTooManyRequests {
				s.noteRateLimit(wait)
			}
			if attempt == maxAttempts-1 {
				break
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
			return fmt.Errorf("CurseForge respondió HTTP %d", resp.StatusCode)
		}
		if readErr != nil {
			lastErr = readErr
			continue
		}

		if err := json.Unmarshal(body, out); err != nil {
			return err
		}

		if isGET {
			s.mu.Lock()
			now := time.Now()
			for k, v := range s.cache {
				if now.After(v.expiresAt) {
					delete(s.cache, k)
				}
			}
			for len(s.cache) >= maxCacheEntries {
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
			s.cache[cacheKey] = jsonCacheEntry{data: body, expiresAt: now.Add(apiCacheTTL)}
			s.mu.Unlock()
		}
		return nil
	}

	return lastErr
}

type progressTrackingWriter struct {
	w          io.Writer
	total      int64
	written    int64
	lastReport time.Time
	onProgress func(downloaded, total int64)
}

func (pw *progressTrackingWriter) Write(p []byte) (int, error) {
	n, err := pw.w.Write(p)
	if n > 0 {
		pw.written += int64(n)
		if pw.onProgress != nil && time.Since(pw.lastReport) >= 150*time.Millisecond {
			pw.lastReport = time.Now()
			pw.onProgress(pw.written, pw.total)
		}
	}
	return n, err
}

func (s *Service) downloadVerified(ctx context.Context, targetURL, destPath, expectedSHA1 string) error {
	return s.downloadVerifiedWithOptions(ctx, targetURL, destPath, expectedSHA1, maxAddonDownloadBytes, addonDownloadTimeout, 4, nil)
}

func (s *Service) downloadVerifiedWithOptions(
	ctx context.Context,
	targetURL, destPath, expectedSHA1 string,
	maxBytes int64,
	timeout time.Duration,
	maxAttempts int,
	onProgress func(downloaded, total int64),
) error {
	if !sha1HexRe.MatchString(expectedSHA1) {
		return errors.New("hash SHA-1 inválido")
	}
	if !s.testSkipHosts {
		if _, err := safenet.ValidateHTTPSURL(targetURL, cfDownloadAllowedHosts); err != nil {
			return err
		}
	}
	if maxAttempts <= 0 {
		maxAttempts = 3
	}

	var lastErr error
	for attempt := 0; attempt < maxAttempts; attempt++ {
		retryable, retryWait, err := s.downloadVerifiedOnce(ctx, targetURL, destPath, expectedSHA1, maxBytes, timeout, onProgress)
		if err == nil {
			return nil
		}
		lastErr = err
		if !retryable || ctx.Err() != nil || attempt == maxAttempts-1 {
			break
		}
		if retryWait <= 0 {
			retryWait = exponentialRetryBackoff(attempt)
		}
		t := time.NewTimer(retryWait)
		select {
		case <-ctx.Done():
			t.Stop()
			return ctx.Err()
		case <-t.C:
		}
	}
	return lastErr
}

func (s *Service) downloadVerifiedOnce(
	ctx context.Context,
	targetURL, destPath, expectedSHA1 string,
	maxBytes int64,
	timeout time.Duration,
	onProgress func(downloaded, total int64),
) (bool, time.Duration, error) {
	if !s.testSkipHosts {
		if _, err := safenet.ValidateHTTPSURL(targetURL, cfDownloadAllowedHosts); err != nil {
			return false, 0, err
		}
	}

	dlCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	req, err := http.NewRequestWithContext(dlCtx, http.MethodGet, targetURL, nil)
	if err != nil {
		return false, 0, err
	}
	req.Header.Set("User-Agent", userAgent)

	resp, err := s.client.Do(req)
	if err != nil {
		if errors.Is(err, context.Canceled) {
			return false, 0, context.Canceled
		}
		return true, 0, fmt.Errorf("error descargando archivo de CurseForge: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		retryable := resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500
		var wait time.Duration
		if retryable {
			if d, ok := parseRetryAfter(resp.Header.Get("Retry-After"), 30); ok {
				wait = d
			}
		}
		return retryable, wait, fmt.Errorf("error HTTP %d descargando archivo de CurseForge", resp.StatusCode)
	}

	out, err := os.CreateTemp(filepath.Dir(destPath), ".cd-cf-*.part")
	if err != nil {
		return false, 0, err
	}
	tmpPath := out.Name()

	hasher := sha1.New()
	var writer io.Writer = io.MultiWriter(out, hasher)
	var pw *progressTrackingWriter
	if onProgress != nil {
		pw = &progressTrackingWriter{
			w:          writer,
			total:      resp.ContentLength,
			onProgress: onProgress,
		}
		writer = pw
	}
	n, copyErr := io.Copy(writer, io.LimitReader(resp.Body, maxBytes+1))
	closeErr := out.Close()
	if copyErr != nil || closeErr != nil {
		_ = os.Remove(tmpPath)
		if copyErr != nil {
			if errors.Is(ctx.Err(), context.Canceled) {
				return false, 0, context.Canceled
			}
			return true, 0, copyErr
		}
		return false, 0, closeErr
	}
	if n > maxBytes {
		_ = os.Remove(tmpPath)
		limitMB := maxBytes / (1024 * 1024)
		return false, 0, fmt.Errorf("el archivo descargado excede el límite máximo permitido (%d MB)", limitMB)
	}
	if pw != nil && onProgress != nil {
		onProgress(pw.written, pw.total)
	}

	got := hex.EncodeToString(hasher.Sum(nil))
	if !strings.EqualFold(got, expectedSHA1) {
		_ = os.Remove(tmpPath)
		return true, 0, errors.New("falló la verificación de integridad SHA-1 del archivo descargado de CurseForge")
	}

	_ = os.Remove(destPath)
	if err := os.Rename(tmpPath, destPath); err != nil {
		_ = os.Remove(tmpPath)
		return false, 0, err
	}
	return false, 0, nil
}
