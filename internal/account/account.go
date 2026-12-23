// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Manuel Guia (Th3Monarch) <craftdeckv4@gmail.com>

package account

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/model"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/safenet"
)

const (
	// DefaultPortalBaseURL is the official CraftDeck web portal hosting /login, /account, and APIs.
	DefaultPortalBaseURL = "https://craftdeck.space"
	// DefaultSupabaseURL is CraftDeck Cloud's Supabase project URL.
	DefaultSupabaseURL = "https://hwryvprdokhwwktsryei.supabase.co"
	// DefaultSupabasePublishableKey is the public publishable key (never a secret/service_role key).
	DefaultSupabasePublishableKey = "sb_publishable_EsDtyGKeaGk0xqsCG44Gsg_R4krotvQ"

	maxCallbackBodyBytes = 32 * 1024
	maxAPIResponseBytes  = 256 * 1024
	loginTimeout         = 3 * time.Minute
)

var (
	accountAllowedHosts = []string{
		"craftdeck.space",
		"www.craftdeck.space",
		"craftdeck-minecraft.vercel.app",
		".supabase.co",
		"supabase.co",
	}
	mcUsernameRe = regexp.MustCompile(`^[A-Za-z0-9_]{3,16}$`)
)

// Hooks connects the CraftDeck Cloud Account service to app settings, browser launching, and UI events.
type Hooks struct {
	GetSettings    func() model.AppSettings
	SaveSettings   func(model.AppSettings) (model.AppSettings, error)
	OpenBrowser    func(url string)
	OnStatusChange func(model.AccountStatus)
}

// Service manages CraftDeck Cloud login (web portal handoff), OS-backed sessions, profile, Minecraft link, and Cloud Sync.
type Service struct {
	hooks          Hooks
	portalBaseURL  string
	supabaseURL    string
	publishableKey string
	store          sessionStore
	httpClient     *http.Client
	allowTestHTTP  bool

	mu           sync.Mutex
	configLoaded bool
	loginPending bool
	session      *storedSession
	accessToken  string
	expiresAt    time.Time
	profile      *model.AccountProfile
	lastSyncAt   string
	cancelBG     context.CancelFunc
}

// NewService constructs a CraftDeck Cloud Account service.
func NewService(hooks Hooks) *Service {
	return &Service{
		hooks:          hooks,
		portalBaseURL:  DefaultPortalBaseURL,
		supabaseURL:    DefaultSupabaseURL,
		publishableKey: DefaultSupabasePublishableKey,
		store:          newDefaultSessionStore(),
		httpClient: &http.Client{
			Timeout:       15 * time.Second,
			Transport:     safenet.NewSafeTransport(12 * time.Second),
			CheckRedirect: safenet.CheckRedirect(accountAllowedHosts),
		},
	}
}

// Start loads any saved session from OS secure storage and refreshes it in the background without blocking startup.
func (s *Service) Start(ctx context.Context) {
	bgCtx, cancel := context.WithCancel(ctx)
	s.mu.Lock()
	s.cancelBG = cancel
	s.mu.Unlock()

	if s.hooks.GetSettings != nil {
		cfg := s.hooks.GetSettings()
		if cfg.AccountProfile != nil && cfg.AccountProfile.ID != "" {
			cp := *cfg.AccountProfile
			s.mu.Lock()
			s.profile = &cp
			s.lastSyncAt = cp.LastSyncAt
			s.mu.Unlock()
		}
	}

	go func() {
		sess, err := s.store.Load()
		if err != nil || sess == nil || sess.RefreshToken == "" {
			return
		}
		s.mu.Lock()
		s.session = sess
		s.mu.Unlock()

		rctx, rcancel := context.WithTimeout(bgCtx, 20*time.Second)
		defer rcancel()
		if _, err := s.RefreshProfile(rctx); err != nil {
			// If refresh token was revoked/invalid, clear stale local session gracefully.
			if strings.Contains(strings.ToLower(err.Error()), "invalid") || strings.Contains(err.Error(), "HTTP 400") || strings.Contains(err.Error(), "HTTP 401") {
				_ = s.Logout(rctx)
			}
		}
	}()
}

// Shutdown cancels any pending background refresh.
func (s *Service) Shutdown() {
	s.mu.Lock()
	cancel := s.cancelBG
	s.cancelBG = nil
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// IsLoggedIn reports whether a CraftDeck Cloud session is active.
func (s *Service) IsLoggedIn() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return (s.session != nil && s.session.RefreshToken != "") || (s.profile != nil && s.profile.ID != "")
}

// Status returns the current public CraftDeck Cloud status for the UI.
func (s *Service) Status() model.AccountStatus {
	s.mu.Lock()
	defer s.mu.Unlock()
	var prof *model.AccountProfile
	if s.profile != nil {
		cp := *s.profile
		if len(s.profile.Badges) > 0 {
			cp.Badges = append([]string(nil), s.profile.Badges...)
		}
		prof = &cp
	}
	return model.AccountStatus{
		LoggedIn:       s.session != nil && s.session.RefreshToken != "" || prof != nil,
		LoginPending:   s.loginPending,
		PortalURL:      s.portalBaseURL + "/account",
		Profile:        prof,
		LastSyncAt:     s.lastSyncAt,
		StorageBackend: s.store.BackendName(),
		StorageWarning: s.store.StorageWarning(),
	}
}

func (s *Service) emitStatus() {
	if s.hooks.OnStatusChange != nil {
		s.hooks.OnStatusChange(s.Status())
	}
}

func (s *Service) ensureConfig(ctx context.Context) (supaURL, pubKey string) {
	s.mu.Lock()
	if s.configLoaded || s.allowTestHTTP {
		u, k := s.supabaseURL, s.publishableKey
		s.mu.Unlock()
		return u, k
	}
	portal := s.portalBaseURL
	s.mu.Unlock()

	reqCtx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, portal+"/api/auth-config", nil)
	if err == nil {
		if resp, derr := s.httpClient.Do(req); derr == nil {
			defer resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				var cfg struct {
					Configured             bool   `json:"configured"`
					SupabaseURL            string `json:"supabaseUrl"`
					SupabasePublishableKey string `json:"supabasePublishableKey"`
				}
				if jerr := json.NewDecoder(io.LimitReader(resp.Body, 16*1024)).Decode(&cfg); jerr == nil && cfg.Configured && cfg.SupabaseURL != "" && cfg.SupabasePublishableKey != "" {
					if _, verr := safenet.ValidateHTTPSURL(cfg.SupabaseURL, accountAllowedHosts); verr == nil {
						s.mu.Lock()
						s.supabaseURL = strings.TrimRight(cfg.SupabaseURL, "/")
						s.publishableKey = strings.TrimSpace(cfg.SupabasePublishableKey)
						s.configLoaded = true
						u, k := s.supabaseURL, s.publishableKey
						s.mu.Unlock()
						return u, k
					}
				}
			}
		}
	}

	s.mu.Lock()
	s.configLoaded = true
	u, k := s.supabaseURL, s.publishableKey
	s.mu.Unlock()
	return u, k
}

func randomStateToken() (string, error) {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b[:]), nil
}

// Login opens the official CraftDeck web login portal in the user's browser and awaits the loopback handoff POST.
func (s *Service) Login(ctx context.Context) (model.AccountStatus, error) {
	s.mu.Lock()
	if s.loginPending {
		s.mu.Unlock()
		return s.Status(), errors.New("ya hay un inicio de sesión en curso")
	}
	s.loginPending = true
	s.mu.Unlock()
	s.emitStatus()

	defer func() {
		s.mu.Lock()
		s.loginPending = false
		s.mu.Unlock()
		s.emitStatus()
	}()

	state, err := randomStateToken()
	if err != nil {
		return s.Status(), err
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return s.Status(), fmt.Errorf("no se pudo abrir puerto local para login: %w", err)
	}
	port := ln.Addr().(*net.TCPAddr).Port

	type callbackPayload struct {
		accessToken  string
		refreshToken string
		expiresAt    int64
		err          error
	}
	resultCh := make(chan callbackPayload, 1)

	mux := http.NewServeMux()
	mux.HandleFunc("/craftdeck/auth/callback", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, maxCallbackBodyBytes)
		if err := r.ParseForm(); err != nil {
			http.Error(w, "Invalid form data", http.StatusBadRequest)
			return
		}
		gotState := strings.TrimSpace(r.PostFormValue("state"))
		if len(gotState) != len(state) || subtle.ConstantTimeCompare([]byte(gotState), []byte(state)) != 1 {
			http.Error(w, "Invalid state", http.StatusBadRequest)
			return
		}
		accessToken := strings.TrimSpace(r.PostFormValue("access_token"))
		refreshToken := strings.TrimSpace(r.PostFormValue("refresh_token"))
		expiresAt, _ := strconv.ParseInt(strings.TrimSpace(r.PostFormValue("expires_at")), 10, 64)
		if accessToken == "" || refreshToken == "" {
			http.Error(w, "Missing session tokens", http.StatusBadRequest)
			return
		}

		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, `<!doctype html><html lang="es"><head><meta charset="utf-8"><title>CraftDeck</title><style>body{margin:0;min-height:100vh;display:flex;align-items:center;justify-content:center;background:#090b0f;color:#f3f5f8;font-family:system-ui,sans-serif;text-align:center}.card{max-width:420px;padding:32px;border-radius:18px;border:1px solid rgba(52,211,153,.35);background:#12161f}h1{font-size:1.35rem;margin:0 0 10px;color:#34d399}p{color:#9ca6b8;line-height:1.5;margin:0}</style></head><body><div class="card"><h1>✓ Sesión conectada con CraftDeck</h1><p>Ya puedes cerrar esta pestaña y volver a la aplicación de escritorio.</p></div></body></html>`)

		select {
		case resultCh <- callbackPayload{accessToken: accessToken, refreshToken: refreshToken, expiresAt: expiresAt}:
		default:
		}
	})

	srv := &http.Server{Handler: mux}
	go func() {
		_ = srv.Serve(ln)
	}()
	defer func() {
		shCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = srv.Shutdown(shCtx)
	}()

	loginURL := fmt.Sprintf("%s/login?desktop=1&port=%d&state=%s", s.portalBaseURL, port, url.QueryEscape(state))
	if s.hooks.OpenBrowser != nil {
		s.hooks.OpenBrowser(loginURL)
	}

	waitCtx, cancel := context.WithTimeout(ctx, loginTimeout)
	defer cancel()

	var payload callbackPayload
	select {
	case payload = <-resultCh:
	case <-waitCtx.Done():
		return s.Status(), errors.New("tiempo de espera agotado esperando el inicio de sesión en el navegador")
	}

	if err := s.CompleteLoginWithTokens(ctx, payload.accessToken, payload.refreshToken, payload.expiresAt); err != nil {
		return s.Status(), err
	}
	return s.Status(), nil
}

// CompleteLoginWithTokens verifies an access token with Supabase Auth, saves the refresh token securely, and loads the profile.
func (s *Service) CompleteLoginWithTokens(ctx context.Context, accessToken, refreshToken string, expiresAtUnix int64) error {
	supaURL, pubKey := s.ensureConfig(ctx)
	user, err := s.fetchAuthUser(ctx, supaURL, pubKey, accessToken)
	if err != nil {
		return fmt.Errorf("no se pudo verificar la sesión: %w", err)
	}

	sess := &storedSession{
		RefreshToken: refreshToken,
		UserID:       user.ID,
		Email:        user.Email,
	}
	if err := s.store.Save(*sess); err != nil {
		return fmt.Errorf("no se pudo guardar la sesión de forma segura: %w", err)
	}

	exp := time.Now().Add(50 * time.Minute)
	if expiresAtUnix > 0 {
		exp = time.Unix(expiresAtUnix, 0)
	}

	s.mu.Lock()
	s.session = sess
	s.accessToken = accessToken
	s.expiresAt = exp
	s.mu.Unlock()

	if _, err := s.refreshProfileWithToken(ctx, accessToken, user.ID, user.Email); err != nil {
		// Fall back to minimal profile from /auth/v1/user so login still succeeds even if profile row is propagating.
		minProf := &model.AccountProfile{
			ID:          user.ID,
			Email:       user.Email,
			DisplayName: strings.Split(user.Email, "@")[0],
			Role:        "user",
			Plan:        "free",
			AIQuotaTier: "standard",
		}
		s.saveProfileToSettings(minProf)
	}
	return nil
}

type supabaseAuthUser struct {
	ID    string `json:"id"`
	Email string `json:"email"`
}

func (s *Service) fetchAuthUser(ctx context.Context, supaURL, pubKey, accessToken string) (supabaseAuthUser, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, supaURL+"/auth/v1/user", nil)
	if err != nil {
		return supabaseAuthUser{}, err
	}
	req.Header.Set("apikey", pubKey)
	req.Header.Set("Authorization", "Bearer "+accessToken)

	resp, err := s.httpClient.Do(req)
	if err != nil {
		return supabaseAuthUser{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return supabaseAuthUser{}, fmt.Errorf("Supabase Auth respondió HTTP %d", resp.StatusCode)
	}
	var u supabaseAuthUser
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxAPIResponseBytes)).Decode(&u); err != nil {
		return supabaseAuthUser{}, err
	}
	if strings.TrimSpace(u.ID) == "" {
		return supabaseAuthUser{}, errors.New("respuesta de usuario vacía")
	}
	return u, nil
}

// GetAccessToken returns a valid Supabase JWT access token, refreshing and rotating the stored refresh token if needed.
func (s *Service) GetAccessToken(ctx context.Context) (string, string, error) {
	s.mu.Lock()
	tok := s.accessToken
	exp := s.expiresAt
	sess := s.session
	s.mu.Unlock()

	if tok != "" && time.Until(exp) > 2*time.Minute && sess != nil {
		return tok, sess.UserID, nil
	}
	if sess == nil || sess.RefreshToken == "" {
		loaded, err := s.store.Load()
		if err != nil || loaded == nil || loaded.RefreshToken == "" {
			return "", "", errors.New("no has iniciado sesión en tu Cuenta CraftDeck")
		}
		sess = loaded
		s.mu.Lock()
		s.session = sess
		s.mu.Unlock()
	}

	supaURL, pubKey := s.ensureConfig(ctx)
	bodyBytes, _ := json.Marshal(map[string]string{"refresh_token": sess.RefreshToken})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, supaURL+"/auth/v1/token?grant_type=refresh_token", bytes.NewReader(bodyBytes))
	if err != nil {
		return "", "", err
	}
	req.Header.Set("apikey", pubKey)
	req.Header.Set("Content-Type", "application/json")

	resp, err := s.httpClient.Do(req)
	if err != nil {
		return "", "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return "", "", fmt.Errorf("error renovando sesión (HTTP %d): %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	var tokenResp struct {
		AccessToken  string           `json:"access_token"`
		RefreshToken string           `json:"refresh_token"`
		ExpiresIn    int64            `json:"expires_in"`
		ExpiresAt    int64            `json:"expires_at"`
		User         supabaseAuthUser `json:"user"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxAPIResponseBytes)).Decode(&tokenResp); err != nil {
		return "", "", err
	}
	if tokenResp.AccessToken == "" || tokenResp.RefreshToken == "" {
		return "", "", errors.New("respuesta de renovación de sesión inválida")
	}

	newSess := &storedSession{
		RefreshToken: tokenResp.RefreshToken,
		UserID:       sess.UserID,
		Email:        sess.Email,
	}
	if tokenResp.User.ID != "" {
		newSess.UserID = tokenResp.User.ID
	}
	if tokenResp.User.Email != "" {
		newSess.Email = tokenResp.User.Email
	}
	_ = s.store.Save(*newSess)

	newExp := time.Now().Add(time.Duration(max(tokenResp.ExpiresIn, 300)) * time.Second)
	if tokenResp.ExpiresAt > 0 {
		newExp = time.Unix(tokenResp.ExpiresAt, 0)
	}

	s.mu.Lock()
	s.session = newSess
	s.accessToken = tokenResp.AccessToken
	s.expiresAt = newExp
	s.mu.Unlock()

	return tokenResp.AccessToken, newSess.UserID, nil
}

// RefreshProfile reloads the user's profile and latest Cloud Sync timestamp from Supabase.
func (s *Service) RefreshProfile(ctx context.Context) (model.AccountStatus, error) {
	token, userID, err := s.GetAccessToken(ctx)
	if err != nil {
		return s.Status(), err
	}
	s.mu.Lock()
	email := ""
	if s.session != nil {
		email = s.session.Email
	}
	s.mu.Unlock()
	if _, err := s.refreshProfileWithToken(ctx, token, userID, email); err != nil {
		return s.Status(), err
	}
	return s.Status(), nil
}

func (s *Service) refreshProfileWithToken(ctx context.Context, accessToken, userID, email string) (*model.AccountProfile, error) {
	supaURL, pubKey := s.ensureConfig(ctx)
	endpoint := fmt.Sprintf("%s/rest/v1/profiles?id=eq.%s&select=id,username,display_name,avatar_url,minecraft_uuid,minecraft_username,discord_id,discord_username,role,badges,plan,ai_quota_tier,beta_channel", supaURL, url.QueryEscape(userID))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("apikey", pubKey)
	req.Header.Set("Authorization", "Bearer "+accessToken)
	req.Header.Set("Accept", "application/json")

	resp, err := s.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("error cargando perfil (HTTP %d)", resp.StatusCode)
	}
	var rows []struct {
		ID                string   `json:"id"`
		Username          *string  `json:"username"`
		DisplayName       string   `json:"display_name"`
		AvatarURL         string   `json:"avatar_url"`
		MinecraftUUID     *string  `json:"minecraft_uuid"`
		MinecraftUsername *string  `json:"minecraft_username"`
		DiscordID         *string  `json:"discord_id"`
		DiscordUsername   *string  `json:"discord_username"`
		Role              string   `json:"role"`
		Badges            []string `json:"badges"`
		Plan              string   `json:"plan"`
		AIQuotaTier       string   `json:"ai_quota_tier"`
		BetaChannel       bool     `json:"beta_channel"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxAPIResponseBytes)).Decode(&rows); err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, errors.New("perfil no encontrado en Supabase")
	}
	row := rows[0]
	prof := &model.AccountProfile{
		ID:          row.ID,
		Email:       email,
		DisplayName: row.DisplayName,
		AvatarURL:   row.AvatarURL,
		Role:        row.Role,
		Badges:      row.Badges,
		Plan:        row.Plan,
		AIQuotaTier: row.AIQuotaTier,
		BetaChannel: row.BetaChannel,
	}
	if row.Username != nil {
		prof.Username = *row.Username
	}
	if row.MinecraftUUID != nil {
		prof.MinecraftUUID = *row.MinecraftUUID
	}
	if row.MinecraftUsername != nil {
		prof.MinecraftUsername = *row.MinecraftUsername
	}
	if row.DiscordID != nil {
		prof.DiscordID = *row.DiscordID
	}
	if row.DiscordUsername != nil {
		prof.DiscordUsername = *row.DiscordUsername
	}

	// Best-effort read of latest Cloud Sync timestamp.
	if syncAt := s.fetchLastSyncTimestamp(ctx, supaURL, pubKey, accessToken, userID); syncAt != "" {
		prof.LastSyncAt = syncAt
	}

	s.saveProfileToSettings(prof)
	return prof, nil
}

func (s *Service) saveProfileToSettings(prof *model.AccountProfile) {
	s.mu.Lock()
	s.profile = prof
	if prof != nil {
		s.lastSyncAt = prof.LastSyncAt
	} else {
		s.lastSyncAt = ""
	}
	s.mu.Unlock()

	if s.hooks.GetSettings != nil && s.hooks.SaveSettings != nil {
		cfg := s.hooks.GetSettings()
		if prof != nil {
			cp := *prof
			cfg.AccountProfile = &cp
			if prof.BetaChannel {
				cfg.UpdateChannel = "beta"
			} else {
				cfg.UpdateChannel = "stable"
			}
			if strings.TrimSpace(cfg.UserNickname) == "" && strings.TrimSpace(prof.MinecraftUsername) != "" {
				cfg.UserNickname = prof.MinecraftUsername
			}
		} else {
			cfg.AccountProfile = nil
			cfg.UpdateChannel = "stable"
		}
		_, _ = s.hooks.SaveSettings(cfg)
	}
	s.emitStatus()
}

func (s *Service) patchProfile(ctx context.Context, fields map[string]any) error {
	token, userID, err := s.GetAccessToken(ctx)
	if err != nil {
		return err
	}
	supaURL, pubKey := s.ensureConfig(ctx)
	fields["updated_at"] = time.Now().UTC().Format(time.RFC3339)
	rawBody, err := json.Marshal(fields)
	if err != nil {
		return err
	}
	endpoint := fmt.Sprintf("%s/rest/v1/profiles?id=eq.%s", supaURL, url.QueryEscape(userID))
	req, err := http.NewRequestWithContext(ctx, http.MethodPatch, endpoint, bytes.NewReader(rawBody))
	if err != nil {
		return err
	}
	req.Header.Set("apikey", pubKey)
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Prefer", "return=minimal")

	resp, err := s.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("no se pudo actualizar el perfil (HTTP %d): %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	return nil
}

// LinkMinecraft verifies a Java Edition username via the CraftDeck portal Mojang proxy and links it to the user's profile.
func (s *Service) LinkMinecraft(ctx context.Context, username string) (model.AccountStatus, error) {
	clean := strings.TrimSpace(username)
	if !mcUsernameRe.MatchString(clean) {
		return s.Status(), errors.New("nombre de usuario de Minecraft inválido (3-16 caracteres alfanuméricos o _)")
	}
	if _, _, err := s.GetAccessToken(ctx); err != nil {
		return s.Status(), err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.portalBaseURL+"/api/minecraft-profile?username="+url.QueryEscape(clean), nil)
	if err != nil {
		return s.Status(), err
	}
	resp, err := s.httpClient.Do(req)
	if err != nil {
		return s.Status(), err
	}
	defer resp.Body.Close()
	var mcData struct {
		UUID     string `json:"uuid"`
		Username string `json:"username"`
		Error    string `json:"error"`
	}
	_ = json.NewDecoder(io.LimitReader(resp.Body, 16*1024)).Decode(&mcData)
	if resp.StatusCode != http.StatusOK || mcData.UUID == "" {
		if mcData.Error != "" {
			return s.Status(), errors.New(mcData.Error)
		}
		return s.Status(), fmt.Errorf("no se encontró el jugador %q en Mojang", clean)
	}

	if err := s.patchProfile(ctx, map[string]any{
		"minecraft_uuid":     mcData.UUID,
		"minecraft_username": mcData.Username,
	}); err != nil {
		return s.Status(), err
	}
	return s.RefreshProfile(ctx)
}

// UnlinkMinecraft clears the linked Minecraft UUID and username from the user's profile.
func (s *Service) UnlinkMinecraft(ctx context.Context) (model.AccountStatus, error) {
	if err := s.patchProfile(ctx, map[string]any{
		"minecraft_uuid":     nil,
		"minecraft_username": nil,
	}); err != nil {
		return s.Status(), err
	}
	return s.RefreshProfile(ctx)
}

// SetBetaChannel toggles the user's update channel ("stable" | "beta") in Supabase and local settings.
func (s *Service) SetBetaChannel(ctx context.Context, enabled bool) (model.AccountStatus, error) {
	if err := s.patchProfile(ctx, map[string]any{
		"beta_channel": enabled,
	}); err != nil {
		return s.Status(), err
	}
	return s.RefreshProfile(ctx)
}

// Logout revokes the remote session best-effort, wipes OS secure storage, and resets local account state.
func (s *Service) Logout(ctx context.Context) error {
	s.mu.Lock()
	tok := s.accessToken
	s.accessToken = ""
	s.expiresAt = time.Time{}
	s.session = nil
	s.mu.Unlock()

	if tok != "" {
		supaURL, pubKey := s.ensureConfig(ctx)
		lctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		req, err := http.NewRequestWithContext(lctx, http.MethodPost, supaURL+"/auth/v1/logout", nil)
		if err == nil {
			req.Header.Set("apikey", pubKey)
			req.Header.Set("Authorization", "Bearer "+tok)
			if resp, derr := s.httpClient.Do(req); derr == nil {
				_ = resp.Body.Close()
			}
		}
		cancel()
	}

	_ = s.store.Clear()
	s.saveProfileToSettings(nil)
	return nil
}
