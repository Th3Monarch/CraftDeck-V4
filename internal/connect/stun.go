// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Manuel Guia (Th3Monarch) <craftdeckv4@gmail.com>

package connect

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"net"
	"time"
)

const (
	stunMagicCookie uint32 = 0x2112A442
	stunBindingReq  uint16 = 0x0001
	stunBindingResp uint16 = 0x0101
	attrMappedAddr  uint16 = 0x0001
	attrXorMapped   uint16 = 0x0020
)

var defaultSTUNServers = []string{
	"stun.cloudflare.com:3478",
	"stun.l.google.com:19302",
}

// STUNResult summarizes RFC 8489 STUN external address & NAT port-remapping observations.
// Note: ProbeSTUN uses a separate ephemeral UDP socket (NOT the Minecraft game socket) and
// observes outbound UDP mapping only; it does NOT open or verify inbound ports on the router.
type STUNResult struct {
	Reachable    bool
	PublicIPv4   string
	LocalUDPPort int
	MappedPort1  int
	MappedPort2  int
	UDPRemapped  bool
	SymmetricNAT bool
	SocketScope  string
}

// ProbeSTUN sends RFC 8489 Binding Requests from a single UDP4 socket to up to two STUN servers
// to observe public IPv4 and detect UDP port remapping / symmetric NAT behavior.
func ProbeSTUN(ctx context.Context, servers []string) STUNResult {
	if len(servers) == 0 {
		servers = defaultSTUNServers
	}
	res := STUNResult{SocketScope: "ephemeral_outbound_only"}
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4zero, Port: 0})
	if err != nil {
		return res
	}
	defer conn.Close()
	if ua, ok := conn.LocalAddr().(*net.UDPAddr); ok {
		res.LocalUDPPort = ua.Port
	}

	for idx, srv := range servers {
		if idx >= 2 || ctx.Err() != nil {
			break
		}
		ip, port, err := sendSTUNBinding(ctx, conn, srv)
		if err != nil {
			continue
		}
		res.Reachable = true
		if res.PublicIPv4 == "" {
			res.PublicIPv4 = ip
		}
		if res.MappedPort1 == 0 {
			res.MappedPort1 = port
		} else if res.MappedPort2 == 0 {
			res.MappedPort2 = port
		}
	}

	if res.MappedPort1 > 0 && res.LocalUDPPort > 0 && res.MappedPort1 != res.LocalUDPPort {
		res.UDPRemapped = true
	}
	if res.MappedPort1 > 0 && res.MappedPort2 > 0 && res.MappedPort1 != res.MappedPort2 {
		res.SymmetricNAT = true
		res.UDPRemapped = true
	}
	return res
}

func sendSTUNBinding(ctx context.Context, conn *net.UDPConn, serverAddr string) (string, int, error) {
	raddr, err := net.ResolveUDPAddr("udp4", serverAddr)
	if err != nil {
		return "", 0, err
	}
	var req [20]byte
	binary.BigEndian.PutUint16(req[0:2], stunBindingReq)
	binary.BigEndian.PutUint16(req[2:4], 0)
	binary.BigEndian.PutUint32(req[4:8], stunMagicCookie)
	if _, err := rand.Read(req[8:20]); err != nil {
		return "", 0, err
	}
	txID := req[8:20]

	dl := time.Now().Add(1500 * time.Millisecond)
	if cdl, ok := ctx.Deadline(); ok && cdl.Before(dl) {
		dl = cdl
	}
	_ = conn.SetDeadline(dl)
	if _, err := conn.WriteToUDP(req[:], raddr); err != nil {
		return "", 0, err
	}
	buf := make([]byte, 512)
	n, _, err := conn.ReadFromUDP(buf)
	if err != nil {
		return "", 0, err
	}
	return parseSTUNResponse(buf[:n], txID)
}

func parseSTUNResponse(pkt, expectedTxID []byte) (string, int, error) {
	if len(pkt) < 20 {
		return "", 0, errors.New("respuesta STUN demasiado corta")
	}
	msgType := binary.BigEndian.Uint16(pkt[0:2])
	msgLen := int(binary.BigEndian.Uint16(pkt[2:4]))
	cookie := binary.BigEndian.Uint32(pkt[4:8])
	if msgType != stunBindingResp || cookie != stunMagicCookie || !bytes.Equal(pkt[8:20], expectedTxID) {
		return "", 0, errors.New("cabecera STUN inválida")
	}
	end := 20 + msgLen
	if end > len(pkt) {
		end = len(pkt)
	}
	var fallbackIP string
	var fallbackPort int

	for off := 20; off+4 <= end; {
		attrType := binary.BigEndian.Uint16(pkt[off : off+2])
		attrLen := int(binary.BigEndian.Uint16(pkt[off+2 : off+4]))
		off += 4
		if off+attrLen > end {
			break
		}
		val := pkt[off : off+attrLen]
		if attrType == attrXorMapped && attrLen >= 8 && val[1] == 0x01 {
			xPort := binary.BigEndian.Uint16(val[2:4]) ^ uint16(stunMagicCookie>>16)
			var ipBytes [4]byte
			var cookieBytes [4]byte
			binary.BigEndian.PutUint32(cookieBytes[:], stunMagicCookie)
			for i := 0; i < 4; i++ {
				ipBytes[i] = val[4+i] ^ cookieBytes[i]
			}
			return net.IPv4(ipBytes[0], ipBytes[1], ipBytes[2], ipBytes[3]).String(), int(xPort), nil
		}
		if attrType == attrMappedAddr && attrLen >= 8 && val[1] == 0x01 {
			fallbackPort = int(binary.BigEndian.Uint16(val[2:4]))
			fallbackIP = net.IPv4(val[4], val[5], val[6], val[7]).String()
		}
		// Pad to 4-byte boundary
		padded := (attrLen + 3) &^ 3
		off += padded
	}
	if fallbackIP != "" {
		return fallbackIP, fallbackPort, nil
	}
	return "", 0, errors.New("sin dirección mapeada en respuesta STUN")
}
