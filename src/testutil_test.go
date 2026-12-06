package main

import (
	"fmt"
	"os"
	"os/exec"
	"sync/atomic"
	"testing"
)

var testSocketCounter atomic.Int64

// newTestTmux starts an isolated tmux server with a "base" session and kills it on cleanup.
func newTestTmux(t *testing.T) Tmux {
	t.Helper()
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux not installed")
	}
	sock := fmt.Sprintf("bb-test-%d-%d", os.Getpid(), testSocketCounter.Add(1))
	out, err := exec.Command("tmux", "-L", sock, "-f", "/dev/null", "new-session", "-d", "-s", "base", "-x", "200", "-y", "50").CombinedOutput()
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
