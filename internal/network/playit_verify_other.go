//go:build !windows

package network

func verifyPlayitBinarySignature(_ string) error {
	return nil
}
