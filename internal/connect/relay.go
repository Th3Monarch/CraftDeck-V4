// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Manuel Guia (Th3Monarch) <craftdeckv4@gmail.com>

package connect

import (
	"archive/tar"
	"archive/zip"
	"bufio"
	"compress/gzip"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/model"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/safenet"
)

const (
	frpLatestReleaseURL = "https://api.github.com/repos/fatedier/frp/releases/latest"
	maxFRPArchiveBytes  = 128 * 1024 * 1024
)

var frpAllowedHosts = []string{
	"api.github.com",
	"github.com",
	"objects.githubusercontent.com",
	"release-assets.githubusercontent.com",
}

// RelayProvisionResult describes a generated pair of private FRP profiles and certificates.
type RelayProvisionResult struct {
	RootDir       string
	PublicNodeDir string
	HostPCDir     string
	CertExpiresAt time.Time
}

// BuildFRPProfiles renders hardened TOML configurations for frps and frpc matching CraftDeck Connect's security contract.
func BuildFRPProfiles(serverIP string, controlPort int, ports []model.ConnectPortSpec) (srvTOML string, cliTOML string, err error) {
	addr, err := netip.ParseAddr(strings.TrimSpace(serverIP))
	if err != nil || !addr.Is4() {
		return "", "", errors.New("se requiere una dirección IPv4 válida para el nodo relay")
	}
	if controlPort <= 0 || controlPort > 65535 {
		controlPort = DefaultRelayPort
	}
	if len(ports) == 0 {
		ports = RequiredPorts(EditionCrossplay, DefaultJavaPort, DefaultBedrockPort, TransportNetherNet)
	}

	ipStr := addr.String()
	uniquePorts := make(map[int]struct{}, len(ports))
	var portNums []int
	for _, p := range ports {
		if p.Port <= 0 || p.Port > 65535 {
			continue
		}
		if _, ok := uniquePorts[p.Port]; !ok {
			uniquePorts[p.Port] = struct{}{}
			portNums = append(portNums, p.Port)
		}
	}
	sort.Ints(portNums)
	allowItems := make([]string, 0, len(portNums))
	for _, pn := range portNums {
		allowItems = append(allowItems, fmt.Sprintf("{ single = %d }", pn))
	}

	shared := "auth.method = \"token\"\n" +
		"auth.tokenSource.type = \"file\"\n" +
		"auth.tokenSource.file.path = \"./session.token\"\n" +
		"auth.additionalScopes = [\"HeartBeats\", \"NewWorkConns\"]\n" +
		"udpPacketSize = 1500\n"

	srvTOML = shared +
		"bindAddr = \"0.0.0.0\"\n" +
		fmt.Sprintf("bindPort = %d\n", controlPort) +
		fmt.Sprintf("allowPorts = [%s]\n", strings.Join(allowItems, ", ")) +
		"transport.tls.force = true\n" +
		"transport.tls.certFile = \"./relay.crt\"\n" +
		"transport.tls.keyFile = \"./relay.key\"\n"

	cliTOML = shared +
		fmt.Sprintf("serverAddr = \"%s\"\n", ipStr) +
		fmt.Sprintf("serverPort = %d\n", controlPort) +
		"transport.tls.enable = true\n" +
		"transport.tls.trustedCaFile = \"./ca.crt\"\n" +
		fmt.Sprintf("transport.tls.serverName = \"%s\"\n", ipStr)

	for _, p := range ports {
		proto := strings.ToLower(strings.TrimSpace(p.Protocol))
		if proto != "tcp" && proto != "udp" {
			continue
		}
		cliTOML += fmt.Sprintf(
			"\n[[proxies]]\nname = \"craftdeck-%d-%s\"\ntype = \"%s\"\nlocalIP = \"127.0.0.1\"\nlocalPort = %d\nremotePort = %d\n",
			p.Port, proto, proto, p.Port, p.Port,
		)
	}
	return srvTOML, cliTOML, nil
}

// GenerateRelayCertificates creates a private ECDSA P-256 CA (120d) and relay leaf certificate (90d) pinned to ip.
// The CA private key is discarded immediately after signing.
func GenerateRelayCertificates(serverIP string) (caPEM, certPEM, keyPEM []byte, expiresAt time.Time, err error) {
	addr, err := netip.ParseAddr(strings.TrimSpace(serverIP))
	if err != nil || !addr.Is4() {
		return nil, nil, nil, time.Time{}, errors.New("IPv4 inválida para certificado TLS")
	}
	ip := net.ParseIP(addr.String())
	now := time.Now().UTC()

	var suffix [5]byte
	_, _ = rand.Read(suffix[:])
	issuer := pkix.Name{CommonName: "CraftDeck private issuer " + hex.EncodeToString(suffix[:])}

	caKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, nil, nil, time.Time{}, err
	}
	caSerial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return nil, nil, nil, time.Time{}, err
	}
	caTmpl := &x509.Certificate{
		SerialNumber:          caSerial,
		Subject:               issuer,
		NotBefore:             now.Add(-10 * time.Minute),
		NotAfter:              now.Add(120 * 24 * time.Hour),
		IsCA:                  true,
		BasicConstraintsValid: true,
		MaxPathLen:            0,
		MaxPathLenZero:        true,
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
	}
	caDER, err := x509.CreateCertificate(rand.Reader, caTmpl, caTmpl, &caKey.PublicKey, caKey)
	if err != nil {
		return nil, nil, nil, time.Time{}, err
	}
	caCert, err := x509.ParseCertificate(caDER)
	if err != nil {
		return nil, nil, nil, time.Time{}, err
	}

	leafKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, nil, nil, time.Time{}, err
	}
	leafSerial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return nil, nil, nil, time.Time{}, err
	}
	expiresAt = now.Add(90 * 24 * time.Hour)
	leafTmpl := &x509.Certificate{
		SerialNumber:          leafSerial,
		Subject:               pkix.Name{CommonName: "CraftDeck relay"},
		NotBefore:             now.Add(-10 * time.Minute),
		NotAfter:              expiresAt,
		BasicConstraintsValid: true,
		IsCA:                  false,
		KeyUsage:              x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IPAddresses:           []net.IP{ip},
	}
	leafDER, err := x509.CreateCertificate(rand.Reader, leafTmpl, caCert, &leafKey.PublicKey, caKey)
	if err != nil {
		return nil, nil, nil, time.Time{}, err
	}
	leafKeyDER, err := x509.MarshalPKCS8PrivateKey(leafKey)
	if err != nil {
		return nil, nil, nil, time.Time{}, err
	}

	caPEM = pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: caDER})
	certPEM = pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: leafDER})
	keyPEM = pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: leafKeyDER})
	return caPEM, certPEM, keyPEM, expiresAt, nil
}

// ProvisionRelayProfiles validates a PUBLIC_CANDIDATE IPv4 and writes isolated frps/frpc profile directories.
func ProvisionRelayProfiles(publicIP string, controlPort int, ports []model.ConnectPortSpec, outDir string) (RelayProvisionResult, error) {
	if ClassifyIPv4(publicIP) != WANClassPublicCandidate {
		return RelayProvisionResult{}, errors.New("se requiere la IPv4 pública del nodo relay que administras")
	}
	srvTOML, cliTOML, err := BuildFRPProfiles(publicIP, controlPort, ports)
	if err != nil {
		return RelayProvisionResult{}, err
	}
	return writeRelayPair(publicIP, outDir, srvTOML, cliTOML)
}

func provisionRelayProfilesLoopback(outDir string, controlPort int, ports []model.ConnectPortSpec) (RelayProvisionResult, error) {
	srvTOML, cliTOML, err := BuildFRPProfiles("127.0.0.1", controlPort, ports)
	if err != nil {
		return RelayProvisionResult{}, err
	}
	return writeRelayPair("127.0.0.1", outDir, srvTOML, cliTOML)
}

// ProvisionRelayProfilesForLab generates isolated TLS 1.3 relay profiles strictly for RFC 1918 LAN
// or loopback laboratory testing (rejects public IPs) and writes LAB_ONLY_NOT_FOR_INTERNET.txt.
func ProvisionRelayProfilesForLab(lanIP string, controlPort int, ports []model.ConnectPortSpec, outDir string) (RelayProvisionResult, error) {
	clean := strings.TrimSpace(lanIP)
	if clean != "127.0.0.1" && !IsPrivateIPv4(clean) {
		return RelayProvisionResult{}, errors.New("el modo laboratorio LAN solo acepta 127.0.0.1 o una IPv4 privada RFC 1918")
	}
	srvTOML, cliTOML, err := BuildFRPProfiles(clean, controlPort, ports)
	if err != nil {
		return RelayProvisionResult{}, err
	}
	res, err := writeRelayPair(clean, outDir, srvTOML, cliTOML)
	if err != nil {
		return RelayProvisionResult{}, err
	}
	marker := "LABORATORIO LAN SOLAMENTE — NO VALIDA INTERNET NI RESUELVE CGNAT.\n" +
		"Usa ProvisionRelayProfiles con la IPv4 publica de un nodo Linux para despliegue real.\n"
	markerPath := filepath.Join(res.RootDir, "LAB_ONLY_NOT_FOR_INTERNET.txt")
	if err := os.WriteFile(markerPath, []byte(marker), 0o600); err != nil {
		_ = os.RemoveAll(res.RootDir)
		return RelayProvisionResult{}, err
	}
	_ = RestrictPrivatePath(markerPath, false)
	return res, nil
}

func writeRelayPair(ip, outDir, srvTOML, cliTOML string) (RelayProvisionResult, error) {
	caPEM, certPEM, keyPEM, expiresAt, err := GenerateRelayCertificates(ip)
	if err != nil {
		return RelayProvisionResult{}, err
	}
	var tokBytes [48]byte
	if _, err := rand.Read(tokBytes[:]); err != nil {
		return RelayProvisionResult{}, err
	}
	token := []byte(base64.RawURLEncoding.EncodeToString(tokBytes[:]))

	absRoot, err := filepath.Abs(outDir)
	if err != nil {
		return RelayProvisionResult{}, err
	}
	if err := os.Mkdir(absRoot, 0o700); err != nil {
		return RelayProvisionResult{}, fmt.Errorf("el directorio de salida ya existe o no es válido: %w", err)
	}
	if err := RestrictPrivatePath(absRoot, true); err != nil {
		_ = os.RemoveAll(absRoot)
		return RelayProvisionResult{}, err
	}

	cleanup := func() { _ = os.RemoveAll(absRoot) }
	pubDir := filepath.Join(absRoot, "public-node")
	hostDir := filepath.Join(absRoot, "host-pc")

	layout := []struct {
		dir   string
		files map[string][]byte
	}{
		{
			dir: pubDir,
			files: map[string][]byte{
				"frps.toml":     []byte(srvTOML),
				"relay.crt":     certPEM,
				"relay.key":     keyPEM,
				"session.token": token,
			},
		},
		{
			dir: hostDir,
			files: map[string][]byte{
				"frpc.toml":     []byte(cliTOML),
				"ca.crt":        caPEM,
				"session.token": token,
			},
		},
	}

	for _, side := range layout {
		if err := os.Mkdir(side.dir, 0o700); err != nil {
			cleanup()
			return RelayProvisionResult{}, err
		}
		if err := RestrictPrivatePath(side.dir, true); err != nil {
			cleanup()
			return RelayProvisionResult{}, err
		}
		for name, content := range side.files {
			p := filepath.Join(side.dir, name)
			f, ferr := os.OpenFile(p, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
			if ferr != nil {
				cleanup()
				return RelayProvisionResult{}, ferr
			}
			_, werr := f.Write(content)
			cerr := f.Close()
			if werr != nil || cerr != nil {
				cleanup()
				if werr != nil {
					return RelayProvisionResult{}, werr
				}
				return RelayProvisionResult{}, cerr
			}
			if err := RestrictPrivatePath(p, false); err != nil {
				cleanup()
				return RelayProvisionResult{}, err
			}
		}
	}
	// On Windows, also persist a DPAPI-encrypted copy of the host-pc token for NativeRelayClient.
	// public-node/ stays plaintext PEM/token so it can be copied to a Linux relay node.
	if err := WriteHostToken(hostDir, token); err != nil {
		cleanup()
		return RelayProvisionResult{}, err
	}

	return RelayProvisionResult{
		RootDir:       absRoot,
		PublicNodeDir: pubDir,
		HostPCDir:     hostDir,
		CertExpiresAt: expiresAt,
	}, nil
}

// InspectRelayCert parses a PEM certificate and reports whether it is currently within its validity window.
func InspectRelayCert(certPath string) (expiresAt time.Time, valid bool, err error) {
	raw, err := os.ReadFile(certPath)
	if err != nil {
		return time.Time{}, false, err
	}
	block, _ := pem.Decode(raw)
	if block == nil {
		return time.Time{}, false, errors.New("certificado PEM inválido")
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return time.Time{}, false, err
	}
	now := time.Now()
	valid = !now.Before(cert.NotBefore) && now.Before(cert.NotAfter)
	return cert.NotAfter.UTC(), valid, nil
}

// VerifyFRPConfig validates frps.toml or frpc.toml using the explicitly supplied official frps/frpc binary (no shell).
func VerifyFRPConfig(ctx context.Context, profileRoot, binaryPath string) (string, error) {
	absBin, err := filepath.Abs(strings.TrimSpace(binaryPath))
	if err != nil {
		return "", err
	}
	if _, err := os.Stat(absBin); err != nil {
		return "", errors.New("no se encontró el binario frpc/frps indicado")
	}
	base := strings.ToLower(filepath.Base(absBin))
	stem := strings.TrimSuffix(base, filepath.Ext(base))
	if stem != "frps" && stem != "frpc" {
		return "", errors.New("se requiere un ejecutable oficial llamado frps o frpc")
	}
	side := "host-pc"
	if stem == "frps" {
		side = "public-node"
	}
	folder := filepath.Join(profileRoot, side)
	cfgName := "./" + stem + ".toml"
	if _, err := os.Stat(filepath.Join(folder, stem+".toml")); err != nil {
		return "", fmt.Errorf("no se encontró %s en %s", stem+".toml", folder)
	}

	vCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(vCtx, absBin, "verify", "-c", cfgName)
	cmd.Dir = folder
	configureSilentCmd(cmd)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("validación %s falló: %s", stem, strings.TrimSpace(string(out)))
	}
	return side, nil
}

// RelayProcess supervises a local frpc client process with controlled teardown and token redaction.
type RelayProcess struct {
	mu      sync.Mutex
	cmd     *exec.Cmd
	running bool
	logs    []string
	stopCh  chan struct{}
	doneCh  chan struct{}
}

// Start launches frpc from hostPCDir using ./frpc.toml (no shell, silent window).
func (rp *RelayProcess) Start(binaryPath, hostPCDir string, onLog func(string), onExit func(error)) error {
	rp.mu.Lock()
	if rp.running {
		rp.mu.Unlock()
		return errors.New("el cliente relay ya está en ejecución")
	}
	absBin, err := filepath.Abs(strings.TrimSpace(binaryPath))
	if err != nil {
		rp.mu.Unlock()
		return err
	}
	base := strings.ToLower(filepath.Base(absBin))
	stem := strings.TrimSuffix(base, filepath.Ext(base))
	if stem != "frpc" {
		rp.mu.Unlock()
		return errors.New("el ejecutable del cliente debe ser frpc")
	}
	secretToken := ""
	if tokRaw, err := os.ReadFile(filepath.Join(hostPCDir, "session.token")); err == nil {
		secretToken = strings.TrimSpace(string(tokRaw))
	}

	cmd := exec.Command(absBin, "-c", "./frpc.toml")
	cmd.Dir = hostPCDir
	configureSilentCmd(cmd)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		rp.mu.Unlock()
		return err
	}
	cmd.Stderr = cmd.Stdout
	if err := cmd.Start(); err != nil {
		rp.mu.Unlock()
		return fmt.Errorf("error iniciando frpc: %w", err)
	}

	rp.cmd = cmd
	rp.running = true
	rp.logs = nil
	rp.stopCh = make(chan struct{})
	rp.doneCh = make(chan struct{})
	doneCh := rp.doneCh
	rp.mu.Unlock()

	go func() {
		defer close(doneCh)
		sc := bufio.NewScanner(stdout)
		for sc.Scan() {
			line := sc.Text()
			if secretToken != "" && strings.Contains(line, secretToken) {
				line = strings.ReplaceAll(line, secretToken, "[REDACTED]")
			}
			rp.mu.Lock()
			rp.logs = append(rp.logs, line)
			if len(rp.logs) > 40 {
				rp.logs = rp.logs[len(rp.logs)-40:]
			}
			rp.mu.Unlock()
			if onLog != nil {
				onLog(line)
			}
		}
		waitErr := cmd.Wait()
		rp.mu.Lock()
		rp.running = false
		rp.cmd = nil
		rp.mu.Unlock()
		if onExit != nil {
			onExit(waitErr)
		}
	}()
	return nil
}

// Stop terminates frpc cleanly with a 3-second grace window.
func (rp *RelayProcess) Stop() {
	rp.mu.Lock()
	cmd := rp.cmd
	running := rp.running
	doneCh := rp.doneCh
	rp.mu.Unlock()
	if !running || cmd == nil || cmd.Process == nil {
		return
	}
	_ = cmd.Process.Signal(os.Interrupt)
	select {
	case <-doneCh:
		return
	case <-time.After(3 * time.Second):
		_ = cmd.Process.Kill()
		<-doneCh
	}
}

func (rp *RelayProcess) IsRunning() bool {
	rp.mu.Lock()
	defer rp.mu.Unlock()
	return rp.running
}

func (rp *RelayProcess) RecentLogs() []string {
	rp.mu.Lock()
	defer rp.mu.Unlock()
	return append([]string(nil), rp.logs...)
}

type ghRelease struct {
	TagName string `json:"tag_name"`
	Assets  []struct {
		Name               string `json:"name"`
		BrowserDownloadURL string `json:"browser_download_url"`
	} `json:"assets"`
}

// DownloadOfficialFRP downloads the latest official fatedier/frp release for the host OS/arch,
// verifies its SHA-256 checksum from frp_sha256_checksums.txt, and extracts frpc (and frps).
func DownloadOfficialFRP(ctx context.Context, destDir string) (frpcPath, frpsPath string, err error) {
	httpCli := &http.Client{
		Transport:     safenet.NewSafeTransport(30 * time.Second),
		CheckRedirect: safenet.CheckRedirect(frpAllowedHosts),
		Timeout:       2 * time.Minute,
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, frpLatestReleaseURL, nil)
	if err != nil {
		return "", "", err
	}
	req.Header.Set("User-Agent", "CraftDeck/4.2")
	req.Header.Set("Accept", "application/vnd.github+json")

	resp, err := httpCli.Do(req)
	if err != nil {
		return "", "", fmt.Errorf("no se pudo consultar GitHub Releases de frp: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", "", fmt.Errorf("GitHub respondió HTTP %d al consultar frp", resp.StatusCode)
	}
	var rel ghRelease
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4*1024*1024)).Decode(&rel); err != nil {
		return "", "", err
	}

	targetSuffix := fmt.Sprintf("_%s_%s.", runtime.GOOS, runtime.GOARCH)
	archiveName, archiveURL, checksumURL := "", "", ""
	for _, a := range rel.Assets {
		low := strings.ToLower(a.Name)
		if strings.Contains(low, "checksums") && strings.HasSuffix(low, ".txt") {
			checksumURL = a.BrowserDownloadURL
		}
		if strings.Contains(low, targetSuffix) && (strings.HasSuffix(low, ".zip") || strings.HasSuffix(low, ".tar.gz")) {
			archiveName = a.Name
			archiveURL = a.BrowserDownloadURL
		}
	}
	if archiveURL == "" || checksumURL == "" {
		return "", "", fmt.Errorf("no se encontró paquete oficial de frp con checksum para %s/%s", runtime.GOOS, runtime.GOARCH)
	}
	if _, err := safenet.ValidateHTTPSURL(archiveURL, frpAllowedHosts); err != nil {
		return "", "", err
	}
	if _, err := safenet.ValidateHTTPSURL(checksumURL, frpAllowedHosts); err != nil {
		return "", "", err
	}

	// Fetch official SHA-256 checksums
	csReq, _ := http.NewRequestWithContext(ctx, http.MethodGet, checksumURL, nil)
	csReq.Header.Set("User-Agent", "CraftDeck/4.2")
	csResp, err := httpCli.Do(csReq)
	if err != nil {
		return "", "", err
	}
	csBody, err := io.ReadAll(io.LimitReader(csResp.Body, 256*1024))
	_ = csResp.Body.Close()
	if err != nil || csResp.StatusCode != http.StatusOK {
		return "", "", errors.New("no se pudo descargar el archivo de checksums oficial de frp")
	}
	expectedHash := ""
	for _, line := range strings.Split(string(csBody), "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 2 && strings.TrimPrefix(fields[1], "*") == archiveName {
			expectedHash = strings.ToLower(fields[0])
			break
		}
	}
	if len(expectedHash) != 64 {
		return "", "", fmt.Errorf("no se encontró hash SHA-256 para %s en checksums oficial", archiveName)
	}

	if err := os.MkdirAll(destDir, 0o700); err != nil {
		return "", "", err
	}
	tmpArc, err := os.CreateTemp(destDir, ".frp-*.arc")
	if err != nil {
		return "", "", err
	}
	tmpPath := tmpArc.Name()
	defer os.Remove(tmpPath)

	arcReq, _ := http.NewRequestWithContext(ctx, http.MethodGet, archiveURL, nil)
	arcReq.Header.Set("User-Agent", "CraftDeck/4.2")
	arcResp, err := httpCli.Do(arcReq)
	if err != nil {
		_ = tmpArc.Close()
		return "", "", err
	}
	hasher := sha256.New()
	n, copyErr := io.Copy(io.MultiWriter(tmpArc, hasher), io.LimitReader(arcResp.Body, maxFRPArchiveBytes+1))
	_ = arcResp.Body.Close()
	_ = tmpArc.Close()
	if copyErr != nil || arcResp.StatusCode != http.StatusOK {
		return "", "", fmt.Errorf("error descargando frp oficial: %v", copyErr)
	}
	if n > maxFRPArchiveBytes {
		return "", "", errors.New("el archivo de frp excede el límite permitido")
	}
	gotHash := hex.EncodeToString(hasher.Sum(nil))
	if gotHash != expectedHash {
		return "", "", fmt.Errorf("falló la verificación SHA-256 de frp (%s != %s)", gotHash, expectedHash)
	}

	wantExt := ""
	if runtime.GOOS == "windows" {
		wantExt = ".exe"
	}
	wantNames := map[string]bool{"frpc" + wantExt: true, "frps" + wantExt: true}

	if strings.HasSuffix(strings.ToLower(archiveName), ".zip") {
		zr, err := zip.OpenReader(tmpPath)
		if err != nil {
			return "", "", err
		}
		defer zr.Close()
		for _, f := range zr.File {
			base := filepath.Base(strings.ReplaceAll(f.Name, "\\", "/"))
			if !wantNames[strings.ToLower(base)] {
				continue
			}
			outPath := filepath.Join(destDir, strings.ToLower(base))
			rc, err := f.Open()
			if err != nil {
				return "", "", err
			}
			out, err := os.OpenFile(outPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
			if err != nil {
				_ = rc.Close()
				return "", "", err
			}
			_, cerr := io.Copy(out, io.LimitReader(rc, maxFRPArchiveBytes))
			_ = out.Close()
			_ = rc.Close()
			if cerr != nil {
				return "", "", cerr
			}
			if strings.HasPrefix(strings.ToLower(base), "frpc") {
				frpcPath = outPath
			} else {
				frpsPath = outPath
			}
		}
	} else {
		f, err := os.Open(tmpPath)
		if err != nil {
			return "", "", err
		}
		defer f.Close()
		gz, err := gzip.NewReader(f)
		if err != nil {
			return "", "", err
		}
		defer gz.Close()
		tr := tar.NewReader(gz)
		for {
			hdr, terr := tr.Next()
			if errors.Is(terr, io.EOF) {
				break
			}
			if terr != nil {
				return "", "", terr
			}
			base := filepath.Base(strings.ReplaceAll(hdr.Name, "\\", "/"))
			if !wantNames[strings.ToLower(base)] {
				continue
			}
			outPath := filepath.Join(destDir, strings.ToLower(base))
			out, err := os.OpenFile(outPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
			if err != nil {
				return "", "", err
			}
			_, cerr := io.Copy(out, io.LimitReader(tr, maxFRPArchiveBytes))
			_ = out.Close()
			if cerr != nil {
				return "", "", cerr
			}
			if strings.HasPrefix(strings.ToLower(base), "frpc") {
				frpcPath = outPath
			} else {
				frpsPath = outPath
			}
		}
	}

	if frpcPath == "" {
		return "", "", errors.New("el paquete oficial de frp no contenía frpc")
	}
	return frpcPath, frpsPath, nil
}
