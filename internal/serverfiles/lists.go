package serverfiles

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"minecraft-server-manager/internal/model"
)

var validPlayerNameRe = regexp.MustCompile(`^[A-Za-z0-9_]{1,16}$`)

// ValidatePlayerName checks standard Minecraft username rules (1-16 chars, alphanumeric/underscore).
func ValidatePlayerName(name string) (string, error) {
	clean := strings.TrimSpace(name)
	if !validPlayerNameRe.MatchString(clean) {
		return "", errors.New("nombre de jugador inválido (use 1-16 letras, números o guion bajo)")
	}
	return clean, nil
}

// OfflineUUID computes Minecraft's standard UUIDv3 for offline-mode players ("OfflinePlayer:<name>").
func OfflineUUID(name string) string {
	sum := md5.Sum([]byte("OfflinePlayer:" + name))
	sum[6] = (sum[6] & 0x0f) | 0x30 // version 3
	sum[8] = (sum[8] & 0x3f) | 0x80 // RFC 4122 variant
	h := hex.EncodeToString(sum[:])
	return fmt.Sprintf("%s-%s-%s-%s-%s", h[0:8], h[8:12], h[12:16], h[16:20], h[20:32])
}

// ResolveUUID queries Mojang's public API when online-mode is enabled, falling back to offline UUID.
func ResolveUUID(ctx context.Context, name string, onlineMode bool) string {
	if !onlineMode {
		return OfflineUUID(name)
	}
	reqCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, "https://api.mojang.com/users/profiles/minecraft/"+name, nil)
	if err != nil {
		return OfflineUUID(name)
	}
	req.Header.Set("User-Agent", "MinecraftServerManager/3.0")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return OfflineUUID(name)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return OfflineUUID(name)
	}
	var payload struct {
		ID string `json:"id"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil || len(payload.ID) != 32 {
		return OfflineUUID(name)
	}
	id := payload.ID
	return fmt.Sprintf("%s-%s-%s-%s-%s", id[0:8], id[8:12], id[12:16], id[16:20], id[20:32])
}

func isOnlineMode(serverDir string) bool {
	props, err := LoadProperties(serverDir)
	if err != nil {
		return true
	}
	return !strings.EqualFold(props["online-mode"], "false")
}

func readJSONSlice[T any](path string) []T {
	raw, err := os.ReadFile(path)
	if err != nil {
		return []T{}
	}
	var out []T
	if err := json.Unmarshal(raw, &out); err != nil || out == nil {
		return []T{}
	}
	return out
}

func writeJSONSlice[T any](path string, data []T) error {
	if data == nil {
		data = []T{}
	}
	raw, err := json.MarshalIndent(data, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o644); err != nil {
		return err
	}
	_ = os.Remove(path)
	return os.Rename(tmp, path)
}

// GetPlayerLists reads whitelist, ops, banned players, and banned IPs from serverDir.
func GetPlayerLists(serverDir string) model.PlayerLists {
	return model.PlayerLists{
		Whitelist:     readJSONSlice[model.WhitelistEntry](filepath.Join(serverDir, "whitelist.json")),
		Ops:           readJSONSlice[model.OpEntry](filepath.Join(serverDir, "ops.json")),
		BannedPlayers: readJSONSlice[model.BanEntry](filepath.Join(serverDir, "banned-players.json")),
		BannedIPs:     readJSONSlice[model.BanEntry](filepath.Join(serverDir, "banned-ips.json")),
	}
}

// AddWhitelist adds a player to whitelist.json (idempotent case-insensitive).
func AddWhitelist(ctx context.Context, serverDir, name string) error {
	clean, err := ValidatePlayerName(name)
	if err != nil {
		return err
	}
	path := filepath.Join(serverDir, "whitelist.json")
	entries := readJSONSlice[model.WhitelistEntry](path)
	for _, e := range entries {
		if strings.EqualFold(e.Name, clean) {
			return fmt.Errorf("%s ya está en la whitelist", clean)
		}
	}
	entries = append(entries, model.WhitelistEntry{
		UUID: ResolveUUID(ctx, clean, isOnlineMode(serverDir)),
		Name: clean,
	})
	return writeJSONSlice(path, entries)
}

// RemoveWhitelist removes a player from whitelist.json.
func RemoveWhitelist(serverDir, name string) error {
	clean := strings.TrimSpace(name)
	path := filepath.Join(serverDir, "whitelist.json")
	entries := readJSONSlice[model.WhitelistEntry](path)
	filtered := make([]model.WhitelistEntry, 0, len(entries))
	for _, e := range entries {
		if !strings.EqualFold(e.Name, clean) {
			filtered = append(filtered, e)
		}
	}
	if len(filtered) == len(entries) {
		return fmt.Errorf("%s no está en la whitelist", clean)
	}
	return writeJSONSlice(path, filtered)
}

// AddOp adds a player to ops.json with the given permission level (1-4).
func AddOp(ctx context.Context, serverDir, name string, level int) error {
	clean, err := ValidatePlayerName(name)
	if err != nil {
		return err
	}
	if level < 1 || level > 4 {
		level = 4
	}
	path := filepath.Join(serverDir, "ops.json")
	entries := readJSONSlice[model.OpEntry](path)
	for _, e := range entries {
		if strings.EqualFold(e.Name, clean) {
			return fmt.Errorf("%s ya es operador", clean)
		}
	}
	entries = append(entries, model.OpEntry{
		UUID:                ResolveUUID(ctx, clean, isOnlineMode(serverDir)),
		Name:                clean,
		Level:               level,
		BypassesPlayerLimit: false,
	})
	return writeJSONSlice(path, entries)
}

// RemoveOp removes a player from ops.json.
func RemoveOp(serverDir, name string) error {
	clean := strings.TrimSpace(name)
	path := filepath.Join(serverDir, "ops.json")
	entries := readJSONSlice[model.OpEntry](path)
	filtered := make([]model.OpEntry, 0, len(entries))
	for _, e := range entries {
		if !strings.EqualFold(e.Name, clean) {
			filtered = append(filtered, e)
		}
	}
	if len(filtered) == len(entries) {
		return fmt.Errorf("%s no es operador", clean)
	}
	return writeJSONSlice(path, filtered)
}

// BanPlayer writes a player ban entry to banned-players.json.
func BanPlayer(ctx context.Context, serverDir, name, reason string) error {
	clean, err := ValidatePlayerName(name)
	if err != nil {
		return err
	}
	if strings.TrimSpace(reason) == "" {
		reason = "Baneado por un administrador"
	}
	path := filepath.Join(serverDir, "banned-players.json")
	entries := readJSONSlice[model.BanEntry](path)
	for _, e := range entries {
		if strings.EqualFold(e.Name, clean) {
			return fmt.Errorf("%s ya está baneado", clean)
		}
	}
	entries = append(entries, model.BanEntry{
		UUID:    ResolveUUID(ctx, clean, isOnlineMode(serverDir)),
		Name:    clean,
		Created: time.Now().Format("2006-01-02 15:04:05 -0700"),
		Source:  "MinecraftServerManager",
		Expires: "forever",
		Reason:  strings.TrimSpace(reason),
	})
	return writeJSONSlice(path, entries)
}

// PardonPlayer removes a player from banned-players.json.
func PardonPlayer(serverDir, name string) error {
	clean := strings.TrimSpace(name)
	path := filepath.Join(serverDir, "banned-players.json")
	entries := readJSONSlice[model.BanEntry](path)
	filtered := make([]model.BanEntry, 0, len(entries))
	for _, e := range entries {
		if !strings.EqualFold(e.Name, clean) {
			filtered = append(filtered, e)
		}
	}
	if len(filtered) == len(entries) {
		return fmt.Errorf("%s no está baneado", clean)
	}
	return writeJSONSlice(path, filtered)
}
