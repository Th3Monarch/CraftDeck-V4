package network

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/huin/goupnp/dcps/internetgateway2"

	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/model"
)

// Manager handles LAN IP discovery, Virtual LAN/VPN detection, port checks, UPnP mappings,
// and multi-provider internet tunneling (pure-Go Pinggy SSH and signed playit.gg CLI).
type Manager struct {
	mu             sync.RWMutex
	upnpPorts      map[int]string // port -> externalIP:port
	activeProvider string         // "pinggy" | "playit"
	playit         *PlayitAgent
	pinggy         *PinggyAgent
	onTunnelChange func(model.TunnelStatus)
}

// NewManager creates a multi-provider network manager and cleans up any legacy unsigned bore.exe.
func NewManager(onTunnelChange func(model.TunnelStatus)) *Manager {
	if toolsDir, err := managedToolsDir(); err == nil {
		_ = os.Remove(filepath.Join(toolsDir, "bore.exe"))
		_ = os.Remove(filepath.Join(toolsDir, "bore"))
	}
	m := &Manager{
		upnpPorts:      make(map[int]string),
		activeProvider: "pinggy",
		onTunnelChange: onTunnelChange,
	}
	emitIfActive := func(provider string) func(model.TunnelStatus) {
		return func(st model.TunnelStatus) {
			m.mu.RLock()
			active := m.activeProvider
			cb := m.onTunnelChange
			m.mu.RUnlock()
			if cb != nil && (active == provider || st.Running) {
				cb(st)
			}
		}
	}
	m.playit = NewPlayitAgent(emitIfActive("playit"))
	m.pinggy = NewPinggyAgent(emitIfActive("pinggy"))
	return m
}

// ClassifyVirtualInterface identifies well-known gaming/mesh VPN interfaces (Tailscale, ZeroTier, Radmin VPN, Hamachi).
// Link-local APIPA addresses (169.254.x.x) from disconnected virtual adapters are explicitly ignored.
func ClassifyVirtualInterface(ifaceName string, ip net.IP) string {
	ip4 := ip.To4()
	if ip4 == nil || ip4.IsLoopback() || ip4.IsLinkLocalUnicast() || ip4.IsUnspecified() {
		return ""
	}
	low := strings.ToLower(ifaceName)
	switch {
	case ip4[0] == 100 && ip4[1] >= 64 && ip4[1] <= 127:
		return "Tailscale"
	case strings.Contains(low, "zerotier"):
		return "ZeroTier"
	case strings.Contains(low, "radmin") || ip4[0] == 26:
		return "Radmin VPN"
	case strings.Contains(low, "hamachi") || ip4[0] == 25:
		return "Hamachi"
	default:
		return ""
	}
}

// DetectVirtualNetworks scans active OS interfaces for Tailscale, ZeroTier, Radmin VPN, or Hamachi IPs.
func DetectVirtualNetworks(port int) []model.VirtualNetAddress {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil
	}
	seen := make(map[string]struct{})
	var out []model.VirtualNetAddress
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			ipNet, ok := a.(*net.IPNet)
			if !ok {
				continue
			}
			provider := ClassifyVirtualInterface(iface.Name, ipNet.IP)
			if provider == "" {
				continue
			}
			ipStr := ipNet.IP.To4().String()
			key := provider + ":" + ipStr
			if _, dup := seen[key]; dup {
				continue
			}
			seen[key] = struct{}{}
			out = append(out, model.VirtualNetAddress{
				Provider: provider,
				IP:       ipStr,
				Address:  fmt.Sprintf("%s:%d", ipStr, port),
			})
		}
	}
	return out
}

// GetNetworkInfo returns local address, detected LAN IP, virtual VPN addresses, Geyser Bedrock port, port availability, and UPnP state.
func (m *Manager) GetNetworkInfo(port, bedrockPort int, geyserDetected bool) model.NetworkInfo {
	if port <= 0 || port > 65535 {
		port = 25565
	}
	lanIP := DetectLanIP()
	lanAddr := ""
	if lanIP != "" {
		lanAddr = fmt.Sprintf("%s:%d", lanIP, port)
	}

	m.mu.RLock()
	extAddr, upnpActive := m.upnpPorts[port]
	m.mu.RUnlock()

	virts := DetectVirtualNetworks(port)
	if virts == nil {
		virts = []model.VirtualNetAddress{}
	}

	return model.NetworkInfo{
		Port:             port,
		LocalAddress:     fmt.Sprintf("localhost:%d", port),
		LanIP:            lanIP,
		LanAddress:       lanAddr,
		PortAvailable:    IsPortAvailable(port),
		ServerListening:  IsPortListening(port),
		GeyserDetected:   geyserDetected,
		BedrockPort:      bedrockPort,
		UPnPActive:       upnpActive,
		UPnPExternal:     extAddr,
		VirtualAddresses: virts,
	}
}

// DetectLanIP finds the primary local IPv4 address used for outbound LAN traffic.
func DetectLanIP() string {
	conn, err := net.DialTimeout("udp", "1.1.1.1:80", 800*time.Millisecond)
	if err == nil {
		defer conn.Close()
		if addr, ok := conn.LocalAddr().(*net.UDPAddr); ok && addr.IP != nil && !addr.IP.IsLoopback() {
			return addr.IP.String()
		}
	}

	ifaces, err := net.Interfaces()
	if err != nil {
		return ""
	}
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			if ipNet, ok := a.(*net.IPNet); ok && ipNet.IP.To4() != nil && !ipNet.IP.IsLoopback() {
				if ClassifyVirtualInterface(iface.Name, ipNet.IP) != "" {
					continue
				}
				return ipNet.IP.String()
			}
		}
	}
	return ""
}

// IsPortAvailable checks whether TCP port can currently be bound locally.
func IsPortAvailable(port int) bool {
	ln, err := net.Listen("tcp", fmt.Sprintf(":%d", port))
	if err != nil {
		return false
	}
	_ = ln.Close()
	return true
}

// IsPortListening checks whether a local server is actively accepting TCP connections on 127.0.0.1:<port>.
func IsPortListening(port int) bool {
	if port <= 0 || port > 65535 {
		return false
	}
	conn, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), 350*time.Millisecond)
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}

// OpenUPnP requests a temporary TCP port forward on the local router via UPnP IGD.
func (m *Manager) OpenUPnP(ctx context.Context, port int) (string, error) {
	if port <= 0 || port > 65535 {
		port = 25565
	}
	lanIP := DetectLanIP()
	if lanIP == "" {
		return "", errors.New("no se detectó una dirección IP local LAN")
	}

	reqCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()

	var extIP string
	clients2, _, err := internetgateway2.NewWANIPConnection2ClientsCtx(reqCtx)
	if err == nil && len(clients2) > 0 {
		c := clients2[0]
		if err := c.AddPortMappingCtx(reqCtx, "", uint16(port), "TCP", uint16(port), lanIP, true, "CraftDeck Minecraft Server", 3600); err != nil {
			return "", fmt.Errorf("el router rechazó la apertura UPnP: %w", err)
		}
		extIP, _ = c.GetExternalIPAddressCtx(reqCtx)
	} else {
		clients1, _, err1 := internetgateway2.NewWANIPConnection1ClientsCtx(reqCtx)
		if err1 != nil || len(clients1) == 0 {
			return "", errors.New("no se encontró un router con UPnP habilitado en tu red (usa Pinggy.io, playit.gg o una VPN virtual si tienes CGNAT)")
		}
		c := clients1[0]
		if err := c.AddPortMappingCtx(reqCtx, "", uint16(port), "TCP", uint16(port), lanIP, true, "CraftDeck Minecraft Server", 3600); err != nil {
			return "", fmt.Errorf("el router rechazó la apertura UPnP: %w", err)
		}
		extIP, _ = c.GetExternalIPAddressCtx(reqCtx)
	}

	extAddr := fmt.Sprintf(":%d", port)
	if extIP != "" {
		extAddr = fmt.Sprintf("%s:%d", extIP, port)
	}
	m.mu.Lock()
	m.upnpPorts[port] = extAddr
	m.mu.Unlock()
	return extAddr, nil
}

// CloseUPnP removes an active UPnP TCP port mapping.
func (m *Manager) CloseUPnP(ctx context.Context, port int) error {
	reqCtx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()

	if clients2, _, err := internetgateway2.NewWANIPConnection2ClientsCtx(reqCtx); err == nil && len(clients2) > 0 {
		_ = clients2[0].DeletePortMappingCtx(reqCtx, "", uint16(port), "TCP")
	} else if clients1, _, err := internetgateway2.NewWANIPConnection1ClientsCtx(reqCtx); err == nil && len(clients1) > 0 {
		_ = clients1[0].DeletePortMappingCtx(reqCtx, "", uint16(port), "TCP")
	}

	m.mu.Lock()
	delete(m.upnpPorts, port)
	m.mu.Unlock()
	return nil
}

// Tunnel returns the managed playit.gg agent wrapper (legacy compatibility).
func (m *Manager) Tunnel() *PlayitAgent {
	return m.playit
}

// ListTunnelProviders returns installation status for Pinggy (pure Go) and playit.gg (signed CLI).
func (m *Manager) ListTunnelProviders() []model.TunnelProviderInfo {
	return []model.TunnelProviderInfo{
		m.pinggy.ProviderInfo(),
		m.playit.ProviderInfo(),
	}
}

// ActiveTunnelStatus returns the live status of whichever tunnel provider is active or currently selected.
func (m *Manager) ActiveTunnelStatus() model.TunnelStatus {
	if st := m.pinggy.Status(); st.Running {
		return st
	}
	if st := m.playit.Status(); st.Running {
		return st
	}
	m.mu.RLock()
	active := m.activeProvider
	m.mu.RUnlock()
	if active == "playit" {
		return m.playit.Status()
	}
	return m.pinggy.Status()
}

// InstallTunnelProvider downloads the official signed CLI binary for "playit" (Pinggy is built in).
func (m *Manager) InstallTunnelProvider(ctx context.Context, provider string) error {
	switch strings.ToLower(strings.TrimSpace(provider)) {
	case "playit":
		m.mu.Lock()
		m.activeProvider = "playit"
		m.mu.Unlock()
		return m.playit.Download(ctx)
	case "pinggy":
		return nil
	default:
		return fmt.Errorf("proveedor de túnel no soportado: %s", provider)
	}
}

// StartTunnel stops any other running tunnel and starts the requested provider ("pinggy" or "playit") bound to serverID/port.
func (m *Manager) StartTunnel(provider, serverID, serverName string, port int) error {
	prov := strings.ToLower(strings.TrimSpace(provider))
	m.StopAllTunnels()
	m.mu.Lock()
	m.activeProvider = prov
	m.mu.Unlock()

	switch prov {
	case "pinggy":
		return m.pinggy.Start(serverID, serverName, port)
	case "playit":
		return m.playit.Start(serverID, serverName, port)
	default:
		return fmt.Errorf("proveedor de túnel no soportado: %s", provider)
	}
}

// RefreshServerListening notifies any running tunnel to re-check if its target Minecraft server port is accepting connections.
func (m *Manager) RefreshServerListening() {
	m.pinggy.RefreshServerListening()
	m.playit.RefreshServerListening()
}

// StopAllTunnels stops every managed tunnel agent cleanly.
func (m *Manager) StopAllTunnels() {
	m.pinggy.Stop()
	m.playit.Stop()
}

// ResetPlayitLink removes CraftDeck's isolated playit.toml so a fresh claim URL is generated on next start.
func (m *Manager) ResetPlayitLink() error {
	return m.playit.ResetSecret()
}

// Shutdown cleans up all active tunnels and UPnP port mappings.
func (m *Manager) Shutdown() {
	m.StopAllTunnels()
	m.mu.RLock()
	ports := make([]int, 0, len(m.upnpPorts))
	for p := range m.upnpPorts {
		ports = append(ports, p)
	}
	m.mu.RUnlock()
	for _, p := range ports {
		_ = m.CloseUPnP(context.Background(), p)
	}
}
