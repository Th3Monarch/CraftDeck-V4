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
)

// ValidateDiscordWebhook checks that rawURL is an HTTPS Discord webhook endpoint.
func ValidateDiscordWebhook(rawURL string) error {
	clean := strings.TrimSpace(rawURL)
	if clean == "" {
		return errors.New("la URL del webhook está vacía")
	}
	u, err := url.Parse(clean)
	if err != nil || u.Scheme != "https" {
		return errors.New("la URL debe usar https://")
	}
	host := strings.ToLower(u.Hostname())
	allowed := host == "discord.com" || host == "discordapp.com" || host == "canary.discord.com" || host == "ptb.discord.com"
	if !allowed || !strings.HasPrefix(u.Path, "/api/webhooks/") {
		return errors.New("introduce una URL válida de webhook de Discord (https://discord.com/api/webhooks/...)")
	}
	return nil
}

// SendDiscordEmbed posts a rich embed notification to a validated Discord webhook URL.
func SendDiscordEmbed(ctx context.Context, webhookURL, title, description string, color int) error {
	if err := ValidateDiscordWebhook(webhookURL); err != nil {
		return err
	}
	payload := map[string]any{
		"username": "CraftDeck Server Manager",
		"embeds": []map[string]any{
			{
				"title":       title,
				"description": description,
				"color":       color,
				"timestamp":   time.Now().UTC().Format(time.RFC3339),
			},
		},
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
		req.Header.Set("User-Agent", "CraftDeck/4.0")

		resp, err := http.DefaultClient.Do(req)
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
