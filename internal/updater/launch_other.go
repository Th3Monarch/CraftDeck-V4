//go:build !windows && !linux

package updater

import "errors"

func CanAutoUpdatePlatform() bool {
	return false
}

func LaunchNSISUpdate(_ string) error {
	return errors.New("actualización automática solo disponible en Windows NSIS o Linux AppImage")
}

func ApplyAppImageUpdate(_ string) error {
	return errors.New("actualización automática AppImage solo disponible en Linux")
}

func CleanupOldPortableExe() {}

func ApplyPortableExeUpdate(_ string) error {
	return errors.New("actualización automática portable solo disponible en Windows")
}
