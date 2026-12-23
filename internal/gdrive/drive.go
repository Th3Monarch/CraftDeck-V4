// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Manuel Guia (Th3Monarch) <craftdeckv4@gmail.com>

package gdrive

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/model"
)

const (
	uploadChunkSize       = 16 * 1024 * 1024 // 16 MiB (multiple of 256 KiB for Google Drive resumable upload)
	defaultRetryBaseDelay = 800 * time.Millisecond
	maxTransferAttempts   = 5
	maxTotalResumeRetries = 20
	driveMimeType         = "application/octet-stream"
	folderMimeType        = "application/vnd.google-apps.folder"
)

func (s *Service) retryDelay(attempt int) time.Duration {
	base := s.retryBaseDelay
	if base <= 0 {
		base = defaultRetryBaseDelay
	}
	if attempt < 0 {
		attempt = 0
	}
	mult := 1 << attempt
	if mult > 8 {
		mult = 8
	}
	return base * time.Duration(mult)
}

func contextSleep(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func (s *Service) invalidateAccessToken() {
	s.mu.Lock()
	s.accessToken = ""
	s.expiresAt = time.Time{}
	s.mu.Unlock()
}

// parseDriveRangeLastByte parses a Google Drive Range header like "bytes=0-12345" and returns 12345.
func parseDriveRangeLastByte(header string) (int64, bool) {
	h := strings.TrimSpace(header)
	if !strings.HasPrefix(strings.ToLower(h), "bytes=") {
		return 0, false
	}
	spec := strings.TrimSpace(h[len("bytes="):])
	if idx := strings.IndexByte(spec, ','); idx >= 0 {
		spec = strings.TrimSpace(spec[:idx])
	}
	_, endStr, ok := strings.Cut(spec, "-")
	if !ok || strings.TrimSpace(endStr) == "" {
		return 0, false
	}
	lastByte, err := strconv.ParseInt(strings.TrimSpace(endStr), 10, 64)
	if err != nil || lastByte < 0 {
		return 0, false
	}
	return lastByte, true
}

// parseContentRangeTotal parses total size from a Content-Range header like "bytes 0-123/456".
func parseContentRangeTotal(header string) (int64, bool) {
	h := strings.TrimSpace(header)
	_, totalStr, ok := strings.Cut(h, "/")
	if !ok {
		return 0, false
	}
	totalStr = strings.TrimSpace(totalStr)
	if totalStr == "" || totalStr == "*" {
		return 0, false
	}
	total, err := strconv.ParseInt(totalStr, 10, 64)
	if err != nil || total < 0 {
		return 0, false
	}
	return total, true
}

// queryUploadOffset asks Google Drive for the exact byte offset already committed in a resumable session.
func (s *Service) queryUploadOffset(ctx context.Context, sessionURL string, totalSize int64) (int64, *model.DrivePackageFile, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, sessionURL, nil)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Content-Length", "0")
	req.Header.Set("Content-Range", fmt.Sprintf("bytes */%d", totalSize))
	resp, err := s.httpClient.Do(req)
	if err != nil {
		return 0, nil, err
	}
	if resp.StatusCode == http.StatusPermanentRedirect || resp.StatusCode == 308 {
		rng := resp.Header.Get("Range")
		_ = resp.Body.Close()
		if lastByte, ok := parseDriveRangeLastByte(rng); ok {
			next := lastByte + 1
			if next > totalSize {
				next = totalSize
			}
			return next, nil, nil
		}
		return 0, nil, nil
	}
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		var df driveFileJSON
		jerr := json.NewDecoder(io.LimitReader(resp.Body, 64*1024)).Decode(&df)
		_ = resp.Body.Close()
		if jerr != nil {
			return 0, nil, jerr
		}
		conv := df.toModel()
		return totalSize, &conv, nil
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
	_ = resp.Body.Close()
	return 0, nil, fmt.Errorf("error consultando progreso de subida (HTTP %d): %s", resp.StatusCode, strings.TrimSpace(string(body)))
}

// TransferProgressFn receives byte-level upload/download progress.
type TransferProgressFn func(bytesDone, totalBytes int64, speedBps float64)

func (s *Service) ensureFolder(ctx context.Context, accessToken string) (string, error) {
	s.mu.Lock()
	cached := s.folderID
	s.mu.Unlock()
	if cached != "" {
		return cached, nil
	}

	q := fmt.Sprintf("name = '%s' and mimeType = '%s' and trashed = false", FolderName, folderMimeType)
	endpoint := s.driveAPIURL + "/files?q=" + url.QueryEscape(q) + "&fields=files(id,name)&pageSize=5"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	resp, err := s.httpClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusOK {
		var list struct {
			Files []struct {
				ID   string `json:"id"`
				Name string `json:"name"`
			} `json:"files"`
		}
		if err := json.NewDecoder(io.LimitReader(resp.Body, 32*1024)).Decode(&list); err == nil && len(list.Files) > 0 {
			s.mu.Lock()
			s.folderID = list.Files[0].ID
			s.mu.Unlock()
			return list.Files[0].ID, nil
		}
	}

	// Create folder if not found.
	meta := map[string]any{
		"name":     FolderName,
		"mimeType": folderMimeType,
	}
	raw, err := json.Marshal(meta)
	if err != nil {
		return "", err
	}
	cReq, err := http.NewRequestWithContext(ctx, http.MethodPost, s.driveAPIURL+"/files?fields=id", bytes.NewReader(raw))
	if err != nil {
		return "", err
	}
	cReq.Header.Set("Authorization", "Bearer "+accessToken)
	cReq.Header.Set("Content-Type", "application/json; charset=UTF-8")

	cResp, err := s.httpClient.Do(cReq)
	if err != nil {
		return "", err
	}
	defer cResp.Body.Close()
	if cResp.StatusCode < 200 || cResp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(cResp.Body, 4096))
		return "", fmt.Errorf("no se pudo crear la carpeta %q en Google Drive (HTTP %d): %s", FolderName, cResp.StatusCode, strings.TrimSpace(string(body)))
	}
	var created struct {
		ID string `json:"id"`
	}
	if err := json.NewDecoder(io.LimitReader(cResp.Body, 16*1024)).Decode(&created); err != nil || created.ID == "" {
		return "", errors.New("respuesta inválida creando carpeta en Google Drive")
	}
	s.mu.Lock()
	s.folderID = created.ID
	s.mu.Unlock()
	return created.ID, nil
}

// UploadPackage uploads a .craftdeck archive to the user's Google Drive using the Resumable Upload API.
func (s *Service) UploadPackage(ctx context.Context, filePath string, manifest model.CraftDeckManifest, onProgress TransferProgressFn) (model.DrivePackageFile, error) {
	accessToken, err := s.GetAccessToken(ctx)
	if err != nil {
		return model.DrivePackageFile{}, err
	}
	folderID, err := s.ensureFolder(ctx, accessToken)
	if err != nil {
		return model.DrivePackageFile{}, err
	}
	fi, err := os.Stat(filePath)
	if err != nil {
		return model.DrivePackageFile{}, err
	}
	totalSize := fi.Size()
	fileName := filepath.Base(filePath)

	meta := map[string]any{
		"name":    fileName,
		"parents": []string{folderID},
		"appProperties": map[string]string{
			"craftdeck_server_name":    truncateStr(manifest.Name, 100),
			"craftdeck_server_type":    string(manifest.ServerType),
			"craftdeck_mc_version":     truncateStr(manifest.MCVersion, 32),
			"craftdeck_include_engine": strconv.FormatBool(manifest.Options.IncludeEngine),
			"craftdeck_app_version":    truncateStr(manifest.AppVersion, 32),
		},
	}
	metaRaw, err := json.Marshal(meta)
	if err != nil {
		return model.DrivePackageFile{}, err
	}

	initURL := s.uploadURL + "?uploadType=resumable&fields=id,name,size,modifiedTime,webViewLink,appProperties"
	initReq, err := http.NewRequestWithContext(ctx, http.MethodPost, initURL, bytes.NewReader(metaRaw))
	if err != nil {
		return model.DrivePackageFile{}, err
	}
	initReq.Header.Set("Authorization", "Bearer "+accessToken)
	initReq.Header.Set("Content-Type", "application/json; charset=UTF-8")
	initReq.Header.Set("X-Upload-Content-Type", driveMimeType)
	initReq.Header.Set("X-Upload-Content-Length", strconv.FormatInt(totalSize, 10))

	initResp, err := s.httpClient.Do(initReq)
	if err != nil {
		return model.DrivePackageFile{}, err
	}
	_ = initResp.Body.Close()
	if initResp.StatusCode < 200 || initResp.StatusCode >= 300 {
		return model.DrivePackageFile{}, fmt.Errorf("no se pudo iniciar la subida a Google Drive (HTTP %d)", initResp.StatusCode)
	}
	sessionURL := strings.TrimSpace(initResp.Header.Get("Location"))
	if sessionURL == "" {
		return model.DrivePackageFile{}, errors.New("Google Drive no devolvió la URL de subida resumible")
	}

	f, err := os.Open(filePath)
	if err != nil {
		return model.DrivePackageFile{}, err
	}
	defer f.Close()

	chunkSize := int64(uploadChunkSize)
	if totalSize > 0 && totalSize < chunkSize {
		chunkSize = totalSize
	}
	buf := make([]byte, chunkSize)
	var offset int64
	startTime := time.Now()

	for offset < totalSize || totalSize == 0 {
		if ctx.Err() != nil {
			return model.DrivePackageFile{}, ctx.Err()
		}
		toRead := chunkSize
		if totalSize-offset < toRead {
			toRead = totalSize - offset
		}
		chunk := buf[:toRead]
		if toRead > 0 {
			if _, err := f.Seek(offset, io.SeekStart); err != nil {
				return model.DrivePackageFile{}, err
			}
			if _, err := io.ReadFull(f, chunk); err != nil {
				return model.DrivePackageFile{}, err
			}
		}

		var uploaded *model.DrivePackageFile
		var lastErr error
		nextOffset := offset + toRead
		syncedOffset := false

		for attempt := 0; attempt < maxTransferAttempts; attempt++ {
			if ctx.Err() != nil {
				return model.DrivePackageFile{}, ctx.Err()
			}
			end := offset + toRead - 1
			if toRead == 0 {
				end = 0
			}
			putReq, err := http.NewRequestWithContext(ctx, http.MethodPut, sessionURL, bytes.NewReader(chunk))
			if err != nil {
				return model.DrivePackageFile{}, err
			}
			putReq.Header.Set("Content-Type", driveMimeType)
			putReq.Header.Set("Content-Length", strconv.FormatInt(toRead, 10))
			if totalSize > 0 {
				putReq.Header.Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", offset, end, totalSize))
			} else {
				putReq.Header.Set("Content-Range", "bytes */0")
			}

			putResp, perr := s.httpClient.Do(putReq)
			if perr != nil {
				lastErr = perr
				if attempt+1 < maxTransferAttempts {
					if serr := contextSleep(ctx, s.retryDelay(attempt)); serr != nil {
						return model.DrivePackageFile{}, serr
					}
					if qOffset, finished, qerr := s.queryUploadOffset(ctx, sessionURL, totalSize); qerr == nil {
						if finished != nil {
							if onProgress != nil {
								elapsed := time.Since(startTime).Seconds()
								spd := 0.0
								if elapsed > 0.05 {
									spd = float64(totalSize) / elapsed
								}
								onProgress(totalSize, totalSize, spd)
							}
							return *finished, nil
						}
						if qOffset != offset {
							nextOffset = qOffset
							syncedOffset = true
							lastErr = nil
							break
						}
					}
				}
				continue
			}

			if putResp.StatusCode == http.StatusPermanentRedirect || putResp.StatusCode == 308 {
				rng := putResp.Header.Get("Range")
				_ = putResp.Body.Close()
				if lastByte, ok := parseDriveRangeLastByte(rng); ok {
					confirmed := lastByte + 1
					if confirmed > totalSize {
						confirmed = totalSize
					}
					nextOffset = confirmed
				}
				lastErr = nil
				break
			}
			if putResp.StatusCode >= 200 && putResp.StatusCode < 300 {
				var df driveFileJSON
				jerr := json.NewDecoder(io.LimitReader(putResp.Body, 64*1024)).Decode(&df)
				_ = putResp.Body.Close()
				if jerr != nil {
					return model.DrivePackageFile{}, jerr
				}
				conv := df.toModel()
				uploaded = &conv
				nextOffset = totalSize
				lastErr = nil
				break
			}
			body, _ := io.ReadAll(io.LimitReader(putResp.Body, 2048))
			_ = putResp.Body.Close()
			if putResp.StatusCode == http.StatusRequestTimeout || putResp.StatusCode == http.StatusTooManyRequests || putResp.StatusCode >= 500 {
				lastErr = fmt.Errorf("error temporal de Google Drive (HTTP %d): %s", putResp.StatusCode, strings.TrimSpace(string(body)))
				if attempt+1 < maxTransferAttempts {
					if serr := contextSleep(ctx, s.retryDelay(attempt)); serr != nil {
						return model.DrivePackageFile{}, serr
					}
					if qOffset, finished, qerr := s.queryUploadOffset(ctx, sessionURL, totalSize); qerr == nil {
						if finished != nil {
							if onProgress != nil {
								elapsed := time.Since(startTime).Seconds()
								spd := 0.0
								if elapsed > 0.05 {
									spd = float64(totalSize) / elapsed
								}
								onProgress(totalSize, totalSize, spd)
							}
							return *finished, nil
						}
						if qOffset != offset {
							nextOffset = qOffset
							syncedOffset = true
							lastErr = nil
							break
						}
					}
				}
				continue
			}
			return model.DrivePackageFile{}, fmt.Errorf("Google Drive rechazó la subida (HTTP %d): %s", putResp.StatusCode, strings.TrimSpace(string(body)))
		}
		if lastErr != nil {
			return model.DrivePackageFile{}, lastErr
		}

		offset = nextOffset
		if onProgress != nil && (!syncedOffset || offset > 0) {
			elapsed := time.Since(startTime).Seconds()
			spd := 0.0
			if elapsed > 0.05 {
				spd = float64(offset) / elapsed
			}
			onProgress(offset, totalSize, spd)
		}
		if uploaded != nil {
			return *uploaded, nil
		}
		if totalSize == 0 {
			break
		}
	}

	return model.DrivePackageFile{}, errors.New("subida finalizada sin confirmación de Google Drive")
}

type driveFileJSON struct {
	ID            string            `json:"id"`
	Name          string            `json:"name"`
	Size          string            `json:"size"`
	ModifiedTime  string            `json:"modifiedTime"`
	WebViewLink   string            `json:"webViewLink"`
	AppProperties map[string]string `json:"appProperties"`
}

func (d driveFileJSON) toModel() model.DrivePackageFile {
	sz, _ := strconv.ParseInt(d.Size, 10, 64)
	incEngine := true
	if raw, ok := d.AppProperties["craftdeck_include_engine"]; ok {
		incEngine = raw == "true"
	}
	return model.DrivePackageFile{
		ID:            d.ID,
		Name:          d.Name,
		SizeBytes:     sz,
		ModifiedAt:    d.ModifiedTime,
		WebViewLink:   d.WebViewLink,
		ServerName:    d.AppProperties["craftdeck_server_name"],
		ServerType:    d.AppProperties["craftdeck_server_type"],
		MCVersion:     d.AppProperties["craftdeck_mc_version"],
		IncludeEngine: incEngine,
	}
}

// ListPackages lists all .craftdeck packages inside the CraftDeck Servers folder on Google Drive.
func (s *Service) ListPackages(ctx context.Context) ([]model.DrivePackageFile, error) {
	accessToken, err := s.GetAccessToken(ctx)
	if err != nil {
		return nil, err
	}
	folderID, err := s.ensureFolder(ctx, accessToken)
	if err != nil {
		return nil, err
	}

	q := fmt.Sprintf("'%s' in parents and trashed = false and mimeType != '%s'", folderID, folderMimeType)
	endpoint := s.driveAPIURL + "/files?q=" + url.QueryEscape(q) +
		"&orderBy=modifiedTime+desc&pageSize=100&fields=files(id,name,size,modifiedTime,webViewLink,appProperties)"

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)

	resp, err := s.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return nil, fmt.Errorf("error listando archivos en Google Drive (HTTP %d): %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	var payload struct {
		Files []driveFileJSON `json:"files"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 512*1024)).Decode(&payload); err != nil {
		return nil, err
	}
	out := make([]model.DrivePackageFile, 0, len(payload.Files))
	for _, f := range payload.Files {
		if strings.HasSuffix(strings.ToLower(f.Name), ".craftdeck") {
			out = append(out, f.toModel())
		}
	}
	return out, nil
}

// DownloadPackage streams a .craftdeck package from Google Drive into destPath atomically,
// supporting HTTP Range resumption and automatic OAuth token refresh for multi-GB transfers.
func (s *Service) DownloadPackage(ctx context.Context, fileID, destPath string, onProgress TransferProgressFn) (int64, error) {
	fileID = strings.TrimSpace(fileID)
	if fileID == "" {
		return 0, errors.New("ID de archivo de Google Drive inválido")
	}
	endpoint := s.driveAPIURL + "/files/" + url.PathEscape(fileID) + "?alt=media"
	if err := os.MkdirAll(filepath.Dir(destPath), 0o755); err != nil {
		return 0, err
	}
	tmpPath := destPath + ".tmp"
	out, err := os.Create(tmpPath)
	if err != nil {
		return 0, err
	}

	buf := make([]byte, 512*1024)
	var written int64
	var totalSize int64 = -1
	startTime := time.Now()
	lastEmit := time.Now()
	var lastErr error
	consecutiveErrors := 0
	totalRetries := 0

	fail := func(ferr error) (int64, error) {
		_ = out.Close()
		_ = os.Remove(tmpPath)
		return 0, ferr
	}

	for {
		if ctx.Err() != nil {
			return fail(ctx.Err())
		}
		accessToken, err := s.GetAccessToken(ctx)
		if err != nil {
			lastErr = err
			consecutiveErrors++
			totalRetries++
			if consecutiveErrors >= maxTransferAttempts || totalRetries > maxTotalResumeRetries {
				return fail(lastErr)
			}
			if serr := contextSleep(ctx, s.retryDelay(consecutiveErrors-1)); serr != nil {
				return fail(serr)
			}
			continue
		}

		req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
		if err != nil {
			return fail(err)
		}
		req.Header.Set("Authorization", "Bearer "+accessToken)
		if written > 0 {
			req.Header.Set("Range", fmt.Sprintf("bytes=%d-", written))
		}

		resp, err := s.httpClient.Do(req)
		if err != nil {
			lastErr = err
			consecutiveErrors++
			totalRetries++
			if consecutiveErrors >= maxTransferAttempts || totalRetries > maxTotalResumeRetries {
				return fail(lastErr)
			}
			if serr := contextSleep(ctx, s.retryDelay(consecutiveErrors-1)); serr != nil {
				return fail(serr)
			}
			continue
		}

		if resp.StatusCode == http.StatusRequestedRangeNotSatisfiable && written > 0 {
			_ = resp.Body.Close()
			lastErr = nil
			break
		}
		if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusRequestTimeout || resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500 {
			body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusUnauthorized {
				s.invalidateAccessToken()
			}
			lastErr = fmt.Errorf("error descargando de Google Drive (HTTP %d): %s", resp.StatusCode, strings.TrimSpace(string(body)))
			consecutiveErrors++
			totalRetries++
			if consecutiveErrors >= maxTransferAttempts || totalRetries > maxTotalResumeRetries {
				return fail(lastErr)
			}
			if serr := contextSleep(ctx, s.retryDelay(consecutiveErrors-1)); serr != nil {
				return fail(serr)
			}
			continue
		}
		if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusPartialContent {
			body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
			_ = resp.Body.Close()
			return fail(fmt.Errorf("error descargando de Google Drive (HTTP %d): %s", resp.StatusCode, strings.TrimSpace(string(body))))
		}

		if resp.StatusCode == http.StatusOK {
			if written > 0 {
				if _, serr := out.Seek(0, io.SeekStart); serr != nil {
					_ = resp.Body.Close()
					return fail(serr)
				}
				if terr := out.Truncate(0); terr != nil {
					_ = resp.Body.Close()
					return fail(terr)
				}
				written = 0
			}
			if resp.ContentLength >= 0 {
				totalSize = resp.ContentLength
			}
		} else {
			if parsedTotal, ok := parseContentRangeTotal(resp.Header.Get("Content-Range")); ok {
				totalSize = parsedTotal
			} else if resp.ContentLength >= 0 && totalSize < 0 {
				totalSize = written + resp.ContentLength
			}
		}

		var attemptBytes int64
		var streamErr error
		for {
			if ctx.Err() != nil {
				_ = resp.Body.Close()
				return fail(ctx.Err())
			}
			n, rerr := resp.Body.Read(buf)
			if n > 0 {
				if _, werr := out.Write(buf[:n]); werr != nil {
					_ = resp.Body.Close()
					return fail(werr)
				}
				written += int64(n)
				attemptBytes += int64(n)
				if onProgress != nil && time.Since(lastEmit) >= 120*time.Millisecond {
					lastEmit = time.Now()
					elapsed := time.Since(startTime).Seconds()
					spd := 0.0
					if elapsed > 0.05 {
						spd = float64(written) / elapsed
					}
					onProgress(written, totalSize, spd)
				}
			}
			if rerr == io.EOF {
				break
			}
			if rerr != nil {
				streamErr = rerr
				break
			}
		}
		_ = resp.Body.Close()

		if streamErr == nil {
			lastErr = nil
			break
		}
		lastErr = streamErr
		if attemptBytes > 0 {
			consecutiveErrors = 0
		}
		consecutiveErrors++
		totalRetries++
		if consecutiveErrors >= maxTransferAttempts || totalRetries > maxTotalResumeRetries {
			return fail(lastErr)
		}
		if serr := contextSleep(ctx, s.retryDelay(consecutiveErrors-1)); serr != nil {
			return fail(serr)
		}
	}

	if lastErr != nil {
		return fail(lastErr)
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return 0, err
	}
	_ = os.Remove(destPath)
	if err := os.Rename(tmpPath, destPath); err != nil {
		_ = os.Remove(tmpPath)
		return 0, err
	}
	if onProgress != nil {
		elapsed := time.Since(startTime).Seconds()
		spd := 0.0
		if elapsed > 0.05 {
			spd = float64(written) / elapsed
		}
		onProgress(written, totalSize, spd)
	}
	return written, nil
}

// GetStorageQuota queries the authenticated user's Google Drive storage quota via about.storageQuota.
func (s *Service) GetStorageQuota(ctx context.Context) (model.DriveStorageQuota, error) {
	accessToken, err := s.GetAccessToken(ctx)
	if err != nil {
		return model.DriveStorageQuota{}, err
	}
	endpoint := s.driveAPIURL + "/about?fields=storageQuota(limit,usage,usageInDrive)"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return model.DriveStorageQuota{}, err
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	resp, err := s.httpClient.Do(req)
	if err != nil {
		return model.DriveStorageQuota{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return model.DriveStorageQuota{}, fmt.Errorf("error consultando espacio en Google Drive (HTTP %d): %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	var payload struct {
		StorageQuota struct {
			Limit string `json:"limit"`
			Usage string `json:"usage"`
		} `json:"storageQuota"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 32*1024)).Decode(&payload); err != nil {
		return model.DriveStorageQuota{}, err
	}
	limit, _ := strconv.ParseInt(strings.TrimSpace(payload.StorageQuota.Limit), 10, 64)
	usage, _ := strconv.ParseInt(strings.TrimSpace(payload.StorageQuota.Usage), 10, 64)
	avail := int64(-1)
	if limit > 0 {
		avail = limit - usage
		if avail < 0 {
			avail = 0
		}
	}
	return model.DriveStorageQuota{
		LimitBytes:     limit,
		UsageBytes:     usage,
		AvailableBytes: avail,
	}, nil
}

// DeletePackage deletes a CraftDeck package file from the user's Google Drive.
func (s *Service) DeletePackage(ctx context.Context, fileID string) error {
	fileID = strings.TrimSpace(fileID)
	if fileID == "" {
		return errors.New("ID de archivo inválido")
	}
	accessToken, err := s.GetAccessToken(ctx)
	if err != nil {
		return err
	}
	endpoint := s.driveAPIURL + "/files/" + url.PathEscape(fileID)
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, endpoint, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	resp, err := s.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent && resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("error eliminando archivo de Google Drive (HTTP %d): %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return nil
}

func truncateStr(s string, maxLen int) string {
	s = strings.TrimSpace(s)
	r := []rune(s)
	if len(r) > maxLen {
		return string(r[:maxLen])
	}
	return s
}
