// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Manuel Guia (Th3Monarch) <craftdeckv4@gmail.com>

package assistant

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// ValidateLoopbackURL guarantees local inference HTTP requests only ever talk to loopback hosts.
func ValidateLoopbackURL(raw string) (*url.URL, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, errors.New("URL local vacía")
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return nil, fmt.Errorf("URL inválida: %w", err)
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return nil, fmt.Errorf("esquema no permitido para IA local: %s", u.Scheme)
	}
	if u.User != nil {
		return nil, errors.New("la URL no puede incluir credenciales embebidas")
	}
	host := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	if host != "127.0.0.1" && host != "localhost" && host != "::1" {
		return nil, fmt.Errorf("solo se permiten servidores locales (127.0.0.1 / localhost): recibido %s", host)
	}
	u.Path = strings.TrimRight(u.Path, "/")
	u.RawQuery = ""
	u.Fragment = ""
	return u, nil
}

func newLoopbackHTTPClient(timeout time.Duration) *http.Client {
	return &http.Client{
		Timeout: timeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 3 {
				return errors.New("demasiadas redirecciones")
			}
			_, err := ValidateLoopbackURL(req.URL.String())
			return err
		},
	}
}

type openAIChatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type openAIChatRequest struct {
	Model              string              `json:"model,omitempty"`
	Messages           []openAIChatMessage `json:"messages"`
	Stream             bool                `json:"stream"`
	Temperature        float64             `json:"temperature"`
	MaxTokens          int                 `json:"max_tokens"`
	ChatTemplateKwargs map[string]any      `json:"chat_template_kwargs,omitempty"`
}

type openAIStreamChunk struct {
	Choices []struct {
		Delta struct {
			Content string `json:"content"`
		} `json:"delta"`
		FinishReason string `json:"finish_reason"`
	} `json:"choices"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error,omitempty"`
}

// thinkFilter strips <think>...</think> blocks emitted by reasoning models that ignore enable_thinking=false.
type thinkFilter struct {
	inThink bool
	buf     strings.Builder
}

func (f *thinkFilter) push(chunk string) string {
	f.buf.WriteString(chunk)
	var out strings.Builder
	for {
		s := f.buf.String()
		if !f.inThink {
			idx := strings.Index(s, "<think>")
			if idx >= 0 {
				out.WriteString(s[:idx])
				f.buf.Reset()
				f.buf.WriteString(s[idx+len("<think>"):])
				f.inThink = true
				continue
			}
			// Keep a short tail in case "<think>" splits across SSE chunks.
			safeLen := len(s)
			for k := 1; k < len("<think>") && k <= len(s); k++ {
				if strings.HasPrefix("<think>", s[len(s)-k:]) {
					safeLen = len(s) - k
					break
				}
			}
			out.WriteString(s[:safeLen])
			f.buf.Reset()
			f.buf.WriteString(s[safeLen:])
			break
		} else {
			idx := strings.Index(s, "</think>")
			if idx >= 0 {
				f.buf.Reset()
				rest := strings.TrimLeft(s[idx+len("</think>"):], "\r\n")
				f.buf.WriteString(rest)
				f.inThink = false
				continue
			}
			// Keep a tiny tail in case "</think>" splits across chunks.
			if len(s) > len("</think>") {
				f.buf.Reset()
				f.buf.WriteString(s[len(s)-len("</think>"):])
			}
			break
		}
	}
	return out.String()
}

func (f *thinkFilter) flush() string {
	if f.inThink {
		f.buf.Reset()
		return ""
	}
	rem := f.buf.String()
	f.buf.Reset()
	return rem
}

// StreamChatCompletion calls an OpenAI-compatible loopback endpoint with streaming SSE.
func StreamChatCompletion(
	ctx context.Context,
	baseURL string,
	apiKey string,
	modelName string,
	messages []openAIChatMessage,
	onDelta func(string),
) error {
	u, err := ValidateLoopbackURL(baseURL)
	if err != nil {
		return err
	}
	endpoint := u.String()
	if !strings.HasSuffix(endpoint, "/v1") {
		endpoint += "/v1"
	}
	endpoint += "/chat/completions"

	payload := openAIChatRequest{
		Model:       modelName,
		Messages:    messages,
		Stream:      true,
		Temperature: 0.35,
		MaxTokens:   768,
		ChatTemplateKwargs: map[string]any{
			"enable_thinking": false,
		},
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	if apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+apiKey)
	}

	client := newLoopbackHTTPClient(0) // governed by ctx
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		errBody, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		return fmt.Errorf("el servidor IA local respondió HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(errBody)))
	}
	return parseOpenAISSE(resp.Body, onDelta)
}

func parseOpenAISSE(body io.Reader, onDelta func(string)) error {
	scanner := bufio.NewScanner(body)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	filter := &thinkFilter{}

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, ":") {
			continue
		}
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "[DONE]" {
			break
		}
		var chunk openAIStreamChunk
		if err := json.Unmarshal([]byte(data), &chunk); err != nil {
			continue
		}
		if chunk.Error != nil && chunk.Error.Message != "" {
			return errors.New(chunk.Error.Message)
		}
		if len(chunk.Choices) > 0 && chunk.Choices[0].Delta.Content != "" {
			cleaned := filter.push(chunk.Choices[0].Delta.Content)
			if cleaned != "" && onDelta != nil {
				onDelta(cleaned)
			}
		}
	}
	if err := scanner.Err(); err != nil && !errors.Is(err, context.Canceled) {
		return err
	}
	if tail := filter.flush(); tail != "" && onDelta != nil {
		onDelta(tail)
	}
	return nil
}
