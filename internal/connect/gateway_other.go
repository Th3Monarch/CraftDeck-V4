//go:build !windows && !linux

package connect

// DetectDefaultGatewayIPv4 returns "" on platforms without a built-in gateway reader.
func DetectDefaultGatewayIPv4() string {
	return ""
}
