package network

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/model"
)

var tailscaleAuthURLRe = regexp.MustCompile(`https://login\.tailscale\.com/[A-Za-z0-9/_?=&.-]+`)

// IsAddrListening checks whether a specific IPv4/IPv6 address and TCP port accepts connections right now.
func IsAddrListening(ip string, port int) bool {
	ip = strings.TrimSpace(ip)
	if ip == "" || net.ParseIP(ip) == nil || port <= 0 || port > 65535 {
		return false
	}
	conn, err := net.DialTimeout("tcp", net.JoinHostPort(ip, strconv.Itoa(port)), 400*time.Millisecond)
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}

type tailscaleStatusJSON struct {
	BackendState string `json:"BackendState"`
	Self         *struct {
		HostName     string   `json:"HostName"`
		DNSName      string   `json:"DNSName"`
		TailscaleIPs []string `json:"TailscaleIPs"`
		Online       bool     `json:"Online"`
	} `json:"Self"`
	Peer map[string]struct {
		HostName     string   `json:"HostName"`
		DNSName      string   `json:"DNSName"`
		OS           string   `json:"OS"`
		TailscaleIPs []string `json:"TailscaleIPs"`
		Online       bool     `json:"Online"`
		Relay        string   `json:"Relay"`
		CurAddr      string   `json:"CurAddr"`
	} `json:"Peer"`
}

func firstIPv4(ips []string) string {
	for _, s := range ips {
		ip := net.ParseIP(strings.TrimSpace(s))
		if ip != nil && ip.To4() != nil {
			return ip.To4().String()
		}
	}
	return ""
}

// ParseTailscaleStatusJSON turns the output of `tailscale status --json` into a clean VPNProviderStatus.
func ParseTailscaleStatusJSON(raw []byte, javaPort, bedrockPort int, geyserDetected bool) (model.VPNProviderStatus, error) {
	var parsed tailscaleStatusJSON
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return model.VPNProviderStatus{}, err
	}

	if javaPort <= 0 || javaPort > 65535 {
		javaPort = 25565
	}
	if bedrockPort <= 0 || bedrockPort > 65535 {
		bedrockPort = 19132
	}

	st := model.VPNProviderStatus{
		ID:        "tailscale",
		Name:      "Tailscale",
		Installed: true,
		Peers:     []model.VPNPeer{},
	}

	switch strings.ToLower(strings.TrimSpace(parsed.BackendState)) {
	case "running":
		st.Connected = true
		st.StateLabel = "connected"
	case "needslogin", "needsmachineauth":
		st.Connected = false
		st.StateLabel = "needs_login"
		st.Detail = "Tailscale instalado — inicia sesión para activar tu red privada"
	default:
		st.Connected = false
		st.StateLabel = "disconnected"
		st.Detail = "Tailscale instalado pero desconectado"
	}

	if parsed.Self != nil {
		if ip := firstIPv4(parsed.Self.TailscaleIPs); ip != "" {
			st.IP = ip
			st.JavaAddress = fmt.Sprintf("%s:%d", ip, javaPort)
			if geyserDetected {
				st.BedrockAddress = fmt.Sprintf("%s:%d", ip, bedrockPort)
			}
		}
		if dns := strings.TrimSuffix(strings.TrimSpace(parsed.Self.DNSName), "."); dns != "" {
			st.MagicDNS = dns
			st.MagicDNSAddress = fmt.Sprintf("%s:%d", dns, javaPort)
		}
	}

	if len(parsed.Peer) > 0 {
		peers := make([]model.VPNPeer, 0, len(parsed.Peer))
		for _, peer := range parsed.Peer {
			name := strings.TrimSpace(peer.HostName)
			if name == "" {
				name = strings.TrimSuffix(strings.TrimSpace(peer.DNSName), ".")
			}
			if name == "" {
				continue
			}
			relay := ""
			if peer.CurAddr == "" && peer.Relay != "" {
				relay = peer.Relay
			}
			peers = append(peers, model.VPNPeer{
				Name:   name,
				IP:     firstIPv4(peer.TailscaleIPs),
				OS:     peer.OS,
				Online: peer.Online,
				Relay:  relay,
			})
		}
		sort.Slice(peers, func(i, j int) bool {
			if peers[i].Online != peers[j].Online {
				return peers[i].Online
			}
			return strings.ToLower(peers[i].Name) < strings.ToLower(peers[j].Name)
		})
		if len(peers) > 20 {
			peers = peers[:20]
		}
		st.Peers = peers
	}

	if st.Connected && st.IP != "" {
		st.Detail = "Conectado · PC + Móvil (Android/iOS) · Java TCP + Bedrock UDP"
	}
	return st, nil
}

func findTailscaleBinary() string {
	if p, err := exec.LookPath("tailscale"); err == nil {
		return p
	}
	if runtime.GOOS == "windows" {
		candidates := []string{
			filepath.Join(os.Getenv("ProgramFiles"), "Tailscale", "tailscale.exe"),
			filepath.Join(os.Getenv("ProgramFiles(x86)"), "Tailscale", "tailscale.exe"),
			filepath.Join(os.Getenv("LOCALAPPDATA"), "Tailscale", "tailscale.exe"),
		}
		for _, c := range candidates {
			if c != "" {
				if info, err := os.Stat(c); err == nil && !info.IsDir() {
					return c
				}
			}
		}
	}
	return ""
}

func findRadminGUI() string {
	if runtime.GOOS != "windows" {
		return ""
	}
	dirs := []string{
		filepath.Join(os.Getenv("ProgramFiles(x86)"), "Radmin VPN"),
		filepath.Join(os.Getenv("ProgramFiles"), "Radmin VPN"),
	}
	if regDir := findRadminInstallDirFromRegistry(); regDir != "" {
		dirs = append([]string{regDir}, dirs...)
	}
	exeNames := []string{"RvRvpnGui.exe", "RvGuiStarter.exe", "RvGUI.exe", "Radmin.exe"}
	for _, d := range dirs {
		if d == "" {
			continue
		}
		for _, exe := range exeNames {
			cand := filepath.Join(d, exe)
			if info, err := os.Stat(cand); err == nil && !info.IsDir() {
				return cand
			}
		}
	}
	return ""
}

// InspectTailscale queries `tailscale status --json` (even when it exits non-zero while Stopped/NeedsLogin).
func InspectTailscale(javaPort, bedrockPort int, geyserDetected bool) model.VPNProviderStatus {
	if javaPort <= 0 || javaPort > 65535 {
		javaPort = 25565
	}
	if bedrockPort <= 0 || bedrockPort > 65535 {
		bedrockPort = 19132
	}

	bin := findTailscaleBinary()
	if bin != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		cmd := exec.CommandContext(ctx, bin, "status", "--json")
		configureSilentCmd(cmd)
		// NOTE: `tailscale status --json` prints valid JSON to stdout even when exiting with status 1 (Stopped/NeedsLogin).
		out, _ := cmd.Output()
		cancel()
		if len(out) > 0 {
			if parsed, perr := ParseTailscaleStatusJSON(out, javaPort, bedrockPort, geyserDetected); perr == nil {
				if parsed.Connected && parsed.IP != "" {
					parsed.PortReachable = IsAddrListening(parsed.IP, javaPort)
				}
				return parsed
			}
		}
		return model.VPNProviderStatus{
			ID:         "tailscale",
			Name:       "Tailscale",
			Installed:  true,
			Connected:  false,
			StateLabel: "disconnected",
			Peers:      []model.VPNPeer{},
			Detail:     "Tailscale instalado pero el servicio está detenido o sin sesión",
		}
	}

	// Fallback: check OS network interfaces in case Tailscale is running without CLI in standard paths
	for _, v := range DetectVirtualNetworks(javaPort) {
		if v.Provider == "Tailscale" {
			st := model.VPNProviderStatus{
				ID:            "tailscale",
				Name:          "Tailscale",
				Installed:     true,
				Connected:     true,
				StateLabel:    "connected",
				IP:            v.IP,
				JavaAddress:   v.Address,
				PortReachable: IsAddrListening(v.IP, javaPort),
				Peers:         []model.VPNPeer{},
				Detail:        "Conectado · PC + Móvil (Android/iOS) · Java TCP + Bedrock UDP",
			}
			if geyserDetected {
				st.BedrockAddress = fmt.Sprintf("%s:%d", v.IP, bedrockPort)
			}
			return st
		}
	}

	return model.VPNProviderStatus{
		ID:         "tailscale",
		Name:       "Tailscale",
		Installed:  false,
		Connected:  false,
		StateLabel: "not_installed",
		Peers:      []model.VPNPeer{},
		Detail:     "Gratis · PC + Android/iOS + Mac · Ideal para Java + Bedrock Crossplay",
	}
}

// InspectRadmin checks whether Radmin VPN is installed and whether a 26.x virtual adapter is active.
func InspectRadmin(javaPort, bedrockPort int, geyserDetected bool) model.VPNProviderStatus {
	if javaPort <= 0 || javaPort > 65535 {
		javaPort = 25565
	}
	if bedrockPort <= 0 || bedrockPort > 65535 {
		bedrockPort = 19132
	}

	guiPath := findRadminGUI()
	for _, v := range DetectVirtualNetworks(javaPort) {
		if v.Provider == "Radmin VPN" {
			st := model.VPNProviderStatus{
				ID:            "radmin",
				Name:          "Radmin VPN",
				Installed:     true,
				Connected:     true,
				StateLabel:    "connected",
				IP:            v.IP,
				JavaAddress:   v.Address,
				PortReachable: IsAddrListening(v.IP, javaPort),
				Peers:         []model.VPNPeer{},
				Detail:        "Conectado · PC Windows · Sin cuentas · Java TCP + Bedrock UDP",
			}
			if geyserDetected {
				st.BedrockAddress = fmt.Sprintf("%s:%d", v.IP, bedrockPort)
			}
			return st
		}
	}

	if guiPath != "" {
		return model.VPNProviderStatus{
			ID:         "radmin",
			Name:       "Radmin VPN",
			Installed:  true,
			Connected:  false,
			StateLabel: "disconnected",
			Peers:      []model.VPNPeer{},
			Detail:     "Radmin VPN instalado — ábrelo y enciende tu red virtual",
		}
	}

	return model.VPNProviderStatus{
		ID:         "radmin",
		Name:       "Radmin VPN",
		Installed:  false,
		Connected:  false,
		StateLabel: "not_installed",
		Peers:      []model.VPNPeer{},
		Detail:     "Gratis · PC Windows sin cuentas · Crea una red con nombre y contraseña",
	}
}

// GetVPNOverview inspects Tailscale, Radmin VPN, Windows Firewall rules, and winget availability concurrently for fast UI loading.
func (m *Manager) GetVPNOverview(javaPort, bedrockPort int, geyserDetected bool) model.VPNOverview {
	var (
		ts     model.VPNProviderStatus
		rv     model.VPNProviderStatus
		fw     model.FirewallStatus
		winget bool
		wg     sync.WaitGroup
	)
	wg.Add(4)
	go func() { defer wg.Done(); ts = InspectTailscale(javaPort, bedrockPort, geyserDetected) }()
	go func() { defer wg.Done(); rv = InspectRadmin(javaPort, bedrockPort, geyserDetected) }()
	go func() { defer wg.Done(); fw = CheckFirewallRules(javaPort, bedrockPort, geyserDetected) }()
	go func() { defer wg.Done(); winget = hasWinget() }()
	wg.Wait()

	return model.VPNOverview{
		Tailscale:       ts,
		Radmin:          rv,
		Firewall:        fw,
		WingetAvailable: winget,
	}
}

// ConnectTailscale launches the Tailscale desktop client (on Windows) and runs `tailscale up` non-blockingly,
// returning a login URL if browser authentication is required.
func ConnectTailscale() (string, error) {
	bin := findTailscaleBinary()
	if bin == "" {
		return "", errors.New("Tailscale no está instalado en este equipo")
	}

	// On Windows, always ensure tailscale-ipn.exe is running so the user can also control Tailscale cleanly without admin rights.
	if runtime.GOOS == "windows" {
		ipn := filepath.Join(filepath.Dir(bin), "tailscale-ipn.exe")
		if info, err := os.Stat(ipn); err == nil && !info.IsDir() {
			guiCmd := exec.Command(ipn)
			_ = guiCmd.Start()
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), 7*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "up", "--timeout=6s")
	configureSilentCmd(cmd)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return "", err
	}
	cmd.Stderr = cmd.Stdout
	if err := cmd.Start(); err != nil {
		return "", fmt.Errorf("no se pudo ejecutar tailscale up: %w", err)
	}

	var authURL string
	var lines []string
	sc := bufio.NewScanner(stdout)
	for sc.Scan() {
		line := strings.TrimSpace(StripANSI(sc.Text()))
		if line != "" {
			lines = append(lines, line)
		}
		if m := tailscaleAuthURLRe.FindString(line); m != "" {
			authURL = m
			break
		}
	}
	runErr := cmd.Wait()
	if authURL != "" {
		return authURL, nil
	}
	// Verify whether Tailscale actually transitioned to Running even if `tailscale up` printed warnings.
	if st := InspectTailscale(25565, 19132, false); st.Connected {
		return "", nil
	}
	if runErr != nil {
		joined := strings.ToLower(strings.Join(lines, " "))
		if strings.Contains(joined, "access is denied") || strings.Contains(joined, "permission") || strings.Contains(joined, "administrator") || strings.Contains(joined, "operator") {
			if runtime.GOOS == "linux" {
				if pkexec, perr := exec.LookPath("pkexec"); perr == nil {
					pctx, pcancel := context.WithTimeout(context.Background(), 20*time.Second)
					defer pcancel()
					if out, err := exec.CommandContext(pctx, pkexec, bin, "up", "--timeout=6s").CombinedOutput(); err == nil {
						return "", nil
					} else if m := tailscaleAuthURLRe.FindString(string(out)); m != "" {
						return m, nil
					}
				}
				return "", errors.New("Tailscale requiere permisos en Linux. Ejecuta una vez: sudo tailscale set --operator=$USER")
			}
			return "", errors.New("Windows bloqueó `tailscale up` sin permisos de administrador. Ya abrimos el icono de Tailscale junto al reloj — haz clic allí y pulsa 'Connect'")
		}
		if len(lines) > 0 {
			return "", fmt.Errorf("Tailscale no pudo conectar: %s", lines[len(lines)-1])
		}
		return "", errors.New("Tailscale tardó demasiado en responder; verifica tu conexión y pulsa Actualizar red")
	}
	return "", nil
}

// DisconnectTailscale disconnects the local Tailscale node (`tailscale down`).
func DisconnectTailscale() error {
	bin := findTailscaleBinary()
	if bin == "" {
		return errors.New("Tailscale no está instalado")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "down")
	configureSilentCmd(cmd)
	if out, err := cmd.CombinedOutput(); err != nil {
		if runtime.GOOS == "linux" {
			low := strings.ToLower(string(out))
			if strings.Contains(low, "access denied") || strings.Contains(low, "permission") || strings.Contains(low, "operator") {
				if pkexec, perr := exec.LookPath("pkexec"); perr == nil {
					pctx, pcancel := context.WithTimeout(context.Background(), 15*time.Second)
					defer pcancel()
					if _, perr2 := exec.CommandContext(pctx, pkexec, bin, "down").CombinedOutput(); perr2 == nil {
						return nil
					}
				}
				return errors.New("Tailscale requiere permisos en Linux. Ejecuta una vez: sudo tailscale set --operator=$USER")
			}
		}
		return fmt.Errorf("error desconectando Tailscale: %s", strings.TrimSpace(string(out)))
	}
	return nil
}

// LaunchRadminVPN opens the installed Radmin VPN desktop window.
func LaunchRadminVPN() error {
	gui := findRadminGUI()
	if gui == "" {
		return errors.New("Radmin VPN no está instalado en este equipo")
	}
	cmd := exec.Command(gui)
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("no se pudo abrir Radmin VPN: %w", err)
	}
	return nil
}
