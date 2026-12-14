package modrinth

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"minecraft-server-manager/internal/model"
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
