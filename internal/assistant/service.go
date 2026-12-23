// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Manuel Guia (Th3Monarch) <craftdeckv4@gmail.com>

package assistant

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/model"
)

// Hooks connects the assistant service to CraftDeck's live settings and server context.
type Hooks struct {
	GetSettings    func() model.AppSettings
	SaveSettings   func(model.AppSettings) (model.AppSettings, error)
	BuildContext   func(serverID, activeTab string) RuntimeSnapshot
	GetAuthToken   func(ctx context.Context) string
	OnChunk        func(model.AssistantChunkEvent)
	OnStatusChange func(model.AssistantStatus)
}

// Service orchestrates Layer 1 (Instant Offline Guide), Layer 2 (Cloudflare Workers AI via CraftDeck Vercel Proxy),
// and Layer 3 (optional loopback Ollama / LM Studio). Zero extra RAM or local downloads.
type Service struct {
	hooks       Hooks
	cloudClient *http.Client
	proxyURL    string

	modelsMu    sync.Mutex
	modelsCache []model.AssistantFreeModel
	modelsExp   time.Time

	quotaMu   sync.Mutex
	lastQuota *model.AssistantQuotaInfo

	genMu     sync.Mutex
	genCancel context.CancelFunc
}

// NewService constructs a lightweight zero-RAM assistant service.
func NewService(hooks Hooks) *Service {
	return &Service{
		hooks:       hooks,
		cloudClient: newCloudHTTPClient(45 * time.Second),
		proxyURL:    DefaultProxyURL,
	}
}

func (s *Service) emitStatus() {
	if s.hooks.OnStatusChange != nil {
		s.hooks.OnStatusChange(s.Status())
	}
}

// ClearQuotaCache clears the cached AI quota tier (e.g. on account login/logout) and notifies listeners.
func (s *Service) ClearQuotaCache() {
	s.quotaMu.Lock()
	s.lastQuota = nil
	s.quotaMu.Unlock()
	s.emitStatus()
}

// Status returns the current mode, selected Cloudflare Workers AI model, legacy cache bytes, and last known quota info.
func (s *Service) Status() model.AssistantStatus {
	var cfg model.AppSettings
	if s.hooks.GetSettings != nil {
		cfg = s.hooks.GetSettings()
	}
	mode := cfg.AssistantMode
	if mode != "cloud" && mode != "instant" && mode != "external" {
		mode = "cloud"
	}
	modelID := cfg.AssistantModelID
	if !IsValidFreeModelID(modelID) {
		modelID = DefaultFreeModelID
	}
	var quotaCopy *model.AssistantQuotaInfo
	s.quotaMu.Lock()
	if s.lastQuota != nil {
		q := *s.lastQuota
		quotaCopy = &q
	}
	s.quotaMu.Unlock()
	return model.AssistantStatus{
		Mode:             mode,
		ModelID:          modelID,
		ExternalURL:      cfg.AssistantExternalURL,
		ExternalModel:    cfg.AssistantExternalModel,
		LegacyCacheBytes: LegacyCacheSizeBytes(),
		Quota:            quotaCopy,
	}
}

// ListFreeModels returns curated Cloudflare Workers AI models (cached 10 min), falling back locally when offline.
func (s *Service) ListFreeModels(ctx context.Context, forceRefresh bool) []model.AssistantFreeModel {
	s.modelsMu.Lock()
	if !forceRefresh && len(s.modelsCache) > 0 && time.Now().Before(s.modelsExp) {
		out := make([]model.AssistantFreeModel, len(s.modelsCache))
		copy(out, s.modelsCache)
		s.modelsMu.Unlock()
		return out
	}
	s.modelsMu.Unlock()

	proxyModelsURL := ""
	if s.proxyURL != "" {
		proxyModelsURL = s.proxyURL + "?action=models"
	}
	list := FetchFreeModels(ctx, s.cloudClient, proxyModelsURL)

	s.modelsMu.Lock()
	s.modelsCache = list
	s.modelsExp = time.Now().Add(modelsCacheTTL)
	s.modelsMu.Unlock()

	out := make([]model.AssistantFreeModel, len(list))
	copy(out, list)
	return out
}

// DetectLocalProviders probes loopback Ollama (11434) and LM Studio (1234) servers.
func (s *Service) DetectLocalProviders(ctx context.Context) []model.AssistantLocalProvider {
	return DetectLocalProviders(ctx)
}

// ClearLegacyCache deletes any leftover files from the old local llama-server runtime in AppConfigDir()/tools/ai.
func (s *Service) ClearLegacyCache() error {
	err := ClearLegacyCache()
	s.emitStatus()
	return err
}

// CancelGeneration cancels an in-flight assistant response.
func (s *Service) CancelGeneration() {
	s.genMu.Lock()
	cancel := s.genCancel
	s.genMu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// Shutdown cancels any active generation cleanly.
func (s *Service) Shutdown() {
	s.CancelGeneration()
}

func (s *Service) emitChunk(ev model.AssistantChunkEvent) {
	if s.hooks.OnChunk != nil {
		s.hooks.OnChunk(ev)
	}
}

func normalizeAssistantLang(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "es", "en", "pt", "fr", "de":
		return strings.ToLower(strings.TrimSpace(raw))
	default:
		return ""
	}
}

func assistantMsg(lang, es, en, pt, fr, de string) string {
	switch lang {
	case "en":
		return en
	case "pt":
		return pt
	case "fr":
		return fr
	case "de":
		return de
	default:
		return es
	}
}

// SendMessage processes a user prompt via Cloudflare Workers AI (Vercel proxy), Instant Offline Guide, or loopback Ollama/LM Studio.
func (s *Service) SendMessage(ctx context.Context, req model.AssistantChatRequest) error {
	msg := strings.TrimSpace(req.Message)
	if msg == "" {
		return errors.New("escribe una pregunta primero")
	}
	if req.RequestID == "" {
		return errors.New("requestId vacío")
	}

	var cfg model.AppSettings
	if s.hooks.GetSettings != nil {
		cfg = s.hooks.GetSettings()
	}
	lang := normalizeAssistantLang(req.Language)
	if lang == "" {
		lang = normalizeAssistantLang(cfg.Language)
	}
	if lang == "" {
		lang = "es"
	}

	mode := req.ModeOverride
	if mode != "cloud" && mode != "instant" && mode != "external" {
		mode = cfg.AssistantMode
	}
	if mode != "cloud" && mode != "instant" && mode != "external" {
		mode = "cloud"
	}

	modelID := strings.TrimSpace(req.ModelID)
	if !IsValidFreeModelID(modelID) {
		modelID = strings.TrimSpace(cfg.AssistantModelID)
	}
	if !IsValidFreeModelID(modelID) {
		modelID = DefaultFreeModelID
	}

	var snap RuntimeSnapshot
	if s.hooks.BuildContext != nil {
		snap = s.hooks.BuildContext(req.ServerID, req.ActiveTab)
	}

	s.CancelGeneration()
	genCtx, cancel := context.WithCancel(ctx)
	s.genMu.Lock()
	s.genCancel = cancel
	s.genMu.Unlock()

	go func() {
		defer func() {
			cancel()
			s.genMu.Lock()
			s.genCancel = nil
			s.genMu.Unlock()
		}()

		switch mode {
		case "external":
			s.runExternal(genCtx, req, msg, lang, cfg, snap)
		case "instant":
			s.runInstant(req.RequestID, msg, lang, snap, "")
		default:
			s.runCloud(genCtx, req, msg, lang, modelID, cfg, snap)
		}
	}()
	return nil
}

func (s *Service) runInstant(reqID, msg, lang string, snap RuntimeSnapshot, warning string) {
	if prop, intro := TryDeterministicProposal(msg, lang, snap); prop != nil {
		s.emitChunk(model.AssistantChunkEvent{
			RequestID: reqID,
			Delta:     intro,
			Done:      true,
			ModeUsed:  "instant",
			Proposal:  prop,
			Warning:   warning,
		})
		return
	}
	ans, actions := AnswerInstant(msg, lang, snap)
	s.emitChunk(model.AssistantChunkEvent{
		RequestID: reqID,
		Delta:     ans,
		Done:      true,
		ModeUsed:  "instant",
		Actions:   actions,
		Warning:   warning,
	})
}

func buildOpenAIMessages(lang, userMsg string, history []model.AssistantChatMessage, snap RuntimeSnapshot) []openAIChatMessage {
	rag := BuildRAGSnippet(userMsg, lang)
	sysPrompt := BuildSystemPrompt(lang, snap, rag)

	msgs := make([]openAIChatMessage, 0, len(history)+2)
	msgs = append(msgs, openAIChatMessage{Role: "system", Content: sysPrompt})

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
		if len(content) > 1200 {
			content = content[:1200] + "…"
		}
		if content != "" {
			msgs = append(msgs, openAIChatMessage{Role: role, Content: content})
		}
	}
	msgs = append(msgs, openAIChatMessage{Role: "user", Content: userMsg})
	return msgs
}

func (s *Service) runCloud(ctx context.Context, req model.AssistantChatRequest, msg, lang, modelID string, _ model.AppSettings, snap RuntimeSnapshot) {
	rag := BuildRAGSnippet(msg, lang)
	sysContext := BuildSystemPrompt(lang, snap, rag)

	bearerToken := ""
	if s.hooks.GetAuthToken != nil {
		tokCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
		bearerToken = strings.TrimSpace(s.hooks.GetAuthToken(tokCtx))
		cancel()
	}

	// Official CraftDeck free proxy on Vercel backed by Cloudflare Workers AI (0 MB RAM, no user API key required).
	reply, usedModel, quota, err := CallProxyChat(ctx, s.cloudClient, s.proxyURL, modelID, lang, sysContext, req.History, msg, bearerToken)
	if err != nil {
		if errors.Is(err, context.Canceled) {
			s.emitChunk(model.AssistantChunkEvent{RequestID: req.RequestID, Done: true, ModeUsed: "cloud"})
			return
		}
		lowErr := strings.ToLower(err.Error())
		var warn string
		if strings.Contains(lowErr, "quota") || strings.Contains(lowErr, "429") || strings.Contains(lowErr, "neuron") {
			warn = assistantMsg(
				lang,
				"Se alcanzó la cuota gratuita diaria de IA en la nube (se reinicia a las 00:00 UTC). Te respondo con la Guía Instantánea.",
				"The daily free cloud AI quota has been reached (resets at 00:00 UTC). Replying with the Instant Guide.",
				"A cota gratuita diária de IA na nuvem foi atingida (reinicia às 00:00 UTC). Respondendo com o Guia Instantâneo.",
				"Le quota gratuit quotidien de l'IA cloud est atteint (réinitialisé à 00:00 UTC). Réponse via le Guide Instantané.",
				"Das tägliche kostenlose KI-Kontingent wurde erreicht (Zurücksetzung um 00:00 UTC). Antwort über die Soforthilfe.",
			)
		} else {
			warn = fmt.Sprintf(
				assistantMsg(
					lang,
					"La IA en la nube no está disponible ahora (%s). Te respondo con la Guía Instantánea.",
					"Cloud AI is temporarily unavailable (%s). Replying with the Instant Guide.",
					"A IA na nuvem está indisponível agora (%s). Respondendo com o Guia Instantâneo.",
					"L'IA cloud est temporairement indisponible (%s). Réponse via le Guide Instantané.",
					"Die Cloud-KI ist derzeit nicht verfügbar (%s). Antwort über die Soforthilfe.",
				),
				err.Error(),
			)
		}
		s.runInstant(req.RequestID, msg, lang, snap, warn)
		return
	}

	cleanReply, rawAct := ExtractActionTag(reply)
	var proposal *model.AssistantProposal
	if rawAct != "" {
		if p, ok := ParseAndValidateProposal(rawAct, lang, snap); ok {
			proposal = p
		}
	}
	if cleanReply == "" && proposal != nil {
		cleanReply = proposal.Summary
	}

	if quota != nil {
		qCopy := *quota
		s.quotaMu.Lock()
		s.lastQuota = &qCopy
		s.quotaMu.Unlock()
		s.emitStatus()
	}

	s.emitChunk(model.AssistantChunkEvent{
		RequestID: req.RequestID,
		Delta:     cleanReply,
		Done:      true,
		ModeUsed:  "cloud",
		ModelUsed: usedModel,
		Actions:   ActionsForQuery(msg, lang, snap),
		Proposal:  proposal,
		Quota:     quota,
	})
}

func (s *Service) runExternal(ctx context.Context, req model.AssistantChatRequest, msg, lang string, cfg model.AppSettings, snap RuntimeSnapshot) {
	if cfg.AssistantExternalURL == "" || cfg.AssistantExternalModel == "" {
		warn := assistantMsg(
			lang,
			"Configura la URL local (Ollama / LM Studio) y el modelo en Ajustes > Asistente IA. Usando Guía Instantánea.",
			"Configure your local URL (Ollama / LM Studio) and model in Settings > AI Assistant. Falling back to Instant Guide.",
			"Configure a URL local (Ollama / LM Studio) e o modelo em Configurações > Assistente IA. Usando Guia Instantâneo.",
			"Configurez l'URL locale (Ollama / LM Studio) et le modèle dans Paramètres > Assistant IA. Utilisation du Guide Instantané.",
			"Konfiguriere deine lokale URL (Ollama / LM Studio) und das Modell unter Einstellungen > KI-Assistent. Soforthilfe aktiv.",
		)
		s.runInstant(req.RequestID, msg, lang, snap, warn)
		return
	}

	messages := buildOpenAIMessages(lang, msg, req.History, snap)
	var streamed strings.Builder
	tagFilter := &actionTagFilter{}
	err := StreamChatCompletion(ctx, cfg.AssistantExternalURL, "", cfg.AssistantExternalModel, messages, func(delta string) {
		vis := tagFilter.push(delta)
		if vis != "" {
			streamed.WriteString(vis)
			s.emitChunk(model.AssistantChunkEvent{
				RequestID: req.RequestID,
				Delta:     vis,
				Done:      false,
				ModeUsed:  "external",
				ModelUsed: cfg.AssistantExternalModel,
			})
		}
	})
	tail, rawAct := tagFilter.flush()
	if tail != "" {
		streamed.WriteString(tail)
		s.emitChunk(model.AssistantChunkEvent{
			RequestID: req.RequestID,
			Delta:     tail,
			Done:      false,
			ModeUsed:  "external",
			ModelUsed: cfg.AssistantExternalModel,
		})
	}
	var proposal *model.AssistantProposal
	if rawAct != "" {
		if p, ok := ParseAndValidateProposal(rawAct, lang, snap); ok {
			proposal = p
		}
	}
	if err != nil && !errors.Is(err, context.Canceled) {
		if streamed.Len() == 0 && proposal == nil {
			warn := fmt.Sprintf(
				assistantMsg(
					lang,
					"No se pudo conectar al servidor local (%s). Usando Guía Instantánea.",
					"Could not connect to local server (%s). Falling back to Instant Guide.",
					"Não foi possível conectar ao servidor local (%s). Usando Guia Instantâneo.",
					"Impossible de se connecter au serveur local (%s). Utilisation du Guide Instantané.",
					"Verbindung zum lokalen Server fehlgeschlagen (%s). Soforthilfe aktiv.",
				),
				err.Error(),
			)
			s.runInstant(req.RequestID, msg, lang, snap, warn)
			return
		}
		s.emitChunk(model.AssistantChunkEvent{
			RequestID: req.RequestID,
			Done:      true,
			ModeUsed:  "external",
			ModelUsed: cfg.AssistantExternalModel,
			Error:     err.Error(),
			Actions:   ActionsForQuery(msg, lang, snap),
			Proposal:  proposal,
		})
		return
	}

	s.emitChunk(model.AssistantChunkEvent{
		RequestID: req.RequestID,
		Done:      true,
		ModeUsed:  "external",
		ModelUsed: cfg.AssistantExternalModel,
		Actions:   ActionsForQuery(msg, lang, snap),
		Proposal:  proposal,
	})
}
