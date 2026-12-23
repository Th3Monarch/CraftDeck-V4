// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Manuel Guia (Th3Monarch) <craftdeckv4@gmail.com>

package connect

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"time"
)

func writeVarInt(buf *bytes.Buffer, val int) {
	u := uint32(val)
	for {
		b := byte(u & 0x7f)
		u >>= 7
		if u != 0 {
			b |= 0x80
		}
		buf.WriteByte(b)
		if u == 0 {
			return
		}
	}
}

func readVarInt(r io.ByteReader) (int, error) {
	var numRead uint
	var result int
	for {
		b, err := r.ReadByte()
		if err != nil {
			return 0, err
		}
		val := int(b & 0x7f)
		result |= val << (7 * numRead)
		numRead++
		if numRead > 5 {
			return 0, errors.New("VarInt demasiado grande")
		}
		if (b & 0x80) == 0 {
			return result, nil
		}
	}
}

type slpResponse struct {
	Version struct {
		Name     string `json:"name"`
		Protocol int    `json:"protocol"`
	} `json:"version"`
	Players struct {
		Max    int `json:"max"`
		Online int `json:"online"`
	} `json:"players"`
}

// PingMinecraftJavaLocal performs a real Minecraft Java Server List Ping (SLP) on 127.0.0.1:<port>.
// This verifies the local Java server protocol ONLY — it never certifies external Internet reachability.
func PingMinecraftJavaLocal(ctx context.Context, port int) (latencyMs int, versionName string, online int, err error) {
	if port <= 0 || port > 65535 {
		return 0, "", 0, errors.New("puerto Java inválido")
	}
	target := net.JoinHostPort("127.0.0.1", fmt.Sprintf("%d", port))
	d := net.Dialer{Timeout: 2 * time.Second}
	start := time.Now()
	conn, err := d.DialContext(ctx, "tcp", target)
	if err != nil {
		return 0, "", 0, err
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(3 * time.Second))

	// Handshake packet (packet ID 0x00, protocol 767, host, port, next state 1 = status)
	var hs bytes.Buffer
	writeVarInt(&hs, 0x00)
	writeVarInt(&hs, 767)
	writeVarInt(&hs, len("127.0.0.1"))
	hs.WriteString("127.0.0.1")
	_ = binary.Write(&hs, binary.BigEndian, uint16(port))
	writeVarInt(&hs, 1)

	var frame bytes.Buffer
	writeVarInt(&frame, hs.Len())
	frame.Write(hs.Bytes())
	// Status Request packet (length 1, ID 0x00)
	frame.Write([]byte{0x01, 0x00})

	if _, err := conn.Write(frame.Bytes()); err != nil {
		return 0, "", 0, err
	}

	br := newBufferedByteReader(conn)
	if _, err := readVarInt(br); err != nil { // packet length
		return 0, "", 0, err
	}
	pktID, err := readVarInt(br)
	if err != nil || pktID != 0x00 {
		return 0, "", 0, errors.New("respuesta SLP inválida")
	}
	strLen, err := readVarInt(br)
	if err != nil || strLen <= 0 || strLen > 256*1024 {
		return 0, "", 0, errors.New("tamaño de respuesta SLP fuera de rango")
	}
	jsonBuf := make([]byte, strLen)
	if _, err := io.ReadFull(br, jsonBuf); err != nil {
		return 0, "", 0, err
	}
	latencyMs = int(time.Since(start).Milliseconds())
	var parsed slpResponse
	if err := json.Unmarshal(jsonBuf, &parsed); err != nil {
		return latencyMs, "", 0, fmt.Errorf("JSON SLP inválido: %w", err)
	}
	return latencyMs, parsed.Version.Name, parsed.Players.Online, nil
}

type byteReaderWrapper struct {
	r   io.Reader
	buf [1]byte
}

func newBufferedByteReader(r io.Reader) *byteReaderWrapper {
	return &byteReaderWrapper{r: r}
}

func (b *byteReaderWrapper) Read(p []byte) (int, error) {
	return b.r.Read(p)
}

func (b *byteReaderWrapper) ReadByte() (byte, error) {
	_, err := io.ReadFull(b.r, b.buf[:])
	return b.buf[0], err
}
