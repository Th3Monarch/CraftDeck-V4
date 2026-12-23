// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Manuel Guia (Th3Monarch) <craftdeckv4@gmail.com>

package assistant

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/model"
)

var (
	actionTagRe       = regexp.MustCompile(`(?is)<craftdeck_action>\s*(.*?)\s*</craftdeck_action>`)
	mcVersionRe       = regexp.MustCompile(`^\d+\.\d+(?:\.\d+)?$`)
	playerNameRe      = regexp.MustCompile(`^[a-zA-Z0-9_]{2,16}$`)
	cmdRamRe          = regexp.MustCompile(`(?i)\b(\d+(?:\.\d+)?)\s*(gb|g|mb|m)\b`)
	cmdVerRe          = regexp.MustCompile(`\b(\d+\.\d+(?:\.\d+)?)\b`)
	cmdNameRe         = regexp.MustCompile(`(?i)(?:llamad[oa]|nombre|named|called)\s+["']?([a-zA-Z0-9][a-zA-Z0-9 _.-]{1,28})["']?`)
	cmdOpRe           = regexp.MustCompile(`(?i)\b(?:dale?\s+op\s+a|hacer\s+op\s+a|make\s+op|op)\s+([a-zA-Z0-9_]{2,16})\b`)
	cmdDeopRe         = regexp.MustCompile(`(?i)\b(?:quitar?\s+op\s+a|deop)\s+([a-zA-Z0-9_]{2,16})\b`)
	cmdWhitelistAddRe = regexp.MustCompile(`(?i)\b(?:anad(?:e|ir)|agreg(?:a|ar)|add|whitelist)\s+(?:a\s+)?([a-zA-Z0-9_]{2,16})\b`)
	cmdWinPathRe      = regexp.MustCompile(`(?i)([a-z]:\\[^\r\n"'<>|*?]*)`)
	cmdUnixPathRe     = regexp.MustCompile(`(?:^|[\s"'])(~/[^\r\n"']+|/[A-Za-z0-9._-]+(?:/[^\r\n"']*)*)`)
	cmdPortRe         = regexp.MustCompile(`(?i)\b(?:puerto|port|porta)\s+(?:a\s+|to\s+|para\s+|auf\s+)?(\d{4,5})\b`)
	cmdMaxPlayersRe   = regexp.MustCompile(`(?i)\b(?:max[- ]?players|maximo\s+de\s+jugadores|jugadores\s+maximos|limite\s+de\s+jugadores)\s*(?:a|to|=|:|en)?\s*(\d{1,4})\b`)
	cmdViewDistRe     = regexp.MustCompile(`(?i)\b(?:view[- ]?distance|distancia\s+de\s+visi[oó]n|chunks?\s+de\s+visi[oó]n)\s*(?:a|to|=|:|en)?\s*(\d{1,2})\b`)
	cmdSimDistRe      = regexp.MustCompile(`(?i)\b(?:simulation[- ]?distance|distancia\s+de\s+simulaci[oó]n)\s*(?:a|to|=|:|en)?\s*(\d{1,2})\b`)
	cmdMotdRe         = regexp.MustCompile(`(?i)\bmotd\s*(?:a|to|=|:|en)?\s*["']([^"'\r\n]{1,120})["']`)
)

// AllowedServerTypes defines the 11 CraftDeck-supported server types and common user aliases.
var serverTypeAliases = map[string]model.ServerType{
	"vanilla":  model.TypeVanilla,
	"paper":    model.TypePaperMC,
	"papermc":  model.TypePaperMC,
	"purpur":   model.TypePurpur,
	"folia":    model.TypeFolia,
	"spigot":   model.TypeSpigot,
	"fabric":   model.TypeFabric,
	"quilt":    model.TypeQuilt,
	"forge":    model.TypeForge,
	"neoforge": model.TypeNeoForge,
	"neo":      model.TypeNeoForge,
	"arclight": model.TypeArclight,
	"mohist":   model.TypeMohist,
}

var serverTypeLabels = map[model.ServerType]string{
	model.TypeVanilla:  "Vanilla",
	model.TypePaperMC:  "PaperMC",
	model.TypePurpur:   "Purpur",
	model.TypeFolia:    "Folia",
	model.TypeSpigot:   "Spigot",
	model.TypeFabric:   "Fabric",
	model.TypeQuilt:    "Quilt",
	model.TypeForge:    "Forge",
	model.TypeNeoForge: "NeoForge",
	model.TypeArclight: "Arclight",
	model.TypeMohist:   "Mohist",
}

// AllowedPropertyKeys restricts update_properties proposals strictly to safe Minecraft gameplay/server keys.
var AllowedPropertyKeys = map[string]bool{
	"gamemode":                           true,
	"difficulty":                         true,
	"pvp":                                true,
	"online-mode":                        true,
	"white-list":                         true,
	"enforce-whitelist":                  true,
	"max-players":                        true,
	"motd":                               true,
	"view-distance":                      true,
	"simulation-distance":                true,
	"entity-broadcast-range-percentage":  true,
	"max-tick-time":                      true,
	"network-compression-threshold":      true,
	"sync-chunk-writes":                  true,
	"force-gamemode":                     true,
	"resource-pack":                      true,
	"allow-flight":                       true,
	"allow-nether":                       true,
	"spawn-protection":                   true,
	"spawn-monsters":                     true,
	"spawn-animals":                      true,
	"spawn-npcs":                         true,
	"hardcore":                           true,
	"enable-command-block":               true,
	"level-seed":                         true,
	"server-port":                        true,
	"server-ip":                          true,
}

func isProtectedSystemPath(cleaned string) bool {
	low := strings.ToLower(filepath.ToSlash(filepath.Clean(cleaned)))
	winProtected := []string{
		"c:/windows",
		"c:/program files",
		"c:/program files (x86)",
		"c:/programdata",
	}
	for _, p := range winProtected {
		if low == p || strings.HasPrefix(low, p+"/") {
			return true
		}
	}
	unixProtected := []string{"/", "/bin", "/sbin", "/usr", "/etc", "/sys", "/proc", "/system", "/library"}
	for _, p := range unixProtected {
		if p == "/" {
			if low == "/" {
				return true
			}
			continue
		}
		if low == p || strings.HasPrefix(low, p+"/") {
			return true
		}
	}
	return false
}

// ResolveSafeExportDir validates and resolves a local destination folder for .craftdeck exports,
// rejecting relative paths, control chars, and protected OS directories.
func ResolveSafeExportDir(destination, customDir string) (string, error) {
	dest := strings.ToLower(strings.TrimSpace(destination))
	if dest == "" && strings.TrimSpace(customDir) != "" {
		dest = "custom"
	}
	switch dest {
	case "desktop", "downloads", "documents":
		dir := UserKnownFolder(dest)
		if dir == "" {
			return "", fmt.Errorf("no se pudo resolver la carpeta %s", dest)
		}
		return filepath.Clean(dir), nil
	case "custom":
		raw := strings.Trim(strings.TrimSpace(customDir), `"'`)
		if raw == "" || strings.ContainsAny(raw, "\r\n\x00") {
			return "", errors.New("ruta de exportación inválida")
		}
		if strings.HasPrefix(raw, "~/") || strings.HasPrefix(raw, `~\`) {
			home, err := os.UserHomeDir()
			if err != nil || home == "" {
				return "", errors.New("no se pudo resolver la carpeta del usuario")
			}
			raw = filepath.Join(home, raw[2:])
		}
		cleaned := filepath.Clean(raw)
		if !filepath.IsAbs(cleaned) {
			return "", errors.New("la carpeta de exportación debe ser una ruta absoluta")
		}
		if isProtectedSystemPath(cleaned) {
			return "", errors.New("no se permite exportar dentro de carpetas protegidas del sistema")
		}
		return cleaned, nil
	default:
		return "", fmt.Errorf("destino de exportación no soportado: %s", dest)
	}
}

// IsAllowedPropertyKey reports whether key may be modified by an assistant update_properties proposal.
func IsAllowedPropertyKey(key string) bool {
	return AllowedPropertyKeys[strings.ToLower(strings.TrimSpace(key))]
}

// NormalizeServerType resolves a raw engine string or alias to a supported model.ServerType.
func NormalizeServerType(raw string) (model.ServerType, bool) {
	st, ok := serverTypeAliases[strings.ToLower(strings.TrimSpace(raw))]
	return st, ok
}

// ServerTypeDisplay returns the clean display name for a CraftDeck server type.
func ServerTypeDisplay(st model.ServerType) string {
	if lbl, ok := serverTypeLabels[st]; ok {
		return lbl
	}
	return string(st)
}

// SanitizeConsoleCommand cleans a single-line console command and rejects unsafe/multi-line input.
func SanitizeConsoleCommand(raw string) (string, bool) {
	if strings.ContainsAny(raw, "\r\n\x00") {
		return "", false
	}
	cmd := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(raw), "/"))
	if cmd == "" || len(cmd) > 200 {
		return "", false
	}
	return cmd, true
}

func newProposalID() string {
	var b [6]byte
	_, _ = rand.Read(b[:])
	return "prop-" + hex.EncodeToString(b[:])
}

func stripOptionalCodeFence(s string) string {
	inner := strings.TrimSpace(s)
	inner = strings.TrimPrefix(inner, "```json")
	inner = strings.TrimPrefix(inner, "```JSON")
	inner = strings.TrimPrefix(inner, "```")
	inner = strings.TrimSuffix(inner, "```")
	return strings.TrimSpace(inner)
}

// ExtractActionTag removes the first <craftdeck_action>...</craftdeck_action> block from raw text
// and returns (cleanVisibleText, rawJSONPayload). Also recovers an unclosed trailing
// <craftdeck_action>{...} block emitted by reasoning models that omit the closing tag.
func ExtractActionTag(raw string) (string, string) {
	loc := actionTagRe.FindStringSubmatchIndex(raw)
	if loc == nil {
		idx := strings.Index(strings.ToLower(raw), actOpenTag)
		if idx < 0 {
			return strings.TrimSpace(raw), ""
		}
		inner := stripOptionalCodeFence(raw[idx+len(actOpenTag):])
		if start := strings.IndexByte(inner, '{'); start >= 0 {
			if end := strings.LastIndexByte(inner, '}'); end > start {
				candidate := strings.TrimSpace(inner[start : end+1])
				return strings.TrimSpace(raw[:idx]), candidate
			}
		}
		return strings.TrimSpace(raw), ""
	}
	inner := stripOptionalCodeFence(raw[loc[2]:loc[3]])

	clean := strings.TrimSpace(raw[:loc[0]])
	tail := strings.TrimSpace(raw[loc[1]:])
	if tail != "" {
		if clean != "" {
			clean += "\n\n" + tail
		} else {
			clean = tail
		}
	}
	return clean, inner
}

// actionTagFilter suppresses <craftdeck_action>...</craftdeck_action> during SSE streaming
// so raw JSON never flashes in the chat UI.
type actionTagFilter struct {
	inTag  bool
	buf    strings.Builder
	rawTag strings.Builder
}

const (
	actOpenTag  = "<craftdeck_action>"
	actCloseTag = "</craftdeck_action>"
)

func (f *actionTagFilter) push(chunk string) string {
	f.buf.WriteString(chunk)
	var out strings.Builder
	for {
		s := f.buf.String()
		low := strings.ToLower(s)
		if !f.inTag {
			idx := strings.Index(low, actOpenTag)
			if idx >= 0 {
				out.WriteString(s[:idx])
				f.buf.Reset()
				f.buf.WriteString(s[idx+len(actOpenTag):])
				f.inTag = true
				continue
			}
			safeLen := len(s)
			for k := 1; k < len(actOpenTag) && k <= len(s); k++ {
				if strings.HasPrefix(actOpenTag, low[len(low)-k:]) {
					safeLen = len(s) - k
					break
				}
			}
			out.WriteString(s[:safeLen])
			f.buf.Reset()
			f.buf.WriteString(s[safeLen:])
			break
		} else {
			idx := strings.Index(low, actCloseTag)
			if idx >= 0 {
				f.rawTag.WriteString(s[:idx])
				f.buf.Reset()
				f.buf.WriteString(s[idx+len(actCloseTag):])
				f.inTag = false
				continue
			}
			safeLen := len(s)
			for k := 1; k < len(actCloseTag) && k <= len(s); k++ {
				if strings.HasPrefix(actCloseTag, low[len(low)-k:]) {
					safeLen = len(s) - k
					break
				}
			}
			f.rawTag.WriteString(s[:safeLen])
			f.buf.Reset()
			f.buf.WriteString(s[safeLen:])
			break
		}
	}
	return out.String()
}

func (f *actionTagFilter) flush() (visibleTail, extractedJSON string) {
	if !f.inTag {
		visibleTail = f.buf.String()
	} else {
		f.rawTag.WriteString(f.buf.String())
	}
	f.buf.Reset()
	inner := strings.TrimSpace(f.rawTag.String())
	inner = strings.TrimPrefix(inner, "```json")
	inner = strings.TrimPrefix(inner, "```JSON")
	inner = strings.TrimPrefix(inner, "```")
	inner = strings.TrimSuffix(inner, "```")
	return visibleTail, strings.TrimSpace(inner)
}

func strVal(v any) string {
	switch x := v.(type) {
	case string:
		return strings.TrimSpace(x)
	case float64:
		if x == float64(int64(x)) {
			return strconv.FormatInt(int64(x), 10)
		}
		return strconv.FormatFloat(x, 'f', -1, 64)
	case bool:
		if x {
			return "true"
		}
		return "false"
	default:
		return ""
	}
}

func intVal(v any, def int) int {
	switch x := v.(type) {
	case float64:
		return int(x)
	case string:
		if n, err := strconv.Atoi(strings.TrimSpace(x)); err == nil {
			return n
		}
	}
	return def
}

func boolVal(v any, def bool) bool {
	switch x := v.(type) {
	case bool:
		return x
	case string:
		low := strings.ToLower(strings.TrimSpace(x))
		if low == "true" || low == "1" || low == "si" || low == "sí" || low == "yes" {
			return true
		}
		if low == "false" || low == "0" || low == "no" {
			return false
		}
	}
	return def
}

func resolveTargetServer(params map[string]any, snap RuntimeSnapshot) (ServerBrief, bool) {
	if id := strVal(params["serverId"]); id != "" {
		for _, s := range snap.Servers {
			if s.ID == id {
				return s, true
			}
		}
	}
	if name := strings.ToLower(strVal(params["serverName"])); name != "" {
		for _, s := range snap.Servers {
			if strings.ToLower(s.Name) == name {
				return s, true
			}
		}
		for _, s := range snap.Servers {
			if strings.Contains(strings.ToLower(s.Name), name) {
				return s, true
			}
		}
	}
	if snap.ServerID != "" {
		for _, s := range snap.Servers {
			if s.ID == snap.ServerID {
				return s, true
			}
		}
		if snap.ServerSelected {
			return ServerBrief{
				ID:        snap.ServerID,
				Name:      snap.ServerName,
				Type:      snap.ServerType,
				MCVersion: snap.MCVersion,
				Running:   snap.Running,
				MemoryMB:  snap.MemoryMB,
				Port:      snap.Port,
			}, true
		}
	}
	return ServerBrief{}, false
}

// ParseAndValidateProposal parses a raw <craftdeck_action> JSON payload and returns a safe,
// validated AssistantProposal ready for 1-click user confirmation.
func ParseAndValidateProposal(rawJSON, lang string, snap RuntimeSnapshot) (*model.AssistantProposal, bool) {
	trimmed := strings.TrimSpace(rawJSON)
	if trimmed == "" || len(trimmed) > 8192 {
		return nil, false
	}
	var rawObj map[string]any
	if err := json.Unmarshal([]byte(trimmed), &rawObj); err != nil || rawObj == nil {
		return nil, false
	}
	kind := strVal(rawObj["kind"])
	params := map[string]any{}
	if nested, ok := rawObj["params"].(map[string]any); ok && len(nested) > 0 {
		params = nested
	} else {
		for k, v := range rawObj {
			if k == "kind" || k == "params" {
				continue
			}
			params[k] = v
		}
	}
	maxRAM := snap.RecommendedMaxMB
	if maxRAM < 1024 {
		maxRAM = 4096
	}

	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "create_server":
		rawType := strVal(params["type"])
		if rawType == "" {
			rawType = strVal(params["engine"])
		}
		st, ok := NormalizeServerType(rawType)
		if !ok {
			return nil, false
		}
		mcVer := strVal(params["mcVersion"])
		if mcVer == "" {
			mcVer = strVal(params["version"])
		}
		if !mcVersionRe.MatchString(mcVer) {
			return nil, false
		}
		label := ServerTypeDisplay(st)
		name := strVal(params["name"])
		if name == "" {
			name = fmt.Sprintf("%s %s", label, mcVer)
		}
		name = strings.TrimSpace(strings.NewReplacer("\r", "", "\n", "", "\x00", "").Replace(name))
		if len(name) > 40 {
			name = name[:40]
		}
		defRAM := 4096
		if defRAM > maxRAM {
			defRAM = maxRAM
		}
		ramMB := intVal(params["memoryMB"], defRAM)
		if ramMB < 512 {
			ramMB = 512
		}
		if ramMB > maxRAM {
			ramMB = maxRAM
		}
		port := intVal(params["port"], 25565)
		if port < 1024 || port > 65535 {
			port = 25565
		}
		onlineMode := boolVal(params["onlineMode"], true)

		details := []model.AssistantProposalDetail{
			{Label: tr(lang, "Motor", "Engine", "Motor", "Moteur", "Engine"), Value: label},
			{Label: tr(lang, "Versión MC", "MC Version", "Versão MC", "Version MC", "MC-Version"), Value: mcVer},
			{Label: tr(lang, "Nombre", "Name", "Nome", "Nom", "Name"), Value: name},
			{Label: "RAM", Value: fmt.Sprintf("%d MB", ramMB)},
			{Label: tr(lang, "Puerto", "Port", "Porta", "Port", "Port"), Value: strconv.Itoa(port)},
			{Label: tr(lang, "Modo online", "Online mode", "Modo online", "Mode en ligne", "Online-Modus"), Value: pick(onlineMode, tr(lang, "Sí (Premium)", "Yes (Premium)", "Sim (Premium)", "Oui (Premium)", "Ja (Premium)"), tr(lang, "No (Offline)", "No (Offline)", "Não (Offline)", "Non (Hors ligne)", "Nein (Offline)"))},
			{Label: "EULA", Value: tr(lang, "Aceptado al confirmar", "Accepted on confirm", "Aceito ao confirmar", "Accepté à la confirmation", "Bei Bestätigung akzeptiert")},
		}
		return &model.AssistantProposal{
			ID:           newProposalID(),
			Kind:         "create_server",
			Title:        tr(lang, "Crear nuevo servidor", "Create new server", "Criar novo servidor", "Créer un nouveau serveur", "Neuen Server erstellen"),
			Summary:      tr(lang, fmt.Sprintf("Se descargará %s %s y se verificará Java automáticamente.", label, mcVer), fmt.Sprintf("Downloads %s %s and checks Java automatically.", label, mcVer), fmt.Sprintf("Baixará %s %s e verificará o Java automaticamente.", label, mcVer), fmt.Sprintf("Téléchargera %s %s et vérifiera Java automatiquement.", label, mcVer), fmt.Sprintf("Lädt %s %s herunter und prüft Java automatisch.", label, mcVer)),
			ConfirmLabel: tr(lang, "Confirmar y crear", "Confirm & create", "Confirmar e criar", "Confirmer et créer", "Bestätigen & erstellen"),
			Details:      details,
			Params: map[string]string{
				"type":       string(st),
				"mcVersion":  mcVer,
				"name":       name,
				"memoryMB":   strconv.Itoa(ramMB),
				"port":       strconv.Itoa(port),
				"onlineMode": strconv.FormatBool(onlineMode),
			},
		}, true

	case "server_power":
		srv, ok := resolveTargetServer(params, snap)
		if !ok {
			return nil, false
		}
		act := strings.ToLower(strVal(params["action"]))
		if act != "start" && act != "stop" && act != "restart" {
			return nil, false
		}
		title := map[string]string{
			"start":   tr(lang, "Iniciar servidor", "Start server", "Iniciar servidor", "Démarrer le serveur", "Server starten"),
			"stop":    tr(lang, "Detener servidor", "Stop server", "Parar servidor", "Arrêter le serveur", "Server stoppen"),
			"restart": tr(lang, "Reiniciar servidor", "Restart server", "Reiniciar servidor", "Redémarrer le serveur", "Server neu starten"),
		}[act]
		btn := map[string]string{
			"start":   tr(lang, "Iniciar ahora", "Start now", "Iniciar agora", "Démarrer", "Jetzt starten"),
			"stop":    tr(lang, "Detener ahora", "Stop now", "Parar agora", "Arrêter", "Jetzt stoppen"),
			"restart": tr(lang, "Reiniciar ahora", "Restart now", "Reiniciar agora", "Redémarrer", "Neu starten"),
		}[act]
		return &model.AssistantProposal{
			ID:           newProposalID(),
			Kind:         "server_power",
			Title:        title,
			Summary:      fmt.Sprintf("%s (%s %s)", srv.Name, ServerTypeDisplay(model.ServerType(srv.Type)), srv.MCVersion),
			ConfirmLabel: btn,
			Danger:       act == "stop",
			ServerID:     srv.ID,
			ServerName:   srv.Name,
			Details: []model.AssistantProposalDetail{
				{Label: tr(lang, "Servidor", "Server", "Servidor", "Serveur", "Server"), Value: srv.Name},
				{Label: tr(lang, "Acción", "Action", "Ação", "Action", "Aktion"), Value: act},
			},
			Params: map[string]string{
				"serverId": srv.ID,
				"action":   act,
			},
		}, true

	case "update_properties":
		srv, ok := resolveTargetServer(params, snap)
		if !ok {
			return nil, false
		}
		rawProps, ok := params["properties"].(map[string]any)
		if !ok || len(rawProps) == 0 {
			rawProps = map[string]any{}
			for k, v := range params {
				if IsAllowedPropertyKey(k) {
					rawProps[k] = v
				}
			}
			if len(rawProps) == 0 {
				return nil, false
			}
		}
		outParams := map[string]string{
			"serverId":         srv.ID,
			"restartIfRunning": strconv.FormatBool(boolVal(params["restartIfRunning"], true)),
		}
		keys := make([]string, 0, len(rawProps))
		for k := range rawProps {
			low := strings.ToLower(strings.TrimSpace(k))
			if IsAllowedPropertyKey(low) {
				keys = append(keys, low)
			}
		}
		if len(keys) == 0 {
			return nil, false
		}
		sort.Strings(keys)
		details := make([]model.AssistantProposalDetail, 0, len(keys)+1)
		details = append(details, model.AssistantProposalDetail{Label: tr(lang, "Servidor", "Server", "Servidor", "Serveur", "Server"), Value: srv.Name})
		repl := strings.NewReplacer("\r", "", "\n", "", "\x00", "")
		for _, k := range keys {
			v := strings.TrimSpace(repl.Replace(strVal(rawProps[k])))
			if v == "" && k != "motd" && k != "level-seed" {
				continue
			}
			if len(v) > 128 {
				v = v[:128]
			}
			outParams["prop:"+k] = v
			details = append(details, model.AssistantProposalDetail{Label: k, Value: v})
		}
		if len(details) <= 1 {
			return nil, false
		}
		return &model.AssistantProposal{
			ID:           newProposalID(),
			Kind:         "update_properties",
			Title:        tr(lang, "Modificar server.properties", "Update server.properties", "Alterar server.properties", "Modifier server.properties", "server.properties ändern"),
			Summary:      tr(lang, "Se aplicarán los cambios indicados y se reiniciará si está encendido.", "Applies the listed changes and restarts if running.", "Aplica as alterações indicadas e reinicia se estiver ligado.", "Applique les modifications et redémarre si actif.", "Wendet Änderungen an und startet bei Bedarf neu."),
			ConfirmLabel: tr(lang, "Aplicar cambios", "Apply changes", "Aplicar alterações", "Appliquer", "Übernehmen"),
			ServerID:     srv.ID,
			ServerName:   srv.Name,
			Details:      details,
			Params:       outParams,
		}, true

	case "update_server_config":
		srv, ok := resolveTargetServer(params, snap)
		if !ok {
			return nil, false
		}
		outParams := map[string]string{"serverId": srv.ID}
		details := []model.AssistantProposalDetail{
			{Label: tr(lang, "Servidor", "Server", "Servidor", "Serveur", "Server"), Value: srv.Name},
		}
		changed := false
		if name := strVal(params["name"]); name != "" {
			cleanName := strings.TrimSpace(strings.NewReplacer("\r", "", "\n", "", "\x00", "").Replace(name))
			if len(cleanName) > 40 {
				cleanName = cleanName[:40]
			}
			if cleanName != "" {
				outParams["name"] = cleanName
				details = append(details, model.AssistantProposalDetail{Label: tr(lang, "Nombre", "Name", "Nome", "Nom", "Name"), Value: cleanName})
				changed = true
			}
		}
		if _, has := params["memoryMB"]; has {
			ram := intVal(params["memoryMB"], 0)
			if ram >= 512 && ram <= maxRAM {
				outParams["memoryMB"] = strconv.Itoa(ram)
				details = append(details, model.AssistantProposalDetail{Label: "RAM", Value: fmt.Sprintf("%d MB", ram)})
				changed = true
			}
		}
		if _, has := params["port"]; has {
			port := intVal(params["port"], 0)
			if port >= 1024 && port <= 65535 {
				outParams["port"] = strconv.Itoa(port)
				details = append(details, model.AssistantProposalDetail{Label: tr(lang, "Puerto", "Port", "Porta", "Port", "Port"), Value: strconv.Itoa(port)})
				changed = true
			}
		}
		if preset := strings.ToLower(strVal(params["jvmPreset"])); preset == "default" || preset == "aikar" {
			outParams["jvmPreset"] = preset
			details = append(details, model.AssistantProposalDetail{Label: "JVM Preset", Value: preset})
			changed = true
		}
		if !changed {
			return nil, false
		}
		return &model.AssistantProposal{
			ID:           newProposalID(),
			Kind:         "update_server_config",
			Title:        tr(lang, "Actualizar configuración del servidor", "Update server configuration", "Atualizar configuração do servidor", "Mettre à jour la configuration", "Serverkonfiguration aktualisieren"),
			Summary:      tr(lang, "Ajusta los recursos guardados del perfil.", "Updates the server profile settings.", "Ajusta os recursos salvos do perfil.", "Met à jour les ressources du profil.", "Aktualisiert die gespeicherten Profileinstellungen."),
			ConfirmLabel: tr(lang, "Guardar cambios", "Save changes", "Salvar alterações", "Enregistrer", "Speichern"),
			ServerID:     srv.ID,
			ServerName:   srv.Name,
			Details:      details,
			Params:       outParams,
		}, true

	case "optimize_server":
		srv, ok := resolveTargetServer(params, snap)
		if !ok {
			return nil, false
		}
		outParams := map[string]string{"serverId": srv.ID}
		details := []model.AssistantProposalDetail{
			{Label: tr(lang, "Servidor", "Server", "Servidor", "Serveur", "Server"), Value: srv.Name},
		}

		preset := strings.ToLower(strVal(params["jvmPreset"]))
		if preset != "default" && preset != "aikar" {
			preset = "aikar"
		}
		outParams["jvmPreset"] = preset
		details = append(details, model.AssistantProposalDetail{Label: "JVM Preset", Value: preset})

		viewDist := 8
		if _, has := params["viewDistance"]; has {
			viewDist = intVal(params["viewDistance"], 8)
		}
		if viewDist < 4 {
			viewDist = 4
		}
		if viewDist > 16 {
			viewDist = 16
		}
		outParams["viewDistance"] = strconv.Itoa(viewDist)
		details = append(details, model.AssistantProposalDetail{Label: "view-distance", Value: strconv.Itoa(viewDist)})

		simDist := 6
		if _, has := params["simulationDistance"]; has {
			simDist = intVal(params["simulationDistance"], 6)
		}
		if simDist < 3 {
			simDist = 3
		}
		if simDist > 12 {
			simDist = 12
		}
		outParams["simulationDistance"] = strconv.Itoa(simDist)
		details = append(details, model.AssistantProposalDetail{Label: "simulation-distance", Value: strconv.Itoa(simDist)})

		if _, has := params["entityBroadcastRange"]; has {
			ebr := intVal(params["entityBroadcastRange"], 75)
			if ebr < 50 {
				ebr = 50
			}
			if ebr > 100 {
				ebr = 100
			}
			outParams["entityBroadcastRange"] = strconv.Itoa(ebr)
			details = append(details, model.AssistantProposalDetail{Label: "entity-broadcast-range-percentage", Value: strconv.Itoa(ebr)})
		}
		if _, has := params["memoryMB"]; has {
			ram := intVal(params["memoryMB"], 0)
			if ram >= 512 && ram <= maxRAM {
				outParams["memoryMB"] = strconv.Itoa(ram)
				details = append(details, model.AssistantProposalDetail{Label: "RAM", Value: fmt.Sprintf("%d MB", ram)})
			}
		}

		return &model.AssistantProposal{
			ID:           newProposalID(),
			Kind:         "optimize_server",
			Title:        tr(lang, "Optimizar rendimiento del servidor", "Optimize server performance", "Otimizar desempenho do servidor", "Optimiser les performances", "Serverleistung optimieren"),
			Summary:      tr(lang, "Aplica flags optimizados y ajusta chunks para reducir lag (reinicia si está encendido).", "Applies optimized flags and chunk settings to reduce lag (restarts if running).", "Aplica flags otimizados e ajusta chunks para reduzir lag (reinicia se ligado).", "Applique les flags optimisés et ajuste les chunks pour réduire le lag (redémarre si actif).", "Wendet optimierte Flags und Chunk-Werte gegen Lag an (startet bei Bedarf neu)."),
			ConfirmLabel: tr(lang, "Aplicar optimización", "Apply optimization", "Aplicar otimização", "Optimiser", "Optimierung anwenden"),
			ServerID:     srv.ID,
			ServerName:   srv.Name,
			Details:      details,
			Params:       outParams,
		}, true

	case "export_package":
		srv, ok := resolveTargetServer(params, snap)
		if !ok {
			return nil, false
		}
		dest := strings.ToLower(strVal(params["destination"]))
		customDir := strVal(params["dir"])
		if dest == "" {
			if customDir != "" {
				dest = "custom"
			} else {
				dest = "desktop"
			}
		}
		includeEngine := true
		if _, has := params["lightweight"]; has && boolVal(params["lightweight"], false) {
			includeEngine = false
		}
		if _, has := params["includeEngine"]; has {
			includeEngine = boolVal(params["includeEngine"], true)
		}
		includeWorld := boolVal(params["includeWorld"], true)
		includeAddons := boolVal(params["includeAddons"], true)
		includeConfigs := boolVal(params["includeConfigs"], true)

		rawFileName := strings.TrimSpace(strings.NewReplacer("\r", "", "\n", "", "\x00", "", "/", "", `\`, "").Replace(strVal(params["fileName"])))
		if rawFileName != "" && !strings.HasSuffix(strings.ToLower(rawFileName), ".craftdeck") {
			rawFileName += ".craftdeck"
		}

		outParams := map[string]string{
			"serverId":       srv.ID,
			"destination":    dest,
			"includeEngine":  strconv.FormatBool(includeEngine),
			"includeWorld":   strconv.FormatBool(includeWorld),
			"includeAddons":  strconv.FormatBool(includeAddons),
			"includeConfigs": strconv.FormatBool(includeConfigs),
		}
		if rawFileName != "" {
			outParams["fileName"] = rawFileName
		}

		destDisplay := "Google Drive"
		if dest != "drive" {
			resolvedDir, err := ResolveSafeExportDir(dest, customDir)
			if err != nil {
				return nil, false
			}
			outParams["dir"] = resolvedDir
			destDisplay = resolvedDir
		}

		modeLabel := pick(
			includeEngine,
			tr(lang, "Completo (incluye motor)", "Full (includes engine)", "Completo (inclui motor)", "Complet (avec moteur)", "Vollständig (mit Engine)"),
			tr(lang, "Ligero (sin motor)", "Lightweight (no engine)", "Leve (sem motor)", "Léger (sans moteur)", "Leicht (ohne Engine)"),
		)
		details := []model.AssistantProposalDetail{
			{Label: tr(lang, "Servidor", "Server", "Servidor", "Serveur", "Server"), Value: srv.Name},
			{Label: tr(lang, "Destino", "Destination", "Destino", "Destination", "Ziel"), Value: destDisplay},
			{Label: tr(lang, "Modo", "Mode", "Modo", "Mode", "Modus"), Value: modeLabel},
		}
		if rawFileName != "" {
			details = append(details, model.AssistantProposalDetail{Label: tr(lang, "Archivo", "File", "Arquivo", "Fichier", "Datei"), Value: rawFileName})
		}

		return &model.AssistantProposal{
			ID:           newProposalID(),
			Kind:         "export_package",
			Title:        tr(lang, "Exportar paquete .craftdeck", "Export .craftdeck package", "Exportar pacote .craftdeck", "Exporter le paquet .craftdeck", ".craftdeck-Paket exportieren"),
			Summary:      tr(lang, "Empaqueta tu servidor en un archivo .craftdeck portátil (el servidor debe estar detenido).", "Packs your server into a portable .craftdeck archive (server must be stopped).", "Empacota seu servidor em um arquivo .craftdeck portátil (o servidor deve estar parado).", "Empaquette votre serveur dans une archive .craftdeck portable (serveur arrêté).", "Packt deinen Server in ein portables .craftdeck-Archiv (Server muss gestoppt sein)."),
			ConfirmLabel: tr(lang, "Exportar ahora", "Export now", "Exportar agora", "Exporter", "Jetzt exportieren"),
			ServerID:     srv.ID,
			ServerName:   srv.Name,
			Details:      details,
			Params:       outParams,
		}, true

	case "manage_player":
		srv, ok := resolveTargetServer(params, snap)
		if !ok {
			return nil, false
		}
		act := strings.ToLower(strVal(params["action"]))
		switch act {
		case "op", "deop", "whitelist_add", "whitelist_remove", "kick", "ban", "pardon":
		default:
			return nil, false
		}
		player := strVal(params["player"])
		if !playerNameRe.MatchString(player) {
			return nil, false
		}
		reason := strings.TrimSpace(strings.NewReplacer("\r", "", "\n", "", "\x00", "").Replace(strVal(params["reason"])))
		if len(reason) > 120 {
			reason = reason[:120]
		}
		danger := act == "ban" || act == "kick"
		details := []model.AssistantProposalDetail{
			{Label: tr(lang, "Servidor", "Server", "Servidor", "Serveur", "Server"), Value: srv.Name},
			{Label: tr(lang, "Acción", "Action", "Ação", "Action", "Aktion"), Value: act},
			{Label: tr(lang, "Jugador", "Player", "Jogador", "Joueur", "Spieler"), Value: player},
		}
		if reason != "" {
			details = append(details, model.AssistantProposalDetail{Label: tr(lang, "Motivo", "Reason", "Motivo", "Raison", "Grund"), Value: reason})
		}
		return &model.AssistantProposal{
			ID:           newProposalID(),
			Kind:         "manage_player",
			Title:        tr(lang, "Gestionar jugador", "Manage player", "Gerenciar jogador", "Gérer le joueur", "Spieler verwalten"),
			Summary:      fmt.Sprintf("%s → %s (%s)", act, player, srv.Name),
			ConfirmLabel: tr(lang, "Confirmar", "Confirm", "Confirmar", "Confirmer", "Bestätigen"),
			Danger:       danger,
			ServerID:     srv.ID,
			ServerName:   srv.Name,
			Details:      details,
			Params: map[string]string{
				"serverId": srv.ID,
				"action":   act,
				"player":   player,
				"reason":   reason,
			},
		}, true

	case "tunnel_control":
		srv, ok := resolveTargetServer(params, snap)
		if !ok {
			return nil, false
		}
		act := strings.ToLower(strVal(params["action"]))
		if act != "start" && act != "stop" {
			return nil, false
		}
		prov := strings.ToLower(strVal(params["provider"]))
		if prov != "playit" {
			prov = "pinggy"
		}
		return &model.AssistantProposal{
			ID:           newProposalID(),
			Kind:         "tunnel_control",
			Title:        pick(act == "start", tr(lang, "Abrir túnel público", "Start public tunnel", "Abrir túnel público", "Ouvrir le tunnel public", "Öffentlichen Tunnel starten"), tr(lang, "Cerrar túnel público", "Stop public tunnel", "Fechar túnel público", "Fermer le tunnel public", "Öffentlichen Tunnel stoppen")),
			Summary:      fmt.Sprintf("%s · %s", prov, srv.Name),
			ConfirmLabel: pick(act == "start", tr(lang, "Abrir túnel", "Start tunnel", "Abrir túnel", "Ouvrir le tunnel", "Tunnel starten"), tr(lang, "Cerrar túnel", "Stop tunnel", "Fechar túnel", "Fermer le tunnel", "Tunnel stoppen")),
			ServerID:     srv.ID,
			ServerName:   srv.Name,
			Details: []model.AssistantProposalDetail{
				{Label: tr(lang, "Servidor", "Server", "Servidor", "Serveur", "Server"), Value: srv.Name},
				{Label: tr(lang, "Proveedor", "Provider", "Provedor", "Fournisseur", "Anbieter"), Value: prov},
				{Label: tr(lang, "Acción", "Action", "Ação", "Action", "Aktion"), Value: act},
			},
			Params: map[string]string{
				"serverId": srv.ID,
				"action":   act,
				"provider": prov,
			},
		}, true

	case "create_backup":
		srv, ok := resolveTargetServer(params, snap)
		if !ok {
			return nil, false
		}
		return &model.AssistantProposal{
			ID:           newProposalID(),
			Kind:         "create_backup",
			Title:        tr(lang, "Crear backup del mundo", "Create world backup", "Criar backup do mundo", "Créer une sauvegarde du monde", "Welt-Backup erstellen"),
			Summary:      tr(lang, fmt.Sprintf("Se creará un respaldo ZIP de %s.", srv.Name), fmt.Sprintf("Creates a ZIP backup of %s.", srv.Name), fmt.Sprintf("Será criado um backup ZIP de %s.", srv.Name), fmt.Sprintf("Crée une sauvegarde ZIP de %s.", srv.Name), fmt.Sprintf("Erstellt ein ZIP-Backup von %s.", srv.Name)),
			ConfirmLabel: tr(lang, "Crear backup", "Create backup", "Criar backup", "Créer la sauvegarde", "Backup erstellen"),
			ServerID:     srv.ID,
			ServerName:   srv.Name,
			Details: []model.AssistantProposalDetail{
				{Label: tr(lang, "Servidor", "Server", "Servidor", "Serveur", "Server"), Value: srv.Name},
			},
			Params: map[string]string{"serverId": srv.ID},
		}, true

	case "send_command":
		srv, ok := resolveTargetServer(params, snap)
		if !ok {
			return nil, false
		}
		cmd, ok := SanitizeConsoleCommand(strVal(params["command"]))
		if !ok {
			return nil, false
		}
		return &model.AssistantProposal{
			ID:           newProposalID(),
			Kind:         "send_command",
			Title:        tr(lang, "Enviar comando a consola", "Send console command", "Enviar comando ao console", "Envoyer une commande", "Konsolenbefehl senden"),
			Summary:      fmt.Sprintf("%s → /%s", srv.Name, cmd),
			ConfirmLabel: tr(lang, "Ejecutar comando", "Run command", "Executar comando", "Exécuter", "Ausführen"),
			ServerID:     srv.ID,
			ServerName:   srv.Name,
			Details: []model.AssistantProposalDetail{
				{Label: tr(lang, "Servidor", "Server", "Servidor", "Serveur", "Server"), Value: srv.Name},
				{Label: tr(lang, "Comando", "Command", "Comando", "Commande", "Befehl"), Value: cmd},
			},
			Params: map[string]string{
				"serverId": srv.ID,
				"command":  cmd,
			},
		}, true
	}

	return nil, false
}

func pick(cond bool, a, b string) string {
	if cond {
		return a
	}
	return b
}

func tr(lang, es, en, pt, fr, de string) string {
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

// TryDeterministicProposal handles obvious direct action requests offline in Instant mode
// across ES, EN, PT, FR, and DE.
func TryDeterministicProposal(userMsg, lang string, snap RuntimeSnapshot) (*model.AssistantProposal, string) {
	low := foldText(userMsg)

	// 1. create_server
	if (strings.Contains(low, "crea") && strings.Contains(low, "servidor")) ||
		(strings.Contains(low, "create") && strings.Contains(low, "server")) ||
		(strings.Contains(low, "cria") && strings.Contains(low, "servidor")) ||
		(strings.Contains(low, "creer") && strings.Contains(low, "serveur")) ||
		(strings.Contains(low, "erstell") && strings.Contains(low, "server")) {
		var detectedType string
		for _, tok := range []string{"neoforge", "papermc", "paper", "purpur", "folia", "spigot", "fabric", "quilt", "forge", "arclight", "mohist", "vanilla"} {
			if strings.Contains(low, tok) {
				detectedType = tok
				break
			}
		}
		verMatch := cmdVerRe.FindStringSubmatch(userMsg)
		if detectedType != "" && verMatch != nil {
			params := map[string]any{
				"type":      detectedType,
				"mcVersion": verMatch[1],
			}
			if rm := cmdRamRe.FindStringSubmatch(userMsg); rm != nil {
				if val, err := strconv.ParseFloat(rm[1], 64); err == nil {
					unit := strings.ToLower(rm[2])
					if unit == "gb" || unit == "g" {
						params["memoryMB"] = val * 1024
					} else {
						params["memoryMB"] = val
					}
				}
			}
			if nm := cmdNameRe.FindStringSubmatch(userMsg); nm != nil {
				params["name"] = strings.TrimSpace(nm[1])
			}
			raw, _ := json.Marshal(map[string]any{"kind": "create_server", "params": params})
			if prop, ok := ParseAndValidateProposal(string(raw), lang, snap); ok {
				msg := tr(lang,
					"Preparé la tarjeta para crear tu servidor. Pulsa **Confirmar y crear** y CraftDeck revisará Java y descargará todo automáticamente.",
					"I prepared the server creation card below. Click **Confirm & create** and CraftDeck will check Java and download everything automatically.",
					"Preparei o cartão abaixo para criar seu servidor. Clique em **Confirmar e criar** e o CraftDeck verificará o Java e baixará tudo automaticamente.",
					"J'ai préparé la carte de création ci-dessous. Cliquez sur **Confirmer et créer** pour vérifier Java et tout télécharger automatiquement.",
					"Ich habe die Server-Erstellungskarte vorbereitet. Klicke auf **Bestätigen & erstellen**, damit CraftDeck Java prüft und alles herunterlädt.",
				)
				return prop, msg
			}
		}
	}

	// Below actions require a selected server.
	if !snap.ServerSelected && snap.ServerID == "" {
		return nil, ""
	}

	// 2. server_power
	if strings.Contains(low, "reinicia") || strings.Contains(low, "restart") || strings.Contains(low, "redemarr") || strings.Contains(low, "neustart") {
		raw, _ := json.Marshal(map[string]any{"kind": "server_power", "params": map[string]any{"action": "restart"}})
		if prop, ok := ParseAndValidateProposal(string(raw), lang, snap); ok {
			return prop, tr(lang, "Listo para reiniciar el servidor. Confirma abajo:", "Ready to restart your server. Confirm below:", "Pronto para reiniciar o servidor. Confirme abaixo:", "Prêt à redémarrer le serveur. Confirmez ci-dessous :", "Bereit zum Neustart des Servers. Unten bestätigen:")
		}
	}
	if strings.Contains(low, "deten") || strings.Contains(low, "apaga") || strings.Contains(low, "stop server") || strings.Contains(low, "parar servidor") || strings.Contains(low, "arreter") || strings.Contains(low, "stoppen") {
		raw, _ := json.Marshal(map[string]any{"kind": "server_power", "params": map[string]any{"action": "stop"}})
		if prop, ok := ParseAndValidateProposal(string(raw), lang, snap); ok {
			return prop, tr(lang, "Listo para detener el servidor. Confirma abajo:", "Ready to stop your server. Confirm below:", "Pronto para parar o servidor. Confirme abaixo:", "Prêt à arrêter le serveur. Confirmez ci-dessous :", "Bereit zum Stoppen des Servers. Unten bestätigen:")
		}
	}
	if (strings.Contains(low, "inicia") || strings.Contains(low, "arranca") || strings.Contains(low, "enciende") || strings.Contains(low, "start server") || strings.Contains(low, "demarrer") || strings.Contains(low, "starten")) &&
		!strings.Contains(low, "no ") {
		raw, _ := json.Marshal(map[string]any{"kind": "server_power", "params": map[string]any{"action": "start"}})
		if prop, ok := ParseAndValidateProposal(string(raw), lang, snap); ok {
			return prop, tr(lang, "Listo para iniciar el servidor. Confirma abajo:", "Ready to start your server. Confirm below:", "Pronto para iniciar o servidor. Confirme abaixo:", "Prêt à démarrer le serveur. Confirmez ci-dessous :", "Bereit zum Starten des Servers. Unten bestätigen:")
		}
	}

	// 3. create_backup
	if strings.Contains(low, "backup") || strings.Contains(low, "respaldo") || strings.Contains(low, "copia de seguridad") || strings.Contains(low, "sauvegarde") || strings.Contains(low, "sicherung") {
		raw, _ := json.Marshal(map[string]any{"kind": "create_backup", "params": map[string]any{}})
		if prop, ok := ParseAndValidateProposal(string(raw), lang, snap); ok {
			return prop, tr(lang, "Listo para crear un respaldo ZIP de tu mundo. Confirma abajo:", "Ready to create a ZIP backup of your world. Confirm below:", "Pronto para criar um backup ZIP do seu mundo. Confirme abaixo:", "Prêt à créer une sauvegarde ZIP de votre monde. Confirmez ci-dessous :", "Bereit für ein ZIP-Backup deiner Welt. Unten bestätigen:")
		}
	}

	// 4. tunnel_control
	if strings.Contains(low, "pinggy") || strings.Contains(low, "playit") {
		prov := "pinggy"
		if strings.Contains(low, "playit") {
			prov = "playit"
		}
		act := "start"
		if strings.Contains(low, "cierra") || strings.Contains(low, "deten") || strings.Contains(low, "stop") || strings.Contains(low, "close") || strings.Contains(low, "fech") || strings.Contains(low, "ferm") {
			act = "stop"
		}
		raw, _ := json.Marshal(map[string]any{"kind": "tunnel_control", "params": map[string]any{"action": act, "provider": prov}})
		if prop, ok := ParseAndValidateProposal(string(raw), lang, snap); ok {
			return prop, tr(lang, fmt.Sprintf("Listo para gestionar el túnel %s. Confirma abajo:", prov), fmt.Sprintf("Ready to %s %s tunnel. Confirm below:", act, prov), fmt.Sprintf("Pronto para gerenciar o túnel %s. Confirme abaixo:", prov), fmt.Sprintf("Prêt à gérer le tunnel %s. Confirmez ci-dessous :", prov), fmt.Sprintf("Bereit für den Tunnel %s. Unten bestätigen:", prov))
		}
	}

	// 5. manage_player (op / deop / whitelist)
	if m := cmdDeopRe.FindStringSubmatch(userMsg); m != nil {
		raw, _ := json.Marshal(map[string]any{"kind": "manage_player", "params": map[string]any{"action": "deop", "player": m[1]}})
		if prop, ok := ParseAndValidateProposal(string(raw), lang, snap); ok {
			return prop, tr(lang, "Confirma para quitar permisos de OP:", "Confirm removing operator permissions:", "Confirme para remover permissões de OP:", "Confirmez la suppression des permissions OP :", "Entzug der OP-Rechte bestätigen:")
		}
	} else if m := cmdOpRe.FindStringSubmatch(userMsg); m != nil {
		raw, _ := json.Marshal(map[string]any{"kind": "manage_player", "params": map[string]any{"action": "op", "player": m[1]}})
		if prop, ok := ParseAndValidateProposal(string(raw), lang, snap); ok {
			return prop, tr(lang, "Confirma para dar permisos de OP:", "Confirm granting operator permissions:", "Confirme para conceder permissões de OP:", "Confirmez l'attribution des permissions OP :", "Vergabe der OP-Rechte bestätigen:")
		}
	} else if strings.Contains(low, "whitelist") {
		if m := cmdWhitelistAddRe.FindStringSubmatch(userMsg); m != nil && !strings.EqualFold(m[1], "whitelist") {
			raw, _ := json.Marshal(map[string]any{"kind": "manage_player", "params": map[string]any{"action": "whitelist_add", "player": m[1]}})
			if prop, ok := ParseAndValidateProposal(string(raw), lang, snap); ok {
				return prop, tr(lang, "Confirma para añadir el jugador a la whitelist:", "Confirm adding player to whitelist:", "Confirme para adicionar o jogador à whitelist:", "Confirmez l'ajout du joueur à la whitelist :", "Hinzufügen des Spielers zur Whitelist bestätigen:")
			}
		}
	}

	// 6. export_package (.craftdeck to Desktop / Downloads / Documents / custom folder / Google Drive)
	if strings.Contains(low, "exporta") || strings.Contains(low, "export") || strings.Contains(low, "empaquet") || strings.Contains(low, ".craftdeck") {
		dest := "desktop"
		customDir := ""
		if strings.Contains(low, "google drive") || strings.Contains(low, " drive") || strings.HasSuffix(low, "drive") {
			dest = "drive"
		} else if wm := cmdWinPathRe.FindStringSubmatch(userMsg); wm != nil {
			dest = "custom"
			customDir = strings.TrimSpace(wm[1])
		} else if um := cmdUnixPathRe.FindStringSubmatch(userMsg); um != nil {
			dest = "custom"
			customDir = strings.TrimSpace(um[1])
		} else if strings.Contains(low, "descarga") || strings.Contains(low, "download") {
			dest = "downloads"
		} else if strings.Contains(low, "documento") || strings.Contains(low, "document") {
			dest = "documents"
		}
		lightweight := strings.Contains(low, "liger") || strings.Contains(low, "lightweight") || strings.Contains(low, "sin motor") || strings.Contains(low, "without engine")
		params := map[string]any{
			"destination": dest,
			"lightweight": lightweight,
		}
		if customDir != "" {
			params["dir"] = customDir
		}
		raw, _ := json.Marshal(map[string]any{"kind": "export_package", "params": params})
		if prop, ok := ParseAndValidateProposal(string(raw), lang, snap); ok {
			return prop, tr(lang,
				"Preparé la exportación en formato **.craftdeck**. Confirma abajo para empaquetar tu servidor:",
				"I prepared the **.craftdeck** export card. Confirm below to package your server:",
				"Preparei a exportação em formato **.craftdeck**. Confirme abaixo para empacotar seu servidor:",
				"J'ai préparé l'exportation **.craftdeck**. Confirmez ci-dessous pour empaqueter votre serveur :",
				"Ich habe den **.craftdeck**-Export vorbereitet. Unten bestätigen, um deinen Server zu packen:",
			)
		}
	}

	// 7. optimize_server (apply Aikar flags + balanced chunk distances)
	if (strings.Contains(low, "optimiza") || strings.Contains(low, "optimize") || strings.Contains(low, "mejorar rendimiento") || strings.Contains(low, "reduce lag") || strings.Contains(low, "reducir lag") || strings.Contains(low, "quitar lag")) &&
		!strings.Contains(low, "como ") && !strings.Contains(low, "how ") && !strings.Contains(low, "?") {
		params := map[string]any{
			"jvmPreset":          "aikar",
			"viewDistance":       8,
			"simulationDistance": 6,
		}
		if rm := cmdRamRe.FindStringSubmatch(userMsg); rm != nil {
			if val, err := strconv.ParseFloat(rm[1], 64); err == nil {
				unit := strings.ToLower(rm[2])
				if unit == "gb" || unit == "g" {
					params["memoryMB"] = val * 1024
				} else {
					params["memoryMB"] = val
				}
			}
		}
		raw, _ := json.Marshal(map[string]any{"kind": "optimize_server", "params": params})
		if prop, ok := ParseAndValidateProposal(string(raw), lang, snap); ok {
			return prop, tr(lang,
				"Preparé un ajuste de rendimiento recomendado (flags de Aikar y chunks balanceados). Confirma abajo para aplicarlo:",
				"I prepared a recommended performance tweak (Aikar flags and balanced chunks). Confirm below to apply:",
				"Preparei um ajuste de desempenho recomendado (flags de Aikar e chunks balanceados). Confirme abaixo para aplicar:",
				"J'ai préparé un réglage de performance recommandé (flags Aikar et chunks équilibrés). Confirmez ci-dessous :",
				"Ich habe empfohlene Leistungsoptimierungen (Aikar-Flags und ausgewogene Chunks) vorbereitet. Unten bestätigen:",
			)
		}
	}

	// 8. update_properties (difficulty, gamemode, pvp, online-mode, white-list, max-players, view/sim distance, flight, hardcore, cmd blocks, motd)
	propUpdates := map[string]any{}
	if strings.Contains(low, "pacifico") || strings.Contains(low, "peaceful") || strings.Contains(low, "friedlich") {
		propUpdates["difficulty"] = "peaceful"
	} else if strings.Contains(low, "facil") || strings.Contains(low, "easy") || strings.Contains(low, "einfach") {
		propUpdates["difficulty"] = "easy"
	} else if strings.Contains(low, "dificil") || strings.Contains(low, "hard ") || strings.HasSuffix(low, "hard") || strings.Contains(low, "schwer") {
		propUpdates["difficulty"] = "hard"
	} else if strings.Contains(low, "dificultad normal") || strings.Contains(low, "difficulty normal") || strings.Contains(low, "dificuldade normal") {
		propUpdates["difficulty"] = "normal"
	}

	if strings.Contains(low, "creativo") || strings.Contains(low, "creative") || strings.Contains(low, "kreativ") {
		propUpdates["gamemode"] = "creative"
	} else if strings.Contains(low, "supervivencia") || strings.Contains(low, "survival") || strings.Contains(low, "sobrevivencia") || strings.Contains(low, "ubereleben") || strings.Contains(low, "uberleben") {
		propUpdates["gamemode"] = "survival"
	} else if strings.Contains(low, "aventura") || strings.Contains(low, "adventure") || strings.Contains(low, "abenteuer") {
		propUpdates["gamemode"] = "adventure"
	} else if strings.Contains(low, "espectador") || strings.Contains(low, "spectator") || strings.Contains(low, "zuschauer") {
		propUpdates["gamemode"] = "spectator"
	}

	wantsOff := strings.Contains(low, "desactiv") || strings.Contains(low, "quita") || strings.Contains(low, "disable") || strings.Contains(low, "turn off") || strings.Contains(low, "apaga") || strings.Contains(low, "deaktiv") || strings.Contains(low, "desabilit") || strings.Contains(low, "desactiv") || strings.Contains(low, "false") || strings.Contains(low, "sin ")
	wantsOn := strings.Contains(low, "activ") || strings.Contains(low, "pon ") || strings.Contains(low, "habilit") || strings.Contains(low, "enable") || strings.Contains(low, "turn on") || strings.Contains(low, "aktiv") || strings.Contains(low, "true") || strings.Contains(low, "con ")

	if strings.Contains(low, "pvp") && (wantsOff || wantsOn) {
		propUpdates["pvp"] = !wantsOff
	}
	if strings.Contains(low, "no premium") || strings.Contains(low, "pirata") || strings.Contains(low, "crack") || strings.Contains(low, "offline mode") || strings.Contains(low, "modo offline") {
		propUpdates["online-mode"] = false
	} else if strings.Contains(low, "online-mode") && (wantsOff || wantsOn) {
		propUpdates["online-mode"] = !wantsOff
	}
	if (strings.Contains(low, "white-list") || strings.Contains(low, "whitelist")) && (wantsOff || wantsOn) {
		propUpdates["white-list"] = !wantsOff
	}
	if (strings.Contains(low, "vuelo") || strings.Contains(low, "flight") || strings.Contains(low, "allow-flight")) && (wantsOff || wantsOn) {
		propUpdates["allow-flight"] = !wantsOff
	}
	if strings.Contains(low, "hardcore") && (wantsOff || wantsOn) {
		propUpdates["hardcore"] = !wantsOff
	}
	if (strings.Contains(low, "bloques de comandos") || strings.Contains(low, "command block") || strings.Contains(low, "enable-command-block")) && (wantsOff || wantsOn) {
		propUpdates["enable-command-block"] = !wantsOff
	}
	if m := cmdMaxPlayersRe.FindStringSubmatch(userMsg); m != nil {
		propUpdates["max-players"] = m[1]
	}
	if m := cmdViewDistRe.FindStringSubmatch(userMsg); m != nil {
		propUpdates["view-distance"] = m[1]
	}
	if m := cmdSimDistRe.FindStringSubmatch(userMsg); m != nil {
		propUpdates["simulation-distance"] = m[1]
	}
	if m := cmdMotdRe.FindStringSubmatch(userMsg); m != nil {
		propUpdates["motd"] = m[1]
	}
	if len(propUpdates) > 0 {
		raw, _ := json.Marshal(map[string]any{"kind": "update_properties", "params": map[string]any{"properties": propUpdates}})
		if prop, ok := ParseAndValidateProposal(string(raw), lang, snap); ok {
			return prop, tr(lang,
				"Preparé los cambios para **server.properties**. Confirma abajo para aplicarlos:",
				"I prepared the **server.properties** changes. Confirm below to apply:",
				"Preparei as alterações para **server.properties**. Confirme abaixo para aplicar:",
				"J'ai préparé les modifications de **server.properties**. Confirmez ci-dessous :",
				"Ich habe die Änderungen an **server.properties** vorbereitet. Unten bestätigen:",
			)
		}
	}

	// 9. update_server_config (RAM / Aikar / port)
	cfgUpdates := map[string]any{}
	if strings.Contains(low, "ram") || strings.Contains(low, "memoria") || strings.Contains(low, "memory") {
		if (strings.Contains(low, "sube") || strings.Contains(low, "pon") || strings.Contains(low, "cambia") || strings.Contains(low, "asigna") || strings.Contains(low, "set") || strings.Contains(low, "increase") || strings.Contains(low, "muda") || strings.Contains(low, "define") || strings.Contains(low, "setz")) && !strings.Contains(low, "?") {
			if rm := cmdRamRe.FindStringSubmatch(userMsg); rm != nil {
				if val, err := strconv.ParseFloat(rm[1], 64); err == nil {
					unit := strings.ToLower(rm[2])
					if unit == "gb" || unit == "g" {
						cfgUpdates["memoryMB"] = val * 1024
					} else {
						cfgUpdates["memoryMB"] = val
					}
				}
			}
		}
	}
	if strings.Contains(low, "aikar") {
		cfgUpdates["jvmPreset"] = "aikar"
	}
	if pm := cmdPortRe.FindStringSubmatch(userMsg); pm != nil && !strings.Contains(low, "?") {
		cfgUpdates["port"] = pm[1]
	}
	if len(cfgUpdates) > 0 {
		raw, _ := json.Marshal(map[string]any{"kind": "update_server_config", "params": cfgUpdates})
		if prop, ok := ParseAndValidateProposal(string(raw), lang, snap); ok {
			return prop, tr(lang,
				"Preparé los cambios de configuración del servidor. Confirma abajo para guardarlos:",
				"I prepared the server configuration changes. Confirm below to save:",
				"Preparei as alterações de configuração do servidor. Confirme abaixo para salvar:",
				"J'ai préparé les modifications de configuration. Confirmez ci-dessous :",
				"Ich habe die Änderungen an der Serverkonfiguration vorbereitet. Unten bestätigen:",
			)
		}
	}

	return nil, ""
}
