package main

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

func TestListOutput(t *testing.T) {
	t.Setenv("BB_DATA_DIR", t.TempDir())
	a := newApp()
	older := sampleEntry(time.Date(2026, 12, 5, 9, 0, 0, 0, time.Local), "older")
	newer := sampleEntry(time.Date(2026, 12, 5, 10, 30, 0, 0, time.Local), "newer")
	newer.Panes[0].Claude.Summary = "First line.\nSecond line."
	for _, e := range []Entry{older, newer} {
		if err := a.Queue.Save(e); err != nil {
			t.Fatal(err)
		}
	}
	var out bytes.Buffer
	if err := cmdList(&out, a, nil); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 2 {
		t.Fatalf("output:\n%s", out.String())
	}
	for _, want := range []string{newer.ID, "2026-12-05 10:30", "proj:3", "newer", "First line."} {
		if !strings.Contains(lines[0], want) {
			t.Errorf("line %q missing %q", lines[0], want)
		}
	}
	if strings.Contains(lines[0], "Second line.") || !strings.Contains(lines[1], "older") {
		t.Fatalf("output:\n%s", out.String())
	}
}

func TestRestoreRequiresID(t *testing.T) {
	t.Setenv("BB_DATA_DIR", t.TempDir())
	err := cmdRestore(&bytes.Buffer{}, newApp(), nil)
	if err == nil || !strings.Contains(err.Error(), "usage") {
		t.Fatalf("got %v", err)
	}
}

func TestShelveOutsideTmux(t *testing.T) {
	t.Setenv("BB_DATA_DIR", t.TempDir())
	t.Setenv("TMUX_PANE", "")
	t.Setenv("TMUX", "")
	err := cmdShelve(&bytes.Buffer{}, newApp(), nil)
	if err == nil || !strings.Contains(err.Error(), "--window") {
		t.Fatalf("got %v", err)
	}
}

func TestShelveCommandWindow(t *testing.T) {
	e := newTestEnv(t)
	win, _ := e.window("cli", "idle", 0, 0)
	a := app{Tmux: e.tm, Queue: e.q, Shelver: e.shelver(), Restorer: e.restorer("true")}
	var out bytes.Buffer
	if err := cmdShelve(&out, a, []string{"--window", win}); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(out.String(), "shelved ") || e.windowExists(win) {
		t.Fatalf("out=%q exists=%v", out.String(), e.windowExists(win))
	}
}

func TestResolveWindowIgnoresUnexpandedFormat(t *testing.T) {
	e := newTestEnv(t)
	want := strings.TrimSpace(tmuxOut(t, e.tm, "display-message", "-p", "-t", "=base:", "#{window_id}"))
	t.Setenv("TMUX_PANE", "")
	t.Setenv("TMUX", "/tmp/fake,1,0")
	a := app{Tmux: e.tm}
	got, err := a.resolveWindow("#{window_id}")
	if err != nil || got != want {
		t.Fatalf("got %q, %v; want %q", got, err, want)
	}
	if got, _ := a.resolveWindow("@42"); got != "@42" {
		t.Fatalf("explicit window not used: %q", got)
	}
}
