// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Manuel Guia (Th3Monarch) <craftdeckv4@gmail.com>

package connect

import (
	"context"
	"net"
	"net/netip"
	"strings"
	"time"

	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/model"
)

var (
	privatePrefixes = []netip.Prefix{
		netip.MustParsePrefix("10.0.0.0/8"),
		netip.MustParsePrefix("172.16.0.0/12"),
		netip.MustParsePrefix("192.168.0.0/16"),
	}
	sharedCGNATPrefix = netip.MustParsePrefix("100.64.0.0/10")
	nonPublicExtras   = []netip.Prefix{
		netip.MustParsePrefix("0.0.0.0/8"),
		netip.MustParsePrefix("127.0.0.0/8"),
		netip.MustParsePrefix("169.254.0.0/16"),
		netip.MustParsePrefix("192.0.0.0/24"),
		netip.MustParsePrefix("192.0.2.0/24"),
		netip.MustParsePrefix("198.18.0.0/15"),
		netip.MustParsePrefix("198.51.100.0/24"),
		netip.MustParsePrefix("203.0.113.0/24"),
		netip.MustParsePrefix("224.0.0.0/4"),
		netip.MustParsePrefix("240.0.0.0/4"),
	}
	ulaIPv6Prefix = netip.MustParsePrefix("fc00::/7")
)

// IsPrivateIPv4 reports whether raw is a valid RFC 1918 private IPv4 address.
func IsPrivateIPv4(raw string) bool {
	addr, err := netip.ParseAddr(strings.TrimSpace(raw))
	if err != nil || !addr.Is4() {
		return false
	}
	for _, p := range privatePrefixes {
		if p.Contains(addr) {
			return true
		}
	}
	return false
}

// ClassifyIPv4 classifies an IPv4 address conservatively without making unsupported CGNAT claims.
func ClassifyIPv4(raw string) string {
	addr, err := netip.ParseAddr(strings.TrimSpace(raw))
	if err != nil || !addr.Is4() {
		return WANClassUnknown
	}
	if sharedCGNATPrefix.Contains(addr) {
		return WANClassSharedCGNAT
	}
	if IsPrivateIPv4(raw) {
		return WANClassPrivateNAT
	}
	for _, p := range nonPublicExtras {
		if p.Contains(addr) {
			return WANClassOtherNonPublic
		}
	}
	if !addr.IsGlobalUnicast() || addr.IsMulticast() || addr.IsLoopback() || addr.IsLinkLocalUnicast() || addr.IsUnspecified() {
		return WANClassOtherNonPublic
	}
	return WANClassPublicCandidate
}

// IsGlobalIPv6 reports whether ip is a globally routable unicast IPv6 address (excludes loopback, link-local, ULA, IPv4-mapped).
func IsGlobalIPv6(ip net.IP) bool {
	if ip == nil || ip.To4() != nil {
		return false
	}
	addr, ok := netip.AddrFromSlice(ip.To16())
	if !ok || !addr.Is6() || addr.Is4In6() {
		return false
	}
	if addr.IsLoopback() || addr.IsLinkLocalUnicast() || addr.IsLinkLocalMulticast() || addr.IsMulticast() || addr.IsUnspecified() {
		return false
	}
	if ulaIPv6Prefix.Contains(addr) {
		return false
	}
	return addr.IsGlobalUnicast()
}

func isVirtualIfaceName(name string) bool {
	low := strings.ToLower(name)
	for _, tok := range []string{"tailscale", "zerotier", "radmin", "hamachi", "wintun", "wireguard", "tun", "tap", "docker", "veth", "wsl", "hyper-v", "virtualbox", "vmware", "vethernet"} {
		if strings.Contains(low, tok) {
			return true
		}
	}
	return false
}

// ListNetworkInterfaces enumerates active non-loopback OS interfaces with IPv4/IPv6 metadata.
func ListNetworkInterfaces() []model.ConnectInterfaceInfo {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil
	}
	out := make([]model.ConnectInterfaceInfo, 0, len(ifaces))
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		info := model.ConnectInterfaceInfo{
			Name:      iface.Name,
			IsVirtual: isVirtualIfaceName(iface.Name),
		}
		for _, a := range addrs {
			ipNet, ok := a.(*net.IPNet)
			if !ok || ipNet.IP == nil {
				continue
			}
			if ip4 := ipNet.IP.To4(); ip4 != nil {
				if !ip4.IsLoopback() && !ip4.IsLinkLocalUnicast() && !ip4.IsUnspecified() && info.IPv4 == "" {
					info.IPv4 = ip4.String()
				}
			} else if ipNet.IP.To16() != nil && !ipNet.IP.IsLoopback() && !ipNet.IP.IsLinkLocalUnicast() {
				isGlob := IsGlobalIPv6(ipNet.IP)
				if info.IPv6 == "" || (isGlob && !info.IsGlobalIPv6) {
					info.IPv6 = ipNet.IP.String()
					info.IsGlobalIPv6 = isGlob
				}
			}
		}
		if info.IPv4 != "" || info.IPv6 != "" {
			out = append(out, info)
		}
	}
	return out
}

// LocalIPv4ForGateway returns the local IPv4 selected by the OS routing table to reach gateway.
func LocalIPv4ForGateway(gateway string) string {
	addr, err := netip.ParseAddr(strings.TrimSpace(gateway))
	if err != nil || !addr.Is4() {
		return ""
	}
	conn, err := net.DialTimeout("udp4", net.JoinHostPort(addr.String(), "1900"), 800*time.Millisecond)
	if err != nil {
		return ""
	}
	defer conn.Close()
	if ua, ok := conn.LocalAddr().(*net.UDPAddr); ok && ua.IP != nil {
		if ip4 := ua.IP.To4(); ip4 != nil {
			return ip4.String()
		}
	}
	return ""
}

// InspectNetwork inspects local interfaces, gateway, UPnP IGD, PCP, NAT-PMP, and RFC 8489 STUN.
func InspectNetwork(ctx context.Context, customGateway string) model.ConnectNetworkReport {
	return InspectNetworkWithOptions(ctx, customGateway, nil)
}

// InspectNetworkWithOptions behaves like InspectNetwork while allowing custom STUN servers for isolated tests.
func InspectNetworkWithOptions(ctx context.Context, customGateway string, stunServers []string) model.ConnectNetworkReport {
	report := model.ConnectNetworkReport{
		Interfaces:      ListNetworkInterfaces(),
		WANClass:        WANClassUnknown,
		STUNSocketScope: "ephemeral_outbound_only",
		Warnings:        []string{},
		InspectedAt:     nowISO(),
	}

	for _, iface := range report.Interfaces {
		if !iface.IsVirtual && iface.IsGlobalIPv6 && report.LocalIPv6 == "" {
			report.LocalIPv6 = iface.IPv6
			report.HasGlobalIPv6 = true
		}
		if !iface.IsVirtual && iface.IPv4 != "" && report.LocalIPv4 == "" {
			report.LocalIPv4 = iface.IPv4
		}
	}
	if report.HasGlobalIPv6 {
		report.Warnings = append(report.Warnings, "Se detectó un prefijo IPv6 global; esto NO demuestra accesibilidad externa sin verificar firewall y cliente IPv6.")
	}

	gw := strings.TrimSpace(customGateway)
	if gw == "" {
		gw = DetectDefaultGatewayIPv4()
	}
	if gw != "" && !IsPrivateIPv4(gw) {
		report.Warnings = append(report.Warnings, "La puerta de enlace indicada no es una IPv4 privada válida.")
		gw = ""
	}
	report.GatewayIPv4 = gw

	if gw != "" {
		if localForGW := LocalIPv4ForGateway(gw); localForGW != "" {
			report.LocalIPv4 = localForGW
		}
	}
	if report.LocalIPv4 == "" && len(report.Interfaces) > 0 {
		for _, iface := range report.Interfaces {
			if iface.IPv4 != "" {
				report.LocalIPv4 = iface.IPv4
				break
			}
		}
	}

	if gw == "" {
		report.Warnings = append(report.Warnings, "No se detectó puerta de enlace IPv4 privada; puedes especificarla en Configuración avanzada.")
		return report
	}

	// Probe UPnP IGD strictly on the private gateway.
	upnpCtx, upnpCancel := context.WithTimeout(ctx, 4*time.Second)
	if igd, err := DiscoverIGD(upnpCtx, gw); err == nil {
		report.UPnPAvailable = true
		report.UPnPService = igd.ServiceType()
		report.ActiveMappingProto = "upnp"
		if wan, werr := igd.GetExternalIP(upnpCtx); werr == nil && wan != "" {
			report.WANIPv4 = wan
			report.WANClass = ClassifyIPv4(wan)
		}
	}
	upnpCancel()

	// Probe NAT-PMP (RFC 6886) and PCP (RFC 6887) on gateway:5351.
	pmpCtx, pmpCancel := context.WithTimeout(ctx, 1800*time.Millisecond)
	pmp := NewNATPMPClient(gw)
	if extIP, err := pmp.ExternalAddress(pmpCtx); err == nil && extIP != "" {
		report.NATPMPAvailable = true
		if report.WANIPv4 == "" {
			report.WANIPv4 = extIP
			report.WANClass = ClassifyIPv4(extIP)
		}
		if report.ActiveMappingProto == "" {
			report.ActiveMappingProto = "natpmp"
		}
	}
	pmpCancel()

	pcpCtx, pcpCancel := context.WithTimeout(ctx, 1800*time.Millisecond)
	pcp := NewPCPClient(gw, report.LocalIPv4)
	if ok, extIP := pcp.Probe(pcpCtx); ok {
		report.PCPAvailable = true
		if report.WANIPv4 == "" && extIP != "" {
			report.WANIPv4 = extIP
			report.WANClass = ClassifyIPv4(extIP)
		}
		if report.ActiveMappingProto == "" || report.ActiveMappingProto == "natpmp" {
			report.ActiveMappingProto = "pcp"
		}
	}
	pcpCancel()

	// RFC 8489 STUN probe: runs on a separate ephemeral UDP socket (NOT the game socket).
	// Failure/timeout must NOT block LAN or proven Direct routes and must NOT classify the network as CGNAT.
	stunCtx, stunCancel := context.WithTimeout(ctx, 3200*time.Millisecond)
	stunRes := ProbeSTUN(stunCtx, stunServers)
	stunCancel()
	report.STUNReachable = stunRes.Reachable
	report.STUNPublicIPv4 = stunRes.PublicIPv4
	report.STUNLocalUDPPort = stunRes.LocalUDPPort
	report.STUNMappedPort1 = stunRes.MappedPort1
	report.STUNMappedPort2 = stunRes.MappedPort2
	report.STUNUDPRemapped = stunRes.UDPRemapped
	report.STUNSymmetricNAT = stunRes.SymmetricNAT
	report.STUNSocketScope = stunRes.SocketScope
	if stunRes.Reachable {
		if report.WANIPv4 == "" && stunRes.PublicIPv4 != "" {
			report.WANIPv4 = stunRes.PublicIPv4
			report.WANClass = ClassifyIPv4(stunRes.PublicIPv4)
			report.Warnings = append(report.Warnings, "IP pública observada vía STUN (RFC 8489) en socket UDP efímero saliente; STUN no abre ni verifica puertos entrantes en el router.")
		}
		if stunRes.SymmetricNAT {
			report.Warnings = append(report.Warnings, "NAT simétrico observado en tráfico UDP saliente (STUN): el puerto saliente varía según destino. Esto NO confirma CGNAT ni una regla entrante fallida; verifica ingreso externo o usa IPv6/Relay.")
		} else if stunRes.UDPRemapped {
			report.Warnings = append(report.Warnings, "STUN observó remapeo de puerto UDP saliente (socket efímero); comprueba si el router conserva el puerto entrante 19132/UDP.")
		}
	} else {
		report.Warnings = append(report.Warnings, "STUN inaccesible o fuera de tiempo (no bloquea LAN ni rutas ya comprobadas, ni demuestra CGNAT).")
	}

	switch report.WANClass {
	case WANClassSharedCGNAT:
		report.PossibleCGNAT = true
		report.Warnings = append(report.Warnings, "La IP WAN está en 100.64.0.0/10 (RFC 6598): indicio fuerte de CGNAT. El acceso directo IPv4 probablemente requiera IP pública del ISP o CraftDeck Relay.")
	case WANClassPrivateNAT:
		report.PossibleDoubleNAT = true
		report.Warnings = append(report.Warnings, "La IP WAN del router es privada (RFC 1918): posible doble NAT o router en cascada.")
	case WANClassOtherNonPublic:
		report.Warnings = append(report.Warnings, "La IP WAN reportada no es una IPv4 pública enrutable.")
	case WANClassUnknown:
		if !report.UPnPAvailable && !report.NATPMPAvailable && !report.PCPAvailable {
			report.Warnings = append(report.Warnings, "Sin respuesta de UPnP, PCP ni NAT-PMP en el router. Se desconoce la IP WAN (esto por sí solo NO demuestra CGNAT).")
		}
	}

	return report
}
