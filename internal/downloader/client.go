package downloader

import (
	"context"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"minecraft-server-manager/internal/model"
)

const (
	UserAgent     = "CraftDeck/4.0 (https://github.com/Th3Monarch/CraftDeck-V4)"
	cacheTTL      = 10 * time.Minute
	maxRetries    = 3
	baseRetryWait = 600 * time.Millisecond
)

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

// NewClient constructs a Downloader HTTP client.
func NewClient() *Client {
	return &Client{
		httpClient: &http.Client{
			Timeout: 0, // Per-request timeouts handled via context for large JARs
			Transport: &http.Transport{
				ResponseHeaderTimeout: 30 * time.Second,
				IdleConnTimeout:       60 * time.Second,
			},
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

	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, true, fmt.Errorf("error leyendo respuesta de %s: %w", url, err)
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

// DownloadFile streams url to destPath with progress reporting, cancellation, retries, and optional checksum verification.
func (c *Client) DownloadFile(
	ctx context.Context,
	url string,
	destPath string,
	label string,
	checksum *ChecksumSpec,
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

		retryable, err := c.downloadFileOnce(ctx, url, destPath, label, checksum, onProgress)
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
	onProgress ProgressFn,
) (bool, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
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

	tmpPath := destPath + ".part"
	out, err := os.Create(tmpPath)
	if err != nil {
		return false, fmt.Errorf("error creando archivo temporal: %w", err)
	}

	cleanup := func() {
		_ = out.Close()
		_ = os.Remove(tmpPath)
	}

	var hasher hash.Hash
	var writer io.Writer = out
	if checksum != nil && checksum.Expected != "" {
		switch strings.ToLower(checksum.Algorithm) {
		case "sha256":
			hasher = sha256.New()
		case "sha1":
			hasher = sha1.New()
		}
		if hasher != nil {
			writer = io.MultiWriter(out, hasher)
		}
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

	if hasher != nil && checksum != nil && checksum.Expected != "" {
		if onProgress != nil {
			onProgress(model.DownloadProgress{
				Phase:    "verifying",
				Message:  fmt.Sprintf("Verificando integridad (%s)...", strings.ToUpper(checksum.Algorithm)),
				Progress: 1.0,
			})
		}
		got := hex.EncodeToString(hasher.Sum(nil))
		if !strings.EqualFold(got, checksum.Expected) {
			_ = os.Remove(tmpPath)
			return true, fmt.Errorf("falló la verificación %s de %s (esperado %s, obtenido %s)", checksum.Algorithm, label, checksum.Expected, got)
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
