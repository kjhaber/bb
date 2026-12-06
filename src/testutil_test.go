package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

var testSocketCounter atomic.Int64

// newTestTmux starts an isolated tmux server with a "base" session and kills it on cleanup.
func newTestTmux(t *testing.T) Tmux {
	t.Helper()
	return newTestTmuxShell(t, "/bin/sh")
}

// newTestTmuxShell is newTestTmux with a chosen default shell.
func newTestTmuxShell(t *testing.T, shell string) Tmux {
	t.Helper()
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux not installed")
	}
	sock := fmt.Sprintf("bb-test-%d-%d", os.Getpid(), testSocketCounter.Add(1))
	conf := filepath.Join(t.TempDir(), "tmux.conf")
	if err := os.WriteFile(conf, []byte("set -g default-shell "+shell+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command("tmux", "-L", sock, "-f", conf, "new-session", "-d", "-s", "base", "-x", "200", "-y", "50").CombinedOutput()
	if err != nil {
		t.Fatalf("start tmux: %v: %s", err, out)
	}
	t.Cleanup(func() { _ = exec.Command("tmux", "-L", sock, "kill-server").Run() })
	return Tmux{Socket: sock}
}

// tmuxOut runs a raw tmux command against the test server.
func tmuxOut(t *testing.T, tm Tmux, args ...string) string {
	t.Helper()
	out, err := tm.run(args...)
	if err != nil {
		t.Fatalf("tmux %v: %v", args, err)
	}
	return out
}

// testEnv bundles an isolated tmux server, fake Claude state and a temp queue.
type testEnv struct {
	t     *testing.T
	tm    Tmux
	cf    claudeFixture
	q     Queue
	nextP int
}

func newTestEnv(t *testing.T) *testEnv {
	t.Helper()
	return &testEnv{t: t, tm: newTestTmux(t), cf: newClaudeFixture(t), q: NewQueue(t.TempDir()), nextP: 1000}
}

func (e *testEnv) shelver() Shelver {
	return Shelver{Tmux: e.tm, Claude: e.cf.claude(), Queue: e.q, Now: time.Now}
}

// window creates a window in session "base" named name with 1+extraPanes panes.
// claudePanes lists pane positions that run a fake Claude session with the given status.
// Returns the window id and the Claude session ids in pane order.
func (e *testEnv) window(name, status string, extraPanes int, claudePanes ...int) (string, []string) {
	e.t.Helper()
	dir := e.t.TempDir()
	win, _, err := e.tm.NewWindow("=base:", dir)
	if err != nil {
		e.t.Fatal(err)
	}
	for range extraPanes {
		if _, err := e.tm.SplitWindow(win, dir); err != nil {
			e.t.Fatal(err)
		}
	}
	if err := e.tm.RenameWindow(win, name); err != nil {
		e.t.Fatal(err)
	}
	info, err := e.tm.DescribeWindow(win)
	if err != nil {
		e.t.Fatal(err)
	}
	var ids []string
	for _, p := range claudePanes {
		e.nextP++
		id := fmt.Sprintf("sess-%s-%d", slugify(name), p)
		e.cf.session(e.nextP, map[string]any{
			"sessionId": id, "cwd": info.Panes[p].Cwd, "kind": "interactive", "name": name,
			"status": status, "tmux": "base:" + win + "." + info.Panes[p].ID,
		})
		e.cf.transcript(id, summaryLine("2026-12-05T10:10:00Z", "Recap for "+id+"."))
		ids = append(ids, id)
	}
	return win, ids
}

func (e *testEnv) windowExists(win string) bool {
	_, err := e.tm.DescribeWindow(win)
	return err == nil
}

// endClaude simulates Claude exiting by removing the session files for ids.
func (e *testEnv) endClaude(ids ...string) {
	e.t.Helper()
	live, _ := e.cf.claude().LiveSessions()
	for _, s := range live {
		for _, id := range ids {
			if s.SessionID == id {
				_ = os.Remove(filepath.Join(e.cf.dir, "sessions", itoa(s.PID)+".json"))
			}
		}
	}
}
