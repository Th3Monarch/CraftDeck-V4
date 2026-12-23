package network

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/model"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/paths"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/safenet"
)

const (
	playitPinnedTag     = "v2.1.0"
	playitMetaURL       = "https://api.github.com/repos/playit-cloud/playit-agent/releases/tags/" + playitPinnedTag
	playitMaxJSONBytes  = 4 * 1024 * 1024  // 4 MB cap for GitHub Release metadata
	playitMaxBinBytes   = 64 * 1024 * 1024 // 64 MB cap for playit CLI binary
	playitDownloadLimit = 5 * time.Minute
)

var playitAllowedHosts = []string{
	"api.github.com",
	"github.com",
	"objects.githubusercontent.com",
	"release-assets.githubusercontent.com",
	".githubusercontent.com",
}

// Verified SHA-256 digests from official playit-cloud/playit-agent release v2.1.0.
var playitPinnedSHA256 = map[string]string{
	"playit-windows-x86_64-signed.exe": "a39ce69272301b6a5b69b5e0d1bab0cf9348918864e8bd28f87352103908b47b",
	"playit-windows-x86-signed.exe":    "469c3ec75c6e36e4a1ac51c68b235f570a24b702aa53bcf37aeb1a6555693580",
	"playit-cli-linux-amd64":           "364c365900fbc207b85846e9d7534d0a747a0f70b22c5d967f3b001f2c14363e",
	"playit-linux-amd64":               "86f36c295f281b575269c216d58268c4ebdb7efa7fe9d012542295cc7d043e24",
	"playit-cli-linux-aarch64":         "54d5e3bbbf98f4ebdf29b317f45d45e10c3775eaf0418ea75b01fb4fda6477f5",
	"playit-linux-aarch64":             "b72725a627685e0064ba3c5ccf3ac5ba45278620e3fc1bba1bb5d9f8ec40a538",
}

func playitHTTPClient() *http.Client {
	return &http.Client{
		Transport:     safenet.NewSafeTransport(30 * time.Second),
		CheckRedirect: safenet.CheckRedirect(playitAllowedHosts),
	}
}

var (
	ansiEscapeRe = regexp.MustCompile(`\x1b\[[0-9;?]*[a-zA-Z]`)
	claimURLRe   = regexp.MustCompile(`https://playit\.gg/(?:claim|mc)/[A-Za-z0-9_-]+`)
	publicHostRe = regexp.MustCompile(`([a-zA-Z0-9-]+(?:\.[a-zA-Z0-9-]+)*\.(?:joinmc\.link|ply\.gg|playit\.gg)(?::\d+)?)`)
)

// StripANSI removes terminal color and cursor escape sequences from subprocess output.
func StripANSI(s string) string {
	return ansiEscapeRe.ReplaceAllString(s, "")
}

type githubReleaseAsset struct {
	Name               string `json:"name"`
	BrowserDownloadURL string `json:"browser_download_url"`
	Size               int64  `json:"size"`
}

// SelectPlayitReleaseAsset strictly picks the signed standalone CLI binary from playit-agent GitHub Releases,
// explicitly rejecting unsigned Windows .exe binaries, GUI apps (playit-gui-*), daemon services (playitd-*), tray apps, and installers (.msi).
func SelectPlayitReleaseAsset(assets []githubReleaseAsset, goos, goarch string) (name, dlURL string) {
	if goos == "windows" {
		archTag := "x86_64"
		if goarch == "386" {
			archTag = "x86"
		}
		want := fmt.Sprintf("playit-windows-%s-signed.exe", archTag)
		for _, a := range assets {
			if strings.EqualFold(a.Name, want) {
				return a.Name, a.BrowserDownloadURL
			}
		}
		// Signed CLI fallback only (never allow unsigned executables)
		for _, a := range assets {
			low := strings.ToLower(a.Name)
			if strings.HasPrefix(low, "playit-windows-") &&
				strings.Contains(low, archTag) &&
				strings.HasSuffix(low, "-signed.exe") &&
				!strings.Contains(low, "gui") &&
				!strings.Contains(low, "playitd") &&
				!strings.Contains(low, "tray") {
				return a.Name, a.BrowserDownloadURL
			}
		}
		return "", ""
	}

	if goos == "linux" {
		archTag := "amd64"
		if goarch == "arm64" {
			archTag = "aarch64"
		}
		for _, want := range []string{"playit-cli-linux-" + archTag, "playit-linux-" + archTag} {
			for _, a := range assets {
				if strings.EqualFold(a.Name, want) {
					return a.Name, a.BrowserDownloadURL
				}
			}
		}
	}
	return "", ""
}

// PlayitAgent manages the optional playit.gg CLI tunnel process (TCP Java + UDP Bedrock behind CGNAT).
type PlayitAgent struct {
	mu       sync.RWMutex
	cmd      *exec.Cmd
	status   model.TunnelStatus
	onChange func(model.TunnelStatus)
}

// NewPlayitAgent creates a playit.gg agent supervisor.
func NewPlayitAgent(onChange func(model.TunnelStatus)) *PlayitAgent {
	pa := &PlayitAgent{onChange: onChange}
	pa.refreshInstalled()
	return pa
}

func managedToolsDir() (string, error) {
	dir, err := paths.AppConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "tools"), nil
}

func managedPlayitPath() (string, error) {
	dir, err := managedToolsDir()
	if err != nil {
		return "", err
	}
	name := "playit"
	if runtime.GOOS == "windows" {
		name = "playit.exe"
	}
	return filepath.Join(dir, name), nil
}

func managedPlayitMetaPath() (string, error) {
	dir, err := managedToolsDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "playit.cli.meta"), nil
}

func managedPlayitSecretPath() (string, error) {
	dir, err := managedToolsDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "playit.toml"), nil
}

func findPlayitBinary() (path string, isManaged bool) {
	if p, err := managedPlayitPath(); err == nil {
		if info, err := os.Stat(p); err == nil && !info.IsDir() {
			return p, true
		}
	}
	if p, err := exec.LookPath("playit"); err == nil {
		return p, false
	}
	if runtime.GOOS == "windows" {
		common := []string{
			filepath.Join(os.Getenv("ProgramFiles"), "playit_gg", "bin", "playit.exe"),
			filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", "playit_gg", "playit.exe"),
		}
		for _, c := range common {
			if info, err := os.Stat(c); err == nil && !info.IsDir() {
				return c, false
			}
		}
	}
	return "", false
}

// checkPlayitNeedsReinstall detects the older bug where playit-gui-windows-x86_64-signed.exe was downloaded by mistake.
func checkPlayitNeedsReinstall(bin string, isManaged bool) bool {
	if !isManaged || bin == "" {
		return false
	}
	metaPath, err := managedPlayitMetaPath()
	if err != nil {
		return false
	}
	raw, err := os.ReadFile(metaPath)
	if err != nil {
		// Pre-v4.1 download without CLI metadata marker -> likely GUI binary or stale version
		return true
	}
	return !strings.Contains(strings.ToLower(string(raw)), "playit-windows-") &&
		!strings.Contains(strings.ToLower(string(raw)), "playit-cli-linux-") &&
		!strings.Contains(strings.ToLower(string(raw)), "playit-linux-")
}

func (p *PlayitAgent) refreshInstalled() {
	bin, managed := findPlayitBinary()
	needsFix := checkPlayitNeedsReinstall(bin, managed)
	p.mu.Lock()
	p.status.Provider = "playit"
	p.status.Installed = bin != ""
	p.status.NeedsReinstall = needsFix
	if !p.status.Running {
		if needsFix {
			p.status.StatusMessage = "Se detectó un binario antiguo/GUI de playit.gg; pulsa Reparar CLI"
		} else if p.status.Installed && p.status.StatusMessage == "" {
			p.status.StatusMessage = "Agente CLI playit.gg listo para iniciar"
		} else if !p.status.Installed && p.status.StatusMessage == "" {
			p.status.StatusMessage = "Agente CLI playit.gg no instalado"
		}
	}
	p.mu.Unlock()
}

// Status returns the current playit.gg tunnel status.
func (p *PlayitAgent) Status() model.TunnelStatus {
	p.refreshInstalled()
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

// ProviderInfo summarizes playit.gg CLI availability.
func (p *PlayitAgent) ProviderInfo() model.TunnelProviderInfo {
	st := p.Status()
	detail := "Dominio fijo Java TCP (cuenta gratuita) · No incluye Bedrock Crossplay por defecto"
	if st.NeedsReinstall {
		detail = "Binario incompatible detectado — requiere reinstalar CLI oficial"
	}
	return model.TunnelProviderInfo{
		ID:              "playit",
		Installed:       st.Installed && !st.NeedsReinstall,
		NeedsReinstall:  st.NeedsReinstall,
		SupportsBedrock: false,
		Detail:          detail,
	}
}

// RefreshServerListening re-checks whether the linked Minecraft server port is accepting TCP connections.
func (p *PlayitAgent) RefreshServerListening() {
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

// Download installs the official standalone playit CLI binary from GitHub Releases into %APPDATA%/MinecraftServerManager/tools/.
func (p *PlayitAgent) Download(ctx context.Context) error {
	p.Stop()

	destPath, err := managedPlayitPath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(destPath), 0o755); err != nil {
		return err
	}

	client := playitHTTPClient()

	reqCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, playitMetaURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "CraftDeck/4.1")

	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("error consultando releases de playit.gg: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("GitHub respondió HTTP %d al buscar playit-agent", resp.StatusCode)
	}

	metaBytes, err := io.ReadAll(io.LimitReader(resp.Body, playitMaxJSONBytes+1))
	if err != nil {
		return err
	}
	if len(metaBytes) > playitMaxJSONBytes {
		return errors.New("la respuesta de releases de playit-agent excede el tamaño máximo permitido")
	}

	var release struct {
		TagName string               `json:"tag_name"`
		Assets  []githubReleaseAsset `json:"assets"`
	}
	if err := json.Unmarshal(metaBytes, &release); err != nil {
		return err
	}

	assetName, dlURL := SelectPlayitReleaseAsset(release.Assets, runtime.GOOS, runtime.GOARCH)
	if dlURL == "" {
		return errors.New("no se encontró el binario CLI firmado compatible en playit-agent releases (descárgalo desde https://playit.gg/download)")
	}
	expectedSHA256, ok := playitPinnedSHA256[strings.ToLower(assetName)]
	if !ok || expectedSHA256 == "" {
		return fmt.Errorf("no existe un hash SHA-256 verificado para el binario %s", assetName)
	}
	if _, err := safenet.ValidateHTTPSURL(dlURL, playitAllowedHosts); err != nil {
		return fmt.Errorf("URL de descarga no permitida para playit.gg: %w", err)
	}

	dlCtx, dlCancel := context.WithTimeout(ctx, playitDownloadLimit)
	defer dlCancel()
	dlReq, err := http.NewRequestWithContext(dlCtx, http.MethodGet, dlURL, nil)
	if err != nil {
		return err
	}
	dlReq.Header.Set("User-Agent", "CraftDeck/4.1")
	dlResp, err := client.Do(dlReq)
	if err != nil {
		return err
	}
	defer dlResp.Body.Close()
	if dlResp.StatusCode < 200 || dlResp.StatusCode >= 300 {
		return fmt.Errorf("error HTTP %d descargando %s", dlResp.StatusCode, assetName)
	}

	tmpFile, err := os.CreateTemp(filepath.Dir(destPath), ".playit-*.part")
	if err != nil {
		return err
	}
	tmp := tmpFile.Name()

	hasher := sha256.New()
	n, copyErr := io.Copy(io.MultiWriter(tmpFile, hasher), io.LimitReader(dlResp.Body, playitMaxBinBytes+1))
	closeErr := tmpFile.Close()
	if copyErr != nil || closeErr != nil {
		_ = os.Remove(tmp)
		if copyErr != nil {
			return copyErr
		}
		return closeErr
	}
	if n > playitMaxBinBytes {
		_ = os.Remove(tmp)
		return errors.New("el binario descargado de playit.gg excede el límite máximo permitido (64 MB)")
	}
	gotSHA := hex.EncodeToString(hasher.Sum(nil))
	if !strings.EqualFold(gotSHA, expectedSHA256) {
		_ = os.Remove(tmp)
		return fmt.Errorf("falló la verificación SHA-256 del binario de playit.gg (esperado %s, obtenido %s)", expectedSHA256, gotSHA)
	}
	if err := verifyPlayitBinarySignature(tmp); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	_ = os.Remove(destPath)
	if err := os.Rename(tmp, destPath); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if runtime.GOOS != "windows" {
		_ = os.Chmod(destPath, 0o755)
	}
	if metaPath, merr := managedPlayitMetaPath(); merr == nil {
		_ = os.WriteFile(metaPath, []byte(fmt.Sprintf("%s|%s", release.TagName, assetName)), 0o600)
	}

	p.mu.Lock()
	p.status.StatusMessage = fmt.Sprintf("Agente CLI playit.gg %s listo", release.TagName)
	p.status.Hint = ""
	p.mu.Unlock()
	p.refreshInstalled()
	p.emit()
	return nil
}

// ResetSecret clears playit.gg's local secret (via `playit.exe reset` + playit.toml cleanup) so the next start generates a fresh claim URL.
func (p *PlayitAgent) ResetSecret() error {
	p.Stop()
	if bin, managed := findPlayitBinary(); bin != "" && !checkPlayitNeedsReinstall(bin, managed) {
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		cmd := exec.CommandContext(ctx, bin, "reset")
		configureSilentCmd(cmd)
		_ = cmd.Run()
		cancel()
	}
	if sp, err := managedPlayitSecretPath(); err == nil {
		_ = os.Remove(sp)
	}
	if localApp := os.Getenv("LOCALAPPDATA"); localApp != "" {
		_ = os.Remove(filepath.Join(localApp, "playit_gg", "playit.toml"))
	}
	p.mu.Lock()
	p.status.ClaimURL = ""
	p.status.PublicAddress = ""
	p.status.Hint = ""
	p.status.RecentLogs = nil
	p.status.StatusMessage = "Vinculación reiniciada — inicia el túnel para generar un nuevo enlace"
	p.mu.Unlock()
	p.emit()
	return nil
}

func probePlayitHelp(bin string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "--help")
	configureSilentCmd(cmd)
	out, _ := cmd.CombinedOutput()
	return string(out)
}

func detectPlayitServiceConflict() bool {
	if runtime.GOOS != "windows" {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "tasklist", "/FI", "IMAGENAME eq playitd.exe", "/NH")
	configureSilentCmd(cmd)
	out, err := cmd.Output()
	if err != nil {
		return false
	}
	return strings.Contains(strings.ToLower(string(out)), "playitd.exe")
}

// Start launches the playit.gg CLI agent silently and parses its claim link, public tunnel address, and diagnostic logs.
func (p *PlayitAgent) Start(serverID, serverName string, port int) error {
	if port <= 0 || port > 65535 {
		port = 25565
	}
	p.mu.Lock()
	if p.status.Running {
		p.mu.Unlock()
		return errors.New("el túnel playit.gg ya está activo")
	}
	bin, managed := findPlayitBinary()
	if bin == "" {
		p.mu.Unlock()
		return errors.New("playit.gg no está instalado; descárgalo primero")
	}
	if checkPlayitNeedsReinstall(bin, managed) {
		p.mu.Unlock()
		return errors.New("el binario actual de playit.gg es la versión GUI incompatible; pulsa Reparar/Reinstalar CLI")
	}
	p.mu.Unlock()

	helpText := probePlayitHelp(bin)
	args := make([]string, 0, 2)
	if strings.Contains(helpText, "--stdout") {
		args = append(args, "--stdout")
	}

	conflictHint := fmt.Sprintf("Configura tu túnel Minecraft Java en el panel web de playit.gg apuntando a 127.0.0.1:%d. Aviso: el túnel Java TCP no sirve para Bedrock Crossplay.", port)
	if detectPlayitServiceConflict() {
		conflictHint = "Se detectó el servicio 'playitd.exe' corriendo en segundo plano; si el túnel no conecta, detén el servicio oficial de playit.gg."
	}

	p.mu.Lock()
	cmd := exec.Command(bin, args...)
	configureSilentCmd(cmd)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		p.mu.Unlock()
		return err
	}
	cmd.Stderr = cmd.Stdout

	if err := cmd.Start(); err != nil {
		p.mu.Unlock()
		return fmt.Errorf("no se pudo iniciar playit.gg: %w", err)
	}

	p.cmd = cmd
	p.status = model.TunnelStatus{
		Provider:        "playit",
		ServerID:        serverID,
		ServerName:      serverName,
		Port:            port,
		ServerListening: IsPortListening(port),
		SupportsBedrock: false,
		Installed:       true,
		Running:         true,
		StatusMessage:   fmt.Sprintf("Conectando agente CLI playit.gg (servidor en 127.0.0.1:%d)...", port),
		Hint:            conflictHint,
		RecentLogs:      []string{},
	}
	p.mu.Unlock()
	p.emit()

	go p.readOutput(cmd, stdout)
	go p.watchLocalPort(cmd)
	return nil
}

func (p *PlayitAgent) watchLocalPort(cmd *exec.Cmd) {
	ticker := time.NewTicker(3 * time.Second)
	defer ticker.Stop()
	for range ticker.C {
		p.mu.RLock()
		stillThis := p.cmd == cmd && p.status.Running
		p.mu.RUnlock()
		if !stillThis {
			return
		}
		p.RefreshServerListening()
	}
}

// ParsePlayitLine extracts claim URL, public tunnel host, and diagnostic hint from a cleaned log line.
func ParsePlayitLine(rawLine string) (claimURL, publicAddr, hint string, running bool) {
	line := strings.TrimSpace(StripANSI(rawLine))
	if line == "" {
		return "", "", "", false
	}
	lower := strings.ToLower(line)
	if m := claimURLRe.FindString(line); m != "" {
		claimURL = m
	}
	// Avoid matching the claim URL or API endpoint as a public tunnel host
	if !strings.Contains(lower, "playit.gg/claim") && !strings.Contains(lower, "playit.gg/mc") && !strings.Contains(lower, "api.playit.gg") {
		if m := publicHostRe.FindString(line); m != "" {
			publicAddr = m
		}
	}
	if strings.Contains(lower, "tunnel running") || strings.Contains(lower, "connected to tunnel") {
		running = true
	}
	binLabel := "playit"
	osLabel := "Linux"
	if runtime.GOOS == "windows" {
		binLabel = "playit.exe"
		osLabel = "Windows"
	}
	switch {
	case strings.Contains(lower, "invalidcertificate") || strings.Contains(lower, "unknownissuer"):
		hint = fmt.Sprintf("Error de certificado TLS en %s (falta el certificado raíz GTS Root R4 de Google Trust Services en %s o un antivirus inspecciona HTTPS). Usa Pinggy.io (funciona sin certificados externos).", binLabel, osLabel)
	case strings.Contains(lower, "could not reach the playit api"):
		hint = fmt.Sprintf("%s no pudo contactar con api.playit.gg. Revisa los logs abajo (posible bloqueo de firewall/certificado TLS) o usa Pinggy.io.", binLabel)
	case strings.Contains(lower, "failed to send initial ping") || strings.Contains(lower, "ipv6"):
		hint = fmt.Sprintf("Error de red/IPv6 al contactar playit.gg. Verifica el firewall de %s o prueba Pinggy.io.", osLabel)
	case strings.Contains(lower, "secret") && (strings.Contains(lower, "invalid") || strings.Contains(lower, "expired") || strings.Contains(lower, "rejected")):
		hint = "Tu vinculación (playit.toml) expiró o fue revocada. Usa el botón 'Reiniciar vinculación' para generar un enlace nuevo."
	case strings.Contains(lower, "address already in use") || strings.Contains(lower, "bind"):
		hint = "Otro proceso de playit.gg ya está corriendo en tu PC. Cierra la app oficial de playit o detén el servicio playitd."
	}
	return claimURL, publicAddr, hint, running
}

func (p *PlayitAgent) readOutput(cmd *exec.Cmd, r io.Reader) {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 0, 64*1024), 512*1024)
	for scanner.Scan() {
		clean := strings.TrimSpace(StripANSI(scanner.Text()))
		if clean == "" {
			continue
		}
		claim, pub, hint, isRun := ParsePlayitLine(clean)

		p.mu.Lock()
		p.status.RecentLogs = appendLogCapped(p.status.RecentLogs, clean, 25)
		if claim != "" && p.status.ClaimURL != claim {
			p.status.ClaimURL = claim
			p.status.StatusMessage = "Abre el enlace de vinculación en tu navegador para activar tu túnel gratis"
		}
		if pub != "" && p.status.PublicAddress != pub {
			p.status.PublicAddress = pub
			p.status.StatusMessage = "Túnel playit.gg activo — comparte esta dirección con tus amigos"
		}
		if isRun && p.status.PublicAddress == "" {
			p.status.StatusMessage = "Túnel playit.gg conectado (crea/consulta tu túnel Minecraft en el panel web de playit.gg)"
		}
		if hint != "" {
			p.status.Hint = hint
		}
		p.mu.Unlock()
		p.emit()
	}

	err := cmd.Wait()
	p.mu.Lock()
	if p.cmd == cmd {
		p.cmd = nil
		p.status.Running = false
		if err != nil && p.status.Hint == "" && len(p.status.RecentLogs) == 0 {
			if runtime.GOOS == "windows" {
				p.status.Hint = "playit.exe se cerró al instante. Verifica Windows Defender / SmartScreen o reinstala el CLI."
			} else {
				p.status.Hint = "El proceso playit se cerró al instante. Revisa los permisos de ejecución o reinstala el CLI."
			}
		}
		p.status.StatusMessage = "Túnel playit.gg detenido"
	}
	p.mu.Unlock()
	p.emit()
}

// Stop terminates the running playit.gg process.
func (p *PlayitAgent) Stop() {
	p.mu.Lock()
	cmd := p.cmd
	p.mu.Unlock()
	if cmd != nil && cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
}

func (p *PlayitAgent) emit() {
	if p.onChange != nil {
		p.onChange(p.Status())
	}
}

func appendLogCapped(logs []string, line string, max int) []string {
	logs = append(logs, line)
	if len(logs) > max {
		logs = logs[len(logs)-max:]
	}
	return logs
}
