//go:build windows

package network

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
	"unicode/utf16"

	"golang.org/x/sys/windows/registry"

	"minecraft-server-manager/internal/model"
)

func findRadminInstallDirFromRegistry() string {
	roots := []string{
		`SOFTWARE\WOW6432Node\Microsoft\Windows\CurrentVersion\Uninstall`,
		`SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall`,
	}
	for _, rootPath := range roots {
		k, err := registry.OpenKey(registry.LOCAL_MACHINE, rootPath, registry.ENUMERATE_SUB_KEYS)
		if err != nil {
			continue
		}
		names, _ := k.ReadSubKeyNames(-1)
		_ = k.Close()
		for _, sub := range names {
			sk, err := registry.OpenKey(registry.LOCAL_MACHINE, rootPath+`\`+sub, registry.QUERY_VALUE)
			if err != nil {
				continue
			}
			dn, _, _ := sk.GetStringValue("DisplayName")
			loc, _, _ := sk.GetStringValue("InstallLocation")
			_ = sk.Close()
			if strings.Contains(strings.ToLower(dn), "radmin vpn") && strings.TrimSpace(loc) != "" {
				if info, err := os.Stat(strings.TrimSpace(loc)); err == nil && info.IsDir() {
					return strings.TrimSpace(loc)
				}
			}
		}
	}
	return ""
}

func encodePowerShellUTF16LE(script string) string {
	u16 := utf16.Encode([]rune(script))
	buf := make([]byte, len(u16)*2)
	for i, v := range u16 {
		binary.LittleEndian.PutUint16(buf[i*2:], v)
	}
	return base64.StdEncoding.EncodeToString(buf)
}

func hasWinget() bool {
	_, err := exec.LookPath("winget")
	return err == nil
}

// InstallVPNProvider installs official signed Tailscale or Radmin VPN via Windows winget.
func InstallVPNProvider(ctx context.Context, provider string) error {
	if !hasWinget() {
		return errors.New("winget no está disponible en este Windows; usa el enlace oficial de descarga")
	}
	var pkgID string
	switch strings.ToLower(strings.TrimSpace(provider)) {
	case "tailscale":
		pkgID = "Tailscale.Tailscale"
	case "radmin":
		pkgID = "Famatech.RadminVPN"
	default:
		return fmt.Errorf("proveedor VPN no soportado: %s", provider)
	}

	runCtx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	// Allow normal installer UI/UAC prompt when installing system VPN drivers
	cmd := exec.CommandContext(
		runCtx,
		"winget", "install",
		"--id", pkgID,
		"--source", "winget",
		"--accept-package-agreements",
		"--accept-source-agreements",
		"--disable-interactivity",
	)
	configureSilentCmd(cmd)
	out, err := cmd.CombinedOutput()
	if err != nil {
		rawOut := StripANSI(string(out))
		lowOut := strings.ToLower(rawOut)
		// winget exit 0x8a15002b (-1978335189) means the package is already installed and up to date.
		if strings.Contains(lowOut, "already installed") || strings.Contains(lowOut, "no available upgrade found") || strings.Contains(strings.ToLower(err.Error()), "8a15002b") {
			return nil
		}
		msg := strings.TrimSpace(rawOut)
		if len(msg) > 220 {
			msg = msg[len(msg)-220:]
		}
		return fmt.Errorf("no se pudo instalar %s con winget (%v): %s", pkgID, err, msg)
	}
	return nil
}

func netshRuleExists(ruleName string) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "netsh", "advfirewall", "firewall", "show", "rule", "name="+ruleName)
	configureSilentCmd(cmd)
	err := cmd.Run()
	return err == nil
}

// CheckFirewallRules inspects whether CraftDeck's Windows Firewall inbound rules exist for the server ports.
func CheckFirewallRules(javaPort, bedrockPort int, geyserDetected bool) model.FirewallStatus {
	if javaPort <= 0 || javaPort > 65535 {
		javaPort = 25565
	}
	if bedrockPort <= 0 || bedrockPort > 65535 {
		bedrockPort = 19132
	}
	javaRule := fmt.Sprintf("CraftDeck Minecraft Java TCP %d", javaPort)
	st := model.FirewallStatus{
		JavaPort:       javaPort,
		JavaRuleOK:     netshRuleExists(javaRule),
		GeyserDetected: geyserDetected,
		BedrockPort:    bedrockPort,
	}
	if geyserDetected {
		bedrockRule := fmt.Sprintf("CraftDeck Minecraft Bedrock UDP %d", bedrockPort)
		st.BedrockRuleOK = netshRuleExists(bedrockRule)
	}
	return st
}

// AllowFirewallPorts prompts UAC once via PowerShell to create inbound Windows Defender Firewall rules
// for the server's validated numeric TCP Java port (and UDP Bedrock port when Geyser is installed).
func AllowFirewallPorts(javaPort, bedrockPort int, geyserDetected bool) error {
	if javaPort <= 0 || javaPort > 65535 {
		return errors.New("puerto Java inválido")
	}
	if bedrockPort <= 0 || bedrockPort > 65535 {
		bedrockPort = 19132
	}

	// Strictly numeric ports only — zero untrusted strings interpolated into elevated shell commands.
	javaRule := fmt.Sprintf("CraftDeck Minecraft Java TCP %d", javaPort)
	cmds := []string{
		fmt.Sprintf(`netsh advfirewall firewall delete rule name="%s" >$null 2>&1`, javaRule),
		fmt.Sprintf(`netsh advfirewall firewall add rule name="%s" dir=in action=allow protocol=TCP localport=%d profile=any`, javaRule, javaPort),
	}
	if geyserDetected {
		bedrockRule := fmt.Sprintf("CraftDeck Minecraft Bedrock UDP %d", bedrockPort)
		cmds = append(cmds,
			fmt.Sprintf(`netsh advfirewall firewall delete rule name="%s" >$null 2>&1`, bedrockRule),
			fmt.Sprintf(`netsh advfirewall firewall add rule name="%s" dir=in action=allow protocol=UDP localport=%d profile=any`, bedrockRule, bedrockPort),
		)
	}

	innerScript := strings.Join(cmds, "; ")
	encoded := encodePowerShellUTF16LE(innerScript)
	wrapper := fmt.Sprintf(
		`Start-Process -FilePath "powershell.exe" -Verb RunAs -WindowStyle Hidden -Wait -ArgumentList "-NoProfile","-ExecutionPolicy","Bypass","-EncodedCommand","%s"`,
		encoded,
	)

	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "powershell.exe", "-NoProfile", "-NonInteractive", "-Command", wrapper)
	configureSilentCmd(cmd)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("permiso de Firewall cancelado o fallido: %s", strings.TrimSpace(string(out)))
	}

	check := CheckFirewallRules(javaPort, bedrockPort, geyserDetected)
	if !check.JavaRuleOK || (geyserDetected && !check.BedrockRuleOK) {
		return errors.New("no se pudieron verificar las reglas en Windows Firewall (¿aceptaste el permiso de administrador?)")
	}
	return nil
}
