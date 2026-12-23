package modrinth

import (
	"context"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/model"
)

func TestBuildSearchFacetsAndLocalToggle(t *testing.T) {
	fPaper := BuildSearchFacets(model.TypePaperMC, "1.21.4")
	if !strings.Contains(fPaper, "project_type:plugin") || !strings.Contains(fPaper, "categories:paper") || !strings.Contains(fPaper, "versions:1.21.4") {
		t.Fatalf("unexpected paper facets: %s", fPaper)
	}

	fFabric := BuildSearchFacets(model.TypeFabric, "1.21.4")
	if !strings.Contains(fFabric, "project_type:mod") || !strings.Contains(fFabric, "categories:fabric") {
		t.Fatalf("unexpected fabric facets: %s", fFabric)
	}

	dir := t.TempDir()
	inst := model.ServerInstance{Dir: dir, Type: model.TypeFabric}
	modsDir := filepath.Join(dir, "mods")
	if err := os.MkdirAll(modsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(modsDir, "lithium.jar"), []byte("jar"), 0o644); err != nil {
		t.Fatal(err)
	}

	list, err := ListInstalled(inst)
	if err != nil || len(list) != 1 || !list[0].Enabled {
		t.Fatalf("unexpected installed list: %+v err=%v", list, err)
	}

	newName, err := ToggleAddon(inst, "lithium.jar")
	if err != nil || newName != "lithium.jar.disabled" {
		t.Fatalf("ToggleAddon disable failed: newName=%q err=%v", newName, err)
	}

	list, _ = ListInstalled(inst)
	if len(list) != 1 || list[0].Enabled {
		t.Fatalf("expected disabled addon, got %+v", list)
	}

	// Reject path traversal
	if err := DeleteAddon(inst, "../evil.jar"); err == nil {
		t.Fatal("expected path traversal delete to fail")
	}

	if err := DeleteAddon(inst, "lithium.jar.disabled"); err != nil {
		t.Fatalf("DeleteAddon failed: %v", err)
	}
}

func TestHybridCapabilitiesAndDualFacets(t *testing.T) {
	arclightNF := model.ServerInstance{
		Type:      model.TypeArclight,
		MCVersion: "1.21.1",
		Build:     "1.0.2-SNAPSHOT-a3e2991-neoforge",
	}
	caps := CapabilitiesFor(arclightNF)
	if !caps.IsHybrid || !caps.SupportsMods || !caps.SupportsPlugins || !caps.SupportsGeyser {
		t.Fatalf("expected full hybrid capabilities for Arclight, got %+v", caps)
	}
	if caps.ModLoader != "neoforge" {
		t.Fatalf("expected arclight sub-loader neoforge, got %q", caps.ModLoader)
	}

	modFacets := BuildSearchFacetsForKind(arclightNF, "mods")
	if !strings.Contains(modFacets, "project_type:mod") || !strings.Contains(modFacets, "categories:neoforge") {
		t.Fatalf("unexpected arclight mod facets: %s", modFacets)
	}
	if strings.Contains(modFacets, "categories:fabric") || strings.Contains(modFacets, "categories:forge\"") {
		t.Fatalf("arclight neoforge mod facets must strictly exclude forge/fabric: %s", modFacets)
	}

	pluginFacets := BuildSearchFacetsForKind(arclightNF, "plugins")
	if !strings.Contains(pluginFacets, "project_type:plugin") || !strings.Contains(pluginFacets, "categories:spigot") || !strings.Contains(pluginFacets, "categories:bukkit") {
		t.Fatalf("unexpected arclight plugin facets: %s", pluginFacets)
	}

	arclightFabric := model.ServerInstance{
		Type:      model.TypeArclight,
		MCVersion: "1.21.1",
		Build:     "1.0.2-SNAPSHOT-fabric",
	}
	if got := DetectModSubLoader(arclightFabric); got != "fabric" {
		t.Fatalf("expected fabric sub-loader, got %q", got)
	}

	mohist120 := model.ServerInstance{
		Type:      model.TypeMohist,
		MCVersion: "1.20.1",
		Build:     "999",
	}
	if got := DetectModSubLoader(mohist120); got != "forge" {
		t.Fatalf("expected forge sub-loader for Mohist 1.20.1, got %q", got)
	}
	mohist121 := model.ServerInstance{
		Type:      model.TypeMohist,
		MCVersion: "1.21.1",
		Build:     "50",
	}
	if got := DetectModSubLoader(mohist121); got != "neoforge" {
		t.Fatalf("expected neoforge sub-loader for Mohist 1.21.1, got %q", got)
	}

	// Verify dual folders (mods/ and plugins/) work independently on a hybrid server
	dir := t.TempDir()
	hyb := model.ServerInstance{Dir: dir, Type: model.TypeArclight, MCVersion: "1.21.1", Build: "1.0.2-neoforge"}
	if err := os.MkdirAll(filepath.Join(dir, "mods"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "plugins"), 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(dir, "mods", "jei.jar"), []byte("mod"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "plugins", "EssentialsX.jar"), []byte("plugin"), 0o644)

	mods, err := ListInstalledByKind(hyb, "mods")
	if err != nil || len(mods) != 1 || mods[0].FileName != "jei.jar" {
		t.Fatalf("expected 1 mod in mods/, got %+v err=%v", mods, err)
	}
	plugins, err := ListInstalledByKind(hyb, "plugins")
	if err != nil || len(plugins) != 1 || plugins[0].FileName != "EssentialsX.jar" {
		t.Fatalf("expected 1 plugin in plugins/, got %+v err=%v", plugins, err)
	}
}

func TestLiveModrinthSearch(t *testing.T) {
	if os.Getenv("LIVE_API_TEST") != "1" {
		t.Skip("set LIVE_API_TEST=1 to run live Modrinth API test")
	}
	svc := NewService()
	hits, err := svc.Search(context.Background(), model.TypePaperMC, "1.21.4", "essentials", 5)
	if err != nil {
		t.Fatalf("Modrinth search failed: %v", err)
	}
	if len(hits) == 0 {
		t.Fatal("expected at least 1 Modrinth hit")
	}
	t.Logf("OK modrinth  | hits=%d | top=%s (%d downloads)", len(hits), hits[0].Title, hits[0].Downloads)
}

func TestLiveModrinthSearchModpacks(t *testing.T) {
	if os.Getenv("LIVE_API_TEST") != "1" {
		t.Skip("set LIVE_API_TEST=1 to run live Modrinth modpack search test")
	}
	svc := NewService()
	allHits, err := svc.SearchModpacks(context.Background(), "", "", "", 5)
	if err != nil {
		t.Fatalf("Modrinth SearchModpacks(all) failed: %v", err)
	}
	if len(allHits) == 0 {
		t.Fatal("expected >= 1 Modrinth modpack hit without version filter")
	}
	forgeHits, err := svc.SearchModpacks(context.Background(), "26.3", "forge", "", 5)
	if err != nil {
		t.Fatalf("Modrinth SearchModpacks(forge 26.3) failed: %v", err)
	}
	if len(forgeHits) == 0 {
		t.Fatal("expected >= 1 Modrinth modpack hit for forge 26.3")
	}
	t.Logf("OK modrinth modpacks | all=%d (%s) | forge26.3=%d (%s)", len(allHits), allHits[0].Title, len(forgeHits), forgeHits[0].Title)
}

func TestLiveGeyserCrossplayInstall(t *testing.T) {
	if os.Getenv("LIVE_API_TEST") != "1" {
		t.Skip("set LIVE_API_TEST=1 to run live GeyserMC + Floodgate download test")
	}
	dir := t.TempDir()
	inst := model.ServerInstance{
		Dir:       dir,
		Type:      model.TypePaperMC,
		MCVersion: "26.4",
	}
	svc := NewService()
	files, err := svc.InstallGeyserCrossplay(context.Background(), inst)
	if err != nil {
		t.Fatalf("InstallGeyserCrossplay failed: %v", err)
	}
	if len(files) != 2 {
		t.Fatalf("expected 2 installed jars, got %v", files)
	}
	for _, f := range files {
		info, err := os.Stat(filepath.Join(dir, "plugins", f))
		if err != nil || info.Size() < 100000 {
			t.Fatalf("expected valid jar %s, err=%v size=%d", f, err, info.Size())
		}
		t.Logf("OK geyser    | installed %s (%.1f MB)", f, float64(info.Size())/(1024*1024))
	}
}

func TestModrinthSecurityValidation(t *testing.T) {
	// Icon URL sanitization
	if got := sanitizeModrinthIconURL("https://cdn.modrinth.com/data/foo/icon.png"); got == "" {
		t.Fatal("expected official cdn.modrinth.com HTTPS icon URL to pass")
	}
	for _, bad := range []string{"http://cdn.modrinth.com/a.png", "https://127.0.0.1/a.png", "https://evil.com/tracker.png", "javascript:alert(1)"} {
		if got := sanitizeModrinthIconURL(bad); got != "" {
			t.Errorf("sanitizeModrinthIconURL(%q) = %q, want empty", bad, got)
		}
	}

	// Installable JAR filename validation (must reject .exe, "/", "..")
	for _, badName := range []string{"/", "\\", "payload.exe", "mod.jar.disabled", "../evil.jar", ""} {
		if _, err := validateInstallableJarName(badName); err == nil {
			t.Errorf("validateInstallableJarName(%q) should fail", badName)
		}
	}
	if _, err := validateInstallableJarName("sodium-fabric-0.6.jar"); err != nil {
		t.Fatalf("expected valid jar name, got %v", err)
	}

	// downloadVerified must fail closed without valid hash or on non-allowlisted URL
	svc := NewService()
	dest := filepath.Join(t.TempDir(), "mod.jar")
	ctx := context.Background()
	if err := svc.downloadVerified(ctx, "https://cdn.modrinth.com/data/x.jar", dest, "sha512", ""); err == nil {
		t.Fatal("expected empty hash to fail closed")
	}
	if err := svc.downloadVerified(ctx, "http://cdn.modrinth.com/data/x.jar", dest, "sha256", strings.Repeat("a", 64)); err == nil {
		t.Fatal("expected HTTP URL to be rejected")
	}
	if err := svc.downloadVerified(ctx, "https://127.0.0.1/x.jar", dest, "sha256", strings.Repeat("a", 64)); err == nil {
		t.Fatal("expected loopback SSRF URL to be rejected")
	}
}

func TestModrinthSingularVersionEndpointAndFacets(t *testing.T) {
	facets := BuildSearchFacetsForKind(model.ServerInstance{Type: model.TypePaperMC, MCVersion: "26.3"}, "plugins")
	if !strings.Contains(facets, `"server_side:required"`) || !strings.Contains(facets, `"server_side:optional"`) {
		t.Fatalf("expected server_side facet in %s", facets)
	}

	jarBytes := []byte("fake-paper-plugin-jar-bytes")
	sum := sha512.Sum512(jarBytes)
	hash512 := hex.EncodeToString(sum[:])

	var sawPluralRoute bool
	var sawSingularRoute bool
	var srvURL string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/search":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"hits": []map[string]any{
					{
						"project_id":   "1u6JkXh5",
						"slug":         "worldedit",
						"title":        "WorldEdit",
						"description":  "Map editor",
						"author":       "sk89q",
						"downloads":    1000,
						"project_type": "mod",
					},
				},
			})
		case strings.HasSuffix(r.URL.Path, "/versions"):
			sawPluralRoute = true
			http.Error(w, `{"error":"not_found"}`, http.StatusNotFound)
		case r.URL.Path == "/project/1u6JkXh5/version":
			sawSingularRoute = true
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{
					"id":             "v1",
					"version_number": "7.4.6",
					"loaders":        []string{"paper", "spigot", "bukkit"},
					"files": []map[string]any{
						{
							"url":      srvURL + "/cdn/worldedit-bukkit-7.4.6.jar",
							"filename": "worldedit-bukkit-7.4.6.jar",
							"primary":  true,
							"hashes":   map[string]string{"sha512": hash512},
						},
					},
				},
			})
		case r.URL.Path == "/cdn/worldedit-bukkit-7.4.6.jar":
			_, _ = w.Write(jarBytes)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	srvURL = srv.URL

	svc := &Service{
		baseURL:       srv.URL,
		client:        srv.Client(),
		testSkipHosts: true,
		cache:         make(map[string]jsonCacheEntry),
	}

	dir := t.TempDir()
	inst := model.ServerInstance{Dir: dir, Type: model.TypePaperMC, MCVersion: "26.3"}

	hits, err := svc.SearchByKind(context.Background(), inst, "plugins", "worldedit", 10)
	if err != nil {
		t.Fatalf("SearchByKind failed: %v", err)
	}
	if len(hits) != 1 || hits[0].ProjectType != "plugin" {
		t.Fatalf("expected dual project mapped as plugin, got %+v", hits)
	}

	res, err := svc.InstallByKind(context.Background(), inst, "plugins", "1u6JkXh5")
	if err != nil {
		t.Fatalf("InstallByKind failed: %v", err)
	}
	if sawPluralRoute {
		t.Fatal("Modrinth client must NOT call plural /project/<id>/versions endpoint")
	}
	if !sawSingularRoute {
		t.Fatal("Modrinth client did not call singular /project/<id>/version endpoint")
	}
	if res.FileName != "worldedit-bukkit-7.4.6.jar" {
		t.Fatalf("unexpected filename %q", res.FileName)
	}
	if _, err := os.Stat(filepath.Join(dir, "plugins", res.FileName)); err != nil {
		t.Fatalf("expected installed plugin in plugins/: %v", err)
	}
}
