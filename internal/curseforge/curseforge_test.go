package curseforge

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/model"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/safenet"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/store"
)

func newTestService(proxyURL, directBase string, keyProvider func() string, client *http.Client) *Service {
	return &Service{
		proxyURL:       proxyURL,
		directBase:     directBase,
		apiKeyProvider: keyProvider,
		client:         client,
		testSkipHosts:  true,
		cache:          make(map[string]jsonCacheEntry),
	}
}

func sha1Hex(data []byte) string {
	sum := sha1.Sum(data)
	return hex.EncodeToString(sum[:])
}

func TestSearchRoutingProxyVsBYOKAndPluginFallback(t *testing.T) {
	var proxyQueries []string
	var directQueries []string
	var sawDirectHeader string

	proxySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		proxyQueries = append(proxyQueries, r.URL.RawQuery)
		gv := r.URL.Query().Get("gameVersion")
		classID := r.URL.Query().Get("classId")
		w.Header().Set("Content-Type", "application/json")
		if classID == "5" && gv == "1.21.4" {
			// Simulate empty exact-version Bukkit search triggering fallback
			_, _ = w.Write([]byte(`{"data":[]}`))
			return
		}
		_, _ = w.Write([]byte(`{"data":[{"id":310806,"gameId":432,"classId":5,"name":"Vault","slug":"vault","summary":"Economy API","downloadCount":5000000,"authors":[{"name":"MilkBowl"}],"latestFilesIndexes":[{"gameVersion":"1.20.4"}],"links":{"websiteUrl":"https://www.curseforge.com/minecraft/bukkit-plugins/vault"}}]}`))
	}))
	defer proxySrv.Close()

	directSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sawDirectHeader = r.Header.Get("x-api-key")
		directQueries = append(directQueries, r.URL.Path+"?"+r.URL.RawQuery)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[{"id":238222,"gameId":432,"classId":6,"name":"JEI","slug":"jei","summary":"Just Enough Items","downloadCount":250000000,"allowModDistribution":false,"authors":[{"name":"mezz"}],"latestFiles":[{"id":1,"fileName":"jei.jar","downloadUrl":"","gameVersions":["1.21.4","NeoForge"]}],"links":{"websiteUrl":"https://www.curseforge.com/minecraft/mc-mods/jei"}}]}`))
	}))
	defer directSrv.Close()

	// 1) Proxy route when BYOK is empty (Paper plugin with fallback)
	svcProxy := newTestService(proxySrv.URL, directSrv.URL, func() string { return "" }, proxySrv.Client())
	plugResults, err := svcProxy.SearchByKind(context.Background(), model.ServerInstance{
		Type:      model.TypePaperMC,
		MCVersion: "1.21.4",
	}, "plugins", "vault", 20)
	if err != nil {
		t.Fatalf("SearchByKind proxy failed: %v", err)
	}
	if len(proxyQueries) != 2 {
		t.Fatalf("expected exact-version + fallback proxy queries (2), got %d: %v", len(proxyQueries), proxyQueries)
	}
	if len(plugResults) != 1 || plugResults[0].GameVersionHint != "1.20.4" || plugResults[0].Source != "curseforge" {
		t.Fatalf("unexpected plugin results: %+v", plugResults)
	}

	// 2) Direct route when BYOK key is configured (NeoForge mod with ManualDownloadOnly)
	svcDirect := newTestService(proxySrv.URL, directSrv.URL, func() string { return "custom-key-123" }, directSrv.Client())
	modResults, err := svcDirect.SearchByKind(context.Background(), model.ServerInstance{
		Type:      model.TypeNeoForge,
		MCVersion: "1.21.4",
	}, "mods", "jei", 20)
	if err != nil {
		t.Fatalf("SearchByKind direct failed: %v", err)
	}
	if sawDirectHeader != "custom-key-123" {
		t.Fatalf("expected x-api-key header, got %q", sawDirectHeader)
	}
	if len(directQueries) != 1 || !strings.Contains(directQueries[0], "modLoaderType=6") {
		t.Fatalf("expected modLoaderType=6 for NeoForge, got %v", directQueries)
	}
	if len(modResults) != 1 || !modResults[0].ManualDownloadOnly {
		t.Fatalf("expected ManualDownloadOnly=true for blocked mod distribution, got %+v", modResults)
	}
}

func TestInstallByKindSHA1VerificationAndDependencies(t *testing.T) {
	mainJar := []byte("fake-main-mod-jar-bytes")
	depJar := []byte("fake-dep-lib-jar-bytes")
	mainHash := sha1Hex(mainJar)
	depHash := sha1Hex(depJar)

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/cdn/main.jar":
			_, _ = w.Write(mainJar)
		case r.URL.Path == "/cdn/dep.jar":
			_, _ = w.Write(depJar)
		case r.URL.Path == "/cdn/bad.jar":
			_, _ = w.Write([]byte("corrupted-bytes"))
		case r.URL.Query().Get("action") == "files" && r.URL.Query().Get("modId") == "100":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{
					{
						"id":           1001,
						"modId":        100,
						"fileName":     "super-mod-1.0.jar",
						"releaseType":  1,
						"downloadUrl":  srv.URL + "/cdn/main.jar",
						"fileDate":     "2026-12-01T00:00:00Z",
						"hashes":       []map[string]any{{"value": mainHash, "algo": 1}},
						"gameVersions": []string{"1.21.4", "Fabric"},
						"dependencies": []map[string]any{
							{"modId": 200, "relationType": 3}, // auto-installed required dep
							{"modId": 300, "relationType": 3}, // manual-only required dep
						},
					},
				},
			})
		case r.URL.Query().Get("action") == "files" && r.URL.Query().Get("modId") == "200":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{
					{
						"id":           2001,
						"modId":        200,
						"fileName":     "fabric-api-0.110.jar",
						"releaseType":  1,
						"downloadUrl":  srv.URL + "/cdn/dep.jar",
						"fileDate":     "2026-12-01T00:00:00Z",
						"hashes":       []map[string]any{{"value": depHash, "algo": 1}},
						"gameVersions": []string{"1.21.4", "Fabric"},
					},
				},
			})
		case r.URL.Query().Get("action") == "files" && r.URL.Query().Get("modId") == "300":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{
					{
						"id":           3001,
						"modId":        300,
						"fileName":     "locked-lib.jar",
						"releaseType":  1,
						"downloadUrl":  "",
						"fileDate":     "2026-12-01T00:00:00Z",
						"hashes":       []map[string]any{{"value": mainHash, "algo": 1}},
						"gameVersions": []string{"1.21.4", "Fabric"},
					},
				},
			})
		case r.URL.Query().Get("action") == "mod" && r.URL.Query().Get("modId") == "300":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": map[string]any{
					"id":     300,
					"gameId": 432,
					"name":   "Locked Library",
					"slug":   "locked-library",
					"links":  map[string]string{"websiteUrl": "https://www.curseforge.com/minecraft/mc-mods/locked-library"},
				},
			})
		case r.URL.Query().Get("action") == "files" && r.URL.Query().Get("modId") == "400":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{
					{
						"id":           4001,
						"modId":        400,
						"fileName":     "bad-hash-mod.jar",
						"releaseType":  1,
						"downloadUrl":  srv.URL + "/cdn/bad.jar",
						"fileDate":     "2026-12-01T00:00:00Z",
						"hashes":       []map[string]any{{"value": mainHash, "algo": 1}},
						"gameVersions": []string{"1.21.4", "Fabric"},
					},
				},
			})
		case r.URL.Query().Get("action") == "files" && r.URL.Query().Get("modId") == "500":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{
					{
						"id":           5001,
						"modId":        500,
						"fileName":     "no-sha1-mod.jar",
						"releaseType":  1,
						"downloadUrl":  srv.URL + "/cdn/main.jar",
						"fileDate":     "2026-12-01T00:00:00Z",
						"hashes":       []map[string]any{{"value": "0123456789abcdef0123456789abcdef", "algo": 2}}, // MD5 only
						"gameVersions": []string{"1.21.4", "Fabric"},
					},
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	svc := newTestService(srv.URL, srv.URL, func() string { return "" }, srv.Client())
	serverDir := t.TempDir()
	inst := model.ServerInstance{
		ID:        "srv1",
		Dir:       serverDir,
		Type:      model.TypeFabric,
		MCVersion: "1.21.4",
	}

	res, err := svc.InstallByKind(context.Background(), inst, "mods", "100")
	if err != nil {
		t.Fatalf("InstallByKind failed: %v", err)
	}
	if res.FileName != "super-mod-1.0.jar" {
		t.Fatalf("expected super-mod-1.0.jar, got %q", res.FileName)
	}
	if len(res.Dependencies) != 1 || res.Dependencies[0] != "fabric-api-0.110.jar" {
		t.Fatalf("expected auto-installed dep fabric-api-0.110.jar, got %v", res.Dependencies)
	}
	if len(res.ManualDependencies) != 1 || res.ManualDependencies[0].Name != "Locked Library" {
		t.Fatalf("expected manual dependency Locked Library, got %+v", res.ManualDependencies)
	}
	if _, err := os.Stat(filepath.Join(serverDir, "mods", "super-mod-1.0.jar")); err != nil {
		t.Fatalf("main jar missing on disk: %v", err)
	}
	if _, err := os.Stat(filepath.Join(serverDir, "mods", "fabric-api-0.110.jar")); err != nil {
		t.Fatalf("dep jar missing on disk: %v", err)
	}

	// Fail-closed SHA-1 mismatch
	if _, err := svc.InstallByKind(context.Background(), inst, "mods", "400"); err == nil || !strings.Contains(err.Error(), "SHA-1") {
		t.Fatalf("expected SHA-1 mismatch error, got %v", err)
	}
	if _, err := os.Stat(filepath.Join(serverDir, "mods", "bad-hash-mod.jar")); !os.IsNotExist(err) {
		t.Fatalf("corrupted jar should not remain on disk")
	}

	// Fail-closed missing SHA-1
	if _, err := svc.InstallByKind(context.Background(), inst, "mods", "500"); err == nil || !strings.Contains(err.Error(), "SHA-1") {
		t.Fatalf("expected missing SHA-1 error, got %v", err)
	}
}

func TestCurseForgeAllowlistAndThemeExportExcludesAPIKey(t *testing.T) {
	for _, good := range []string{
		"https://edge.forgecdn.net/files/123/456/mod.jar",
		"https://mediafilez.forgecdn.net/files/123/456/mod.jar",
		"https://media.forgecdn.net/avatars/thumbnails/1/2/icon.png",
	} {
		if _, err := safenet.ValidateHTTPSURL(good, append([]string{}, cfDownloadAllowedHosts...)); strings.Contains(good, "edge") || strings.Contains(good, "mediafilez") {
			if err != nil {
				t.Fatalf("expected %s allowed, got %v", good, err)
			}
		} else if _, err := safenet.ValidateHTTPSURL(good, cfIconAllowedHosts); err != nil {
			t.Fatalf("expected icon %s allowed, got %v", good, err)
		}
	}
	if _, err := safenet.ValidateHTTPSURL("https://evil.example.com/mod.jar", cfDownloadAllowedHosts); err == nil {
		t.Fatalf("expected untrusted download host to be rejected")
	}

	settingsFile := filepath.Join(t.TempDir(), "settings.json")
	ss := store.NewSettingsStore(settingsFile)
	s := store.DefaultSettings()
	s.CurseForgeAPIKey = "super-secret-cf-key\r\n"
	saved, err := ss.Save(s)
	if err != nil {
		t.Fatalf("Save failed: %v", err)
	}
	if saved.CurseForgeAPIKey != "super-secret-cf-key" {
		t.Fatalf("expected sanitized API key, got %q", saved.CurseForgeAPIKey)
	}
	exported, err := ss.ExportThemeProfileJSON()
	if err != nil {
		t.Fatalf("ExportThemeProfileJSON failed: %v", err)
	}
	if strings.Contains(string(exported), "super-secret-cf-key") || strings.Contains(strings.ToLower(string(exported)), "curseforge") {
		t.Fatalf("ThemeExportProfile must NOT contain CurseForge API key! Got: %s", string(exported))
	}
}

func TestCurseForgePluginModeRejectsModsAndModLoaderJars(t *testing.T) {
	pluginJar := []byte("fake-bukkit-plugin-bytes")
	pluginHash := sha1Hex(pluginJar)

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/cdn/worldedit-bukkit.jar":
			_, _ = w.Write(pluginJar)
		case r.URL.Query().Get("action") == "search":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{
					{
						"id":      11,
						"gameId":  432,
						"classId": 6, // Mod accidentally returned -> must be dropped
						"name":    "Sodium",
						"slug":    "sodium",
						"latestFiles": []map[string]any{
							{"id": 111, "fileName": "sodium-fabric.jar", "downloadUrl": srv.URL + "/cdn/worldedit-bukkit.jar", "gameVersions": []string{"1.21.4", "Fabric"}},
						},
					},
					{
						"id":      12,
						"gameId":  432,
						"classId": 5,
						"name":    "FakePluginWithOnlyFabricJar",
						"slug":    "fake-fabric",
						"latestFiles": []map[string]any{
							{"id": 121, "fileName": "addon-fabric-1.0.jar", "downloadUrl": srv.URL + "/cdn/worldedit-bukkit.jar", "gameVersions": []string{"1.21.4", "Fabric"}},
						},
					},
					{
						"id":      13,
						"gameId":  432,
						"classId": 5,
						"name":    "WorldEdit for Bukkit",
						"slug":    "worldedit",
						"latestFiles": []map[string]any{
							{"id": 131, "fileName": "worldedit-bukkit-7.4.6.jar", "downloadUrl": srv.URL + "/cdn/worldedit-bukkit.jar", "gameVersions": []string{"26.3", "Bukkit"}},
						},
					},
				},
			})
		case r.URL.Query().Get("action") == "mod" && r.URL.Query().Get("modId") == "11":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": map[string]any{"id": 11, "gameId": 432, "classId": 6, "name": "Sodium"},
			})
		case r.URL.Query().Get("action") == "files" && r.URL.Query().Get("modId") == "11":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{
					{
						"id":           111,
						"modId":        11,
						"fileName":     "sodium-fabric.jar",
						"releaseType":  1,
						"downloadUrl":  srv.URL + "/cdn/worldedit-bukkit.jar",
						"fileDate":     "2026-12-01T00:00:00Z",
						"hashes":       []map[string]any{{"value": pluginHash, "algo": 1}},
						"gameVersions": []string{"26.3", "Fabric"},
					},
				},
			})
		case r.URL.Query().Get("action") == "mod" && r.URL.Query().Get("modId") == "13":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": map[string]any{"id": 13, "gameId": 432, "classId": 5, "name": "WorldEdit for Bukkit"},
			})
		case r.URL.Query().Get("action") == "files" && r.URL.Query().Get("modId") == "13":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{
					{
						"id":           130,
						"modId":        13,
						"fileName":     "worldedit-fabric-7.4.6.jar",
						"releaseType":  1,
						"downloadUrl":  srv.URL + "/cdn/worldedit-bukkit.jar",
						"fileDate":     "2026-12-02T00:00:00Z",
						"hashes":       []map[string]any{{"value": pluginHash, "algo": 1}},
						"gameVersions": []string{"26.3", "Fabric"},
					},
					{
						"id":           131,
						"modId":        13,
						"fileName":     "worldedit-bukkit-7.4.6.jar",
						"releaseType":  1,
						"downloadUrl":  srv.URL + "/cdn/worldedit-bukkit.jar",
						"fileDate":     "2026-12-01T00:00:00Z",
						"hashes":       []map[string]any{{"value": pluginHash, "algo": 1}},
						"gameVersions": []string{"26.3", "Paper"},
					},
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	svc := newTestService(srv.URL, srv.URL, func() string { return "" }, srv.Client())
	inst := model.ServerInstance{Dir: t.TempDir(), Type: model.TypePaperMC, MCVersion: "26.3"}

	hits, err := svc.SearchByKind(context.Background(), inst, "plugins", "", 20)
	if err != nil {
		t.Fatalf("SearchByKind failed: %v", err)
	}
	if len(hits) != 1 || hits[0].ID != "13" {
		t.Fatalf("expected only plugin #13 (WorldEdit for Bukkit), got %+v", hits)
	}

	if _, err := svc.InstallByKind(context.Background(), inst, "plugins", "11"); err == nil || !strings.Contains(err.Error(), "es un mod") {
		t.Fatalf("expected mod classId=6 install on Paper to be rejected, got err=%v", err)
	}

	res, err := svc.InstallByKind(context.Background(), inst, "plugins", "13")
	if err != nil {
		t.Fatalf("InstallByKind plugin #13 failed: %v", err)
	}
	if res.FileName != "worldedit-bukkit-7.4.6.jar" {
		t.Fatalf("expected bukkit jar instead of fabric jar, got %q", res.FileName)
	}
}

func TestFetchRemoteFilesBatchChunkingAndModsBatch(t *testing.T) {
	var fileBatchCalls []int
	var modBatchCalls []int

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("expected POST, got %s", r.Method)
			http.Error(w, "method", http.StatusMethodNotAllowed)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Query().Get("action") {
		case "filesBatch":
			var body struct {
				FileIDs []int `json:"fileIds"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Errorf("decode filesBatch body: %v", err)
			}
			fileBatchCalls = append(fileBatchCalls, len(body.FileIDs))
			items := make([]map[string]any, 0, len(body.FileIDs))
			for _, id := range body.FileIDs {
				items = append(items, map[string]any{
					"id":          id,
					"modId":       id + 1000,
					"fileName":    fmt.Sprintf("mod-%d.jar", id),
					"fileLength":  12345,
					"downloadUrl": "",
				})
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"data": items})
		case "modsBatch":
			var body struct {
				ModIDs []int `json:"modIds"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Errorf("decode modsBatch body: %v", err)
			}
			modBatchCalls = append(modBatchCalls, len(body.ModIDs))
			items := make([]map[string]any, 0, len(body.ModIDs))
			for _, id := range body.ModIDs {
				items = append(items, map[string]any{
					"id":      id,
					"gameId":  432,
					"classId": 6,
					"name":    fmt.Sprintf("Project %d", id),
					"slug":    fmt.Sprintf("project-%d", id),
				})
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"data": items})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	svc := newTestService(srv.URL, srv.URL, func() string { return "" }, srv.Client())
	ids := make([]int, 0, 125)
	for i := 1; i <= 120; i++ {
		ids = append(ids, i)
	}
	ids = append(ids, 1, 2, 3, 4, 5) // duplicates must be deduped

	var chunksDone int
	files, err := svc.FetchRemoteFilesBatch(context.Background(), ids, func(done, total int) {
		chunksDone = done
	})
	if err != nil {
		t.Fatalf("FetchRemoteFilesBatch failed: %v", err)
	}
	if len(files) != 120 || chunksDone != 120 {
		t.Fatalf("expected 120 unique files, got len=%d chunksDone=%d", len(files), chunksDone)
	}
	if len(fileBatchCalls) != 3 || fileBatchCalls[0] != 50 || fileBatchCalls[1] != 50 || fileBatchCalls[2] != 20 {
		t.Fatalf("expected chunk sizes [50 50 20], got %v", fileBatchCalls)
	}
	if files[42].FileLength != 12345 {
		t.Fatalf("expected FileLength=12345, got %d", files[42].FileLength)
	}

	mods, err := svc.FetchRemoteModsBatch(context.Background(), []int{101, 102, 101})
	if err != nil {
		t.Fatalf("FetchRemoteModsBatch failed: %v", err)
	}
	if len(modBatchCalls) != 1 || modBatchCalls[0] != 2 || mods[101].Name != "Project 101" {
		t.Fatalf("unexpected modsBatch result: calls=%v mods=%+v", modBatchCalls, mods)
	}
}

func TestFetchJSONRespectsRetryAfterOver10s(t *testing.T) {
	if d, ok := parseRetryAfter("60", 65); !ok || d != 60*time.Second {
		t.Fatalf("expected parseRetryAfter(60,65)=60s, got %v ok=%v", d, ok)
	}
	if d, ok := parseRetryAfter("120", 65); !ok || d != 65*time.Second {
		t.Fatalf("expected parseRetryAfter(120,65) capped at 65s, got %v ok=%v", d, ok)
	}
	if _, ok := parseRetryAfter("abc", 65); ok {
		t.Fatal("expected invalid Retry-After to return ok=false")
	}

	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := atomic.AddInt32(&calls, 1)
		if n == 1 {
			w.Header().Set("Retry-After", "1")
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"error":"rate limit"}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":{"id":10,"gameId":432,"classId":6,"name":"OK Mod"}}`))
	}))
	defer srv.Close()

	svc := newTestService(srv.URL, srv.URL, func() string { return "" }, srv.Client())
	start := time.Now()
	rm, err := svc.FetchRemoteMod(context.Background(), "10")
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("FetchRemoteMod after 429 failed: %v", err)
	}
	if rm.Name != "OK Mod" || atomic.LoadInt32(&calls) != 2 {
		t.Fatalf("expected 2 calls and 'OK Mod', got calls=%d rm=%+v", calls, rm)
	}
	if elapsed < 900*time.Millisecond {
		t.Fatalf("expected client to wait for Retry-After=1s, elapsed=%v", elapsed)
	}
}

func TestDownloadVerifiedArchiveLargeCapAndProgress(t *testing.T) {
	payload := []byte(strings.Repeat("CraftDeckServerPackData!", 4096)) // ~98 KB
	hash := sha1Hex(payload)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", fmt.Sprintf("%d", len(payload)))
		_, _ = w.Write(payload)
	}))
	defer srv.Close()

	svc := newTestService(srv.URL, srv.URL, func() string { return "" }, srv.Client())
	dest := filepath.Join(t.TempDir(), "serverpack.zip")

	var lastDL, lastTotal int64
	var callbacks int32
	if err := svc.DownloadVerifiedArchive(context.Background(), srv.URL+"/sp.zip", dest, hash, 1024*1024, func(dl, tot int64) {
		atomic.AddInt32(&callbacks, 1)
		lastDL = dl
		lastTotal = tot
	}); err != nil {
		t.Fatalf("DownloadVerifiedArchive failed: %v", err)
	}
	if callbacks == 0 || lastDL != int64(len(payload)) || lastTotal != int64(len(payload)) {
		t.Fatalf("unexpected progress: callbacks=%d dl=%d total=%d want=%d", callbacks, lastDL, lastTotal, len(payload))
	}

	// Enforce custom maxBytes cap
	dest2 := filepath.Join(t.TempDir(), "too-big.zip")
	if err := svc.DownloadVerifiedArchive(context.Background(), srv.URL+"/sp.zip", dest2, hash, 1024, nil); err == nil {
		t.Fatal("expected DownloadVerifiedArchive to fail when exceeding maxBytes cap")
	}
	if _, err := os.Stat(dest2); !os.IsNotExist(err) {
		t.Fatal("oversized archive must not remain on disk")
	}
}
