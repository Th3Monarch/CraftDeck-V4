// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Manuel Guia (Th3Monarch) <craftdeckv4@gmail.com>

package connect

import (
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/model"
)

const (
	frameAuthReq     byte = 0x01
	frameAuthResp    byte = 0x02
	framePing        byte = 0x03
	framePong        byte = 0x04
	frameTCPOpen     byte = 0x10
	frameTCPData     byte = 0x11
	frameTCPClose    byte = 0x12
	frameUDPDatagram byte = 0x20

	maxRelayPayloadBytes = 65536
	relayHeaderBytes     = 11 // type(1) + streamID(4) + port(2) + length(4)
	udpSessionIdleTTL          = 60 * time.Second
	DefaultMaxRelayTCPConns    = 128
	DefaultMaxRelayUDPSessions = 256
)

// NativeRelayStats exposes observable per-channel counters without exposing secrets or player data.
type NativeRelayStats struct {
	ActiveHostSessions int64
	TCPConnsAccepted   int64
	TCPActiveConns     int64
	TCPRejectedLimit   int64
	TCPBytesIn         int64
	TCPBytesOut        int64
	UDPDatagramsIn     int64
	UDPDatagramsOut    int64
	ActiveUDPSessions  int64
	UDPRejectedLimit   int64
	LastTLSVersion     uint16
}

type relayFrame struct {
	typ      byte
	streamID uint32
	port     uint16
	payload  []byte
}

func writeRelayFrame(w io.Writer, mu *sync.Mutex, f relayFrame) error {
	if len(f.payload) > maxRelayPayloadBytes {
		return fmt.Errorf("relay payload exceeds limit (%d > %d)", len(f.payload), maxRelayPayloadBytes)
	}
	var hdr [relayHeaderBytes]byte
	hdr[0] = f.typ
	binary.BigEndian.PutUint32(hdr[1:5], f.streamID)
	binary.BigEndian.PutUint16(hdr[5:7], f.port)
	binary.BigEndian.PutUint32(hdr[7:11], uint32(len(f.payload)))

	if mu != nil {
		mu.Lock()
		defer mu.Unlock()
	}
	if _, err := w.Write(hdr[:]); err != nil {
		return err
	}
	if len(f.payload) > 0 {
		if _, err := w.Write(f.payload); err != nil {
			return err
		}
	}
	return nil
}

func readRelayFrame(r io.Reader) (relayFrame, error) {
	var hdr [relayHeaderBytes]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return relayFrame{}, err
	}
	f := relayFrame{
		typ:      hdr[0],
		streamID: binary.BigEndian.Uint32(hdr[1:5]),
		port:     binary.BigEndian.Uint16(hdr[5:7]),
	}
	length := binary.BigEndian.Uint32(hdr[7:11])
	if length > maxRelayPayloadBytes {
		return relayFrame{}, fmt.Errorf("invalid relay frame length %d", length)
	}
	if length > 0 {
		f.payload = make([]byte, length)
		if _, err := io.ReadFull(r, f.payload); err != nil {
			return relayFrame{}, err
		}
	}
	return f, nil
}

func encodeUDPDatagram(addrStr string, data []byte) ([]byte, error) {
	if len(addrStr) > 255 {
		return nil, errors.New("udp client address too long")
	}
	if 1+len(addrStr)+len(data) > maxRelayPayloadBytes {
		return nil, errors.New("udp datagram too large for relay frame")
	}
	buf := make([]byte, 1+len(addrStr)+len(data))
	buf[0] = byte(len(addrStr))
	copy(buf[1:1+len(addrStr)], addrStr)
	copy(buf[1+len(addrStr):], data)
	return buf, nil
}

func decodeUDPDatagram(payload []byte) (addrStr string, data []byte, err error) {
	if len(payload) < 2 {
		return "", nil, errors.New("truncated udp relay frame")
	}
	alen := int(payload[0])
	if alen <= 0 || 1+alen > len(payload) {
		return "", nil, errors.New("invalid udp address length in relay frame")
	}
	return string(payload[1 : 1+alen]), payload[1+alen:], nil
}

type relayAuthReq struct {
	Token string                  `json:"token"`
	Ports []model.ConnectPortSpec `json:"ports"`
}

type relayAuthResp struct {
	OK    bool   `json:"ok"`
	Error string `json:"error,omitempty"`
}

// NativeRelayServer is CraftDeck's pure-Go TLS 1.3 TCP+UDP reverse relay server (alternative to external unsigned frps).
type NativeRelayServer struct {
	profileDir         string
	bindAddr           string
	controlPort        int
	allowedPorts       map[int]bool
	portRemap          map[int]int // optional logicalPort -> bindPort remap for tests
	maxTCPConns        int
	maxUDPSessions     int
	allowedControlCIDR *net.IPNet

	tokenMu       sync.RWMutex
	expectedToken string

	statsActiveHosts  atomic.Int64
	statsTCPAccepted  atomic.Int64
	statsTCPActive    atomic.Int64
	statsTCPLimit     atomic.Int64
	statsTCPBytesIn   atomic.Int64
	statsTCPBytesOut  atomic.Int64
	statsUDPDgramsIn  atomic.Int64
	statsUDPDgramsOut atomic.Int64
	statsUDPActive    atomic.Int64
	statsUDPLimit     atomic.Int64
	statsLastTLS      atomic.Uint32

	mu        sync.Mutex
	controlLn net.Listener
	running   bool
	stopCh    chan struct{}
	wg        sync.WaitGroup
}

// NewNativeRelayServer creates a pure-Go TLS 1.3 relay server backed by public-node/{relay.crt,relay.key,session.token}.
func NewNativeRelayServer(profileDir, bindAddr string, controlPort int, allowedPorts []int, portRemap map[int]int) *NativeRelayServer {
	if strings.TrimSpace(bindAddr) == "" {
		bindAddr = "0.0.0.0"
	}
	if controlPort <= 0 || controlPort > 65535 {
		controlPort = DefaultRelayPort
	}
	allowed := make(map[int]bool, len(allowedPorts))
	for _, p := range allowedPorts {
		if p > 0 && p <= 65535 {
			allowed[p] = true
		}
	}
	if len(allowed) == 0 {
		allowed[DefaultJavaPort] = true
		allowed[DefaultBedrockPort] = true
	}
	return &NativeRelayServer{
		profileDir:     profileDir,
		bindAddr:       bindAddr,
		controlPort:    controlPort,
		allowedPorts:   allowed,
		portRemap:      portRemap,
		maxTCPConns:    DefaultMaxRelayTCPConns,
		maxUDPSessions: DefaultMaxRelayUDPSessions,
		stopCh:         make(chan struct{}),
	}
}

// SetLimits configures bounded TCP connection and UDP client-session caps before Start().
func (s *NativeRelayServer) SetLimits(maxTCPConns, maxUDPSessions int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if maxTCPConns > 0 {
		s.maxTCPConns = maxTCPConns
	}
	if maxUDPSessions > 0 {
		s.maxUDPSessions = maxUDPSessions
	}
}

// SetAllowedControlCIDR optionally restricts incoming TLS control connections (7000/TCP) to one CIDR/host range.
func (s *NativeRelayServer) SetAllowedControlCIDR(cidr string) error {
	trimmed := strings.TrimSpace(cidr)
	if trimmed == "" {
		s.mu.Lock()
		s.allowedControlCIDR = nil
		s.mu.Unlock()
		return nil
	}
	_, ipNet, err := net.ParseCIDR(trimmed)
	if err != nil {
		return fmt.Errorf("CIDR inválido para -control-cidr: %w", err)
	}
	s.mu.Lock()
	s.allowedControlCIDR = ipNet
	s.mu.Unlock()
	return nil
}

// Stats returns a snapshot of current relay counters.
func (s *NativeRelayServer) Stats() NativeRelayStats {
	return NativeRelayStats{
		ActiveHostSessions: s.statsActiveHosts.Load(),
		TCPConnsAccepted:   s.statsTCPAccepted.Load(),
		TCPActiveConns:     s.statsTCPActive.Load(),
		TCPRejectedLimit:   s.statsTCPLimit.Load(),
		TCPBytesIn:         s.statsTCPBytesIn.Load(),
		TCPBytesOut:        s.statsTCPBytesOut.Load(),
		UDPDatagramsIn:     s.statsUDPDgramsIn.Load(),
		UDPDatagramsOut:    s.statsUDPDgramsOut.Load(),
		ActiveUDPSessions:  s.statsUDPActive.Load(),
		UDPRejectedLimit:   s.statsUDPLimit.Load(),
		LastTLSVersion:     uint16(s.statsLastTLS.Load()),
	}
}

// ReloadToken rereads session.token from profileDir so rotated/revoked tokens take effect immediately
// for subsequent host authentications.
func (s *NativeRelayServer) ReloadToken() error {
	tokPath := filepath.Join(s.profileDir, "session.token")
	tokBytes, err := os.ReadFile(tokPath)
	if err != nil {
		return fmt.Errorf("error leyendo session.token del relay: %w", err)
	}
	tok := strings.TrimSpace(string(tokBytes))
	if tok == "" {
		return errors.New("session.token está vacío")
	}
	s.tokenMu.Lock()
	s.expectedToken = tok
	s.tokenMu.Unlock()
	return nil
}

func (s *NativeRelayServer) currentToken() string {
	s.tokenMu.RLock()
	defer s.tokenMu.RUnlock()
	return s.expectedToken
}

// ControlAddr returns the bound TCP address of the control listener once started.
func (s *NativeRelayServer) ControlAddr() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.controlLn == nil {
		return ""
	}
	return s.controlLn.Addr().String()
}

// Start binds the TLS 1.3 control socket and starts accepting authenticated host sessions.
func (s *NativeRelayServer) Start() error {
	certPath := filepath.Join(s.profileDir, "relay.crt")
	keyPath := filepath.Join(s.profileDir, "relay.key")

	if _, valid, err := InspectRelayCert(certPath); err != nil {
		return fmt.Errorf("certificado relay inválido: %w", err)
	} else if !valid {
		return errors.New("el certificado TLS del servidor relay está caducado")
	}

	cert, err := tls.LoadX509KeyPair(certPath, keyPath)
	if err != nil {
		return fmt.Errorf("error cargando clave/certificado TLS del relay: %w", err)
	}
	if err := s.ReloadToken(); err != nil {
		return err
	}

	tlsCfg := &tls.Config{
		Certificates: []tls.Certificate{cert},
		MinVersion:   tls.VersionTLS13,
	}
	addr := net.JoinHostPort(s.bindAddr, fmt.Sprintf("%d", s.controlPort))
	ln, err := tls.Listen("tcp", addr, tlsCfg)
	if err != nil {
		return fmt.Errorf("no se pudo escuchar en %s: %w", addr, err)
	}

	s.mu.Lock()
	s.controlLn = ln
	s.running = true
	s.stopCh = make(chan struct{})
	stopCh := s.stopCh
	cidr := s.allowedControlCIDR
	s.mu.Unlock()

	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		for {
			conn, aerr := ln.Accept()
			if aerr != nil {
				select {
				case <-stopCh:
					return
				default:
					return
				}
			}
			if cidr != nil {
				if ta, ok := conn.RemoteAddr().(*net.TCPAddr); ok && !cidr.Contains(ta.IP) {
					_ = conn.Close()
					continue
				}
			}
			s.wg.Add(1)
			go func(c net.Conn) {
				defer s.wg.Done()
				s.handleHostSession(c, stopCh)
			}(conn)
		}
	}()
	return nil
}

// Stop closes the control listener and waits for active host sessions to shut down cleanly.
func (s *NativeRelayServer) Stop() {
	s.mu.Lock()
	if !s.running {
		s.mu.Unlock()
		return
	}
	s.running = false
	close(s.stopCh)
	ln := s.controlLn
	s.controlLn = nil
	s.mu.Unlock()
	if ln != nil {
		_ = ln.Close()
	}
	s.wg.Wait()
}

func (s *NativeRelayServer) bindPortFor(logicalPort int) int {
	if s.portRemap != nil {
		if rp, ok := s.portRemap[logicalPort]; ok && rp > 0 {
			return rp
		}
	}
	return logicalPort
}

func (s *NativeRelayServer) handleHostSession(ctrl net.Conn, stopCh <-chan struct{}) {
	defer ctrl.Close()
	if tc, ok := ctrl.(*tls.Conn); ok {
		_ = tc.SetDeadline(time.Now().Add(8 * time.Second))
		if err := tc.Handshake(); err != nil {
			return
		}
		s.statsLastTLS.Store(uint32(tc.ConnectionState().Version))
	}
	_ = ctrl.SetDeadline(time.Now().Add(10 * time.Second))
	first, err := readRelayFrame(ctrl)
	if err != nil || first.typ != frameAuthReq {
		_ = writeRelayFrame(ctrl, nil, relayFrame{typ: frameAuthResp, payload: mustJSON(relayAuthResp{OK: false, Error: "auth required"})})
		return
	}
	var req relayAuthReq
	if err := json.Unmarshal(first.payload, &req); err != nil {
		_ = writeRelayFrame(ctrl, nil, relayFrame{typ: frameAuthResp, payload: mustJSON(relayAuthResp{OK: false, Error: "invalid auth payload"})})
		return
	}
	expectedToken := s.currentToken()
	if expectedToken == "" || subtle.ConstantTimeCompare([]byte(strings.TrimSpace(req.Token)), []byte(expectedToken)) != 1 {
		_ = writeRelayFrame(ctrl, nil, relayFrame{typ: frameAuthResp, payload: mustJSON(relayAuthResp{OK: false, Error: "invalid token"})})
		return
	}
	for _, p := range req.Ports {
		if !s.allowedPorts[p.Port] {
			_ = writeRelayFrame(ctrl, nil, relayFrame{typ: frameAuthResp, payload: mustJSON(relayAuthResp{OK: false, Error: fmt.Sprintf("port %d not allowed", p.Port)})})
			return
		}
	}
	_ = ctrl.SetDeadline(time.Time{})

	s.mu.Lock()
	maxTCP := s.maxTCPConns
	maxUDP := s.maxUDPSessions
	s.mu.Unlock()
	if maxTCP <= 0 {
		maxTCP = DefaultMaxRelayTCPConns
	}
	if maxUDP <= 0 {
		maxUDP = DefaultMaxRelayUDPSessions
	}

	s.statsActiveHosts.Add(1)
	defer s.statsActiveHosts.Add(-1)

	var writeMu sync.Mutex
	var (
		tcpListeners []net.Listener
		udpConns     = make(map[uint16]*net.UDPConn)
		udpSessMu    sync.Mutex
		udpSessions  = make(map[string]time.Time)
		streamsMu    sync.Mutex
		streams      = make(map[uint32]net.Conn)
		nextStreamID uint32
		sessDone     = make(chan struct{})
		closeOnce    sync.Once
	)

	closeAll := func() {
		closeOnce.Do(func() {
			close(sessDone)
			_ = ctrl.Close()
			for _, ln := range tcpListeners {
				_ = ln.Close()
			}
			for _, uc := range udpConns {
				_ = uc.Close()
			}
			streamsMu.Lock()
			for id, c := range streams {
				_ = c.Close()
				delete(streams, id)
				s.statsTCPActive.Add(-1)
			}
			streamsMu.Unlock()
			udpSessMu.Lock()
			removed := len(udpSessions)
			clear(udpSessions)
			udpSessMu.Unlock()
			if removed > 0 {
				s.statsUDPActive.Add(-int64(removed))
			}
		})
	}
	defer closeAll()

	// Watch global stop signal and expire idle server-side UDP client entries.
	go func() {
		t := time.NewTicker(15 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-stopCh:
				closeAll()
				return
			case <-sessDone:
				return
			case <-t.C:
				now := time.Now()
				udpSessMu.Lock()
				var expired int64
				for k, last := range udpSessions {
					if now.Sub(last) > udpSessionIdleTTL {
						delete(udpSessions, k)
						expired++
					}
				}
				udpSessMu.Unlock()
				if expired > 0 {
					s.statsUDPActive.Add(-expired)
				}
			}
		}
	}()

	// Bind requested public TCP & UDP listeners.
	for _, spec := range req.Ports {
		bindPort := s.bindPortFor(spec.Port)
		if strings.EqualFold(spec.Protocol, "UDP") {
			ua, uerr := net.ResolveUDPAddr("udp", net.JoinHostPort(s.bindAddr, fmt.Sprintf("%d", bindPort)))
			if uerr != nil {
				_ = writeRelayFrame(ctrl, &writeMu, relayFrame{typ: frameAuthResp, payload: mustJSON(relayAuthResp{OK: false, Error: uerr.Error()})})
				return
			}
			uc, uerr := net.ListenUDP("udp", ua)
			if uerr != nil {
				_ = writeRelayFrame(ctrl, &writeMu, relayFrame{typ: frameAuthResp, payload: mustJSON(relayAuthResp{OK: false, Error: uerr.Error()})})
				return
			}
			logicalPort := uint16(spec.Port)
			udpConns[logicalPort] = uc
			go func(conn *net.UDPConn, lp uint16) {
				buf := make([]byte, 2048)
				for {
					n, raddr, rerr := conn.ReadFromUDP(buf)
					if rerr != nil {
						return
					}
					key := fmt.Sprintf("%d|%s", lp, raddr.String())
					now := time.Now()
					udpSessMu.Lock()
					_, exists := udpSessions[key]
					if !exists && len(udpSessions) >= maxUDP {
						udpSessMu.Unlock()
						s.statsUDPLimit.Add(1)
						continue
					}
					udpSessions[key] = now
					udpSessMu.Unlock()
					if !exists {
						s.statsUDPActive.Add(1)
					}
					payload, eerr := encodeUDPDatagram(raddr.String(), buf[:n])
					if eerr != nil {
						continue
					}
					s.statsUDPDgramsIn.Add(1)
					if werr := writeRelayFrame(ctrl, &writeMu, relayFrame{typ: frameUDPDatagram, port: lp, payload: payload}); werr != nil {
						closeAll()
						return
					}
				}
			}(uc, logicalPort)
		} else {
			ln, lerr := net.Listen("tcp", net.JoinHostPort(s.bindAddr, fmt.Sprintf("%d", bindPort)))
			if lerr != nil {
				_ = writeRelayFrame(ctrl, &writeMu, relayFrame{typ: frameAuthResp, payload: mustJSON(relayAuthResp{OK: false, Error: lerr.Error()})})
				return
			}
			tcpListeners = append(tcpListeners, ln)
			logicalPort := uint16(spec.Port)
			go func(listener net.Listener, lp uint16) {
				for {
					extConn, aerr := listener.Accept()
					if aerr != nil {
						return
					}
					streamsMu.Lock()
					if len(streams) >= maxTCP {
						streamsMu.Unlock()
						s.statsTCPLimit.Add(1)
						_ = extConn.Close()
						continue
					}
					sid := atomic.AddUint32(&nextStreamID, 1)
					streams[sid] = extConn
					streamsMu.Unlock()
					s.statsTCPAccepted.Add(1)
					s.statsTCPActive.Add(1)
					if werr := writeRelayFrame(ctrl, &writeMu, relayFrame{typ: frameTCPOpen, streamID: sid, port: lp}); werr != nil {
						streamsMu.Lock()
						if _, ok := streams[sid]; ok {
							delete(streams, sid)
							s.statsTCPActive.Add(-1)
						}
						streamsMu.Unlock()
						_ = extConn.Close()
						closeAll()
						return
					}
					go func(id uint32, c net.Conn, port uint16) {
						defer func() {
							streamsMu.Lock()
							if _, ok := streams[id]; ok {
								delete(streams, id)
								s.statsTCPActive.Add(-1)
							}
							streamsMu.Unlock()
							_ = c.Close()
							_ = writeRelayFrame(ctrl, &writeMu, relayFrame{typ: frameTCPClose, streamID: id, port: port})
						}()
						buf := make([]byte, 16*1024)
						for {
							n, rerr := c.Read(buf)
							if n > 0 {
								s.statsTCPBytesIn.Add(int64(n))
								if werr := writeRelayFrame(ctrl, &writeMu, relayFrame{typ: frameTCPData, streamID: id, port: port, payload: buf[:n]}); werr != nil {
									closeAll()
									return
								}
							}
							if rerr != nil {
								return
							}
						}
					}(sid, extConn, lp)
				}
			}(ln, logicalPort)
		}
	}

	if err := writeRelayFrame(ctrl, &writeMu, relayFrame{typ: frameAuthResp, payload: mustJSON(relayAuthResp{OK: true})}); err != nil {
		return
	}

	// Control read loop from host client.
	for {
		f, err := readRelayFrame(ctrl)
		if err != nil {
			return
		}
		switch f.typ {
		case framePing:
			_ = writeRelayFrame(ctrl, &writeMu, relayFrame{typ: framePong})
		case frameTCPData:
			streamsMu.Lock()
			c := streams[f.streamID]
			streamsMu.Unlock()
			if c != nil && len(f.payload) > 0 {
				if n, werr := c.Write(f.payload); werr != nil {
					_ = c.Close()
				} else {
					s.statsTCPBytesOut.Add(int64(n))
				}
			}
		case frameTCPClose:
			streamsMu.Lock()
			c, ok := streams[f.streamID]
			if ok {
				delete(streams, f.streamID)
				s.statsTCPActive.Add(-1)
			}
			streamsMu.Unlock()
			if c != nil {
				_ = c.Close()
			}
		case frameUDPDatagram:
			uc := udpConns[f.port]
			if uc == nil {
				continue
			}
			addrStr, data, derr := decodeUDPDatagram(f.payload)
			if derr != nil {
				continue
			}
			if raddr, rerr := net.ResolveUDPAddr("udp", addrStr); rerr == nil {
				if _, werr := uc.WriteToUDP(data, raddr); werr == nil {
					s.statsUDPDgramsOut.Add(1)
				}
			}
		}
	}
}

// NativeRelayClient connects outbound over TLS 1.3 to a CraftDeck NativeRelayServer without any external binary.
type NativeRelayClient struct {
	serverAddr   string
	serverPort   int
	hostPCDir    string
	ports        []model.ConnectPortSpec
	localPortMap map[int]int // optional logicalPort -> localPort override for tests

	mu         sync.Mutex
	conn       net.Conn
	running    bool
	tlsVersion uint16
	logs       []string
	stopCh     chan struct{}
	doneCh     chan struct{}
}

// NewNativeRelayClient constructs a pure-Go CraftDeck Relay client.
func NewNativeRelayClient(serverAddr string, serverPort int, hostPCDir string, ports []model.ConnectPortSpec, localPortMap map[int]int) *NativeRelayClient {
	if serverPort <= 0 || serverPort > 65535 {
		serverPort = DefaultRelayPort
	}
	return &NativeRelayClient{
		serverAddr:   strings.TrimSpace(serverAddr),
		serverPort:   serverPort,
		hostPCDir:    hostPCDir,
		ports:        append([]model.ConnectPortSpec(nil), ports...),
		localPortMap: localPortMap,
	}
}

func (c *NativeRelayClient) localPortFor(logicalPort int) int {
	if c.localPortMap != nil {
		if lp, ok := c.localPortMap[logicalPort]; ok && lp > 0 {
			return lp
		}
	}
	return logicalPort
}

func (c *NativeRelayClient) logf(token, format string, args ...any) {
	line := fmt.Sprintf(format, args...)
	if token != "" && strings.Contains(line, token) {
		line = strings.ReplaceAll(line, token, "[REDACTED]")
	}
	c.mu.Lock()
	c.logs = append(c.logs, line)
	if len(c.logs) > 40 {
		c.logs = c.logs[len(c.logs)-40:]
	}
	c.mu.Unlock()
}

// Start connects to the remote CraftDeck Relay server, authenticates over TLS 1.3, and begins forwarding TCP+UDP.
func (c *NativeRelayClient) Start(onExit func(error)) error {
	c.mu.Lock()
	if c.running {
		c.mu.Unlock()
		return errors.New("el cliente CraftDeck Relay nativo ya está en ejecución")
	}
	c.mu.Unlock()

	caPath := filepath.Join(c.hostPCDir, "ca.crt")
	if _, valid, err := InspectRelayCert(caPath); err != nil {
		return fmt.Errorf("CA TLS del relay inválida: %w", err)
	} else if !valid {
		return errors.New("la CA TLS del relay está caducada")
	}
	caPEM, err := os.ReadFile(caPath)
	if err != nil {
		return err
	}
	tokRaw, err := ReadHostToken(c.hostPCDir)
	if err != nil {
		return err
	}
	token := strings.TrimSpace(tokRaw)
	if token == "" {
		return errors.New("session.token está vacío")
	}

	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(caPEM) {
		return errors.New("no se pudo cargar ca.crt")
	}

	target := net.JoinHostPort(c.serverAddr, fmt.Sprintf("%d", c.serverPort))
	dialer := &net.Dialer{Timeout: 8 * time.Second}
	conn, err := tls.DialWithDialer(dialer, "tcp", target, &tls.Config{
		RootCAs:    pool,
		ServerName: c.serverAddr,
		MinVersion: tls.VersionTLS13,
	})
	if err != nil {
		return fmt.Errorf("falló la conexión TLS 1.3 hacia el nodo Relay: %w", err)
	}

	_ = conn.SetDeadline(time.Now().Add(8 * time.Second))
	if err := writeRelayFrame(conn, nil, relayFrame{
		typ:     frameAuthReq,
		payload: mustJSON(relayAuthReq{Token: token, Ports: c.ports}),
	}); err != nil {
		_ = conn.Close()
		return fmt.Errorf("error enviando autenticación al relay: %w", err)
	}
	respFrame, err := readRelayFrame(conn)
	if err != nil || respFrame.typ != frameAuthResp {
		_ = conn.Close()
		return errors.New("respuesta de autenticación inválida del nodo relay")
	}
	var authResp relayAuthResp
	if err := json.Unmarshal(respFrame.payload, &authResp); err != nil || !authResp.OK {
		_ = conn.Close()
		msg := authResp.Error
		if msg == "" {
			msg = "autenticación rechazada por el nodo relay"
		}
		return errors.New(msg)
	}
	_ = conn.SetDeadline(time.Time{})

	tlsVer := conn.ConnectionState().Version
	c.mu.Lock()
	c.conn = conn
	c.running = true
	c.tlsVersion = tlsVer
	c.stopCh = make(chan struct{})
	c.doneCh = make(chan struct{})
	stopCh := c.stopCh
	doneCh := c.doneCh
	c.mu.Unlock()

	c.logf(token, "CraftDeck Relay nativo TLS 1.3 conectado (%d canales)", len(c.ports))
	go c.runLoop(conn, token, stopCh, doneCh, onExit)
	return nil
}

func (c *NativeRelayClient) runLoop(conn net.Conn, token string, stopCh, doneCh chan struct{}, onExit func(error)) {
	var (
		writeMu   sync.Mutex
		streamsMu sync.Mutex
		streams   = make(map[uint32]net.Conn)
		udpMu     sync.Mutex
		udpMap    = make(map[string]*localUDPEntry)
		loopErr   error
	)

	defer func() {
		streamsMu.Lock()
		for id, sc := range streams {
			_ = sc.Close()
			delete(streams, id)
		}
		streamsMu.Unlock()

		udpMu.Lock()
		for k, entry := range udpMap {
			_ = entry.conn.Close()
			delete(udpMap, k)
		}
		udpMu.Unlock()

		_ = conn.Close()
		c.mu.Lock()
		c.running = false
		c.conn = nil
		c.mu.Unlock()
		close(doneCh)
		if onExit != nil {
			select {
			case <-stopCh:
			default:
				onExit(loopErr)
			}
		}
	}()

	// Keepalive + idle UDP cleanup goroutine
	go func() {
		t := time.NewTicker(15 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-stopCh:
				return
			case <-doneCh:
				return
			case <-t.C:
				_ = writeRelayFrame(conn, &writeMu, relayFrame{typ: framePing})
				now := time.Now()
				udpMu.Lock()
				for k, entry := range udpMap {
					if now.Sub(entry.lastUsed) > udpSessionIdleTTL {
						_ = entry.conn.Close()
						delete(udpMap, k)
					}
				}
				udpMu.Unlock()
			}
		}
	}()

	for {
		f, err := readRelayFrame(conn)
		if err != nil {
			loopErr = err
			return
		}
		switch f.typ {
		case framePong:
			// healthy
		case frameTCPOpen:
			lp := c.localPortFor(int(f.port))
			lc, derr := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", lp), 4*time.Second)
			if derr != nil {
				_ = writeRelayFrame(conn, &writeMu, relayFrame{typ: frameTCPClose, streamID: f.streamID, port: f.port})
				continue
			}
			streamsMu.Lock()
			streams[f.streamID] = lc
			streamsMu.Unlock()
			go func(id uint32, port uint16, localConn net.Conn) {
				defer func() {
					streamsMu.Lock()
					delete(streams, id)
					streamsMu.Unlock()
					_ = localConn.Close()
					_ = writeRelayFrame(conn, &writeMu, relayFrame{typ: frameTCPClose, streamID: id, port: port})
				}()
				buf := make([]byte, 16*1024)
				for {
					n, rerr := localConn.Read(buf)
					if n > 0 {
						if werr := writeRelayFrame(conn, &writeMu, relayFrame{typ: frameTCPData, streamID: id, port: port, payload: buf[:n]}); werr != nil {
							return
						}
					}
					if rerr != nil {
						return
					}
				}
			}(f.streamID, f.port, lc)
		case frameTCPData:
			streamsMu.Lock()
			lc := streams[f.streamID]
			streamsMu.Unlock()
			if lc != nil && len(f.payload) > 0 {
				if _, werr := lc.Write(f.payload); werr != nil {
					_ = lc.Close()
				}
			}
		case frameTCPClose:
			streamsMu.Lock()
			lc := streams[f.streamID]
			delete(streams, f.streamID)
			streamsMu.Unlock()
			if lc != nil {
				_ = lc.Close()
			}
		case frameUDPDatagram:
			addrStr, data, derr := decodeUDPDatagram(f.payload)
			if derr != nil {
				continue
			}
			key := fmt.Sprintf("%d|%s", f.port, addrStr)
			udpMu.Lock()
			entry, ok := udpMap[key]
			if !ok {
				lp := c.localPortFor(int(f.port))
				ua, uerr := net.ResolveUDPAddr("udp", fmt.Sprintf("127.0.0.1:%d", lp))
				if uerr != nil {
					udpMu.Unlock()
					continue
				}
				uc, uerr := net.DialUDP("udp", nil, ua)
				if uerr != nil {
					udpMu.Unlock()
					continue
				}
				entry = &localUDPEntry{conn: uc, lastUsed: time.Now()}
				udpMap[key] = entry
				go func(k, clientAddr string, port uint16, localUDP *net.UDPConn) {
					buf := make([]byte, 2048)
					for {
						n, rerr := localUDP.Read(buf)
						if rerr != nil {
							return
						}
						udpMu.Lock()
						if e, exists := udpMap[k]; exists {
							e.lastUsed = time.Now()
						}
						udpMu.Unlock()
						payload, eerr := encodeUDPDatagram(clientAddr, buf[:n])
						if eerr != nil {
							continue
						}
						if werr := writeRelayFrame(conn, &writeMu, relayFrame{typ: frameUDPDatagram, port: port, payload: payload}); werr != nil {
							return
						}
					}
				}(key, addrStr, f.port, uc)
			} else {
				entry.lastUsed = time.Now()
			}
			uc := entry.conn
			udpMu.Unlock()
			_, _ = uc.Write(data)
		}
	}
}

type localUDPEntry struct {
	conn     *net.UDPConn
	lastUsed time.Time
}

// Stop disconnects the native relay client and waits for all forwarding goroutines to exit.
func (c *NativeRelayClient) Stop() {
	c.mu.Lock()
	if !c.running {
		c.mu.Unlock()
		return
	}
	stopCh := c.stopCh
	doneCh := c.doneCh
	conn := c.conn
	c.mu.Unlock()

	select {
	case <-stopCh:
	default:
		close(stopCh)
	}
	if conn != nil {
		_ = conn.Close()
	}
	select {
	case <-doneCh:
	case <-time.After(5 * time.Second):
	}
}

func (c *NativeRelayClient) IsRunning() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.running
}

// NegotiatedTLSVersion returns the TLS protocol version negotiated with the relay server (e.g. tls.VersionTLS13).
func (c *NativeRelayClient) NegotiatedTLSVersion() uint16 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.tlsVersion
}

func (c *NativeRelayClient) RecentLogs() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]string(nil), c.logs...)
}

func mustJSON(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}
