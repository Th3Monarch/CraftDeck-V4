package downloader

import (
	"context"
	"crypto/md5"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/model"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/safenet"
)

const (
	UserAgent        = "CraftDeck/4.0 (https://github.com/Th3Monarch/CraftDeck-V4)"
	cacheTTL         = 10 * time.Minute
	maxRetries       = 3
	baseRetryWait    = 600 * time.Millisecond
	maxMetadataBytes = 16 * 1024 * 1024   // 16 MB API metadata limit
	maxCacheEntries  = 128                // Bounded metadata cache entries
	maxDownloadBytes = 1024 * 1024 * 1024 // 1 GB download safety cap
	downloadTimeout  = 15 * time.Minute   // Per-attempt download timeout
)

var allowedDownloaderHosts = []string{
	"mcjars.app",
	".mcjars.app",
	"launchermeta.mojang.com",
	"piston-meta.mojang.com",
	"piston-data.mojang.com",
	"launcher.mojang.com",
	"fill.papermc.io",
	"fill-data.papermc.io",
	"api.papermc.io",
	"api.purpurmc.org",
	"meta.fabricmc.net",
	"maven.fabricmc.net",
	"files.minecraftforge.net",
	"maven.minecraftforge.net",
	"maven.neoforged.net",
	"github.com",
	".githubusercontent.com",
}

var (
	safeIdentRe = regexp.MustCompile(`^[A-Za-z0-9._+-]{1,128}$`)
	hexDigestRe = regexp.MustCompile(`^[0-9a-fA-F]+$`)
)

func validateSafeIdent(s string) (string, error) {
	trimmed := strings.TrimSpace(s)
	if trimmed == "" || strings.Contains(trimmed, "..") || !safeIdentRe.MatchString(trimmed) {
		return "", fmt.Errorf("identificador de versión/build inválido: %q", s)
	}
	return trimmed, nil
}

func validateSafeJarName(name string) (string, error) {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" || strings.ContainsAny(trimmed, `/\:`+"\x00") || strings.Contains(trimmed, "..") {
		return "", fmt.Errorf("nombre de archivo JAR inválido: %q", name)
	}
	base := filepath.Base(trimmed)
	if base != trimmed || !strings.HasSuffix(strings.ToLower(base), ".jar") {
		return "", fmt.Errorf("nombre de archivo debe terminar en .jar: %q", name)
	}
	return base, nil
}

func newChecksumHasher(checksum *ChecksumSpec) (hash.Hash, string, error) {
	if checksum == nil {
		return nil, "", errors.New("se requiere un checksum de integridad para verificar la descarga")
	}
	alg := strings.ToLower(strings.TrimSpace(checksum.Algorithm))
	exp := strings.TrimSpace(checksum.Expected)
	if exp == "" || !hexDigestRe.MatchString(exp) {
		return nil, "", fmt.Errorf("checksum esperado vacío o con formato hexadecimal inválido (%s)", checksum.Algorithm)
	}
	switch alg {
	case "sha256":
		if len(exp) != 64 {
			return nil, "", errors.New("checksum SHA-256 debe tener 64 caracteres hexadecimales")
		}
		return sha256.New(), exp, nil
	case "sha512":
		if len(exp) != 128 {
			return nil, "", errors.New("checksum SHA-512 debe tener 128 caracteres hexadecimales")
		}
		return sha512.New(), exp, nil
	case "sha1":
		if len(exp) != 40 {
			return nil, "", errors.New("checksum SHA-1 debe tener 40 caracteres hexadecimales")
		}
		return sha1.New(), exp, nil
	case "md5":
		if len(exp) != 32 {
			return nil, "", errors.New("checksum MD5 debe tener 32 caracteres hexadecimales")
		}
		return md5.New(), exp, nil
	default:
		return nil, "", fmt.Errorf("algoritmo de checksum no soportado: %s", checksum.Algorithm)
	}
}

func isRetryableStatus(code int) bool {
	return code == http.StatusTooManyRequests || code == http.StatusRequestTimeout || code >= 500
}

func sleepWithContext(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// ProgressFn receives live download and installation updates.
type ProgressFn func(model.DownloadProgress)

type cacheEntry struct {
	data      []byte
	expiresAt time.Time
}

// Client wraps HTTP fetching, in-memory TTL caching, and cancellable verified downloads.
type Client struct {
	httpClient *http.Client
	mu         sync.RWMutex
	cache      map[string]cacheEntry
}

// NewClient constructs a Downloader HTTP client with HTTPS/SSRF redirect protection.
func NewClient() *Client {
	return &Client{
		httpClient: &http.Client{
			Timeout:       0, // Per-request timeouts handled via context for large JARs
			Transport:     safenet.NewSafeTransport(30 * time.Second),
			CheckRedirect: safenet.CheckRedirect(allowedDownloaderHosts),
		},
		cache: make(map[string]cacheEntry),
	}
}

// FetchBytes retrieves raw bytes with an optional TTL cache and automatic retries on unstable networks.
func (c *Client) FetchBytes(ctx context.Context, url string, useCache bool) ([]byte, error) {
	if useCache {
		c.mu.RLock()
		entry, ok := c.cache[url]
		c.mu.RUnlock()
		if ok && time.Now().Before(entry.expiresAt) {
			return entry.data, nil
		}
	}

	var lastErr error
	for attempt := 0; attempt < maxRetries; attempt++ {
		if attempt > 0 {
			backoff := baseRetryWait * time.Duration(1<<(attempt-1))
			if err := sleepWithContext(ctx, backoff); err != nil {
				return nil, err
			}
		}

		data, retryable, err := c.fetchBytesOnce(ctx, url)
		if err == nil {
			if useCache {
				c.mu.Lock()
				now := time.Now()
				for k, v := range c.cache {
					if now.After(v.expiresAt) {
						delete(c.cache, k)
					}
				}
				for len(c.cache) >= maxCacheEntries {
					var oldestKey string
					var oldestTime time.Time
					first := true
					for k, v := range c.cache {
						if first || v.expiresAt.Before(oldestTime) {
							oldestKey = k
							oldestTime = v.expiresAt
							first = false
						}
					}
					if oldestKey == "" {
						break
					}
					delete(c.cache, oldestKey)
				}
				c.cache[url] = cacheEntry{
					data:      data,
					expiresAt: now.Add(cacheTTL),
				}
				c.mu.Unlock()
			}
			return data, nil
		}
		lastErr = err
		if !retryable || ctx.Err() != nil {
			break
		}
	}

	return nil, lastErr
}

func (c *Client) fetchBytesOnce(ctx context.Context, url string) ([]byte, bool, error) {
	if _, err := safenet.ValidateHTTPSURL(url, allowedDownloaderHosts); err != nil {
		return nil, false, err
	}
	reqCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, url, nil)
	if err != nil {
		return nil, false, err
	}
	req.Header.Set("User-Agent", UserAgent)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		if errors.Is(err, context.Canceled) {
			return nil, false, context.Canceled
		}
		return nil, true, fmt.Errorf("error de red al consultar %s: %w", url, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, isRetryableStatus(resp.StatusCode), fmt.Errorf("el servidor respondió HTTP %d para %s", resp.StatusCode, url)
	}

	data, err := io.ReadAll(io.LimitReader(resp.Body, maxMetadataBytes+1))
	if err != nil {
		return nil, true, fmt.Errorf("error leyendo respuesta de %s: %w", url, err)
	}
	if len(data) > maxMetadataBytes {
		return nil, false, fmt.Errorf("la respuesta de %s supera el límite de 16 MB", url)
	}
	return data, false, nil
}

// FetchJSON fetches and decodes JSON into target.
func (c *Client) FetchJSON(ctx context.Context, url string, useCache bool, target any) error {
	data, err := c.FetchBytes(ctx, url, useCache)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(data, target); err != nil {
		return fmt.Errorf("respuesta JSON inválida desde %s: %w", url, err)
	}
	return nil
}

// ClearCache flushes cached API metadata.
func (c *Client) ClearCache() {
	c.mu.Lock()
	c.cache = make(map[string]cacheEntry)
	c.mu.Unlock()
}

// ChecksumSpec defines an optional integrity hash to verify while downloading.
type ChecksumSpec struct {
	Algorithm string // "sha256" or "sha1"
	Expected  string
}

// DownloadFile streams url to destPath with progress reporting, cancellation, retries, and MANDATORY fail-closed checksum verification.
func (c *Client) DownloadFile(
	ctx context.Context,
	url string,
	destPath string,
	label string,
	checksum *ChecksumSpec,
	onProgress ProgressFn,
) error {
	if _, _, err := newChecksumHasher(checksum); err != nil {
		return err
	}
	if _, err := safenet.ValidateHTTPSURL(url, allowedDownloaderHosts); err != nil {
		return err
	}
	return c.downloadFileWithMode(ctx, url, destPath, label, checksum, 0, true, onProgress)
}

// DownloadFileUnverifiedSize is used ONLY for upstream endpoints that publish no cryptographic hash (e.g. Fabric launcher/MCJars proxy),
// still enforcing HTTPS host/redirect controls, size cap, timeout, and exact expectedSize when provided.
func (c *Client) DownloadFileUnverifiedSize(
	ctx context.Context,
	url string,
	destPath string,
	label string,
	expectedSize int64,
	onProgress ProgressFn,
) error {
	if _, err := safenet.ValidateHTTPSURL(url, allowedDownloaderHosts); err != nil {
		return err
	}
	return c.downloadFileWithMode(ctx, url, destPath, label, nil, expectedSize, false, onProgress)
}

func (c *Client) downloadFileWithMode(
	ctx context.Context,
	url string,
	destPath string,
	label string,
	checksum *ChecksumSpec,
	expectedSize int64,
	requireChecksum bool,
	onProgress ProgressFn,
) error {
	if err := os.MkdirAll(filepath.Dir(destPath), 0o755); err != nil {
		return fmt.Errorf("no se pudo crear la carpeta destino: %w", err)
	}

	var lastErr error
	for attempt := 0; attempt < maxRetries; attempt++ {
		if attempt > 0 {
			if onProgress != nil {
				onProgress(model.DownloadProgress{
					Phase:    "downloading",
					Message:  fmt.Sprintf("Reintentando descarga de %s (%d/%d)...", label, attempt+1, maxRetries),
					Progress: -1,
				})
			}
			backoff := baseRetryWait * time.Duration(1<<(attempt-1))
			if err := sleepWithContext(ctx, backoff); err != nil {
				return context.Canceled
			}
		}

		retryable, err := c.downloadFileOnce(ctx, url, destPath, label, checksum, expectedSize, requireChecksum, onProgress)
		if err == nil {
			return nil
		}
		lastErr = err
		if !retryable || ctx.Err() != nil {
			break
		}
	}
	return lastErr
}

func (c *Client) downloadFileOnce(
	ctx context.Context,
	url string,
	destPath string,
	label string,
	checksum *ChecksumSpec,
	expectedSize int64,
	requireChecksum bool,
	onProgress ProgressFn,
) (bool, error) {
	if _, err := safenet.ValidateHTTPSURL(url, allowedDownloaderHosts); err != nil {
		return false, err
	}

	var hasher hash.Hash
	var expectedHex string
	if requireChecksum {
		var herr error
		hasher, expectedHex, herr = newChecksumHasher(checksum)
		if herr != nil {
			return false, herr
		}
	}

	dlCtx, cancel := context.WithTimeout(ctx, downloadTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(dlCtx, http.MethodGet, url, nil)
	if err != nil {
		return false, err
	}
	req.Header.Set("User-Agent", UserAgent)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		if errors.Is(err, context.Canceled) {
			return false, context.Canceled
		}
		return true, fmt.Errorf("no se pudo descargar %s: %w", label, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return isRetryableStatus(resp.StatusCode), fmt.Errorf("error HTTP %d descargando %s", resp.StatusCode, label)
	}

	out, err := os.CreateTemp(filepath.Dir(destPath), ".cd-dl-*.part")
	if err != nil {
		return false, fmt.Errorf("error creando archivo temporal: %w", err)
	}
	tmpPath := out.Name()

	cleanup := func() {
		_ = out.Close()
		_ = os.Remove(tmpPath)
	}

	var writer io.Writer = out
	if hasher != nil {
		writer = io.MultiWriter(out, hasher)
	}

	total := resp.ContentLength
	var downloaded int64
	buf := make([]byte, 32*1024)
	started := time.Now()
	lastEmit := time.Time{}

	for {
		if ctx.Err() != nil {
			cleanup()
			return false, context.Canceled
		}
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			if downloaded+int64(n) > maxDownloadBytes {
				cleanup()
				return false, fmt.Errorf("el archivo %s excede el límite máximo permitido (1 GB)", label)
			}
			if _, werr := writer.Write(buf[:n]); werr != nil {
				cleanup()
				return false, fmt.Errorf("error escribiendo %s: %w", label, werr)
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
					Message:    fmt.Sprintf("Descargando %s...", label),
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
			cleanup()
			if ctx.Err() != nil {
				return false, context.Canceled
			}
			return true, fmt.Errorf("error durante la descarga de %s: %w", label, rerr)
		}
	}

	if err := out.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return false, err
	}

	if expectedSize > 0 && downloaded != expectedSize {
		_ = os.Remove(tmpPath)
		return true, fmt.Errorf("el tamaño descargado de %s no coincide (%d != %d bytes)", label, downloaded, expectedSize)
	}

	if requireChecksum {
		if onProgress != nil {
			onProgress(model.DownloadProgress{
				Phase:    "verifying",
				Message:  fmt.Sprintf("Verificando integridad (%s)...", strings.ToUpper(checksum.Algorithm)),
				Progress: 1.0,
			})
		}
		got := hex.EncodeToString(hasher.Sum(nil))
		if !strings.EqualFold(got, expectedHex) {
			_ = os.Remove(tmpPath)
			return true, fmt.Errorf("falló la verificación %s de %s (esperado %s, obtenido %s)", checksum.Algorithm, label, expectedHex, got)
		}
	}

	// Replace destination atomically on Windows (remove existing first if present)
	_ = os.Remove(destPath)
	if err := os.Rename(tmpPath, destPath); err != nil {
		_ = os.Remove(tmpPath)
		return false, fmt.Errorf("no se pudo mover el archivo descargado: %w", err)
	}

	return false, nil
}
