package diagnostics

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"minecraft-server-manager/internal/model"
	"minecraft-server-manager/internal/version"
)

var (
	classFileVerRe   = regexp.MustCompile(`class file version (\d+)\.0`)
	missingModRe     = regexp.MustCompile(`(?i)(?:requires|missing(?: or unsupported)?(?: mandatory)? dependenc(?:y|ies)?:?\s*)([a-z0-9_-]{2,32})`)
	playerChatLineRe = regexp.MustCompile(`(?i)^\[[^\]]+\](?:\s+\[[^\]]+\]){0,2}:\s+(?:\[Not Secure\]\s+)?<[^>]+>\s+`)
)

type diagCandidate struct {
	text            string
	infoOnlyEULA    bool
}

func isStructuredInfoLine(text string) bool {
	idx := strings.Index(text, "]:")
	if idx <= 0 {
		return false
	}
	hdr := strings.ToUpper(text[:idx+2])
	return (strings.Contains(hdr, "/INFO]") || strings.Contains(hdr, " INFO]") || strings.Contains(hdr, "[INFO]")) &&
		!strings.Contains(hdr, "WARN") && !strings.Contains(hdr, "ERROR") && !strings.Contains(hdr, "FATAL")
}

// Analyze inspects recent console lines (and optionally the latest crash report) and returns actionable issues.
func Analyze(lines []model.ConsoleLine, mcVersion, serverDir string) []model.DiagnosticIssue {
	seen := make(map[string]bool)
	issues := make([]model.DiagnosticIssue, 0, 4)

	add := func(issue model.DiagnosticIssue) {
		if seen[issue.ID] {
			return
		}
		seen[issue.ID] = true
		issues = append(issues, issue)
	}

	candidates := make([]diagCandidate, 0, len(lines)+64)
	for _, l := range lines {
		if l.Level == "command" {
			continue
		}
		if playerChatLineRe.MatchString(l.Text) || strings.Contains(strings.ToLower(l.Text), "async chat thread") {
			continue
		}
		infoOnly := l.Level == "info" || (l.Level == "" && isStructuredInfoLine(l.Text))
		candidates = append(candidates, diagCandidate{text: l.Text, infoOnlyEULA: infoOnly})
	}

	// Also inspect the most recent crash report (first 6000 bytes) if present
	if serverDir != "" {
		if crashText := readLatestCrashReport(serverDir); crashText != "" {
			for _, ln := range strings.Split(crashText, "\n") {
				candidates = append(candidates, diagCandidate{text: ln, infoOnlyEULA: false})
			}
		}
	}

	for _, cand := range candidates {
		text := cand.text
		lower := strings.ToLower(text)

		if strings.Contains(lower, "you need to agree to the eula") {
			add(model.DiagnosticIssue{
				ID:          "eula_not_accepted",
				Severity:    "warn",
				Title:       "Falta aceptar el EULA de Minecraft",
				Explanation: "El archivo eula.txt no está marcado como eula=true.",
				ActionType:  "accept_eula",
				ActionLabel: "Aceptar EULA",
				SourceLine:  trimLine(text),
			})
		}
		if cand.infoOnlyEULA {
			continue
		}

		if strings.Contains(lower, "failed to bind to port") || strings.Contains(lower, "address already in use") {
			add(model.DiagnosticIssue{
				ID:          "port_in_use",
				Severity:    "error",
				Title:       "El puerto del servidor ya está ocupado",
				Explanation: "Otro servidor o programa está usando el mismo puerto TCP en tu PC. Cambia el puerto en Configuración (por ejemplo a 25566) o detén el otro proceso.",
				ActionType:  "change_port",
				ActionLabel: "Ir a Configuración",
				SourceLine:  trimLine(text),
			})
		}

		if strings.Contains(lower, "unsupportedclassversionerror") || strings.Contains(lower, "compiled by a more recent version of the java runtime") {
			reqJava, _ := version.JavaRequirement(mcVersion)
			if m := classFileVerRe.FindStringSubmatch(text); m != nil {
				if cf, err := strconv.Atoi(m[1]); err == nil && cf >= 52 {
					reqJava = cf - 44 // Java class file version 65 = Java 21, 69 = Java 25
				}
			}
			// Snap to nearest supported LTS/Adoptium portable major
			targetMajor := snapJavaMajor(reqJava)
			add(model.DiagnosticIssue{
				ID:          "java_version_mismatch",
				Severity:    "error",
				Title:       fmt.Sprintf("Versión de Java incompatible (se necesita Java %d+)", targetMajor),
				Explanation: fmt.Sprintf("Este servidor requiere Java %d o superior para arrancar. Puedes instalarlo automáticamente en modo portable sin permisos de administrador.", targetMajor),
				ActionType:  "install_java",
				ActionLabel: fmt.Sprintf("Instalar Java %d ahora", targetMajor),
				ActionValue: strconv.Itoa(targetMajor),
				SourceLine:  trimLine(text),
			})
		}

		if strings.Contains(lower, "outofmemoryerror") || strings.Contains(lower, "java heap space") {
			add(model.DiagnosticIssue{
				ID:          "out_of_memory",
				Severity:    "error",
				Title:       "El servidor se quedó sin memoria RAM",
				Explanation: "La RAM asignada no es suficiente para el mundo, los jugadores o los mods cargados. Sube la memoria asignada en Configuración.",
				ActionType:  "increase_ram",
				ActionLabel: "Aumentar RAM",
				SourceLine:  trimLine(text),
			})
		}

		if strings.Contains(lower, "mod resolution failed") ||
			strings.Contains(lower, "missing or unsupported mandatory dependencies") ||
			strings.Contains(lower, "missing dependencies") ||
			strings.Contains(lower, "could not find required mod") {
			modName := ""
			if m := missingModRe.FindStringSubmatch(text); m != nil {
				modName = m[1]
			}
			add(model.DiagnosticIssue{
				ID:          "missing_dependency",
				Severity:    "error",
				Title:       "Falta una librería o mod requerido",
				Explanation: "Uno de tus mods/plugins necesita una dependencia adicional para funcionar. Búscala e instálala desde la pestaña Mods / Plugins.",
				ActionType:  "open_addons",
				ActionLabel: "Abrir tienda Modrinth",
				ActionValue: modName,
				SourceLine:  trimLine(text),
			})
		}
	}

	return issues
}

func snapJavaMajor(v int) int {
	switch {
	case v >= 22:
		return 25
	case v >= 18:
		return 21
	case v >= 12:
		return 17
	default:
		return 8
	}
}

func trimLine(s string) string {
	s = strings.TrimSpace(s)
	if len(s) > 160 {
		return s[:160] + "..."
	}
	return s
}

func readLatestCrashReport(serverDir string) string {
	dir := filepath.Join(serverDir, "crash-reports")
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) == 0 {
		return ""
	}
	var names []string
	for _, e := range entries {
		// Accept regular files only; reject symlinks and directories
		if !e.Type().IsRegular() {
			continue
		}
		if strings.HasSuffix(strings.ToLower(e.Name()), ".txt") {
			names = append(names, e.Name())
		}
	}
	if len(names) == 0 {
		return ""
	}
	sort.Strings(names)
	latest := filepath.Join(dir, names[len(names)-1])
	f, err := os.Open(latest)
	if err != nil {
		return ""
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, 6000))
	if err != nil {
		return ""
	}
	return string(raw)
}
