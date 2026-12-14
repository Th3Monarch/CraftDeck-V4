package diagnostics

import (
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
