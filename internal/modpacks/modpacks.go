package modpacks

import (
	"archive/zip"
	"context"
	"crypto/sha1"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/backup"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/curseforge"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/downloader"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/model"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/modrinth"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/safefs"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/safenet"
)

const (
	userAgent             = "CraftDeck/4.0 (https://github.com/Th3Monarch/CraftDeck-V4)"
	maxArchiveBytes       = 4 * 1024 * 1024 * 1024  // 4 GB archive cap (supports large Server Packs)
	maxExtractedBytes     = 12 * 1024 * 1024 * 1024 // 12 GB zip-bomb cap
	maxSingleExtractBytes = 512 * 1024 * 1024       // 512 MB single file cap
	maxArchiveEntries     = 100000
	downloadWorkers       = 6
	downloadTimeout       = 5 * time.Minute
	emitThrottleInterval  = 120 * time.Millisecond
)

var (
	modpackDownloadHosts = []string{
		"cdn.modrinth.com",
		"edge.forgecdn.net",
		"mediafilez.forgecdn.net",
		".forgecdn.net",
		"github.com",
		"objects.githubusercontent.com",
		"release-assets.githubusercontent.com",
	}
	hexRe            = regexp.MustCompile(`^[0-9a-fA-F]+$`)
	camelCaseSplitRe = regexp.MustCompile(`([a-z0-9])([A-Z])`)
	blockedExts      = map[string]bool{".exe": true, ".dll": true, ".bat": true, ".cmd": true, ".ps1": true, ".sh": true, ".vbs": true, ".msi": true, ".scr": true, ".com": true}
	protectedRootCfg = map[string]bool{"server.properties": true, "eula.txt": true}
)

type mrpackIndex struct {
	FormatVersion int               `json:"formatVersion"`
	Game          string            `json:"game"`
	VersionID     string            `json:"versionId"`
	Name          string            `json:"name"`
	Summary       string            `json:"summary"`
	Dependencies  map[string]string `json:"dependencies"`
	Files         []mrpackFile      `json:"files"`
}

type mrpackFile struct {
	Path      string            `json:"path"`
	Hashes    map[string]string `json:"hashes"`
	Env       map[string]string `json:"env"`
	Downloads []string          `json:"downloads"`
	FileSize  int64             `json:"fileSize"`
}

type cfManifest struct {
	Minecraft struct {
		Version    string `json:"version"`
		ModLoaders []struct {
			ID      string `json:"id"`
			Primary bool   `json:"primary"`
		} `json:"modLoaders"`
	} `json:"minecraft"`
	Name      string `json:"name"`
	Version   string `json:"version"`
	Author    string `json:"author"`
	Overrides string `json:"overrides"`
	Files     []struct {
		ProjectID int  `json:"projectId"`
		FileID    int  `json:"fileId"`
		Required  bool `json:"required"`
	} `json:"files"`
}

// Service inspects, searches, creates servers from, and applies Modrinth (.mrpack) and CurseForge Modpacks.
type Service struct {
	modrinth      *modrinth.Service
	curseforge    *curseforge.Service
	downloader    *downloader.Service
	client        *http.Client
	testSkipHosts bool
}

// NewService creates a Modpack orchestrator with HTTPS/SSRF redirect protection.
func NewService(mr *modrinth.Service, cf *curseforge.Service, dl *downloader.Service) *Service {
	return &Service{
		modrinth:   mr,
		curseforge: cf,
		downloader: dl,
		client: &http.Client{
			Transport:     safenet.NewSafeTransport(30 * time.Second),
			CheckRedirect: safenet.CheckRedirect(modpackDownloadHosts),
		},
	}
}

func splitCamelCaseQuery(q string) string {
	trimmed := strings.TrimSpace(q)
	if trimmed == "" {
		return ""
	}
	return strings.TrimSpace(camelCaseSplitRe.ReplaceAllString(trimmed, "$1 $2"))
}

// SearchModpacks queries Modrinth or CurseForge for server-compatible modpacks, expanding camelCase terms like "BetterMC" -> "Better MC".
func (s *Service) SearchModpacks(ctx context.Context, source, query, loader, mcVersion string, limit int) ([]model.AddonProject, error) {
	page, err := s.SearchModpacksPage(ctx, source, query, loader, mcVersion, limit, 0)
	if err != nil {
		return nil, err
	}
	return page.Items, nil
}

// SearchModpacksPage queries a paginated slice of Modpacks, merging camelCase-expanded matches on the initial page.
func (s *Service) SearchModpacksPage(ctx context.Context, source, query, loader, mcVersion string, limit, offset int) (model.ModpackSearchPage, error) {
	if limit <= 0 || limit > 40 {
		limit = 24
	}
	if offset < 0 {
		offset = 0
	}
	trimmed := strings.TrimSpace(query)
	searchPage := func(q string, off int) (model.ModpackSearchPage, error) {
		if strings.EqualFold(strings.TrimSpace(source), "curseforge") {
			return s.curseforge.SearchModpacksPage(ctx, mcVersion, loader, q, limit, off)
		}
		return s.modrinth.SearchModpacksPage(ctx, mcVersion, loader, q, limit, off)
	}

	primary, primaryErr := searchPage(trimmed, offset)
	if offset > 0 {
		return primary, primaryErr
	}
	spaced := splitCamelCaseQuery(trimmed)
	if spaced == "" || spaced == trimmed {
		if primaryErr != nil {
			return model.ModpackSearchPage{}, primaryErr
		}
		return primary, nil
	}

	secondary, secondaryErr := searchPage(spaced, 0)
	if primaryErr != nil && secondaryErr != nil {
		return model.ModpackSearchPage{}, primaryErr
	}
	if len(secondary.Items) == 0 {
		return primary, nil
	}

	seen := make(map[string]struct{}, len(primary.Items)+len(secondary.Items))
	merged := make([]model.AddonProject, 0, len(primary.Items)+len(secondary.Items))
	for _, list := range [][]model.AddonProject{primary.Items, secondary.Items} {
		for _, item := range list {
			if _, ok := seen[item.ID]; ok {
				continue
			}
			seen[item.ID] = struct{}{}
			merged = append(merged, item)
		}
	}
	sort.SliceStable(merged, func(i, j int) bool {
		return merged[i].Downloads > merged[j].Downloads
	})
	if len(merged) > limit {
		merged = merged[:limit]
	}
	total := primary.Total
	if secondary.Total > total {
		total = secondary.Total
	}
	if len(merged) > total {
		total = len(merged)
	}
	return model.ModpackSearchPage{
		Items:   merged,
		Total:   total,
		Offset:  0,
		HasMore: primary.HasMore || secondary.HasMore,
	}, nil
}

// InspectLocal reads metadata from a local .mrpack or CurseForge modpack / server-pack .zip without mutating disk.
func (s *Service) InspectLocal(filePath string) (model.ModpackMeta, error) {
	clean := strings.TrimSpace(filePath)
	if clean == "" {
		return model.ModpackMeta{}, errors.New("selecciona un archivo .mrpack o .zip")
	}
	info, err := os.Stat(clean)
	if err != nil {
		return model.ModpackMeta{}, fmt.Errorf("no se pudo abrir el archivo: %w", err)
	}
	if info.IsDir() || info.Size() <= 0 || info.Size() > maxArchiveBytes {
		return model.ModpackMeta{}, errors.New("archivo de Modpack inválido o demasiado grande (máx 4 GB)")
	}

	zr, err := zip.OpenReader(clean)
	if err != nil {
		return model.ModpackMeta{}, fmt.Errorf("archivo comprimido inválido: %w", err)
	}
	defer zr.Close()

	if idx, ok, err := readMRPackIndex(&zr.Reader); err != nil {
		return model.ModpackMeta{}, err
	} else if ok {
		return metaFromMRPack(idx, "local"), nil
	}

	if mf, ok, err := readCFManifest(&zr.Reader); err != nil {
		return model.ModpackMeta{}, err
	} else if ok {
		return metaFromCFManifest(mf, "local"), nil
	}

	if looksLikeServerPack(&zr.Reader) {
		base := strings.TrimSuffix(filepath.Base(clean), filepath.Ext(clean))
		return model.ModpackMeta{
			Name:          base,
			Source:        "local",
			Format:        "cf-serverpack",
			HasServerPack: true,
			Summary:       "Server Pack local (.zip con carpeta mods/).",
			ManualWarning: "Este .zip es un Server Pack sin manifest.json. Puedes aplicarlo a un servidor existente de la misma versión/loader.",
		}, nil
	}

	return model.ModpackMeta{}, errors.New("el archivo no contiene modrinth.index.json, manifest.json ni una carpeta mods/ válida")
}

func cfLoaderIDFor(loader string) int {
	switch strings.ToLower(strings.TrimSpace(loader)) {
	case "forge":
		return 1
	case "fabric":
		return 4
	case "quilt":
		return 5
	case "neoforge":
		return 6
	default:
		return 0
	}
}

func (s *Service) fetchModrinthVersionsFor(ctx context.Context, projectID, targetLoader, targetMCVersion string) ([]modrinth.ProjectVersion, error) {
	var loaders []string
	if parsed := parseLoaderToken(targetLoader); parsed != "" {
		loaders = []string{string(parsed)}
	}
	var gameVersions []string
	if mv := strings.TrimSpace(targetMCVersion); mv != "" {
		gameVersions = []string{mv}
	}
	// 1. Exact match: loader + MC version
	if len(loaders) > 0 && len(gameVersions) > 0 {
		vers, err := s.modrinth.FetchProjectVersions(ctx, projectID, loaders, gameVersions)
		if err == nil && len(vers) > 0 {
			return vers, nil
		}
	}
	// 2. Preserve requested MC version before falling back to newer versions (e.g. never jump 1.20.1 -> 26.4)
	if len(gameVersions) > 0 {
		vers, err := s.modrinth.FetchProjectVersions(ctx, projectID, nil, gameVersions)
		if err == nil && len(vers) > 0 {
			return vers, nil
		}
	}
	// 3. Loader-only fallback
	if len(loaders) > 0 {
		vers, err := s.modrinth.FetchProjectVersions(ctx, projectID, loaders, nil)
		if err == nil && len(vers) > 0 {
			return vers, nil
		}
	}
	return s.modrinth.FetchProjectVersions(ctx, projectID, nil, nil)
}

func (s *Service) fetchCurseForgeFilesFor(ctx context.Context, projectID, targetLoader, targetMCVersion string, latestFallback []curseforge.RemoteFile) ([]curseforge.RemoteFile, error) {
	lid := cfLoaderIDFor(targetLoader)
	mv := strings.TrimSpace(targetMCVersion)
	// 1. Exact match: MC version + loader
	if mv != "" && lid > 0 {
		files, err := s.curseforge.FetchRemoteModFiles(ctx, projectID, mv, lid)
		if err == nil && len(files) > 0 {
			return files, nil
		}
	}
	// 2. Preserve requested MC version (many CurseForge modpacks omit modLoaderType tags on .zip files)
	if mv != "" {
		files, err := s.curseforge.FetchRemoteModFiles(ctx, projectID, mv, 0)
		if err == nil && len(files) > 0 {
			return files, nil
		}
	}
	// 3. Loader-only fallback
	if lid > 0 {
		files, err := s.curseforge.FetchRemoteModFiles(ctx, projectID, "", lid)
		if err == nil && len(files) > 0 {
			return files, nil
		}
	}
	files, err := s.curseforge.FetchRemoteModFiles(ctx, projectID, "", 0)
	if err == nil && len(files) > 0 {
		return files, nil
	}
	if len(latestFallback) > 0 {
		return latestFallback, nil
	}
	return files, err
}

func mrVersionHasMRPack(v modrinth.ProjectVersion) bool {
	for _, f := range v.Files {
		if strings.HasSuffix(strings.ToLower(strings.TrimSpace(f.Filename)), ".mrpack") {
			return true
		}
	}
	return false
}

func pickMRVersionMCAndLoader(v modrinth.ProjectVersion, targetMCVersion, targetLoader string) (string, model.ServerType) {
	mcVer := ""
	targetMVTrim := strings.TrimSpace(targetMCVersion)
	for _, gv := range v.GameVersions {
		if targetMVTrim != "" && strings.EqualFold(gv, targetMVTrim) {
			mcVer = gv
			break
		}
	}
	if mcVer == "" && len(v.GameVersions) > 0 {
		mcVer = v.GameVersions[0]
	}
	var st model.ServerType
	targetSt := parseLoaderToken(targetLoader)
	for _, l := range v.Loaders {
		if parsed := parseLoaderToken(l); parsed != "" {
			if targetSt != "" && parsed == targetSt {
				st = parsed
				break
			}
			if st == "" {
				st = parsed
			}
		}
	}
	return mcVer, st
}

// buildModrinthVersionOptions deduplicates intelligently (max 3 builds per MC+loader pair, cap 60)
// so older MC versions like 1.20.1 are never pushed out by dozens of newer 26.4 builds.
func buildModrinthVersionOptions(allVers []modrinth.ProjectVersion, chosen modrinth.ProjectVersion, targetMCVersion, targetLoader string) []model.ModpackVersionOption {
	const (
		maxPerBucket = 3
		maxTotal     = 60
	)
	seenID := make(map[string]bool)
	bucketCount := make(map[string]int)
	out := make([]model.ModpackVersionOption, 0, 16)

	appendOpt := func(v modrinth.ProjectVersion, force bool) {
		if v.ID == "" || seenID[v.ID] {
			return
		}
		mcVer, st := pickMRVersionMCAndLoader(v, targetMCVersion, targetLoader)
		key := strings.ToLower(mcVer) + "|" + strings.ToLower(string(st))
		if !force {
			if bucketCount[key] >= maxPerBucket || len(out) >= maxTotal {
				return
			}
		}
		seenID[v.ID] = true
		bucketCount[key]++
		out = append(out, model.ModpackVersionOption{
			ID:            v.ID,
			VersionNumber: v.VersionNumber,
			MCVersion:     mcVer,
			ServerType:    st,
		})
	}

	// Ensure the currently chosen version is always included.
	if chosen.ID != "" {
		appendOpt(chosen, true)
	}
	// Prefer versions that actually ship a .mrpack archive.
	for _, v := range allVers {
		if len(v.Files) > 0 && !mrVersionHasMRPack(v) {
			continue
		}
		appendOpt(v, false)
	}
	// Fallback if mock/partial metadata omitted file arrays.
	if len(out) == 0 {
		for _, v := range allVers {
			appendOpt(v, false)
		}
	}
	return out
}

func mergeCFFiles(lists ...[]curseforge.RemoteFile) []curseforge.RemoteFile {
	seen := make(map[int]bool)
	out := make([]curseforge.RemoteFile, 0, 32)
	for _, list := range lists {
		for _, f := range list {
			if f.ID > 0 && seen[f.ID] {
				continue
			}
			if !strings.HasSuffix(strings.ToLower(strings.TrimSpace(f.FileName)), ".zip") {
				continue
			}
			if f.ID > 0 {
				seen[f.ID] = true
			}
			out = append(out, f)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.FileDate != b.FileDate {
			return a.FileDate > b.FileDate
		}
		return a.ID > b.ID
	})
	return out
}

func buildCFVersionOptions(allFiles []curseforge.RemoteFile, chosen curseforge.RemoteFile, hasChosen bool, targetMCVersion, targetLoader string) []model.ModpackVersionOption {
	const (
		maxPerBucket = 8
		maxTotal     = 80
	)
	seenID := make(map[string]bool)
	bucketCount := make(map[string]int)
	out := make([]model.ModpackVersionOption, 0, 16)

	appendOpt := func(f curseforge.RemoteFile, force bool) {
		idStr := strconv.Itoa(f.ID)
		if f.ID <= 0 || seenID[idStr] {
			return
		}
		mcVer, st := inferMCAndLoaderFromTagsFor(f.GameVersions, targetMCVersion, targetLoader)
		key := strings.ToLower(mcVer) + "|" + strings.ToLower(string(st))
		if !force {
			if bucketCount[key] >= maxPerBucket || len(out) >= maxTotal {
				return
			}
		}
		seenID[idStr] = true
		bucketCount[key]++
		out = append(out, model.ModpackVersionOption{
			ID:            idStr,
			VersionNumber: strings.TrimSuffix(f.FileName, filepath.Ext(f.FileName)),
			MCVersion:     mcVer,
			ServerType:    st,
			DatePublished: f.FileDate,
			HasServerPack: f.ServerPackFileID > 0 || f.IsServerPack,
			FileName:      f.FileName,
		})
	}

	if hasChosen {
		appendOpt(chosen, true)
	}
	for _, f := range allFiles {
		appendOpt(f, false)
	}
	return out
}

// InspectRemote inspects the latest compatible version metadata for a Modrinth or CurseForge modpack.
func (s *Service) InspectRemote(ctx context.Context, source, projectID string) (model.ModpackMeta, error) {
	return s.InspectRemoteFor(ctx, source, projectID, "", "")
}

// InspectRemoteFor inspects metadata for a Modrinth or CurseForge modpack, preferring versions matching targetLoader and targetMCVersion when provided.
func (s *Service) InspectRemoteFor(ctx context.Context, source, projectID, targetLoader, targetMCVersion string) (model.ModpackMeta, error) {
	id := strings.TrimSpace(projectID)
	if id == "" {
		return model.ModpackMeta{}, errors.New("ID de Modpack vacío")
	}

	if strings.EqualFold(strings.TrimSpace(source), "curseforge") {
		rm, err := s.curseforge.FetchRemoteMod(ctx, id)
		if err != nil {
			return model.ModpackMeta{}, err
		}
		if rm.ClassID != 0 && rm.ClassID != 4471 {
			return model.ModpackMeta{}, errors.New("este proyecto de CurseForge no es un Modpack")
		}
		files, err := s.fetchCurseForgeFilesFor(ctx, id, targetLoader, targetMCVersion, rm.LatestFiles)
		if err != nil {
			return model.ModpackMeta{}, err
		}
		chosen, hasBest := pickBestCFModpackFile(files)
		allFiles := files
		if strings.TrimSpace(targetMCVersion) != "" || cfLoaderIDFor(targetLoader) > 0 {
			if unfiltered, uerr := s.curseforge.FetchRemoteModFiles(ctx, id, "", 0); uerr == nil && len(unfiltered) > 0 {
				allFiles = mergeCFFiles(files, unfiltered, rm.LatestFiles)
			} else {
				allFiles = mergeCFFiles(files, rm.LatestFiles)
			}
		} else {
			allFiles = mergeCFFiles(files, rm.LatestFiles)
		}
		availOpts := buildCFVersionOptions(allFiles, chosen, hasBest, targetMCVersion, targetLoader)

		mcVer, st, lVer := "", model.ServerType(""), ""
		hasSP := false
		format := "cf-manifest"
		manualWarn := ""
		versionID := ""
		if hasBest {
			versionID = strconv.Itoa(chosen.ID)
			hasSP = chosen.ServerPackFileID > 0 || chosen.IsServerPack
			if hasSP {
				format = "cf-serverpack"
			}
			mcVer, st = inferMCAndLoaderFromTagsFor(chosen.GameVersions, targetMCVersion, targetLoader)
			if chosen.DownloadURL == "" && chosen.ServerPackFileID == 0 {
				manualWarn = "Este Modpack tiene descarga automática bloqueada por su autor; ábrelo en CurseForge y descarga el .zip manualmente."
			}
		}
		versionLabel := ""
		if hasBest {
			versionLabel = strings.TrimSuffix(chosen.FileName, filepath.Ext(chosen.FileName))
		}
		return model.ModpackMeta{
			Name:              rm.Name,
			Version:           versionLabel,
			VersionID:         versionID,
			MCVersion:         mcVer,
			ServerType:        st,
			LoaderVersion:     lVer,
			Source:            "curseforge",
			Format:            format,
			HasServerPack:     hasSP,
			Summary:           rm.Summary,
			IconURL:           rm.IconURL,
			WebsiteURL:        rm.WebsiteURL,
			ManualWarning:     manualWarn,
			AvailableVersions: availOpts,
		}, nil
	}

	pm, err := s.modrinth.FetchProjectMeta(ctx, id)
	if err != nil {
		return model.ModpackMeta{}, err
	}
	vers, err := s.fetchModrinthVersionsFor(ctx, id, targetLoader, targetMCVersion)
	if err != nil {
		return model.ModpackMeta{}, err
	}
	if len(vers) == 0 {
		return model.ModpackMeta{}, errors.New("este Modpack de Modrinth no tiene versiones publicadas")
	}
	latest := vers[0]
	for _, v := range vers {
		if mrVersionHasMRPack(v) {
			latest = v
			break
		}
	}
	allVers := vers
	if strings.TrimSpace(targetLoader) != "" || strings.TrimSpace(targetMCVersion) != "" {
		if unfiltered, uerr := s.modrinth.FetchProjectVersions(ctx, id, nil, nil); uerr == nil && len(unfiltered) > 0 {
			allVers = unfiltered
		}
	}
	availOpts := buildModrinthVersionOptions(allVers, latest, targetMCVersion, targetLoader)
	mcVer, st := pickMRVersionMCAndLoader(latest, targetMCVersion, targetLoader)
	webURL := "https://modrinth.com/modpack/" + id
	if pm.Slug != "" {
		webURL = "https://modrinth.com/modpack/" + pm.Slug
	}
	title := pm.Title
	if title == "" {
		title = pm.Slug
	}
	return model.ModpackMeta{
		Name:              title,
		Version:           latest.VersionNumber,
		VersionID:         latest.ID,
		MCVersion:         mcVer,
		ServerType:        st,
		Source:            "modrinth",
		Format:            "mrpack",
		Summary:           pm.Description,
		IconURL:           pm.IconURL,
		WebsiteURL:        webURL,
		AvailableVersions: availOpts,
	}, nil
}

// CreateServerFromModpack provisions a new loader server matching the modpack and installs all mods + overrides.
func (s *Service) CreateServerFromModpack(ctx context.Context, req model.CreateFromModpackRequest, emit downloader.ProgressFn) (model.ModpackInstallResult, error) {
	if strings.TrimSpace(req.Name) == "" {
		return model.ModpackInstallResult{}, errors.New("el nombre del servidor es obligatorio")
	}
	if strings.TrimSpace(req.Dir) == "" {
		return model.ModpackInstallResult{}, errors.New("la carpeta destino es obligatoria")
	}
	if !req.AcceptEULA {
		return model.ModpackInstallResult{}, errors.New("debe aceptar el EULA de Minecraft para crear el servidor")
	}

	tmpDir, err := os.MkdirTemp("", "cd-modpack-*")
	if err != nil {
		return model.ModpackInstallResult{}, err
	}
	defer os.RemoveAll(tmpDir)

	if emit != nil {
		emit(model.DownloadProgress{Phase: "downloading", Message: "Preparando Modpack...", Progress: 0.02})
	}

	pkg, err := s.resolvePackage(ctx, req.Source, req.ProjectID, req.VersionID, req.LocalFilePath, req.TargetLoader, req.TargetMCVersion, tmpDir, emit)
	if err != nil {
		return model.ModpackInstallResult{}, err
	}
	if pkg.meta.ServerType == "" || pkg.meta.MCVersion == "" {
		return model.ModpackInstallResult{}, errors.New("no se pudo detectar automáticamente la versión de Minecraft o el loader (Forge/Fabric/NeoForge/Quilt) del Modpack. Crea el servidor manualmente e instala el paquete dentro de la instancia")
	}

	buildID := s.pickCompatibleBuild(ctx, pkg.meta.ServerType, pkg.meta.MCVersion, pkg.meta.LoaderVersion)

	mem := req.MemoryMB
	if mem < 512 {
		mem = 4096
	}
	iconKey := strings.TrimSpace(req.Icon)
	if iconKey == "" {
		iconKey = string(pkg.meta.ServerType)
	}

	scaledEmit := func(p model.DownloadProgress) {
		if emit == nil {
			return
		}
		sp := p
		if p.Progress >= 0 {
			sp.Progress = 0.08 + p.Progress*0.32
		}
		emit(sp)
	}

	instReq := model.CreateServerRequest{
		Name:       strings.TrimSpace(req.Name),
		Icon:       iconKey,
		Dir:        filepath.Clean(req.Dir),
		Type:       pkg.meta.ServerType,
		MCVersion:  pkg.meta.MCVersion,
		Build:      buildID,
		MemoryMB:   mem,
		Port:       req.Port,
		OnlineMode: req.OnlineMode,
		AcceptEULA: req.AcceptEULA,
		JavaPath:   req.JavaPath,
	}

	inst, err := s.downloader.InstallServer(ctx, instReq, scaledEmit)
	if err != nil {
		return model.ModpackInstallResult{}, err
	}

	res, err := s.applyResolvedPackage(ctx, pkg, inst.Dir, emit, 0.42, 0.99)
	if err != nil {
		return model.ModpackInstallResult{}, err
	}
	res.Instance = &inst
	if emit != nil {
		emit(model.DownloadProgress{
			Phase:    "done",
			Message:  fmt.Sprintf("Modpack instalado en %q (%d archivos).", inst.Name, res.InstalledFiles),
			Progress: 1.0,
		})
	}
	return res, nil
}

// ApplyToExistingServer validates loader+MC match, takes a preventive world backup, replaces mods/, and applies the modpack.
func (s *Service) ApplyToExistingServer(
	ctx context.Context,
	inst model.ServerInstance,
	source, projectID, localPath string,
	isRunning bool,
	emit downloader.ProgressFn,
) (model.ModpackInstallResult, error) {
	return s.ApplyVersionToExistingServer(ctx, inst, source, projectID, "", localPath, isRunning, emit)
}

// ApplyVersionToExistingServer applies a specific remote versionID (when provided) or the best matching version to inst.
func (s *Service) ApplyVersionToExistingServer(
	ctx context.Context,
	inst model.ServerInstance,
	source, projectID, versionID, localPath string,
	isRunning bool,
	emit downloader.ProgressFn,
) (model.ModpackInstallResult, error) {
	if isRunning {
		return model.ModpackInstallResult{}, errors.New("detén el servidor antes de aplicar un Modpack")
	}
	caps := modrinth.CapabilitiesFor(inst)
	if !caps.SupportsMods || caps.ModLoader == "" {
		return model.ModpackInstallResult{}, errors.New("este servidor no soporta mods/modpacks; usa un servidor Fabric, NeoForge, Forge, Quilt, Arclight o Mohist")
	}

	tmpDir, err := os.MkdirTemp("", "cd-modpack-apply-*")
	if err != nil {
		return model.ModpackInstallResult{}, err
	}
	defer os.RemoveAll(tmpDir)

	if emit != nil {
		emit(model.DownloadProgress{Phase: "downloading", Message: "Descargando e inspeccionando Modpack...", Progress: 0.05})
	}
	pkg, err := s.resolvePackage(ctx, source, projectID, versionID, localPath, caps.ModLoader, inst.MCVersion, tmpDir, emit)
	if err != nil {
		return model.ModpackInstallResult{}, err
	}

	if pkg.meta.ServerType != "" && !strings.EqualFold(string(pkg.meta.ServerType), caps.ModLoader) {
		return model.ModpackInstallResult{}, fmt.Errorf(
			"el Modpack requiere %s (%s), pero este servidor usa %s (%s). Crea un servidor nuevo desde Modpack en el Asistente",
			pkg.meta.ServerType, pkg.meta.MCVersion, caps.ModLoader, inst.MCVersion,
		)
	}
	if pkg.meta.MCVersion != "" && inst.MCVersion != "" && !strings.EqualFold(pkg.meta.MCVersion, inst.MCVersion) {
		return model.ModpackInstallResult{}, fmt.Errorf(
			"el Modpack es para Minecraft %s, pero este servidor usa %s. Crea un servidor nuevo desde Modpack en el Asistente",
			pkg.meta.MCVersion, inst.MCVersion,
		)
	}

	if emit != nil {
		emit(model.DownloadProgress{Phase: "configuring", Message: "Creando backup preventivo del mundo...", Progress: 0.25})
	}
	var backupFile string
	bakInfo, _, bakErr := backup.Create(inst.Dir, nil)
	if bakErr == nil {
		backupFile = bakInfo.Name
	} else if !strings.Contains(bakErr.Error(), "no se encontraron carpetas de mundo") {
		return model.ModpackInstallResult{}, fmt.Errorf("falló el backup preventivo: %w", bakErr)
	}

	// For Server Packs (already downloaded locally), clear mods/ up front before extracting.
	// For manifest-based packs (Modrinth/CurseForge), defer pruning until AFTER all downloads succeed
	// so retrying a 700+ modpack resumes cleanly without re-downloading verified JARs.
	if pkg.isServerZip {
		if err := clearServerModsDir(filepath.Join(inst.Dir, "mods")); err != nil {
			return model.ModpackInstallResult{}, fmt.Errorf("no se pudo limpiar la carpeta mods/: %w", err)
		}
	}

	res, err := s.applyResolvedPackage(ctx, pkg, inst.Dir, emit, 0.35, 0.99)
	if err != nil {
		return model.ModpackInstallResult{}, err
	}
	res.BackupFile = backupFile
	if emit != nil {
		emit(model.DownloadProgress{
			Phase:    "done",
			Message:  fmt.Sprintf("Modpack aplicado (%d archivos instalados).", res.InstalledFiles),
			Progress: 1.0,
		})
	}
	return res, nil
}

type resolvedPackage struct {
	meta        model.ModpackMeta
	archivePath string
	isServerZip bool
	cfMetaFile  *curseforge.RemoteFile
	mrIndex     *mrpackIndex
	cfManifest  *cfManifest
}

func (s *Service) resolvePackage(ctx context.Context, source, projectID, versionID, localPath, targetLoader, targetMCVersion, tmpDir string, emit downloader.ProgressFn) (*resolvedPackage, error) {
	src := strings.ToLower(strings.TrimSpace(source))
	if src == "local" || (src == "" && strings.TrimSpace(localPath) != "") {
		meta, err := s.InspectLocal(localPath)
		if err != nil {
			return nil, err
		}
		zr, err := zip.OpenReader(localPath)
		if err != nil {
			return nil, err
		}
		defer zr.Close()
		pkg := &resolvedPackage{meta: meta, archivePath: localPath, isServerZip: meta.Format == "cf-serverpack"}
		if idx, ok, _ := readMRPackIndex(&zr.Reader); ok {
			pkg.mrIndex = &idx
		} else if mf, ok, _ := readCFManifest(&zr.Reader); ok {
			pkg.cfManifest = &mf
		}
		return pkg, nil
	}

	if src == "curseforge" {
		return s.resolveCurseForgePackage(ctx, projectID, versionID, targetLoader, targetMCVersion, tmpDir, emit)
	}
	return s.resolveModrinthPackage(ctx, projectID, versionID, targetLoader, targetMCVersion, tmpDir, emit)
}

func (s *Service) resolveModrinthPackage(ctx context.Context, projectID, versionID, targetLoader, targetMCVersion, tmpDir string, emit downloader.ProgressFn) (*resolvedPackage, error) {
	pm, err := s.modrinth.FetchProjectMeta(ctx, projectID)
	if err != nil {
		return nil, err
	}

	var chosenFile *modrinth.VersionFile
	var chosenVer modrinth.ProjectVersion
	wantVerID := strings.TrimSpace(versionID)

	if wantVerID != "" {
		allVers, aerr := s.modrinth.FetchProjectVersions(ctx, projectID, nil, nil)
		if aerr != nil {
			return nil, aerr
		}
		for _, v := range allVers {
			if v.ID != wantVerID {
				continue
			}
			for i := range v.Files {
				f := &v.Files[i]
				if strings.HasSuffix(strings.ToLower(strings.TrimSpace(f.Filename)), ".mrpack") {
					chosenFile = f
					chosenVer = v
					break
				}
			}
			break
		}
		if chosenFile == nil {
			return nil, fmt.Errorf("no se encontró el paquete .mrpack para la versión seleccionada (%s)", wantVerID)
		}
	} else {
		vers, verr := s.fetchModrinthVersionsFor(ctx, projectID, targetLoader, targetMCVersion)
		if verr != nil {
			return nil, verr
		}
		if len(vers) == 0 {
			return nil, errors.New("este Modpack de Modrinth no tiene versiones publicadas")
		}
		for _, v := range vers {
			for i := range v.Files {
				f := &v.Files[i]
				if strings.HasSuffix(strings.ToLower(strings.TrimSpace(f.Filename)), ".mrpack") {
					chosenFile = f
					chosenVer = v
					break
				}
			}
			if chosenFile != nil {
				break
			}
		}
		if chosenFile == nil {
			return nil, errors.New("el Modpack de Modrinth no contiene un paquete .mrpack")
		}
	}

	if emit != nil {
		emit(model.DownloadProgress{Phase: "downloading", Message: fmt.Sprintf("Descargando %s...", chosenFile.Filename), Progress: 0.12})
	}
	archivePath := filepath.Join(tmpDir, "modpack.mrpack")
	alg, hashHex := "", ""
	if strings.TrimSpace(chosenFile.Hashes.SHA512) != "" {
		alg, hashHex = "sha512", strings.TrimSpace(chosenFile.Hashes.SHA512)
	} else if strings.TrimSpace(chosenFile.Hashes.SHA1) != "" {
		alg, hashHex = "sha1", strings.TrimSpace(chosenFile.Hashes.SHA1)
	}
	if err := s.modrinth.DownloadVerified(ctx, chosenFile.URL, archivePath, alg, hashHex); err != nil {
		return nil, err
	}

	zr, err := zip.OpenReader(archivePath)
	if err != nil {
		return nil, fmt.Errorf("el archivo .mrpack descargado es inválido: %w", err)
	}
	defer zr.Close()
	idx, ok, err := readMRPackIndex(&zr.Reader)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, errors.New("el .mrpack no contiene modrinth.index.json")
	}
	meta := metaFromMRPack(idx, "modrinth")
	if meta.Name == "" {
		meta.Name = pm.Title
	}
	if meta.Version == "" {
		meta.Version = chosenVer.VersionNumber
	}
	meta.IconURL = pm.IconURL
	return &resolvedPackage{meta: meta, archivePath: archivePath, mrIndex: &idx}, nil
}

func (s *Service) resolveCurseForgePackage(ctx context.Context, projectID, versionID, targetLoader, targetMCVersion, tmpDir string, emit downloader.ProgressFn) (*resolvedPackage, error) {
	rm, err := s.curseforge.FetchRemoteMod(ctx, projectID)
	if err != nil {
		return nil, err
	}
	if rm.ClassID != 0 && rm.ClassID != 4471 {
		return nil, errors.New("este proyecto de CurseForge no es un Modpack")
	}

	var chosen curseforge.RemoteFile
	var ok bool
	if wantFileID := strings.TrimSpace(versionID); wantFileID != "" {
		f, ferr := s.curseforge.FetchRemoteFile(ctx, projectID, wantFileID)
		if ferr != nil {
			return nil, fmt.Errorf("no se pudo obtener la versión seleccionada (%s) en CurseForge: %w", wantFileID, ferr)
		}
		chosen = f
		ok = true
	} else {
		files, ferr := s.fetchCurseForgeFilesFor(ctx, projectID, targetLoader, targetMCVersion, rm.LatestFiles)
		if ferr != nil {
			return nil, ferr
		}
		chosen, ok = pickBestCFModpackFile(files)
	}
	if !ok {
		return nil, errors.New("no se encontró ningún archivo .zip disponible para este Modpack en CurseForge")
	}

	// Prefer Server Pack if CurseForge exposes ServerPackFileID!
	if chosen.ServerPackFileID > 0 {
		spFile, spErr := s.curseforge.FetchRemoteFile(ctx, projectID, strconv.Itoa(chosen.ServerPackFileID))
		if spErr == nil && spFile.DownloadURL != "" && spFile.SHA1 != "" {
			if emit != nil {
				emit(model.DownloadProgress{
					Phase:    "downloading",
					Message:  fmt.Sprintf("Descargando Server Pack oficial (%s)...", spFile.FileName),
					Progress: 0.06,
					Total:    spFile.FileLength,
				})
			}
			spPath := filepath.Join(tmpDir, "serverpack.zip")
			dlStart := time.Now()
			progressCb := func(dl, tot int64) {
				if emit == nil {
					return
				}
				if tot <= 0 && spFile.FileLength > 0 {
					tot = spFile.FileLength
				}
				var spd float64
				if elapsed := time.Since(dlStart).Seconds(); elapsed > 0.2 {
					spd = float64(dl) / elapsed
				}
				prog := -1.0
				if tot > 0 {
					frac := float64(dl) / float64(tot)
					if frac > 1 {
						frac = 1
					}
					prog = 0.06 + frac*0.18
				}
				emit(model.DownloadProgress{
					Phase:      "downloading",
					Message:    fmt.Sprintf("Descargando Server Pack oficial (%s)...", spFile.FileName),
					Progress:   prog,
					Downloaded: dl,
					Total:      tot,
					SpeedBps:   spd,
				})
			}
			dlErr := s.curseforge.DownloadVerifiedArchive(ctx, spFile.DownloadURL, spPath, spFile.SHA1, maxArchiveBytes, progressCb)
			if dlErr == nil {
				mcVer, st := inferMCAndLoaderFromTags(chosen.GameVersions)
				lVer := ""
				// Best effort: if chosen client zip is also small & downloadable, read manifest for exact loaderVersion
				if chosen.DownloadURL != "" && chosen.SHA1 != "" {
					clPath := filepath.Join(tmpDir, "client-manifest.zip")
					if cErr := s.curseforge.DownloadVerifiedFile(ctx, chosen.DownloadURL, clPath, chosen.SHA1); cErr == nil {
						if zr, zerr := zip.OpenReader(clPath); zerr == nil {
							if mf, mok, _ := readCFManifest(&zr.Reader); mok {
								m2 := metaFromCFManifest(mf, "curseforge")
								if m2.MCVersion != "" {
									mcVer = m2.MCVersion
								}
								if m2.ServerType != "" {
									st = m2.ServerType
								}
								if m2.LoaderVersion != "" {
									lVer = m2.LoaderVersion
								}
							}
							_ = zr.Close()
						}
					}
				}
				return &resolvedPackage{
					meta: model.ModpackMeta{
						Name:          rm.Name,
						Version:       spFile.FileName,
						MCVersion:     mcVer,
						ServerType:    st,
						LoaderVersion: lVer,
						Source:        "curseforge",
						Format:        "cf-serverpack",
						HasServerPack: true,
						Summary:       rm.Summary,
						IconURL:       rm.IconURL,
						WebsiteURL:    rm.WebsiteURL,
					},
					archivePath: spPath,
					isServerZip: true,
					cfMetaFile:  &spFile,
				}, nil
			}
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			if chosen.DownloadURL == "" {
				return nil, fmt.Errorf("falló la descarga del Server Pack %s: %w", spFile.FileName, dlErr)
			}
			if emit != nil {
				emit(model.DownloadProgress{
					Phase:    "downloading",
					Message:  "Server Pack no disponible; usando manifiesto de mods...",
					Progress: 0.12,
				})
			}
		}
	}

	// Fallback to CurseForge client manifest.json zip
	if chosen.DownloadURL == "" {
		return nil, fmt.Errorf("el autor deshabilitó la descarga automática en CurseForge: descarga el Modpack desde %s e impórtalo manualmente", rm.WebsiteURL)
	}
	if chosen.SHA1 == "" {
		return nil, fmt.Errorf("el Modpack %s de CurseForge no incluye hash SHA-1 verificable", chosen.FileName)
	}
	if emit != nil {
		emit(model.DownloadProgress{Phase: "downloading", Message: fmt.Sprintf("Descargando manifest del Modpack (%s)...", chosen.FileName), Progress: 0.14})
	}
	mfZipPath := filepath.Join(tmpDir, "cf-modpack.zip")
	if err := s.curseforge.DownloadVerifiedFile(ctx, chosen.DownloadURL, mfZipPath, chosen.SHA1); err != nil {
		return nil, err
	}
	zr, err := zip.OpenReader(mfZipPath)
	if err != nil {
		return nil, fmt.Errorf("el archivo .zip de CurseForge es inválido: %w", err)
	}
	defer zr.Close()

	if mf, ok, err := readCFManifest(&zr.Reader); err != nil {
		return nil, err
	} else if ok {
		meta := metaFromCFManifest(mf, "curseforge")
		if meta.Name == "" {
			meta.Name = rm.Name
		}
		meta.IconURL = rm.IconURL
		meta.WebsiteURL = rm.WebsiteURL
		return &resolvedPackage{meta: meta, archivePath: mfZipPath, cfManifest: &mf}, nil
	}
	if looksLikeServerPack(&zr.Reader) {
		mcVer, st := inferMCAndLoaderFromTags(chosen.GameVersions)
		return &resolvedPackage{
			meta: model.ModpackMeta{
				Name:          rm.Name,
				Version:       chosen.FileName,
				MCVersion:     mcVer,
				ServerType:    st,
				Source:        "curseforge",
				Format:        "cf-serverpack",
				HasServerPack: true,
				Summary:       rm.Summary,
				IconURL:       rm.IconURL,
				WebsiteURL:    rm.WebsiteURL,
			},
			archivePath: mfZipPath,
			isServerZip: true,
		}, nil
	}
	return nil, errors.New("el archivo descargado de CurseForge no contiene manifest.json ni una estructura de Server Pack válida")
}

func (s *Service) applyResolvedPackage(
	ctx context.Context,
	pkg *resolvedPackage,
	serverDir string,
	emit downloader.ProgressFn,
	pStart, pEnd float64,
) (model.ModpackInstallResult, error) {
	zr, err := zip.OpenReader(pkg.archivePath)
	if err != nil {
		return model.ModpackInstallResult{}, err
	}
	defer zr.Close()

	if pkg.mrIndex != nil {
		overridesCount, err := extractArchiveEntries(&zr.Reader, serverDir, []string{"overrides/", "server-overrides/"}, false)
		if err != nil {
			return model.ModpackInstallResult{}, err
		}
		var targets []mrpackFile
		for _, f := range pkg.mrIndex.Files {
			if strings.EqualFold(strings.TrimSpace(f.Env["server"]), "unsupported") {
				continue
			}
			targets = append(targets, f)
		}
		installedCount, expectedMods, err := s.downloadMRPackFilesWithExpected(ctx, targets, serverDir, emit, pStart, pEnd)
		if err != nil {
			return model.ModpackInstallResult{}, err
		}
		if err := pruneStaleModsDir(filepath.Join(serverDir, "mods"), expectedMods); err != nil {
			return model.ModpackInstallResult{}, fmt.Errorf("no se pudo limpiar mods antiguos: %w", err)
		}
		return model.ModpackInstallResult{
			InstalledFiles:   installedCount,
			OverridesApplied: overridesCount,
		}, nil
	}

	if pkg.isServerZip {
		if emit != nil {
			emit(model.DownloadProgress{Phase: "installing", Message: "Extrayendo archivos del Server Pack...", Progress: pStart + (pEnd-pStart)*0.1})
		}
		count, err := extractArchiveEntriesWithProgress(&zr.Reader, serverDir, nil, true, func(done, total int) {
			if emit == nil || total <= 0 {
				return
			}
			frac := float64(done) / float64(total)
			emit(model.DownloadProgress{
				Phase:    "installing",
				Message:  fmt.Sprintf("Extrayendo archivos del Server Pack (%d)...", done),
				Progress: pStart + (pEnd-pStart)*(0.1+frac*0.88),
			})
		})
		if err != nil {
			return model.ModpackInstallResult{}, err
		}
		return model.ModpackInstallResult{
			InstalledFiles:   count,
			OverridesApplied: count,
		}, nil
	}

	if pkg.cfManifest != nil {
		prefix := strings.Trim(strings.ReplaceAll(strings.TrimSpace(pkg.cfManifest.Overrides), "\\", "/"), "/")
		if prefix == "" {
			prefix = "overrides"
		}
		overridesCount, err := extractArchiveEntries(&zr.Reader, serverDir, []string{prefix + "/", "server-overrides/"}, false)
		if err != nil {
			return model.ModpackInstallResult{}, err
		}

		modsDir := filepath.Join(serverDir, "mods")
		if err := os.MkdirAll(modsDir, 0o755); err != nil {
			return model.ModpackInstallResult{}, err
		}
		installed, expectedMods, manualMods, err := s.downloadCurseForgeManifestModsWithExpected(ctx, pkg.cfManifest, modsDir, emit, pStart, pEnd)
		if err != nil {
			return model.ModpackInstallResult{}, err
		}
		if err := pruneStaleModsDir(modsDir, expectedMods); err != nil {
			return model.ModpackInstallResult{}, fmt.Errorf("no se pudo limpiar mods antiguos: %w", err)
		}
		return model.ModpackInstallResult{
			InstalledFiles:   installed,
			OverridesApplied: overridesCount,
			ManualMods:       manualMods,
		}, nil
	}

	return model.ModpackInstallResult{}, errors.New("formato de Modpack no reconocido")
}

func verifyLocalFileHash(path, alg, expectedHex string) bool {
	if expectedHex == "" {
		return false
	}
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || info.IsDir() || info.Size() == 0 {
		return false
	}
	var h hash.Hash
	if alg == "sha512" {
		h = sha512.New()
	} else {
		h = sha1.New()
	}
	if _, err := io.Copy(h, f); err != nil {
		return false
	}
	return strings.EqualFold(hex.EncodeToString(h.Sum(nil)), expectedHex)
}

func parseModpackRetryAfter(raw string, maxSeconds int) (time.Duration, bool) {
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

func modpackRetryBackoff(attempt int) time.Duration {
	switch attempt {
	case 0:
		return 800 * time.Millisecond
	case 1:
		return 1600 * time.Millisecond
	case 2:
		return 3200 * time.Millisecond
	default:
		return 6 * time.Second
	}
}

func (s *Service) downloadMRPackFiles(ctx context.Context, files []mrpackFile, serverDir string, emit downloader.ProgressFn, pStart, pEnd float64) (int, error) {
	cnt, _, err := s.downloadMRPackFilesWithExpected(ctx, files, serverDir, emit, pStart, pEnd)
	return cnt, err
}

func (s *Service) downloadMRPackFilesWithExpected(ctx context.Context, files []mrpackFile, serverDir string, emit downloader.ProgressFn, pStart, pEnd float64) (int, map[string]bool, error) {
	expectedMods := make(map[string]bool)
	if len(files) == 0 {
		return 0, expectedMods, nil
	}

	workCtx, cancelWorkers := context.WithCancel(ctx)
	defer cancelWorkers()

	type task struct{ file mrpackFile }
	ch := make(chan task)
	var (
		wg       sync.WaitGroup
		mu       sync.Mutex
		emitMu   sync.Mutex
		lastEmit time.Time
		firstErr error
		doneCnt  int64
	)
	total := int64(len(files))

	recordErr := func(err error) {
		mu.Lock()
		if firstErr == nil {
			firstErr = err
			cancelWorkers()
		}
		mu.Unlock()
	}

	emitProgress := func(n int64) {
		if emit == nil {
			return
		}
		emitMu.Lock()
		defer emitMu.Unlock()
		if n < total && time.Since(lastEmit) < emitThrottleInterval {
			return
		}
		lastEmit = time.Now()
		frac := float64(n) / float64(total)
		emit(model.DownloadProgress{
			Phase:    "downloading",
			Message:  fmt.Sprintf("Descargando mods del Modpack (%d/%d)...", n, total),
			Progress: pStart + frac*(pEnd-pStart),
		})
	}

	workers := downloadWorkers
	if len(files) < workers {
		workers = len(files)
	}
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for t := range ch {
				if workCtx.Err() != nil {
					return
				}
				destPath, err := resolveSafeChildPath(serverDir, t.file.Path)
				if err != nil {
					recordErr(err)
					return
				}
				normRel := strings.TrimPrefix(strings.ReplaceAll(strings.TrimSpace(t.file.Path), "\\", "/"), "./")
				if strings.HasPrefix(strings.ToLower(normRel), "mods/") {
					mu.Lock()
					expectedMods[strings.ToLower(filepath.Base(destPath))] = true
					mu.Unlock()
				}
				if err := os.MkdirAll(filepath.Dir(destPath), 0o755); err != nil {
					recordErr(err)
					return
				}
				if err := s.downloadVerifiedMRPackFile(workCtx, t.file, destPath); err != nil {
					if !errors.Is(err, context.Canceled) {
						recordErr(fmt.Errorf("error descargando %s: %w", t.file.Path, err))
					}
					return
				}
				n := atomic.AddInt64(&doneCnt, 1)
				emitProgress(n)
			}
		}()
	}

enqueueLoop:
	for _, f := range files {
		select {
		case <-workCtx.Done():
			break enqueueLoop
		case ch <- task{file: f}:
		}
	}
	close(ch)
	wg.Wait()

	if firstErr != nil {
		return int(doneCnt), expectedMods, firstErr
	}
	if ctx.Err() != nil {
		return int(doneCnt), expectedMods, ctx.Err()
	}
	return int(doneCnt), expectedMods, nil
}

func (s *Service) downloadVerifiedMRPackFile(ctx context.Context, f mrpackFile, destPath string) error {
	sha512Hex := strings.TrimSpace(f.Hashes["sha512"])
	sha1Hex := strings.TrimSpace(f.Hashes["sha1"])
	var hasherAlgo, expectedHex string
	switch {
	case sha512Hex != "" && hexRe.MatchString(sha512Hex) && len(sha512Hex) == 128:
		hasherAlgo, expectedHex = "sha512", strings.ToLower(sha512Hex)
	case sha1Hex != "" && hexRe.MatchString(sha1Hex) && len(sha1Hex) == 40:
		hasherAlgo, expectedHex = "sha1", strings.ToLower(sha1Hex)
	default:
		return fmt.Errorf("el archivo %s no incluye checksum SHA-512/SHA-1 verificable", f.Path)
	}
	if verifyLocalFileHash(destPath, hasherAlgo, expectedHex) {
		return nil
	}
	if len(f.Downloads) == 0 {
		return fmt.Errorf("el archivo %s no incluye URL de descarga", f.Path)
	}

	var lastErr error
	for _, rawURL := range f.Downloads {
		if !s.testSkipHosts {
			if _, err := safenet.ValidateHTTPSURL(rawURL, modpackDownloadHosts); err != nil {
				lastErr = err
				continue
			}
		}
		if err := s.fetchAndVerify(ctx, rawURL, destPath, hasherAlgo, expectedHex); err != nil {
			if errors.Is(err, context.Canceled) {
				return context.Canceled
			}
			lastErr = err
			continue
		}
		return nil
	}
	if lastErr != nil {
		return lastErr
	}
	return errors.New("no se pudo descargar el archivo desde ninguna fuente")
}

func (s *Service) fetchAndVerify(ctx context.Context, rawURL, destPath, alg, expectedHex string) error {
	const maxAttempts = 4
	var lastErr error
	for attempt := 0; attempt < maxAttempts; attempt++ {
		retryable, retryWait, err := s.fetchAndVerifyOnce(ctx, rawURL, destPath, alg, expectedHex)
		if err == nil {
			return nil
		}
		lastErr = err
		if !retryable || ctx.Err() != nil || attempt == maxAttempts-1 {
			break
		}
		if retryWait <= 0 {
			retryWait = modpackRetryBackoff(attempt)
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

func (s *Service) fetchAndVerifyOnce(ctx context.Context, rawURL, destPath, alg, expectedHex string) (bool, time.Duration, error) {
	dlCtx, cancel := context.WithTimeout(ctx, downloadTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(dlCtx, http.MethodGet, rawURL, nil)
	if err != nil {
		return false, 0, err
	}
	req.Header.Set("User-Agent", userAgent)

	resp, err := s.client.Do(req)
	if err != nil {
		if errors.Is(err, context.Canceled) {
			return false, 0, context.Canceled
		}
		return true, 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		retryable := resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500
		var wait time.Duration
		if retryable {
			if d, ok := parseModpackRetryAfter(resp.Header.Get("Retry-After"), 30); ok {
				wait = d
			}
		}
		return retryable, wait, fmt.Errorf("HTTP %d descargando archivo", resp.StatusCode)
	}

	var h hash.Hash
	if alg == "sha512" {
		h = sha512.New()
	} else {
		h = sha1.New()
	}

	out, err := os.CreateTemp(filepath.Dir(destPath), ".cd-mp-*.part")
	if err != nil {
		return false, 0, err
	}
	tmpPath := out.Name()

	n, copyErr := io.Copy(io.MultiWriter(out, h), io.LimitReader(resp.Body, maxSingleExtractBytes+1))
	if err := out.Sync(); err != nil {
		_ = out.Close()
		_ = os.Remove(tmpPath)
		return false, 0, err
	}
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
	if n > maxSingleExtractBytes {
		_ = os.Remove(tmpPath)
		return false, 0, errors.New("archivo de modpack excede el límite permitido (512 MB)")
	}
	if got := hex.EncodeToString(h.Sum(nil)); !strings.EqualFold(got, expectedHex) {
		_ = os.Remove(tmpPath)
		return true, 0, fmt.Errorf("falló la verificación %s", strings.ToUpper(alg))
	}
	// Reject target symlinks immediately before atomic replacement (never delete destPath first).
	if fi, lerr := os.Lstat(destPath); lerr == nil && fi.Mode()&os.ModeSymlink != 0 {
		_ = os.Remove(tmpPath)
		return false, 0, fmt.Errorf("enlace simbólico bloqueado por seguridad en destino: %s", filepath.Base(destPath))
	}
	if err := safefs.ReplaceFile(tmpPath, destPath); err != nil {
		_ = os.Remove(tmpPath)
		return false, 0, err
	}
	return false, 0, nil
}

func (s *Service) downloadCurseForgeManifestMods(
	ctx context.Context,
	mf *cfManifest,
	modsDir string,
	emit downloader.ProgressFn,
	pStart, pEnd float64,
) (int, []model.ManualDependency, error) {
	cnt, _, manual, err := s.downloadCurseForgeManifestModsWithExpected(ctx, mf, modsDir, emit, pStart, pEnd)
	return cnt, manual, err
}

func (s *Service) downloadCurseForgeManifestModsWithExpected(
	ctx context.Context,
	mf *cfManifest,
	modsDir string,
	emit downloader.ProgressFn,
	pStart, pEnd float64,
) (int, map[string]bool, []model.ManualDependency, error) {
	expectedMods := make(map[string]bool)
	if len(mf.Files) == 0 {
		return 0, expectedMods, nil, nil
	}

	type manifestEntry struct {
		projectID int
		fileID    int
		required  bool
	}
	seenPair := make(map[string]struct{}, len(mf.Files))
	entries := make([]manifestEntry, 0, len(mf.Files))
	fileIDs := make([]int, 0, len(mf.Files))
	for _, f := range mf.Files {
		if f.ProjectID <= 0 || f.FileID <= 0 {
			continue
		}
		key := fmt.Sprintf("%d:%d", f.ProjectID, f.FileID)
		if _, ok := seenPair[key]; ok {
			continue
		}
		seenPair[key] = struct{}{}
		entries = append(entries, manifestEntry{projectID: f.ProjectID, fileID: f.FileID, required: f.Required})
		fileIDs = append(fileIDs, f.FileID)
	}
	if len(entries) == 0 {
		return 0, expectedMods, nil, nil
	}

	metaEnd := pStart + 0.12*(pEnd-pStart)
	if emit != nil {
		emit(model.DownloadProgress{
			Phase:    "downloading",
			Message:  fmt.Sprintf("Consultando metadatos de mods en CurseForge (0/%d)...", len(entries)),
			Progress: pStart,
		})
	}

	// Phase A: Resolve file metadata in batches of 50 (reduces 750+ calls to ~15 POST requests).
	resolvedFiles, batchErr := s.curseforge.FetchRemoteFilesBatch(ctx, fileIDs, func(done, total int) {
		if emit == nil || total <= 0 {
			return
		}
		frac := float64(done) / float64(total)
		emit(model.DownloadProgress{
			Phase:    "downloading",
			Message:  fmt.Sprintf("Consultando metadatos de mods en CurseForge (%d/%d)...", done, total),
			Progress: pStart + frac*(metaEnd-pStart),
		})
	})

	useSingleFallback := false
	if batchErr != nil {
		if errors.Is(batchErr, curseforge.ErrBatchUnsupported) {
			useSingleFallback = true
			resolvedFiles = make(map[int]curseforge.RemoteFile, len(entries))
		} else {
			return 0, expectedMods, nil, fmt.Errorf("error consultando metadatos de CurseForge en lote: %w", batchErr)
		}
	}

	// Legacy proxy/mock fallback (or missing individual entries from batch response).
	var manualProjectIDs []int
	manualSeen := make(map[int]struct{})
	type downloadJob struct {
		rf       curseforge.RemoteFile
		baseName string
		destPath string
	}
	jobs := make([]downloadJob, 0, len(entries))

	for idx, entry := range entries {
		if ctx.Err() != nil {
			return 0, expectedMods, nil, ctx.Err()
		}
		rf, ok := resolvedFiles[entry.fileID]
		if !ok {
			fetched, ferr := s.curseforge.FetchRemoteFile(ctx, strconv.Itoa(entry.projectID), strconv.Itoa(entry.fileID))
			if ferr != nil {
				if !useSingleFallback && !entry.required && strings.Contains(ferr.Error(), "HTTP 404") {
					continue
				}
				return 0, expectedMods, nil, fmt.Errorf("error consultando mod #%d archivo #%d: %w", entry.projectID, entry.fileID, ferr)
			}
			rf = fetched
			if useSingleFallback && emit != nil && (idx+1 == len(entries) || (idx+1)%10 == 0) {
				frac := float64(idx+1) / float64(len(entries))
				emit(model.DownloadProgress{
					Phase:    "downloading",
					Message:  fmt.Sprintf("Consultando metadatos de mods en CurseForge (%d/%d)...", idx+1, len(entries)),
					Progress: pStart + frac*(metaEnd-pStart),
				})
			}
		}

		if rf.DownloadURL == "" {
			if _, seen := manualSeen[entry.projectID]; !seen {
				manualSeen[entry.projectID] = struct{}{}
				manualProjectIDs = append(manualProjectIDs, entry.projectID)
			}
			continue
		}
		if rf.SHA1 == "" {
			return 0, expectedMods, nil, fmt.Errorf("el archivo %s de CurseForge no incluye hash SHA-1", rf.FileName)
		}
		baseName := strings.TrimSpace(rf.FileName)
		if baseName == "" || strings.ContainsAny(baseName, `/\:`+"\x00") || baseName == "." || strings.Contains(baseName, "..") || blockedExts[strings.ToLower(filepath.Ext(baseName))] {
			continue
		}
		destPath, rerr := resolveSafeChildPath(modsDir, baseName)
		if rerr != nil {
			return 0, expectedMods, nil, rerr
		}
		expectedMods[strings.ToLower(baseName)] = true
		jobs = append(jobs, downloadJob{
			rf:       rf,
			baseName: baseName,
			destPath: destPath,
		})
	}

	// Phase B: Batch resolve manual-only mod names & URLs.
	var manualMods []model.ManualDependency
	if len(manualProjectIDs) > 0 {
		modInfos, mErr := s.curseforge.FetchRemoteModsBatch(ctx, manualProjectIDs)
		if errors.Is(mErr, curseforge.ErrBatchUnsupported) {
			modInfos = make(map[int]curseforge.RemoteMod, len(manualProjectIDs))
			for _, pid := range manualProjectIDs {
				if info, ferr := s.curseforge.FetchRemoteMod(ctx, strconv.Itoa(pid)); ferr == nil {
					modInfos[pid] = info
				}
			}
		}
		for _, pid := range manualProjectIDs {
			modInfo := modInfos[pid]
			name := strings.TrimSpace(modInfo.Name)
			if name == "" {
				name = fmt.Sprintf("Mod #%d", pid)
			}
			webURL := modInfo.WebsiteURL
			if webURL == "" {
				webURL = fmt.Sprintf("https://www.curseforge.com/projects/%d", pid)
			}
			manualMods = append(manualMods, model.ManualDependency{Name: name, URL: webURL})
		}
		sort.Slice(manualMods, func(i, j int) bool {
			return strings.ToLower(manualMods[i].Name) < strings.ToLower(manualMods[j].Name)
		})
	}

	if len(jobs) == 0 {
		return 0, expectedMods, manualMods, nil
	}

	// Phase C: Resumable SHA-1 check + parallel CDN downloads with fast-fail cancellation.
	workCtx, cancelWorkers := context.WithCancel(ctx)
	defer cancelWorkers()

	ch := make(chan downloadJob)
	var (
		wg       sync.WaitGroup
		mu       sync.Mutex
		emitMu   sync.Mutex
		lastEmit time.Time
		firstErr error
		doneCnt  int64
		okCnt    int64
	)
	total := int64(len(jobs))

	recordErr := func(err error) {
		mu.Lock()
		if firstErr == nil {
			firstErr = err
			cancelWorkers()
		}
		mu.Unlock()
	}

	emitProgress := func(n int64) {
		if emit == nil {
			return
		}
		emitMu.Lock()
		defer emitMu.Unlock()
		if n < total && time.Since(lastEmit) < emitThrottleInterval {
			return
		}
		lastEmit = time.Now()
		frac := float64(n) / float64(total)
		emit(model.DownloadProgress{
			Phase:    "downloading",
			Message:  fmt.Sprintf("Descargando mods de CurseForge (%d/%d)...", n, total),
			Progress: metaEnd + frac*(pEnd-metaEnd),
		})
	}

	workers := downloadWorkers
	if len(jobs) < workers {
		workers = len(jobs)
	}
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for job := range ch {
				if workCtx.Err() != nil {
					return
				}
				// Instant resume: skip already-downloaded mods that match expected SHA-1.
				if verifyLocalFileHash(job.destPath, "sha1", job.rf.SHA1) {
					atomic.AddInt64(&okCnt, 1)
					n := atomic.AddInt64(&doneCnt, 1)
					emitProgress(n)
					continue
				}
				if err := s.curseforge.DownloadVerifiedFile(workCtx, job.rf.DownloadURL, job.destPath, job.rf.SHA1); err != nil {
					if !errors.Is(err, context.Canceled) {
						recordErr(fmt.Errorf("error descargando %s: %w", job.baseName, err))
					}
					return
				}
				atomic.AddInt64(&okCnt, 1)
				n := atomic.AddInt64(&doneCnt, 1)
				emitProgress(n)
			}
		}()
	}

enqueueCF:
	for _, job := range jobs {
		select {
		case <-workCtx.Done():
			break enqueueCF
		case ch <- job:
		}
	}
	close(ch)
	wg.Wait()

	if firstErr != nil {
		return int(okCnt), expectedMods, manualMods, firstErr
	}
	if ctx.Err() != nil {
		return int(okCnt), expectedMods, manualMods, ctx.Err()
	}
	return int(okCnt), expectedMods, manualMods, nil
}

func (s *Service) pickCompatibleBuild(ctx context.Context, st model.ServerType, mcVer, wantLoaderVer string) string {
	builds, err := s.downloader.GetBuilds(ctx, st, mcVer)
	if err != nil || len(builds) == 0 {
		return ""
	}
	cleanWant := strings.TrimSpace(wantLoaderVer)
	if cleanWant != "" {
		for _, b := range builds {
			if strings.EqualFold(strings.TrimSpace(b.ID), cleanWant) || strings.Contains(strings.ToLower(b.Label), strings.ToLower(cleanWant)) {
				return b.ID
			}
		}
	}
	for _, b := range builds {
		if b.Recommended {
			return b.ID
		}
	}
	return builds[0].ID
}

func readMRPackIndex(zr *zip.Reader) (mrpackIndex, bool, error) {
	for _, f := range zr.File {
		clean := strings.TrimPrefix(strings.ReplaceAll(f.Name, "\\", "/"), "./")
		if clean == "modrinth.index.json" {
			rc, err := f.Open()
			if err != nil {
				return mrpackIndex{}, false, err
			}
			raw, rerr := io.ReadAll(io.LimitReader(rc, 20*1024*1024))
			_ = rc.Close()
			if rerr != nil {
				return mrpackIndex{}, false, rerr
			}
			var idx mrpackIndex
			if err := json.Unmarshal(raw, &idx); err != nil {
				return mrpackIndex{}, false, fmt.Errorf("modrinth.index.json inválido: %w", err)
			}
			return idx, true, nil
		}
	}
	return mrpackIndex{}, false, nil
}

func readCFManifest(zr *zip.Reader) (cfManifest, bool, error) {
	for _, f := range zr.File {
		clean := strings.TrimPrefix(strings.ReplaceAll(f.Name, "\\", "/"), "./")
		if clean == "manifest.json" {
			rc, err := f.Open()
			if err != nil {
				return cfManifest{}, false, err
			}
			raw, rerr := io.ReadAll(io.LimitReader(rc, 20*1024*1024))
			_ = rc.Close()
			if rerr != nil {
				return cfManifest{}, false, rerr
			}
			var mf cfManifest
			if err := json.Unmarshal(raw, &mf); err != nil {
				return cfManifest{}, false, fmt.Errorf("manifest.json inválido: %w", err)
			}
			return mf, true, nil
		}
	}
	return cfManifest{}, false, nil
}

func looksLikeServerPack(zr *zip.Reader) bool {
	for _, f := range zr.File {
		clean := strings.TrimPrefix(strings.ReplaceAll(f.Name, "\\", "/"), "./")
		parts := strings.Split(clean, "/")
		for _, p := range parts {
			if strings.EqualFold(p, "mods") {
				return true
			}
		}
	}
	return false
}

func metaFromMRPack(idx mrpackIndex, source string) model.ModpackMeta {
	mcVer := strings.TrimSpace(idx.Dependencies["minecraft"])
	var st model.ServerType
	var lVer string
	switch {
	case idx.Dependencies["fabric-loader"] != "":
		st = model.TypeFabric
		lVer = idx.Dependencies["fabric-loader"]
	case idx.Dependencies["quilt-loader"] != "":
		st = model.TypeQuilt
		lVer = idx.Dependencies["quilt-loader"]
	case idx.Dependencies["neoforge"] != "":
		st = model.TypeNeoForge
		lVer = idx.Dependencies["neoforge"]
	case idx.Dependencies["forge"] != "":
		st = model.TypeForge
		lVer = idx.Dependencies["forge"]
	}
	serverMods := 0
	for _, f := range idx.Files {
		if !strings.EqualFold(strings.TrimSpace(f.Env["server"]), "unsupported") {
			serverMods++
		}
	}
	return model.ModpackMeta{
		Name:          idx.Name,
		Version:       idx.VersionID,
		MCVersion:     mcVer,
		ServerType:    st,
		LoaderVersion: lVer,
		ModCount:      serverMods,
		Source:        source,
		Format:        "mrpack",
		Summary:       idx.Summary,
	}
}

func metaFromCFManifest(mf cfManifest, source string) model.ModpackMeta {
	var primaryID string
	for _, ml := range mf.Minecraft.ModLoaders {
		if ml.Primary || primaryID == "" {
			primaryID = strings.TrimSpace(ml.ID)
			if ml.Primary {
				break
			}
		}
	}
	st, lVer := parseCFLoaderID(primaryID)
	return model.ModpackMeta{
		Name:          mf.Name,
		Version:       mf.Version,
		MCVersion:     strings.TrimSpace(mf.Minecraft.Version),
		ServerType:    st,
		LoaderVersion: lVer,
		ModCount:      len(mf.Files),
		Source:        source,
		Format:        "cf-manifest",
	}
}

func parseCFLoaderID(id string) (model.ServerType, string) {
	low := strings.ToLower(strings.TrimSpace(id))
	switch {
	case strings.HasPrefix(low, "fabric-"):
		return model.TypeFabric, strings.TrimSpace(id[len("fabric-"):])
	case strings.HasPrefix(low, "quilt-"):
		return model.TypeQuilt, strings.TrimSpace(id[len("quilt-"):])
	case strings.HasPrefix(low, "neoforge-"):
		return model.TypeNeoForge, strings.TrimSpace(id[len("neoforge-"):])
	case strings.HasPrefix(low, "forge-"):
		return model.TypeForge, strings.TrimSpace(id[len("forge-"):])
	default:
		return "", ""
	}
}

func parseLoaderToken(tok string) model.ServerType {
	switch strings.ToLower(strings.TrimSpace(tok)) {
	case "fabric":
		return model.TypeFabric
	case "quilt":
		return model.TypeQuilt
	case "neoforge":
		return model.TypeNeoForge
	case "forge":
		return model.TypeForge
	default:
		return ""
	}
}

func inferMCAndLoaderFromTags(tags []string) (string, model.ServerType) {
	return inferMCAndLoaderFromTagsFor(tags, "", "")
}

func inferMCAndLoaderFromTagsFor(tags []string, preferredMC, preferredLoader string) (string, model.ServerType) {
	var mcVer string
	var st model.ServerType
	prefMC := strings.TrimSpace(preferredMC)
	prefSt := parseLoaderToken(preferredLoader)

	for _, tag := range tags {
		t := strings.TrimSpace(tag)
		if lt := parseLoaderToken(t); lt != "" {
			if prefSt != "" && lt == prefSt {
				st = lt
			} else if st == "" {
				st = lt
			}
			continue
		}
		if (strings.HasPrefix(t, "1.") || strings.HasPrefix(t, "26.") || strings.HasPrefix(t, "2")) && !strings.Contains(t, " ") {
			if prefMC != "" && strings.EqualFold(t, prefMC) {
				mcVer = t
			} else if mcVer == "" {
				mcVer = t
			}
		}
	}
	return mcVer, st
}

func pickBestCFModpackFile(files []curseforge.RemoteFile) (curseforge.RemoteFile, bool) {
	if len(files) == 0 {
		return curseforge.RemoteFile{}, false
	}
	var zips []curseforge.RemoteFile
	for _, f := range files {
		if strings.HasSuffix(strings.ToLower(strings.TrimSpace(f.FileName)), ".zip") {
			zips = append(zips, f)
		}
	}
	if len(zips) == 0 {
		return curseforge.RemoteFile{}, false
	}
	sort.SliceStable(zips, func(i, j int) bool {
		a, b := zips[i], zips[j]
		aSP := a.ServerPackFileID > 0
		bSP := b.ServerPackFileID > 0
		if aSP != bSP {
			return aSP
		}
		if a.ReleaseType != b.ReleaseType {
			return a.ReleaseType < b.ReleaseType
		}
		if a.FileDate != b.FileDate {
			return a.FileDate > b.FileDate
		}
		return a.ID > b.ID
	})
	return zips[0], true
}

func clearServerModsDir(modsDir string) error {
	return pruneStaleModsDir(modsDir, nil)
}

func pruneStaleModsDir(modsDir string, keep map[string]bool) error {
	if fi, lerr := os.Lstat(modsDir); lerr == nil {
		if fi.Mode()&os.ModeSymlink != 0 {
			return errors.New("el directorio mods es un enlace simbólico bloqueado por seguridad")
		}
	} else if os.IsNotExist(lerr) {
		return os.MkdirAll(modsDir, 0o755)
	} else {
		return lerr
	}
	entries, err := os.ReadDir(modsDir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if e.IsDir() || e.Type()&os.ModeSymlink != 0 {
			continue
		}
		low := strings.ToLower(e.Name())
		if keep != nil && keep[low] {
			continue
		}
		if strings.HasSuffix(low, ".jar") || strings.HasSuffix(low, ".jar.disabled") {
			if _, rerr := resolveSafeChildPath(modsDir, e.Name()); rerr == nil {
				_ = os.Remove(filepath.Join(modsDir, e.Name()))
			}
		}
	}
	return nil
}

func extractArchiveEntries(zr *zip.Reader, destDir string, prefixes []string, skipCommonTopFolder bool) (int, error) {
	return extractArchiveEntriesWithProgress(zr, destDir, prefixes, skipCommonTopFolder, nil)
}

func extractArchiveEntriesWithProgress(zr *zip.Reader, destDir string, prefixes []string, skipCommonTopFolder bool, onProgress func(done, total int)) (int, error) {
	if len(zr.File) > maxArchiveEntries {
		return 0, errors.New("el archivo Modpack supera el límite máximo de entradas permitido")
	}

	topFolder := ""
	if skipCommonTopFolder {
		candidate := ""
		consistent := true
		for _, f := range zr.File {
			clean := strings.TrimPrefix(strings.ReplaceAll(f.Name, "\\", "/"), "./")
			if clean == "" {
				continue
			}
			parts := strings.SplitN(clean, "/", 2)
			if len(parts) < 2 {
				consistent = false
				break
			}
			if candidate == "" {
				candidate = parts[0]
			} else if candidate != parts[0] {
				consistent = false
				break
			}
		}
		if consistent && candidate != "" {
			topFolder = candidate + "/"
		}
	}

	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return 0, err
	}
	root, err := os.OpenRoot(destDir)
	if err != nil {
		return 0, err
	}
	defer root.Close()

	var totalBytes int64
	applied := 0
	totalEntries := len(zr.File)

	for _, f := range zr.File {
		if f.FileInfo().Mode()&os.ModeSymlink != 0 {
			continue
		}
		norm := strings.TrimPrefix(strings.ReplaceAll(f.Name, "\\", "/"), "./")
		if norm == "" {
			continue
		}
		if topFolder != "" && strings.HasPrefix(norm, topFolder) {
			norm = strings.TrimPrefix(norm, topFolder)
		}

		relOut := norm
		if len(prefixes) > 0 {
			matched := false
			for _, p := range prefixes {
				if strings.HasPrefix(norm, p) {
					relOut = strings.TrimPrefix(norm, p)
					matched = true
					break
				}
			}
			if !matched {
				continue
			}
		}

		relOut = strings.TrimRight(relOut, "/")
		if relOut == "" || f.FileInfo().IsDir() {
			continue
		}

		// Validate path safety BEFORE filtering blocked extensions so traversal/Zip-Slip is always rejected.
		relClean, err := safefs.ValidateRelPath(relOut)
		if err != nil {
			return applied, fmt.Errorf("ruta no permitida en Modpack (%q): %w", f.Name, err)
		}

		// Safely skip scripts/executables (e.g. start.bat, run.sh) included in CurseForge Server Packs
		// instead of aborting extraction; zip-slip & path escapes are still strictly rejected above.
		if blockedExts[strings.ToLower(filepath.Ext(relClean))] {
			continue
		}

		if _, err := resolveSafeChildPath(destDir, relClean); err != nil {
			return applied, err
		}

		// Preserve existing server.properties / eula.txt without following symlinks.
		lowRel := strings.ToLower(relClean)
		if protectedRootCfg[lowRel] {
			if fi, statErr := root.Lstat(relClean); statErr == nil {
				if fi.Mode()&os.ModeSymlink != 0 {
					return applied, fmt.Errorf("enlace simbólico bloqueado por seguridad: %q", relClean)
				}
				continue
			}
		}

		rc, err := f.Open()
		if err != nil {
			return applied, err
		}
		n, copyErr := safefs.WriteFileAtomicInRoot(root, relClean, rc, maxSingleExtractBytes, 0o644)
		_ = rc.Close()
		if copyErr != nil {
			if errors.Is(copyErr, safefs.ErrFileTooLarge) {
				return applied, errors.New("archivo dentro del Modpack excede el límite de 512 MB")
			}
			return applied, copyErr
		}
		totalBytes += n
		if totalBytes > maxExtractedBytes {
			return applied, errors.New("el Modpack descomprimido excede el límite de seguridad de 12 GB")
		}
		applied++
		if onProgress != nil && applied%150 == 0 {
			onProgress(applied, totalEntries)
		}
	}

	return applied, nil
}

func resolveSafeChildPath(rootDir, rawRel string) (string, error) {
	rel, err := safefs.ValidateRelPath(rawRel)
	if err != nil {
		return "", fmt.Errorf("ruta no permitida en Modpack: %q (%w)", rawRel, err)
	}
	ext := strings.ToLower(filepath.Ext(rel))
	if blockedExts[ext] {
		return "", fmt.Errorf("archivo ejecutable bloqueado por seguridad en Modpack: %q", rawRel)
	}
	joined, err := safefs.CheckNoSymlinkPath(rootDir, rel)
	if err != nil {
		return "", fmt.Errorf("ruta insegura en Modpack (%q): %w", rawRel, err)
	}
	return joined, nil
}
