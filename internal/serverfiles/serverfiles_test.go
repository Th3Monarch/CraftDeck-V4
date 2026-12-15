package serverfiles

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPropertiesPreservesCommentsAndExtraKeys(t *testing.T) {
	dir := t.TempDir()
	initial := "# Custom header comment\nserver-port=25565\ncustom-plugin-flag=keepme\ndifficulty=easy\n"
	if err := os.WriteFile(filepath.Join(dir, "server.properties"), []byte(initial), 0o644); err != nil {
		t.Fatal(err)
	}

	err := SaveProperties(dir, map[string]string{
		"difficulty": "hard",
		"motd":       "Mi Servidor",
	})
	if err != nil {
		t.Fatalf("SaveProperties failed: %v", err)
	}

	raw, err := os.ReadFile(filepath.Join(dir, "server.properties"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	for _, mustContain := range []string{
		"# Custom header comment",
		"custom-plugin-flag=keepme",
		"difficulty=hard",
		"motd=Mi Servidor",
		"server-port=25565",
	} {
		if !strings.Contains(text, mustContain) {
			t.Errorf("expected server.properties to contain %q, got:\n%s", mustContain, text)
		}
	}
}

func TestPlayerListsOfflineRoundTrip(t *testing.T) {
	dir := t.TempDir()
	// Force offline mode so tests don't make external network calls to Mojang
	if err := SaveProperties(dir, map[string]string{"online-mode": "false"}); err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	if err := AddWhitelist(ctx, dir, "Steve_01"); err != nil {
		t.Fatalf("AddWhitelist failed: %v", err)
	}
	if err := AddWhitelist(ctx, dir, "steve_01"); err == nil {
		t.Fatal("expected duplicate whitelist error")
	}
	if err := AddOp(ctx, dir, "Alex", 4); err != nil {
		t.Fatalf("AddOp failed: %v", err)
	}
	if err := BanPlayer(ctx, dir, "Griefer", "TNT"); err != nil {
		t.Fatalf("BanPlayer failed: %v", err)
	}

	lists := GetPlayerLists(dir)
	if len(lists.Whitelist) != 1 || lists.Whitelist[0].UUID == "" {
		t.Fatalf("unexpected whitelist: %+v", lists.Whitelist)
	}
	if len(lists.Ops) != 1 || lists.Ops[0].Level != 4 {
		t.Fatalf("unexpected ops: %+v", lists.Ops)
	}
	if len(lists.BannedPlayers) != 1 || lists.BannedPlayers[0].Reason != "TNT" {
		t.Fatalf("unexpected bans: %+v", lists.BannedPlayers)
	}

	if err := PardonPlayer(dir, "Griefer"); err != nil {
		t.Fatalf("PardonPlayer failed: %v", err)
	}
	if err := RemoveWhitelist(dir, "Steve_01"); err != nil {
		t.Fatalf("RemoveWhitelist failed: %v", err)
	}
	if err := RemoveOp(dir, "Alex"); err != nil {
		t.Fatalf("RemoveOp failed: %v", err)
	}

	lists = GetPlayerLists(dir)
	if len(lists.Whitelist) != 0 || len(lists.Ops) != 0 || len(lists.BannedPlayers) != 0 {
		t.Fatalf("expected empty lists after removals: %+v", lists)
	}
}

func TestValidatePlayerName(t *testing.T) {
	if _, err := ValidatePlayerName("Valid_User123"); err != nil {
		t.Fatalf("expected valid name, got %v", err)
	}
	if _, err := ValidatePlayerName("bad name; stop"); err == nil {
		t.Fatal("expected invalid name with spaces/semicolon to be rejected")
	}
}

func TestResolveUUIDOnlineModeFailsClosed(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel() // force Mojang lookup failure immediately

	uuid, err := ResolveUUID(ctx, "Notch", true)
	if err == nil || uuid != "" {
		t.Fatalf("expected ResolveUUID(onlineMode=true) to fail closed on network error, got uuid=%q err=%v", uuid, err)
	}

	offUUID, err := ResolveUUID(ctx, "Notch", false)
	if err != nil || offUUID != OfflineUUID("Notch") {
		t.Fatalf("expected OfflineUUID when onlineMode=false, got uuid=%q err=%v", offUUID, err)
	}
}
