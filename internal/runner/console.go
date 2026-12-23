package runner

import (
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/model"
)

var (
	ansiOSCRe   = regexp.MustCompile(`\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)`)
	ansiCSIRe   = regexp.MustCompile(`\x1b\[[0-?]*[ -/]*[@-~]`)
	ansiEscRe   = regexp.MustCompile(`\x1b[@-Z\\-_]`)
	logHeaderRe = regexp.MustCompile(`^(\[[^\]]+\](?:\s+\[[^\]]+\]){0,2}):\s*(.*)$`)
	joinedRe    = regexp.MustCompile(`^\[[^\]]+\](?:\s+\[[^\]]+\]){0,2}:\s+([A-Za-z0-9_]{1,16}) joined the game$`)
	leftRe      = regexp.MustCompile(`^\[[^\]]+\](?:\s+\[[^\]]+\]){0,2}:\s+([A-Za-z0-9_]{1,16}) left the game$`)
)

// CleanConsoleLine strips ANSI/VT100 escape sequences (CSI, OSC, 2-byte ESC) and non-printable control chars
// emitted by JLine / TerminalConsoleAppender / Log4j2 across Arclight, Paper, Purpur, Mohist, Forge, NeoForge, and Fabric.
func CleanConsoleLine(raw string) string {
	s := ansiOSCRe.ReplaceAllString(raw, "")
	s = ansiCSIRe.ReplaceAllString(s, "")
	s = ansiEscRe.ReplaceAllString(s, "")
	// Strip stray control characters (including bare ESC 0x1b, CR 0x0d, NUL, DEL) while preserving tabs and valid UTF-8.
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if r == '\t' || (r >= 0x20 && r != 0x7f) {
			b.WriteRune(r)
		}
	}
	return strings.TrimRight(b.String(), " \t")
}

// ConsoleBuffer stores recent console lines with a monotonic sequence counter
// so streaming never stalls when capacity is reached.
type ConsoleBuffer struct {
	mu      sync.RWMutex
	maxSize int
	nextSeq uint64
	lines   []model.ConsoleLine
}

// NewConsoleBuffer initializes a bounded console ring buffer.
func NewConsoleBuffer(maxSize int) *ConsoleBuffer {
	if maxSize <= 0 {
		maxSize = 5000
	}
	return &ConsoleBuffer{
		maxSize: maxSize,
		lines:   make([]model.ConsoleLine, 0, 256),
	}
}

// Append adds a line, assigns a monotonic sequence ID, and trims old lines if needed.
func (cb *ConsoleBuffer) Append(text, level string) model.ConsoleLine {
	text = CleanConsoleLine(text)

	cb.mu.Lock()
	defer cb.mu.Unlock()

	if level == "" {
		level = DetectLogLevel(text)
	}
	cb.nextSeq++
	entry := model.ConsoleLine{
		Seq:       cb.nextSeq,
		Timestamp: time.Now().Format("15:04:05"),
		Level:     level,
		Text:      text,
	}
	cb.lines = append(cb.lines, entry)
	if len(cb.lines) > cb.maxSize {
		excess := len(cb.lines) - cb.maxSize
		cb.lines = append([]model.ConsoleLine(nil), cb.lines[excess:]...)
	}
	return entry
}

// Since returns all buffered lines whose Seq > lastSeq.
func (cb *ConsoleBuffer) Since(lastSeq uint64) []model.ConsoleLine {
	cb.mu.RLock()
	defer cb.mu.RUnlock()
	if len(cb.lines) == 0 {
		return []model.ConsoleLine{}
	}
	var out []model.ConsoleLine
	for _, l := range cb.lines {
		if l.Seq > lastSeq {
			out = append(out, l)
		}
	}
	if out == nil {
		return []model.ConsoleLine{}
	}
	return out
}

// All returns a snapshot of all buffered lines.
func (cb *ConsoleBuffer) All() []model.ConsoleLine {
	return cb.Since(0)
}

// Clear empties the displayed buffer without resetting the monotonic sequence counter.
func (cb *ConsoleBuffer) Clear() {
	cb.mu.Lock()
	defer cb.mu.Unlock()
	cb.lines = cb.lines[:0]
}

// DetectLogLevel classifies a Minecraft log line into info, warn, or error across all server loaders.
// Structured log lines classify strictly from the server log header (excluding message/chat body) to prevent chat spoofing.
func DetectLogLevel(line string) string {
	if m := logHeaderRe.FindStringSubmatch(line); m != nil {
		hdr := strings.ToUpper(m[1])
		switch {
		case strings.Contains(hdr, "/ERROR]") || strings.Contains(hdr, "/FATAL]") ||
			strings.Contains(hdr, " ERROR]") || strings.Contains(hdr, " FATAL]") ||
			strings.Contains(hdr, "[ERROR]") || strings.Contains(hdr, "[FATAL]"):
			return "error"
		case strings.Contains(hdr, "/WARN]") || strings.Contains(hdr, " WARN]") ||
			strings.Contains(hdr, "[WARN]"):
			return "warn"
		default:
			return "info"
		}
	}

	upper := strings.ToUpper(line)
	if strings.HasPrefix(upper, "JAVA.LANG.") ||
		strings.HasPrefix(upper, "EXCEPTION IN THREAD") ||
		strings.HasPrefix(upper, "CAUSED BY:") ||
		strings.Contains(upper, "---- MINECRAFT CRASH REPORT ----") ||
		strings.Contains(upper, "UNSUPPORTEDCLASSVERSIONERROR") ||
		strings.Contains(upper, "OUTOFMEMORYERROR") {
		return "error"
	}
	return "info"
}

// ParsePlayerEvent detects anchored server-emitted player join/leave messages in stdout (ignoring chat lines).
func ParsePlayerEvent(line string) (player string, joined bool, ok bool) {
	if m := logHeaderRe.FindStringSubmatch(line); m != nil {
		if strings.Contains(strings.ToLower(m[1]), "chat thread") {
			return "", false, false
		}
	}
	if m := joinedRe.FindStringSubmatch(line); m != nil {
		return m[1], true, true
	}
	if m := leftRe.FindStringSubmatch(line); m != nil {
		return m[1], false, true
	}
	return "", false, false
}
