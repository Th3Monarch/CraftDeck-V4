package scheduler

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/safenet"
)

var (
	discordWebhookHosts = []string{"discord.com", "discordapp.com", "canary.discord.com", "ptb.discord.com"}
	discordHTTPClient   = &http.Client{
		Timeout:       12 * time.Second,
		Transport:     safenet.NewSafeTransport(10 * time.Second),
		CheckRedirect: safenet.CheckRedirect(discordWebhookHosts),
	}
)

// DiscordEmbedOptions customizes the Discord webhook identity and embed styling.
type DiscordEmbedOptions struct {
	Username  string
	AvatarURL string
	ColorHex  string // Optional #RRGGBB override
}

// ValidateDiscordWebhook checks that rawURL is an HTTPS Discord webhook endpoint.
func ValidateDiscordWebhook(rawURL string) error {
	clean := strings.TrimSpace(rawURL)
	if clean == "" {
		return errors.New("la URL del webhook está vacía")
	}
	u, err := url.Parse(clean)
	if err != nil || !strings.EqualFold(u.Scheme, "https") {
		return errors.New("la URL debe usar https://")
	}
	if u.User != nil {
		return errors.New("la URL del webhook no puede contener credenciales embebidas")
	}
	host := strings.ToLower(u.Hostname())
	allowed := safenet.HostMatchesAllowlist(host, discordWebhookHosts)
	if !allowed || !strings.HasPrefix(u.Path, "/api/webhooks/") {
		return errors.New("introduce una URL válida de webhook de Discord (https://discord.com/api/webhooks/...)")
	}
	return nil
}

// ParseHexColor converts "#RRGGBB" into a 24-bit integer for Discord embeds, falling back to fallbackColor.
func ParseHexColor(hexStr string, fallbackColor int) int {
	s := strings.TrimPrefix(strings.TrimSpace(hexStr), "#")
	if len(s) != 6 {
		return fallbackColor
	}
	v, err := strconv.ParseInt(s, 16, 32)
	if err != nil {
		return fallbackColor
	}
	return int(v)
}

// FormatTemplate replaces {key} placeholders safely, falling back to defaultText if tpl is blank.
func FormatTemplate(tpl, defaultText string, vars map[string]string) string {
	out := strings.TrimSpace(tpl)
	if out == "" {
		out = defaultText
	}
	for k, v := range vars {
		out = strings.ReplaceAll(out, "{"+k+"}", v)
	}
	return out
}

// SendDiscordEmbed posts a rich embed notification to a validated Discord webhook URL.
func SendDiscordEmbed(ctx context.Context, webhookURL, title, description string, color int) error {
	return SendDiscordEmbedCustom(ctx, webhookURL, title, description, color, DiscordEmbedOptions{})
}

// SendDiscordEmbedCustom posts a customized rich embed notification to a validated Discord webhook URL.
func SendDiscordEmbedCustom(ctx context.Context, webhookURL, title, description string, defaultColor int, opts DiscordEmbedOptions) error {
	if err := ValidateDiscordWebhook(webhookURL); err != nil {
		return err
	}
	username := strings.TrimSpace(opts.Username)
	if username == "" {
		username = "CraftDeck Server Manager"
	}
	embedColor := ParseHexColor(opts.ColorHex, defaultColor)

	payload := map[string]any{
		"username": username,
		"embeds": []map[string]any{
			{
				"title":       title,
				"description": description,
				"color":       embedColor,
				"timestamp":   time.Now().UTC().Format(time.RFC3339),
			},
		},
	}
	if av := strings.TrimSpace(opts.AvatarURL); strings.HasPrefix(av, "https://") {
		if u, err := url.Parse(av); err == nil && u.Hostname() != "" {
			payload["avatar_url"] = av
		}
	}

	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}

	var lastErr error
	for attempt := 0; attempt < 3; attempt++ {
		reqCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, strings.TrimSpace(webhookURL), bytes.NewReader(body))
		if err != nil {
			cancel()
			return errors.New("no se pudo preparar la petición al webhook de Discord")
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("User-Agent", "CraftDeck/4.1")

		resp, err := discordHTTPClient.Do(req)
		cancel()
		if err != nil {
			// Never include raw webhook URL/token in error messages
			lastErr = errors.New("error de red enviando notificación a Discord")
		} else {
			_ = resp.Body.Close()
			if resp.StatusCode >= 200 && resp.StatusCode < 300 {
				return nil
			}
			lastErr = fmt.Errorf("Discord respondió HTTP %d", resp.StatusCode)
			if resp.StatusCode != http.StatusTooManyRequests && resp.StatusCode < 500 {
				return lastErr
			}
			wait := time.Duration(attempt+1) * 800 * time.Millisecond
			if ra := resp.Header.Get("Retry-After"); ra != "" {
				if secs, perr := strconv.Atoi(strings.TrimSpace(ra)); perr == nil && secs > 0 && secs <= 5 {
					wait = time.Duration(secs) * time.Second
				}
			}
			t := time.NewTimer(wait)
			select {
			case <-ctx.Done():
				t.Stop()
				return ctx.Err()
			case <-t.C:
			}
			continue
		}

		t := time.NewTimer(time.Duration(attempt+1) * 600 * time.Millisecond)
		select {
		case <-ctx.Done():
			t.Stop()
			return ctx.Err()
		case <-t.C:
		}
	}
	return lastErr
}
