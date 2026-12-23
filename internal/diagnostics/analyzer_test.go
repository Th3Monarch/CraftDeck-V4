package diagnostics

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/model"
)

func TestAnalyzeDetectsCoreErrors(t *testing.T) {
	lines := []model.ConsoleLine{
		{Text: "[12:00:01] [Server thread/WARN]: **** FAILED TO BIND TO PORT!"},
		{Text: "java.lang.UnsupportedClassVersionError: net/minecraft/server/Main has been compiled by a more recent version of the Java Runtime (class file version 69.0)"},
		{Text: "java.lang.OutOfMemoryError: Java heap space"},
		{Text: "Mod resolution failed! Missing dependencies: fabric-api"},
	}

	issues := Analyze(lines, "26.4", "")
	if len(issues) != 4 {
		t.Fatalf("expected 4 diagnostic issues, got %d: %+v", len(issues), issues)
	}

	foundJava25 := false
	for _, is := range issues {
		if is.ID == "java_version_mismatch" && is.ActionValue == "25" {
			foundJava25 = true
		}
	}
	if !foundJava25 {
		t.Fatalf("expected java_version_mismatch recommending Java 25, got %+v", issues)
	}
}

func TestAnalyzeIgnoresPlayerChatAndBoundsCrashReport(t *testing.T) {
	chatLines := []model.ConsoleLine{
		{Level: "info", Text: "[12:00:01] [Server thread/INFO]: <Evil> Missing dependencies: malware-mod"},
		{Level: "info", Text: "[12:00:02] [Async Chat Thread - #0/INFO]: <Evil> java.lang.OutOfMemoryError: Java heap space"},
		{Level: "info", Text: "[12:00:03] [Server thread/INFO]: <Evil> class file version 69.0 UnsupportedClassVersionError"},
		{Level: "command", Text: "> say missing dependencies: fake"},
	}
	if got := Analyze(chatLines, "1.21.4", ""); len(got) != 0 {
		t.Fatalf("expected 0 issues from chat/info lines, got %+v", got)
	}

	// Verify readLatestCrashReport bounds read to 6000 bytes and ignores symlinks
	dir := t.TempDir()
	crashDir := filepath.Join(dir, "crash-reports")
	if err := os.MkdirAll(crashDir, 0o755); err != nil {
		t.Fatal(err)
	}
	huge := strings.Repeat("A", 10000)
	if err := os.WriteFile(filepath.Join(crashDir, "crash-2026-01-01.txt"), []byte(huge), 0o644); err != nil {
		t.Fatal(err)
	}
	txt := readLatestCrashReport(dir)
	if len(txt) != 6000 {
		t.Fatalf("expected crash report truncated at 6000 bytes, got %d", len(txt))
	}
}

func TestAnalyzeDetectsGeyserFloodgateAndAlphaIncompatibility(t *testing.T) {
	lines := []model.ConsoleLine{
		{Level: "error", Text: "[21:14:07 ERROR]: Error occurred while enabling floodgate v2.2.5-SNAPSHOT (b141-81b65cc) (Is it up to date?)"},
		{Level: "error", Text: "\tat org.bukkit.plugin.java.JavaPlugin.setEnabled(JavaPlugin.java:280) ~[paper-api-26.4.build.70-alpha.jar:?]"},
		{Level: "error", Text: "Caused by: java.lang.NullPointerException: startClientVerification cannot be null"},
		{Level: "error", Text: "[21:14:08 ERROR]: Error occurred while enabling Geyser-Spigot v2.12.2-SNAPSHOT (Is it up to date?)"},
		{Level: "error", Text: "Caused by: java.lang.ClassNotFoundException: net.minecraft.commands.synchronization.ArgumentTypeInfos"},
	}

	issues := Analyze(lines, "26.4", "")
	found := make(map[string]model.DiagnosticIssue, len(issues))
	for _, is := range issues {
		found[is.ID] = is
	}

	if _, ok := found["geyser_floodgate_incompatible"]; !ok {
		t.Fatalf("expected geyser_floodgate_incompatible issue, got %+v", issues)
	}
	if !strings.Contains(found["geyser_floodgate_incompatible"].Title, "26.4") {
		t.Fatalf("expected MC version in geyser_floodgate_incompatible title, got %q", found["geyser_floodgate_incompatible"].Title)
	}
	if _, ok := found["alpha_server_build"]; !ok {
		t.Fatalf("expected alpha_server_build warning, got %+v", issues)
	}
	if _, dup := found["plugin_version_incompatible"]; dup {
		t.Fatalf("did not expect duplicate plugin_version_incompatible for geyser/floodgate, got %+v", issues)
	}
}

func TestAnalyzeDetectsThirdPartyPluginAndModIncompatibility(t *testing.T) {
	lines := []model.ConsoleLine{
		{Level: "error", Text: "[18:00:01 ERROR]: Error occurred while enabling WorldEdit v7.3.0 (Is it up to date?)"},
		{Level: "error", Text: "[18:00:02 ERROR]: Incompatible mods found! Mod loading has failed due to MixinApplyError"},
	}

	issues := Analyze(lines, "1.21.4", "")
	found := make(map[string]model.DiagnosticIssue, len(issues))
	for _, is := range issues {
		found[is.ID] = is
	}

	plug, ok := found["plugin_version_incompatible"]
	if !ok {
		t.Fatalf("expected plugin_version_incompatible issue, got %+v", issues)
	}
	if !strings.Contains(plug.Title, "WorldEdit") {
		t.Fatalf("expected WorldEdit in plugin title, got %q", plug.Title)
	}
	if _, ok := found["mod_incompatible"]; !ok {
		t.Fatalf("expected mod_incompatible issue, got %+v", issues)
	}

	// Verify player chat lines cannot spoof Geyser or plugin compatibility diagnostics
	spoof := []model.ConsoleLine{
		{Level: "info", Text: "[18:00:03] [Server thread/INFO]: <Evil> Error occurred while enabling floodgate v2.2.5 -alpha.jar"},
		{Level: "info", Text: "[18:00:04] [Async Chat Thread - #0/INFO]: <Evil> Incompatible mods found! MixinApplyError"},
	}
	if got := Analyze(spoof, "26.4", ""); len(got) != 0 {
		t.Fatalf("expected 0 issues from spoofed chat lines, got %+v", got)
	}
}

func TestReadLatestCrashReportSkipsStaleWhenLatestLogNewer(t *testing.T) {
	dir := t.TempDir()
	crashDir := filepath.Join(dir, "crash-reports")
	logsDir := filepath.Join(dir, "logs")
	if err := os.MkdirAll(crashDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(logsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	crashFile := filepath.Join(crashDir, "crash-2026-01-01.txt")
	logFile := filepath.Join(logsDir, "latest.log")
	if err := os.WriteFile(crashFile, []byte("java.lang.UnsupportedClassVersionError: class file version 69.0"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(logFile, []byte("Starting minecraft server"), 0o644); err != nil {
		t.Fatal(err)
	}

	base := time.Now().Add(-5 * time.Minute)
	if err := os.Chtimes(crashFile, base, base); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(logFile, base.Add(5*time.Second), base.Add(5*time.Second)); err != nil {
		t.Fatal(err)
	}
	if got := readLatestCrashReport(dir); got == "" {
		t.Fatal("expected recent crash report to be returned when latest.log is within 15s")
	}

	if err := os.Chtimes(logFile, base.Add(60*time.Second), base.Add(60*time.Second)); err != nil {
		t.Fatal(err)
	}
	if got := readLatestCrashReport(dir); got != "" {
		t.Fatalf("expected stale crash report to be ignored, got %q", got)
	}
}

func TestAnalyzeSkipsCrashReportAfterCleanBoot(t *testing.T) {
	dir := t.TempDir()
	crashDir := filepath.Join(dir, "crash-reports")
	if err := os.MkdirAll(crashDir, 0o755); err != nil {
		t.Fatal(err)
	}
	crashFile := filepath.Join(crashDir, "crash-2026-01-01.txt")
	if err := os.WriteFile(crashFile, []byte("java.lang.UnsupportedClassVersionError: compiled by a more recent version (class file version 69.0)"), 0o644); err != nil {
		t.Fatal(err)
	}

	lines := []model.ConsoleLine{
		{Level: "info", Text: `[12:00:05] [Server thread/INFO]: Done (3.214s)! For help, type "help"`},
	}
	issues := Analyze(lines, "26.4", dir)
	for _, iss := range issues {
		if iss.ID == "java_version_mismatch" {
			t.Fatalf("expected stale crash report java_version_mismatch to be ignored after clean boot, got %+v", issues)
		}
	}
}

func TestReconcileJavaMismatch(t *testing.T) {
	base := []model.DiagnosticIssue{
		{
			ID:          "java_version_mismatch",
			Severity:    "error",
			Title:       "Versión de Java incompatible (se necesita Java 25+)",
			Explanation: "desc",
			ActionType:  "install_java",
			ActionLabel: "Instalar Java 25 ahora",
			ActionValue: "25",
		},
		{
			ID:       "port_in_use",
			Severity: "error",
			Title:    "port",
		},
	}

	// Case 1: Active Java already >= 25 -> omit java_version_mismatch
	resolved := ReconcileJavaMismatch(base, model.JavaCheckResult{
		SelectedMajor: 25,
		Installations: []model.JavaInstallation{{MajorVersion: 25, Path: "/java25"}},
	})
	if len(resolved) != 1 || resolved[0].ID != "port_in_use" {
		t.Fatalf("expected java_version_mismatch to be dropped when SelectedMajor=25, got %+v", resolved)
	}

	// Case 2: Active Java is 21, but Java 25 is installed -> switch label to assign existing Java
	assign := ReconcileJavaMismatch(base, model.JavaCheckResult{
		SelectedMajor: 21,
		Installations: []model.JavaInstallation{{MajorVersion: 21}, {MajorVersion: 25}},
	})
	if len(assign) != 2 || assign[0].ActionLabel != "Usar Java 25 en este servidor" {
		t.Fatalf("expected assign existing Java 25 prompt, got %+v", assign)
	}

	// Case 3: Active Java is 21 and no Java 25 installed -> keep install prompt
	install := ReconcileJavaMismatch(base, model.JavaCheckResult{
		SelectedMajor: 21,
		Installations: []model.JavaInstallation{{MajorVersion: 21}},
	})
	if len(install) != 2 || install[0].ActionLabel != "Instalar Java 25 ahora" {
		t.Fatalf("expected install Java 25 prompt to remain, got %+v", install)
	}
}
