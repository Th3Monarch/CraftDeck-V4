// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Manuel Guia (Th3Monarch) <craftdeckv4@gmail.com>

package connect

import (
	"errors"
	"fmt"
	"net"
	"strings"
	"syscall"

	psnet "github.com/shirou/gopsutil/v4/net"
	"github.com/shirou/gopsutil/v4/process"

	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/model"
)

// SocketRecord represents a normalized OS socket entry for unit testing and PID ownership verification.
type SocketRecord struct {
	Type       uint32 // syscall.SOCK_STREAM or syscall.SOCK_DGRAM
	LocalIP    string
	LocalPort  int
	RemoteIP   string
	RemotePort int
	Status     string
}

// MissingProcessSockets checks whether every required port/protocol is bound by the target process on wildcard or localIP.
func MissingProcessSockets(records []SocketRecord, localIP string, required []model.ConnectPortSpec) []string {
	ready := make(map[string]bool, len(records))
	for _, rec := range records {
		ip := strings.TrimSpace(rec.LocalIP)
		// Normalize IPv4-mapped IPv6 wildcard addresses (::ffff:0.0.0.0) and dual-stack "::"
		ip = strings.TrimPrefix(ip, "::ffff:")
		if ip != "0.0.0.0" && ip != "::" && ip != "*" && ip != localIP {
			continue
		}
		if rec.Type == syscall.SOCK_STREAM && strings.EqualFold(rec.Status, "LISTEN") {
			ready[fmt.Sprintf("%d/TCP", rec.LocalPort)] = true
		}
		if rec.Type == syscall.SOCK_DGRAM && (rec.RemotePort == 0 || rec.RemoteIP == "" || rec.RemoteIP == "0.0.0.0" || rec.RemoteIP == "::") {
			ready[fmt.Sprintf("%d/UDP", rec.LocalPort)] = true
		}
	}
	var missing []string
	for _, spec := range required {
		key := portSpecKey(spec)
		if !ready[key] {
			missing = append(missing, key)
		}
	}
	return missing
}

// ProcessGuard binds port mapping validity to one specific Java server process instance (with PID-reuse protection).
type ProcessGuard struct {
	pid        int32
	createTime int64
	proc       *process.Process
	localIP    string
	required   []model.ConnectPortSpec
}

// NewProcessGuard verifies pid is a running Java process owning all required game sockets.
func NewProcessGuard(pid int32, localIP string, required []model.ConnectPortSpec) (*ProcessGuard, error) {
	if pid <= 0 {
		return nil, errors.New("se requiere el PID del servidor Java administrado")
	}
	p, err := process.NewProcess(pid)
	if err != nil {
		return nil, fmt.Errorf("el proceso Java (PID %d) no está disponible: %w", pid, err)
	}
	ct, err := p.CreateTime()
	if err != nil {
		return nil, fmt.Errorf("no se pudo leer el tiempo de inicio del proceso: %w", err)
	}
	g := &ProcessGuard{
		pid:        pid,
		createTime: ct,
		proc:       p,
		localIP:    localIP,
		required:   append([]model.ConnectPortSpec(nil), required...),
	}
	if err := g.Check(); err != nil {
		return nil, err
	}
	return g, nil
}

// Check verifies process identity, Java executable name, and socket ownership.
func (g *ProcessGuard) Check() error {
	running, err := g.proc.IsRunning()
	if err != nil || !running {
		return errors.New("el servidor Java ya no está en ejecución")
	}
	ct, err := g.proc.CreateTime()
	if err != nil || ct != g.createTime {
		return errors.New("el identificador del proceso cambió")
	}
	name, err := g.proc.Name()
	if err != nil {
		return errors.New("no se pudo verificar el nombre del proceso Java")
	}
	low := strings.ToLower(strings.TrimSpace(name))
	if low != "java" && low != "javaw" && low != "java.exe" && low != "javaw.exe" {
		return fmt.Errorf("se exige un proceso Java reconocido (detectado: %s)", name)
	}
	conns, err := psnet.ConnectionsPid("inet", g.pid)
	if err != nil {
		return fmt.Errorf("no se pudieron inspeccionar los sockets del servidor: %w", err)
	}
	recs := make([]SocketRecord, 0, len(conns))
	for _, c := range conns {
		recs = append(recs, SocketRecord{
			Type:       c.Type,
			LocalIP:    c.Laddr.IP,
			LocalPort:  int(c.Laddr.Port),
			RemoteIP:   c.Raddr.IP,
			RemotePort: int(c.Raddr.Port),
			Status:     c.Status,
		})
	}
	if missing := MissingProcessSockets(recs, g.localIP, g.required); len(missing) > 0 {
		return fmt.Errorf("no se confirman estos sockets en el proceso Java (PID %d): %s", g.pid, strings.Join(missing, ", "))
	}
	return nil
}

// CheckPortConflicts reports any required ports currently bound by another process (when expectedPID == 0 checks bindability).
func CheckPortConflicts(ports []model.ConnectPortSpec, expectedPID int32) []string {
	var busy []string
	if expectedPID > 0 {
		conns, err := psnet.Connections("inet")
		if err == nil {
			for _, spec := range ports {
				isUDP := strings.EqualFold(spec.Protocol, "UDP")
				for _, c := range conns {
					if int(c.Laddr.Port) != spec.Port {
						continue
					}
					if isUDP && c.Type != syscall.SOCK_DGRAM {
						continue
					}
					if !isUDP && (c.Type != syscall.SOCK_STREAM || !strings.EqualFold(c.Status, "LISTEN")) {
						continue
					}
					if c.Pid != 0 && c.Pid != expectedPID {
						busy = append(busy, fmt.Sprintf("%s (PID %d)", portSpecKey(spec), c.Pid))
						break
					}
				}
			}
			return busy
		}
	}
	for _, spec := range ports {
		if strings.EqualFold(spec.Protocol, "UDP") {
			addr, err := net.ResolveUDPAddr("udp", fmt.Sprintf(":%d", spec.Port))
			if err != nil {
				continue
			}
			conn, err := net.ListenUDP("udp", addr)
			if err != nil {
				busy = append(busy, portSpecKey(spec))
				continue
			}
			_ = conn.Close()
		} else {
			ln, err := net.Listen("tcp", fmt.Sprintf(":%d", spec.Port))
			if err != nil {
				busy = append(busy, portSpecKey(spec))
				continue
			}
			_ = ln.Close()
		}
	}
	return busy
}
