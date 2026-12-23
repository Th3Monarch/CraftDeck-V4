// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Manuel Guia (Th3Monarch) <craftdeckv4@gmail.com>

package buildinfo

import (
	"encoding/json"
	"os"
	"path"
	"strings"
	"testing"
)

func parsePushTagPatterns(t *testing.T, workflowYAML string) []string {
	t.Helper()
	lines := strings.Split(strings.ReplaceAll(workflowYAML, "\r\n", "\n"), "\n")
	inOn := false
	inPush := false
	inTags := false
	var patterns []string

	for _, raw := range lines {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		indent := len(raw) - len(strings.TrimLeft(raw, " "))

		if indent == 0 {
			inOn = trimmed == "on:"
			inPush = false
			inTags = false
			continue
		}
		if !inOn {
			continue
		}
		if indent == 2 {
			inPush = trimmed == "push:"
			inTags = false
			continue
		}
		if !inPush {
			continue
		}
		if indent == 4 && strings.HasPrefix(trimmed, "tags:") {
			rest := strings.TrimSpace(strings.TrimPrefix(trimmed, "tags:"))
			if rest != "" {
				// Inline list like tags: ['v*']
				rest = strings.Trim(rest, "[]")
				for _, item := range strings.Split(rest, ",") {
					p := strings.Trim(strings.TrimSpace(item), `"'`)
					if p != "" {
						patterns = append(patterns, p)
					}
				}
				inTags = false
			} else {
				inTags = true
			}
			continue
		}
		if indent <= 4 {
			inTags = false
			continue
		}
		if inTags && strings.HasPrefix(trimmed, "- ") {
			p := strings.Trim(strings.TrimSpace(strings.TrimPrefix(trimmed, "- ")), `"'`)
			if p != "" {
				patterns = append(patterns, p)
			}
		}
	}
	return patterns
}

// matchesGitHubTagFilters evaluates GitHub Actions push.tags patterns in order.
// Positive patterns enable a tag; leading '!' patterns exclude it.
func matchesGitHubTagFilters(tag string, patterns []string) bool {
	matched := false
	for _, pat := range patterns {
		if strings.HasPrefix(pat, "!") {
			exc := strings.TrimPrefix(pat, "!")
			if ok, err := path.Match(exc, tag); err == nil && ok {
				matched = false
			}
		} else {
			if ok, err := path.Match(pat, tag); err == nil && ok {
				matched = true
			}
		}
	}
	return matched
}

func jobSection(t *testing.T, workflowYAML, jobName string) string {
	t.Helper()
	lines := strings.Split(strings.ReplaceAll(workflowYAML, "\r\n", "\n"), "\n")
	header := "  " + jobName + ":"
	start := -1
	for i, line := range lines {
		if strings.TrimRight(line, " ") == header {
			start = i
			break
		}
	}
	if start < 0 {
		t.Fatalf("job %q not found in workflow", jobName)
	}
	end := len(lines)
	for i := start + 1; i < len(lines); i++ {
		line := lines[i]
		if strings.TrimSpace(line) == "" {
			continue
		}
		indent := len(line) - len(strings.TrimLeft(line, " "))
		if indent <= 2 {
			end = i
			break
		}
	}
	return strings.Join(lines[start:end], "\n")
}

func TestWorkflowTagFiltersAndGuards(t *testing.T) {
	releaseBytes, err := os.ReadFile("../../.github/workflows/release.yml")
	if os.IsNotExist(err) {
		t.Skip("release.yml not present")
	}
	if err != nil {
		t.Fatalf("read release.yml: %v", err)
	}
	coreBytes, err := os.ReadFile("../../.github/workflows/core-ci.yml")
	if os.IsNotExist(err) {
		t.Skip("core-ci.yml not present")
	}
	if err != nil {
		t.Fatalf("read core-ci.yml: %v", err)
	}

	releaseYAML := string(releaseBytes)
	coreYAML := string(coreBytes)

	releaseTags := parsePushTagPatterns(t, releaseYAML)
	coreTags := parsePushTagPatterns(t, coreYAML)
	if len(releaseTags) == 0 {
		t.Fatal("release.yml has no push.tags patterns")
	}
	if len(coreTags) == 0 {
		t.Fatal("core-ci.yml has no push.tags patterns")
	}

	const coreExcludeGuard = "contains(github.ref_name, '-core.')"
	for _, job := range []string{"build-windows", "build-linux"} {
		sec := jobSection(t, releaseYAML, job)
		if !strings.Contains(sec, "if: ${{ !(startsWith(github.ref, 'refs/tags/') && "+coreExcludeGuard+") }}") {
			t.Fatalf("release.yml job %q missing -core. exclusion guard", job)
		}
	}

	winSec := jobSection(t, releaseYAML, "build-windows")
	if !strings.Contains(winSec, "if: startsWith(github.ref, 'refs/tags/v') && !"+coreExcludeGuard+" && vars.SIGNPATH_ENABLED == 'true'") {
		t.Fatal("release.yml SignPath step missing -core. exclusion guard")
	}

	pubSec := jobSection(t, releaseYAML, "publish-release")
	if !strings.Contains(pubSec, "if: startsWith(github.ref, 'refs/tags/v') && !"+coreExcludeGuard) {
		t.Fatal("release.yml publish-release job missing -core. exclusion guard")
	}

	const prereleaseExpr = "prerelease: ${{ contains(github.ref_name, '-') }}"
	if count := strings.Count(pubSec, prereleaseExpr); count != 2 {
		t.Fatalf("expected %d occurrences of prerelease expression in publish-release, got %d", 2, count)
	}

	if !strings.Contains(coreYAML, "cancel-in-progress: ${{ !startsWith(github.ref, 'refs/tags/') }}") {
		t.Fatal("core-ci.yml must not cancel tag validation runs")
	}

	cases := []struct {
		tag            string
		wantRelease    bool
		wantPublish    bool
		wantPrerelease bool
		wantCoreCI     bool
	}{
		{"v4.2.2-core.1", false, false, false, true},
		{"v4.3.0-core.1", false, false, false, true},
		{"v4.2.2-core.12", false, false, false, true},
		{"v4.2.2", true, true, false, true},
		{"v4.3.0", true, true, false, true},
		{"v4.2.1", true, true, false, true},
		{"v4.3.0-beta.1", true, true, true, true},
		{"v4.3.0-rc.1", true, true, true, true},
		{"core-1.0.0", false, false, false, false},
		{"test", false, false, false, false},
	}

	for _, tc := range cases {
		t.Run(tc.tag, func(t *testing.T) {
			gotRelease := matchesGitHubTagFilters(tc.tag, releaseTags)
			if gotRelease != tc.wantRelease {
				t.Errorf("release.yml trigger(%q) = %v, want %v (patterns=%v)", tc.tag, gotRelease, tc.wantRelease, releaseTags)
			}
			// Simulate job-level publish-release guard.
			gotPublish := gotRelease && strings.HasPrefix(tc.tag, "v") && !strings.Contains(tc.tag, "-core.")
			if gotPublish != tc.wantPublish {
				t.Errorf("publish-release(%q) = %v, want %v", tc.tag, gotPublish, tc.wantPublish)
			}
			if gotPublish {
				gotPre := strings.Contains(tc.tag, "-")
				if gotPre != tc.wantPrerelease {
					t.Errorf("prerelease(%q) = %v, want %v", tc.tag, gotPre, tc.wantPrerelease)
				}
			}
			gotCore := matchesGitHubTagFilters(tc.tag, coreTags)
			if gotCore != tc.wantCoreCI {
				t.Errorf("core-ci.yml trigger(%q) = %v, want %v (patterns=%v)", tc.tag, gotCore, tc.wantCoreCI, coreTags)
			}
		})
	}
}

func TestVersionMatchesDesktopWailsManifest(t *testing.T) {
	raw, err := os.ReadFile("../../wails.json")
	if os.IsNotExist(err) {
		t.Skip("wails.json not present")
	}
	if err != nil {
		t.Fatalf("read wails.json: %v", err)
	}
	var manifest struct {
		Info struct {
			ProductVersion string `json:"productVersion"`
		} `json:"info"`
	}
	if err := json.Unmarshal(raw, &manifest); err != nil {
		t.Fatalf("parse wails.json: %v", err)
	}
	if strings.Contains(Version, "-core.") {
		t.Fatalf("Desktop buildinfo.Version must not contain -core. suffix: %q", Version)
	}
	if Version != manifest.Info.ProductVersion {
		t.Fatalf("buildinfo.Version (%q) != wails.json info.productVersion (%q)", Version, manifest.Info.ProductVersion)
	}
}
