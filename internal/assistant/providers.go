// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Manuel Guia (Th3Monarch) <craftdeckv4@gmail.com>

package assistant

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/model"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/paths"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/safenet"
)

const (
	// DefaultProxyURL points to CraftDeck's official zero-RAM Cloudflare Workers AI proxy on Vercel.
	DefaultProxyURL = "https://craftdeck.space/api/ai"
	// DefaultFreeModelID is the verified fast Cloudflare Workers AI default model.
	DefaultFreeModelID = "@cf/meta/llama-4-scout-17b-16e-instruct"

	cloudUserAgent = "CraftDeck/4.2 (https://github.com/Th3Monarch/CraftDeck-V4)"
	modelsCacheTTL = 10 * time.Minute
)

var (
	// CloudAllowedHosts restricts redirects for outbound assistant requests via safenet.
	CloudAllowedHosts = []string{"craftdeck.space", "craftdeck-minecraft.vercel.app"}
	cfModelIDRe       = regexp.MustCompile(`^@cf/[a-zA-Z0-9._-]+/[a-zA-Z0-9._-]+$`)
)

// IsValidFreeModelID reports whether id matches a valid Cloudflare Workers AI @cf/ model identifier.
func IsValidFreeModelID(id string) bool {
	return cfModelIDRe.MatchString(strings.TrimSpace(id))
}

// FallbackFreeModels returns the curated list of live-verified Cloudflare Workers AI models.
func FallbackFreeModels() []model.AssistantFreeModel {
	return []model.AssistantFreeModel{
		{ID: DefaultFreeModelID, Name: "Meta: Llama 4 Scout 17B", Provider: "meta", ContextLength: 131000, Recommended: true},
		{ID: "@cf/meta/llama-3.3-70b-instruct-fp8-fast", Name: "Meta: Llama 3.3 70B FP8 Fast", Provider: "meta", ContextLength: 24000},
		{ID: "@cf/mistralai/mistral-small-3.1-24b-instruct", Name: "Mistral: Small 3.1 24B", Provider: "mistralai", ContextLength: 128000},
		{ID: "@cf/qwen/qwen3.8-27b", Name: "Qwen: Qwen 3.8 27B", Provider: "qwen", ContextLength: 262144},
		{ID: "@cf/google/gemma-4-26b-a4b-it", Name: "Google: Gemma 4 26B A4B", Provider: "google", ContextLength: 256000},
		{ID: "@cf/ibm-granite/granite-4.0-h-micro", Name: "IBM: Granite 4.0 Micro", Provider: "ibm-granite", ContextLength: 131000},
		{ID: "@cf/meta/llama-3.1-8b-instruct-fp8-fast", Name: "Meta: Llama 3.1 8B FP8 Fast", Provider: "meta", ContextLength: 128000},
	}
}

func newCloudHTTPClient(timeout time.Duration) *http.Client {
	return &http.Client{
		Timeout:       timeout,
		Transport:     safenet.NewSafeTransport(45 * time.Second),
		CheckRedirect: safenet.CheckRedirect(CloudAllowedHosts),
	}
}

func providerRank(id string) int {
	switch {
	case id == DefaultFreeModelID:
		return 0
	case strings.HasPrefix(id, "@cf/meta/"):
		return 1
	case strings.HasPrefix(id, "@cf/mistralai/"):
		return 2
	case strings.HasPrefix(id, "@cf/qwen/"):
		return 3
	case strings.HasPrefix(id, "@cf/google/"):
		return 4
	case strings.HasPrefix(id, "@cf/ibm-granite/"):
		return 5
	default:
		return 6
	}
}

func sortFreeModels(models []model.AssistantFreeModel) {
	sort.SliceStable(models, func(i, j int) bool {
		ri, rj := providerRank(models[i].ID), providerRank(models[j].ID)
		if ri != rj {
			return ri < rj
		}
		return strings.ToLower(models[i].Name) < strings.ToLower(models[j].Name)
	})
}

// FetchFreeModels fetches curated Cloudflare Workers AI models from CraftDeck's proxy, falling back cleanly if offline.
func FetchFreeModels(ctx context.Context, client *http.Client, proxyModelsURL string) []model.AssistantFreeModel {
	if client == nil {
		client = newCloudHTTPClient(10 * time.Second)
	}
	if proxyModelsURL != "" {
		if list, ok := fetchProxyModels(ctx, client, proxyModelsURL); ok && len(list) > 0 {
			return list
		}
	}
	return FallbackFreeModels()
}

func fetchProxyModels(ctx context.Context, client *http.Client, endpoint string) ([]model.AssistantFreeModel, bool) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, false
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", cloudUserAgent)

	resp, err := client.Do(req)
	if err != nil {
		return nil, false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, false
	}
	var payload struct {
		Models []model.AssistantFreeModel `json:"models"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 2*1024*1024)).Decode(&payload); err != nil {
		return nil, false
	}
	out := make([]model.AssistantFreeModel, 0, len(payload.Models))
	seen := make(map[string]bool)
	for _, m := range payload.Models {
		if !IsValidFreeModelID(m.ID) || seen[m.ID] {
			continue
		}
		seen[m.ID] = true
		m.Recommended = m.ID == DefaultFreeModelID
		if m.Name == "" {
			m.Name = m.ID
		}
		if m.Provider == "" {
			parts := strings.Split(m.ID, "/")
			if len(parts) >= 2 {
				m.Provider = parts[1]
			}
		}
		out = append(out, m)
	}
	if len(out) == 0 {
		return nil, false
	}
	sortFreeModels(out)
	return out, true
}

type proxyChatRequest struct {
	Model         string                       `json:"model"`
	Language      string                       `json:"language"`
	SystemContext string                       `json:"systemContext,omitempty"`
	Messages      []model.AssistantChatMessage `json:"messages"`
}

type proxyChatResponse struct {
	Reply string                    `json:"reply"`
	Model string                    `json:"model"`
	Error string                    `json:"error"`
	Quota *model.AssistantQuotaInfo `json:"quota,omitempty"`
}

// CallProxyChat sends a chat turn to CraftDeck's official zero-RAM Cloudflare Workers AI proxy on Vercel.
func CallProxyChat(
	ctx context.Context,
	client *http.Client,
	proxyURL string,
	modelID string,
	lang string,
	systemContext string,
	history []model.AssistantChatMessage,
	userMsg string,
	bearerToken string,
) (reply, usedModel string, quota *model.AssistantQuotaInfo, err error) {
	if !IsValidFreeModelID(modelID) {
		modelID = DefaultFreeModelID
	}
	if client == nil {
		client = newCloudHTTPClient(45 * time.Second)
	}

	msgs := make([]model.AssistantChatMessage, 0, len(history)+1)
	start := 0
	if len(history) > 6 {
		start = len(history) - 6
	}
	for _, h := range history[start:] {
		role := strings.ToLower(strings.TrimSpace(h.Role))
		if role != "user" && role != "assistant" {
			continue
		}
		content := strings.TrimSpace(h.Content)
		if content == "" {
			continue
		}
		if len(content) > 1500 {
			content = content[:1500]
		}
		msgs = append(msgs, model.AssistantChatMessage{Role: role, Content: content})
	}
	if len(userMsg) > 1500 {
		userMsg = userMsg[:1500]
	}
	msgs = append(msgs, model.AssistantChatMessage{Role: "user", Content: userMsg})

	body, err := json.Marshal(proxyChatRequest{
		Model:         modelID,
		Language:      lang,
		SystemContext: systemContext,
		Messages:      msgs,
	})
	if err != nil {
		return "", "", nil, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, proxyURL, bytes.NewReader(body))
	if err != nil {
		return "", "", nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", cloudUserAgent)
	if tok := strings.TrimSpace(bearerToken); tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}

	resp, err := client.Do(req)
	if err != nil {
		return "", "", nil, err
	}
	defer resp.Body.Close()

	var parsed proxyChatResponse
	_ = json.NewDecoder(io.LimitReader(resp.Body, 256*1024)).Decode(&parsed)

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg := strings.TrimSpace(parsed.Error)
		if msg == "" {
			msg = fmt.Sprintf("HTTP %d", resp.StatusCode)
		}
		return "", "", nil, errors.New(msg)
	}

	replyText := stripThinkTags(parsed.Reply)
	if replyText == "" {
		return "", "", nil, errors.New("respuesta vacía del servicio IA")
	}
	used := strings.TrimSpace(parsed.Model)
	if used == "" {
		used = modelID
	}
	return replyText, used, parsed.Quota, nil
}

func stripThinkTags(s string) string {
	f := &thinkFilter{}
	out := f.push(s) + f.flush()
	return strings.TrimSpace(out)
}

// LegacyCacheDir returns the old local llama-server cache directory (AppConfigDir()/tools/ai).
func LegacyCacheDir() (string, error) {
	dir, err := paths.AppConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "tools", "ai"), nil
}

// LegacyCacheSizeBytes measures bytes left behind by the removed local llama-server runtime/models.
func LegacyCacheSizeBytes() int64 {
	root, err := LegacyCacheDir()
	if err != nil {
		return 0
	}
	var total int64
	_ = filepath.WalkDir(root, func(_ string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if info, ierr := d.Info(); ierr == nil {
			total += info.Size()
		}
		return nil
	})
	return total
}

// ClearLegacyCache removes the old AppConfigDir()/tools/ai directory to reclaim disk space.
func ClearLegacyCache() error {
	root, err := LegacyCacheDir()
	if err != nil {
		return err
	}
	if err := os.RemoveAll(root); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// DetectLocalProviders probes loopback Ollama (11434) and LM Studio (1234) servers for reusable local models.
func DetectLocalProviders(ctx context.Context) []model.AssistantLocalProvider {
	type probeSpec struct {
		name      string
		baseURL   string
		ollamaTag bool
	}
	probes := []probeSpec{
		{name: "Ollama", baseURL: "http://127.0.0.1:11434", ollamaTag: true},
		{name: "LM Studio", baseURL: "http://127.0.0.1:1234", ollamaTag: false},
	}

	results := make([]model.AssistantLocalProvider, len(probes))
	var wg sync.WaitGroup
	for i, ps := range probes {
		wg.Add(1)
		go func(idx int, p probeSpec) {
			defer wg.Done()
			res := model.AssistantLocalProvider{Name: p.name, BaseURL: p.baseURL}
			pctx, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
			defer cancel()

			client := newLoopbackHTTPClient(1500 * time.Millisecond)
			if p.ollamaTag {
				if models, ok := fetchOllamaTags(pctx, client, p.baseURL+"/api/tags"); ok {
					res.Reachable = true
					res.Models = models
					results[idx] = res
					return
				}
			}
			if models, ok := fetchOpenAIModels(pctx, client, p.baseURL+"/v1/models"); ok {
				res.Reachable = true
				res.Models = models
			}
			results[idx] = res
		}(i, ps)
	}
	wg.Wait()
	return results
}

func fetchOllamaTags(ctx context.Context, client *http.Client, targetURL string) ([]string, bool) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return nil, false
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, false
	}
	var payload struct {
		Models []struct {
			Name string `json:"name"`
		} `json:"models"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 512*1024)).Decode(&payload); err != nil {
		return nil, false
	}
	out := make([]string, 0, len(payload.Models))
	for _, m := range payload.Models {
		if m.Name != "" {
			out = append(out, m.Name)
		}
	}
	return out, true
}

func fetchOpenAIModels(ctx context.Context, client *http.Client, targetURL string) ([]string, bool) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return nil, false
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, false
	}
	var payload struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 512*1024)).Decode(&payload); err != nil {
		return nil, false
	}
	out := make([]string, 0, len(payload.Data))
	for _, d := range payload.Data {
		if d.ID != "" {
			out = append(out, d.ID)
		}
	}
	return out, true
}
