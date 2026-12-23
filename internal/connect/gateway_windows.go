//go:build windows

package connect

import (
	"context"
	"net/netip"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// DetectDefaultGatewayIPv4 resolves the lowest-metric IPv4 default gateway on Windows
// using `route print 0.0.0.0` (no shell concatenation, CREATE_NO_WINDOW).
func DetectDefaultGatewayIPv4() string {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "route", "print", "0.0.0.0")
	configureSilentCmd(cmd)
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	return parseWindowsRoutePrint(string(out))
}

func parseWindowsRoutePrint(out string) string {
	bestMetric := int(^uint(0) >> 1)
	bestGW := ""
	for _, rawLine := range strings.Split(out, "\n") {
		fields := strings.Fields(rawLine)
		if len(fields) < 5 {
			continue
		}
		if fields[0] != "0.0.0.0" || fields[1] != "0.0.0.0" {
			continue
		}
		gw, err := netip.ParseAddr(fields[2])
		if err != nil || !gw.Is4() || !IsPrivateIPv4(gw.String()) {
			continue
		}
		metric, err := strconv.Atoi(fields[len(fields)-1])
		if err != nil {
			metric = 9999
		}
		if metric < bestMetric {
			bestMetric = metric
			bestGW = gw.String()
		}
	}
	return bestGW
}
