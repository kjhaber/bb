package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"sort"
	"strconv"
	"strings"
)

// PaneInfo describes one tmux pane.
type PaneInfo struct {
	ID      string
	Index   int
	Cwd     string
	Command string
}

// WindowInfo describes one tmux window and its panes.
type WindowInfo struct {
	ID      string
	Session string
	Index   int
	Name    string
	Layout  string
	Panes   []PaneInfo
}

// TmuxAPI is the set of tmux operations shelve and restore depend on.
type TmuxAPI interface {
	DescribeWindow(windowID string) (WindowInfo, error)
	SessionWindowIDs(session string) ([]string, error)
	WindowIndexes(session string) ([]int, error)
	HasSession(session string) bool
	NewSession(session, cwd string) (windowID, paneID string, index int, err error)
	NewWindow(target, cwd string) (windowID, paneID string, err error)
	MoveWindow(windowID, target string) error
	SplitWindow(target, cwd string) (paneID string, err error)
	SelectLayout(windowID, layout string) error
	RenameWindow(windowID, name string) error
	SendKeys(paneID, text string) error
	KillWindow(windowID string) error
	SwitchClient(windowID string) error
}

// Tmux runs the tmux binary, optionally against a named socket (-L).
type Tmux struct {
	Socket string
}

var _ TmuxAPI = Tmux{}

// sep separates fields in tmux format output.
const sep = "\x1f"

// DefaultTmux uses $BB_TMUX_SOCKET when set.
func DefaultTmux() Tmux {
	return Tmux{Socket: os.Getenv("BB_TMUX_SOCKET")}
}

func (t Tmux) run(args ...string) (string, error) {
	if t.Socket != "" {
		args = append([]string{"-L", t.Socket}, args...)
	}
	cmd := exec.Command("tmux", args...)
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return "", fmt.Errorf("tmux %s: %s", args[firstNonSocketArg(t)], msg)
	}
	return strings.TrimRight(string(out), "\n"), nil
}

func firstNonSocketArg(t Tmux) int {
	if t.Socket != "" {
		return 2
	}
	return 0
}

func fields(line string, n int) ([]string, error) {
	f := strings.Split(line, sep)
	if len(f) != n {
		return nil, fmt.Errorf("unexpected tmux output %q", line)
	}
	return f, nil
}

// CurrentWindow returns the window id containing $TMUX_PANE, or the current
// client's window when running in a popup.
func (t Tmux) CurrentWindow() (string, error) {
	if pane := os.Getenv("TMUX_PANE"); pane != "" {
		return t.run("display-message", "-p", "-t", pane, "#{window_id}")
	}
	if os.Getenv("TMUX") == "" {
		return "", errors.New("not running inside tmux")
	}
	// In a display-popup there is no TMUX_PANE; without -t, tmux resolves the
	// attached client's current window, i.e. the one under the popup.
	return t.run("display-message", "-p", "#{window_id}")
}

// DescribeWindow returns the window's session, index, name, layout and panes.
func (t Tmux) DescribeWindow(windowID string) (WindowInfo, error) {
	format := strings.Join([]string{
		"#{window_id}", "#{session_name}", "#{window_index}", "#{window_name}", "#{window_layout}",
		"#{pane_id}", "#{pane_index}", "#{pane_current_path}", "#{pane_current_command}",
	}, sep)
	out, err := t.run("list-panes", "-t", windowID, "-F", format)
	if err != nil {
		return WindowInfo{}, err
	}
	var info WindowInfo
	for _, line := range strings.Split(out, "\n") {
		f, err := fields(line, 9)
		if err != nil {
			return WindowInfo{}, err
		}
		if info.ID == "" {
			idx, _ := strconv.Atoi(f[2])
			info = WindowInfo{ID: f[0], Session: f[1], Index: idx, Name: f[3], Layout: f[4]}
		}
		pidx, _ := strconv.Atoi(f[6])
		info.Panes = append(info.Panes, PaneInfo{ID: f[5], Index: pidx, Cwd: f[7], Command: f[8]})
	}
	sort.Slice(info.Panes, func(i, j int) bool { return info.Panes[i].Index < info.Panes[j].Index })
	return info, nil
}

// SessionWindowIDs lists window ids in a session.
func (t Tmux) SessionWindowIDs(session string) ([]string, error) {
	out, err := t.run("list-windows", "-t", sessionTarget(session), "-F", "#{window_id}")
	if err != nil {
		return nil, err
	}
	return strings.Split(out, "\n"), nil
}

// WindowIndexes lists window indexes in a session, ascending.
func (t Tmux) WindowIndexes(session string) ([]int, error) {
	out, err := t.run("list-windows", "-t", sessionTarget(session), "-F", "#{window_index}")
	if err != nil {
		return nil, err
	}
	var idxs []int
	for _, s := range strings.Split(out, "\n") {
		n, err := strconv.Atoi(s)
		if err != nil {
			return nil, fmt.Errorf("bad window index %q", s)
		}
		idxs = append(idxs, n)
	}
	sort.Ints(idxs)
	return idxs, nil
}

// HasSession reports whether a session with exactly this name exists.
func (t Tmux) HasSession(session string) bool {
	_, err := t.run("has-session", "-t", sessionTarget(session))
	return err == nil
}

// NewSession creates a detached session and returns its first window and pane.
func (t Tmux) NewSession(session, cwd string) (string, string, int, error) {
	out, err := t.run("new-session", "-d", "-s", session, "-c", cwd, "-x", "200", "-y", "50",
		"-P", "-F", "#{window_id}"+sep+"#{pane_id}"+sep+"#{window_index}")
	if err != nil {
		return "", "", 0, err
	}
	f, err := fields(out, 3)
	if err != nil {
		return "", "", 0, err
	}
	idx, _ := strconv.Atoi(f[2])
	return f[0], f[1], idx, nil
}

// NewWindow creates a detached window at target ("=sess:idx" or "=sess:").
func (t Tmux) NewWindow(target, cwd string) (string, string, error) {
	out, err := t.run("new-window", "-d", "-t", target, "-c", cwd, "-P", "-F", "#{window_id}"+sep+"#{pane_id}")
	if err != nil {
		return "", "", err
	}
	f, err := fields(out, 2)
	if err != nil {
		return "", "", err
	}
	return f[0], f[1], nil
}

// MoveWindow moves a window to target ("=sess:idx").
func (t Tmux) MoveWindow(windowID, target string) error {
	_, err := t.run("move-window", "-s", windowID, "-t", target)
	return err
}

// SplitWindow splits the target pane (or window's active pane), starting the new pane in cwd; the new pane follows the target in index order.
func (t Tmux) SplitWindow(target, cwd string) (string, error) {
	return t.run("split-window", "-d", "-t", target, "-c", cwd, "-P", "-F", "#{pane_id}")
}

// SelectLayout applies a layout name or layout string.
func (t Tmux) SelectLayout(windowID, layout string) error {
	_, err := t.run("select-layout", "-t", windowID, layout)
	return err
}

// RenameWindow sets the window name.
func (t Tmux) RenameWindow(windowID, name string) error {
	_, err := t.run("rename-window", "-t", windowID, "--", name)
	return err
}

// SendKeys types text literally into the pane, then presses Enter.
func (t Tmux) SendKeys(paneID, text string) error {
	if _, err := t.run("send-keys", "-t", paneID, "-l", text); err != nil {
		return err
	}
	_, err := t.run("send-keys", "-t", paneID, "Enter")
	return err
}

// KillWindow closes the window and its panes.
func (t Tmux) KillWindow(windowID string) error {
	_, err := t.run("kill-window", "-t", windowID)
	return err
}

// SwitchClient switches the current client to the window.
func (t Tmux) SwitchClient(windowID string) error {
	_, err := t.run("switch-client", "-t", windowID)
	return err
}

// sessionTarget targets a session by exact name. The trailing colon stops tmux
// from reading a "." in the name as a window.pane separator.
func sessionTarget(session string) string {
	return "=" + session + ":"
}
