package network

import (
	"bufio"
	"context"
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

	"minecraft-server-manager/internal/model"
)

var (
	claimURLRe   = regexp.MustCompile(`https://playit\.gg/claim/[A-Za-z0-9_-]+`)
	publicHostRe = regexp.MustCompile(`([a-zA-Z0-9-]+\.(?:gl\.joinmc\.link|joinmc\.link|playit\.gg)(?::\d+)?)`)
)

// PlayitAgent manages the optional playit.gg tunnel process so friends outside LAN can connect behind CGNAT.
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

func managedPlayitPath() (string, error) {
	cfgDir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	name := "playit"
	if runtime.GOOS == "windows" {
		name = "playit.exe"
	}
	return filepath.Join(cfgDir, "MinecraftServerManager", "tools", name), nil
}

func findPlayitBinary() string {
	if p, err := managedPlayitPath(); err == nil {
		if info, err := os.Stat(p); err == nil && !info.IsDir() {
			return p
		}
	}
	if p, err := exec.LookPath("playit"); err == nil {
		return p
	}
	if runtime.GOOS == "windows" {
		common := []string{
			filepath.Join(os.Getenv("ProgramFiles"), "playit_gg", "bin", "playit.exe"),
			filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", "playit_gg", "playit.exe"),
		}
		for _, c := range common {
			if info, err := os.Stat(c); err == nil && !info.IsDir() {
				return c
			}
		}
	}
	return ""
}

func (p *PlayitAgent) refreshInstalled() {
	bin := findPlayitBinary()
	p.mu.Lock()
	p.status.Installed = bin != ""
	if !p.status.Running && p.status.StatusMessage == "" {
		if p.status.Installed {
			p.status.StatusMessage = "Agente playit.gg listo para iniciar"
		} else {
			p.status.StatusMessage = "Agente playit.gg no instalado"
		}
	}
	p.mu.Unlock()
}

// Status returns the current tunnel status.
func (p *PlayitAgent) Status() model.TunnelStatus {
	p.refreshInstalled()
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.status
}

// Download installs the official playit-agent Windows binary from GitHub Releases into %APPDATA%/MinecraftServerManager/tools/.
func (p *PlayitAgent) Download(ctx context.Context) error {
	destPath, err := managedPlayitPath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(destPath), 0o755); err != nil {
		return err
	}

	reqCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, "https://api.github.com/repos/playit-cloud/playit-agent/releases/latest", nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "CraftDeck/4.0")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("error consultando releases de playit.gg: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("GitHub respondió HTTP %d al buscar playit-agent", resp.StatusCode)
	}

	var release struct {
		Assets []struct {
			Name               string `json:"name"`
			BrowserDownloadURL string `json:"browser_download_url"`
		} `json:"assets"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&release); err != nil {
		return err
	}

	var dlURL string
	for _, a := range release.Assets {
		lower := strings.ToLower(a.Name)
		if runtime.GOOS == "windows" && strings.Contains(lower, "windows") && strings.Contains(lower, "x86_64") && strings.HasSuffix(lower, ".exe") {
			dlURL = a.BrowserDownloadURL
			if strings.Contains(lower, "signed") {
				break
			}
		}
	}
	if dlURL == "" {
		return errors.New("no se encontró el binario de Windows x64 en playit-agent releases (descárgalo desde https://playit.gg/download)")
	}

	dlReq, err := http.NewRequestWithContext(ctx, http.MethodGet, dlURL, nil)
	if err != nil {
		return err
	}
	dlReq.Header.Set("User-Agent", "CraftDeck/4.0")
	dlResp, err := http.DefaultClient.Do(dlReq)
	if err != nil {
		return err
	}
	defer dlResp.Body.Close()
	if dlResp.StatusCode < 200 || dlResp.StatusCode >= 300 {
		return fmt.Errorf("error HTTP %d descargando playit.exe", dlResp.StatusCode)
	}

	tmp := destPath + ".part"
	out, err := os.Create(tmp)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(out, dlResp.Body)
	closeErr := out.Close()
	if copyErr != nil || closeErr != nil {
		_ = os.Remove(tmp)
		if copyErr != nil {
			return copyErr
		}
		return closeErr
	}
	_ = os.Remove(destPath)
	if err := os.Rename(tmp, destPath); err != nil {
		return err
	}

	p.refreshInstalled()
	p.emit()
	return nil
}

// Start launches the playit.gg agent silently and parses its claim link and public tunnel address.
func (p *PlayitAgent) Start() error {
	p.mu.Lock()
	if p.status.Running {
		p.mu.Unlock()
		return errors.New("el túnel playit.gg ya está activo")
	}
	bin := findPlayitBinary()
	if bin == "" {
		p.mu.Unlock()
		return errors.New("playit.gg no está instalado; descárgalo primero con el botón Instalar")
	}

	cmd := exec.Command(bin, "--stdout")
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
		Installed:     true,
		Running:       true,
		StatusMessage: "Conectando túnel playit.gg...",
	}
	p.mu.Unlock()
	p.emit()

	go p.readOutput(cmd, stdout)
	return nil
}

func (p *PlayitAgent) readOutput(cmd *exec.Cmd, r io.Reader) {
	scanner := bufio.NewScanner(r)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		changed := false
		p.mu.Lock()
		if m := claimURLRe.FindString(line); m != "" && p.status.ClaimURL != m {
			p.status.ClaimURL = m
			p.status.StatusMessage = "Abre el enlace de vinculación en tu navegador para activar tu túnel gratis"
			changed = true
		}
		if m := publicHostRe.FindString(line); m != "" && p.status.PublicAddress != m {
			p.status.PublicAddress = m
			p.status.StatusMessage = "Túnel activo — comparte esta dirección con tus amigos"
			changed = true
		}
		if strings.Contains(strings.ToLower(line), "tunnel running") && p.status.PublicAddress == "" {
			p.status.StatusMessage = "Túnel activo en playit.gg (consulta tu dominio en el panel de playit.gg)"
			changed = true
		}
		p.mu.Unlock()
		if changed {
			p.emit()
		}
	}

	_ = cmd.Wait()
	p.mu.Lock()
	p.cmd = nil
	p.status.Running = false
	p.status.StatusMessage = "Túnel playit.gg detenido"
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
