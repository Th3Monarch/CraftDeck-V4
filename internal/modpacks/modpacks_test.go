package modpacks

import (
	"archive/zip"
	"context"
	"crypto/sha1"
	"crypto/sha512"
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

	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/curseforge"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/downloader"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/model"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/modrinth"
)

func buildTestZip(t *testing.T, path string, entries map[string][]byte) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	for name, data := range entries {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	_ = f.Close()
}

func sha512Hex(data []byte) string {
	s := sha512.Sum512(data)
	return hex.EncodeToString(s[:])
}

func sha1Hex(data []byte) string {
	s := sha1.Sum(data)
	return hex.EncodeToString(s[:])
}

func TestInspectAndApplyLocalMRPackWithBackupAndEnvFilter(t *testing.T) {
	srvMod := []byte("fake-fabric-server-mod")
	clientMod := []byte("fake-iris-client-only")
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/srv.jar":
			_, _ = w.Write(srvMod)
		case "/client.jar":
			_, _ = w.Write(clientMod)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	mrIndex, _ := json.Marshal(map[string]any{
		"formatVersion": 1,
		"game":          "minecraft",
		"versionId":     "1.0.0",
		"name":          "Test Fabric Pack",
		"summary":       "Lightweight server pack",
		"dependencies": map[string]string{
			"minecraft":     "1.21.4",
			"fabric-loader": "0.16.9",
		},
		"files": []map[string]any{
			{
				"path":      "mods/lithium.jar",
				"hashes":    map[string]string{"sha512": sha512Hex(srvMod)},
				"env":       map[string]string{"client": "required", "server": "required"},
				"downloads": []string{srv.URL + "/srv.jar"},
			},
			{
				"path":      "mods/iris-client.jar",
				"hashes":    map[string]string{"sha512": sha512Hex(clientMod)},
				"env":       map[string]string{"client": "required", "server": "unsupported"},
				"downloads": []string{srv.URL + "/client.jar"},
			},
		},
	})

	mrpackPath := filepath.Join(t.TempDir(), "pack.mrpack")
	buildTestZip(t, mrpackPath, map[string][]byte{
		"modrinth.index.json":             mrIndex,
		"overrides/config/pack.toml":      []byte("mode=1\n"),
		"server-overrides/config/srv.cfg": []byte("server=true\n"),
		"overrides/server.properties":     []byte("server-port=9999\n"),
	})

	svc := &Service{
		modrinth:      modrinth.NewService(),
		curseforge:    curseforge.NewService(nil),
		downloader:    downloader.NewService(),
		client:        srv.Client(),
		testSkipHosts: true,
	}

	meta, err := svc.InspectLocal(mrpackPath)
	if err != nil {
		t.Fatalf("InspectLocal failed: %v", err)
	}
	if meta.ServerType != model.TypeFabric || meta.MCVersion != "1.21.4" || meta.ModCount != 1 {
		t.Fatalf("unexpected mrpack meta: %+v", meta)
	}

	// Setup existing matching server with world/ and stale mod + existing server.properties
	srvDir := t.TempDir()
	_ = os.MkdirAll(filepath.Join(srvDir, "world", "region"), 0o755)
	_ = os.WriteFile(filepath.Join(srvDir, "world", "level.dat"), []byte("world"), 0o644)
	_ = os.MkdirAll(filepath.Join(srvDir, "mods"), 0o755)
	_ = os.WriteFile(filepath.Join(srvDir, "mods", "old-mod.jar"), []byte("old"), 0o644)
	_ = os.WriteFile(filepath.Join(srvDir, "server.properties"), []byte("server-port=25565\n"), 0o644)

	// Version/loader mismatch must be rejected
	mismatchInst := model.ServerInstance{Dir: srvDir, Type: model.TypeNeoForge, MCVersion: "1.21.4"}
	if _, err := svc.ApplyToExistingServer(context.Background(), mismatchInst, "local", "", mrpackPath, false, nil); err == nil {
		t.Fatal("expected loader mismatch to be rejected")
	}

	// Matching Fabric 1.21.4 server succeeds, creates backup, replaces mods, skips client-only mod, preserves server.properties
	goodInst := model.ServerInstance{Dir: srvDir, Type: model.TypeFabric, MCVersion: "1.21.4"}
	res, err := svc.ApplyToExistingServer(context.Background(), goodInst, "local", "", mrpackPath, false, nil)
	if err != nil {
		t.Fatalf("ApplyToExistingServer failed: %v", err)
	}
	if res.BackupFile == "" || !strings.HasSuffix(res.BackupFile, ".zip") {
		t.Fatalf("expected preventive backup file, got %q", res.BackupFile)
	}
	if res.InstalledFiles != 1 {
		t.Fatalf("expected 1 server mod installed (skipping unsupported client mod), got %d", res.InstalledFiles)
	}
	if _, err := os.Stat(filepath.Join(srvDir, "mods", "old-mod.jar")); !os.IsNotExist(err) {
		t.Fatal("expected previous mods to be replaced")
	}
	if _, err := os.Stat(filepath.Join(srvDir, "mods", "lithium.jar")); err != nil {
		t.Fatalf("expected lithium.jar installed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(srvDir, "mods", "iris-client.jar")); !os.IsNotExist(err) {
		t.Fatal("client-only mod must be skipped")
	}
	if raw, _ := os.ReadFile(filepath.Join(srvDir, "server.properties")); !strings.Contains(string(raw), "25565") {
		t.Fatalf("existing server.properties should be preserved, got %q", string(raw))
	}
	if _, err := os.Stat(filepath.Join(srvDir, "config", "srv.cfg")); err != nil {
		t.Fatalf("expected server-overrides/config/srv.cfg extracted: %v", err)
	}
}

func TestSecurityRejectsZipSlipAndBlockedExecutables(t *testing.T) {
	badZip := filepath.Join(t.TempDir(), "evil.mrpack")
	idx, _ := json.Marshal(map[string]any{
		"formatVersion": 1,
		"name":          "Evil",
		"dependencies":  map[string]string{"minecraft": "1.21.4", "fabric-loader": "0.16.9"},
	})
	buildTestZip(t, badZip, map[string][]byte{
		"modrinth.index.json":     idx,
		"overrides/../escape.txt": []byte("evil"),
	})
	zr, err := zip.OpenReader(badZip)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	if _, err := extractArchiveEntries(&zr.Reader, t.TempDir(), []string{"overrides/"}, false); err == nil {
		t.Fatal("expected zip-slip path to fail")
	}

	if _, err := resolveSafeChildPath(t.TempDir(), "mods/payload.bat"); err == nil {
		t.Fatal("expected .bat script inside modpack to be blocked")
	}
}

func TestCurseForgeManifestManualFallbackAndServerPackPriority(t *testing.T) {
	allowedJar := []byte("allowed-cf-mod")
	allowedHash := sha1Hex(allowedJar)
	serverPackJar := []byte("server-pack-mod")

	serverPackZip := filepath.Join(t.TempDir(), "sp.zip")
	buildTestZip(t, serverPackZip, map[string][]byte{
		"ServerFiles/mods/sp-mod.jar": serverPackJar,
		"ServerFiles/config/sp.toml":  []byte("ok=true\n"),
	})
	spBytes, _ := os.ReadFile(serverPackZip)
	spHash := sha1Hex(spBytes)

	manifestBytes, _ := json.Marshal(map[string]any{
		"minecraft": map[string]any{
			"version":    "1.20.1",
			"modLoaders": []map[string]any{{"id": "forge-47.2.0", "primary": true}},
		},
		"name":      "CF Pack",
		"version":   "2.0",
		"overrides": "overrides",
		"files": []map[string]any{
			{"projectId": 1001, "fileId": 2001, "required": true},
			{"projectId": 1002, "fileId": 2002, "required": true}, // blocked author download
		},
	})
	cfZipPath := filepath.Join(t.TempDir(), "cf.zip")
	buildTestZip(t, cfZipPath, map[string][]byte{
		"manifest.json":            manifestBytes,
		"overrides/config/cf.toml": []byte("cf=1\n"),
	})
	cfBytes, _ := os.ReadFile(cfZipPath)
	cfHash := sha1Hex(cfBytes)

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		act := r.URL.Query().Get("action")
		switch {
		case r.URL.Path == "/cdn/allowed.jar":
			_, _ = w.Write(allowedJar)
		case r.URL.Path == "/cdn/cf.zip":
			_, _ = w.Write(cfBytes)
		case r.URL.Path == "/cdn/sp.zip":
			_, _ = w.Write(spBytes)
		case act == "mod" && r.URL.Query().Get("modId") == "900": // manifest-only pack
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": map[string]any{
					"id": 900, "gameId": 432, "classId": 4471, "name": "Manifest Pack", "slug": "manifest-pack",
					"latestFiles": []map[string]any{
						{"id": 901, "fileName": "manifest-pack.zip", "releaseType": 1, "downloadUrl": srv.URL + "/cdn/cf.zip", "gameVersions": []string{"1.20.1", "Forge"}, "hashes": []map[string]any{{"value": cfHash, "algo": 1}}},
					},
				},
			})
		case act == "mod" && r.URL.Query().Get("modId") == "950": // pack with ServerPackFileID
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": map[string]any{
					"id": 950, "gameId": 432, "classId": 4471, "name": "Official SP Pack", "slug": "sp-pack",
					"latestFiles": []map[string]any{
						{"id": 951, "fileName": "client.zip", "serverPackFileId": 952, "releaseType": 1, "downloadUrl": srv.URL + "/cdn/cf.zip", "gameVersions": []string{"1.20.1", "Forge"}, "hashes": []map[string]any{{"value": cfHash, "algo": 1}}},
					},
				},
			})
		case act == "file" && r.URL.Query().Get("modId") == "950" && r.URL.Query().Get("fileId") == "952":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": map[string]any{
					"id": 952, "modId": 950, "fileName": "ServerFiles.zip", "isServerPack": true,
					"downloadUrl": srv.URL + "/cdn/sp.zip",
					"hashes":      []map[string]any{{"value": spHash, "algo": 1}},
				},
			})
		case act == "file" && r.URL.Query().Get("modId") == "1001" && r.URL.Query().Get("fileId") == "2001":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": map[string]any{
					"id": 2001, "modId": 1001, "fileName": "jei.jar",
					"downloadUrl": srv.URL + "/cdn/allowed.jar",
					"hashes":      []map[string]any{{"value": allowedHash, "algo": 1}},
				},
			})
		case act == "file" && r.URL.Query().Get("modId") == "1002" && r.URL.Query().Get("fileId") == "2002":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": map[string]any{"id": 2002, "modId": 1002, "fileName": "blocked.jar", "downloadUrl": ""},
			})
		case act == "mod" && r.URL.Query().Get("modId") == "1002":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": map[string]any{"id": 1002, "gameId": 432, "classId": 6, "name": "Blocked Mod", "slug": "blocked-mod"},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	cfSvc := curseforge.NewTestClient(srv.URL, srv.Client())
	svc := &Service{
		modrinth:      modrinth.NewService(),
		curseforge:    cfSvc,
		downloader:    downloader.NewService(),
		client:        srv.Client(),
		testSkipHosts: true,
	}

	// 1) Manifest fallback installs allowed mods and reports blocked mod cleanly
	dir1 := t.TempDir()
	res1, err := svc.ApplyToExistingServer(context.Background(), model.ServerInstance{Dir: dir1, Type: model.TypeForge, MCVersion: "1.20.1"}, "curseforge", "900", "", false, nil)
	if err != nil {
		t.Fatalf("manifest ApplyToExistingServer failed: %v", err)
	}
	if res1.InstalledFiles != 1 || len(res1.ManualMods) != 1 || res1.ManualMods[0].Name != "Blocked Mod" {
		t.Fatalf("expected 1 installed mod + 1 manual mod, got %+v", res1)
	}
	if _, err := os.Stat(filepath.Join(dir1, "mods", "jei.jar")); err != nil {
		t.Fatalf("expected jei.jar installed: %v", err)
	}

	// 2) ServerPackFileID takes priority and strips single wrapper folder cleanly
	dir2 := t.TempDir()
	res2, err := svc.ApplyToExistingServer(context.Background(), model.ServerInstance{Dir: dir2, Type: model.TypeForge, MCVersion: "1.20.1"}, "curseforge", "950", "", false, nil)
	if err != nil {
		t.Fatalf("server pack ApplyToExistingServer failed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir2, "mods", "sp-mod.jar")); err != nil {
		t.Fatalf("expected ServerPack mod sp-mod.jar in mods/: %v", err)
	}
	if res2.InstalledFiles != 2 {
		t.Fatalf("expected 2 server pack files extracted, got %d", res2.InstalledFiles)
	}
}

func TestSearchModpacksPassesQueryToModrinthAndCurseForge(t *testing.T) {
	var mrCalls []string
	mrSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/search" {
			http.NotFound(w, r)
			return
		}
		q := r.URL.Query()
		mrCalls = append(mrCalls, r.URL.RawQuery)
		queryText := q.Get("query")
		facets := q.Get("facets")

		w.Header().Set("Content-Type", "application/json")
		if strings.Contains(facets, "server_side") {
			t.Errorf("unexpected server_side facet in modpack search: %s", facets)
		}
		if queryText != "" {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"hits": []map[string]any{
					{"project_id": "mr-1", "slug": "matched-pack", "title": "Matched: " + queryText, "downloads": 1200},
				},
			})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"hits": []map[string]any{
				{"project_id": "mr-pop", "slug": "popular-pack", "title": "Popular Pack", "downloads": 99999},
			},
		})
	}))
	defer mrSrv.Close()

	var cfCalls []string
	cfSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		cfCalls = append(cfCalls, r.URL.RawQuery)
		w.Header().Set("Content-Type", "application/json")
		sf := q.Get("searchFilter")
		title := "Popular CF Pack"
		if sf != "" {
			title = "Found CF: " + sf
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": []map[string]any{
				{"id": 42, "gameId": 432, "classId": 4471, "name": title, "slug": "cf-pack", "downloadCount": 5000},
			},
		})
	}))
	defer cfSrv.Close()

	svc := &Service{
		modrinth:      modrinth.NewTestService(mrSrv.URL, mrSrv.Client()),
		curseforge:    curseforge.NewTestClient(cfSrv.URL, cfSrv.Client()),
		downloader:    downloader.NewService(),
		client:        mrSrv.Client(),
		testSkipHosts: true,
	}

	// 1) Modrinth empty query uses index=downloads and omits query
	resEmptyMR, err := svc.SearchModpacks(context.Background(), "modrinth", "", "", "", 10)
	if err != nil || len(resEmptyMR) != 1 || resEmptyMR[0].Title != "Popular Pack" {
		t.Fatalf("unexpected modrinth empty query result: %+v err=%v", resEmptyMR, err)
	}
	if !strings.Contains(mrCalls[0], "index=downloads") || strings.Contains(mrCalls[0], "query=") {
		t.Fatalf("expected empty Modrinth query to send index=downloads without query param, got %q", mrCalls[0])
	}

	// 2) Modrinth text query sends query=<term> without index=downloads
	resQueryMR, err := svc.SearchModpacks(context.Background(), "modrinth", "better mc", "fabric", "1.20.1", 10)
	if err != nil || len(resQueryMR) != 1 || resQueryMR[0].Title != "Matched: better mc" {
		t.Fatalf("unexpected modrinth text query result: %+v err=%v", resQueryMR, err)
	}
	if !strings.Contains(mrCalls[1], "query=better+mc") || strings.Contains(mrCalls[1], "index=downloads") {
		t.Fatalf("expected Modrinth query=better+mc without index=downloads, got %q", mrCalls[1])
	}

	// 3) Unknown/hybrid loader token like "arclight" is ignored instead of causing 0 hits
	resHybridMR, err := svc.SearchModpacks(context.Background(), "modrinth", "create", "arclight", "1.21.1", 10)
	if err != nil || len(resHybridMR) != 1 {
		t.Fatalf("expected valid result when hybrid loader token ignored, got %+v err=%v", resHybridMR, err)
	}
	if strings.Contains(mrCalls[2], "arclight") {
		t.Fatalf("expected unsupported loader token arclight to be omitted, got %q", mrCalls[2])
	}

	// 4) CurseForge empty query sends classId=4471&sortField=2 without searchFilter
	resEmptyCF, err := svc.SearchModpacks(context.Background(), "curseforge", "", "", "", 10)
	if err != nil || len(resEmptyCF) != 1 || resEmptyCF[0].Title != "Popular CF Pack" {
		t.Fatalf("unexpected curseforge empty query result: %+v err=%v", resEmptyCF, err)
	}
	if !strings.Contains(cfCalls[0], "classId=4471") || !strings.Contains(cfCalls[0], "sortField=2") || strings.Contains(cfCalls[0], "searchFilter=") {
		t.Fatalf("expected empty CurseForge query to use classId=4471&sortField=2 without searchFilter, got %q", cfCalls[0])
	}

	// 5) CurseForge text query sends classId=4471&searchFilter=rlcraft&sortField=6
	resQueryCF, err := svc.SearchModpacks(context.Background(), "curseforge", "rlcraft", "forge", "1.12.2", 10)
	if err != nil || len(resQueryCF) != 1 || resQueryCF[0].Title != "Found CF: rlcraft" {
		t.Fatalf("unexpected curseforge text query result: %+v err=%v", resQueryCF, err)
	}
	if !strings.Contains(cfCalls[1], "classId=4471") || !strings.Contains(cfCalls[1], "searchFilter=rlcraft") || !strings.Contains(cfCalls[1], "sortField=6") {
		t.Fatalf("expected CurseForge text query to use searchFilter=rlcraft&sortField=6, got %q", cfCalls[1])
	}
}

func TestInspectRemoteForSelectsMatchingLoaderAndVersion(t *testing.T) {
	mrSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/project/multi-pack":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": "multi-pack", "slug": "multi-pack", "title": "Multi Pack",
			})
		case "/project/multi-pack/version":
			loadersParam := r.URL.Query().Get("loaders")
			versParam := r.URL.Query().Get("game_versions")
			if strings.Contains(loadersParam, `"forge"`) && strings.Contains(versParam, `"26.3"`) {
				_ = json.NewEncoder(w).Encode([]map[string]any{
					{
						"id":             "v-forge-263",
						"version_number": "1.0-forge-26.3",
						"game_versions":  []string{"26.3"},
						"loaders":        []string{"forge"},
					},
				})
				return
			}
			// Unfiltered default returns a different loader & newer MC version first
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{
					"id":             "v-fabric-264",
					"version_number": "2.0-fabric-26.4",
					"game_versions":  []string{"26.4"},
					"loaders":        []string{"fabric"},
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer mrSrv.Close()

	svc := &Service{
		modrinth:      modrinth.NewTestService(mrSrv.URL, mrSrv.Client()),
		curseforge:    curseforge.NewTestClient(mrSrv.URL, mrSrv.Client()),
		downloader:    downloader.NewService(),
		client:        mrSrv.Client(),
		testSkipHosts: true,
	}

	meta, err := svc.InspectRemoteFor(context.Background(), "modrinth", "multi-pack", "forge", "26.3")
	if err != nil {
		t.Fatalf("InspectRemoteFor failed: %v", err)
	}
	if meta.ServerType != model.TypeForge || meta.MCVersion != "26.3" || meta.Version != "1.0-forge-26.3" {
		t.Fatalf("expected forge 26.3 version, got %+v", meta)
	}
}

func TestSearchModpacksSplitsCamelCaseQueries(t *testing.T) {
	var mrQueries []string
	mrSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query().Get("query")
		mrQueries = append(mrQueries, q)
		w.Header().Set("Content-Type", "application/json")
		switch q {
		case "BetterMC":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"hits": []map[string]any{
					{"project_id": "clone-1", "slug": "bettermc-clone", "title": "BetterMC", "downloads": 150},
				},
			})
		case "Better MC":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"hits": []map[string]any{
					{"project_id": "official-1", "slug": "better-mc", "title": "Better MC [FABRIC]", "downloads": 2500000},
					{"project_id": "clone-1", "slug": "bettermc-clone", "title": "BetterMC", "downloads": 150},
				},
			})
		default:
			_ = json.NewEncoder(w).Encode(map[string]any{
				"hits": []map[string]any{
					{"project_id": "rl-1", "slug": "rlfabric", "title": "RLFabric", "downloads": 10000},
				},
			})
		}
	}))
	defer mrSrv.Close()

	var cfQueries []string
	cfSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sf := r.URL.Query().Get("searchFilter")
		cfQueries = append(cfQueries, sf)
		w.Header().Set("Content-Type", "application/json")
		switch sf {
		case "BetterMC":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{
					{"id": 10, "gameId": 432, "classId": 4471, "name": "BMC - BetterMC", "slug": "bmc", "downloadCount": 500},
				},
			})
		case "Better MC":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{
					{"id": 20, "gameId": 432, "classId": 4471, "name": "Better MC [FORGE] BMC4", "slug": "better-mc-bmc4", "downloadCount": 5000000},
					{"id": 10, "gameId": 432, "classId": 4471, "name": "BMC - BetterMC", "slug": "bmc", "downloadCount": 500},
				},
			})
		default:
			_ = json.NewEncoder(w).Encode(map[string]any{"data": []any{}})
		}
	}))
	defer cfSrv.Close()

	svc := &Service{
		modrinth:      modrinth.NewTestService(mrSrv.URL, mrSrv.Client()),
		curseforge:    curseforge.NewTestClient(cfSrv.URL, cfSrv.Client()),
		downloader:    downloader.NewService(),
		client:        mrSrv.Client(),
		testSkipHosts: true,
	}

	mrRes, err := svc.SearchModpacks(context.Background(), "modrinth", "BetterMC", "", "", 10)
	if err != nil {
		t.Fatalf("Modrinth BetterMC search failed: %v", err)
	}
	if len(mrQueries) != 2 || mrQueries[0] != "BetterMC" || mrQueries[1] != "Better MC" {
		t.Fatalf("expected [BetterMC, Better MC] Modrinth queries, got %v", mrQueries)
	}
	if len(mrRes) != 2 || mrRes[0].Title != "Better MC [FABRIC]" {
		t.Fatalf("expected deduplicated official Better MC ranked first, got %+v", mrRes)
	}

	cfRes, err := svc.SearchModpacks(context.Background(), "curseforge", "BetterMC", "", "", 10)
	if err != nil {
		t.Fatalf("CurseForge BetterMC search failed: %v", err)
	}
	if len(cfQueries) != 2 || cfQueries[0] != "BetterMC" || cfQueries[1] != "Better MC" {
		t.Fatalf("expected [BetterMC, Better MC] CurseForge queries, got %v", cfQueries)
	}
	if len(cfRes) != 2 || cfRes[0].Title != "Better MC [FORGE] BMC4" {
		t.Fatalf("expected deduplicated official Better MC [FORGE] BMC4 ranked first, got %+v", cfRes)
	}

	// Non-camelCase query like "RLCraft" should not issue an extra split request
	mrQueries = nil
	if _, err := svc.SearchModpacks(context.Background(), "modrinth", "RLCraft", "", "", 10); err != nil {
		t.Fatalf("Modrinth RLCraft search failed: %v", err)
	}
	if len(mrQueries) != 1 || mrQueries[0] != "RLCraft" {
		t.Fatalf("expected single RLCraft query without split, got %v", mrQueries)
	}
}

func TestSearchModpacksPagePagination(t *testing.T) {
	mrSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		off := r.URL.Query().Get("offset")
		w.Header().Set("Content-Type", "application/json")
		if off == "24" {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"total_hits": 26,
				"hits": []map[string]any{
					{"project_id": "mr-25", "slug": "pack-25", "title": "Pack 25", "downloads": 200},
					{"project_id": "mr-26", "slug": "pack-26", "title": "Pack 26", "downloads": 100},
				},
			})
			return
		}
		hits := make([]map[string]any, 0, 24)
		for i := 0; i < 24; i++ {
			hits = append(hits, map[string]any{
				"project_id": fmt.Sprintf("mr-%d", i),
				"slug":       fmt.Sprintf("pack-%d", i),
				"title":      fmt.Sprintf("Pack %d", i),
				"downloads":  1000 - i,
			})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"total_hits": 26, "hits": hits})
	}))
	defer mrSrv.Close()

	cfSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		idx := r.URL.Query().Get("index")
		w.Header().Set("Content-Type", "application/json")
		if idx == "24" {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"pagination": map[string]any{"index": 24, "pageSize": 24, "resultCount": 2, "totalCount": 50},
				"data": []map[string]any{
					{"id": 25, "gameId": 432, "classId": 4471, "name": "CF Pack 25", "slug": "cf-25"},
					{"id": 26, "gameId": 432, "classId": 4471, "name": "CF Pack 26", "slug": "cf-26"},
				},
			})
			return
		}
		items := make([]map[string]any, 0, 24)
		for i := 0; i < 24; i++ {
			items = append(items, map[string]any{"id": i + 1, "gameId": 432, "classId": 4471, "name": fmt.Sprintf("CF Pack %d", i), "slug": fmt.Sprintf("cf-%d", i)})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"pagination": map[string]any{"index": 0, "pageSize": 24, "resultCount": 24, "totalCount": 50},
			"data":       items,
		})
	}))
	defer cfSrv.Close()

	svc := &Service{
		modrinth:      modrinth.NewTestService(mrSrv.URL, mrSrv.Client()),
		curseforge:    curseforge.NewTestClient(cfSrv.URL, cfSrv.Client()),
		downloader:    downloader.NewService(),
		client:        mrSrv.Client(),
		testSkipHosts: true,
	}

	p1, err := svc.SearchModpacksPage(context.Background(), "modrinth", "", "", "", 24, 0)
	if err != nil || len(p1.Items) != 24 || p1.Total != 26 || !p1.HasMore {
		t.Fatalf("unexpected modrinth page 1: len=%d total=%d hasMore=%v err=%v", len(p1.Items), p1.Total, p1.HasMore, err)
	}
	p2, err := svc.SearchModpacksPage(context.Background(), "modrinth", "", "", "", 24, 24)
	if err != nil || len(p2.Items) != 2 || p2.Total != 26 || p2.HasMore {
		t.Fatalf("unexpected modrinth page 2: len=%d total=%d hasMore=%v err=%v", len(p2.Items), p2.Total, p2.HasMore, err)
	}

	c1, err := svc.SearchModpacksPage(context.Background(), "curseforge", "", "forge", "1.21.1", 24, 0)
	if err != nil || len(c1.Items) != 24 || c1.Total != 50 || !c1.HasMore {
		t.Fatalf("unexpected curseforge page 1: len=%d total=%d hasMore=%v err=%v", len(c1.Items), c1.Total, c1.HasMore, err)
	}
	c2, err := svc.SearchModpacksPage(context.Background(), "curseforge", "", "forge", "1.21.1", 24, 24)
	if err != nil || len(c2.Items) != 2 || c2.Total != 50 || c2.HasMore {
		t.Fatalf("unexpected curseforge page 2: len=%d total=%d hasMore=%v err=%v", len(c2.Items), c2.Total, c2.HasMore, err)
	}
}

func TestModrinthMultiVersionSelectionAndFallbackPreservesMCVersion(t *testing.T) {
	// Build two tiny valid .mrpack archives: 26.4 (newest) and 1.20.1 (older)
	tmp := t.TempDir()
	idx264, _ := json.Marshal(map[string]any{
		"formatVersion": 1,
		"game":          "minecraft",
		"versionId":     "2.0-26.4",
		"name":          "CrossVer Pack",
		"dependencies":  map[string]string{"minecraft": "26.4", "fabric-loader": "0.16.0"},
		"files":         []any{},
	})
	mr264Path := filepath.Join(tmp, "pack-26.4.mrpack")
	buildTestZip(t, mr264Path, map[string][]byte{"modrinth.index.json": idx264})
	mr264Bytes, _ := os.ReadFile(mr264Path)

	idx1201, _ := json.Marshal(map[string]any{
		"formatVersion": 1,
		"game":          "minecraft",
		"versionId":     "1.0-1.20.1",
		"name":          "CrossVer Pack",
		"dependencies":  map[string]string{"minecraft": "1.20.1", "forge": "47.2.0"},
		"files":         []any{},
	})
	mr1201Path := filepath.Join(tmp, "pack-1.20.1.mrpack")
	buildTestZip(t, mr1201Path, map[string][]byte{"modrinth.index.json": idx1201})
	mr1201Bytes, _ := os.ReadFile(mr1201Path)

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/files/264.mrpack":
			_, _ = w.Write(mr264Bytes)
		case "/files/1201.mrpack":
			_, _ = w.Write(mr1201Bytes)
		case "/project/cross-pack":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "cross-pack", "slug": "cross-pack", "title": "CrossVer Pack"})
		case "/project/cross-pack/version":
			w.Header().Set("Content-Type", "application/json")
			loaders := r.URL.Query().Get("loaders")
			gvs := r.URL.Query().Get("game_versions")
			v264 := map[string]any{
				"id":             "v-264",
				"version_number": "2.0-26.4",
				"game_versions":  []string{"26.4"},
				"loaders":        []string{"fabric"},
				"files": []map[string]any{
					{"url": srv.URL + "/files/264.mrpack", "filename": "pack-26.4.mrpack", "hashes": map[string]string{"sha512": sha512Hex(mr264Bytes)}},
				},
			}
			v1201 := map[string]any{
				"id":             "v-1201",
				"version_number": "1.0-1.20.1",
				"game_versions":  []string{"1.20.1"},
				"loaders":        []string{"forge"},
				"files": []map[string]any{
					{"url": srv.URL + "/files/1201.mrpack", "filename": "pack-1.20.1.mrpack", "hashes": map[string]string{"sha512": sha512Hex(mr1201Bytes)}},
				},
			}
			if loaders != "" && gvs != "" {
				// Simulate neoforge+1.20.1 returning empty
				_ = json.NewEncoder(w).Encode([]any{})
				return
			}
			if gvs != "" && strings.Contains(gvs, `"1.20.1"`) {
				_ = json.NewEncoder(w).Encode([]any{v1201})
				return
			}
			_ = json.NewEncoder(w).Encode([]any{v264, v1201})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	svc := &Service{
		modrinth:      modrinth.NewTestService(srv.URL, srv.Client()),
		curseforge:    curseforge.NewTestClient(srv.URL, srv.Client()),
		downloader:    downloader.NewService(),
		client:        srv.Client(),
		testSkipHosts: true,
	}

	// 1. Filtering neoforge+1.20.1 must fall back to forge+1.20.1 (NOT jump to fabric+26.4)
	meta, err := svc.InspectRemoteFor(context.Background(), "modrinth", "cross-pack", "neoforge", "1.20.1")
	if err != nil {
		t.Fatalf("InspectRemoteFor failed: %v", err)
	}
	if meta.MCVersion != "1.20.1" || meta.ServerType != model.TypeForge || meta.VersionID != "v-1201" {
		t.Fatalf("expected fallback to forge 1.20.1 (v-1201), got %+v", meta)
	}
	if len(meta.AvailableVersions) != 2 {
		t.Fatalf("expected 2 available versions (1.20.1 + 26.4), got %+v", meta.AvailableVersions)
	}

	// 2. Resolving with explicit versionID must download 1.20.1 even when targetLoader/targetMCVersion are empty
	resolveTmp := t.TempDir()
	pkg, err := svc.resolvePackage(context.Background(), "modrinth", "cross-pack", "v-1201", "", "", "", resolveTmp, nil)
	if err != nil {
		t.Fatalf("resolvePackage with explicit versionID failed: %v", err)
	}
	if pkg.meta.MCVersion != "1.20.1" || pkg.meta.ServerType != model.TypeForge {
		t.Fatalf("expected resolved 1.20.1 forge package, got %+v", pkg.meta)
	}
}

func TestCurseForgeMultiVersionSelectionAndExplicitVersionID(t *testing.T) {
	tmp := t.TempDir()
	mf1201, _ := json.Marshal(map[string]any{
		"name":      "CF Cross Pack",
		"version":   "1.0-1.20.1",
		"minecraft": map[string]any{"version": "1.20.1", "modLoaders": []map[string]any{{"id": "forge-47.2.0", "primary": true}}},
		"files":     []any{},
	})
	z1201Path := filepath.Join(tmp, "cf-1201.zip")
	buildTestZip(t, z1201Path, map[string][]byte{"manifest.json": mf1201})
	z1201Bytes, _ := os.ReadFile(z1201Path)

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		act := r.URL.Query().Get("action")
		switch {
		case r.URL.Path == "/files/cf-1201.zip":
			_, _ = w.Write(z1201Bytes)
		case act == "mod" && r.URL.Query().Get("modId") == "999":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": map[string]any{
					"id": 999, "gameId": 432, "classId": 4471, "name": "CF Cross Pack", "slug": "cf-cross",
					"latestFiles": []map[string]any{
						{"id": 2002, "modId": 999, "fileName": "pack-26.4.zip", "fileDate": "2026-12-01T00:00:00Z", "gameVersions": []string{"26.4", "Fabric"}},
					},
				},
			})
		case act == "files" && r.URL.Query().Get("modId") == "999":
			w.Header().Set("Content-Type", "application/json")
			gv := r.URL.Query().Get("gameVersion")
			f264 := map[string]any{"id": 2002, "modId": 999, "fileName": "pack-26.4.zip", "fileDate": "2026-12-01T00:00:00Z", "gameVersions": []string{"26.4", "Fabric"}, "releaseType": 1}
			f1201 := map[string]any{"id": 1001, "modId": 999, "fileName": "pack-1.20.1.zip", "fileDate": "2025-05-01T00:00:00Z", "gameVersions": []string{"1.20.1", "Forge"}, "releaseType": 1, "downloadUrl": srv.URL + "/files/cf-1201.zip", "hashes": []map[string]any{{"algo": 1, "value": sha1Hex(z1201Bytes)}}}
			if gv == "1.20.1" {
				_ = json.NewEncoder(w).Encode(map[string]any{"data": []any{f1201}})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"data": []any{f264, f1201}})
		case act == "file" && r.URL.Query().Get("modId") == "999" && r.URL.Query().Get("fileId") == "1001":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": map[string]any{
					"id": 1001, "modId": 999, "fileName": "pack-1.20.1.zip", "fileDate": "2025-05-01T00:00:00Z",
					"gameVersions": []string{"1.20.1", "Forge"}, "releaseType": 1,
					"downloadUrl": srv.URL + "/files/cf-1201.zip",
					"hashes":      []map[string]any{{"algo": 1, "value": sha1Hex(z1201Bytes)}},
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	svc := &Service{
		modrinth:      modrinth.NewTestService(srv.URL, srv.Client()),
		curseforge:    curseforge.NewTestClient(srv.URL, srv.Client()),
		downloader:    downloader.NewService(),
		client:        srv.Client(),
		testSkipHosts: true,
	}

	meta, err := svc.InspectRemoteFor(context.Background(), "curseforge", "999", "", "")
	if err != nil {
		t.Fatalf("InspectRemoteFor failed: %v", err)
	}
	if len(meta.AvailableVersions) != 2 {
		t.Fatalf("expected 2 CurseForge available versions, got %+v", meta.AvailableVersions)
	}

	pkg, err := svc.resolvePackage(context.Background(), "curseforge", "999", "1001", "", "", "", t.TempDir(), nil)
	if err != nil {
		t.Fatalf("resolvePackage explicit CF fileID failed: %v", err)
	}
	if pkg.meta.MCVersion != "1.20.1" || pkg.meta.ServerType != model.TypeForge {
		t.Fatalf("expected resolved CF 1.20.1 forge package, got %+v", pkg.meta)
	}
}

func TestCurseForgeMegaModpack750ModsBatchAndResume(t *testing.T) {
	const totalMods = 750
	const manualModsCount = 5
	const failTargetID = 600

	manifestFiles := make([]map[string]any, 0, totalMods)
	fileMeta := make(map[int]map[string]any, totalMods)
	modBytes := make(map[int][]byte, totalMods)

	var srv *httptest.Server
	var filesBatchCalls int32
	var modsBatchCalls int32
	var singleFileCalls int32
	var cdnDownloads int32
	var failOnce int32 = 1

	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		act := r.URL.Query().Get("action")
		switch {
		case r.Method == http.MethodPost && act == "filesBatch":
			atomic.AddInt32(&filesBatchCalls, 1)
			var body struct {
				FileIDs []int `json:"fileIds"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			data := make([]map[string]any, 0, len(body.FileIDs))
			for _, id := range body.FileIDs {
				if m, ok := fileMeta[id]; ok {
					data = append(data, m)
				}
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
		case r.Method == http.MethodPost && act == "modsBatch":
			atomic.AddInt32(&modsBatchCalls, 1)
			var body struct {
				ModIDs []int `json:"modIds"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			data := make([]map[string]any, 0, len(body.ModIDs))
			for _, pid := range body.ModIDs {
				data = append(data, map[string]any{
					"id":      pid,
					"gameId":  432,
					"classId": 6,
					"name":    fmt.Sprintf("Manual Mod %d", pid),
					"slug":    fmt.Sprintf("manual-mod-%d", pid),
				})
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
		case act == "file":
			atomic.AddInt32(&singleFileCalls, 1)
			http.Error(w, "should use batch", http.StatusInternalServerError)
		case strings.HasPrefix(r.URL.Path, "/cdn/mod-"):
			atomic.AddInt32(&cdnDownloads, 1)
			idStr := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/cdn/mod-"), ".jar")
			var id int
			_, _ = fmt.Sscanf(idStr, "%d", &id)
			if id == failTargetID && atomic.LoadInt32(&failOnce) == 1 {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			_, _ = w.Write(modBytes[id])
		case r.URL.Path == "/cdn/pack.zip":
			http.NotFound(w, r)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	for i := 1; i <= totalMods; i++ {
		pid := 10000 + i
		fid := 20000 + i
		manifestFiles = append(manifestFiles, map[string]any{"projectId": pid, "fileId": fid, "required": true})
		if i > totalMods-manualModsCount {
			fileMeta[fid] = map[string]any{
				"id":          fid,
				"modId":       pid,
				"fileName":    fmt.Sprintf("manual-%d.jar", i),
				"downloadUrl": "",
			}
			continue
		}
		data := []byte(fmt.Sprintf("fake-jar-bytes-%d", i))
		modBytes[i] = data
		fileMeta[fid] = map[string]any{
			"id":          fid,
			"modId":       pid,
			"fileName":    fmt.Sprintf("mod-%d.jar", i),
			"downloadUrl": fmt.Sprintf("%s/cdn/mod-%d.jar", srv.URL, i),
			"hashes":      []map[string]any{{"value": sha1Hex(data), "algo": 1}},
		}
	}

	manifestBytes, _ := json.Marshal(map[string]any{
		"minecraft": map[string]any{
			"version":    "1.20.1",
			"modLoaders": []map[string]any{{"id": "forge-47.2.0", "primary": true}},
		},
		"name":      "MegaPack 750",
		"version":   "1.0",
		"overrides": "overrides",
		"files":     manifestFiles,
	})
	zipPath := filepath.Join(t.TempDir(), "megapack-750.zip")
	buildTestZip(t, zipPath, map[string][]byte{
		"manifest.json":            manifestBytes,
		"overrides/config/ok.toml": []byte("mega=true\n"),
	})

	cfSvc := curseforge.NewTestClient(srv.URL, srv.Client())
	svc := &Service{
		modrinth:      modrinth.NewService(),
		curseforge:    cfSvc,
		downloader:    downloader.NewService(),
		client:        srv.Client(),
		testSkipHosts: true,
	}

	srvDir := t.TempDir()
	modsDir := filepath.Join(srvDir, "mods")
	_ = os.MkdirAll(modsDir, 0o755)
	_ = os.WriteFile(filepath.Join(modsDir, "stale-old-mod.jar"), []byte("stale"), 0o644)

	inst := model.ServerInstance{Dir: srvDir, Type: model.TypeForge, MCVersion: "1.20.1"}

	// First attempt fails on mod #600; stale-old-mod.jar AND already downloaded JARs must still exist!
	_, err := svc.ApplyToExistingServer(context.Background(), inst, "local", "", zipPath, false, nil)
	if err == nil {
		t.Fatal("expected first run to fail on mod #600")
	}
	if atomic.LoadInt32(&singleFileCalls) != 0 {
		t.Fatalf("expected 0 individual GET file calls, got %d", singleFileCalls)
	}
	if got := atomic.LoadInt32(&filesBatchCalls); got != 15 {
		t.Fatalf("expected 15 filesBatch calls for 750 mods, got %d", got)
	}
	if got := atomic.LoadInt32(&modsBatchCalls); got != 1 {
		t.Fatalf("expected 1 modsBatch call for 5 manual mods, got %d", got)
	}
	if _, statErr := os.Stat(filepath.Join(modsDir, "stale-old-mod.jar")); statErr != nil {
		t.Fatal("stale mod should NOT be deleted before installation succeeds")
	}
	firstRunDownloads := atomic.LoadInt32(&cdnDownloads)
	if firstRunDownloads < 500 {
		t.Fatalf("expected hundreds of mods downloaded before failure, got %d", firstRunDownloads)
	}

	// Second attempt succeeds, skips already-verified JARs (instant resume!), and prunes stale-old-mod.jar.
	atomic.StoreInt32(&failOnce, 0)
	atomic.StoreInt32(&cdnDownloads, 0)
	res, err := svc.ApplyToExistingServer(context.Background(), inst, "local", "", zipPath, false, nil)
	if err != nil {
		t.Fatalf("second attempt failed: %v", err)
	}
	if res.InstalledFiles != totalMods-manualModsCount {
		t.Fatalf("expected %d installed mods, got %d", totalMods-manualModsCount, res.InstalledFiles)
	}
	if len(res.ManualMods) != manualModsCount {
		t.Fatalf("expected %d manual mods, got %d", manualModsCount, len(res.ManualMods))
	}
	secondRunDownloads := atomic.LoadInt32(&cdnDownloads)
	if secondRunDownloads >= int32(totalMods-manualModsCount-100) {
		t.Fatalf("expected resume to skip already-downloaded verified JARs, but downloaded %d", secondRunDownloads)
	}
	if _, statErr := os.Stat(filepath.Join(modsDir, "stale-old-mod.jar")); !os.IsNotExist(statErr) {
		t.Fatal("expected stale-old-mod.jar to be pruned after successful install")
	}
}

func TestServerPackSkipsBlockedScriptsWithoutAborting(t *testing.T) {
	spPath := filepath.Join(t.TempDir(), "serverpack-with-scripts.zip")
	buildTestZip(t, spPath, map[string][]byte{
		"ServerFiles/start.bat":        []byte("@echo off\r\njava -jar server.jar\r\n"),
		"ServerFiles/run.sh":           []byte("#!/bin/sh\njava -jar server.jar\n"),
		"ServerFiles/mods/cool-mod.jar": []byte("cool-jar"),
		"ServerFiles/config/cfg.toml":  []byte("enabled=true\n"),
	})

	zr, err := zip.OpenReader(spPath)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()

	dest := t.TempDir()
	count, err := extractArchiveEntries(&zr.Reader, dest, nil, true)
	if err != nil {
		t.Fatalf("extractArchiveEntries should skip .bat/.sh cleanly, got error: %v", err)
	}
	if count != 2 {
		t.Fatalf("expected 2 safe files extracted, got %d", count)
	}
	if _, err := os.Stat(filepath.Join(dest, "mods", "cool-mod.jar")); err != nil {
		t.Fatalf("expected cool-mod.jar extracted: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dest, "config", "cfg.toml")); err != nil {
		t.Fatalf("expected cfg.toml extracted: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dest, "start.bat")); !os.IsNotExist(err) {
		t.Fatal("start.bat must be skipped")
	}
	if _, err := os.Stat(filepath.Join(dest, "run.sh")); !os.IsNotExist(err) {
		t.Fatal("run.sh must be skipped")
	}
}

func TestModrinthTransientRetry(t *testing.T) {
	modData := []byte("modrinth-retry-jar")
	hash := sha512Hex(modData)
	var hits int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := atomic.AddInt32(&hits, 1)
		if n == 1 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		_, _ = w.Write(modData)
	}))
	defer srv.Close()

	svc := &Service{
		modrinth:      modrinth.NewService(),
		curseforge:    curseforge.NewService(nil),
		downloader:    downloader.NewService(),
		client:        srv.Client(),
		testSkipHosts: true,
	}

	dest := t.TempDir()
	files := []mrpackFile{
		{
			Path:      "mods/retry-mod.jar",
			Hashes:    map[string]string{"sha512": hash},
			Downloads: []string{srv.URL + "/retry.jar"},
		},
	}
	cnt, err := svc.downloadMRPackFiles(context.Background(), files, dest, nil, 0, 1)
	if err != nil {
		t.Fatalf("downloadMRPackFiles transient retry failed: %v", err)
	}
	if cnt != 1 || atomic.LoadInt32(&hits) != 2 {
		t.Fatalf("expected 1 file installed in 2 hits, got cnt=%d hits=%d", cnt, hits)
	}
}
