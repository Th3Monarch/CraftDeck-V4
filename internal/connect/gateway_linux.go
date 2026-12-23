//go:build linux

package connect

import (
	"fmt"
	"net/netip"
	"os"
	"strconv"
	"strings"
)

// DetectDefaultGatewayIPv4 reads /proc/net/route on Linux to find the lowest-metric IPv4 default gateway.
func DetectDefaultGatewayIPv4() string {
	raw, err := os.ReadFile("/proc/net/route")
	if err != nil {
		return ""
	}
	return parseLinuxProcRoute(string(raw))
}

func parseLinuxProcRoute(content string) string {
	bestMetric := int(^uint(0) >> 1)
	bestGW := ""
	lines := strings.Split(content, "\n")
	for i, line := range lines {
		if i == 0 {
			continue // header
		}
		fields := strings.Fields(line)
		if len(fields) < 8 {
			continue
		}
		if fields[1] != "00000000" {
			continue
		}
		gwHex := fields[2]
		if len(gwHex) != 8 {
			continue
		}
		val, err := strconv.ParseUint(gwHex, 16, 32)
		if err != nil || val == 0 {
			continue
		}
		// /proc/net/route stores IPv4 in little-endian host order.
		ipStr := fmt.Sprintf("%d.%d.%d.%d", byte(val), byte(val>>8), byte(val>>16), byte(val>>24))
		addr, err := netip.ParseAddr(ipStr)
		if err != nil || !addr.Is4() || !IsPrivateIPv4(addr.String()) {
			continue
		}
		metric, err := strconv.Atoi(fields[6])
		if err != nil {
			metric = 9999
		}
		if metric < bestMetric {
			bestMetric = metric
			bestGW = addr.String()
		}
	}
	return bestGW
}
