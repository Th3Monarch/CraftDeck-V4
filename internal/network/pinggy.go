package network

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"regexp"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/model"
)

// Matches tcp://xxx.run.pinggy-free.link:45385, xxx.a.pinggy.link:12345, xxx.pinggy.io:12345
var pinggyAddrRe = regexp.MustCompile(`(?:tcp://)?([a-zA-Z0-9-]+(?:\.[a-zA-Z0-9-]+)*\.pinggy(?:-[a-zA-Z0-9]+)*\.(?:link|io):\d+)`)

const (
	maxPinggyConns  = 64
	pinggyIdleLimit = 10 * time.Minute
)

// Official Pinggy SSH host key SHA-256 fingerprints across free.pinggy.io and a.pinggy.io.
var pinggyPinnedHostKeyFingerprints = map[string]bool{
	"SHA256:nFd5rfJMGuZXvfeRzJ/BtT3TfksAxTWMajcrHRcI7AM": true,
}

func verifyPinggyHostKey(hostname string, _ net.Addr, key ssh.PublicKey) error {
	if key == nil {
		return errors.New("el servidor SSH de Pinggy no presentó clave de host")
	}
	fp := ssh.FingerprintSHA256(key)
	if !pinggyPinnedHostKeyFingerprints[fp] {
		return fmt.Errorf("clave SSH del servidor Pinggy (%s) no coincide con la firma oficial (%s)", hostname, fp)
	}
	return nil
}

type idleDeadlineConn struct {
	net.Conn
	timeout time.Duration
}

func (c *idleDeadlineConn) Read(b []byte) (int, error) {
	if c.timeout > 0 {
		_ = c.Conn.SetDeadline(time.Now().Add(c.timeout))
	}
	return c.Conn.Read(b)
}

func (c *idleDeadlineConn) Write(b []byte) (int, error) {
	if c.timeout > 0 {
		_ = c.Conn.SetDeadline(time.Now().Add(c.timeout))
	}
	return c.Conn.Write(b)
}

// PinggyAgent manages a 100% pure-Go reverse TCP tunnel to Pinggy.io over SSH port 443.
// Requires zero external binaries, zero downloads, and never triggers Windows Defender false positives.
type PinggyAgent struct {
	mu       sync.RWMutex
	cancel   context.CancelFunc
	client   *ssh.Client
	listener net.Listener
	session  *ssh.Session
	status   model.TunnelStatus
	onChange func(model.TunnelStatus)
}

// NewPinggyAgent creates a pure-Go Pinggy SSH tunnel supervisor.
func NewPinggyAgent(onChange func(model.TunnelStatus)) *PinggyAgent {
	return &PinggyAgent{
		onChange: onChange,
		status: model.TunnelStatus{
			Provider:        "pinggy",
			Installed:       true,
			SupportsBedrock: false,
			StatusMessage:   "Pinggy.io integrado en CraftDeck (0 descargas · sin cuenta · solo Java TCP)",
		},
	}
}

// Status returns the current Pinggy tunnel status.
func (p *PinggyAgent) Status() model.TunnelStatus {
	p.mu.RLock()
	defer p.mu.RUnlock()
	cp := p.status
	if cp.Running && cp.Port > 0 {
		cp.ServerListening = IsPortListening(cp.Port)
	}
	if len(p.status.RecentLogs) > 0 {
		cp.RecentLogs = append([]string(nil), p.status.RecentLogs...)
	}
	return cp
}

// ProviderInfo summarizes Pinggy pure-Go availability.
func (p *PinggyAgent) ProviderInfo() model.TunnelProviderInfo {
	return model.TunnelProviderInfo{
		ID:              "pinggy",
		Installed:       true,
		NeedsReinstall:  false,
		SupportsBedrock: false,
		Detail:          "Integrado en Go puro (0 descargas · 0 virus) · Solo Minecraft Java TCP (~60 min renovable)",
	}
}

// ParsePinggyLine extracts the clean host:port address from Pinggy SSH banner/TUI output.
func ParsePinggyLine(rawLine string) string {
	clean := StripANSI(rawLine)
	m := pinggyAddrRe.FindStringSubmatch(clean)
	if len(m) >= 2 {
		return m[1]
	}
	return ""
}

// RefreshServerListening re-checks whether the bound Minecraft server port is accepting TCP connections.
func (p *PinggyAgent) RefreshServerListening() {
	p.mu.Lock()
	if !p.status.Running || p.status.Port <= 0 {
		p.mu.Unlock()
		return
	}
	listening := IsPortListening(p.status.Port)
	changed := listening != p.status.ServerListening
	p.status.ServerListening = listening
	p.mu.Unlock()
	if changed {
		p.emit()
	}
}

// Start opens a pure-Go SSH reverse TCP tunnel through free.pinggy.io:443 (fallback a.pinggy.io:443)
// forwarding incoming Minecraft Java players directly to 127.0.0.1:<port>.
func (p *PinggyAgent) Start(serverID, serverName string, port int) error {
	if port <= 0 || port > 65535 {
		port = 25565
	}

	p.mu.Lock()
	if p.status.Running {
		p.mu.Unlock()
		return errors.New("el túnel Pinggy.io ya está activo")
	}

	ctx, cancel := context.WithCancel(context.Background())
	p.cancel = cancel
	listening := IsPortListening(port)
	p.status = model.TunnelStatus{
		Provider:        "pinggy",
		ServerID:        serverID,
		ServerName:      serverName,
		Port:            port,
		ServerListening: listening,
		ActiveConns:     0,
		SupportsBedrock: false,
		Installed:       true,
		Running:         true,
		StatusMessage:   fmt.Sprintf("Conectando túnel Pinggy.io hacia 127.0.0.1:%d...", port),
		Hint:            "Solo Minecraft Java (TCP · ~60 min renovable en 1 clic). No soporta Bedrock Crossplay (UDP).",
		RecentLogs:      []string{fmt.Sprintf("Iniciando conexión SSH nativa (puerto 443) → 127.0.0.1:%d", port)},
	}
	p.mu.Unlock()
	p.emit()

	go p.runLoop(ctx, port)
	return nil
}

func (p *PinggyAgent) runLoop(ctx context.Context, localPort int) {
	defer func() {
		p.mu.Lock()
		p.cancel = nil
		if p.session != nil {
			_ = p.session.Close()
			p.session = nil
		}
		if p.listener != nil {
			_ = p.listener.Close()
			p.listener = nil
		}
		if p.client != nil {
			_ = p.client.Close()
			p.client = nil
		}
		wasRunning := p.status.Running
		p.status.Running = false
		p.status.ActiveConns = 0
		if wasRunning && !strings.HasPrefix(p.status.StatusMessage, "Error") {
			p.status.StatusMessage = "Túnel Pinggy.io detenido"
		}
		p.mu.Unlock()
		p.emit()
	}()

	sshCfg := &ssh.ClientConfig{
		User: "tcp",
		Auth: []ssh.AuthMethod{
			ssh.Password(""),
			ssh.KeyboardInteractive(func(user, instruction string, questions []string, echos []bool) ([]string, error) {
				return make([]string, len(questions)), nil
			}),
		},
		HostKeyCallback: verifyPinggyHostKey,
		Timeout:         10 * time.Second,
	}

	endpoints := []string{"free.pinggy.io:443", "a.pinggy.io:443"}
	var (
		client  *ssh.Client
		dialErr error
		usedEP  string
	)
	for _, ep := range endpoints {
		if ctx.Err() != nil {
			return
		}
		p.appendLog(fmt.Sprintf("Conectando a %s...", ep))
		d := net.Dialer{Timeout: 10 * time.Second}
		rawConn, err := d.DialContext(ctx, "tcp", ep)
		if err != nil {
			dialErr = err
			p.appendLog(fmt.Sprintf("No se pudo conectar a %s: %v", ep, err))
			continue
		}
		c, chans, reqs, err := ssh.NewClientConn(rawConn, ep, sshCfg)
		if err != nil {
			_ = rawConn.Close()
			dialErr = err
			p.appendLog(fmt.Sprintf("Handshake SSH falló en %s: %v", ep, err))
			continue
		}
		client = ssh.NewClient(c, chans, reqs)
		usedEP = ep
		break
	}
	if client == nil {
		p.mu.Lock()
		p.status.StatusMessage = fmt.Sprintf("Error conectando con Pinggy.io: %v", dialErr)
		p.status.Hint = "No se pudo establecer conexión SSH por puerto 443 con Pinggy.io. Verifica tu conexión o firewall."
		p.mu.Unlock()
		return
	}

	ln, err := client.Listen("tcp", "0.0.0.0:0")
	if err != nil {
		_ = client.Close()
		p.mu.Lock()
		p.status.StatusMessage = fmt.Sprintf("Error reservando puerto TCP en Pinggy.io: %v", err)
		p.mu.Unlock()
		return
	}

	sess, err := client.NewSession()
	if err != nil {
		_ = ln.Close()
		_ = client.Close()
		p.mu.Lock()
		p.status.StatusMessage = fmt.Sprintf("Error abriendo sesión Pinggy.io: %v", err)
		p.mu.Unlock()
		return
	}

	p.mu.Lock()
	p.client = client
	p.listener = ln
	p.session = sess
	p.mu.Unlock()

	p.appendLog(fmt.Sprintf("Sesión SSH establecida con %s — solicitando dirección pública...", usedEP))

	// Request virtual PTY in memory so Pinggy prints the public tcp://host:port banner immediately.
	_ = sess.RequestPty("xterm", 24, 120, ssh.TerminalModes{})
	stdout, err := sess.StdoutPipe()
	if err == nil {
		go p.streamBanner(ctx, stdout)
	}
	if err := sess.Shell(); err != nil {
		p.appendLog(fmt.Sprintf("Aviso shell Pinggy: %v", err))
	}

	// Periodic SSH keepalive & local server port listening check
	go p.monitorLoop(ctx, client, localPort)

	// Forward incoming remote TCP connections directly to the local Minecraft server port (bounded concurrency).
	targetAddr := fmt.Sprintf("127.0.0.1:%d", localPort)
	connSem := make(chan struct{}, maxPinggyConns)
	acceptDone := make(chan struct{})
	go func() {
		defer close(acceptDone)
		for {
			remoteConn, err := ln.Accept()
			if err != nil {
				return
			}
			select {
			case connSem <- struct{}{}:
				go func(rc net.Conn) {
					defer func() { <-connSem }()
					p.forwardConn(rc, targetAddr)
				}(remoteConn)
			default:
				_ = remoteConn.Close()
			}
		}
	}()

	// Wait until Stop() cancels ctx, remote listener closes, or SSH connection drops
	sshWait := make(chan error, 1)
	go func() {
		sshWait <- client.Wait()
	}()

	select {
	case <-ctx.Done():
	case <-acceptDone:
	case err := <-sshWait:
		if err != nil && ctx.Err() == nil {
			p.appendLog(fmt.Sprintf("Sesión Pinggy finalizada: %v", err))
		}
	}
}

func (p *PinggyAgent) streamBanner(ctx context.Context, r io.Reader) {
	buf := make([]byte, 4096)
	var acc string
	found := false
	for {
		if ctx.Err() != nil {
			return
		}
		n, err := r.Read(buf)
		if n > 0 && !found {
			acc += string(buf[:n])
			if len(acc) > 16384 {
				acc = acc[len(acc)-8192:]
			}
			if pub := ParsePinggyLine(acc); pub != "" {
				found = true
				p.mu.Lock()
				p.status.PublicAddress = pub
				p.status.ServerListening = IsPortListening(p.status.Port)
				p.status.StatusMessage = fmt.Sprintf("Túnel Pinggy.io activo → 127.0.0.1:%d", p.status.Port)
				p.status.RecentLogs = appendLogCapped(p.status.RecentLogs, fmt.Sprintf("Dirección pública asignada: %s", pub), 25)
				p.mu.Unlock()
				p.emit()
			}
		}
		if err != nil {
			return
		}
	}
}

func (p *PinggyAgent) monitorLoop(ctx context.Context, client *ssh.Client, localPort int) {
	keepaliveTick := time.NewTicker(25 * time.Second)
	portTick := time.NewTicker(3 * time.Second)
	defer keepaliveTick.Stop()
	defer portTick.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-keepaliveTick.C:
			_, _, err := client.SendRequest("keepalive@openssh.com", true, nil)
			if err != nil {
				p.appendLog("Conexión con Pinggy.io expiró o se interrumpió.")
				_ = client.Close()
				return
			}
		case <-portTick.C:
			p.RefreshServerListening()
		}
	}
}

func (p *PinggyAgent) forwardConn(remoteConn net.Conn, targetAddr string) {
	defer remoteConn.Close()

	localConn, err := net.DialTimeout("tcp", targetAddr, 4*time.Second)
	if err != nil {
		p.mu.Lock()
		p.status.ServerListening = false
		p.status.RecentLogs = appendLogCapped(
			p.status.RecentLogs,
			fmt.Sprintf("Un jugador intentó conectar, pero el servidor Minecraft no responde en %s (¿está detenido?)", targetAddr),
			25,
		)
		p.mu.Unlock()
		p.emit()
		return
	}
	defer localConn.Close()

	p.mu.Lock()
	p.status.ServerListening = true
	p.status.ActiveConns++
	p.mu.Unlock()
	p.emit()

	defer func() {
		p.mu.Lock()
		if p.status.ActiveConns > 0 {
			p.status.ActiveConns--
		}
		p.mu.Unlock()
		p.emit()
	}()

	var closeOnce sync.Once
	closeBoth := func() {
		closeOnce.Do(func() {
			_ = localConn.Close()
			_ = remoteConn.Close()
		})
	}
	defer closeBoth()

	trackedLocal := &idleDeadlineConn{Conn: localConn, timeout: pinggyIdleLimit}
	_ = localConn.SetDeadline(time.Now().Add(pinggyIdleLimit))

	done := make(chan struct{})
	go func() {
		defer close(done)
		defer closeBoth()
		_, _ = io.Copy(trackedLocal, remoteConn)
	}()
	_, _ = io.Copy(remoteConn, trackedLocal)
	closeBoth()
	<-done
}

func (p *PinggyAgent) appendLog(line string) {
	p.mu.Lock()
	p.status.RecentLogs = appendLogCapped(p.status.RecentLogs, line, 25)
	p.mu.Unlock()
	p.emit()
}

// Stop terminates the running pure-Go Pinggy SSH tunnel cleanly.
func (p *PinggyAgent) Stop() {
	p.mu.Lock()
	cancel := p.cancel
	ln := p.listener
	sess := p.session
	client := p.client
	p.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	if sess != nil {
		_ = sess.Close()
	}
	if ln != nil {
		_ = ln.Close()
	}
	if client != nil {
		_ = client.Close()
	}
}

func (p *PinggyAgent) emit() {
	if p.onChange != nil {
		p.onChange(p.Status())
	}
}
