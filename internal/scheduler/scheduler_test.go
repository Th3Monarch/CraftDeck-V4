package scheduler

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestCrashLoopGuard(t *testing.T) {
	svc := New(Hooks{})
	base := time.Now()

	if !svc.AllowAutoRestart("srv1", base) {
		t.Fatal("1st crash should allow restart")
	}
	if !svc.AllowAutoRestart("srv1", base.Add(20*time.Second)) {
		t.Fatal("2nd crash should allow restart")
	}
	if !svc.AllowAutoRestart("srv1", base.Add(40*time.Second)) {
		t.Fatal("3rd crash should allow restart")
	}
	if svc.AllowAutoRestart("srv1", base.Add(50*time.Second)) {
		t.Fatal("4th crash inside 2 minutes should be blocked by crash-loop guard")
	}
	if !svc.AllowAutoRestart("srv1", base.Add(3*time.Minute)) {
		t.Fatal("crash after 2-minute window expires should allow restart again")
	}
}

func TestPruneBackupsAndWebhookValidation(t *testing.T) {
	dir := t.TempDir()
	bdir := filepath.Join(dir, "backups")
	if err := os.MkdirAll(bdir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{
		"backup_20260101_100000.zip",
		"backup_20260102_100000.zip",
		"backup_20260103_100000.zip",
		"backup_20260104_100000.zip",
	} {
		_ = os.WriteFile(filepath.Join(bdir, name), []byte("zip"), 0o644)
	}

	removed := PruneBackups(dir, 2)
	if removed != 2 {
		t.Fatalf("expected 2 old backups pruned, got %d", removed)
	}

	if err := ValidateDiscordWebhook("https://discord.com/api/webhooks/12345/abcdef"); err != nil {
		t.Fatalf("expected valid webhook, got %v", err)
	}
	if err := ValidateDiscordWebhook("http://evil.com/hook"); err == nil {
		t.Fatal("expected non-discord webhook to be rejected")
	}
}
