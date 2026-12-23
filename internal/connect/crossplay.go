// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Manuel Guia (Th3Monarch) <craftdeckv4@gmail.com>

package connect

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/model"
)

var geyserMCVersionRe = regexp.MustCompile(`(?:\b1\.\d{1,2}(?:\.\d{1,2})?\b|\b2[5-9]\.\d{1,2}(?:\.\d{1,2})?\b)`)

// GeyserJarInfo holds metadata extracted directly from an installed Geyser JAR (never hardcoded).
type GeyserJarInfo struct {
	Version            string
	BuildVersion       string
	TargetJavaMC       string
	HasWebrtcPortProp  bool
	HasWebRtcTypoProp  bool
}

// RequiredPorts returns the exact TCP/UDP ports required for the selected Minecraft edition and Geyser transport.
func RequiredPorts(edition string, javaPort, bedrockPort int, transport string) []model.ConnectPortSpec {
	return RequiredPortsWithWebRTC(edition, javaPort, bedrockPort, 0, transport)
}

// RequiredPortsWithWebRTC behaves like RequiredPorts and honors an explicit non-default WebRTC UDP port in "both" mode.
func RequiredPortsWithWebRTC(edition string, javaPort, bedrockPort, webrtcPort int, transport string) []model.ConnectPortSpec {
	if javaPort <= 0 || javaPort > 65535 {
		javaPort = DefaultJavaPort
	}
	if bedrockPort <= 0 || bedrockPort > 65535 {
		bedrockPort = DefaultBedrockPort
	}
	ed := strings.ToLower(strings.TrimSpace(edition))
	tr := strings.ToLower(strings.TrimSpace(transport))
	if tr == "" {
		tr = TransportNetherNet
	}
	switch ed {
	case EditionBedrock:
		return bedrockPortsWithWebRTC(bedrockPort, webrtcPort, tr)
	case EditionCrossplay:
		ports := []model.ConnectPortSpec{{Port: javaPort, Protocol: "TCP", Role: "java"}}
		return append(ports, bedrockPortsWithWebRTC(bedrockPort, webrtcPort, tr)...)
	default:
		return []model.ConnectPortSpec{{Port: javaPort, Protocol: "TCP", Role: "java"}}
	}
}

func bedrockPortsWithWebRTC(bedrockPort, webrtcPort int, transport string) []model.ConnectPortSpec {
	switch transport {
	case TransportRakNet:
		return []model.ConnectPortSpec{
			{Port: bedrockPort, Protocol: "UDP", Role: "bedrock_raknet"},
		}
	case TransportBoth:
		if webrtcPort <= 0 || webrtcPort > 65535 {
			if bedrockPort < 65535 {
				webrtcPort = bedrockPort + 1
			} else {
				webrtcPort = bedrockPort
			}
		}
		return []model.ConnectPortSpec{
			{Port: bedrockPort, Protocol: "TCP", Role: "bedrock_signal"},
			{Port: bedrockPort, Protocol: "UDP", Role: "bedrock_raknet"},
			{Port: webrtcPort, Protocol: "UDP", Role: "bedrock_webrtc"},
		}
	default: // nethernet (default for modern Bedrock)
		return []model.ConnectPortSpec{
			{Port: bedrockPort, Protocol: "TCP", Role: "bedrock_signal"},
			{Port: bedrockPort, Protocol: "UDP", Role: "bedrock_udp"},
		}
	}
}

// BuildGeyserJVMFlags builds validated JVM system properties for Geyser NetherNet/RakNet.
// Never sets -Djava.net.preferIPv4Stack=true unless preferIPv4 is explicitly true, preserving IPv6 compatibility.
func BuildGeyserJVMFlags(edition, advertiseIP string, bedrockPort int, transport string, preferIPv4 bool) []string {
	return BuildGeyserJVMFlagsFull(edition, advertiseIP, "", bedrockPort, 0, transport, preferIPv4)
}

// BuildGeyserJVMFlagsDual supports dual-stack IPv4+IPv6 advertise addresses and separate WebRTC port when transport=="both".
func BuildGeyserJVMFlagsDual(edition, advertiseIPv4, advertiseIPv6 string, bedrockPort int, transport string, preferIPv4 bool) []string {
	return BuildGeyserJVMFlagsFull(edition, advertiseIPv4, advertiseIPv6, bedrockPort, 0, transport, preferIPv4)
}

// BuildGeyserJVMFlagsFull emits validated JVM flags including an optional explicit -DgeyserWebrtcPort (lowercase "r")
// in "both" mode and strictly filters advertise addresses to public IPv4 / global IPv6 only.
func BuildGeyserJVMFlagsFull(edition, advertiseIPv4, advertiseIPv6 string, bedrockPort, webrtcPort int, transport string, preferIPv4 bool) []string {
	ed := strings.ToLower(strings.TrimSpace(edition))
	if ed != EditionBedrock && ed != EditionCrossplay {
		return nil
	}
	if bedrockPort <= 0 || bedrockPort > 65535 {
		bedrockPort = DefaultBedrockPort
	}
	tr := strings.ToLower(strings.TrimSpace(transport))
	if tr != TransportNetherNet && tr != TransportBoth && tr != TransportRakNet {
		tr = TransportNetherNet
	}

	flags := make([]string, 0, 5)
	if preferIPv4 {
		flags = append(flags, "-Djava.net.preferIPv4Stack=true")
	}
	flags = append(flags,
		"-DgeyserTransport="+tr,
		fmt.Sprintf("-DgeyserUdpPort=%d", bedrockPort),
	)
	if tr == TransportBoth {
		if webrtcPort <= 0 || webrtcPort > 65535 {
			if bedrockPort < 65535 {
				webrtcPort = bedrockPort + 1
			}
		}
		if webrtcPort > 0 && webrtcPort <= 65535 {
			flags = append(flags, fmt.Sprintf("-DgeyserWebrtcPort=%d", webrtcPort))
		}
	}

	var adv []string
	if trimmed4 := strings.TrimSpace(advertiseIPv4); trimmed4 != "" {
		if ClassifyIPv4(trimmed4) == WANClassPublicCandidate {
			if addr, err := netip.ParseAddr(trimmed4); err == nil && addr.Is4() {
				adv = append(adv, net.JoinHostPort(addr.String(), fmt.Sprintf("%d", bedrockPort)))
			}
		}
	}
	if !preferIPv4 {
		if trimmed6 := strings.TrimSpace(advertiseIPv6); trimmed6 != "" {
			if ip := net.ParseIP(trimmed6); ip != nil && IsGlobalIPv6(ip) {
				adv = append(adv, net.JoinHostPort(ip.String(), fmt.Sprintf("%d", bedrockPort)))
			}
		}
	}
	if len(adv) > 0 {
		flags = append(flags, "-DgeyserAdvertiseAddresses="+strings.Join(adv, ","))
	}
	return flags
}

// CompareMCVersion compares two Minecraft Java Edition version strings numerically (supports 1.x.y and CalVer 26.x.y).
func CompareMCVersion(a, b string) int {
	pa := parseMCVersionParts(a)
	pb := parseMCVersionParts(b)
	maxLen := len(pa)
	if len(pb) > maxLen {
		maxLen = len(pb)
	}
	for i := 0; i < maxLen; i++ {
		var va, vb int
		if i < len(pa) {
			va = pa[i]
		}
		if i < len(pb) {
			vb = pb[i]
		}
		if va < vb {
			return -1
		}
		if va > vb {
			return 1
		}
	}
	return 0
}

func parseMCVersionParts(raw string) []int {
	s := strings.TrimSpace(raw)
	if s == "" {
		return nil
	}
	if idx := strings.IndexAny(s, "-+ "); idx > 0 {
		s = s[:idx]
	}
	fields := strings.Split(s, ".")
	out := make([]int, 0, len(fields))
	for _, f := range fields {
		n, err := strconv.Atoi(f)
		if err != nil {
			break
		}
		out = append(out, n)
	}
	return out
}

// InspectGeyserJar reads plugin.yml, git.properties, GeyserImpl.class, and embedded version metadata
// from a Geyser JAR to determine the exact Minecraft Java Edition version targeted and verify JVM property casing.
func InspectGeyserJar(jarPath string) (GeyserJarInfo, error) {
	zr, err := zip.OpenReader(jarPath)
	if err != nil {
		return GeyserJarInfo{}, err
	}
	defer zr.Close()

	var info GeyserJarInfo
	var bestMC string
	readLimited := func(f *zip.File, max int64) ([]byte, error) {
		rc, err := f.Open()
		if err != nil {
			return nil, err
		}
		defer rc.Close()
		return io.ReadAll(io.LimitReader(rc, max))
	}

	for _, f := range zr.File {
		switch f.Name {
		case "plugin.yml":
			if data, rerr := readLimited(f, 64*1024); rerr == nil {
				for _, ln := range strings.Split(string(data), "\n") {
					ln = strings.TrimSpace(ln)
					if strings.HasPrefix(ln, "version:") {
						info.Version = strings.Trim(strings.TrimSpace(strings.TrimPrefix(ln, "version:")), "\"'")
					}
				}
			}
		case "git.properties":
			if data, rerr := readLimited(f, 64*1024); rerr == nil {
				for _, ln := range strings.Split(string(data), "\n") {
					ln = strings.TrimSpace(ln)
					if strings.HasPrefix(ln, "git.build.version=") {
						info.BuildVersion = strings.TrimSpace(strings.TrimPrefix(ln, "git.build.version="))
					}
				}
			}
		case "org/geysermc/geyser/GeyserImpl.class":
			if data, rerr := readLimited(f, 512*1024); rerr == nil {
				if bytes.Contains(data, []byte("geyserWebrtcPort")) {
					info.HasWebrtcPortProp = true
				}
				if bytes.Contains(data, []byte("geyserWebRtcPort")) {
					info.HasWebRtcTypoProp = true
				}
			}
		case "org/geysermc/geyser/network/java/GameProtocol.class",
			"org/geysermc/geyser/network/GameProtocol.class",
			"org/geysermc/mcprotocollib/protocol/codec/MinecraftCodec.class":
			if data, rerr := readLimited(f, 512*1024); rerr == nil {
				for _, m := range geyserMCVersionRe.FindAllString(string(data), -1) {
					if bestMC == "" || CompareMCVersion(m, bestMC) > 0 {
						bestMC = m
					}
				}
			}
		default:
			if info.TargetJavaMC == "" && strings.HasSuffix(f.Name, ".class") && strings.Contains(f.Name, "MinecraftCodec") {
				if data, rerr := readLimited(f, 256*1024); rerr == nil {
					for _, m := range geyserMCVersionRe.FindAllString(string(data), -1) {
						if bestMC == "" || CompareMCVersion(m, bestMC) > 0 {
							bestMC = m
						}
					}
				}
			}
		}
	}
	info.TargetJavaMC = bestMC
	return info, nil
}

// FindInstalledGeyserJar returns the path to the installed Geyser JAR inside plugins/ or mods/, if present.
func FindInstalledGeyserJar(serverDir string) string {
	for _, sub := range []string{"plugins", "mods"} {
		entries, err := os.ReadDir(filepath.Join(serverDir, sub))
		if err != nil {
			continue
		}
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			low := strings.ToLower(e.Name())
			if strings.Contains(low, "geyser") && strings.HasSuffix(low, ".jar") {
				return filepath.Join(serverDir, sub, e.Name())
			}
		}
	}
	return ""
}

// NeedsViaVersionForGeyser checks the installed Geyser JAR's target Minecraft Java Edition version
// (distinct from the JDK version) and compares it dynamically against mcVersion.
// Returns (needed, targetJavaMC, detected). Never hardcodes a permanent threshold like "26.3".
func NeedsViaVersionForGeyser(serverDir, mcVersion string) (needed bool, targetJavaMC string, detected bool) {
	v := strings.TrimSpace(mcVersion)
	if v == "" || strings.TrimSpace(serverDir) == "" {
		return false, "", false
	}
	jarPath := FindInstalledGeyserJar(serverDir)
	if jarPath == "" {
		return false, "", false
	}
	info, err := InspectGeyserJar(jarPath)
	if err != nil || info.TargetJavaMC == "" {
		return false, "", false
	}
	return CompareMCVersion(v, info.TargetJavaMC) < 0, info.TargetJavaMC, true
}

// CompatibilityMatrix returns the dynamic Java/Bedrock/Crossplay/ViaVersion compatibility matrix for all CraftDeck engines.
func CompatibilityMatrix() []model.ConnectEngineSupport {
	return []model.ConnectEngineSupport{
		{
			ServerType:            model.TypePaperMC,
			Label:                 "Paper",
			JavaSupported:         true,
			BedrockSupported:      true,
			CrossplaySupported:    true,
			GeyserMethod:          "plugin",
			FloodgateSupported:    true,
			ViaVersionSupported:   true,
			ViaBackwardsSupported: true,
			ViaRewindSupported:    true,
			Notes:                 "Motor de referencia recomendado para Crossplay (Geyser + Floodgate + ViaVersion).",
		},
		{
			ServerType:            model.TypePurpur,
			Label:                 "Purpur",
			JavaSupported:         true,
			BedrockSupported:      true,
			CrossplaySupported:    true,
			GeyserMethod:          "plugin",
			FloodgateSupported:    true,
			ViaVersionSupported:   true,
			ViaBackwardsSupported: true,
			ViaRewindSupported:    true,
			Notes:                 "Totalmente compatible con plugins Spigot/Paper de Geyser, Floodgate y familia Via.",
		},
		{
			ServerType:            model.TypeFolia,
			Label:                 "Folia",
			JavaSupported:         true,
			BedrockSupported:      true,
			CrossplaySupported:    true,
			GeyserMethod:          "plugin",
			FloodgateSupported:    true,
			ViaVersionSupported:   true,
			ViaBackwardsSupported: true,
			ViaRewindSupported:    false,
			Notes:                 "Soporte experimental según build de Geyser/ViaVersion compatible con multiregión.",
		},
		{
			ServerType:            model.TypeSpigot,
			Label:                 "Spigot",
			JavaSupported:         true,
			BedrockSupported:      true,
			CrossplaySupported:    true,
			GeyserMethod:          "plugin",
			FloodgateSupported:    true,
			ViaVersionSupported:   true,
			ViaBackwardsSupported: true,
			ViaRewindSupported:    true,
			Notes:                 "Compatible con Geyser-Spigot y Floodgate; se recomienda Paper para mejor rendimiento.",
		},
		{
			ServerType:            model.TypeArclight,
			Label:                 "Arclight (híbrido)",
			JavaSupported:         true,
			BedrockSupported:      true,
			CrossplaySupported:    true,
			GeyserMethod:          "plugin",
			FloodgateSupported:    true,
			ViaVersionSupported:   true,
			ViaBackwardsSupported: true,
			ViaRewindSupported:    false,
			Notes:                 "Soporta plugins Spigot en plugins/, pero los mods obligatorios en el cliente impiden entrada Bedrock/cero-instalación.",
		},
		{
			ServerType:            model.TypeMohist,
			Label:                 "Mohist (híbrido)",
			JavaSupported:         true,
			BedrockSupported:      true,
			CrossplaySupported:    true,
			GeyserMethod:          "plugin",
			FloodgateSupported:    true,
			ViaVersionSupported:   true,
			ViaBackwardsSupported: true,
			ViaRewindSupported:    false,
			Notes:                 "Verifica compatibilidad de mods; clientes sin mods solo pueden entrar si todos los mods son server-side.",
		},
		{
			ServerType:            model.TypeFabric,
			Label:                 "Fabric",
			JavaSupported:         true,
			BedrockSupported:      true,
			CrossplaySupported:    true,
			GeyserMethod:          "mod",
			FloodgateSupported:    true,
			ViaVersionSupported:   false,
			ViaBackwardsSupported: false,
			ViaRewindSupported:    false,
			Notes:                 "Requiere Geyser-Fabric y Floodgate-Fabric (mods en mods/). No instales plugins de Paper aquí. Mods de cliente rompen cero-instalación.",
		},
		{
			ServerType:            model.TypeNeoForge,
			Label:                 "NeoForge",
			JavaSupported:         true,
			BedrockSupported:      true,
			CrossplaySupported:    true,
			GeyserMethod:          "mod",
			FloodgateSupported:    true,
			ViaVersionSupported:   false,
			ViaBackwardsSupported: false,
			ViaRewindSupported:    false,
			Notes:                 "Requiere Geyser-NeoForge (mod en mods/). No instales plugins de Paper ni ViaVersion de Spigot.",
		},
		{
			ServerType:            model.TypeForge,
			Label:                 "Forge",
			JavaSupported:         true,
			BedrockSupported:      false,
			CrossplaySupported:    false,
			GeyserMethod:          "unsupported",
			FloodgateSupported:    false,
			ViaVersionSupported:   false,
			ViaBackwardsSupported: false,
			ViaRewindSupported:    false,
			Notes:                 "Forge moderno no cuenta con soporte oficial de Geyser plugin. Usa Paper, Fabric o NeoForge para Crossplay.",
		},
		{
			ServerType:            model.TypeQuilt,
			Label:                 "Quilt",
			JavaSupported:         true,
			BedrockSupported:      false,
			CrossplaySupported:    false,
			GeyserMethod:          "unsupported",
			FloodgateSupported:    false,
			ViaVersionSupported:   false,
			ViaBackwardsSupported: false,
			ViaRewindSupported:    false,
			Notes:                 "Sin paquete oficial garantizado de Geyser. No instales plugins de Paper aquí.",
		},
		{
			ServerType:            model.TypeVanilla,
			Label:                 "Vanilla",
			JavaSupported:         true,
			BedrockSupported:      false,
			CrossplaySupported:    false,
			GeyserMethod:          "unsupported",
			FloodgateSupported:    false,
			ViaVersionSupported:   false,
			ViaBackwardsSupported: false,
			ViaRewindSupported:    false,
			Notes:                 "Vanilla puro no admite plugins ni mods. Cambia a Paper para Bedrock/Crossplay o retrocompatibilidad Via.",
		},
	}
}

// EngineSupportFor returns compatibility details for a specific ServerType.
func EngineSupportFor(st model.ServerType) model.ConnectEngineSupport {
	for _, entry := range CompatibilityMatrix() {
		if entry.ServerType == st {
			return entry
		}
	}
	return model.ConnectEngineSupport{
		ServerType:    st,
		Label:         string(st),
		JavaSupported: true,
		GeyserMethod:  "unsupported",
		Notes:         "Motor no clasificado; solo Java directo garantizado.",
	}
}

// DetectInstalledCrossplay inspects plugins/ and mods/ for Geyser, Floodgate, and ViaVersion family JARs.
func DetectInstalledCrossplay(serverDir string) (geyser bool, floodgate bool, viaPlugins []string) {
	seenVia := make(map[string]bool)
	for _, sub := range []string{"plugins", "mods"} {
		entries, err := os.ReadDir(filepath.Join(serverDir, sub))
		if err != nil {
			continue
		}
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			low := strings.ToLower(e.Name())
			if !strings.HasSuffix(low, ".jar") {
				continue
			}
			switch {
			case strings.Contains(low, "geyser"):
				geyser = true
			case strings.Contains(low, "floodgate"):
				floodgate = true
			case strings.Contains(low, "viaversion") && !seenVia["ViaVersion"]:
				seenVia["ViaVersion"] = true
				viaPlugins = append(viaPlugins, "ViaVersion")
			case strings.Contains(low, "viabackwards") && !seenVia["ViaBackwards"]:
				seenVia["ViaBackwards"] = true
				viaPlugins = append(viaPlugins, "ViaBackwards")
			case strings.Contains(low, "viarewind") && !seenVia["ViaRewind"]:
				seenVia["ViaRewind"] = true
				viaPlugins = append(viaPlugins, "ViaRewind")
			}
		}
	}
	return geyser, floodgate, viaPlugins
}
