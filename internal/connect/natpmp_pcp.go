// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Manuel Guia (Th3Monarch) <craftdeckv4@gmail.com>

package connect

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"strings"
	"time"
)

const pcpNATPMPPort = 5351

// NATPMPClient implements RFC 6886 NAT-PMP over UDP port 5351.
type NATPMPClient struct {
	addr string
}

// NewNATPMPClient targets gateway:5351.
func NewNATPMPClient(gateway string) *NATPMPClient {
	return &NATPMPClient{addr: net.JoinHostPort(gateway, fmt.Sprintf("%d", pcpNATPMPPort))}
}

// NewNATPMPClientWithAddr allows loopback UDP tests against an ephemeral mock server.
func NewNATPMPClientWithAddr(hostPort string) *NATPMPClient {
	return &NATPMPClient{addr: hostPort}
}

func (c *NATPMPClient) exchange(ctx context.Context, req []byte, minRespLen int) ([]byte, error) {
	d := net.Dialer{Timeout: 1200 * time.Millisecond}
	conn, err := d.DialContext(ctx, "udp4", c.addr)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	dl := time.Now().Add(1200 * time.Millisecond)
	if cdl, ok := ctx.Deadline(); ok && cdl.Before(dl) {
		dl = cdl
	}
	_ = conn.SetDeadline(dl)
	if _, err := conn.Write(req); err != nil {
		return nil, err
	}
	buf := make([]byte, 128)
	n, err := conn.Read(buf)
	if err != nil {
		return nil, err
	}
	if n < minRespLen {
		return nil, fmt.Errorf("respuesta NAT-PMP demasiado corta (%d bytes)", n)
	}
	return buf[:n], nil
}

// ExternalAddress queries RFC 6886 opcode 0 for the router's external IPv4 address.
func (c *NATPMPClient) ExternalAddress(ctx context.Context) (string, error) {
	resp, err := c.exchange(ctx, []byte{0, 0}, 12)
	if err != nil {
		return "", err
	}
	if resp[0] != 0 || resp[1] != 128 {
		return "", errors.New("respuesta NAT-PMP inválida")
	}
	resultCode := binary.BigEndian.Uint16(resp[2:4])
	if resultCode != 0 {
		return "", fmt.Errorf("NAT-PMP rechazó consulta WAN (código %d)", resultCode)
	}
	return net.IPv4(resp[8], resp[9], resp[10], resp[11]).String(), nil
}

// Map requests a temporary NAT-PMP mapping and returns (assignedExternalPort, lifetimeSec, err).
func (c *NATPMPClient) Map(ctx context.Context, port int, proto string, lifetimeSec uint32) (int, uint32, error) {
	if port <= 0 || port > 65535 {
		return 0, 0, errors.New("puerto NAT-PMP inválido")
	}
	var op byte = 2 // TCP
	if strings.EqualFold(proto, "UDP") {
		op = 1 // UDP
	}
	pkt := make([]byte, 12)
	pkt[0] = 0
	pkt[1] = op
	binary.BigEndian.PutUint16(pkt[4:6], uint16(port))
	binary.BigEndian.PutUint16(pkt[6:8], uint16(port))
	binary.BigEndian.PutUint32(pkt[8:12], lifetimeSec)

	resp, err := c.exchange(ctx, pkt, 16)
	if err != nil {
		return 0, 0, err
	}
	if resp[0] != 0 || resp[1] != op+128 {
		return 0, 0, errors.New("respuesta NAT-PMP de mapeo inválida")
	}
	resultCode := binary.BigEndian.Uint16(resp[2:4])
	if resultCode != 0 {
		return 0, 0, fmt.Errorf("NAT-PMP rechazó mapeo (código %d)", resultCode)
	}
	extPort := int(binary.BigEndian.Uint16(resp[10:12]))
	life := binary.BigEndian.Uint32(resp[12:16])
	if lifetimeSec > 0 && extPort != port {
		return extPort, life, fmt.Errorf("NAT-PMP asignó un puerto externo distinto (%d != %d); se requeriría indicar puerto manual", extPort, port)
	}
	return extPort, life, nil
}

// PCPClient implements RFC 6887 PCP MAP requests over UDP port 5351.
type PCPClient struct {
	addr    string
	localIP string
}

// NewPCPClient targets gateway:5351 using localIP as the client IPv4 address.
func NewPCPClient(gateway, localIP string) *PCPClient {
	return &PCPClient{addr: net.JoinHostPort(gateway, fmt.Sprintf("%d", pcpNATPMPPort)), localIP: localIP}
}

// NewPCPClientWithAddr allows loopback UDP tests against an ephemeral mock server.
func NewPCPClientWithAddr(hostPort, localIP string) *PCPClient {
	return &PCPClient{addr: hostPort, localIP: localIP}
}

func (c *PCPClient) buildMapPacket(port int, proto string, lifetimeSec uint32, nonce [12]byte) ([]byte, error) {
	ip := net.ParseIP(c.localIP).To4()
	if ip == nil {
		return nil, errors.New("IPv4 local inválida para PCP")
	}
	var protoNum byte = 6 // TCP
	if strings.EqualFold(proto, "UDP") {
		protoNum = 17
	}
	pkt := make([]byte, 60)
	pkt[0] = 2 // PCP version 2
	pkt[1] = 1 // MAP opcode
	binary.BigEndian.PutUint32(pkt[4:8], lifetimeSec)
	// IPv4-mapped IPv6 client address at bytes 8..23
	pkt[18] = 0xff
	pkt[19] = 0xff
	copy(pkt[20:24], ip)
	// MAP payload (36 bytes at offset 24..59)
	copy(pkt[24:36], nonce[:])
	pkt[36] = protoNum
	binary.BigEndian.PutUint16(pkt[40:42], uint16(port))
	binary.BigEndian.PutUint16(pkt[42:44], uint16(port))
	// Suggested external IP (unspecified IPv4-mapped IPv6 ::ffff:0.0.0.0)
	pkt[54] = 0xff
	pkt[55] = 0xff
	return pkt, nil
}

// Probe checks whether the router responds to PCP v2 MAP (with zero lifetime probe).
func (c *PCPClient) Probe(ctx context.Context) (bool, string) {
	var nonce [12]byte
	_, _ = rand.Read(nonce[:])
	extIP, _, _, err := c.Map(ctx, 25565, "TCP", 0, nonce)
	if err != nil {
		return false, ""
	}
	return true, extIP
}

// Map sends an RFC 6887 PCP v2 MAP request and returns (externalIP, assignedPort, lifetimeSec, err).
func (c *PCPClient) Map(ctx context.Context, port int, proto string, lifetimeSec uint32, nonce [12]byte) (string, int, uint32, error) {
	if port <= 0 || port > 65535 {
		return "", 0, 0, errors.New("puerto PCP inválido")
	}
	pkt, err := c.buildMapPacket(port, proto, lifetimeSec, nonce)
	if err != nil {
		return "", 0, 0, err
	}
	d := net.Dialer{Timeout: 1200 * time.Millisecond}
	conn, err := d.DialContext(ctx, "udp4", c.addr)
	if err != nil {
		return "", 0, 0, err
	}
	defer conn.Close()
	dl := time.Now().Add(1200 * time.Millisecond)
	if cdl, ok := ctx.Deadline(); ok && cdl.Before(dl) {
		dl = cdl
	}
	_ = conn.SetDeadline(dl)
	if _, err := conn.Write(pkt); err != nil {
		return "", 0, 0, err
	}
	resp := make([]byte, 128)
	n, err := conn.Read(resp)
	if err != nil {
		return "", 0, 0, err
	}
	if n < 60 {
		return "", 0, 0, fmt.Errorf("respuesta PCP demasiado corta (%d bytes)", n)
	}
	if resp[0] != 2 || resp[1] != 129 {
		return "", 0, 0, errors.New("respuesta PCP inválida")
	}
	resultCode := resp[3]
	if resultCode != 0 {
		return "", 0, 0, fmt.Errorf("PCP rechazó solicitud (código %d)", resultCode)
	}
	life := binary.BigEndian.Uint32(resp[4:8])
	extPort := int(binary.BigEndian.Uint16(resp[42:44]))
	extIP := net.IP(resp[44:60])
	extStr := ""
	if ip4 := extIP.To4(); ip4 != nil && !ip4.IsUnspecified() {
		extStr = ip4.String()
	} else if !extIP.IsUnspecified() {
		extStr = extIP.String()
	}
	if lifetimeSec > 0 && extPort != port {
		return extStr, extPort, life, fmt.Errorf("PCP asignó un puerto externo distinto (%d != %d); se requeriría puerto manual", extPort, port)
	}
	return extStr, extPort, life, nil
}

// PCPPortMapper adapts PCPClient to the ownership-checked PortMapper interface.
type PCPPortMapper struct {
	client *PCPClient
	nonces map[string][12]byte
	active map[string]string
	label  string
}

// NewPCPPortMapper constructs a PortMapper backed by RFC 6887 PCP.
func NewPCPPortMapper(gateway, localIP string) *PCPPortMapper {
	return &PCPPortMapper{
		client: NewPCPClient(gateway, localIP),
		nonces: make(map[string][12]byte),
		active: make(map[string]string),
	}
}

func (m *PCPPortMapper) LocalIP() string   { return m.client.localIP }
func (m *PCPPortMapper) ProtoName() string { return "pcp" }
func (m *PCPPortMapper) GetExternalIP(ctx context.Context) (string, error) {
	ok, ext := m.client.Probe(ctx)
	if !ok || ext == "" {
		return "", errors.New("PCP no reportó IP externa")
	}
	return ext, nil
}
func (m *PCPPortMapper) GetMapping(_ context.Context, port int, proto string) (*MappingRecord, error) {
	key := fmt.Sprintf("%d/%s", port, strings.ToUpper(proto))
	if lbl, ok := m.active[key]; ok {
		return &MappingRecord{InternalClient: m.client.localIP, InternalPort: port, Description: lbl, LeaseDuration: DefaultLeaseSeconds, Enabled: true}, nil
	}
	return nil, nil
}
func (m *PCPPortMapper) AddMapping(ctx context.Context, port int, proto, label string, leaseSec int) error {
	key := fmt.Sprintf("%d/%s", port, strings.ToUpper(proto))
	nonce, ok := m.nonces[key]
	if !ok {
		_, _ = rand.Read(nonce[:])
		m.nonces[key] = nonce
	}
	_, _, life, err := m.client.Map(ctx, port, proto, uint32(leaseSec), nonce)
	if err != nil {
		return err
	}
	if life < uint32(MinLeaseSeconds) {
		return fmt.Errorf("PCP devolvió un plazo menor al mínimo (%ds)", life)
	}
	m.active[key] = label
	m.label = label
	return nil
}
func (m *PCPPortMapper) DeleteMapping(ctx context.Context, port int, proto string) error {
	key := fmt.Sprintf("%d/%s", port, strings.ToUpper(proto))
	nonce := m.nonces[key]
	_, _, _, err := m.client.Map(ctx, port, proto, 0, nonce)
	delete(m.active, key)
	delete(m.nonces, key)
	return err
}

// NATPMPPortMapper adapts NATPMPClient to the ownership-checked PortMapper interface.
type NATPMPPortMapper struct {
	client  *NATPMPClient
	localIP string
	active  map[string]string
}

// NewNATPMPPortMapper constructs a PortMapper backed by RFC 6886 NAT-PMP.
func NewNATPMPPortMapper(gateway, localIP string) *NATPMPPortMapper {
	return &NATPMPPortMapper{
		client:  NewNATPMPClient(gateway),
		localIP: localIP,
		active:  make(map[string]string),
	}
}

func (m *NATPMPPortMapper) LocalIP() string   { return m.localIP }
func (m *NATPMPPortMapper) ProtoName() string { return "natpmp" }
func (m *NATPMPPortMapper) GetExternalIP(ctx context.Context) (string, error) {
	return m.client.ExternalAddress(ctx)
}
func (m *NATPMPPortMapper) GetMapping(_ context.Context, port int, proto string) (*MappingRecord, error) {
	key := fmt.Sprintf("%d/%s", port, strings.ToUpper(proto))
	if lbl, ok := m.active[key]; ok {
		return &MappingRecord{InternalClient: m.localIP, InternalPort: port, Description: lbl, LeaseDuration: DefaultLeaseSeconds, Enabled: true}, nil
	}
	return nil, nil
}
func (m *NATPMPPortMapper) AddMapping(ctx context.Context, port int, proto, label string, leaseSec int) error {
	key := fmt.Sprintf("%d/%s", port, strings.ToUpper(proto))
	_, life, err := m.client.Map(ctx, port, proto, uint32(leaseSec))
	if err != nil {
		return err
	}
	if life < uint32(MinLeaseSeconds) {
		return fmt.Errorf("NAT-PMP devolvió un plazo menor al mínimo (%ds)", life)
	}
	m.active[key] = label
	return nil
}
func (m *NATPMPPortMapper) DeleteMapping(ctx context.Context, port int, proto string) error {
	key := fmt.Sprintf("%d/%s", port, strings.ToUpper(proto))
	_, _, err := m.client.Map(ctx, port, proto, 0)
	delete(m.active, key)
	return err
}
