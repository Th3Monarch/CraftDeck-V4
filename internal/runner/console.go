package runner

import (
	"regexp"
	"strings"
	"sync"
	"time"

	"minecraft-server-manager/internal/model"
)

var (
	ansiOSCRe = regexp.MustCompile(`\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)`)
	ansiCSIRe = regexp.MustCompile(`\x1b\[[0-?]*[ -/]*[@-~]`)
	ansiEscRe = regexp.MustCompile(`\x1b[@-Z\\-_]`)
	joinedRe  = regexp.MustCompile(`(?:\]:?\s+|INFO\]:?\s+)([A-Za-z0-9_]{1,16}) joined the game`)
	leftRe    = regexp.MustCompile(`(?:\]:?\s+|INFO\]:?\s+)([A-Za-z0-9_]{1,16}) left the game`)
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
func DetectLogLevel(line string) string {
	upper := strings.ToUpper(line)
	switch {
	case strings.Contains(upper, "/ERROR]") || strings.Contains(upper, "/FATAL]") ||
		strings.Contains(upper, " ERROR]") || strings.Contains(upper, " FATAL]") ||
		strings.Contains(upper, "[ERROR]") || strings.Contains(upper, "EXCEPTION") ||
		strings.Contains(upper, "CRASH REPORT"):
		return "error"
	case strings.Contains(upper, "/WARN]") || strings.Contains(upper, " WARN]") ||
		strings.Contains(upper, "[WARN]") || strings.Contains(upper, "WARNING"):
		return "warn"
	default:
		return "info"
	}
}

// ParsePlayerEvent detects player join/leave messages in Minecraft server stdout.
func ParsePlayerEvent(line string) (player string, joined bool, ok bool) {
	if m := joinedRe.FindStringSubmatch(line); m != nil {
		return m[1], true, true
	}
	if m := leftRe.FindStringSubmatch(line); m != nil {
		return m[1], false, true
	}
	return "", false, false
}
