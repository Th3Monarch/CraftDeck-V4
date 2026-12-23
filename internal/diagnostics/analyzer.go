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
	"time"

	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/model"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/version"
)

var (
	classFileVerRe    = regexp.MustCompile(`class file version (\d+)\.0`)
	missingModRe      = regexp.MustCompile(`(?i)(?:requires|missing(?: or unsupported)?(?: mandatory)? dependenc(?:y|ies)?:?\s*)([a-z0-9_-]{2,32})`)
	playerChatLineRe  = regexp.MustCompile(`(?i)^\[[^\]]+\](?:\s+\[[^\]]+\]){0,2}:\s+(?:\[Not Secure\]\s+)?<[^>]+>\s+`)
	pluginEnableErrRe = regexp.MustCompile(`(?i)error occurred while enabling ([a-z0-9_.-]+)`)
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

	hasCleanStart := false
	candidates := make([]diagCandidate, 0, len(lines)+64)
	for _, l := range lines {
		if l.Level == "command" {
			continue
		}
		if playerChatLineRe.MatchString(l.Text) || strings.Contains(strings.ToLower(l.Text), "async chat thread") {
			continue
		}
		low := strings.ToLower(l.Text)
		if strings.Contains(low, "done (") && strings.Contains(low, "for help") {
			hasCleanStart = true
		}
		infoOnly := l.Level == "info" || (l.Level == "" && isStructuredInfoLine(l.Text))
		candidates = append(candidates, diagCandidate{text: l.Text, infoOnlyEULA: infoOnly})
	}

	// Also inspect the most recent crash report (first 6000 bytes) if present and not superseded by a clean boot
	if serverDir != "" && !hasCleanStart {
		if crashText := readLatestCrashReport(serverDir); crashText != "" {
			for _, ln := range strings.Split(crashText, "\n") {
				candidates = append(candidates, diagCandidate{text: ln, infoOnlyEULA: false})
			}
		}
	}

	var (
		hasAlphaServer     bool
		alphaSourceLine    string
		hasGeyserErr       bool
		geyserSourceLine   string
		hasOtherPluginErr  bool
		otherPluginName    string
		otherPluginSrcLine string
		hasModErr          bool
		modSourceLine      string
	)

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

		if strings.Contains(lower, "-alpha.jar") ||
			strings.Contains(lower, "experimental build") ||
			strings.Contains(lower, "you are running an experimental") {
			if !hasAlphaServer {
				hasAlphaServer = true
				alphaSourceLine = trimLine(text)
			}
		}

		isGeyserLine := strings.Contains(lower, "error occurred while enabling floodgate") ||
			strings.Contains(lower, "error occurred while enabling geyser") ||
			strings.Contains(lower, "startclientverification cannot be null") ||
			(strings.Contains(lower, "org.geysermc.") &&
				(strings.Contains(lower, "classnotfoundexception") ||
					strings.Contains(lower, "nosuchmethoderror") ||
					strings.Contains(lower, "nosuchfielderror") ||
					strings.Contains(lower, "exceptionininitializererror")))
		if isGeyserLine {
			if !hasGeyserErr {
				hasGeyserErr = true
				geyserSourceLine = trimLine(text)
			}
		} else {
			if m := pluginEnableErrRe.FindStringSubmatch(text); m != nil {
				plugName := strings.TrimSpace(m[1])
				plugLower := strings.ToLower(plugName)
				if !strings.HasPrefix(plugLower, "geyser") && !strings.HasPrefix(plugLower, "floodgate") {
					if !hasOtherPluginErr {
						hasOtherPluginErr = true
						otherPluginName = plugName
						otherPluginSrcLine = trimLine(text)
					}
				}
			} else if strings.Contains(lower, "unsupported api version") || strings.Contains(lower, "could not load 'plugins/") {
				if !hasOtherPluginErr {
					hasOtherPluginErr = true
					otherPluginSrcLine = trimLine(text)
				}
			}
		}

		if strings.Contains(lower, "incompatible mods found") ||
			strings.Contains(lower, "mod loading has failed") ||
			strings.Contains(lower, "fml.modloading.modloadingexception") ||
			strings.Contains(lower, "mixinapplyerror") ||
			strings.Contains(lower, "mixin.transformer.throwables") {
			if !hasModErr {
				hasModErr = true
				modSourceLine = trimLine(text)
			}
		}
	}

	if hasGeyserErr {
		title := "GeyserMC / Floodgate incompatible con esta versión"
		if strings.TrimSpace(mcVersion) != "" {
			title = fmt.Sprintf("GeyserMC / Floodgate incompatible con Minecraft %s", strings.TrimSpace(mcVersion))
		}
		add(model.DiagnosticIssue{
			ID:          "geyser_floodgate_incompatible",
			Severity:    "error",
			Title:       title,
			Explanation: "La versión actual de GeyserMC / Floodgate aún no soporta esta versión de Minecraft o Paper (algo común en builds alfa o recién lanzados), por lo que el Crossplay Bedrock (puerto UDP 19132) quedó desactivado. Usa la versión estable anterior (ej. Paper 26.3 o 1.21.x), o actualiza/desactiva Geyser y Floodgate hasta que publiquen soporte.",
			ActionType:  "open_addons",
			ActionLabel: "Gestionar plugins",
			SourceLine:  geyserSourceLine,
		})
	}

	if hasOtherPluginErr {
		title := "Un plugin falló al iniciar por incompatibilidad"
		if otherPluginName != "" {
			title = fmt.Sprintf("Plugin incompatible con esta versión (%s)", otherPluginName)
		}
		add(model.DiagnosticIssue{
			ID:          "plugin_version_incompatible",
			Severity:    "error",
			Title:       title,
			Explanation: "Este plugin falló al inicializarse en la versión actual del servidor (probablemente fue compilado para otra API de Minecraft/Paper o no funciona en un build alfa). Actualízalo o desactívalo en Mods / Plugins, o cambia el servidor a una versión estable.",
			ActionType:  "open_addons",
			ActionLabel: "Abrir Mods / Plugins",
			SourceLine:  otherPluginSrcLine,
		})
	}

	if hasModErr {
		add(model.DiagnosticIssue{
			ID:          "mod_incompatible",
			Severity:    "error",
			Title:       "Error de compatibilidad entre mods",
			Explanation: "Uno o más mods tienen conflicto con la versión de Minecraft/loader o entre sí (error de Mixin o carga de mod). Revisa o desactiva los mods agregados recientemente en Mods / Plugins.",
			ActionType:  "open_addons",
			ActionLabel: "Abrir Mods / Plugins",
			SourceLine:  modSourceLine,
		})
	}

	if hasAlphaServer {
		add(model.DiagnosticIssue{
			ID:          "alpha_server_build",
			Severity:    "warn",
			Title:       "Servidor en build alfa / experimental",
			Explanation: "Los builds alfa o experimentales modifican clases internas del servidor y suelen romper plugins como GeyserMC, Floodgate u otros complementos dependientes de NMS. Usa la versión estable anterior para compatibilidad completa.",
			ActionType:  "none",
			SourceLine:  alphaSourceLine,
		})
	}

	return issues
}

// ReconcileJavaMismatch drops stale java_version_mismatch issues once the server's active Java
// satisfies the required major version, or switches the prompt to "use existing Java" when a
// compatible runtime is already installed on disk but not yet assigned to this server.
func ReconcileJavaMismatch(issues []model.DiagnosticIssue, check model.JavaCheckResult) []model.DiagnosticIssue {
	out := make([]model.DiagnosticIssue, 0, len(issues))
	for _, iss := range issues {
		if iss.ID != "java_version_mismatch" {
			out = append(out, iss)
			continue
		}
		targetMajor, _ := strconv.Atoi(strings.TrimSpace(iss.ActionValue))
		if targetMajor > 0 && check.SelectedMajor >= targetMajor {
			continue
		}
		hasCompatible := false
		for _, inst := range check.Installations {
			if targetMajor > 0 && inst.MajorVersion >= targetMajor {
				hasCompatible = true
				break
			}
		}
		if hasCompatible && targetMajor > 0 {
			iss.Title = fmt.Sprintf("Este servidor aún no usa Java %d", targetMajor)
			if check.SelectedMajor > 0 {
				iss.Explanation = fmt.Sprintf("Java %d ya está instalado en tu equipo, pero este servidor está usando Java %d. Haz clic para asignarle Java %d.", targetMajor, check.SelectedMajor, targetMajor)
			} else {
				iss.Explanation = fmt.Sprintf("Java %d ya está instalado en tu equipo. Haz clic para asignarlo a este servidor.", targetMajor)
			}
			iss.ActionLabel = fmt.Sprintf("Usar Java %d en este servidor", targetMajor)
			iss.ActionType = "install_java"
			iss.ActionValue = strconv.Itoa(targetMajor)
		}
		out = append(out, iss)
	}
	return out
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

// AnalyzeServer inspects console lines (and crash reports when stopped) and reconciles Java mismatch issues.
func AnalyzeServer(lines []model.ConsoleLine, mcVersion, serverDir string, running bool, checkJava func() model.JavaCheckResult) []model.DiagnosticIssue {
	crashDir := serverDir
	if running {
		crashDir = ""
	}
	issues := Analyze(lines, mcVersion, crashDir)
	if checkJava != nil {
		for _, iss := range issues {
			if iss.ID == "java_version_mismatch" {
				issues = ReconcileJavaMismatch(issues, checkJava())
				break
			}
		}
	}
	return issues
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
	if crashInfo, err := os.Stat(latest); err == nil {
		latestLog := filepath.Join(serverDir, "logs", "latest.log")
		if logInfo, lerr := os.Stat(latestLog); lerr == nil {
			if logInfo.ModTime().Sub(crashInfo.ModTime()) > 15*time.Second {
				return ""
			}
		}
	}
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
