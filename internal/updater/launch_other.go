//go:build !windows

package updater

import "errors"

// LaunchNSISUpdate is only supported on Windows NSIS installations.
func LaunchNSISUpdate(_ string) error {
	return errors.New("actualización automática NSIS solo disponible en Windows")
}
