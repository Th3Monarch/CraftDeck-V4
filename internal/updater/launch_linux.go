//go:build linux

package updater

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
)

// IsAppImage returns true when CraftDeck is executing from a writable AppImage file.
func IsAppImage() bool {
	target := os.Getenv("APPIMAGE")
	if target == "" {
		return false
	}
	info, err := os.Stat(target)
	if err != nil || info.IsDir() {
		return false
	}
	// Quick writability probe on the parent directory for atomic rename replacement.
	f, err := os.CreateTemp(filepath.Dir(target), ".craftdeck-writecheck-*")
	if err != nil {
		return false
	}
	name := f.Name()
	_ = f.Close()
	_ = os.Remove(name)
	return true
}

// CanAutoUpdatePlatform reports whether 1-click self-update is supported for this Linux install mode.
func CanAutoUpdatePlatform() bool {
	return IsAppImage()
}

// LaunchNSISUpdate is unavailable on Linux.
func LaunchNSISUpdate(_ string) error {
	return errors.New("instalador NSIS solo disponible en Windows")
}

// CleanupOldPortableExe is a no-op on Linux.
func CleanupOldPortableExe() {}

// ApplyPortableExeUpdate is unavailable on Linux.
func ApplyPortableExeUpdate(_ string) error {
	return errors.New("auto-actualización portable solo disponible en Windows")
}

// ApplyAppImageUpdate atomically replaces the running AppImage with the SHA-256-verified file and relaunches it.
func ApplyAppImageUpdate(downloadedPath string) error {
	target := os.Getenv("APPIMAGE")
	if target == "" {
		return errors.New("auto-actualización en Linux disponible solo para la versión AppImage (para .deb descarga el release)")
	}
	if _, err := os.Stat(downloadedPath); err != nil {
		return err
	}

	absTarget, err := filepath.Abs(target)
	if err != nil {
		return err
	}
	dir := filepath.Dir(absTarget)
	tmpFile, err := os.CreateTemp(dir, ".craftdeck-update-*.AppImage.tmp")
	if err != nil {
		return fmt.Errorf("no se pudo crear archivo temporal en %s: %w", dir, err)
	}
	tmpPath := tmpFile.Name()

	src, err := os.Open(downloadedPath)
	if err != nil {
		_ = tmpFile.Close()
		_ = os.Remove(tmpPath)
		return err
	}
	_, copyErr := io.Copy(tmpFile, src)
	_ = src.Close()
	closeErr := tmpFile.Close()
	if copyErr != nil {
		_ = os.Remove(tmpPath)
		return copyErr
	}
	if closeErr != nil {
		_ = os.Remove(tmpPath)
		return closeErr
	}
	if err := os.Chmod(tmpPath, 0o755); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	if err := os.Rename(tmpPath, absTarget); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("no se pudo reemplazar el AppImage: %w", err)
	}
	_ = os.Remove(downloadedPath)

	cmd := exec.Command(absTarget)
	cmd.SysProcAttr = &syscall.SysProcAttr{
		Setsid: true,
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("AppImage actualizado pero no se pudo relanzar: %w", err)
	}
	return cmd.Process.Release()
}
