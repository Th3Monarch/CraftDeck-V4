//go:build linux

package network

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"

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

func hasPkexec() bool {
	_, err := exec.LookPath("pkexec")
	return err == nil
}

func formatLinuxFirewallCmd(backend string, javaPort, bedrockPort int, geyserDetected bool) string {
	switch backend {
	case "ufw":
		if geyserDetected {
			return fmt.Sprintf("sudo ufw allow %d/tcp && sudo ufw allow %d/udp", javaPort, bedrockPort)
		}
		return fmt.Sprintf("sudo ufw allow %d/tcp", javaPort)
	case "firewalld":
		if geyserDetected {
			return fmt.Sprintf("sudo firewall-cmd --permanent --add-port=%d/tcp --add-port=%d/udp && sudo firewall-cmd --reload", javaPort, bedrockPort)
		}
		return fmt.Sprintf("sudo firewall-cmd --permanent --add-port=%d/tcp && sudo firewall-cmd --reload", javaPort)
	default:
		return fmt.Sprintf("sudo ufw allow %d/tcp", javaPort)
	}
}

func normalizePorts(javaPort, bedrockPort int) (int, int) {
	if javaPort <= 0 || javaPort > 65535 {
		javaPort = 25565
	}
	if bedrockPort <= 0 || bedrockPort > 65535 {
		bedrockPort = 19132
	}
	return javaPort, bedrockPort
}

// CheckFirewallRules inspects ufw or firewalld status on Linux and returns exact rule state + manual command fallback.
func CheckFirewallRules(javaPort, bedrockPort int, geyserDetected bool) model.FirewallStatus {
	javaPort, bedrockPort = normalizePorts(javaPort, bedrockPort)
	canPkexec := hasPkexec()

	// 1. Check ufw
	if ufwBin, err := exec.LookPath("ufw"); err == nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		out, runErr := exec.CommandContext(ctx, ufwBin, "status").CombinedOutput()
		cancel()
		text := string(out)
		low := strings.ToLower(text)

		if runErr == nil && strings.Contains(low, "status: inactive") {
			return model.FirewallStatus{
				JavaPort:       javaPort,
				JavaRuleOK:     true,
				GeyserDetected: geyserDetected,
				BedrockPort:    bedrockPort,
				BedrockRuleOK:  true,
				Backend:        "none",
			}
		}
		if runErr == nil && strings.Contains(low, "status: active") {
			javaOK := strings.Contains(low, fmt.Sprintf("%d/tcp", javaPort)) && strings.Contains(low, "allow")
			bedrockOK := !geyserDetected || (strings.Contains(low, fmt.Sprintf("%d/udp", bedrockPort)) && strings.Contains(low, "allow"))
			return model.FirewallStatus{
				JavaPort:       javaPort,
				JavaRuleOK:     javaOK,
				GeyserDetected: geyserDetected,
				BedrockPort:    bedrockPort,
				BedrockRuleOK:  bedrockOK,
				Backend:        "ufw",
				ManualCommand:  formatLinuxFirewallCmd("ufw", javaPort, bedrockPort, geyserDetected),
				CanAutoApply:   canPkexec,
			}
		}
		// ufw requires root to read status
		return model.FirewallStatus{
			JavaPort:       javaPort,
			JavaRuleOK:     false,
			GeyserDetected: geyserDetected,
			BedrockPort:    bedrockPort,
			BedrockRuleOK:  false,
			Backend:        "ufw",
			ManualCommand:  formatLinuxFirewallCmd("ufw", javaPort, bedrockPort, geyserDetected),
			CanAutoApply:   canPkexec,
		}
	}

	// 2. Check firewalld
	if fwdBin, err := exec.LookPath("firewall-cmd"); err == nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		stateOut, stateErr := exec.CommandContext(ctx, fwdBin, "--state").CombinedOutput()
		cancel()
		if stateErr == nil && strings.Contains(strings.ToLower(string(stateOut)), "running") {
			ctx2, cancel2 := context.WithTimeout(context.Background(), 2*time.Second)
			portsOut, portsErr := exec.CommandContext(ctx2, fwdBin, "--list-ports").CombinedOutput()
			cancel2()
			if portsErr != nil {
				return model.FirewallStatus{
					JavaPort:       javaPort,
					JavaRuleOK:     false,
					GeyserDetected: geyserDetected,
					BedrockPort:    bedrockPort,
					BedrockRuleOK:  false,
					Backend:        "firewalld",
					ManualCommand:  formatLinuxFirewallCmd("firewalld", javaPort, bedrockPort, geyserDetected),
					CanAutoApply:   canPkexec,
				}
			}
			portsText := " " + strings.ToLower(strings.TrimSpace(string(portsOut))) + " "
			javaOK := strings.Contains(portsText, fmt.Sprintf(" %d/tcp ", javaPort))
			bedrockOK := !geyserDetected || strings.Contains(portsText, fmt.Sprintf(" %d/udp ", bedrockPort))
			return model.FirewallStatus{
				JavaPort:       javaPort,
				JavaRuleOK:     javaOK,
				GeyserDetected: geyserDetected,
				BedrockPort:    bedrockPort,
				BedrockRuleOK:  bedrockOK,
				Backend:        "firewalld",
				ManualCommand:  formatLinuxFirewallCmd("firewalld", javaPort, bedrockPort, geyserDetected),
				CanAutoApply:   canPkexec,
			}
		}
	}

	return model.FirewallStatus{
		JavaPort:       javaPort,
		JavaRuleOK:     true,
		GeyserDetected: geyserDetected,
		BedrockPort:    bedrockPort,
		BedrockRuleOK:  true,
		Backend:        "none",
	}
}

// AllowFirewallPorts opens the server ports on ufw or firewalld via pkexec (graphical privilege prompt).
func AllowFirewallPorts(javaPort, bedrockPort int, geyserDetected bool, _ string) error {
	if javaPort < 1024 || javaPort > 65535 {
		return fmt.Errorf("puerto Java no válido (%d): debe estar entre 1024 y 65535", javaPort)
	}
	if geyserDetected && (bedrockPort < 1024 || bedrockPort > 65535) {
		return fmt.Errorf("puerto Bedrock no válido (%d): debe estar entre 1024 y 65535", bedrockPort)
	}

	st := CheckFirewallRules(javaPort, bedrockPort, geyserDetected)
	if st.Backend == "none" {
		return nil
	}
	pkexecBin, err := exec.LookPath("pkexec")
	if err != nil {
		return fmt.Errorf("pkexec no está disponible. Ejecuta manualmente en terminal: %s", st.ManualCommand)
	}

	run := func(bin string, args ...string) error {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		fullArgs := append([]string{bin}, args...)
		cmd := exec.CommandContext(ctx, pkexecBin, fullArgs...)
		out, err := cmd.CombinedOutput()
		if err != nil {
			msg := strings.TrimSpace(string(out))
			if msg == "" {
				msg = err.Error()
			}
			return fmt.Errorf("%s — comando manual: %s", msg, st.ManualCommand)
		}
		return nil
	}

	switch st.Backend {
	case "ufw":
		ufwBin, err := exec.LookPath("ufw")
		if err != nil {
			return fmt.Errorf("no se encontró ufw — ejecuta: %s", st.ManualCommand)
		}
		if err := run(ufwBin, "allow", fmt.Sprintf("%d/tcp", javaPort)); err != nil {
			return err
		}
		if geyserDetected {
			if err := run(ufwBin, "allow", fmt.Sprintf("%d/udp", bedrockPort)); err != nil {
				return err
			}
		}
		return nil
	case "firewalld":
		fwdBin, err := exec.LookPath("firewall-cmd")
		if err != nil {
			return fmt.Errorf("no se encontró firewall-cmd — ejecuta: %s", st.ManualCommand)
		}
		if err := run(fwdBin, "--permanent", fmt.Sprintf("--add-port=%d/tcp", javaPort)); err != nil {
			return err
		}
		if geyserDetected {
			if err := run(fwdBin, "--permanent", fmt.Sprintf("--add-port=%d/udp", bedrockPort)); err != nil {
				return err
			}
		}
		return run(fwdBin, "--reload")
	default:
		return fmt.Errorf("firewall no soportado automáticamente — comando manual: %s", st.ManualCommand)
	}
}

// RemoveFirewallPorts is a safe no-op on Linux so deleting a server does not trigger unexpected pkexec prompts.
func RemoveFirewallPorts(_, _ int, _ bool) error {
	return nil
}
