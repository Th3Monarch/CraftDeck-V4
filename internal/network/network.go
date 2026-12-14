package network

import (
	"context"
	"errors"
	"fmt"
	"net"
	"sync"
	"time"

	"github.com/huin/goupnp/dcps/internetgateway2"

	"minecraft-server-manager/internal/model"
)

// Manager handles LAN IP discovery, port checks, optional UPnP mappings, and playit.gg tunneling.
type Manager struct {
	mu           sync.RWMutex
	upnpPorts    map[int]string // port -> externalIP:port
	playit       *PlayitAgent
}

// NewManager creates a network manager.
func NewManager(onTunnelChange func(model.TunnelStatus)) *Manager {
	return &Manager{
		upnpPorts: make(map[int]string),
		playit:    NewPlayitAgent(onTunnelChange),
	}
}

// GetNetworkInfo returns local address, detected LAN IP, port availability, and UPnP state.
func (m *Manager) GetNetworkInfo(port int) model.NetworkInfo {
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

	return model.NetworkInfo{
		Port:          port,
		LocalAddress:  fmt.Sprintf("localhost:%d", port),
		LanIP:         lanIP,
		LanAddress:    lanAddr,
		PortAvailable: IsPortAvailable(port),
		UPnPActive:    upnpActive,
		UPnPExternal:  extAddr,
	}
}

// DetectLanIP finds the primary local IPv4 address used for outbound LAN traffic.
func DetectLanIP() string {
	// UDP dial doesn't send packets; it asks the OS routing table for the preferred outbound interface.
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

	// Try WANIPConnection2 first, fallback to WANIPConnection1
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
			return "", errors.New("no se encontró un router con UPnP habilitado en tu red (usa playit.gg si tienes CGNAT o UPnP desactivado)")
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

// Tunnel returns the managed playit.gg agent wrapper.
func (m *Manager) Tunnel() *PlayitAgent {
	return m.playit
}

// Shutdown cleans up any active tunnel and UPnP port mappings.
func (m *Manager) Shutdown() {
	m.playit.Stop()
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
