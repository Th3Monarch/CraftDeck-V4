// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Manuel Guia (Th3Monarch) <craftdeckv4@gmail.com>

package discord

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/model"
)

// GeneratePKCE produces a cryptographic OAuth2 PKCE verifier, S256 challenge, and anti-CSRF state token.
func GeneratePKCE() (verifier, challenge, state string, err error) {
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

func oauthPageHTML(lang string, ok bool, message string) string {
	title := "CraftDeck"
	sub := message
	color := "#ef4444"
	if ok {
		color = "#10b981"
		switch lang {
		case "en":
			title = "Connected to Discord"
			sub = "Your Discord profile is now linked in CraftDeck. You can close this tab."
		case "pt":
			title = "Conectado ao Discord"
			sub = "Seu perfil do Discord foi vinculado ao CraftDeck. Você já pode fechar esta aba."
		case "fr":
			title = "Connecté à Discord"
			sub = "Votre profil Discord est maintenant lié à CraftDeck. Vous pouvez fermer cet onglet."
		case "de":
			title = "Mit Discord verbunden"
			sub = "Dein Discord-Profil ist jetzt mit CraftDeck verknüpft. Du kannst diesen Tab schließen."
		default:
			title = "Conectado a Discord"
			sub = "Tu perfil de Discord ya está vinculado en CraftDeck. Puedes cerrar esta pestaña."
		}
	}
	return fmt.Sprintf(`<!doctype html><html><head><meta charset="utf-8"><title>%s</title>
<style>
body{margin:0;height:100vh;display:flex;align-items:center;justify-content:center;background:#0d1117;color:#e6edf3;font-family:system-ui,-apple-system,sans-serif;}
.card{max-width:420px;padding:32px;border-radius:16px;background:#161b22;border:1px solid #30363d;text-align:center;}
.dot{width:14px;height:14px;border-radius:50%%;background:%s;margin:0 auto 14px;box-shadow:0 0 14px %s;}
h1{font-size:20px;margin:0 0 10px;}p{font-size:14px;color:#9da7b3;line-height:1.5;margin:0;}
</style></head><body><div class="card"><div class="dot"></div><h1>%s</h1><p>%s</p></div></body></html>`,
		html.EscapeString(title), color, color, html.EscapeString(title), html.EscapeString(sub))
}

// Login runs an OAuth2 Authorization Code + PKCE flow in the user's default browser
// without needing a client_secret. Only the public profile is saved (never the access token).
func (s *Service) Login(ctx context.Context) (model.DiscordProfile, error) {
	s.mu.Lock()
	if s.loginActive {
		s.mu.Unlock()
		return model.DiscordProfile{}, errors.New("ya hay un inicio de sesión de Discord en curso")
	}
	s.loginActive = true
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.loginActive = false
		s.mu.Unlock()
	}()

	lang := "es"
	if s.hooks.GetSettings != nil {
		if l := s.hooks.GetSettings().Language; l != "" {
			lang = l
		}
	}

	verifier, challenge, state, err := GeneratePKCE()
	if err != nil {
		return model.DiscordProfile{}, fmt.Errorf("error generando PKCE: %w", err)
	}

	ln, err := net.Listen("tcp", OAuthCallbackAddr)
	if err != nil {
		return model.DiscordProfile{}, fmt.Errorf("no se pudo abrir el puerto local %s para Discord OAuth: %w", OAuthCallbackAddr, err)
	}

	type cbResult struct {
		code string
		err  error
	}
	resCh := make(chan cbResult, 1)

	mux := http.NewServeMux()
	mux.HandleFunc("/discord/callback", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		q := r.URL.Query()
		if q.Get("error") != "" {
			msg := q.Get("error_description")
			if msg == "" {
				msg = q.Get("error")
			}
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, oauthPageHTML(lang, false, msg))
			select {
			case resCh <- cbResult{err: fmt.Errorf("autorización cancelada: %s", msg)}:
			default:
			}
			return
		}
		if q.Get("state") != state {
			w.WriteHeader(http.StatusForbidden)
			_, _ = io.WriteString(w, oauthPageHTML(lang, false, "Invalid OAuth state"))
			select {
			case resCh <- cbResult{err: errors.New("estado OAuth inválido (posible CSRF)")}:
			default:
			}
			return
		}
		code := strings.TrimSpace(q.Get("code"))
		if code == "" {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, oauthPageHTML(lang, false, "Missing authorization code"))
			select {
			case resCh <- cbResult{err: errors.New("Discord no devolvió código de autorización")}:
			default:
			}
			return
		}
		_, _ = io.WriteString(w, oauthPageHTML(lang, true, ""))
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
	params.Set("response_type", "code")
	params.Set("client_id", s.clientID)
	params.Set("redirect_uri", OAuthRedirectURI)
	params.Set("scope", "identify")
	params.Set("state", state)
	params.Set("code_challenge", challenge)
	params.Set("code_challenge_method", "S256")
	authURL := discordAuthorizeURL + "?" + params.Encode()

	if s.hooks.OpenBrowser != nil {
		s.hooks.OpenBrowser(authURL)
	}

	waitCtx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()

	var code string
	select {
	case cb := <-resCh:
		if cb.err != nil {
			return model.DiscordProfile{}, cb.err
		}
		code = cb.code
	case <-waitCtx.Done():
		return model.DiscordProfile{}, errors.New("tiempo de espera agotado esperando el login de Discord")
	}

	accessToken, err := s.exchangePKCECode(waitCtx, code, verifier)
	if err != nil {
		return model.DiscordProfile{}, err
	}
	profile, err := s.fetchDiscordUser(waitCtx, accessToken)
	if err != nil {
		return model.DiscordProfile{}, err
	}
	profile.ConnectedVia = "oauth"
	profile.ConnectedAt = time.Now().UTC().Format(time.RFC3339)

	if s.hooks.GetSettings != nil && s.hooks.SaveSettings != nil {
		cfg := s.hooks.GetSettings()
		cp := profile
		cfg.DiscordProfile = &cp
		if _, err := s.hooks.SaveSettings(cfg); err != nil {
			return model.DiscordProfile{}, err
		}
	}
	s.emitStatus()
	s.SyncActivity()
	return profile, nil
}

func (s *Service) exchangePKCECode(ctx context.Context, code, verifier string) (string, error) {
	form := url.Values{}
	form.Set("client_id", s.clientID)
	form.Set("grant_type", "authorization_code")
	form.Set("code", code)
	form.Set("redirect_uri", OAuthRedirectURI)
	form.Set("code_verifier", verifier)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, discordTokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")

	resp, err := s.httpClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("error conectando con Discord OAuth: %w", err)
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("Discord OAuth rechazó el intercambio (HTTP %d): %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	var payload struct {
		AccessToken string `json:"access_token"`
	}
	if err := json.Unmarshal(body, &payload); err != nil || payload.AccessToken == "" {
		return "", errors.New("respuesta inválida de token desde Discord")
	}
	return payload.AccessToken, nil
}

func (s *Service) fetchDiscordUser(ctx context.Context, accessToken string) (model.DiscordProfile, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, discordMeURL, nil)
	if err != nil {
		return model.DiscordProfile{}, err
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	req.Header.Set("Accept", "application/json")

	resp, err := s.httpClient.Do(req)
	if err != nil {
		return model.DiscordProfile{}, fmt.Errorf("error obteniendo perfil de Discord: %w", err)
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return model.DiscordProfile{}, fmt.Errorf("Discord API respondió HTTP %d", resp.StatusCode)
	}
	var user struct {
		ID          string `json:"id"`
		Username    string `json:"username"`
		GlobalName  string `json:"global_name"`
		Avatar      string `json:"avatar"`
		AccentColor int    `json:"accent_color"`
	}
	if err := json.Unmarshal(body, &user); err != nil || user.ID == "" || user.Username == "" {
		return model.DiscordProfile{}, errors.New("no se pudo leer el perfil de Discord")
	}
	return model.DiscordProfile{
		ID:          user.ID,
		Username:    user.Username,
		GlobalName:  user.GlobalName,
		AvatarHash:  user.Avatar,
		AvatarURL:   BuildAvatarURL(user.ID, user.Avatar),
		AccentColor: user.AccentColor,
	}, nil
}
