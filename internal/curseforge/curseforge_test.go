package curseforge

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"minecraft-server-manager/internal/model"
	"minecraft-server-manager/internal/safenet"
	"minecraft-server-manager/internal/store"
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
