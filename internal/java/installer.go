package java

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/model"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/paths"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/safenet"
)

const (
	adoptiumUserAgent    = "CraftDeck/4.0 (https://github.com/Th3Monarch/CraftDeck-V4)"
	maxAdoptiumMetaBytes = 4 * 1024 * 1024         // 4 MB API JSON cap
	maxJREDownloadBytes  = 512 * 1024 * 1024       // 512 MB portable JRE archive cap
	maxJREZipEntries     = 20000                   // Max entries inside JRE ZIP
	maxJREExtractBytes   = 1536 * 1024 * 1024      // 1.5 GB total extracted JRE cap
	jreDownloadTimeout   = 15 * time.Minute
)

var (
	adoptiumAllowedHosts = []string{
		"api.adoptium.net",
		"github.com",
		"objects.githubusercontent.com",
		"release-assets.githubusercontent.com",
		".githubusercontent.com",
	}
	jreHex64Re = regexp.MustCompile(`^[0-9a-fA-F]{64}$`)
)

type adoptiumAsset struct {
	Binary struct {
		Package struct {
			Name     string `json:"name"`
			Link     string `json:"link"`
			Checksum string `json:"checksum"`
			Size     int64  `json:"size"`
		} `json:"package"`
	} `json:"binary"`
	Version struct {
		Semver string `json:"semver"`
	} `json:"version"`
}

// ManagedRuntimesDir returns the platform config path for managed portable JRE runtimes.
func ManagedRuntimesDir() (string, error) {
	dir, err := paths.AppConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "runtimes"), nil
}

// ProgressCallback receives progress updates during portable JRE installation.
type ProgressCallback func(model.DownloadProgress)

// InstallPortableJRE downloads and extracts an Eclipse Temurin JRE from Adoptium API v3
// into %APPDATA%/MinecraftServerManager/runtimes/temurin-<major> without admin privileges.
func InstallPortableJRE(ctx context.Context, major int, onProgress ProgressCallback) (model.JavaInstallation, error) {
	if major != 8 && major != 17 && major != 21 && major != 25 {
		return model.JavaInstallation{}, fmt.Errorf("versión de Java portable no soportada: %d (usa 8, 17, 21 o 25)", major)
	}

	runtimesRoot, err := ManagedRuntimesDir()
	if err != nil {
		return model.JavaInstallation{}, err
	}
	return installPortableJREInto(ctx, major, runtimesRoot, "", onProgress)
}

func installPortableJREInto(ctx context.Context, major int, runtimesRoot, customAPIURL string, onProgress ProgressCallback) (model.JavaInstallation, error) {
	if onProgress != nil {
		onProgress(model.DownloadProgress{
			Phase:    "downloading",
			Message:  fmt.Sprintf("Consultando Adoptium Temurin JRE %d...", major),
			Progress: 0,
		})
	}

	apiURL := customAPIURL
	if apiURL == "" {
		osName := "windows"
		if runtime.GOOS == "linux" {
			osName = "linux"
		} else if runtime.GOOS == "darwin" {
			osName = "mac"
		}
		arch := "x64"
		if runtime.GOARCH == "arm64" {
			arch = "aarch64"
		}
		apiURL = fmt.Sprintf("https://api.adoptium.net/v3/assets/latest/%d/hotspot?os=%s&architecture=%s&image_type=jre", major, osName, arch)
	}

	httpClient := &http.Client{
		Transport:     safenet.NewSafeTransport(30 * time.Second),
		CheckRedirect: safenet.CheckRedirect(adoptiumAllowedHosts),
	}

	reqCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, apiURL, nil)
	if err != nil {
		return model.JavaInstallation{}, err
	}
	req.Header.Set("User-Agent", adoptiumUserAgent)

	resp, err := httpClient.Do(req)
	if err != nil {
		return model.JavaInstallation{}, fmt.Errorf("error consultando Adoptium API: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return model.JavaInstallation{}, fmt.Errorf("Adoptium API respondió HTTP %d", resp.StatusCode)
	}

	metaBytes, err := io.ReadAll(io.LimitReader(resp.Body, maxAdoptiumMetaBytes+1))
	if err != nil {
		return model.JavaInstallation{}, fmt.Errorf("error leyendo respuesta de Adoptium API: %w", err)
	}
	if len(metaBytes) > maxAdoptiumMetaBytes {
		return model.JavaInstallation{}, errors.New("la respuesta de Adoptium API excede el tamaño máximo permitido")
	}

	var assets []adoptiumAsset
	if err := json.Unmarshal(metaBytes, &assets); err != nil {
		return model.JavaInstallation{}, fmt.Errorf("respuesta Adoptium inválida: %w", err)
	}
	if len(assets) == 0 || assets[0].Binary.Package.Link == "" {
		return model.JavaInstallation{}, fmt.Errorf("no se encontró paquete JRE %d para tu sistema", major)
	}

	pkg := assets[0].Binary.Package
	if _, err := safenet.ValidateHTTPSURL(pkg.Link, adoptiumAllowedHosts); err != nil {
		return model.JavaInstallation{}, fmt.Errorf("URL de descarga Adoptium no autorizada: %w", err)
	}
	if !jreHex64Re.MatchString(strings.TrimSpace(pkg.Checksum)) {
		return model.JavaInstallation{}, fmt.Errorf("Adoptium API no incluyó un checksum SHA-256 válido para Java %d", major)
	}
	if err := os.MkdirAll(runtimesRoot, 0o755); err != nil {
		return model.JavaInstallation{}, err
	}

	lowerLink := strings.ToLower(strings.TrimSpace(pkg.Link))
	isTarGz := strings.HasSuffix(lowerLink, ".tar.gz") || strings.HasSuffix(lowerLink, ".tgz")
	tmpPattern := fmt.Sprintf(".temurin-%d-*.zip.part", major)
	if isTarGz {
		tmpPattern = fmt.Sprintf(".temurin-%d-*.tar.gz.part", major)
	}

	archiveFile, err := os.CreateTemp(runtimesRoot, tmpPattern)
	if err != nil {
		return model.JavaInstallation{}, err
	}
	archivePath := archiveFile.Name()
	_ = archiveFile.Close()
	defer os.Remove(archivePath)

	if err := downloadAndVerifySHA256(ctx, httpClient, pkg.Link, archivePath, pkg.Checksum, major, onProgress); err != nil {
		return model.JavaInstallation{}, err
	}

	targetDir := filepath.Join(runtimesRoot, fmt.Sprintf("temurin-%d", major))
	_ = os.RemoveAll(targetDir)
	if err := os.MkdirAll(targetDir, 0o755); err != nil {
		return model.JavaInstallation{}, err
	}

	if onProgress != nil {
		onProgress(model.DownloadProgress{
			Phase:    "installing",
			Message:  fmt.Sprintf("Extrayendo Java %d portable...", major),
			Progress: -1,
		})
	}

	var extractErr error
	if isTarGz {
		extractErr = extractTarGzSafe(archivePath, targetDir)
	} else {
		extractErr = extractZipSafe(archivePath, targetDir)
	}
	if extractErr != nil {
		_ = os.RemoveAll(targetDir)
		return model.JavaInstallation{}, extractErr
	}

	javaBin := findJavaBinaryInDir(targetDir)
	if javaBin == "" {
		return model.JavaInstallation{}, errors.New("se extrajo el paquete pero no se encontró el binario de Java en bin/")
	}

	inst, ok := ProbeBinary(javaBin)
	if !ok {
		inst = model.JavaInstallation{
			Path:         javaBin,
			Version:      assets[0].Version.Semver,
			MajorVersion: major,
			Vendor:       "Eclipse Temurin (Portable)",
		}
	}
	inst.IsManaged = true

	if onProgress != nil {
		onProgress(model.DownloadProgress{
			Phase:    "done",
			Message:  fmt.Sprintf("Java %d portable instalado correctamente.", inst.MajorVersion),
			Progress: 1.0,
		})
	}

	return inst, nil
}

// RemovePortableJRE deletes a managed portable JRE directory.
func RemovePortableJRE(major int) error {
	root, err := ManagedRuntimesDir()
	if err != nil {
		return err
	}
	target := filepath.Join(root, fmt.Sprintf("temurin-%d", major))
	if _, err := os.Stat(target); err != nil {
		return errors.New("ese runtime portable no está instalado")
	}
	return os.RemoveAll(target)
}

func downloadAndVerifySHA256(ctx context.Context, client *http.Client, url, destPath, expectedSHA256 string, major int, onProgress ProgressCallback) error {
	expected := strings.TrimSpace(expectedSHA256)
	if !jreHex64Re.MatchString(expected) {
		return fmt.Errorf("se requiere un checksum SHA-256 válido para instalar Java %d", major)
	}
	if _, err := safenet.ValidateHTTPSURL(url, adoptiumAllowedHosts); err != nil {
		return fmt.Errorf("URL de descarga de Java %d bloqueada: %w", major, err)
	}

	dlCtx, cancel := context.WithTimeout(ctx, jreDownloadTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(dlCtx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", adoptiumUserAgent)

	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("error descargando Java %d: %w", major, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("error HTTP %d descargando Java %d", resp.StatusCode, major)
	}

	out, err := os.Create(destPath)
	if err != nil {
		return err
	}
	defer out.Close()

	hasher := sha256.New()
	writer := io.MultiWriter(out, hasher)
	total := resp.ContentLength
	var downloaded int64
	buf := make([]byte, 32*1024)
	started := time.Now()
	lastEmit := time.Time{}

	for {
		if ctx.Err() != nil {
			return context.Canceled
		}
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			if downloaded+int64(n) > maxJREDownloadBytes {
				return fmt.Errorf("el paquete de Java %d supera el límite máximo permitido (512 MB)", major)
			}
			if _, werr := writer.Write(buf[:n]); werr != nil {
				return werr
			}
			downloaded += int64(n)
			now := time.Now()
			if onProgress != nil && (now.Sub(lastEmit) >= 120*time.Millisecond || rerr == io.EOF) {
				lastEmit = now
				elapsed := now.Sub(started).Seconds()
				speed := 0.0
				if elapsed > 0.05 {
					speed = float64(downloaded) / elapsed
				}
				prog := -1.0
				if total > 0 {
					prog = float64(downloaded) / float64(total)
					if prog > 1 {
						prog = 1
					}
				}
				onProgress(model.DownloadProgress{
					Phase:      "downloading",
					Message:    fmt.Sprintf("Descargando Java %d (Eclipse Temurin)...", major),
					Progress:   prog,
					Downloaded: downloaded,
					Total:      total,
					SpeedBps:   speed,
				})
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			return rerr
		}
	}

	if onProgress != nil {
		onProgress(model.DownloadProgress{
			Phase:    "verifying",
			Message:  "Verificando integridad SHA-256...",
			Progress: 1.0,
		})
	}
	got := hex.EncodeToString(hasher.Sum(nil))
	if !strings.EqualFold(got, expected) {
		return fmt.Errorf("checksum SHA-256 inválido para Java %d", major)
	}
	return nil
}

func sameJREPath(base, target string) bool {
	sep := string(os.PathSeparator)
	if runtime.GOOS == "windows" {
		return strings.EqualFold(target, base) || strings.HasPrefix(strings.ToLower(target), strings.ToLower(base)+sep)
	}
	return target == base || strings.HasPrefix(target, base+sep)
}

// extractZipSafe extracts a ZIP into destDir with strict Zip-Slip, symlink, and zip-bomb protection.
func extractZipSafe(zipPath, destDir string) error {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return err
	}
	defer zr.Close()

	if len(zr.File) > maxJREZipEntries {
		return errors.New("el paquete ZIP de Java contiene demasiados archivos")
	}

	absDest, err := filepath.Abs(destDir)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(absDest, 0o755); err != nil {
		return err
	}
	realDest, err := filepath.EvalSymlinks(absDest)
	if err != nil {
		return err
	}

	var totalExtracted int64
	for _, f := range zr.File {
		if f.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("enlace simbólico bloqueado en ZIP de Java: %s", f.Name)
		}
		if strings.Contains(f.Name, "..") || strings.Contains(f.Name, ":") || strings.Contains(f.Name, "\x00") {
			return fmt.Errorf("ruta insegura en ZIP (Zip Slip bloqueado): %s", f.Name)
		}
		target := filepath.Join(realDest, filepath.FromSlash(f.Name))
		cleanTarget, err := filepath.Abs(target)
		if err != nil || !sameJREPath(realDest, cleanTarget) {
			return fmt.Errorf("ruta fuera de destino bloqueada: %s", f.Name)
		}
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(cleanTarget, 0o755); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(cleanTarget), 0o755); err != nil {
			return err
		}
		remaining := maxJREExtractBytes - totalExtracted
		if remaining <= 0 {
			return errors.New("el paquete ZIP de Java supera el tamaño máximo permitido al extraer")
		}
		src, err := f.Open()
		if err != nil {
			return err
		}
		dst, err := os.OpenFile(cleanTarget, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, f.Mode())
		if err != nil {
			_ = src.Close()
			return err
		}
		n, copyErr := io.Copy(dst, io.LimitReader(src, remaining+1))
		_ = src.Close()
		closeErr := dst.Close()
		if copyErr != nil {
			return copyErr
		}
		if closeErr != nil {
			return closeErr
		}
		totalExtracted += n
		if totalExtracted > maxJREExtractBytes {
			return errors.New("el paquete ZIP de Java supera el tamaño máximo permitido al extraer")
		}
	}
	return nil
}

// extractTarGzSafe extracts a .tar.gz archive into destDir with strict Tar-Slip, symlink, size, and mode protection.
func extractTarGzSafe(archivePath, destDir string) error {
	f, err := os.Open(archivePath)
	if err != nil {
		return err
	}
	defer f.Close()

	gzr, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer gzr.Close()

	tr := tar.NewReader(gzr)

	absDest, err := filepath.Abs(destDir)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(absDest, 0o755); err != nil {
		return err
	}
	realDest, err := filepath.EvalSymlinks(absDest)
	if err != nil {
		return err
	}

	var entries int
	var totalExtracted int64
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		entries++
		if entries > maxJREZipEntries {
			return errors.New("el paquete tar.gz de Java contiene demasiados archivos")
		}

		name := filepath.ToSlash(hdr.Name)
		if name == "" || name == "." || name == "./" {
			continue
		}
		if strings.HasPrefix(name, "/") || strings.Contains(name, "\x00") || strings.Contains(name, ":") {
			return fmt.Errorf("ruta insegura en tar.gz (Tar Slip bloqueado): %s", hdr.Name)
		}
		cleanedRel := filepath.Clean(filepath.FromSlash(name))
		if cleanedRel == "." {
			continue
		}
		if cleanedRel == ".." || strings.HasPrefix(cleanedRel, ".."+string(os.PathSeparator)) {
			return fmt.Errorf("ruta insegura en tar.gz (Tar Slip bloqueado): %s", hdr.Name)
		}

		target := filepath.Join(realDest, cleanedRel)
		cleanTarget, err := filepath.Abs(target)
		if err != nil || !sameJREPath(realDest, cleanTarget) {
			return fmt.Errorf("ruta fuera de destino bloqueada: %s", hdr.Name)
		}

		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(cleanTarget, 0o755); err != nil {
				return err
			}
		case tar.TypeReg, tar.TypeRegA:
			if err := os.MkdirAll(filepath.Dir(cleanTarget), 0o755); err != nil {
				return err
			}
			remaining := maxJREExtractBytes - totalExtracted
			if remaining <= 0 {
				return errors.New("el paquete tar.gz de Java supera el tamaño máximo permitido al extraer")
			}
			mode := hdr.FileInfo().Mode().Perm()
			if mode == 0 {
				mode = 0o644
			}
			if runtime.GOOS != "windows" && (strings.Contains(filepath.ToSlash(cleanedRel), "/bin/") || filepath.Base(cleanedRel) == "jspawnhelper") {
				mode |= 0o755
			}
			dst, err := os.OpenFile(cleanTarget, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
			if err != nil {
				return err
			}
			n, copyErr := io.Copy(dst, io.LimitReader(tr, remaining+1))
			closeErr := dst.Close()
			if copyErr != nil {
				return copyErr
			}
			if closeErr != nil {
				return closeErr
			}
			totalExtracted += n
			if totalExtracted > maxJREExtractBytes {
				return errors.New("el paquete tar.gz de Java supera el tamaño máximo permitido al extraer")
			}
		case tar.TypeSymlink:
			linkName := hdr.Linkname
			if linkName == "" || filepath.IsAbs(linkName) || strings.Contains(linkName, "\x00") {
				return fmt.Errorf("enlace simbólico inseguro bloqueado en tar.gz: %s -> %s", hdr.Name, linkName)
			}
			linkTarget := filepath.Clean(filepath.Join(filepath.Dir(cleanTarget), filepath.FromSlash(linkName)))
			if !sameJREPath(realDest, linkTarget) {
				return fmt.Errorf("enlace simbólico fuera de destino bloqueado en tar.gz: %s -> %s", hdr.Name, linkName)
			}
			if err := os.MkdirAll(filepath.Dir(cleanTarget), 0o755); err != nil {
				return err
			}
			_ = os.Remove(cleanTarget)
			if err := os.Symlink(linkName, cleanTarget); err != nil {
				return err
			}
		}
	}
	return nil
}

func findJavaBinaryInDir(root string) string {
	exeName := "java"
	if runtime.GOOS == "windows" {
		exeName = "java.exe"
	}
	var found string
	_ = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil || found != "" {
			return nil
		}
		if !d.IsDir() && strings.EqualFold(d.Name(), exeName) && strings.EqualFold(filepath.Base(filepath.Dir(path)), "bin") {
			found = path
			return filepath.SkipAll
		}
		return nil
	})
	return found
}
