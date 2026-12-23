// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Manuel Guia (Th3Monarch) <craftdeckv4@gmail.com>

package connect

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/model"
)

func newSessionID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

type externalConfirmation struct {
	sessionID             string
	method                string
	publicIP              string
	javaManual            bool
	bedrockManual         bool
	crossplaySimultaneous bool
	source                string // "manual_declaration"
	at                    string
}

// Hooks decouples the Connect orchestrator from Wails/App/Store for easy unit testing.
type Hooks struct {
	GetServer       func(serverID string) (model.ServerInstance, bool)
	SaveServer      func(inst model.ServerInstance) error
	ResolvePorts    func(inst model.ServerInstance) (javaPort, bedrockPort int, geyserDetected bool)
	GetServerStatus func(serverID string) model.ServerStatus
	OnEvent         func(model.ConnectEvent)
}

type activeSession struct {
	sessionID   string
	serverID    string
	req         model.ConnectShareRequest
	method      string // "direct" | "relay" | "lan" | "ipv6"
	publicIP    string
	ports       []model.ConnectPortSpec
	mapper      *MappingSession
	relayProc   *RelayProcess
	nativeRelay *NativeRelayClient
	guard       *ProcessGuard
	stopCh      chan struct{}
	doneCh      chan struct{}
	cleanupOnce sync.Once
	cancelFunc  context.CancelFunc
	status      model.ConnectSessionStatus
}

// Service coordinates CraftDeck Connect discovery, Direct mapping, Relay profiles/runtime, and lifecycle cleanup.
type Service struct {
	hooks Hooks

	mu       sync.Mutex
	sessions map[string]*activeSession
	reports  map[string]model.ConnectNetworkReport
	history  map[string][]model.ConnectEvent
	lastErr  map[string]string
	extVerif map[string]externalConfirmation
}

// NewService constructs a CraftDeck Connect orchestrator.
func NewService(hooks Hooks) *Service {
	return &Service{
		hooks:    hooks,
		sessions: make(map[string]*activeSession),
		reports:  make(map[string]model.ConnectNetworkReport),
		history:  make(map[string][]model.ConnectEvent),
		lastErr:  make(map[string]string),
		extVerif: make(map[string]externalConfirmation),
	}
}

func (s *Service) emit(serverID, event, msg string, internetVerified bool, details map[string]string) {
	ev := model.ConnectEvent{
		Event:            event,
		ServerID:         serverID,
		Timestamp:        nowISO(),
		Message:          msg,
		InternetVerified: internetVerified,
		Details:          details,
	}
	s.mu.Lock()
	list := append(s.history[serverID], ev)
	if len(list) > 50 {
		list = list[len(list)-50:]
	}
	s.history[serverID] = list
	if event == EventError {
		s.lastErr[serverID] = msg
	}
	cb := s.hooks.OnEvent
	s.mu.Unlock()
	if cb != nil {
		cb(ev)
	}
}

// PrepareLaunchJVMArgs returns validated Geyser JVM flags to prepend when launching a Bedrock/Crossplay server.
func (s *Service) PrepareLaunchJVMArgs(inst model.ServerInstance) []string {
	if inst.Connect == nil {
		return nil
	}
	cfg := SanitizeConfig(*inst.Connect)
	if cfg.Edition != EditionBedrock && cfg.Edition != EditionCrossplay {
		return nil
	}
	bedrockPort := DefaultBedrockPort
	if s.hooks.ResolvePorts != nil {
		_, bp, _ := s.hooks.ResolvePorts(inst)
		if bp > 0 {
			bedrockPort = bp
		}
	}
	advertiseIP := ""
	advertiseIPv6 := ""
	switch cfg.Mode {
	case ModeLAN:
		// Never advertise a public address for LAN-only sessions.
	case ModeRelay:
		if ClassifyIPv4(cfg.Relay.ServerAddr) == WANClassPublicCandidate {
			advertiseIP = cfg.Relay.ServerAddr
		}
	default:
		s.mu.Lock()
		if rep, ok := s.reports[inst.ID]; ok {
			if rep.WANClass == WANClassPublicCandidate {
				advertiseIP = rep.WANIPv4
			}
			if !cfg.PreferIPv4Only && rep.HasGlobalIPv6 {
				advertiseIPv6 = rep.LocalIPv6
			}
		}
		s.mu.Unlock()
	}
	return BuildGeyserJVMFlagsDual(cfg.Edition, advertiseIP, advertiseIPv6, bedrockPort, cfg.Transport, cfg.PreferIPv4Only)
}

// Diagnose inspects the local network and router protocols without modifying router rules.
func (s *Service) Diagnose(ctx context.Context, serverID, customGateway string) (model.ConnectNetworkReport, error) {
	if s.hooks.GetServer != nil {
		if _, ok := s.hooks.GetServer(serverID); !ok {
			return model.ConnectNetworkReport{}, errors.New("servidor no encontrado")
		}
	}
	rep := InspectNetwork(ctx, customGateway)

	if s.hooks.GetServer != nil && s.hooks.GetServerStatus != nil && s.hooks.ResolvePorts != nil {
		if inst, ok := s.hooks.GetServer(serverID); ok {
			st := s.hooks.GetServerStatus(serverID)
			if st.Running {
				jp, _, _ := s.hooks.ResolvePorts(inst)
				if lat, _, _, err := PingMinecraftJavaLocal(ctx, jp); err == nil {
					rep.LatencyMs = lat
				}
			}
		}
	}

	s.mu.Lock()
	s.reports[serverID] = rep
	s.mu.Unlock()

	s.emit(serverID, EventInspected, fmt.Sprintf("Red inspeccionada (WAN: %s, UPnP: %v, PCP: %v, NAT-PMP: %v)", rep.WANClass, rep.UPnPAvailable, rep.PCPAvailable, rep.NATPMPAvailable), false, map[string]string{
		"wanClass": rep.WANClass,
		"gateway":  rep.GatewayIPv4,
		"localIp":  rep.LocalIPv4,
	})

	tryNext := "REVIEW_UPSTREAM_OR_OWN_RELAY"
	if rep.WANClass == WANClassPublicCandidate && (rep.UPnPAvailable || rep.PCPAvailable || rep.NATPMPAvailable) {
		tryNext = "DIRECT"
	} else if rep.HasGlobalIPv6 {
		tryNext = "DIRECT_IPV6_OR_RELAY"
	}
	s.emit(serverID, EventPlan, "Ruta recomendada: "+tryNext, false, map[string]string{
		"tryNext": tryNext,
	})
	return rep, nil
}

// Share starts a CraftDeck Connect session enforcing consent, ownership, conflict detection, and fallback rules.
func (s *Service) Share(ctx context.Context, req model.ConnectShareRequest) (model.ConnectSessionStatus, error) {
	if s.hooks.GetServer == nil {
		return model.ConnectSessionStatus{}, errors.New("gestor de servidores no inicializado")
	}
	inst, ok := s.hooks.GetServer(req.ServerID)
	if !ok {
		return model.ConnectSessionStatus{}, errors.New("servidor no encontrado")
	}

	cfg := DefaultConfig()
	if inst.Connect != nil {
		cfg = SanitizeConfig(*inst.Connect)
	}
	if req.Mode != "" {
		cfg.Mode = req.Mode
	}
	if req.Edition != "" {
		cfg.Edition = req.Edition
	}
	if req.Transport != "" {
		cfg.Transport = req.Transport
	}
	if req.CustomGateway != "" {
		cfg.CustomGateway = req.CustomGateway
	}
	if req.SessionMinutes > 0 {
		cfg.SessionMinutes = req.SessionMinutes
	}
	cfg.PreferIPv4Only = req.PreferIPv4Only
	if req.RelayServerIP != "" {
		cfg.Relay.ServerAddr = req.RelayServerIP
		cfg.Relay.Enabled = true
	}
	if req.RelayServerPort > 0 {
		cfg.Relay.ServerPort = req.RelayServerPort
	}
	if req.RelayFrpcPath != "" {
		cfg.Relay.FrpcPath = req.RelayFrpcPath
	}
	cfg = SanitizeConfig(cfg)

	javaPort, bedrockPort := DefaultJavaPort, DefaultBedrockPort
	if s.hooks.ResolvePorts != nil {
		jp, bp, _ := s.hooks.ResolvePorts(inst)
		if jp > 0 {
			javaPort = jp
		}
		if bp > 0 {
			bedrockPort = bp
		}
	}
	ports := RequiredPorts(cfg.Edition, javaPort, bedrockPort, cfg.Transport)

	// Block duplicate share on the same server or port collision with another actively shared server.
	s.mu.Lock()
	if _, exists := s.sessions[req.ServerID]; exists {
		s.mu.Unlock()
		return s.GetStatus(req.ServerID), errors.New("este servidor ya tiene una sesión de CraftDeck Connect activa")
	}
	for otherID, other := range s.sessions {
		for _, op := range other.ports {
			for _, np := range ports {
				if op.Port == np.Port && strings.EqualFold(op.Protocol, np.Protocol) {
					s.mu.Unlock()
					return s.GetStatus(req.ServerID), fmt.Errorf("el puerto %s ya está siendo compartido por otro servidor (%s)", portSpecKey(np), otherID)
				}
			}
		}
	}
	delete(s.lastErr, req.ServerID)
	delete(s.extVerif, req.ServerID)
	s.mu.Unlock()

	var srvStatus model.ServerStatus
	if s.hooks.GetServerStatus != nil {
		srvStatus = s.hooks.GetServerStatus(req.ServerID)
	}

	// Check port conflicts with unrelated processes.
	if busy := CheckPortConflicts(ports, srvStatus.PID); len(busy) > 0 {
		msg := "Puerto ocupado por otro proceso: " + strings.Join(busy, ", ")
		s.emit(req.ServerID, EventError, msg, false, nil)
		st := s.GetStatus(req.ServerID)
		st.State = StatePortBusy
		st.LastError = msg
		return st, errors.New(msg)
	}

	// LAN-only mode requires zero router modifications or external infrastructure.
	if cfg.Mode == ModeLAN {
		rep := InspectNetwork(ctx, cfg.CustomGateway)
		s.mu.Lock()
		s.reports[req.ServerID] = rep
		sessCtx, cancel := context.WithCancel(context.Background())
		s.sessions[req.ServerID] = &activeSession{
			sessionID:  newSessionID(),
			serverID:   req.ServerID,
			req:        req,
			method:     ModeLAN,
			publicIP:   "",
			ports:      ports,
			stopCh:     make(chan struct{}),
			doneCh:     make(chan struct{}),
			cancelFunc: cancel,
		}
		close(s.sessions[req.ServerID].doneCh)
		_ = sessCtx
		s.mu.Unlock()
		s.emit(req.ServerID, EventMappedUnverif, "Modo Red local LAN activo (sin cambios en el router).", false, nil)
		return s.GetStatus(req.ServerID), nil
	}

	// Relay mode (explicit).
	if cfg.Mode == ModeRelay {
		return s.startRelaySession(ctx, inst, cfg, ports)
	}

	// Direct / Auto / Advanced require explicit user authorization before touching router mappings.
	if !req.AuthorizePorts {
		msg := "Se requiere autorización explícita del anfitrión para publicar puertos temporales en el router."
		s.emit(req.ServerID, EventError, msg, false, nil)
		return s.GetStatus(req.ServerID), errors.New(msg)
	}

	// Validate router & WAN.
	rep := InspectNetwork(ctx, cfg.CustomGateway)
	s.mu.Lock()
	s.reports[req.ServerID] = rep
	s.mu.Unlock()
	s.emit(req.ServerID, EventInspected, fmt.Sprintf("WAN detectada: %s (%s)", MaskIP(rep.WANIPv4), rep.WANClass), false, map[string]string{
		"wanClass": rep.WANClass,
		"gateway":  rep.GatewayIPv4,
	})

	// Require running Java process socket ownership verification when server is running.
	var guard *ProcessGuard
	if srvStatus.Running && srvStatus.PID > 0 && rep.LocalIPv4 != "" {
		g, gerr := NewProcessGuard(srvStatus.PID, rep.LocalIPv4, ports)
		if gerr != nil {
			s.emit(req.ServerID, EventError, gerr.Error(), false, nil)
			return s.GetStatus(req.ServerID), gerr
		}
		guard = g
	}

	// Attempt Direct mapping in order: UPnP IGD -> PCP (RFC 6887) -> NAT-PMP (RFC 6886).
	if rep.WANClass == WANClassPublicCandidate && rep.GatewayIPv4 != "" {
		var mappers []PortMapper
		if rep.UPnPAvailable {
			if igd, err := DiscoverIGD(ctx, rep.GatewayIPv4); err == nil {
				mappers = append(mappers, igd)
			}
		}
		if rep.PCPAvailable && rep.LocalIPv4 != "" {
			mappers = append(mappers, NewPCPPortMapper(rep.GatewayIPv4, rep.LocalIPv4))
		}
		if rep.NATPMPAvailable && rep.LocalIPv4 != "" {
			mappers = append(mappers, NewNATPMPPortMapper(rep.GatewayIPv4, rep.LocalIPv4))
		}
		var lastMapErr error
		for _, pm := range mappers {
			sess := NewMappingSession(pm, rep.WANIPv4, ports)
			if rerr := sess.Renew(ctx); rerr == nil {
				return s.activateDirectSession(req, sess, guard, rep, ports, cfg.SessionMinutes)
			} else {
				lastMapErr = rerr
				_ = sess.Close(context.Background())
			}
		}
		if cfg.Mode == ModeDirect && lastMapErr != nil {
			s.emit(req.ServerID, EventError, lastMapErr.Error(), false, nil)
			return s.GetStatus(req.ServerID), lastMapErr
		}
	}

	// Direct IPv6 hint (no NAT mapping needed when global IPv6 is present and preferIPv4 is false).
	if cfg.Mode == ModeAuto && rep.HasGlobalIPv6 && !cfg.PreferIPv4Only {
		s.mu.Lock()
		_, cancel := context.WithCancel(context.Background())
		sess := &activeSession{
			sessionID:  newSessionID(),
			serverID:   req.ServerID,
			req:        req,
			method:     "ipv6",
			publicIP:   rep.LocalIPv6,
			ports:      ports,
			guard:      guard,
			stopCh:     make(chan struct{}),
			doneCh:     make(chan struct{}),
			cancelFunc: cancel,
		}
		close(sess.doneCh)
		s.sessions[req.ServerID] = sess
		s.mu.Unlock()
		s.emit(req.ServerID, EventMappedUnverif, "Conectividad IPv6 global disponible; el firewall local y el cliente deben permitir IPv6. Conectividad externa pendiente.", false, map[string]string{
			"method": "ipv6",
		})
		return s.GetStatus(req.ServerID), nil
	}

	// Auto fallback to configured CraftDeck Relay (native Go TLS 1.3 requires no external frpc binary).
	if cfg.Mode == ModeAuto && cfg.Relay.Enabled && cfg.Relay.ServerAddr != "" && cfg.Relay.ProfileDir != "" {
		return s.startRelaySession(ctx, inst, cfg, ports)
	}

	// Honest fallback: no valid Direct route and no Relay node configured.
	msg := "No fue posible publicar en modo directo (posible CGNAT, doble NAT o UPnP deshabilitado). Configura CraftDeck Relay o usa Red local LAN."
	s.emit(req.ServerID, EventError, msg, false, map[string]string{"state": StateRelayRequired})
	st := s.GetStatus(req.ServerID)
	st.State = StateRelayRequired
	st.LastError = msg
	return st, errors.New(msg)
}

func (s *Service) activateDirectSession(
	req model.ConnectShareRequest,
	mapper *MappingSession,
	guard *ProcessGuard,
	rep model.ConnectNetworkReport,
	ports []model.ConnectPortSpec,
	sessionMinutes int,
) (model.ConnectSessionStatus, error) {
	if sessionMinutes < 1 || sessionMinutes > MaxSessionMin {
		sessionMinutes = DefaultSessionMin
	}
	sessCtx, cancel := context.WithCancel(context.Background())
	as := &activeSession{
		sessionID:  newSessionID(),
		serverID:   req.ServerID,
		req:        req,
		method:     ModeDirect,
		publicIP:   rep.WANIPv4,
		ports:      ports,
		mapper:     mapper,
		guard:      guard,
		stopCh:     make(chan struct{}),
		doneCh:     make(chan struct{}),
		cancelFunc: cancel,
	}
	s.mu.Lock()
	s.sessions[req.ServerID] = as
	s.mu.Unlock()

	s.emit(req.ServerID, EventMappedUnverif, fmt.Sprintf("Puertos asignados en router (%s). Conectividad externa aún NO verificada.", mapper.Label()), false, map[string]string{
		"label":  mapper.Label(),
		"method": ModeDirect,
	})

	go s.runDirectMonitor(sessCtx, as, time.Duration(sessionMinutes)*time.Minute)
	return s.GetStatus(req.ServerID), nil
}

func (s *Service) runDirectMonitor(ctx context.Context, as *activeSession, duration time.Duration) {
	defer close(as.doneCh)
	endAt := time.Now().Add(duration)
	nextRenew := time.Now().Add(120 * time.Second)
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()

	for time.Now().Before(endAt) {
		select {
		case <-as.stopCh:
			s.cleanupSession(as)
			return
		case <-ctx.Done():
			s.cleanupSession(as)
			return
		case <-ticker.C:
			if as.guard != nil {
				if err := as.guard.Check(); err != nil {
					s.emit(as.serverID, EventError, err.Error(), false, nil)
					s.cleanupSession(as)
					return
				}
			}
			if time.Now().After(nextRenew) {
				rCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
				err := as.mapper.Renew(rCtx)
				cancel()
				if err != nil {
					evType := EventError
					if strings.Contains(err.Error(), "IP pública cambió") {
						evType = EventIPChanged
						s.mu.Lock()
						delete(s.extVerif, as.serverID)
						s.mu.Unlock()
					}
					s.emit(as.serverID, evType, err.Error(), false, nil)
					s.cleanupSession(as)
					return
				}
				s.emit(as.serverID, EventMappedUnverif, "Asignación temporal renovada (conectividad externa pendiente).", false, nil)
				nextRenew = time.Now().Add(120 * time.Second)
			}
		}
	}
	s.cleanupSession(as)
}

func (s *Service) startRelaySession(ctx context.Context, inst model.ServerInstance, cfg model.ConnectServerConfig, ports []model.ConnectPortSpec) (model.ConnectSessionStatus, error) {
	if cfg.Relay.ServerAddr == "" {
		return s.GetStatus(inst.ID), errors.New("configura la IPv4 pública del nodo CraftDeck Relay")
	}
	if cfg.Relay.ProfileDir == "" {
		return s.GetStatus(inst.ID), errors.New("genera primero los perfiles privados de CraftDeck Relay")
	}
	certPath := filepath.Join(cfg.Relay.ProfileDir, "host-pc", "ca.crt")
	if exp, valid, err := InspectRelayCert(certPath); err == nil && !valid {
		return s.GetStatus(inst.ID), fmt.Errorf("el certificado TLS de Relay caducó o no es válido (%s)", exp.Format(time.RFC3339))
	}

	hostDir := filepath.Join(cfg.Relay.ProfileDir, "host-pc")

	// Prefer CraftDeck's native pure-Go TLS 1.3 relay client when no external frpc binary is explicitly provided.
	if strings.TrimSpace(cfg.Relay.FrpcPath) == "" {
		nr := NewNativeRelayClient(cfg.Relay.ServerAddr, cfg.Relay.ServerPort, hostDir, ports, nil)
		if err := nr.Start(func(exitErr error) {
			if exitErr != nil {
				s.emit(inst.ID, EventError, fmt.Sprintf("CraftDeck Relay nativo se desconectó: %v", exitErr), false, nil)
			}
			s.emit(inst.ID, EventRelayStopped, "Túnel CraftDeck Relay nativo detenido.", false, nil)
		}); err != nil {
			s.emit(inst.ID, EventError, err.Error(), false, nil)
			return s.GetStatus(inst.ID), err
		}
		_, cancel := context.WithCancel(context.Background())
		as := &activeSession{
			sessionID:   newSessionID(),
			serverID:    inst.ID,
			method:      ModeRelay,
			publicIP:    cfg.Relay.ServerAddr,
			ports:       ports,
			nativeRelay: nr,
			stopCh:      make(chan struct{}),
			doneCh:      make(chan struct{}),
			cancelFunc:  cancel,
		}
		close(as.doneCh)
		s.mu.Lock()
		s.sessions[inst.ID] = as
		s.mu.Unlock()

		s.emit(inst.ID, EventRelayStarted, fmt.Sprintf("CraftDeck Relay nativo TLS 1.3 conectado hacia %s:%d (conectividad externa pendiente).", MaskIP(cfg.Relay.ServerAddr), cfg.Relay.ServerPort), false, map[string]string{
			"method": ModeRelay,
			"engine": "native-tls13",
		})
		return s.GetStatus(inst.ID), nil
	}

	if _, err := VerifyFRPConfig(ctx, cfg.Relay.ProfileDir, cfg.Relay.FrpcPath); err != nil {
		s.emit(inst.ID, EventError, err.Error(), false, nil)
		return s.GetStatus(inst.ID), err
	}
	s.emit(inst.ID, EventFRPConfigValid, "Configuración frpc validada correctamente.", false, nil)

	rp := &RelayProcess{}
	if err := rp.Start(cfg.Relay.FrpcPath, hostDir, nil, func(exitErr error) {
		if exitErr != nil {
			s.emit(inst.ID, EventError, fmt.Sprintf("frpc terminó inesperadamente: %v", exitErr), false, nil)
		}
		s.emit(inst.ID, EventRelayStopped, "Túnel CraftDeck Relay detenido.", false, nil)
	}); err != nil {
		s.emit(inst.ID, EventError, err.Error(), false, nil)
		return s.GetStatus(inst.ID), err
	}

	_, cancel := context.WithCancel(context.Background())
	as := &activeSession{
		sessionID:  newSessionID(),
		serverID:   inst.ID,
		method:     ModeRelay,
		publicIP:   cfg.Relay.ServerAddr,
		ports:      ports,
		relayProc:  rp,
		stopCh:     make(chan struct{}),
		doneCh:     make(chan struct{}),
		cancelFunc: cancel,
	}
	close(as.doneCh)
	s.mu.Lock()
	s.sessions[inst.ID] = as
	s.mu.Unlock()

	s.emit(inst.ID, EventRelayStarted, fmt.Sprintf("CraftDeck Relay (frpc) conectado hacia %s:%d (conectividad externa pendiente).", MaskIP(cfg.Relay.ServerAddr), cfg.Relay.ServerPort), false, map[string]string{
		"method": ModeRelay,
		"engine": "frpc",
	})
	return s.GetStatus(inst.ID), nil
}

func (s *Service) cleanupSession(as *activeSession) {
	as.cleanupOnce.Do(func() {
		s.mu.Lock()
		cur, ok := s.sessions[as.serverID]
		if ok && cur == as {
			delete(s.sessions, as.serverID)
			delete(s.extVerif, as.serverID)
		}
		s.mu.Unlock()

		if as.nativeRelay != nil {
			as.nativeRelay.Stop()
		}
		if as.relayProc != nil {
			as.relayProc.Stop()
		}
		if as.mapper != nil {
			warnings := as.mapper.Close(context.Background())
			if len(warnings) > 0 {
				s.emit(as.serverID, EventReviewCleanup, strings.Join(warnings, " | "), false, nil)
				return
			}
		}
		s.emit(as.serverID, EventClosed, "Sesión de CraftDeck Connect cerrada y limpiada.", false, nil)
	})
}

// Stop terminates an active Connect session cleanly and removes CraftDeck-owned router rules.
func (s *Service) Stop(serverID string) model.ConnectSessionStatus {
	s.mu.Lock()
	as, ok := s.sessions[serverID]
	if !ok {
		s.mu.Unlock()
		return s.GetStatus(serverID)
	}
	s.mu.Unlock()

	if as.cancelFunc != nil {
		as.cancelFunc()
	}
	select {
	case <-as.stopCh:
	default:
		close(as.stopCh)
	}
	select {
	case <-as.doneCh:
	case <-time.After(10 * time.Second):
	}
	s.cleanupSession(as)
	return s.GetStatus(serverID)
}

// MarkExternalVerified records an explicit MANUAL operator declaration of an external player join,
// strictly bound to the active sessionID, route method, and public IP.
// Two separate single-edition declarations (java + bedrock) are NEVER promoted to simultaneous Crossplay.
func (s *Service) MarkExternalVerified(serverID, edition string) model.ConnectSessionStatus {
	ed := strings.ToLower(strings.TrimSpace(edition))
	now := nowISO()
	s.mu.Lock()
	as := s.sessions[serverID]
	if as == nil {
		s.mu.Unlock()
		s.emit(serverID, EventError, "No hay sesión activa de CraftDeck Connect para registrar una declaración manual.", false, map[string]string{
			"source": "manual_declaration",
		})
		return s.GetStatus(serverID)
	}
	v := s.extVerif[serverID]
	if v.sessionID != as.sessionID || v.method != as.method || v.publicIP != as.publicIP {
		v = externalConfirmation{
			sessionID: as.sessionID,
			method:    as.method,
			publicIP:  as.publicIP,
			source:    "manual_declaration",
		}
	}
	switch ed {
	case EditionJava:
		v.javaManual = true
		v.at = now
	case EditionBedrock:
		v.bedrockManual = true
		v.at = now
	case EditionCrossplay:
		v.javaManual = true
		v.bedrockManual = true
		v.crossplaySimultaneous = true
		v.at = now
	default:
		s.mu.Unlock()
		return s.GetStatus(serverID)
	}
	s.extVerif[serverID] = v
	sessID := as.sessionID
	method := as.method
	s.mu.Unlock()

	details := map[string]string{
		"source":    "manual_declaration",
		"sessionId": sessID,
		"method":    method,
	}
	switch ed {
	case EditionJava:
		s.emit(serverID, EventJavaVerified, "Ingreso externo Java declarado manualmente (no equivale a verificación automática por Internet).", false, details)
	case EditionBedrock:
		s.emit(serverID, EventBedrockVerified, "Ingreso externo Bedrock declarado manualmente (no equivale a verificación automática por Internet).", false, details)
	case EditionCrossplay:
		s.emit(serverID, EventCrossplayVerif, "Crossplay simultáneo Java + Bedrock declarado manualmente (no equivale a verificación automática por Internet).", false, details)
	}
	return s.GetStatus(serverID)
}

// OnServerExited tears down any active Connect session bound to a stopped/crashed Java server.
func (s *Service) OnServerExited(serverID string) {
	s.mu.Lock()
	_, active := s.sessions[serverID]
	s.mu.Unlock()
	if active {
		s.Stop(serverID)
	}
}

// Shutdown cleanly closes every active Connect session before CraftDeck exits.
func (s *Service) Shutdown() {
	s.mu.Lock()
	ids := make([]string, 0, len(s.sessions))
	for id := range s.sessions {
		ids = append(ids, id)
	}
	s.mu.Unlock()
	for _, id := range ids {
		s.Stop(id)
	}
}

// GetStatus returns the live, honest CraftDeck Connect status for serverID.
func (s *Service) GetStatus(serverID string) model.ConnectSessionStatus {
	cfg := DefaultConfig()
	javaPort, bedrockPort := DefaultJavaPort, DefaultBedrockPort
	serverDir := ""
	if s.hooks.GetServer != nil {
		if inst, ok := s.hooks.GetServer(serverID); ok {
			serverDir = inst.Dir
			if inst.Connect != nil {
				cfg = SanitizeConfig(*inst.Connect)
			}
			if s.hooks.ResolvePorts != nil {
				jp, bp, _ := s.hooks.ResolvePorts(inst)
				if jp > 0 {
					javaPort = jp
				}
				if bp > 0 {
					bedrockPort = bp
				}
			}
		}
	}

	var srvSt model.ServerStatus
	if s.hooks.GetServerStatus != nil {
		srvSt = s.hooks.GetServerStatus(serverID)
	}

	geyser, floodgate, via := false, false, []string{}
	if serverDir != "" {
		geyser, floodgate, via = DetectInstalledCrossplay(serverDir)
		if via == nil {
			via = []string{}
		}
	}

	s.mu.Lock()
	rep := s.reports[serverID]
	as := s.sessions[serverID]
	hist := append([]model.ConnectEvent(nil), s.history[serverID]...)
	lastErr := s.lastErr[serverID]
	verif := s.extVerif[serverID]
	s.mu.Unlock()

	if hist == nil {
		hist = []model.ConnectEvent{}
	}

	upnpSt := "unknown"
	pcpSt := "unknown"
	pmpSt := "unknown"
	if rep.InspectedAt != "" {
		if rep.UPnPAvailable {
			upnpSt = "available"
		} else {
			upnpSt = "unavailable"
		}
		if rep.PCPAvailable {
			pcpSt = "available"
		} else {
			pcpSt = "unavailable"
		}
		if rep.NATPMPAvailable {
			pmpSt = "available"
		} else {
			pmpSt = "unavailable"
		}
	}

	state := StateIdle
	active := false
	sessionID := ""
	methodUsed := ""
	relayRunning := false
	var activeMappings []model.ConnectPortSpec
	var validVerif externalConfirmation

	pubIP := rep.WANIPv4
	if as != nil {
		active = true
		sessionID = as.sessionID
		methodUsed = as.method
		if as.method == ModeRelay && cfg.Relay.ServerAddr != "" {
			pubIP = cfg.Relay.ServerAddr
		} else if as.method == "ipv6" {
			pubIP = rep.LocalIPv6
		} else if as.method == ModeLAN {
			pubIP = ""
		} else if as.publicIP != "" {
			pubIP = as.publicIP
		}
		activeMappings = append([]model.ConnectPortSpec(nil), as.ports...)
		if as.mapper != nil && upnpSt == "available" {
			upnpSt = "active"
		}
		if (as.relayProc != nil && as.relayProc.IsRunning()) || (as.nativeRelay != nil && as.nativeRelay.IsRunning()) {
			relayRunning = true
		}
		// Confirmation is ONLY valid if bound to this exact active session, route method, and public IP.
		if verif.sessionID == as.sessionID && verif.method == as.method && verif.publicIP == pubIP {
			validVerif = verif
		}
		switch {
		case validVerif.crossplaySimultaneous:
			state = StateCrossplayVerified
		case validVerif.javaManual && cfg.Edition == EditionJava:
			state = StateJavaVerified
		case validVerif.bedrockManual && cfg.Edition == EditionBedrock:
			state = StateBedrockVerified
		case methodUsed == ModeLAN:
			state = StateLocalAvailable
		case methodUsed == ModeDirect || methodUsed == ModeRelay || methodUsed == "ipv6":
			state = StatePortsMappedUnverif
		default:
			state = StateExternalPending
		}
	} else if lastErr != "" {
		if strings.Contains(strings.ToLower(lastErr), "ocupado") {
			state = StatePortBusy
		} else if strings.Contains(strings.ToLower(lastErr), "cgnat") || strings.Contains(strings.ToLower(lastErr), "relay") {
			state = StateRelayRequired
		} else {
			state = StateFailed
		}
	} else if srvSt.Running {
		state = StateServerStarted
	}
	if activeMappings == nil {
		activeMappings = []model.ConnectPortSpec{}
	}
	if !active && cfg.Mode == ModeRelay && cfg.Relay.ServerAddr != "" {
		pubIP = cfg.Relay.ServerAddr
	}
	warnings := append([]string(nil), rep.Warnings...)
	if warnings == nil {
		warnings = []string{}
	}
	geyserTargetMC := ""
	if s.hooks.GetServer != nil {
		if inst, ok := s.hooks.GetServer(serverID); ok && geyser {
			if needed, targetMC, detected := NeedsViaVersionForGeyser(inst.Dir, inst.MCVersion); detected {
				geyserTargetMC = targetMC
				if needed && EngineSupportFor(inst.Type).ViaVersionSupported {
					hasVia := false
					for _, vp := range via {
						if strings.EqualFold(vp, "ViaVersion") {
							hasVia = true
							break
						}
					}
					if !hasVia {
						warnings = append(warnings, fmt.Sprintf("El JAR instalado de Geyser apunta a Minecraft Java %s y tu servidor es %s; instala ViaVersion para aceptar clientes recientes.", targetMC, inst.MCVersion))
					}
				}
			}
		}
	}
	stunSummary := ""
	if rep.InspectedAt != "" {
		if !rep.STUNReachable {
			stunSummary = "STUN unreachable (ephemeral outbound socket; does not prove CGNAT)"
		} else if rep.STUNSymmetricNAT {
			stunSummary = fmt.Sprintf("Symmetric outbound UDP (%d -> %d/%d, ephemeral socket)", rep.STUNLocalUDPPort, rep.STUNMappedPort1, rep.STUNMappedPort2)
		} else if rep.STUNUDPRemapped {
			stunSummary = fmt.Sprintf("Outbound UDP remapped (%d -> %d, ephemeral socket)", rep.STUNLocalUDPPort, rep.STUNMappedPort1)
		} else {
			stunSummary = fmt.Sprintf("Outbound UDP preserved (%d -> %d, ephemeral socket)", rep.STUNLocalUDPPort, rep.STUNMappedPort1)
		}
	}

	return model.ConnectSessionStatus{
		ServerID:                       serverID,
		Active:                         active,
		SessionID:                      sessionID,
		Mode:                           cfg.Mode,
		MethodUsed:                     methodUsed,
		Edition:                        cfg.Edition,
		State:                          state,
		ServerRunning:                  srvSt.Running,
		PID:                            srvSt.PID,
		LocalIPv4:                      rep.LocalIPv4,
		PublicIP:                       pubIP,
		PublicIPMasked:                 MaskIP(pubIP),
		GatewayIPv4:                    rep.GatewayIPv4,
		JavaPort:                       javaPort,
		BedrockPort:                    bedrockPort,
		IPv6Available:                  rep.HasGlobalIPv6,
		IPv6Address:                    rep.LocalIPv6,
		UPnPStatus:                     upnpSt,
		PCPStatus:                      pcpSt,
		NATPMPStatus:                   pmpSt,
		PossibleCGNAT:                  rep.PossibleCGNAT,
		PossibleDoubleNAT:              rep.PossibleDoubleNAT,
		LatencyMs:                      rep.LatencyMs,
		LastExternalCheck:              validVerif.at,
		ExternalVerified:               validVerif.javaManual || validVerif.bedrockManual || validVerif.crossplaySimultaneous,
		ExternalVerificationSource:     validVerif.source,
		JavaExternalConfirmed:          validVerif.javaManual,
		BedrockExternalConfirmed:       validVerif.bedrockManual,
		CrossplaySimultaneousConfirmed: validVerif.crossplaySimultaneous,
		STUNSummary:                    stunSummary,
		GeyserTargetMCVersion:          geyserTargetMC,
		ActiveMappings:                 activeMappings,
		GeyserInstalled:                geyser,
		FloodgateInstalled:             floodgate,
		ViaInstalled:                   via,
		JavaFlags:                      BuildGeyserJVMFlagsDual(cfg.Edition, pubIP, rep.LocalIPv6, bedrockPort, cfg.Transport, cfg.PreferIPv4Only),
		RelayConfigured:                cfg.Relay.ServerAddr != "" && cfg.Relay.ProfileDir != "",
		RelayRunning:                   relayRunning,
		Warnings:                       warnings,
		LastError:                      lastErr,
		RecentEvents:                   hist,
	}
}
