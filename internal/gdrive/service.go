// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Manuel Guia (Th3Monarch) <craftdeckv4@gmail.com>

package gdrive

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/model"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/safenet"
)

const (
	// FolderName is the single Drive folder managed by CraftDeck under the private drive.file scope.
	FolderName = "CraftDeck Servers"

	defaultAuthURL       = "https://accounts.google.com/o/oauth2/v2/auth"
	defaultTokenURL      = "https://oauth2.googleapis.com/token"
	defaultRevokeURL     = "https://oauth2.googleapis.com/revoke"
	defaultUserInfoURL   = "https://www.googleapis.com/oauth2/v2/userinfo"
	defaultDriveAPIURL   = "https://www.googleapis.com/drive/v3"
	defaultUploadURL     = "https://www.googleapis.com/upload/drive/v3/files"
	DefaultPortalBaseURL = "https://craftdeck.space"

	oauthScopes  = "https://www.googleapis.com/auth/drive.file https://www.googleapis.com/auth/userinfo.email https://www.googleapis.com/auth/userinfo.profile"
	loginTimeout = 3 * time.Minute
)

// DefaultClientID and DefaultClientSecret can be injected at build time via -ldflags.
var (
	DefaultClientID     = ""
	DefaultClientSecret = ""
)

var googleAllowedHosts = []string{
	"accounts.google.com",
	"oauth2.googleapis.com",
	"www.googleapis.com",
	"lh3.googleusercontent.com",
	"craftdeck.space",
	"www.craftdeck.space",
	"craftdeck-minecraft.vercel.app",
}

// Hooks connects the Google Drive service to browser launching and UI status events.
type Hooks struct {
	OpenBrowser    func(url string)
	OnStatusChange func(model.GoogleDriveStatus)
	GetLanguage    func() string
}

// Service manages direct Google Drive OAuth2 (PKCE) and Drive API v3 operations.
// When using the official CraftDeck portal mode, only the tiny ~2 KB token exchange goes through
// craftdeck.space/api/gdrive-token (so zero client_secret is embedded in the desktop binary),
// while all .craftdeck archives upload/download directly between the user's PC and Google Drive.
type Service struct {
	hooks         Hooks
	store         sessionStore
	httpClient    *http.Client
	portalBaseURL string
	authURL       string
	tokenURL      string
	revokeURL     string
	userInfoURL   string
	driveAPIURL    string
	uploadURL      string
	retryBaseDelay time.Duration
	allowTestHTTP  bool

	mu                 sync.Mutex
	loginPending       bool
	remoteConfigLoaded bool
	remoteClientID     string
	remoteTokenURL     string
	session            storedSession
	accessToken        string
	expiresAt          time.Time
	folderID           string
}

// NewService constructs a Google Drive service backed by OS-encrypted storage.
func NewService(hooks Hooks) *Service {
	return &Service{
		hooks:         hooks,
		store:         newDefaultSessionStore(),
		portalBaseURL: DefaultPortalBaseURL,
		authURL:       defaultAuthURL,
		tokenURL:      defaultTokenURL,
		revokeURL:     defaultRevokeURL,
		userInfoURL:   defaultUserInfoURL,
		driveAPIURL:   defaultDriveAPIURL,
		uploadURL:     defaultUploadURL,
		httpClient: &http.Client{
			Timeout:       0, // Per-request context controls large uploads/downloads
			Transport:     safenet.NewSafeTransport(20 * time.Second),
			CheckRedirect: safenet.CheckRedirect(googleAllowedHosts),
		},
	}
}

// Start loads any saved Google Drive session/client config from OS secure storage
// and checks the official CraftDeck portal for zero-secret Drive OAuth config in the background.
func (s *Service) Start(ctx context.Context) {
	sess, err := s.store.Load()
	if err == nil && sess != nil {
		s.mu.Lock()
		s.session = *sess
		s.mu.Unlock()
	}
	s.emitStatus()

	go func() {
		bgCtx := ctx
		if bgCtx == nil {
			bgCtx = context.Background()
		}
		if s.ensurePortalConfig(bgCtx) {
			s.emitStatus()
		}
	}()
}

// Shutdown is a placeholder for symmetry with other services.
func (s *Service) Shutdown() {}

func (s *Service) isAllowedTokenEndpoint(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return false
	}
	if s.allowTestHTTP && (u.Scheme == "http" || u.Scheme == "https") {
		return true
	}
	if u.Scheme != "https" {
		return false
	}
	host := strings.ToLower(u.Hostname())
	for _, allowed := range googleAllowedHosts {
		if host == allowed {
			return true
		}
	}
	return false
}

// ensurePortalConfig fetches public Google Drive OAuth config (Client ID + token proxy URL) from craftdeck.space.
// Returns true if new config was discovered.
func (s *Service) ensurePortalConfig(ctx context.Context) bool {
	s.mu.Lock()
	if s.remoteConfigLoaded || strings.TrimSpace(s.portalBaseURL) == "" {
		s.mu.Unlock()
		return false
	}
	portal := strings.TrimRight(s.portalBaseURL, "/")
	s.mu.Unlock()

	reqCtx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, portal+"/api/auth-config", nil)
	if err != nil {
		return false
	}
	resp, err := s.httpClient.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return false
	}
	var cfg struct {
		GoogleDriveConfigured    bool   `json:"googleDriveConfigured"`
		GoogleDriveClientID      string `json:"googleDriveClientId"`
		GoogleDriveTokenEndpoint string `json:"googleDriveTokenEndpoint"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 16*1024)).Decode(&cfg); err != nil {
		return false
	}

	s.mu.Lock()
	s.remoteConfigLoaded = true
	updated := false
	if cfg.GoogleDriveConfigured && strings.TrimSpace(cfg.GoogleDriveClientID) != "" && s.isAllowedTokenEndpoint(cfg.GoogleDriveTokenEndpoint) {
		s.remoteClientID = strings.TrimSpace(cfg.GoogleDriveClientID)
		s.remoteTokenURL = strings.TrimSpace(cfg.GoogleDriveTokenEndpoint)
		updated = true
	}
	s.mu.Unlock()
	return updated
}

func (s *Service) resolveCredentialsLocked() (clientID, clientSecret, tokenEndpoint string, useProxy bool, authMode string) {
	if strings.TrimSpace(s.session.CustomClientID) != "" {
		return strings.TrimSpace(s.session.CustomClientID), strings.TrimSpace(s.session.CustomClientSecret), s.tokenURL, false, "custom"
	}
	if v := strings.TrimSpace(os.Getenv("CRAFTDECK_GDRIVE_CLIENT_ID")); v != "" {
		return v, strings.TrimSpace(os.Getenv("CRAFTDECK_GDRIVE_CLIENT_SECRET")), s.tokenURL, false, "custom"
	}
	if strings.TrimSpace(DefaultClientID) != "" {
		return strings.TrimSpace(DefaultClientID), strings.TrimSpace(DefaultClientSecret), s.tokenURL, false, "custom"
	}
	if strings.TrimSpace(s.remoteClientID) != "" && strings.TrimSpace(s.remoteTokenURL) != "" {
		return strings.TrimSpace(s.remoteClientID), "", strings.TrimSpace(s.remoteTokenURL), true, "portal"
	}
	return "", "", s.tokenURL, false, "none"
}

func maskClientID(id string) string {
	id = strings.TrimSpace(id)
	if id == "" {
		return ""
	}
	if len(id) <= 14 {
		return id
	}
	return id[:8] + "..." + id[len(id)-6:]
}

// Status returns the current public Google Drive connection status for the UI.
func (s *Service) Status() model.GoogleDriveStatus {
	s.mu.Lock()
	defer s.mu.Unlock()
	cid, _, _, _, authMode := s.resolveCredentialsLocked()
	custom := strings.TrimSpace(s.session.CustomClientID) != ""
	return model.GoogleDriveStatus{
		Connected:       strings.TrimSpace(s.session.RefreshToken) != "",
		LoginPending:    s.loginPending,
		Configured:      cid != "",
		AuthMode:        authMode,
		HasCustomClient: custom,
		Email:           s.session.Email,
		DisplayName:     s.session.DisplayName,
		AvatarURL:       s.session.AvatarURL,
		FolderName:      FolderName,
		StorageBackend:  s.store.BackendName(),
		StorageWarning:  s.store.StorageWarning(),
		ClientIDHint:    maskClientID(cid),
	}
}

func (s *Service) emitStatus() {
	if s.hooks.OnStatusChange != nil {
		s.hooks.OnStatusChange(s.Status())
	}
}

// SaveClientConfig persists optional user-supplied Google Cloud Desktop OAuth credentials in OS secure storage.
func (s *Service) SaveClientConfig(clientID, clientSecret string) (model.GoogleDriveStatus, error) {
	cid := strings.TrimSpace(clientID)
	csec := strings.TrimSpace(clientSecret)
	if cid != "" && !strings.Contains(cid, ".apps.googleusercontent.com") && !s.allowTestHTTP {
		return s.Status(), errors.New("el Client ID de Google debe terminar en .apps.googleusercontent.com")
	}

	s.mu.Lock()
	s.session.CustomClientID = cid
	if cid == "" {
		s.session.CustomClientSecret = ""
	} else if csec != "" {
		s.session.CustomClientSecret = csec
	}
	snap := s.session
	s.mu.Unlock()

	if err := s.store.Save(snap); err != nil {
		return s.Status(), err
	}
	s.emitStatus()
	return s.Status(), nil
}

func generatePKCE() (verifier, challenge, state string, err error) {
	vBytes := make([]byte, 32)
	if _, err := rand.Read(vBytes); err != nil {
		return "", "", "", err
	}
	sBytes := make([]byte, 24)
	if _, err := rand.Read(sBytes); err != nil {
		return "", "", "", err
	}
	verifier = base64.RawURLEncoding.EncodeToString(vBytes)
	sum := sha256.Sum256([]byte(verifier))
	challenge = base64.RawURLEncoding.EncodeToString(sum[:])
	state = base64.RawURLEncoding.EncodeToString(sBytes)
	return verifier, challenge, state, nil
}

func oauthResultHTML(lang string, ok bool, message string) string {
	title := "CraftDeck"
	sub := message
	color := "#ef4444"
	if ok {
		color = "#10b981"
		switch lang {
		case "en":
			title = "Connected to Google Drive"
			sub = "CraftDeck can now store your .craftdeck server packages in your private Google Drive folder. You can close this tab."
		case "pt":
			title = "Conectado ao Google Drive"
			sub = "O CraftDeck agora pode salvar seus pacotes .craftdeck no seu Google Drive. Você já pode fechar esta aba."
		case "fr":
			title = "Connecté à Google Drive"
			sub = "CraftDeck peut désormais sauvegarder vos paquets .craftdeck dans Google Drive. Vous pouvez fermer cet onglet."
		case "de":
			title = "Mit Google Drive verbunden"
			sub = "CraftDeck kann deine .craftdeck-Pakete jetzt in Google Drive speichern. Du kannst diesen Tab schließen."
		default:
			title = "Conectado a Google Drive"
			sub = "CraftDeck ya puede guardar tus paquetes .craftdeck en tu carpeta privada de Google Drive. Puedes cerrar esta pestaña."
		}
	}
	return fmt.Sprintf(`<!doctype html><html><head><meta charset="utf-8"><title>%s</title>
<style>
body{margin:0;height:100vh;display:flex;align-items:center;justify-content:center;background:#0d1117;color:#e6edf3;font-family:system-ui,-apple-system,sans-serif;}
.card{max-width:440px;padding:32px;border-radius:16px;background:#161b22;border:1px solid #30363d;text-align:center;}
.dot{width:14px;height:14px;border-radius:50%%;background:%s;margin:0 auto 14px;box-shadow:0 0 14px %s;}
h1{font-size:20px;margin:0 0 10px;}p{font-size:14px;color:#9da7b3;line-height:1.5;margin:0;}
</style></head><body><div class="card"><div class="dot"></div><h1>%s</h1><p>%s</p></div></body></html>`,
		html.EscapeString(title), color, color, html.EscapeString(title), html.EscapeString(sub))
}

type oauthTokenResponse struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	ExpiresIn    int64  `json:"expires_in"`
}

// exchangeToken exchanges an authorization code or refresh token either via the zero-secret
// craftdeck.space proxy endpoint (JSON) or directly with Google OAuth2 (form-urlencoded).
func (s *Service) exchangeToken(
	ctx context.Context,
	useProxy bool,
	tokenEndpoint string,
	clientID string,
	clientSecret string,
	fields map[string]string,
) (oauthTokenResponse, int, string, error) {
	var req *http.Request
	var err error
	if useProxy {
		raw, merr := json.Marshal(fields)
		if merr != nil {
			return oauthTokenResponse{}, 0, "", merr
		}
		req, err = http.NewRequestWithContext(ctx, http.MethodPost, tokenEndpoint, bytes.NewReader(raw))
		if err != nil {
			return oauthTokenResponse{}, 0, "", err
		}
		req.Header.Set("Content-Type", "application/json")
	} else {
		form := url.Values{}
		form.Set("client_id", clientID)
		if clientSecret != "" {
			form.Set("client_secret", clientSecret)
		}
		for k, v := range fields {
			form.Set(k, v)
		}
		req, err = http.NewRequestWithContext(ctx, http.MethodPost, tokenEndpoint, strings.NewReader(form.Encode()))
		if err != nil {
			return oauthTokenResponse{}, 0, "", err
		}
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}

	resp, err := s.httpClient.Do(req)
	if err != nil {
		return oauthTokenResponse{}, 0, "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return oauthTokenResponse{}, resp.StatusCode, strings.TrimSpace(string(raw)), nil
	}
	var tok oauthTokenResponse
	if err := json.NewDecoder(io.LimitReader(resp.Body, 32*1024)).Decode(&tok); err != nil {
		return oauthTokenResponse{}, resp.StatusCode, "", err
	}
	return tok, resp.StatusCode, "", nil
}

// Login runs an OAuth2 Authorization Code + PKCE flow in the system browser targeting drive.file only.
func (s *Service) Login(ctx context.Context) (model.GoogleDriveStatus, error) {
	s.mu.Lock()
	if s.loginPending {
		s.mu.Unlock()
		return s.Status(), errors.New("ya hay un inicio de sesión de Google Drive en curso")
	}
	clientID, clientSecret, tokenEndpoint, useProxy, _ := s.resolveCredentialsLocked()
	s.mu.Unlock()

	if clientID == "" {
		s.ensurePortalConfig(ctx)
		s.mu.Lock()
		clientID, clientSecret, tokenEndpoint, useProxy, _ = s.resolveCredentialsLocked()
		s.mu.Unlock()
	}
	if clientID == "" {
		return s.Status(), errors.New("configura primero un Client ID OAuth de Google Cloud en Ajustes → Cuentas")
	}

	s.mu.Lock()
	s.loginPending = true
	s.mu.Unlock()
	s.emitStatus()

	defer func() {
		s.mu.Lock()
		s.loginPending = false
		s.mu.Unlock()
		s.emitStatus()
	}()

	lang := "es"
	if s.hooks.GetLanguage != nil {
		if l := s.hooks.GetLanguage(); l != "" {
			lang = l
		}
	}

	verifier, challenge, state, err := generatePKCE()
	if err != nil {
		return s.Status(), err
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return s.Status(), fmt.Errorf("no se pudo abrir puerto local para Google OAuth: %w", err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	redirectURI := fmt.Sprintf("http://127.0.0.1:%d/craftdeck/gdrive/callback", port)

	type cbResult struct {
		code string
		err  error
	}
	resCh := make(chan cbResult, 1)

	mux := http.NewServeMux()
	mux.HandleFunc("/craftdeck/gdrive/callback", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		q := r.URL.Query()
		if q.Get("error") != "" {
			msg := q.Get("error_description")
			if msg == "" {
				msg = q.Get("error")
			}
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, oauthResultHTML(lang, false, msg))
			select {
			case resCh <- cbResult{err: fmt.Errorf("autorización cancelada: %s", msg)}:
			default:
			}
			return
		}
		gotState := q.Get("state")
		if len(gotState) != len(state) || subtle.ConstantTimeCompare([]byte(gotState), []byte(state)) != 1 {
			w.WriteHeader(http.StatusForbidden)
			_, _ = io.WriteString(w, oauthResultHTML(lang, false, "Invalid OAuth state"))
			select {
			case resCh <- cbResult{err: errors.New("estado OAuth inválido (posible CSRF)")}:
			default:
			}
			return
		}
		code := strings.TrimSpace(q.Get("code"))
		if code == "" {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, oauthResultHTML(lang, false, "Missing authorization code"))
			select {
			case resCh <- cbResult{err: errors.New("Google no devolvió código de autorización")}:
			default:
			}
			return
		}
		_, _ = io.WriteString(w, oauthResultHTML(lang, true, ""))
		select {
		case resCh <- cbResult{code: code}:
		default:
		}
	})

	srv := &http.Server{Handler: mux}
	go func() {
		_ = srv.Serve(ln)
	}()
	defer func() {
		shutCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutCtx)
	}()

	params := url.Values{}
	params.Set("client_id", clientID)
	params.Set("redirect_uri", redirectURI)
	params.Set("response_type", "code")
	params.Set("scope", oauthScopes)
	params.Set("access_type", "offline")
	params.Set("prompt", "consent")
	params.Set("state", state)
	params.Set("code_challenge", challenge)
	params.Set("code_challenge_method", "S256")
	authURL := s.authURL + "?" + params.Encode()

	if s.hooks.OpenBrowser != nil {
		s.hooks.OpenBrowser(authURL)
	}

	waitCtx, cancel := context.WithTimeout(ctx, loginTimeout)
	defer cancel()

	var code string
	select {
	case cb := <-resCh:
		if cb.err != nil {
			return s.Status(), cb.err
		}
		code = cb.code
	case <-waitCtx.Done():
		return s.Status(), errors.New("tiempo de espera agotado esperando el inicio de sesión de Google Drive")
	}

	tok, statusCode, errBody, err := s.exchangeToken(waitCtx, useProxy, tokenEndpoint, clientID, clientSecret, map[string]string{
		"grant_type":    "authorization_code",
		"code":          code,
		"redirect_uri":  redirectURI,
		"code_verifier": verifier,
	})
	if err != nil {
		return s.Status(), err
	}
	if statusCode != http.StatusOK {
		return s.Status(), fmt.Errorf("error obteniendo token de Google (HTTP %d): %s", statusCode, errBody)
	}
	if tok.AccessToken == "" || tok.RefreshToken == "" {
		return s.Status(), errors.New("Google no devolvió un refresh_token válido (asegúrate de aceptar el permiso)")
	}

	email, displayName, avatarURL := s.fetchUserInfo(waitCtx, tok.AccessToken)
	expIn := tok.ExpiresIn
	if expIn <= 60 {
		expIn = 3500
	}

	s.mu.Lock()
	s.session.RefreshToken = tok.RefreshToken
	s.session.Email = email
	s.session.DisplayName = displayName
	s.session.AvatarURL = avatarURL
	s.accessToken = tok.AccessToken
	s.expiresAt = time.Now().Add(time.Duration(expIn-60) * time.Second)
	s.folderID = ""
	snap := s.session
	s.mu.Unlock()

	if err := s.store.Save(snap); err != nil {
		return s.Status(), err
	}
	s.emitStatus()
	return s.Status(), nil
}

func (s *Service) fetchUserInfo(ctx context.Context, accessToken string) (email, name, picture string) {
	reqCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, s.userInfoURL, nil)
	if err != nil {
		return "", "", ""
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	resp, err := s.httpClient.Do(req)
	if err != nil {
		return "", "", ""
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", "", ""
	}
	var info struct {
		Email   string `json:"email"`
		Name    string `json:"name"`
		Picture string `json:"picture"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 16*1024)).Decode(&info); err != nil {
		return "", "", ""
	}
	return strings.TrimSpace(info.Email), strings.TrimSpace(info.Name), strings.TrimSpace(info.Picture)
}

// GetAccessToken returns a valid Google Drive OAuth2 access token, refreshing via refresh_token if needed.
func (s *Service) GetAccessToken(ctx context.Context) (string, error) {
	s.mu.Lock()
	if s.accessToken != "" && time.Now().Before(s.expiresAt) {
		tok := s.accessToken
		s.mu.Unlock()
		return tok, nil
	}
	rt := strings.TrimSpace(s.session.RefreshToken)
	clientID, clientSecret, tokenEndpoint, useProxy, _ := s.resolveCredentialsLocked()
	s.mu.Unlock()

	if rt == "" {
		return "", errors.New("Google Drive no está conectado")
	}
	if clientID == "" {
		s.ensurePortalConfig(ctx)
		s.mu.Lock()
		clientID, clientSecret, tokenEndpoint, useProxy, _ = s.resolveCredentialsLocked()
		s.mu.Unlock()
	}
	if clientID == "" {
		return "", errors.New("falta el Client ID OAuth de Google Cloud")
	}

	rctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	tok, statusCode, errBody, err := s.exchangeToken(rctx, useProxy, tokenEndpoint, clientID, clientSecret, map[string]string{
		"grant_type":    "refresh_token",
		"refresh_token": rt,
	})
	if err != nil {
		return "", err
	}
	if statusCode == http.StatusBadRequest || statusCode == http.StatusUnauthorized {
		// Revoked or expired refresh token — clear session cleanly while keeping custom client config.
		_ = s.clearTokensOnly()
		return "", errors.New("la sesión de Google Drive expiró o fue revocada; vuelve a conectarte")
	}
	if statusCode != http.StatusOK {
		return "", fmt.Errorf("error renovando token de Google Drive (HTTP %d): %s", statusCode, errBody)
	}
	if tok.AccessToken == "" {
		return "", errors.New("respuesta inválida al renovar token de Google Drive")
	}
	expIn := tok.ExpiresIn
	if expIn <= 60 {
		expIn = 3500
	}

	s.mu.Lock()
	s.accessToken = tok.AccessToken
	s.expiresAt = time.Now().Add(time.Duration(expIn-60) * time.Second)
	s.mu.Unlock()
	return tok.AccessToken, nil
}

func (s *Service) clearTokensOnly() error {
	s.mu.Lock()
	s.accessToken = ""
	s.expiresAt = time.Time{}
	s.folderID = ""
	s.session.RefreshToken = ""
	s.session.Email = ""
	s.session.DisplayName = ""
	s.session.AvatarURL = ""
	snap := s.session
	keepConfig := snap.CustomClientID != ""
	s.mu.Unlock()

	var err error
	if keepConfig {
		err = s.store.Save(snap)
	} else {
		err = s.store.Clear()
	}
	s.emitStatus()
	return err
}

// Logout revokes the token best-effort and clears Drive auth while preserving custom OAuth Client ID/Secret.
func (s *Service) Logout(ctx context.Context) error {
	s.mu.Lock()
	tok := s.accessToken
	if tok == "" {
		tok = s.session.RefreshToken
	}
	s.mu.Unlock()

	if tok != "" {
		rctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		req, err := http.NewRequestWithContext(rctx, http.MethodPost, s.revokeURL, strings.NewReader("token="+url.QueryEscape(tok)))
		if err == nil {
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			if resp, derr := s.httpClient.Do(req); derr == nil {
				_ = resp.Body.Close()
			}
		}
		cancel()
	}
	return s.clearTokensOnly()
}
