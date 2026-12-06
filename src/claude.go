package main

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

// ClaudeSession is a running interactive Claude Code process.
type ClaudeSession struct {
	PID       int
	SessionID string
	Cwd       string
	Name      string
	Status    string
	PaneID    string // tmux pane id ("%12"), empty when not in tmux
	Window    string // tmux "session:@window" part of the tmux field
}

// Claude reads Claude Code's on-disk state under ConfigDir.
type Claude struct {
	ConfigDir string
	Alive     func(pid int) bool
}

// DefaultClaude uses $CLAUDE_CONFIG_DIR (or ~/.claude) and checks pids with signal 0.
func DefaultClaude() Claude {
	dir := os.Getenv("CLAUDE_CONFIG_DIR")
	if dir == "" {
		home, _ := os.UserHomeDir()
		dir = filepath.Join(home, ".claude")
	}
	return Claude{ConfigDir: dir, Alive: func(pid int) bool { return syscall.Kill(pid, 0) == nil }}
}

// LiveSessions lists interactive Claude sessions whose process is alive.
func (c Claude) LiveSessions() ([]ClaudeSession, error) {
	files, err := filepath.Glob(filepath.Join(c.ConfigDir, "sessions", "*.json"))
	if err != nil {
		return nil, err
	}
	var out []ClaudeSession
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		var rec struct {
			PID       int    `json:"pid"`
			SessionID string `json:"sessionId"`
			Cwd       string `json:"cwd"`
			Kind      string `json:"kind"`
			Tmux      string `json:"tmux"`
			Name      string `json:"name"`
			Status    string `json:"status"`
		}
		if json.Unmarshal(data, &rec) != nil || rec.Kind != "interactive" || rec.SessionID == "" {
			continue
		}
		if !c.Alive(rec.PID) {
			continue
		}
		out = append(out, ClaudeSession{
			PID: rec.PID, SessionID: rec.SessionID, Cwd: rec.Cwd, Name: rec.Name,
			Status: rec.Status, PaneID: paneIDFromTmuxField(rec.Tmux),
			Window: windowFromTmuxField(rec.Tmux),
		})
	}
	return out, nil
}

// paneIDFromTmuxField extracts "%N" from Claude's "session:@window.%pane" field.
func paneIDFromTmuxField(s string) string {
	i := strings.LastIndex(s, ".%")
	if i < 0 || i+2 >= len(s) {
		return ""
	}
	return s[i+1:]
}

const (
	recapTailBytes = 4 << 20
	recapMaxLines  = 5
	recapMaxRunes  = 600
	recapHint      = "(disable recaps in /config)"
)

// Recap returns Claude's latest relevant recap for a session, or "" on any failure.
func (c Claude) Recap(sessionID string) string {
	matches, _ := filepath.Glob(filepath.Join(c.ConfigDir, "projects", "*", sessionID+".jsonl"))
	if len(matches) == 0 {
		return ""
	}
	lines, err := readTailLines(matches[0], recapTailBytes)
	if err != nil {
		return ""
	}
	return recapFromLines(lines)
}

// readTailLines reads up to maxBytes from the end of path and splits it into
// lines, dropping a leading partial line when the read starts mid-file.
func readTailLines(path string, maxBytes int64) ([][]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	offset := max(info.Size()-maxBytes, 0)
	buf := make([]byte, info.Size()-offset)
	if _, err := f.ReadAt(buf, offset); err != nil && err != io.EOF {
		return nil, err
	}
	if offset > 0 {
		if i := bytes.IndexByte(buf, '\n'); i >= 0 {
			buf = buf[i+1:]
		}
	}
	return bytes.Split(buf, []byte{'\n'}), nil
}

type transcriptRecord struct {
	Type    string          `json:"type"`
	Subtype string          `json:"subtype"`
	IsMeta  bool            `json:"isMeta"`
	Content json.RawMessage `json:"content"`
	Message struct {
		Content json.RawMessage `json:"content"`
	} `json:"message"`
}

// recapFromLines picks the recap from transcript lines ordered oldest→newest:
// the newest away_summary if no user record follows it, else the newest
// assistant text.
func recapFromLines(lines [][]byte) string {
	assistant := ""
	sawUser := false
	for i := len(lines) - 1; i >= 0; i-- {
		line := bytes.TrimSpace(lines[i])
		if len(line) == 0 {
			continue
		}
		var rec transcriptRecord
		if json.Unmarshal(line, &rec) != nil {
			continue
		}
		switch {
		case rec.Type == "system" && rec.Subtype == "away_summary" && !sawUser:
			var s string
			if json.Unmarshal(rec.Content, &s) == nil && strings.TrimSpace(s) != "" {
				return trimRecap(strings.TrimSuffix(strings.TrimSpace(s), recapHint))
			}
		case rec.Type == "user" && !rec.IsMeta:
			sawUser = true
			if assistant != "" {
				return assistant
			}
		case rec.Type == "assistant" && assistant == "":
			assistant = trimRecap(assistantText(rec.Message.Content))
		}
	}
	return assistant
}

func assistantText(raw json.RawMessage) string {
	var blocks []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &blocks) != nil {
		return ""
	}
	var parts []string
	for _, b := range blocks {
		if b.Type == "text" && strings.TrimSpace(b.Text) != "" {
			parts = append(parts, b.Text)
		}
	}
	return strings.Join(parts, "\n")
}

func trimRecap(s string) string {
	s = strings.TrimSpace(s)
	lines := strings.Split(s, "\n")
	if len(lines) > recapMaxLines {
		lines = lines[:recapMaxLines]
	}
	s = strings.Join(lines, "\n")
	if r := []rune(s); len(r) > recapMaxRunes {
		s = string(r[:recapMaxRunes]) + "…"
	}
	return strings.TrimSpace(s)
}

// windowFromTmuxField returns the "session:@window" part of Claude's tmux field.
func windowFromTmuxField(s string) string {
	if i := strings.LastIndex(s, ".%"); i >= 0 {
		return s[:i]
	}
	return s
}
