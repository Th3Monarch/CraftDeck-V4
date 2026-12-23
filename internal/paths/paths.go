package paths

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// EnvHome overrides the default CraftDeck configuration/data directory when set.
const EnvHome = "CRAFTDECK_HOME"

// AppConfigDir returns the platform-appropriate configuration directory for CraftDeck:
//   - If CRAFTDECK_HOME is set, returns its cleaned absolute path.
//   - Windows: %APPDATA%\MinecraftServerManager (preserves existing installs)
//   - Linux: $XDG_CONFIG_HOME/craftdeck (~/.config/craftdeck)
//   - macOS: ~/Library/Application Support/craftdeck (via os.UserConfigDir)
func AppConfigDir() (string, error) {
	if override := strings.TrimSpace(os.Getenv(EnvHome)); override != "" {
		abs, err := filepath.Abs(override)
		if err != nil {
			return filepath.Clean(override), nil
		}
		return filepath.Clean(abs), nil
	}
	cfgDir, err := os.UserConfigDir()
	if err != nil {
		home, herr := os.UserHomeDir()
		if herr != nil {
			return "", err
		}
		cfgDir = filepath.Join(home, ".config")
	}
	if runtime.GOOS == "windows" {
		return filepath.Join(cfgDir, "MinecraftServerManager"), nil
	}
	return filepath.Join(cfgDir, "craftdeck"), nil
}
