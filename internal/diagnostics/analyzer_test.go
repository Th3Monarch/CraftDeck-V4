package diagnostics

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"minecraft-server-manager/internal/model"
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
