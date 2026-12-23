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
	"path/filepath"
	"strings"
	"time"
	"unicode/utf16"

	"golang.org/x/sys/windows/registry"

	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/model"
)

func windowsSystemRoot() string {
	root := strings.TrimSpace(os.Getenv("SystemRoot"))
	if root != "" && filepath.IsAbs(root) {
		if info, err := os.Stat(root); err == nil && info.IsDir() {
			return filepath.Clean(root)
		}
	}
	return `C:\Windows`
}

func windowsPowerShellPath() string {
	return filepath.Join(windowsSystemRoot(), "System32", "WindowsPowerShell", "v1.0", "powershell.exe")
}

func windowsNetshPath() string {
	return filepath.Join(windowsSystemRoot(), "System32", "netsh.exe")
}

func psSingleQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "''") + "'"
}

func validateFirewallJavaProgram(javaProgram string) string {
	clean := filepath.Clean(strings.TrimSpace(javaProgram))
	if clean == "" || !filepath.IsAbs(clean) || strings.ContainsAny(clean, "\"\r\n\x00") {
		return ""
	}
	if !strings.EqualFold(filepath.Ext(clean), ".exe") {
		return ""
	}
	info, err := os.Stat(clean)
	if err != nil || info.IsDir() || !info.Mode().IsRegular() {
		return ""
	}
	return clean
}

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
	cmd := exec.CommandContext(ctx, windowsNetshPath(), "advfirewall", "firewall", "show", "rule", "name="+ruleName)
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
		Backend:        "windows",
		CanAutoApply:   true,
	}
	if geyserDetected {
		bedrockRule := fmt.Sprintf("CraftDeck Minecraft Bedrock UDP %d", bedrockPort)
		st.BedrockRuleOK = netshRuleExists(bedrockRule)
	}
	return st
}

// AllowFirewallPorts prompts UAC once via PowerShell (using full System32 paths) to create inbound
// Private-network Windows Defender Firewall rules for validated unprivileged ports (>=1024),
// scoped to javaProgram when provided.
func AllowFirewallPorts(javaPort, bedrockPort int, geyserDetected bool, javaProgram string) error {
	if javaPort < 1024 || javaPort > 65535 {
		return errors.New("puerto Java inválido o privilegiado (usa un puerto entre 1024 y 65535)")
	}
	if geyserDetected {
		if bedrockPort < 1024 || bedrockPort > 65535 {
			return errors.New("puerto Bedrock inválido o privilegiado (usa un puerto entre 1024 y 65535)")
		}
	} else if bedrockPort < 1024 || bedrockPort > 65535 {
		bedrockPort = 19132
	}

	psExe := windowsPowerShellPath()
	netshExe := windowsNetshPath()
	netshCmdPrefix := "& " + psSingleQuote(netshExe)
	progClause := ""
	if safeProg := validateFirewallJavaProgram(javaProgram); safeProg != "" {
		progClause = fmt.Sprintf(` "program=%s"`, safeProg)
	}

	// Strictly validated numeric ports & System32 executables, profile=private only.
	javaRule := fmt.Sprintf("CraftDeck Minecraft Java TCP %d", javaPort)
	cmds := []string{
		fmt.Sprintf(`%s advfirewall firewall delete rule name="%s" >$null 2>&1`, netshCmdPrefix, javaRule),
		fmt.Sprintf(`%s advfirewall firewall add rule name="%s" dir=in action=allow protocol=TCP localport=%d profile=private%s`, netshCmdPrefix, javaRule, javaPort, progClause),
	}
	if geyserDetected {
		bedrockRule := fmt.Sprintf("CraftDeck Minecraft Bedrock UDP %d", bedrockPort)
		cmds = append(cmds,
			fmt.Sprintf(`%s advfirewall firewall delete rule name="%s" >$null 2>&1`, netshCmdPrefix, bedrockRule),
			fmt.Sprintf(`%s advfirewall firewall add rule name="%s" dir=in action=allow protocol=UDP localport=%d profile=private%s`, netshCmdPrefix, bedrockRule, bedrockPort, progClause),
		)
	}

	innerScript := strings.Join(cmds, "; ")
	encoded := encodePowerShellUTF16LE(innerScript)
	wrapper := fmt.Sprintf(
		`Start-Process -FilePath %s -Verb RunAs -WindowStyle Hidden -Wait -ArgumentList "-NoProfile","-ExecutionPolicy","Bypass","-EncodedCommand","%s"`,
		psSingleQuote(psExe),
		encoded,
	)

	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, psExe, "-NoProfile", "-NonInteractive", "-Command", wrapper)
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

// RemoveFirewallPorts cleans up CraftDeck inbound firewall rules for the given ports when they exist.
func RemoveFirewallPorts(javaPort, bedrockPort int, geyserDetected bool) error {
	if javaPort < 1024 || javaPort > 65535 {
		return nil
	}
	javaRule := fmt.Sprintf("CraftDeck Minecraft Java TCP %d", javaPort)
	hasJava := netshRuleExists(javaRule)
	hasBedrock := false
	bedrockRule := ""
	if geyserDetected && bedrockPort >= 1024 && bedrockPort <= 65535 {
		bedrockRule = fmt.Sprintf("CraftDeck Minecraft Bedrock UDP %d", bedrockPort)
		hasBedrock = netshRuleExists(bedrockRule)
	}
	if !hasJava && !hasBedrock {
		return nil
	}

	psExe := windowsPowerShellPath()
	netshCmdPrefix := "& " + psSingleQuote(windowsNetshPath())
	var cmds []string
	if hasJava {
		cmds = append(cmds, fmt.Sprintf(`%s advfirewall firewall delete rule name="%s" >$null 2>&1`, netshCmdPrefix, javaRule))
	}
	if hasBedrock {
		cmds = append(cmds, fmt.Sprintf(`%s advfirewall firewall delete rule name="%s" >$null 2>&1`, netshCmdPrefix, bedrockRule))
	}
	innerScript := strings.Join(cmds, "; ")
	encoded := encodePowerShellUTF16LE(innerScript)
	wrapper := fmt.Sprintf(
		`Start-Process -FilePath %s -Verb RunAs -WindowStyle Hidden -Wait -ArgumentList "-NoProfile","-ExecutionPolicy","Bypass","-EncodedCommand","%s"`,
		psSingleQuote(psExe),
		encoded,
	)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, psExe, "-NoProfile", "-NonInteractive", "-Command", wrapper)
	configureSilentCmd(cmd)
	_, err := cmd.CombinedOutput()
	return err
}
