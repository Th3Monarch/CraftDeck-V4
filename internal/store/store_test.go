package store

import (
	"os"
	"path/filepath"
	"testing"

	"minecraft-server-manager/internal/model"
)

func TestDetectServerTypeAndFindServerJar(t *testing.T) {
	// Ensure fabric-server is NOT misclassified as vanilla
	cases := map[string]model.ServerType{
		"fabric-server-mc.1.21.4-loader.0.16.10.jar": model.TypeFabric,
		"paper-26.4-67.jar":                         model.TypePaperMC,
		"purpur-1.21.4-2400.jar":                    model.TypePurpur,
		"neoforge-21.1.100-universal.jar":           model.TypeNeoForge,
		"forge-1.16.5-36.2.39.jar":                  model.TypeForge,
		"minecraft_server_1.21.4.jar":               model.TypeVanilla,
	}
	for name, want := range cases {
		if got := DetectServerType(name); got != want {
			t.Errorf("DetectServerType(%q) = %q, want %q", name, got, want)
		}
	}

	// Ensure FindServerJar skips minecraft_client_*.jar and *-installer.jar
	dir := t.TempDir()
	for _, f := range []string{"minecraft_client_1.21.4.jar", "forge-1.21.4-installer.jar", "paper-1.21.4-120.jar"} {
		if err := os.WriteFile(filepath.Join(dir, f), []byte("jar"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if got := FindServerJar(dir); got != "paper-1.21.4-120.jar" {
		t.Fatalf("FindServerJar picked %q, want paper-1.21.4-120.jar", got)
	}
}

func TestDetectModernArgsFileImport(t *testing.T) {
	dir := t.TempDir()
	argsDir := filepath.Join(dir, "libraries", "net", "neoforged", "neoforge", "21.1.219")
	if err := os.MkdirAll(argsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(argsDir, "win_args.txt"), []byte("-cp ..."), 0o644); err != nil {
		t.Fatal(err)
	}

	inst, err := DetectExistingServer("Mi NeoForge", dir)
	if err != nil {
		t.Fatalf("DetectExistingServer failed: %v", err)
	}
	if inst.LaunchMode != model.LaunchModeArgsFile || inst.Type != model.TypeNeoForge {
		t.Fatalf("unexpected detection: %+v", inst)
	}
}
