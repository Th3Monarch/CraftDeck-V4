package runner

import (
	"fmt"
	"testing"
)

func TestConsoleBufferMonotonicAfterOverflow(t *testing.T) {
	buf := NewConsoleBuffer(100)
	var lastSeq uint64

	// Append 350 lines (well past capacity of 100) and verify Since() never stalls
	for i := 1; i <= 350; i++ {
		line := buf.Append(fmt.Sprintf("line-%d", i), "")
		if line.Seq != uint64(i) {
			t.Fatalf("expected seq %d, got %d", i, line.Seq)
		}
		if i%50 == 0 {
			delta := buf.Since(lastSeq)
			if len(delta) != 50 {
				t.Fatalf("at i=%d expected 50 new lines since %d, got %d", i, lastSeq, len(delta))
			}
			lastSeq = delta[len(delta)-1].Seq
		}
	}

	all := buf.All()
	if len(all) != 100 {
		t.Fatalf("expected buffer capped at 100, got %d", len(all))
	}
	if all[0].Text != "line-251" || all[99].Text != "line-350" {
		t.Fatalf("unexpected retained range: first=%q last=%q", all[0].Text, all[99].Text)
	}
}

func TestParsePlayerEvents(t *testing.T) {
	lineJoin := "[17:40:01] [Server thread/INFO]: Monarch_99 joined the game"
	name, joined, ok := ParsePlayerEvent(lineJoin)
	if !ok || !joined || name != "Monarch_99" {
		t.Fatalf("failed join parse: name=%q joined=%v ok=%v", name, joined, ok)
	}

	lineLeave := "[17:45:12] [Server thread/INFO]: Monarch_99 left the game"
	name, joined, ok = ParsePlayerEvent(lineLeave)
	if !ok || joined || name != "Monarch_99" {
		t.Fatalf("failed leave parse: name=%q joined=%v ok=%v", name, joined, ok)
	}
}

func TestDetectLogLevel(t *testing.T) {
	if got := DetectLogLevel("[12:00:00] [Server thread/WARN]: Can't keep up!"); got != "warn" {
		t.Errorf("expected warn, got %s", got)
	}
	if got := DetectLogLevel("[12:00:00] [Server thread/ERROR]: Encountered an unexpected exception"); got != "error" {
		t.Errorf("expected error, got %s", got)
	}
	if got := DetectLogLevel("[12:00:00] [Server thread/INFO]: Done (2.1s)!"); got != "info" {
		t.Errorf("expected info, got %s", got)
	}
	if got := DetectLogLevel("[10:40:15 WARN] [Arclight]: Something needs attention"); got != "warn" {
		t.Errorf("expected warn for Arclight/Paper format, got %s", got)
	}
	if got := DetectLogLevel("[10:40:15 ERROR] [Arclight]: Failed to load mixin"); got != "error" {
		t.Errorf("expected error for Arclight/Paper format, got %s", got)
	}
}

func TestCleanConsoleLineANSI(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"\x1b[m\x1b[0m[10:40:14 INFO] [Minecraft]: Debug logging is enabled", "[10:40:14 INFO] [Minecraft]: Debug logging is enabled"},
		{"\x1b[38;2;255;170;0m[10:40:15 WARN] [Arclight]: Mixed color\x1b[m\r", "[10:40:15 WARN] [Arclight]: Mixed color"},
		{"\x1b]0;Minecraft Server\x07\x1b[?1h\x1b[K[10:40:16 INFO]: Done!", "[10:40:16 INFO]: Done!"},
		{"\x1b[m\x1b[0m", ""},
	}
	for _, tc := range cases {
		if got := CleanConsoleLine(tc.in); got != tc.want {
			t.Errorf("CleanConsoleLine(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}

	buf := NewConsoleBuffer(10)
	entry := buf.Append("\x1b[m\x1b[0m[10:40:15 WARN] [Arclight]: Test warning", "")
	if entry.Text != "[10:40:15 WARN] [Arclight]: Test warning" || entry.Level != "warn" {
		t.Fatalf("unexpected cleaned ConsoleBuffer entry: %+v", entry)
	}
}

func TestChatSpoofingBlockedInPlayerEventsAndLogLevel(t *testing.T) {
	spoofedEvents := []string{
		"[17:40:01] [Server thread/INFO]: <Attacker> FakePlayer joined the game",
		"[17:40:01] [Async Chat Thread - #0/INFO]: <Attacker> Victim left the game",
		"[17:40:01] [Server thread/INFO]: [Server thread/INFO]: Victim left the game",
		"[17:40:01] [Async Chat Thread - #0/INFO]: FakePlayer joined the game",
		"[17:40:01] [Server thread/INFO]: <Attacker> Monarch_99 left the game extra",
	}
	for _, line := range spoofedEvents {
		if p, _, ok := ParsePlayerEvent(line); ok {
			t.Errorf("ParsePlayerEvent(%q) should NOT match chat/spoof line (matched %q)", line, p)
		}
	}

	spoofedLevels := []string{
		"[12:00:00] [Server thread/INFO]: <Attacker> WARNING OutOfMemoryError [ERROR] EXCEPTION CRASH REPORT",
		"[12:00:00] [Async Chat Thread - #0/INFO]: [ERROR] fake error in chat",
	}
	for _, line := range spoofedLevels {
		if got := DetectLogLevel(line); got != "info" {
			t.Errorf("DetectLogLevel(%q) = %q, want info (chat spoofing blocked)", line, got)
		}
	}
}

func TestSendCommandRejectsNewlines(t *testing.T) {
	m := NewManager(EventCallbacks{})
	if err := m.SendCommand("srv-1", "say hi\nop Attacker"); err == nil {
		t.Fatal("expected newline command injection to be rejected")
	}
	if err := m.SendCommand("srv-1", "say hi\rstop"); err == nil {
		t.Fatal("expected CR command injection to be rejected")
	}
}
