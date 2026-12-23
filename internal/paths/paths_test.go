package paths

import (
	"path/filepath"
	"runtime"
	"testing"
)

func TestAppConfigDirDefault(t *testing.T) {
	t.Setenv(EnvHome, "")
	dir, err := AppConfigDir()
	if err != nil {
		t.Fatalf("AppConfigDir() error = %v", err)
	}
	wantBase := "craftdeck"
	if runtime.GOOS == "windows" {
		wantBase = "MinecraftServerManager"
	}
	if filepath.Base(dir) != wantBase {
		t.Fatalf("AppConfigDir() = %q, want base %q", dir, wantBase)
	}
}

func TestAppConfigDirEnvOverride(t *testing.T) {
	custom := filepath.Join(t.TempDir(), "custom-home")
	t.Setenv(EnvHome, custom)
	dir, err := AppConfigDir()
	if err != nil {
		t.Fatalf("AppConfigDir() error = %v", err)
	}
	want, err := filepath.Abs(custom)
	if err != nil {
		t.Fatal(err)
	}
	if dir != filepath.Clean(want) {
		t.Fatalf("AppConfigDir() = %q, want %q", dir, filepath.Clean(want))
	}
}
