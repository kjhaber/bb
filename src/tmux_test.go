package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDescribeWindow(t *testing.T) {
	tm := newTestTmux(t)
	dirA, dirB := t.TempDir(), filepath.Join(t.TempDir(), "with space")
	if err := os.MkdirAll(dirB, 0o700); err != nil {
		t.Fatal(err)
	}
	win, pane, err := tm.NewWindow("=base:", dirA)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(win, "@") || !strings.HasPrefix(pane, "%") {
		t.Fatalf("ids %q %q", win, pane)
	}
	if _, err := tm.SplitWindow(win, dirB); err != nil {
		t.Fatal(err)
	}
	if err := tm.RenameWindow(win, "my win: 'x'"); err != nil {
		t.Fatal(err)
	}
	info, err := tm.DescribeWindow(win)
	if err != nil {
		t.Fatal(err)
	}
	if info.ID != win || info.Session != "base" || info.Index != 1 || info.Name != "my win: 'x'" || info.Layout == "" {
		t.Fatalf("info = %+v", info)
	}
	if len(info.Panes) != 2 || info.Panes[0].ID != pane || info.Panes[0].Index != 0 || info.Panes[1].Index != 1 {
		t.Fatalf("panes = %+v", info.Panes)
	}
	realA, _ := filepath.EvalSymlinks(dirA)
	realB, _ := filepath.EvalSymlinks(dirB)
	if info.Panes[0].Cwd != realA || info.Panes[1].Cwd != realB {
		t.Fatalf("cwds = %q %q, want %q %q", info.Panes[0].Cwd, info.Panes[1].Cwd, realA, realB)
	}
	if info.Panes[0].Command == "" {
		t.Fatal("empty command")
	}
}

func TestNewSessionAndWindowIndexes(t *testing.T) {
	tm := newTestTmux(t)
	if tm.HasSession("my-proj") {
		t.Fatal("session should not exist yet")
	}
	win, pane, idx, err := tm.NewSession("my-proj", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if win == "" || pane == "" || idx != 0 {
		t.Fatalf("got %q %q %d", win, pane, idx)
	}
	if !tm.HasSession("my-proj") || tm.HasSession("my") {
		t.Fatal("HasSession exact match failed")
	}
	if err := tm.MoveWindow(win, "=my-proj:5"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := tm.NewWindow("=my-proj:2", t.TempDir()); err != nil {
		t.Fatal(err)
	}
	idxs, err := tm.WindowIndexes("my-proj")
	if err != nil {
		t.Fatal(err)
	}
	if len(idxs) != 2 || idxs[0] != 2 || idxs[1] != 5 {
		t.Fatalf("indexes = %v", idxs)
	}
	ids, err := tm.SessionWindowIDs("my-proj")
	if err != nil || len(ids) != 2 {
		t.Fatalf("ids = %v, %v", ids, err)
	}
}

func TestSendKeysLiteral(t *testing.T) {
	tm := newTestTmux(t)
	_, pane, err := tm.NewWindow("=base:", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := tm.SendKeys(pane, "echo 'a  b' ;"); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for {
		out := tmuxOut(t, tm, "capture-pane", "-p", "-t", pane)
		// The shell may print its prompt after the typed-ahead line, so the
		// output can land on the prompt line ("$ a  b").
		for line := range strings.SplitSeq(out, "\n") {
			if strings.TrimPrefix(line, "$ ") == "a  b" {
				return
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("output never appeared:\n%s", out)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func TestSelectLayoutRejectsGarbage(t *testing.T) {
	tm := newTestTmux(t)
	win, _, err := tm.NewWindow("=base:", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := tm.SelectLayout(win, "garbage"); err == nil {
		t.Fatal("want error for bad layout")
	}
	if err := tm.SelectLayout(win, "tiled"); err != nil {
		t.Fatal(err)
	}
}

func TestKillWindow(t *testing.T) {
	tm := newTestTmux(t)
	win, _, err := tm.NewWindow("=base:", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := tm.KillWindow(win); err != nil {
		t.Fatal(err)
	}
	if _, err := tm.DescribeWindow(win); err == nil {
		t.Fatal("window still exists")
	}
}

func TestCurrentWindowRequiresTmux(t *testing.T) {
	t.Setenv("TMUX_PANE", "")
	t.Setenv("TMUX", "")
	if _, err := (Tmux{}).CurrentWindow(); err == nil {
		t.Fatal("want error without TMUX_PANE")
	}
}

func TestDefaultTmuxSocket(t *testing.T) {
	t.Setenv("BB_TMUX_SOCKET", "sock1")
	if DefaultTmux().Socket != "sock1" {
		t.Fatal("socket not read from env")
	}
}

// In a display-popup there is no TMUX_PANE; the client's current window is used.
func TestCurrentWindowInPopup(t *testing.T) {
	tm := newTestTmux(t)
	want := strings.TrimSpace(tmuxOut(t, tm, "display-message", "-p", "-t", "=base:", "#{window_id}"))
	t.Setenv("TMUX_PANE", "")
	t.Setenv("TMUX", "/tmp/fake,1,0")
	got, err := tm.CurrentWindow()
	if err != nil || got != want {
		t.Fatalf("got %q, %v; want %q", got, err, want)
	}
}
