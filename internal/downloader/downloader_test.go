package downloader

import (
	"archive/zip"
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/java"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/model"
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
		model.TypeFolia, model.TypeSpigot, model.TypeFabric,
		model.TypeQuilt, model.TypeForge, model.TypeNeoForge,
		model.TypeArclight, model.TypeMohist,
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


func TestMCJarsSafetyAndZipExtraction(t *testing.T) {
	// All 11 engines must map to MCJars API v2 types
	expected := []model.ServerType{
		model.TypeVanilla, model.TypePaperMC, model.TypePurpur, model.TypeFolia,
		model.TypeSpigot, model.TypeFabric, model.TypeQuilt, model.TypeForge,
		model.TypeNeoForge, model.TypeArclight, model.TypeMohist,
	}
	for _, st := range expected {
		if apiType, ok := mcjarsTypeFor(st); !ok || apiType == "" {
			t.Fatalf("expected MCJars mapping for %s", st)
		}
	}

	// Remove allowlist must block user data and allow only loader cleanup
	if !isAllowedMCJarsRemoveTarget("libraries") || !isAllowedMCJarsRemoveTarget("mcvapi.server.jar.zip") {
		t.Fatal("expected libraries and mcvapi.server.jar.zip to be allowed")
	}
	for _, bad := range []string{"", ".", "world", "server.properties", "mods", "plugins", "../outside", "backups"} {
		if isAllowedMCJarsRemoveTarget(bad) {
			t.Fatalf("expected %q to be blocked from remove allowlist", bad)
		}
	}

	// Path traversal check
	dir := t.TempDir()
	if _, err := safeResolveInDir(dir, "../evil.jar"); err == nil {
		t.Fatal("expected traversal rejection")
	}
	if _, err := safeResolveInDir(dir, "server.jar"); err != nil {
		t.Fatalf("expected valid relative path, got %v", err)
	}

	// Safe ZIP extraction + Zip-Slip rejection
	okZip := filepath.Join(dir, "ok.zip")
	f, err := os.Create(okZip)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	w, _ := zw.Create("server.jar")
	_, _ = w.Write([]byte("fake-jar-bytes"))
	_ = zw.Close()
	_ = f.Close()

	extractDir := filepath.Join(dir, "out")
	if err := extractZipSafely(context.Background(), okZip, extractDir); err != nil {
		t.Fatalf("extractZipSafely failed: %v", err)
	}
	if raw, err := os.ReadFile(filepath.Join(extractDir, "server.jar")); err != nil || string(raw) != "fake-jar-bytes" {
		t.Fatalf("extracted server.jar mismatch: %v", err)
	}

	// Malicious zip with ../escape.txt must fail
	evilZip := filepath.Join(dir, "evil.zip")
	ef, err := os.Create(evilZip)
	if err != nil {
		t.Fatal(err)
	}
	ezw := zip.NewWriter(ef)
	ew, _ := ezw.Create("../escape.txt")
	_, _ = ew.Write([]byte("nope"))
	_ = ezw.Close()
	_ = ef.Close()

	if err := extractZipSafely(context.Background(), evilZip, extractDir); err == nil {
		t.Fatal("expected Zip-Slip entry to be blocked")
	}
}

func TestArclightSubLoaderDetectionAndLiveBuilds(t *testing.T) {
	if got := arclightSubLoaderOf("1.0.2-SNAPSHOT-a3e2991-fabric"); got != "fabric" {
		t.Fatalf("expected fabric, got %q", got)
	}
	if got := arclightSubLoaderOf("1.0.2-SNAPSHOT-a3e2991-neoforge"); got != "neoforge" {
		t.Fatalf("expected neoforge, got %q", got)
	}
	if got := arclightSubLoaderOf("1.0.2-SNAPSHOT-a3e2991-forge"); got != "forge" {
		t.Fatalf("expected forge, got %q", got)
	}

	if os.Getenv("LIVE_API_TEST") != "1" {
		t.Skip("set LIVE_API_TEST=1 to verify live Arclight Fabric builds")
	}
	svc := NewService()
	ctx := context.Background()
	for _, ver := range []string{"26.3", "1.21.1", "1.20.4"} {
		bs, err := svc.GetBuilds(ctx, model.TypeArclight, ver)
		if err != nil {
			t.Fatalf("GetBuilds(arclight, %s) failed: %v", ver, err)
		}
		fabCount := 0
		for _, b := range bs {
			if arclightSubLoaderOf(b.ID) == "fabric" {
				fabCount++
			}
		}
		t.Logf("Arclight %s: total=%d fabric=%d first=%s", ver, len(bs), fabCount, bs[0].Label)
		if fabCount == 0 {
			t.Fatalf("expected fabric builds for Arclight %s, got 0 (total=%d)", ver, len(bs))
		}
	}
}

func TestDownloadFileFailsClosedWithoutValidChecksum(t *testing.T) {
	c := NewClient()
	dir := t.TempDir()
	dest := filepath.Join(dir, "server.jar")
	ctx := context.Background()

	badSpecs := []*ChecksumSpec{
		nil,
		{Algorithm: "sha256", Expected: ""},
		{Algorithm: "crc32", Expected: "deadbeef"},
		{Algorithm: "sha256", Expected: "not-hex"},
		{Algorithm: "sha256", Expected: "abcd"},
	}
	for i, cs := range badSpecs {
		if err := c.DownloadFile(ctx, "https://fill-data.papermc.io/v1/objects/a/server.jar", dest, "test", cs, nil); err == nil {
			t.Errorf("case %d: expected DownloadFile to fail closed on invalid checksum %+v", i, cs)
		}
	}
}

func TestSafeResolveAndValidatorHardening(t *testing.T) {
	dir := t.TempDir()
	// "." must be rejected as file target
	if _, err := safeResolveInDir(dir, "."); err == nil {
		t.Fatal("expected '.' to be rejected by safeResolveInDir")
	}

	// Symlink escape inside dir must be rejected
	outside := t.TempDir()
	linkDir := filepath.Join(dir, "esc")
	if err := os.Symlink(outside, linkDir); err == nil {
		if _, err := safeResolveInDir(dir, "esc/evil.jar"); err == nil {
			t.Fatal("expected symlink escape in safeResolveInDir to be rejected")
		}
	}

	// validateSafeJarName & validateSafeIdent checks
	for _, badJar := range []string{"../paper.jar", "sub/paper.jar", "paper.exe", ""} {
		if _, err := validateSafeJarName(badJar); err == nil {
			t.Errorf("validateSafeJarName(%q) should fail", badJar)
		}
	}
	if _, err := validateSafeJarName("paper-1.21.4-232.jar"); err != nil {
		t.Fatalf("expected valid jar name, got %v", err)
	}
	for _, badID := range []string{"../1.21", "1.21/foo", "1.21\\bar", ""} {
		if _, err := validateSafeIdent(badID); err == nil {
			t.Errorf("validateSafeIdent(%q) should fail", badID)
		}
	}

	// MCJars step limit & cumulative unzip cap
	svc := NewService()
	tooManyStages := make([][]mcjarsInstallStep, maxMCJarsStages+1)
	if err := svc.executeMCJarsInstallation(context.Background(), dir, mcjarsBuild{Installation: tooManyStages}, nil); err == nil {
		t.Fatal("expected excessive MCJars stages to be rejected")
	}
	tooManySteps := make([][]mcjarsInstallStep, 1)
	for i := 0; i < maxMCJarsSteps+1; i++ {
		tooManySteps[0] = append(tooManySteps[0], mcjarsInstallStep{Type: "remove", Location: "world"})
	}
	if err := svc.executeMCJarsInstallation(context.Background(), dir, mcjarsBuild{Installation: tooManySteps}, nil); err == nil {
		t.Fatal("expected excessive MCJars steps to be rejected")
	}
}

func TestExtractEmbeddedHashFromURL(t *testing.T) {
	p := extractEmbeddedHashFromURL("https://fill-data.papermc.io/v1/objects/5ee4f542f628a14c644410b08c94ea42e772ef4d29fe92973636b6813d4eaffc/paper-1.21.4-232.jar")
	if p == nil || p.Algorithm != "sha256" || len(p.Expected) != 64 {
		t.Fatalf("expected sha256 from fill-data URL, got %+v", p)
	}
	m := extractEmbeddedHashFromURL("https://piston-data.mojang.com/v1/objects/4707d00eb834b446575d89a61a11b5d548d8c001/server.jar")
	if m == nil || m.Algorithm != "sha1" || len(m.Expected) != 40 {
		t.Fatalf("expected sha1 from piston-data URL, got %+v", m)
	}
}

func TestValidateMCJarsBuildVersion(t *testing.T) {
	if err := validateMCJarsBuildVersion(mcjarsBuild{VersionID: "1.21.1"}, "1.21.1"); err != nil {
		t.Fatalf("expected matching version to pass, got %v", err)
	}
	if err := validateMCJarsBuildVersion(mcjarsBuild{VersionID: ""}, "1.21.1"); err != nil {
		t.Fatalf("expected empty VersionID to pass, got %v", err)
	}
	if err := validateMCJarsBuildVersion(mcjarsBuild{VersionID: "26.3"}, "1.21.1"); err == nil {
		t.Fatal("expected mismatched MCJars version 26.3 vs 1.21.1 to fail")
	}
}

func TestVerifyFabricLauncherJarVersion(t *testing.T) {
	dir := t.TempDir()

	writeFakeJar := func(name string, props string, includeProps bool) string {
		t.Helper()
		p := filepath.Join(dir, name)
		f, err := os.Create(p)
		if err != nil {
			t.Fatal(err)
		}
		zw := zip.NewWriter(f)
		if includeProps {
			w, err := zw.Create("install.properties")
			if err != nil {
				t.Fatal(err)
			}
			if _, err := w.Write([]byte(props)); err != nil {
				t.Fatal(err)
			}
		} else {
			w, err := zw.Create("META-INF/MANIFEST.MF")
			if err != nil {
				t.Fatal(err)
			}
			_, _ = w.Write([]byte("Manifest-Version: 1.0\n"))
		}
		if err := zw.Close(); err != nil {
			t.Fatal(err)
		}
		if err := f.Close(); err != nil {
			t.Fatal(err)
		}
		return p
	}

	jar1211 := writeFakeJar("fabric-1.21.1.jar", "# comment\nfabric-loader-version=0.20.1\ngame-version=1.21.1\n", true)
	if err := verifyFabricLauncherJarVersion(jar1211, "1.21.1"); err != nil {
		t.Fatalf("expected 1.21.1 jar to pass for 1.21.1, got %v", err)
	}
	if err := verifyFabricLauncherJarVersion(jar1211, "26.3"); err == nil {
		t.Fatal("expected 1.21.1 jar to fail for 26.3")
	}

	jar263 := writeFakeJar("fabric-26.3.jar", "fabric-loader-version=0.20.1\ngame-version=26.3\n", true)
	if err := verifyFabricLauncherJarVersion(jar263, "1.21.1"); err == nil {
		t.Fatal("expected 26.3 jar to fail for 1.21.1")
	}

	jarNoProps := writeFakeJar("legacy.jar", "", false)
	if err := verifyFabricLauncherJarVersion(jarNoProps, "1.21.1"); err != nil {
		t.Fatalf("expected jar without install.properties to pass, got %v", err)
	}
}
