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
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"minecraft-server-manager/internal/backup"
	"minecraft-server-manager/internal/curseforge"
	"minecraft-server-manager/internal/downloader"
	"minecraft-server-manager/internal/model"
	"minecraft-server-manager/internal/modrinth"
	"minecraft-server-manager/internal/safenet"
)

const (
	userAgent             = "CraftDeck/4.0 (https://github.com/Th3Monarch/CraftDeck-V4)"
	maxArchiveBytes       = 1024 * 1024 * 1024     // 1 GB archive cap
	maxExtractedBytes     = 4 * 1024 * 1024 * 1024 // 4 GB zip-bomb cap
	maxSingleExtractBytes = 512 * 1024 * 1024      // 512 MB single file cap
	maxArchiveEntries     = 20000
	downloadWorkers       = 4
	downloadTimeout       = 5 * time.Minute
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
		return model.ModpackMeta{}, errors.New("archivo de Modpack inválido o demasiado grande (máx 1 GB)")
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
		maxPerBucket = 3
		maxTotal     = 60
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

	if err := clearServerModsDir(filepath.Join(inst.Dir, "mods")); err != nil {
		return model.ModpackInstallResult{}, fmt.Errorf("no se pudo limpiar la carpeta mods/: %w", err)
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
				emit(model.DownloadProgress{Phase: "downloading", Message: fmt.Sprintf("Descargando Server Pack oficial (%s)...", spFile.FileName), Progress: 0.14})
			}
			spPath := filepath.Join(tmpDir, "serverpack.zip")
			if dlErr := s.curseforge.DownloadVerifiedFile(ctx, spFile.DownloadURL, spPath, spFile.SHA1); dlErr == nil {
				// Still inspect chosen client manifest if downloadable? We can extract MC+loader tags from chosen.GameVersions
				// or download manifest zip to inspect exact LoaderVersion if ServerPack has no manifest.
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
		installedCount, err := s.downloadMRPackFiles(ctx, targets, serverDir, emit, pStart, pEnd)
		if err != nil {
			return model.ModpackInstallResult{}, err
		}
		return model.ModpackInstallResult{
			InstalledFiles:   installedCount,
			OverridesApplied: overridesCount,
		}, nil
	}

	if pkg.isServerZip {
		if emit != nil {
			emit(model.DownloadProgress{Phase: "installing", Message: "Extrayendo archivos del Server Pack...", Progress: pStart + (pEnd-pStart)*0.4})
		}
		count, err := extractArchiveEntries(&zr.Reader, serverDir, nil, true)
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
		installed, manualMods, err := s.downloadCurseForgeManifestMods(ctx, pkg.cfManifest, modsDir, emit, pStart, pEnd)
		if err != nil {
			return model.ModpackInstallResult{}, err
		}
		return model.ModpackInstallResult{
			InstalledFiles:   installed,
			OverridesApplied: overridesCount,
			ManualMods:       manualMods,
		}, nil
	}

	return model.ModpackInstallResult{}, errors.New("formato de Modpack no reconocido")
}

func (s *Service) downloadMRPackFiles(ctx context.Context, files []mrpackFile, serverDir string, emit downloader.ProgressFn, pStart, pEnd float64) (int, error) {
	if len(files) == 0 {
		return 0, nil
	}
	type task struct{ file mrpackFile }
	ch := make(chan task)
	var (
		wg       sync.WaitGroup
		mu       sync.Mutex
		firstErr error
		doneCnt  int64
	)
	total := int64(len(files))

	workers := downloadWorkers
	if len(files) < workers {
		workers = len(files)
	}
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for t := range ch {
				if ctx.Err() != nil {
					return
				}
				destPath, err := resolveSafeChildPath(serverDir, t.file.Path)
				if err != nil {
					mu.Lock()
					if firstErr == nil {
						firstErr = err
					}
					mu.Unlock()
					continue
				}
				if err := os.MkdirAll(filepath.Dir(destPath), 0o755); err != nil {
					mu.Lock()
					if firstErr == nil {
						firstErr = err
					}
					mu.Unlock()
					continue
				}
				if err := s.downloadVerifiedMRPackFile(ctx, t.file, destPath); err != nil {
					mu.Lock()
					if firstErr == nil {
						firstErr = fmt.Errorf("error descargando %s: %w", t.file.Path, err)
					}
					mu.Unlock()
					continue
				}
				n := atomic.AddInt64(&doneCnt, 1)
				if emit != nil {
					frac := float64(n) / float64(total)
					emit(model.DownloadProgress{
						Phase:    "downloading",
						Message:  fmt.Sprintf("Descargando mods del Modpack (%d/%d)...", n, total),
						Progress: pStart + frac*(pEnd-pStart),
					})
				}
			}
		}()
	}

enqueueLoop:
	for _, f := range files {
		select {
		case <-ctx.Done():
			break enqueueLoop
		case ch <- task{file: f}:
		}
	}
	close(ch)
	wg.Wait()

	if firstErr != nil {
		return int(doneCnt), firstErr
	}
	if ctx.Err() != nil {
		return int(doneCnt), ctx.Err()
	}
	return int(doneCnt), nil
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
	dlCtx, cancel := context.WithTimeout(ctx, downloadTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(dlCtx, http.MethodGet, rawURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", userAgent)

	resp, err := s.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("HTTP %d descargando archivo", resp.StatusCode)
	}

	var h hash.Hash
	if alg == "sha512" {
		h = sha512.New()
	} else {
		h = sha1.New()
	}

	out, err := os.CreateTemp(filepath.Dir(destPath), ".cd-mp-*.part")
	if err != nil {
		return err
	}
	tmpPath := out.Name()

	n, copyErr := io.Copy(io.MultiWriter(out, h), io.LimitReader(resp.Body, maxSingleExtractBytes+1))
	closeErr := out.Close()
	if copyErr != nil || closeErr != nil {
		_ = os.Remove(tmpPath)
		if copyErr != nil {
			return copyErr
		}
		return closeErr
	}
	if n > maxSingleExtractBytes {
		_ = os.Remove(tmpPath)
		return errors.New("archivo de modpack excede el límite permitido (512 MB)")
	}
	if got := hex.EncodeToString(h.Sum(nil)); !strings.EqualFold(got, expectedHex) {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("falló la verificación %s", strings.ToUpper(alg))
	}
	_ = os.Remove(destPath)
	if err := os.Rename(tmpPath, destPath); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	return nil
}

func (s *Service) downloadCurseForgeManifestMods(
	ctx context.Context,
	mf *cfManifest,
	modsDir string,
	emit downloader.ProgressFn,
	pStart, pEnd float64,
) (int, []model.ManualDependency, error) {
	if len(mf.Files) == 0 {
		return 0, nil, nil
	}
	type task struct {
		projectID int
		fileID    int
	}
	ch := make(chan task)
	var (
		wg         sync.WaitGroup
		mu         sync.Mutex
		firstErr   error
		doneCnt    int64
		okCnt      int64
		manualMods []model.ManualDependency
	)
	total := int64(len(mf.Files))
	workers := downloadWorkers
	if len(mf.Files) < workers {
		workers = len(mf.Files)
	}

	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for t := range ch {
				if ctx.Err() != nil {
					return
				}
				rf, err := s.curseforge.FetchRemoteFile(ctx, strconv.Itoa(t.projectID), strconv.Itoa(t.fileID))
				if err != nil {
					mu.Lock()
					if firstErr == nil {
						firstErr = fmt.Errorf("error consultando mod #%d archivo #%d: %w", t.projectID, t.fileID, err)
					}
					mu.Unlock()
					continue
				}
				if rf.DownloadURL == "" {
					modInfo, _ := s.curseforge.FetchRemoteMod(ctx, strconv.Itoa(t.projectID))
					name := strings.TrimSpace(modInfo.Name)
					if name == "" {
						name = fmt.Sprintf("Mod #%d", t.projectID)
					}
					webURL := modInfo.WebsiteURL
					if webURL == "" {
						webURL = fmt.Sprintf("https://www.curseforge.com/projects/%d", t.projectID)
					}
					mu.Lock()
					manualMods = append(manualMods, model.ManualDependency{Name: name, URL: webURL})
					mu.Unlock()
				} else {
					if rf.SHA1 == "" {
						mu.Lock()
						if firstErr == nil {
							firstErr = fmt.Errorf("el archivo %s de CurseForge no incluye hash SHA-1", rf.FileName)
						}
						mu.Unlock()
						continue
					}
					baseName := filepath.Base(strings.TrimSpace(rf.FileName))
					if baseName == "" || strings.ContainsAny(baseName, `/\`) || strings.Contains(baseName, "..") || blockedExts[strings.ToLower(filepath.Ext(baseName))] {
						continue
					}
					destPath := filepath.Join(modsDir, baseName)
					if err := s.curseforge.DownloadVerifiedFile(ctx, rf.DownloadURL, destPath, rf.SHA1); err != nil {
						mu.Lock()
						if firstErr == nil {
							firstErr = fmt.Errorf("error descargando %s: %w", baseName, err)
						}
						mu.Unlock()
						continue
					}
					atomic.AddInt64(&okCnt, 1)
				}
				n := atomic.AddInt64(&doneCnt, 1)
				if emit != nil {
					frac := float64(n) / float64(total)
					emit(model.DownloadProgress{
						Phase:    "downloading",
						Message:  fmt.Sprintf("Procesando mods de CurseForge (%d/%d)...", n, total),
						Progress: pStart + frac*(pEnd-pStart),
					})
				}
			}
		}()
	}

enqueueCF:
	for _, f := range mf.Files {
		select {
		case <-ctx.Done():
			break enqueueCF
		case ch <- task{projectID: f.ProjectID, fileID: f.FileID}:
		}
	}
	close(ch)
	wg.Wait()

	sort.Slice(manualMods, func(i, j int) bool {
		return strings.ToLower(manualMods[i].Name) < strings.ToLower(manualMods[j].Name)
	})
	if firstErr != nil {
		return int(okCnt), manualMods, firstErr
	}
	if ctx.Err() != nil {
		return int(okCnt), manualMods, ctx.Err()
	}
	return int(okCnt), manualMods, nil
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
	entries, err := os.ReadDir(modsDir)
	if err != nil {
		if os.IsNotExist(err) {
			return os.MkdirAll(modsDir, 0o755)
		}
		return err
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		low := strings.ToLower(e.Name())
		if strings.HasSuffix(low, ".jar") || strings.HasSuffix(low, ".jar.disabled") {
			_ = os.Remove(filepath.Join(modsDir, e.Name()))
		}
	}
	return nil
}

func extractArchiveEntries(zr *zip.Reader, destDir string, prefixes []string, skipCommonTopFolder bool) (int, error) {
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

	var totalBytes int64
	applied := 0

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

		relOut = strings.Trim(relOut, "/")
		if relOut == "" || f.FileInfo().IsDir() {
			continue
		}

		target, err := resolveSafeChildPath(destDir, relOut)
		if err != nil {
			return applied, err
		}

		// Preserve existing server.properties / eula.txt so host port/settings are never overwritten.
		lowRel := strings.ToLower(relOut)
		if protectedRootCfg[lowRel] {
			if _, statErr := os.Stat(target); statErr == nil {
				continue
			}
		}

		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return applied, err
		}

		rc, err := f.Open()
		if err != nil {
			return applied, err
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
		if err != nil {
			_ = rc.Close()
			return applied, err
		}
		n, copyErr := io.Copy(out, io.LimitReader(rc, maxSingleExtractBytes+1))
		_ = out.Close()
		_ = rc.Close()
		if copyErr != nil {
			return applied, copyErr
		}
		if n > maxSingleExtractBytes {
			_ = os.Remove(target)
			return applied, errors.New("archivo dentro del Modpack excede el límite de 512 MB")
		}
		totalBytes += n
		if totalBytes > maxExtractedBytes {
			return applied, errors.New("el Modpack descomprimido excede el límite de seguridad de 4 GB")
		}
		applied++
	}

	return applied, nil
}

func resolveSafeChildPath(rootDir, rawRel string) (string, error) {
	rel := strings.TrimPrefix(strings.ReplaceAll(strings.TrimSpace(rawRel), "\\", "/"), "./")
	if rel == "" || strings.HasPrefix(rel, "/") || strings.Contains(rel, "\x00") || strings.Contains(rel, "..") {
		return "", fmt.Errorf("ruta no permitida en Modpack: %q", rawRel)
	}
	if len(rel) >= 2 && rel[1] == ':' {
		return "", fmt.Errorf("ruta absoluta no permitida en Modpack: %q", rawRel)
	}
	ext := strings.ToLower(filepath.Ext(rel))
	if blockedExts[ext] {
		return "", fmt.Errorf("archivo ejecutable bloqueado por seguridad en Modpack: %q", rawRel)
	}

	absRoot, err := filepath.Abs(rootDir)
	if err != nil {
		return "", err
	}
	realRoot, err := filepath.EvalSymlinks(absRoot)
	if err != nil {
		realRoot = absRoot
	}
	joined := filepath.Join(realRoot, filepath.FromSlash(rel))
	sep := string(os.PathSeparator)
	if runtime.GOOS == "windows" {
		if !strings.HasPrefix(strings.ToLower(joined), strings.ToLower(realRoot)+sep) {
			return "", fmt.Errorf("ruta fuera del directorio del servidor: %q", rawRel)
		}
	} else {
		if !strings.HasPrefix(joined, realRoot+sep) {
			return "", fmt.Errorf("ruta fuera del directorio del servidor: %q", rawRel)
		}
	}
	return joined, nil
}
