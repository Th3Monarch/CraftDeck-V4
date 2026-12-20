package paths

import (
	"os"
	"path/filepath"
	"runtime"
)

// AppConfigDir returns the platform-appropriate configuration directory for CraftDeck:
//   - Windows: %APPDATA%\MinecraftServerManager (preserves existing installs)
//   - Linux/macOS: $XDG_CONFIG_HOME/craftdeck (~/.config/craftdeck)
func AppConfigDir() (string, error) {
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
