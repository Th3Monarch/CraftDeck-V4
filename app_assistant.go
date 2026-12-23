// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Manuel Guia (Th3Monarch) <craftdeckv4@gmail.com>
//
// CraftDeck is free software: you can redistribute it and/or modify it under
// the terms of the GNU General Public License as published by the Free Software
// Foundation, either version 3 of the License, or (at your option) any later
// version. See LICENSE and TRADEMARK.md for terms and reserved brand assets.


package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/assistant"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/craftdeckpkg"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/model"
)

// ── Lightweight AI Assistant (Cloudflare Workers AI + Instant Guide) ──

// GetAssistantStatus returns the active mode, selected Cloudflare AI model, and legacy cache bytes.
func (a *App) GetAssistantStatus() model.AssistantStatus {
	return a.assistant.Status()
}

// ListAssistantFreeModels returns curated Cloudflare Workers AI models (or fallback list when offline).
func (a *App) ListAssistantFreeModels(forceRefresh bool) []model.AssistantFreeModel {
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	return a.assistant.ListFreeModels(ctx, forceRefresh)
}

// DetectAssistantProviders probes loopback Ollama (11434) and LM Studio (1234) servers for local models.
func (a *App) DetectAssistantProviders() []model.AssistantLocalProvider {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	return a.assistant.DetectLocalProviders(ctx)
}

// ClearLegacyAssistantCache deletes leftover files from the old local llama-server runtime in tools/ai.
func (a *App) ClearLegacyAssistantCache() error {
	return a.assistant.ClearLegacyCache()
}

// SendAssistantMessage sends a user prompt to Cloudflare Workers AI, Instant Guide, or loopback Ollama/LM Studio.
func (a *App) SendAssistantMessage(req model.AssistantChatRequest) error {
	ctx := a.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	return a.assistant.SendMessage(ctx, req)
}

// CancelAssistantGeneration cancels an in-flight assistant reply.
func (a *App) CancelAssistantGeneration() {
	a.assistant.CancelGeneration()
}

func sanitizeAssistantFolderSlug(name string) string {
	var b strings.Builder
	for _, r := range name {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' || r == '.':
			b.WriteRune(r)
		case r == ' ':
			b.WriteByte('-')
		}
	}
	slug := strings.Trim(b.String(), ".- ")
	slug = strings.ReplaceAll(slug, "..", "")
	if slug == "" {
		slug = "server"
	}
	if len(slug) > 40 {
		slug = slug[:40]
	}
	return slug
}

// ExecuteAssistantProposal executes a user-confirmed AssistantProposal after strictly re-validating
// every parameter server-side. Never called automatically by the LLM.
func appTr(lang, es, en, pt, fr, de string) string {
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

func (a *App) ExecuteAssistantProposal(prop model.AssistantProposal) (model.AssistantExecutionResult, error) {
	params := prop.Params
	if params == nil {
		params = map[string]string{}
	}

	switch strings.ToLower(strings.TrimSpace(prop.Kind)) {
	case "create_server":
		st, ok := assistant.NormalizeServerType(params["type"])
		if !ok {
			return model.AssistantExecutionResult{}, fmt.Errorf("motor de servidor inválido: %s", params["type"])
		}
		mcVer := strings.TrimSpace(params["mcVersion"])
		if mcVer == "" {
			return model.AssistantExecutionResult{}, errors.New("versión de Minecraft vacía")
		}
		sys := a.GetSystemInfo()
		maxRAM := sys.RecommendedMaxMB
		if maxRAM < 1024 {
			maxRAM = 4096
		}
		ramMB, _ := strconv.Atoi(params["memoryMB"])
		if ramMB < 512 {
			ramMB = min(4096, maxRAM)
		}
		if ramMB > maxRAM {
			ramMB = maxRAM
		}
		port, _ := strconv.Atoi(params["port"])
		if port < 1024 || port > 65535 {
			port = 25565
		}
		onlineMode := params["onlineMode"] != "false"
		name := strings.TrimSpace(params["name"])
		if name == "" {
			name = fmt.Sprintf("%s %s", assistant.ServerTypeDisplay(st), mcVer)
		}

		// Ensure a collision-free folder strictly inside DefaultBaseDir.
		baseSlug := sanitizeAssistantFolderSlug(name)
		targetDir := filepath.Join(sys.DefaultBaseDir, baseSlug)
		for i := 2; i <= 50; i++ {
			if _, err := os.Stat(targetDir); os.IsNotExist(err) {
				break
			}
			targetDir = filepath.Join(sys.DefaultBaseDir, fmt.Sprintf("%s-%d", baseSlug, i))
		}

		// Ensure compatible Java exists (auto-install portable JRE if missing).
		javaPath := ""
		jc := a.CheckJavaForVersion(mcVer, "")
		if !jc.Compatible {
			targetMajor := 21
			switch {
			case jc.RecJava >= 25:
				targetMajor = 25
			case jc.RecJava >= 21:
				targetMajor = 21
			case jc.RecJava >= 17:
				targetMajor = 17
			default:
				targetMajor = 8
			}
			installed, jerr := a.InstallPortableJava(targetMajor)
			if jerr != nil {
				return model.AssistantExecutionResult{}, fmt.Errorf("no se pudo instalar Java %d: %w", targetMajor, jerr)
			}
			javaPath = installed.Path
		}

		buildID := ""
		if st != model.TypeVanilla {
			if builds, berr := a.GetBuilds(string(st), mcVer); berr == nil && len(builds) > 0 {
				buildID = builds[0].ID
				for _, b := range builds {
					if b.Recommended {
						buildID = b.ID
						break
					}
				}
			}
		}

		created, err := a.CreateServer(model.CreateServerRequest{
			Name:       name,
			Icon:       string(st),
			Dir:        targetDir,
			Type:       st,
			MCVersion:  mcVer,
			Build:      buildID,
			MemoryMB:   ramMB,
			JvmPreset:  "default",
			JavaPath:   javaPath,
			Port:       port,
			OnlineMode: onlineMode,
			AcceptEULA: true,
		})
		if err != nil {
			return model.AssistantExecutionResult{}, err
		}
		lang := a.settings.Get().Language
		return model.AssistantExecutionResult{
			OK: true,
			Message: fmt.Sprintf(
				appTr(
					lang,
					"Servidor %q (%s %s) creado y listo.",
					"Server %q (%s %s) created and ready.",
					"Servidor %q (%s %s) criado e pronto.",
					"Serveur %q (%s %s) créé et prêt.",
					"Server %q (%s %s) erstellt und bereit.",
				),
				created.Name, assistant.ServerTypeDisplay(created.Type), created.MCVersion,
			),
			CreatedServer:  &created,
			RefreshServers: true,
			SelectServerID: created.ID,
			NavigateTab:    "console",
		}, nil

	case "server_power":
		lang := a.settings.Get().Language
		serverID := strings.TrimSpace(params["serverId"])
		act := strings.ToLower(strings.TrimSpace(params["action"]))
		switch act {
		case "start":
			if err := a.StartServer(serverID); err != nil {
				return model.AssistantExecutionResult{}, err
			}
			return model.AssistantExecutionResult{
				OK:            true,
				Message:       appTr(lang, "Servidor iniciado.", "Server started.", "Servidor iniciado.", "Serveur démarré.", "Server gestartet."),
				RefreshActive: true,
				NavigateTab:   "console",
			}, nil
		case "stop":
			if err := a.StopServer(serverID, false); err != nil {
				return model.AssistantExecutionResult{}, err
			}
			return model.AssistantExecutionResult{
				OK:            true,
				Message:       appTr(lang, "Deteniendo servidor...", "Stopping server...", "Parando servidor...", "Arrêt du serveur...", "Server wird gestoppt..."),
				RefreshActive: true,
			}, nil
		case "restart":
			if err := a.RestartServer(serverID); err != nil {
				return model.AssistantExecutionResult{}, err
			}
			return model.AssistantExecutionResult{
				OK:            true,
				Message:       appTr(lang, "Servidor reiniciándose...", "Restarting server...", "Reiniciando servidor...", "Redémarrage du serveur...", "Server wird neu gestartet..."),
				RefreshActive: true,
				NavigateTab:   "console",
			}, nil
		default:
			return model.AssistantExecutionResult{}, errors.New("acción de energía inválida")
		}

	case "update_properties":
		serverID := strings.TrimSpace(params["serverId"])
		props, err := a.GetProperties(serverID)
		if err != nil {
			return model.AssistantExecutionResult{}, err
		}
		if props == nil {
			props = map[string]string{}
		}
		applied := 0
		for k, v := range params {
			if !strings.HasPrefix(k, "prop:") {
				continue
			}
			propKey := strings.ToLower(strings.TrimPrefix(k, "prop:"))
			if !assistant.IsAllowedPropertyKey(propKey) {
				continue
			}
			props[propKey] = strings.NewReplacer("\r", "", "\n", "", "\x00", "").Replace(v)
			applied++
		}
		if applied == 0 {
			return model.AssistantExecutionResult{}, errors.New("no hay propiedades válidas para cambiar")
		}
		restart := params["restartIfRunning"] != "false"
		if err := a.SavePropertiesAndRestart(serverID, props, restart); err != nil {
			return model.AssistantExecutionResult{}, err
		}
		lang := a.settings.Get().Language
		return model.AssistantExecutionResult{
			OK: true,
			Message: fmt.Sprintf(
				appTr(
					lang,
					"Se aplicaron %d cambio(s) en server.properties.",
					"Applied %d change(s) to server.properties.",
					"%d alteração(ões) aplicada(s) em server.properties.",
					"%d modification(s) appliquée(s) à server.properties.",
					"%d Änderung(en) an server.properties übernommen.",
				),
				applied,
			),
			RefreshActive: true,
			NavigateTab:   "config",
		}, nil

	case "update_server_config":
		serverID := strings.TrimSpace(params["serverId"])
		inst, ok := a.store.Get(serverID)
		if !ok {
			return model.AssistantExecutionResult{}, errors.New("servidor no encontrado")
		}
		sys := a.GetSystemInfo()
		maxRAM := sys.RecommendedMaxMB
		if maxRAM < 1024 {
			maxRAM = 4096
		}
		if name := strings.TrimSpace(strings.NewReplacer("\r", "", "\n", "", "\x00", "").Replace(params["name"])); name != "" {
			if len(name) > 40 {
				name = name[:40]
			}
			inst.Name = name
		}
		if rawRAM, exists := params["memoryMB"]; exists {
			if ram, err := strconv.Atoi(rawRAM); err == nil && ram >= 512 && ram <= maxRAM {
				inst.MemoryMB = ram
			}
		}
		if rawPort, exists := params["port"]; exists {
			if p, err := strconv.Atoi(rawPort); err == nil && p >= 1024 && p <= 65535 {
				inst.Port = p
			}
		}
		if preset := strings.ToLower(strings.TrimSpace(params["jvmPreset"])); preset == "default" || preset == "aikar" {
			inst.JvmPreset = preset
		}
		updated, err := a.UpdateServerConfig(inst)
		if err != nil {
			return model.AssistantExecutionResult{}, err
		}
		lang := a.settings.Get().Language
		return model.AssistantExecutionResult{
			OK: true,
			Message: fmt.Sprintf(
				appTr(
					lang,
					"Configuración de %q actualizada.",
					"Configuration for %q updated.",
					"Configuração de %q atualizada.",
					"Configuration de %q mise à jour.",
					"Konfiguration für %q aktualisiert.",
				),
				updated.Name,
			),
			RefreshServers: true,
			RefreshActive:  true,
		}, nil

	case "optimize_server":
		serverID := strings.TrimSpace(params["serverId"])
		inst, ok := a.store.Get(serverID)
		if !ok {
			return model.AssistantExecutionResult{}, errors.New("servidor no encontrado")
		}
		sys := a.GetSystemInfo()
		maxRAM := sys.RecommendedMaxMB
		if maxRAM < 1024 {
			maxRAM = 4096
		}
		cfgChanged := false
		if preset := strings.ToLower(strings.TrimSpace(params["jvmPreset"])); preset == "default" || preset == "aikar" {
			inst.JvmPreset = preset
			cfgChanged = true
		}
		if rawRAM, exists := params["memoryMB"]; exists {
			if ram, err := strconv.Atoi(rawRAM); err == nil && ram >= 512 && ram <= maxRAM {
				inst.MemoryMB = ram
				cfgChanged = true
			}
		}
		if cfgChanged {
			if _, err := a.UpdateServerConfig(inst); err != nil {
				return model.AssistantExecutionResult{}, err
			}
		}
		props := map[string]string{}
		if v := strings.TrimSpace(params["viewDistance"]); v != "" {
			if n, err := strconv.Atoi(v); err == nil && n >= 4 && n <= 16 {
				props["view-distance"] = strconv.Itoa(n)
			}
		}
		if v := strings.TrimSpace(params["simulationDistance"]); v != "" {
			if n, err := strconv.Atoi(v); err == nil && n >= 3 && n <= 12 {
				props["simulation-distance"] = strconv.Itoa(n)
			}
		}
		if v := strings.TrimSpace(params["entityBroadcastRange"]); v != "" {
			if n, err := strconv.Atoi(v); err == nil && n >= 50 && n <= 100 {
				props["entity-broadcast-range-percentage"] = strconv.Itoa(n)
			}
		}
		if len(props) > 0 {
			if err := a.SavePropertiesAndRestart(serverID, props, true); err != nil {
				return model.AssistantExecutionResult{}, err
			}
		}
		lang := a.settings.Get().Language
		return model.AssistantExecutionResult{
			OK: true,
			Message: fmt.Sprintf(
				appTr(
					lang,
					"Optimización aplicada a %q.",
					"Optimization applied to %q.",
					"Otimização aplicada a %q.",
					"Optimisation appliquée à %q.",
					"Optimierung auf %q angewendet.",
				),
				inst.Name,
			),
			RefreshServers: true,
			RefreshActive:  true,
			NavigateTab:    "config",
		}, nil

	case "export_package":
		lang := a.settings.Get().Language
		serverID := strings.TrimSpace(params["serverId"])
		inst, ok := a.store.Get(serverID)
		if !ok {
			return model.AssistantExecutionResult{}, errors.New("servidor no encontrado")
		}
		opts := model.ExportPackageOptions{
			IncludeWorlds:  params["includeWorld"] != "false",
			IncludeAddons:  params["includeAddons"] != "false",
			IncludeEngine:  params["includeEngine"] != "false",
			IncludeLogs:    false,
			IncludeBackups: false,
		}
		dest := strings.ToLower(strings.TrimSpace(params["destination"]))
		if dest == "drive" {
			res, err := a.ExportServerPackageToDrive(serverID, opts)
			if err != nil {
				return model.AssistantExecutionResult{}, err
			}
			return model.AssistantExecutionResult{
				OK: true,
				Message: fmt.Sprintf(
					appTr(
						lang,
						"Exportado a Google Drive: %s (%.1f MB).",
						"Exported to Google Drive: %s (%.1f MB).",
						"Exportado para o Google Drive: %s (%.1f MB).",
						"Exporté vers Google Drive : %s (%.1f Mo).",
						"Nach Google Drive exportiert: %s (%.1f MB).",
					),
					res.FileName,
					float64(res.SizeBytes)/(1024*1024),
				),
			}, nil
		}
		targetDir, err := assistant.ResolveSafeExportDir(dest, params["dir"])
		if err != nil {
			return model.AssistantExecutionResult{}, err
		}
		finalName := craftdeckpkg.SuggestFileName(inst.Name)
		if customName := strings.TrimSpace(filepath.Base(strings.NewReplacer("\r", "", "\n", "", "\x00", "").Replace(params["fileName"]))); customName != "" && customName != "." && customName != ".." {
			if !strings.HasSuffix(strings.ToLower(customName), ".craftdeck") {
				customName += ".craftdeck"
			}
			finalName = customName
		}
		destPath := filepath.Join(targetDir, finalName)
		res, err := a.exportServerPackageToPath(serverID, destPath, opts)
		if err != nil {
			return model.AssistantExecutionResult{}, err
		}
		return model.AssistantExecutionResult{
			OK: true,
			Message: fmt.Sprintf(
				appTr(
					lang,
					"Paquete guardado en %s (%.1f MB).",
					"Package saved to %s (%.1f MB).",
					"Pacote salvo em %s (%.1f MB).",
					"Paquet enregistré dans %s (%.1f Mo).",
					"Paket gespeichert unter %s (%.1f MB).",
				),
				res.LocalPath,
				float64(res.SizeBytes)/(1024*1024),
			),
		}, nil

	case "manage_player":
		serverID := strings.TrimSpace(params["serverId"])
		player := strings.TrimSpace(params["player"])
		reason := strings.TrimSpace(params["reason"])
		act := strings.ToLower(strings.TrimSpace(params["action"]))
		var err error
		switch act {
		case "op":
			err = a.AddOp(serverID, player, 4)
		case "deop":
			err = a.RemoveOp(serverID, player)
		case "whitelist_add":
			err = a.AddWhitelist(serverID, player)
		case "whitelist_remove":
			err = a.RemoveWhitelist(serverID, player)
		case "kick":
			err = a.KickPlayer(serverID, player, reason)
		case "ban":
			err = a.BanPlayer(serverID, player, reason)
		case "pardon":
			err = a.PardonPlayer(serverID, player)
		default:
			return model.AssistantExecutionResult{}, errors.New("acción de jugador inválida")
		}
		if err != nil {
			return model.AssistantExecutionResult{}, err
		}
		lang := a.settings.Get().Language
		return model.AssistantExecutionResult{
			OK: true,
			Message: fmt.Sprintf(
				appTr(
					lang,
					"Acción %s aplicada a %s.",
					"Action %s applied to %s.",
					"Ação %s aplicada a %s.",
					"Action %s appliquée à %s.",
					"Aktion %s auf %s angewendet.",
				),
				act, player,
			),
			RefreshActive: true,
			NavigateTab:   "players",
		}, nil

	case "tunnel_control":
		lang := a.settings.Get().Language
		serverID := strings.TrimSpace(params["serverId"])
		act := strings.ToLower(strings.TrimSpace(params["action"]))
		prov := strings.ToLower(strings.TrimSpace(params["provider"]))
		if prov != "playit" {
			prov = "pinggy"
		}
		if act == "stop" {
			a.StopTunnel()
			return model.AssistantExecutionResult{
				OK:          true,
				Message:     appTr(lang, "Túnel detenido.", "Tunnel stopped.", "Túnel parado.", "Tunnel arrêté.", "Tunnel gestoppt."),
				NavigateTab: "network",
			}, nil
		}
		if err := a.StartTunnel(prov, serverID); err != nil {
			return model.AssistantExecutionResult{}, err
		}
		return model.AssistantExecutionResult{
			OK: true,
			Message: fmt.Sprintf(
				appTr(lang, "Iniciando túnel %s...", "Starting %s tunnel...", "Iniciando túnel %s...", "Démarrage du tunnel %s...", "Tunnel %s wird gestartet..."),
				prov,
			),
			NavigateTab: "network",
		}, nil

	case "create_backup":
		lang := a.settings.Get().Language
		serverID := strings.TrimSpace(params["serverId"])
		info, err := a.CreateBackup(serverID)
		if err != nil {
			return model.AssistantExecutionResult{}, err
		}
		return model.AssistantExecutionResult{
			OK: true,
			Message: fmt.Sprintf(
				appTr(
					lang,
					"Backup creado: %s (%s).",
					"Backup created: %s (%s).",
					"Backup criado: %s (%s).",
					"Sauvegarde créée : %s (%s).",
					"Backup erstellt: %s (%s).",
				),
				info.Name, info.SizeDisplay,
			),
			RefreshActive: true,
			NavigateTab:   "worlds",
		}, nil

	case "send_command":
		lang := a.settings.Get().Language
		serverID := strings.TrimSpace(params["serverId"])
		if !a.runner.IsRunning(serverID) {
			return model.AssistantExecutionResult{}, errors.New("el servidor debe estar encendido para enviar comandos")
		}
		cmd, ok := assistant.SanitizeConsoleCommand(params["command"])
		if !ok {
			return model.AssistantExecutionResult{}, errors.New("comando inválido")
		}
		if err := a.SendCommand(serverID, cmd); err != nil {
			return model.AssistantExecutionResult{}, err
		}
		return model.AssistantExecutionResult{
			OK: true,
			Message: fmt.Sprintf(
				appTr(
					lang,
					"Comando /%s enviado.",
					"Command /%s sent.",
					"Comando /%s enviado.",
					"Commande /%s envoyée.",
					"Befehl /%s gesendet.",
				),
				cmd,
			),
			NavigateTab: "console",
		}, nil
	}

	return model.AssistantExecutionResult{}, fmt.Errorf("acción no soportada: %s", prop.Kind)
}

