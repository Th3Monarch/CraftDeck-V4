//go:build windows

package updater

import (
	"os"
	"os/exec"
	"syscall"
)

const createNewProcessGroup = 0x00000200

// CanAutoUpdatePlatform reports whether 1-click NSIS self-update is supported.
func CanAutoUpdatePlatform() bool {
	return IsNSISInstalled()
}

// ApplyAppImageUpdate is only available on Linux AppImage installations.
func ApplyAppImageUpdate(_ string) error {
	return os.ErrInvalid
}

// LaunchNSISUpdate launches the verified NSIS Setup installer silently with /RELAUNCH detached from CraftDeck.
func LaunchNSISUpdate(installerPath string) error {
	if _, err := os.Stat(installerPath); err != nil {
		return err
	}
	cmd := exec.Command(installerPath, "/S", "/RELAUNCH")
	cmd.SysProcAttr = &syscall.SysProcAttr{
		CreationFlags: createNewProcessGroup,
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}
