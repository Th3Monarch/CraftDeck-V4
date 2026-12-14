package downloader

import (
	"context"
	"os"
	"testing"

	"minecraft-server-manager/internal/java"
	"minecraft-server-manager/internal/model"
)

func TestNeoForgeVersionToMC(t *testing.T) {
	cases := []struct {
		nf   string
		want string
	}{
		{"20.4.237", "1.20.4"},
		{"21.0.167", "1.21"},
		{"21.1.219", "1.21.1"},
		{"21.1.219-beta", "1.21.1"},
		{"26.1.0.10-beta", "26.1"},
		{"26.1.2.11", "26.1.2"},
		{"26.4.0.31-beta", "26.4"},
		{"0.25w14craftmine.5-beta", ""},
	}

	for _, tc := range cases {
		if got := neoForgeVersionToMC(tc.nf); got != tc.want {
			t.Errorf("neoForgeVersionToMC(%q) = %q, want %q", tc.nf, got, tc.want)
		}
	}
}

func TestLiveLoadersSmoke(t *testing.T) {
	if os.Getenv("LIVE_API_TEST") != "1" {
		t.Skip("set LIVE_API_TEST=1 to run live loader API verification")
	}
	svc := NewService()
	ctx := context.Background()
	loaders := []model.ServerType{
		model.TypeVanilla, model.TypePaperMC, model.TypePurpur,
		model.TypeFabric, model.TypeForge, model.TypeNeoForge,
	}
	for _, lt := range loaders {
		vers, err := svc.GetVersions(ctx, lt)
		if err != nil {
			t.Fatalf("GetVersions(%s) failed: %v", lt, err)
		}
		if len(vers) == 0 {
			t.Fatalf("GetVersions(%s) returned 0 versions", lt)
		}
		top := vers[0].ID
		buildsCount := 0
		topBuild := "-"
		if lt != model.TypeVanilla {
			builds, err := svc.GetBuilds(ctx, lt, top)
			if err != nil {
				t.Fatalf("GetBuilds(%s, %s) failed: %v", lt, top, err)
			}
			if len(builds) == 0 {
				t.Fatalf("GetBuilds(%s, %s) returned 0 builds", lt, top)
			}
			buildsCount = len(builds)
			topBuild = builds[0].ID
		}
		t.Logf("OK %-9s | versions=%4d | latest=%-10s | builds=%3d | topBuild=%s", lt, len(vers), top, buildsCount, topBuild)
	}
	jdks := java.DetectAll()
	t.Logf("OK java      | detected=%d", len(jdks))
	for _, j := range jdks {
		t.Logf("   JDK %d (%s) — %s @ %s", j.MajorVersion, j.Version, j.Vendor, j.Path)
	}
}
