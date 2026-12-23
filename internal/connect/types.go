// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Manuel Guia (Th3Monarch) <craftdeckv4@gmail.com>

package connect

import (
	"fmt"
	"net/netip"
	"strings"
	"time"

	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/model"
)

const (
	ModeAuto     = "auto"
	ModeDirect   = "direct"
	ModeRelay    = "relay"
	ModeLAN      = "lan"
	ModeAdvanced = "advanced"

	EditionJava      = "java"
	EditionBedrock   = "bedrock"
	EditionCrossplay = "crossplay"

	TransportNetherNet = "nethernet"
	TransportBoth      = "both"
	TransportRakNet    = "raknet"

	StateIdle                 = "idle"
	StateServerStarted        = "server_started"
	StatePortBusy             = "port_busy"
	StatePortsMappedUnverif   = "ports_mapped_unverified"
	StateLocalAvailable       = "local_available"
	StateExternalPending      = "external_pending"
	StateJavaVerified         = "java_verified"
	StateBedrockVerified      = "bedrock_verified"
	StateCrossplayVerified    = "crossplay_verified"
	StateRelayRequired        = "relay_required"
	StateFailed               = "failed"

	WANClassPublicCandidate = "PUBLIC_CANDIDATE"
	WANClassSharedCGNAT     = "SHARED_POSSIBLE_CGNAT"
	WANClassPrivateNAT      = "PRIVATE_UPSTREAM_NAT"
	WANClassOtherNonPublic  = "OTHER_NONPUBLIC"
	WANClassUnknown         = "UNKNOWN"

	EventInspected       = "INSPECTED"
	EventPlan            = "PLAN"
	EventMappedUnverif   = "MAPPED_UNVERIFIED"
	EventProfilesOnly    = "PROFILES_ONLY"
	EventFRPConfigValid  = "FRP_CONFIG_VALID"
	EventReviewCleanup   = "REVIEW_CLEANUP"
	EventClosed          = "CLOSED"
	EventError           = "ERROR"
	EventJavaVerified    = "JAVA_VERIFIED"
	EventBedrockVerified = "BEDROCK_VERIFIED"
	EventCrossplayVerif  = "CROSSPLAY_VERIFIED"
	EventRelayStarted    = "RELAY_STARTED"
	EventRelayStopped    = "RELAY_STOPPED"
	EventIPChanged       = "IP_CHANGED"

	DefaultLeaseSeconds = 600
	MinLeaseSeconds     = 300
	DefaultRelayPort    = 7000
	DefaultSessionMin   = 60
	MaxSessionMin       = 240
	DefaultJavaPort     = 25565
	DefaultBedrockPort  = 19132
)

// DefaultConfig returns safe default CraftDeck Connect preferences for a server instance.
func DefaultConfig() model.ConnectServerConfig {
	return model.ConnectServerConfig{
		Mode:            ModeAuto,
		Edition:         EditionJava,
		BackwardsCompat: false,
		ForwardsCompat:  false,
		Transport:       TransportNetherNet,
		PreferIPv4Only:  false,
		SessionMinutes:  DefaultSessionMin,
		Relay: model.ConnectRelayConfig{
			Enabled:    false,
			ServerPort: DefaultRelayPort,
		},
	}
}

// SanitizeConfig normalizes user-supplied CraftDeck Connect configuration safely.
func SanitizeConfig(cfg model.ConnectServerConfig) model.ConnectServerConfig {
	switch strings.ToLower(strings.TrimSpace(cfg.Mode)) {
	case ModeAuto, ModeDirect, ModeRelay, ModeLAN, ModeAdvanced:
		cfg.Mode = strings.ToLower(strings.TrimSpace(cfg.Mode))
	default:
		cfg.Mode = ModeAuto
	}
	switch strings.ToLower(strings.TrimSpace(cfg.Edition)) {
	case EditionJava, EditionBedrock, EditionCrossplay:
		cfg.Edition = strings.ToLower(strings.TrimSpace(cfg.Edition))
	default:
		cfg.Edition = EditionJava
	}
	switch strings.ToLower(strings.TrimSpace(cfg.Transport)) {
	case TransportNetherNet, TransportBoth, TransportRakNet:
		cfg.Transport = strings.ToLower(strings.TrimSpace(cfg.Transport))
	default:
		cfg.Transport = TransportNetherNet
	}
	if cfg.SessionMinutes < 1 || cfg.SessionMinutes > MaxSessionMin {
		cfg.SessionMinutes = DefaultSessionMin
	}
	cfg.CustomGateway = strings.TrimSpace(cfg.CustomGateway)
	if cfg.CustomGateway != "" {
		if addr, err := netip.ParseAddr(cfg.CustomGateway); err != nil || !addr.Is4() {
			cfg.CustomGateway = ""
		} else {
			cfg.CustomGateway = addr.String()
		}
	}
	cfg.Relay.ServerAddr = strings.TrimSpace(cfg.Relay.ServerAddr)
	if cfg.Relay.ServerPort <= 0 || cfg.Relay.ServerPort > 65535 {
		cfg.Relay.ServerPort = DefaultRelayPort
	}
	cfg.Relay.FrpcPath = strings.TrimSpace(cfg.Relay.FrpcPath)
	cfg.Relay.ProfileDir = strings.TrimSpace(cfg.Relay.ProfileDir)
	return cfg
}

// MaskIP obscures the middle/last octets of an IP address for safe initial display.
func MaskIP(raw string) string {
	addr, err := netip.ParseAddr(strings.TrimSpace(raw))
	if err != nil {
		return ""
	}
	if addr.Is4() {
		b := addr.As4()
		return fmt.Sprintf("%d.%d.•••.•••", b[0], b[1])
	}
	s := addr.String()
	if idx := strings.Index(s, ":"); idx > 0 {
		return s[:idx] + ":••••:••••"
	}
	return "••••"
}

func nowISO() string {
	return time.Now().UTC().Format(time.RFC3339)
}

func portSpecKey(p model.ConnectPortSpec) string {
	return fmt.Sprintf("%d/%s", p.Port, strings.ToUpper(strings.TrimSpace(p.Protocol)))
}
