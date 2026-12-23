// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Manuel Guia (Th3Monarch) <craftdeckv4@gmail.com>

package gdrive

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/model"
)

func TestSecureStoreRoundTrip(t *testing.T) {
	st := &osSessionStore{filePath: filepath.Join(t.TempDir(), "gdrive.session")}
	want := storedSession{
		RefreshToken:       "rt_test_drive",
		Email:              "owner@example.com",
		DisplayName:        "Owner",
		CustomClientID:     "123.apps.googleusercontent.com",
		CustomClientSecret: "sec_xyz",
	}
	if err := st.Save(want); err != nil {
		t.Fatalf("Save failed: %v", err)
	}
	got, err := st.Load()
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	if got == nil || *got != want {
		t.Fatalf("roundtrip mismatch: got=%+v want=%+v", got, want)
	}
	if err := st.Clear(); err != nil {
		t.Fatalf("Clear failed: %v", err)
	}
	after, err := st.Load()
	if err != nil || after != nil {
		t.Fatalf("expected nil after Clear, got=%+v err=%v", after, err)
	}
}

func TestMockDriveUploadListDownloadDeleteAndLogoutPreservesClient(t *testing.T) {
	var uploadedBytes []byte
	var deletedID string
	var createdFolder bool
	var srvURL string

	mux := http.NewServeMux()
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"access_token": "tok_fresh",
			"expires_in":   3600,
		})
	})
	mux.HandleFunc("/revoke", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	mux.HandleFunc("/upload/drive/v3/files", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Location", srvURL+"/resumable/session-1")
		w.WriteHeader(http.StatusOK)
	})
	mux.HandleFunc("/resumable/session-1", func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		uploadedBytes = append(uploadedBytes, data...)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id":           "file-123",
			"name":         "miserver.craftdeck",
			"size":         "12",
			"modifiedTime": "2026-12-22T23:00:00Z",
			"webViewLink":  "https://drive.google.com/file/d/file-123/view",
			"appProperties": map[string]string{
				"craftdeck_server_name":    "Mi Survival",
				"craftdeck_server_type":    "papermc",
				"craftdeck_mc_version":     "1.21.4",
				"craftdeck_include_engine": "false",
			},
		})
	})
	mux.HandleFunc("/drive/v3/files", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			q := r.URL.Query().Get("q")
			if strings.Contains(q, "mimeType = 'application/vnd.google-apps.folder'") {
				_ = json.NewEncoder(w).Encode(map[string]any{"files": []any{}})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"files": []map[string]any{
					{
						"id":           "file-123",
						"name":         "miserver.craftdeck",
						"size":         "12",
						"modifiedTime": "2026-12-22T23:00:00Z",
						"appProperties": map[string]string{
							"craftdeck_server_name":    "Mi Survival",
							"craftdeck_server_type":    "papermc",
							"craftdeck_mc_version":     "1.21.4",
							"craftdeck_include_engine": "false",
						},
					},
				},
			})
			return
		}
		if r.Method == http.MethodPost {
			createdFolder = true
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "folder-999"})
			return
		}
		http.NotFound(w, r)
	})
	mux.HandleFunc("/drive/v3/files/file-123", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && r.URL.Query().Get("alt") == "media" {
			_, _ = w.Write(uploadedBytes)
			return
		}
		if r.Method == http.MethodDelete {
			deletedID = "file-123"
			w.WriteHeader(http.StatusNoContent)
			return
		}
		http.NotFound(w, r)
	})

	srv := httptest.NewServer(mux)
	defer srv.Close()
	srvURL = srv.URL

	svc := &Service{
		store:         &osSessionStore{filePath: filepath.Join(t.TempDir(), "gdrive.session")},
		httpClient:    srv.Client(),
		tokenURL:      srv.URL + "/token",
		revokeURL:     srv.URL + "/revoke",
		driveAPIURL:   srv.URL + "/drive/v3",
		uploadURL:     srv.URL + "/upload/drive/v3/files",
		allowTestHTTP: true,
		session: storedSession{
			RefreshToken:       "rt_mock",
			Email:              "test@example.com",
			CustomClientID:     "custom.apps.googleusercontent.com",
			CustomClientSecret: "sec",
		},
	}

	tmpDir := t.TempDir()
	srcPkg := filepath.Join(tmpDir, "miserver.craftdeck")
	if err := os.WriteFile(srcPkg, []byte("PK_FAKE_DATA"), 0o644); err != nil {
		t.Fatal(err)
	}

	up, err := svc.UploadPackage(context.Background(), srcPkg, model.CraftDeckManifest{
		Name:       "Mi Survival",
		ServerType: model.TypePaperMC,
		MCVersion:  "1.21.4",
		Options:    model.ExportPackageOptions{IncludeEngine: false},
	}, nil)
	if err != nil {
		t.Fatalf("UploadPackage failed: %v", err)
	}
	if !createdFolder || up.ID != "file-123" || string(uploadedBytes) != "PK_FAKE_DATA" {
		t.Fatalf("unexpected upload result: folder=%v up=%+v bytes=%q", createdFolder, up, string(uploadedBytes))
	}

	list, err := svc.ListPackages(context.Background())
	if err != nil || len(list) != 1 || list[0].ServerName != "Mi Survival" || list[0].IncludeEngine {
		t.Fatalf("unexpected ListPackages: %+v err=%v", list, err)
	}

	dstPkg := filepath.Join(tmpDir, "downloaded.craftdeck")
	if _, err := svc.DownloadPackage(context.Background(), "file-123", dstPkg, nil); err != nil {
		t.Fatalf("DownloadPackage failed: %v", err)
	}
	got, err := os.ReadFile(dstPkg)
	if err != nil || string(got) != "PK_FAKE_DATA" {
		t.Fatalf("downloaded bytes mismatch: %q err=%v", string(got), err)
	}

	if err := svc.DeletePackage(context.Background(), "file-123"); err != nil || deletedID != "file-123" {
		t.Fatalf("DeletePackage failed: id=%q err=%v", deletedID, err)
	}

	if err := svc.Logout(context.Background()); err != nil {
		t.Fatalf("Logout failed: %v", err)
	}
	st := svc.Status()
	if st.Connected || !st.HasCustomClient || !st.Configured {
		t.Fatalf("expected Logout to disconnect while preserving custom client config: %+v", st)
	}
}

func TestPortalProxyConfigExchangeAndRefresh(t *testing.T) {
	var gotContentType string
	var gotBody map[string]string
	var srvURL string

	mux := http.NewServeMux()
	mux.HandleFunc("/api/auth-config", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"googleDriveConfigured":    true,
			"googleDriveClientId":      "portal-client.apps.googleusercontent.com",
			"googleDriveTokenEndpoint": srvURL + "/api/gdrive-token",
		})
	})
	mux.HandleFunc("/api/gdrive-token", func(w http.ResponseWriter, r *http.Request) {
		gotContentType = r.Header.Get("Content-Type")
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		if _, leaked := gotBody["client_secret"]; leaked {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"access_token": "tok_via_portal",
			"expires_in":   3600,
		})
	})

	srv := httptest.NewServer(mux)
	defer srv.Close()
	srvURL = srv.URL

	svc := &Service{
		store:         &osSessionStore{filePath: filepath.Join(t.TempDir(), "gdrive.session")},
		httpClient:    srv.Client(),
		portalBaseURL: srv.URL,
		allowTestHTTP: true,
		session: storedSession{
			RefreshToken: "rt_portal_test",
			Email:        "user@example.com",
		},
	}

	tok, err := svc.GetAccessToken(context.Background())
	if err != nil {
		t.Fatalf("GetAccessToken via portal proxy failed: %v", err)
	}
	if tok != "tok_via_portal" {
		t.Fatalf("expected tok_via_portal, got %q", tok)
	}
	if gotContentType != "application/json" || gotBody["grant_type"] != "refresh_token" || gotBody["refresh_token"] != "rt_portal_test" {
		t.Fatalf("unexpected proxy request: ct=%q body=%+v", gotContentType, gotBody)
	}
	st := svc.Status()
	if st.AuthMode != "portal" || !st.Configured || st.HasCustomClient {
		t.Fatalf("unexpected portal status: %+v", st)
	}
}

func TestGetStorageQuota(t *testing.T) {
	mode := "limited"
	mux := http.NewServeMux()
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "tok_q", "expires_in": 3600})
	})
	mux.HandleFunc("/drive/v3/about", func(w http.ResponseWriter, r *http.Request) {
		if mode == "unlimited" {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"storageQuota": map[string]string{"usage": "500000000"},
			})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"storageQuota": map[string]string{
				"limit": "16106127360", // 15 GiB
				"usage": "5368709120",  // 5 GiB
			},
		})
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	svc := &Service{
		store:          &osSessionStore{filePath: filepath.Join(t.TempDir(), "gdrive.session")},
		httpClient:     srv.Client(),
		tokenURL:       srv.URL + "/token",
		driveAPIURL:    srv.URL + "/drive/v3",
		retryBaseDelay: 5 * time.Millisecond,
		allowTestHTTP:  true,
		session:        storedSession{RefreshToken: "rt_q", CustomClientID: "c", CustomClientSecret: "s"},
	}

	q, err := svc.GetStorageQuota(context.Background())
	if err != nil {
		t.Fatalf("GetStorageQuota failed: %v", err)
	}
	if q.LimitBytes != 16106127360 || q.UsageBytes != 5368709120 || q.AvailableBytes != 10737418240 {
		t.Fatalf("unexpected quota: %+v", q)
	}

	mode = "unlimited"
	qu, err := svc.GetStorageQuota(context.Background())
	if err != nil {
		t.Fatalf("GetStorageQuota unlimited failed: %v", err)
	}
	if qu.AvailableBytes != -1 || qu.LimitBytes != 0 {
		t.Fatalf("expected unlimited quota (-1), got: %+v", qu)
	}
}

func TestUploadPackageResumesFromServerOffsetAfterTransientError(t *testing.T) {
	payload := []byte("0123456789ABCDEF")
	var received []byte
	var sawQuery bool
	var firstPutDone bool
	var srvURL string

	mux := http.NewServeMux()
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "tok_up", "expires_in": 3600})
	})
	mux.HandleFunc("/drive/v3/files", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			_ = json.NewEncoder(w).Encode(map[string]any{"files": []map[string]any{{"id": "folder-1", "name": FolderName}}})
			return
		}
		http.NotFound(w, r)
	})
	mux.HandleFunc("/upload/drive/v3/files", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Location", srvURL+"/resumable/up-1")
		w.WriteHeader(http.StatusOK)
	})
	mux.HandleFunc("/resumable/up-1", func(w http.ResponseWriter, r *http.Request) {
		cr := r.Header.Get("Content-Range")
		if strings.HasPrefix(cr, "bytes */") {
			sawQuery = true
			w.Header().Set("Range", fmt.Sprintf("bytes=0-%d", len(received)-1))
			w.WriteHeader(308)
			return
		}
		data, _ := io.ReadAll(r.Body)
		if !firstPutDone {
			firstPutDone = true
			// Commit only first 4 bytes and fail with transient 503.
			received = append([]byte(nil), data[:4]...)
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		received = append(received, data...)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id":   "file-resumed",
			"name": "big.craftdeck",
			"size": strconv.Itoa(len(received)),
		})
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	srvURL = srv.URL

	svc := &Service{
		store:          &osSessionStore{filePath: filepath.Join(t.TempDir(), "gdrive.session")},
		httpClient:     srv.Client(),
		tokenURL:       srv.URL + "/token",
		driveAPIURL:    srv.URL + "/drive/v3",
		uploadURL:      srv.URL + "/upload/drive/v3/files",
		retryBaseDelay: 5 * time.Millisecond,
		allowTestHTTP:  true,
		session:        storedSession{RefreshToken: "rt_u", CustomClientID: "c", CustomClientSecret: "s"},
	}

	srcPkg := filepath.Join(t.TempDir(), "big.craftdeck")
	if err := os.WriteFile(srcPkg, payload, 0o644); err != nil {
		t.Fatal(err)
	}
	up, err := svc.UploadPackage(context.Background(), srcPkg, model.CraftDeckManifest{Name: "Big"}, nil)
	if err != nil {
		t.Fatalf("UploadPackage resume failed: %v", err)
	}
	if !sawQuery {
		t.Fatal("expected uploader to query committed offset after HTTP 503")
	}
	if up.ID != "file-resumed" || string(received) != string(payload) {
		t.Fatalf("uploaded data mismatch: id=%q got=%q want=%q", up.ID, string(received), string(payload))
	}
}

func TestDownloadPackageResumesWithRangeAndTokenRefresh(t *testing.T) {
	fullData := []byte("ALPHA-BETA-GAMMA-DELTA-0123456789")
	tokenCalls := 0
	attempt := 0
	var sawRange string

	mux := http.NewServeMux()
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		tokenCalls++
		_ = json.NewEncoder(w).Encode(map[string]any{
			"access_token": fmt.Sprintf("tok_%d", tokenCalls),
			"expires_in":   3600,
		})
	})
	mux.HandleFunc("/drive/v3/files/file-dl", func(w http.ResponseWriter, r *http.Request) {
		attempt++
		switch attempt {
		case 1:
			w.Header().Set("Content-Length", strconv.Itoa(len(fullData)))
			w.WriteHeader(http.StatusOK)
			// Write first 10 bytes and abruptly close connection to simulate network drop.
			_, _ = w.Write(fullData[:10])
			if fl, ok := w.(http.Flusher); ok {
				fl.Flush()
			}
			hj, ok := w.(http.Hijacker)
			if ok {
				conn, _, err := hj.Hijack()
				if err == nil {
					_ = conn.Close()
					return
				}
			}
		case 2:
			// Simulate expired OAuth token forcing automatic refresh.
			w.WriteHeader(http.StatusUnauthorized)
			return
		default:
			sawRange = r.Header.Get("Range")
			if sawRange != "bytes=10-" {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			w.Header().Set("Content-Range", fmt.Sprintf("bytes 10-%d/%d", len(fullData)-1, len(fullData)))
			w.Header().Set("Content-Length", strconv.Itoa(len(fullData)-10))
			w.WriteHeader(http.StatusPartialContent)
			_, _ = w.Write(fullData[10:])
		}
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	svc := &Service{
		store:          &osSessionStore{filePath: filepath.Join(t.TempDir(), "gdrive.session")},
		httpClient:     srv.Client(),
		tokenURL:       srv.URL + "/token",
		driveAPIURL:    srv.URL + "/drive/v3",
		retryBaseDelay: 5 * time.Millisecond,
		allowTestHTTP:  true,
		session:        storedSession{RefreshToken: "rt_d", CustomClientID: "c", CustomClientSecret: "s"},
	}

	dst := filepath.Join(t.TempDir(), "restored.craftdeck")
	n, err := svc.DownloadPackage(context.Background(), "file-dl", dst, nil)
	if err != nil {
		t.Fatalf("DownloadPackage resume failed: %v", err)
	}
	got, err := os.ReadFile(dst)
	if err != nil {
		t.Fatal(err)
	}
	if n != int64(len(fullData)) || string(got) != string(fullData) {
		t.Fatalf("downloaded bytes mismatch: n=%d got=%q want=%q", n, string(got), string(fullData))
	}
	if sawRange != "bytes=10-" {
		t.Fatalf("expected Range bytes=10-, got %q", sawRange)
	}
	if tokenCalls < 2 {
		t.Fatalf("expected OAuth token refresh after 401, tokenCalls=%d", tokenCalls)
	}
}
