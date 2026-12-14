package serverfiles

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// DefaultProperties returns standard defaults for visual editing before first server launch.
func DefaultProperties() map[string]string {
	return map[string]string{
		"gamemode":             "survival",
		"difficulty":           "normal",
		"max-players":          "20",
		"pvp":                  "true",
		"online-mode":          "true",
		"white-list":           "false",
		"enforce-whitelist":    "false",
		"motd":                 "A Minecraft Server",
		"server-ip":            "",
		"server-port":          "25565",
		"view-distance":        "10",
		"simulation-distance":  "10",
		"spawn-protection":     "16",
		"max-world-size":       "29999984",
		"allow-nether":         "true",
		"allow-flight":         "false",
		"enable-command-block": "false",
		"hardcore":             "false",
		"level-seed":           "",
		"level-name":           "world",
		"resource-pack":        "",
	}
}

// LoadProperties reads server.properties merged with defaults for missing keys.
func LoadProperties(serverDir string) (map[string]string, error) {
	props := DefaultProperties()
	path := filepath.Join(serverDir, "server.properties")

	f, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return props, nil
		}
		return nil, err
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		props[strings.TrimSpace(k)] = strings.TrimSpace(v)
	}
	return props, scanner.Err()
}

// SaveProperties updates server.properties in place, preserving existing comments, order, and unedited keys.
func SaveProperties(serverDir string, updates map[string]string) error {
	if err := os.MkdirAll(serverDir, 0o755); err != nil {
		return err
	}
	path := filepath.Join(serverDir, "server.properties")

	remaining := make(map[string]string, len(updates))
	for k, v := range updates {
		// Prevent newline injection into server.properties
		cleanK := strings.ReplaceAll(strings.ReplaceAll(strings.TrimSpace(k), "\r", ""), "\n", "")
		cleanV := strings.ReplaceAll(strings.ReplaceAll(v, "\r", ""), "\n", "")
		if cleanK != "" {
			remaining[cleanK] = cleanV
		}
	}

	var outLines []string
	if raw, err := os.ReadFile(path); err == nil {
		lines := strings.Split(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n")
		// Drop trailing empty split line if file ended with newline
		if len(lines) > 0 && lines[len(lines)-1] == "" {
			lines = lines[:len(lines)-1]
		}
		for _, line := range lines {
			trimmed := strings.TrimSpace(line)
			if trimmed == "" || strings.HasPrefix(trimmed, "#") {
				outLines = append(outLines, line)
				continue
			}
			k, _, ok := strings.Cut(trimmed, "=")
			if !ok {
				outLines = append(outLines, line)
				continue
			}
			key := strings.TrimSpace(k)
			if newVal, exists := remaining[key]; exists {
				outLines = append(outLines, fmt.Sprintf("%s=%s", key, newVal))
				delete(remaining, key)
			} else {
				outLines = append(outLines, line)
			}
		}
	} else {
		outLines = append(outLines, "# Minecraft server properties")
	}

	if len(remaining) > 0 {
		keys := make([]string, 0, len(remaining))
		for k := range remaining {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			outLines = append(outLines, fmt.Sprintf("%s=%s", k, remaining[k]))
		}
	}

	content := strings.Join(outLines, "\n") + "\n"
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(content), 0o644); err != nil {
		// Direct fallback if temp creation fails
		return os.WriteFile(path, []byte(content), 0o644)
	}
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		time.Sleep(80 * time.Millisecond)
		_ = os.Remove(path)
	}
	if err := os.Rename(tmp, path); err != nil {
		// On Windows, Rename can fail if AV or Java briefly holds a read handle; write in-place as safe fallback.
		_ = os.Remove(tmp)
		return os.WriteFile(path, []byte(content), 0o644)
	}
	return nil
}
