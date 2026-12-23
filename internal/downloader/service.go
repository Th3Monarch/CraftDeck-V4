package downloader

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/java"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/model"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/serverfiles"
)

type installResult struct {
	LaunchMode model.LaunchMode
	JarFile    string
	ArgsFile   string
	Build      string
}

// Service orchestrates version lookup, downloads, and server installation across all 6 loaders.
type Service struct {
	client *Client
}

// NewService creates a new downloader Service.
func NewService() *Service {
	return &Service{client: NewClient()}
}

// ClearCache clears cached version/build responses.
func (s *Service) ClearCache() {
	s.client.ClearCache()
}

// GetVersions returns available Minecraft versions for the requested server loader.
// Uses MCJars API v2 as primary source with automatic fallback to official upstream APIs.
func (s *Service) GetVersions(ctx context.Context, serverType model.ServerType) ([]model.VersionEntry, error) {
	if _, supported := mcjarsTypeFor(serverType); supported {
		if vers, err := s.getMCJarsVersions(ctx, serverType); err == nil && len(vers) > 0 {
			return vers, nil
		}
	}

	switch serverType {
	case model.TypeVanilla:
		return s.getVanillaVersions(ctx)
	case model.TypePaperMC:
		return s.getPaperVersions(ctx)
	case model.TypePurpur:
		return s.getPurpurVersions(ctx)
	case model.TypeFabric:
		return s.getFabricVersions(ctx)
	case model.TypeForge:
		return s.getForgeVersions(ctx)
	case model.TypeNeoForge:
		return s.getNeoForgeVersions(ctx)
	case model.TypeFolia, model.TypeSpigot, model.TypeQuilt, model.TypeArclight, model.TypeMohist:
		return s.getMCJarsVersions(ctx, serverType)
	default:
		return nil, fmt.Errorf("tipo de servidor no soportado: %s", serverType)
	}
}

// GetBuilds returns available builds or loaders for a given server type and Minecraft version.
// Uses MCJars API v2 as primary source with automatic fallback to official upstream APIs.
func (s *Service) GetBuilds(ctx context.Context, serverType model.ServerType, mcVersion string) ([]model.BuildEntry, error) {
	if serverType == model.TypeVanilla {
		return []model.BuildEntry{}, nil
	}

	if _, supported := mcjarsTypeFor(serverType); supported {
		if builds, err := s.getMCJarsBuilds(ctx, serverType, mcVersion); err == nil && len(builds) > 0 {
			return builds, nil
		}
	}

	switch serverType {
	case model.TypePaperMC:
		return s.getPaperBuilds(ctx, mcVersion)
	case model.TypePurpur:
		return s.getPurpurBuilds(ctx, mcVersion)
	case model.TypeFabric:
		return s.getFabricBuilds(ctx, mcVersion)
	case model.TypeForge:
		return s.getForgeBuilds(ctx, mcVersion)
	case model.TypeNeoForge:
		return s.getNeoForgeBuilds(ctx, mcVersion)
	case model.TypeFolia, model.TypeSpigot, model.TypeQuilt, model.TypeArclight, model.TypeMohist:
		return s.getMCJarsBuilds(ctx, serverType, mcVersion)
	default:
		return nil, fmt.Errorf("tipo de servidor no soportado: %s", serverType)
	}
}

// InstallServer downloads and configures a complete Minecraft server instance.
func (s *Service) InstallServer(ctx context.Context, req model.CreateServerRequest, onProgress ProgressFn) (model.ServerInstance, error) {
	if strings.TrimSpace(req.Name) == "" {
		return model.ServerInstance{}, errors.New("el nombre del servidor es obligatorio")
	}
	if strings.TrimSpace(req.Dir) == "" {
		return model.ServerInstance{}, errors.New("la carpeta destino es obligatoria")
	}
	if strings.TrimSpace(req.MCVersion) == "" {
		return model.ServerInstance{}, errors.New("seleccione una versión de Minecraft")
	}
	if !req.AcceptEULA {
		return model.ServerInstance{}, errors.New("debe aceptar el EULA de Minecraft para instalar el servidor")
	}

	req.Dir = filepath.Clean(req.Dir)
	if err := os.MkdirAll(req.Dir, 0o755); err != nil {
		return model.ServerInstance{}, fmt.Errorf("no se pudo crear la carpeta del servidor: %w", err)
	}

	if onProgress != nil {
		onProgress(model.DownloadProgress{
			Phase:    "downloading",
			Message:  fmt.Sprintf("Preparando instalación de %s %s...", req.Type, req.MCVersion),
			Progress: 0,
		})
	}

	var (
		res installResult
		err error
	)

	// Primary: unified MCJars API v2 (safe HTTPS + pre-built Forge/NeoForge/Quilt packages)
	if _, supported := mcjarsTypeFor(req.Type); supported {
		res, err = s.installFromMCJars(ctx, req, onProgress)
		if err == nil {
			if req.Type == model.TypeVanilla && req.DownloadCli {
				if safeVer, verr := validateSafeIdent(req.MCVersion); verr == nil {
					if detail, derr := s.getVanillaDetail(ctx, safeVer); derr == nil && detail.Downloads.Client != nil && detail.Downloads.Client.URL != "" && detail.Downloads.Client.SHA1 != "" {
						cliName := fmt.Sprintf("minecraft_client_%s.jar", safeVer)
						if cliPath, perr := safeResolveInDir(req.Dir, cliName); perr == nil {
							cliSum := &ChecksumSpec{Algorithm: "sha1", Expected: detail.Downloads.Client.SHA1}
							_ = s.client.DownloadFile(ctx, detail.Downloads.Client.URL, cliPath, cliName, cliSum, onProgress)
						}
					}
				}
			}
		} else if !errors.Is(err, context.Canceled) {
			// Automatic fallback to official upstream APIs for the 6 core loaders
			switch req.Type {
			case model.TypeVanilla:
				res, err = s.installVanilla(ctx, req, onProgress)
			case model.TypePaperMC:
				res, err = s.installPaper(ctx, req, onProgress)
			case model.TypePurpur:
				res, err = s.installPurpur(ctx, req, onProgress)
			case model.TypeFabric:
				res, err = s.installFabric(ctx, req, onProgress)
			case model.TypeForge:
				res, err = s.installForge(ctx, req, onProgress)
			case model.TypeNeoForge:
				res, err = s.installNeoForge(ctx, req, onProgress)
			}
		}
	} else {
		return model.ServerInstance{}, fmt.Errorf("tipo de servidor no soportado: %s", req.Type)
	}
	if err != nil {
		return model.ServerInstance{}, err
	}

	if onProgress != nil {
		onProgress(model.DownloadProgress{
			Phase:    "configuring",
			Message:  "Generando eula.txt y configuración inicial...",
			Progress: 0.95,
		})
	}

	// Write eula.txt
	eulaContent := fmt.Sprintf("# Aceptado por el usuario desde Minecraft Server Manager (%s)\neula=true\n", time.Now().Format(time.RFC3339))
	if err := os.WriteFile(filepath.Join(req.Dir, "eula.txt"), []byte(eulaContent), 0o644); err != nil {
		return model.ServerInstance{}, fmt.Errorf("no se pudo crear eula.txt: %w", err)
	}

	// Write initial server.properties with chosen port and online-mode
	port := req.Port
	if port <= 0 || port > 65535 {
		port = 25565
	}
	props := map[string]string{
		"server-port": strconv.Itoa(port),
		"online-mode": strconv.FormatBool(req.OnlineMode),
		"motd":        req.Name,
	}
	_ = serverfiles.SaveProperties(req.Dir, props)

	mem := req.MemoryMB
	if mem < 512 {
		mem = 2048
	}
	preset := req.JvmPreset
	if preset == "" {
		switch req.Type {
		case model.TypePaperMC, model.TypePurpur, model.TypeFolia, model.TypeSpigot:
			preset = "aikar"
		default:
			preset = "default"
		}
	}

	inst := model.ServerInstance{
		Name:       strings.TrimSpace(req.Name),
		Icon:       strings.TrimSpace(req.Icon),
		Dir:        req.Dir,
		Type:       req.Type,
		MCVersion:  req.MCVersion,
		Build:      res.Build,
		LaunchMode: res.LaunchMode,
		JarFile:    res.JarFile,
		ArgsFile:   res.ArgsFile,
		Port:       port,
		MemoryMB:   mem,
		JvmPreset:  preset,
		JavaPath:   req.JavaPath,
		CreatedAt:  time.Now().Format(time.RFC3339),
	}

	if onProgress != nil {
		onProgress(model.DownloadProgress{
			Phase:    "done",
			Message:  fmt.Sprintf("Servidor %q instalado correctamente.", inst.Name),
			Progress: 1.0,
		})
	}

	return inst, nil
}

func (s *Service) fetchMavenChecksum(ctx context.Context, artifactURL string) (*ChecksumSpec, error) {
	candidates := []struct {
		alg string
		ext string
		len int
	}{
		{"sha256", ".sha256", 64},
		{"sha1", ".sha1", 40},
	}
	for _, c := range candidates {
		raw, err := s.client.FetchBytes(ctx, artifactURL+c.ext, false)
		if err != nil {
			continue
		}
		fields := strings.Fields(string(raw))
		if len(fields) == 0 {
			continue
		}
		token := strings.TrimSpace(fields[0])
		if len(token) == c.len && hexDigestRe.MatchString(token) {
			return &ChecksumSpec{Algorithm: c.alg, Expected: token}, nil
		}
	}
	return nil, fmt.Errorf("no se pudo obtener el checksum oficial (%s.sha256/.sha1)", filepath.Base(artifactURL))
}

func (s *Service) fetchPurpurBuildMD5(ctx context.Context, mcVersion, build string) (string, error) {
	endpoint := fmt.Sprintf("%s/%s/%s", purpurBaseURL, url.PathEscape(mcVersion), url.PathEscape(build))
	var detail struct {
		MD5 string `json:"md5"`
	}
	if err := s.client.FetchJSON(ctx, endpoint, true, &detail); err != nil {
		return "", err
	}
	md5Hex := strings.TrimSpace(detail.MD5)
	if len(md5Hex) != 32 || !hexDigestRe.MatchString(md5Hex) {
		return "", fmt.Errorf("Purpur %s build %s no devolvió un MD5 válido", mcVersion, build)
	}
	return md5Hex, nil
}

func resolveJavaBinary(mcVersion, preferred string) (string, error) {
	check := java.CheckCompatibility(mcVersion, preferred)
	if check.SelectedPath == "" {
		return "", errors.New("no se encontró Java instalado en el sistema; instale Java para ejecutar el instalador")
	}
	return check.SelectedPath, nil
}

func runServerInstaller(ctx context.Context, javaBin, installerPath, workDir, loaderName string, onProgress ProgressFn) error {
	if onProgress != nil {
		onProgress(model.DownloadProgress{
			Phase:    "installing",
			Message:  fmt.Sprintf("Ejecutando instalador oficial de %s (--installServer)...", loaderName),
			Progress: -1,
		})
	}

	cmd := exec.CommandContext(ctx, javaBin, "-jar", installerPath, "--installServer")
	cmd.Dir = workDir
	configureSilentCmd(cmd)

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	cmd.Stderr = cmd.Stdout

	if err := cmd.Start(); err != nil {
		return fmt.Errorf("no se pudo iniciar el instalador de %s: %w", loaderName, err)
	}

	var tailLines []string
	scanner := bufio.NewScanner(io.LimitReader(stdout, 4*1024*1024))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		tailLines = append(tailLines, line)
		if len(tailLines) > 10 {
			tailLines = tailLines[len(tailLines)-10:]
		}
		if onProgress != nil {
			msg := line
			if len(msg) > 90 {
				msg = msg[:90] + "..."
			}
			onProgress(model.DownloadProgress{
				Phase:    "installing",
				Message:  fmt.Sprintf("Instalando %s: %s", loaderName, msg),
				Progress: -1,
			})
		}
	}

	if err := cmd.Wait(); err != nil {
		if ctx.Err() != nil {
			return context.Canceled
		}
		detail := strings.Join(tailLines, " | ")
		return fmt.Errorf("el instalador de %s falló: %w (%s)", loaderName, err, detail)
	}

	return nil
}
