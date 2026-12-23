//go:build !windows && !linux

package network

import (
	"context"
	"errors"

	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/model"
)

func hasWinget() bool {
	return false
}

func findRadminInstallDirFromRegistry() string {
	return ""
}

func InstallVPNProvider(_ context.Context, _ string) error {
	return errors.New("instalación automática solo disponible en Windows")
}

func CheckFirewallRules(javaPort, bedrockPort int, geyserDetected bool) model.FirewallStatus {
	return model.FirewallStatus{
		JavaPort:       javaPort,
		JavaRuleOK:     true,
		GeyserDetected: geyserDetected,
		BedrockPort:    bedrockPort,
		BedrockRuleOK:  true,
		Backend:        "none",
	}
}

func AllowFirewallPorts(_, _ int, _ bool, _ string) error {
	return errors.New("asistente de firewall no disponible en este sistema operativo")
}

func RemoveFirewallPorts(_, _ int, _ bool) error {
	return nil
}
