package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// claudeFixture builds a fake CLAUDE_CONFIG_DIR.
type claudeFixture struct {
	t   *testing.T
	dir string
}

func newClaudeFixture(t *testing.T) claudeFixture {
	t.Helper()
	dir := t.TempDir()
	for _, sub := range []string{"sessions", "projects/-tmp-proj"} {
		if err := os.MkdirAll(filepath.Join(dir, sub), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	return claudeFixture{t: t, dir: dir}
}

func (f claudeFixture) claude() Claude {
	return Claude{ConfigDir: f.dir, Alive: func(pid int) bool { return pid != 999 }}
}

// session writes sessions/<pid>.json.
func (f claudeFixture) session(pid int, fields map[string]any) {
	f.t.Helper()
	fields["pid"] = pid
	data, _ := json.Marshal(fields)
	if err := os.WriteFile(filepath.Join(f.dir, "sessions", itoa(pid)+".json"), data, 0o600); err != nil {
		f.t.Fatal(err)
	}
}

// transcript writes projects/-tmp-proj/<id>.jsonl from raw lines.
func (f claudeFixture) transcript(id string, lines ...string) {
	f.t.Helper()
	body := strings.Join(lines, "\n") + "\n"
	if err := os.WriteFile(filepath.Join(f.dir, "projects", "-tmp-proj", id+".jsonl"), []byte(body), 0o600); err != nil {
		f.t.Fatal(err)
	}
}

func itoa(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}

func userLine(ts string) string {
	return `{"type":"user","timestamp":"` + ts + `","message":{"role":"user","content":"do the thing"}}`
}

func assistantLine(ts, text string) string {
	b, _ := json.Marshal(text)
	return `{"type":"assistant","timestamp":"` + ts + `","message":{"role":"assistant","content":[{"type":"tool_use","id":"x"},{"type":"text","text":` + string(b) + `}]}}`
}

func summaryLine(ts, text string) string {
	b, _ := json.Marshal(text)
	return `{"type":"system","subtype":"away_summary","timestamp":"` + ts + `","content":` + string(b) + `}`
}

func TestPaneIDFromTmuxField(t *testing.T) {
	cases := map[string]string{
		"bb:@32.%119":     "%119",
		"my.proj:@1.%3":   "%3",
		"":                "",
		"garbage":         "",
		"sess:@1.%":       "",
		"a.b.c:@4.%12345": "%12345",
	}
	for in, want := range cases {
		if got := paneIDFromTmuxField(in); got != want {
			t.Errorf("paneIDFromTmuxField(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestLiveSessions(t *testing.T) {
	f := newClaudeFixture(t)
	f.session(100, map[string]any{"sessionId": "s-live", "cwd": "/tmp/proj", "kind": "interactive", "tmux": "proj:@1.%5", "name": "live", "status": "idle"})
	f.session(999, map[string]any{"sessionId": "s-dead", "kind": "interactive", "tmux": "proj:@1.%6"})
	f.session(101, map[string]any{"sessionId": "s-sdk", "kind": "sdk", "tmux": "proj:@1.%7"})
	if err := os.WriteFile(filepath.Join(f.dir, "sessions", "102.json"), []byte("{oops"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := f.claude().LiveSessions()
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("sessions = %+v", got)
	}
	s := got[0]
	if s.PID != 100 || s.SessionID != "s-live" || s.Cwd != "/tmp/proj" || s.Name != "live" || s.Status != "idle" || s.PaneID != "%5" {
		t.Fatalf("session = %+v", s)
	}
}

func TestLiveSessionsMissingDir(t *testing.T) {
	c := Claude{ConfigDir: filepath.Join(t.TempDir(), "none"), Alive: func(int) bool { return true }}
	got, err := c.LiveSessions()
	if err != nil || len(got) != 0 {
		t.Fatalf("got %v, %v", got, err)
	}
}

func TestRecapFreshSummary(t *testing.T) {
	f := newClaudeFixture(t)
	f.transcript("s1",
		userLine("2026-12-05T10:00:00Z"),
		assistantLine("2026-12-05T10:01:00Z", "I did the work."),
		summaryLine("2026-12-05T10:10:00Z", "We built the queue. Next, review it."),
	)
	if got := f.claude().Recap("s1"); got != "We built the queue. Next, review it." {
		t.Fatalf("got %q", got)
	}
}

func TestRecapStaleSummaryUsesAssistant(t *testing.T) {
	f := newClaudeFixture(t)
	f.transcript("s1",
		userLine("2026-12-05T10:00:00Z"),
		summaryLine("2026-12-05T10:10:00Z", "Old recap."),
		userLine("2026-12-05T11:00:00Z"),
		assistantLine("2026-12-05T11:01:00Z", "Newer answer."),
	)
	if got := f.claude().Recap("s1"); got != "Newer answer." {
		t.Fatalf("got %q", got)
	}
}

func TestRecapNoSummaryUsesAssistant(t *testing.T) {
	f := newClaudeFixture(t)
	long := strings.Repeat("line\n", 10)
	f.transcript("s1", userLine("2026-12-05T10:00:00Z"), assistantLine("2026-12-05T10:01:00Z", long))
	got := f.claude().Recap("s1")
	if strings.Count(got, "\n") != 4 || !strings.HasPrefix(got, "line") {
		t.Fatalf("want 5 trimmed lines, got %q", got)
	}
}

func TestRecapEmpty(t *testing.T) {
	f := newClaudeFixture(t)
	f.transcript("s1", userLine("2026-12-05T10:00:00Z"))
	if got := f.claude().Recap("s1"); got != "" {
		t.Fatalf("got %q", got)
	}
}

func TestRecapStripsHint(t *testing.T) {
	f := newClaudeFixture(t)
	f.transcript("s1", summaryLine("2026-12-05T10:10:00Z", "🔸 We did X. Next, Y. (disable recaps in /config)"))
	if got := f.claude().Recap("s1"); got != "🔸 We did X. Next, Y." {
		t.Fatalf("got %q", got)
	}
}

func TestRecapLongLine(t *testing.T) {
	f := newClaudeFixture(t)
	f.transcript("s1",
		userLine("2026-12-05T10:00:00Z"),
		assistantLine("2026-12-05T10:01:00Z", strings.Repeat("x", 2<<20)),
		summaryLine("2026-12-05T10:10:00Z", "Recap after a huge line."),
	)
	if got := f.claude().Recap("s1"); got != "Recap after a huge line." {
		t.Fatalf("got %q", got)
	}
}

func TestRecapSkipsMalformedLines(t *testing.T) {
	f := newClaudeFixture(t)
	f.transcript("s1", summaryLine("2026-12-05T10:10:00Z", "Good recap."), "{not json", "")
	if got := f.claude().Recap("s1"); got != "Good recap." {
		t.Fatalf("got %q", got)
	}
}

func TestRecapMissingTranscript(t *testing.T) {
	f := newClaudeFixture(t)
	if got := f.claude().Recap("nope"); got != "" {
		t.Fatalf("got %q", got)
	}
}

func TestDefaultClaudeConfigDir(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", "/x/claude")
	if got := DefaultClaude().ConfigDir; got != "/x/claude" {
		t.Fatalf("got %q", got)
	}
	if !DefaultClaude().Alive(os.Getpid()) {
		t.Fatal("own pid should be alive")
	}
}
