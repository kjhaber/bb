package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// app wires the core components from environment defaults.
type app struct {
	Tmux     Tmux
	Queue    Queue
	Shelver  Shelver
	Restorer Restorer
}

func newApp() app {
	tm := DefaultTmux()
	q := NewQueue(DefaultDataDir())
	c := DefaultClaude()
	cmd := os.Getenv("BB_CLAUDE_CMD")
	if cmd == "" {
		cmd = "claude"
	}
	home, _ := os.UserHomeDir()
	return app{
		Tmux:     tm,
		Queue:    q,
		Shelver:  Shelver{Tmux: tm, Claude: c, Queue: q, Now: time.Now},
		Restorer: Restorer{Tmux: tm, Claude: c, Queue: q, ClaudeCmd: cmd, Home: home},
	}
}

// resolveWindow returns the explicit window id, or the current window. A value
// containing "#{" is an unexpanded tmux format and is ignored.
func (a app) resolveWindow(window string) (string, error) {
	if window != "" && !strings.Contains(window, "#{") {
		return window, nil
	}
	w, err := a.Tmux.CurrentWindow()
	if err != nil {
		return "", fmt.Errorf("%w; pass --window", err)
	}
	return w, nil
}

func cmdShelve(w io.Writer, a app, args []string) error {
	fs := flag.NewFlagSet("shelve", flag.ContinueOnError)
	window := fs.String("window", "", "tmux window id (default: current window)")
	all := fs.Bool("all", false, "shelve every Claude window in the window's session")
	force := fs.Bool("force", false, "shelve even if Claude is busy")
	if err := fs.Parse(args); err != nil {
		return err
	}
	win, err := a.resolveWindow(*window)
	if err != nil {
		return err
	}
	var entries []Entry
	if *all {
		entries, err = a.Shelver.ShelveSession(win, *force)
	} else {
		var e Entry
		e, err = a.Shelver.ShelveWindow(win, *force)
		if err == nil {
			entries = []Entry{e}
		}
	}
	for _, e := range entries {
		_, _ = fmt.Fprintf(w, "shelved %s\n", e.ID)
	}
	if errors.Is(err, ErrBusy) {
		return fmt.Errorf("%w (use --force to shelve anyway)", err)
	}
	return err
}

// firstRecap returns the first line of the first Claude pane's summary.
func firstRecap(e *Entry) string {
	for _, p := range e.Panes {
		if p.Claude != nil && p.Claude.Summary != "" {
			line, _, _ := strings.Cut(p.Claude.Summary, "\n")
			return line
		}
	}
	return ""
}

func cmdList(w io.Writer, a app, _ []string) error {
	items, err := a.Queue.Load()
	if err != nil {
		return err
	}
	for _, it := range items {
		if it.Err != nil {
			_, _ = fmt.Fprintf(w, "%s  unreadable: %v\n", it.ID, it.Err)
			continue
		}
		e := it.Entry
		_, _ = fmt.Fprintf(w, "%s  %s  %s:%d  %s  %s\n", e.ID, e.ShelvedAt.Local().Format("2006-01-02 15:04"),
			e.Session, e.WindowIndex, e.WindowName, firstRecap(e))
	}
	return nil
}

func cmdRestore(w io.Writer, a app, args []string) error {
	if len(args) != 1 {
		return errors.New("usage: bb restore <id>")
	}
	res, err := a.Restorer.Restore(args[0])
	if err != nil {
		return err
	}
	for _, warn := range res.Warnings {
		fmt.Fprintf(os.Stderr, "bb: warning: %s\n", warn)
	}
	_, _ = fmt.Fprintf(w, "restored %s\n", res.WindowID)
	if os.Getenv("TMUX") != "" {
		return a.Tmux.SwitchClient(res.WindowID)
	}
	return nil
}

// appActions adapts app to the TUI's Actions interface.
type appActions struct{ a app }

func (x appActions) Load() ([]Item, error) { return x.a.Queue.Load() }

func (x appActions) ShelveWindow(windowID string, force bool) error {
	_, err := x.a.Shelver.ShelveWindow(windowID, force)
	return err
}

func (x appActions) ShelveSession(windowID string, force bool) (int, error) {
	entries, err := x.a.Shelver.ShelveSession(windowID, force)
	return len(entries), err
}

func (x appActions) Restore(id string) (RestoreResult, error) { return x.a.Restorer.Restore(id) }

func (x appActions) Delete(id string) error { return x.a.Queue.Delete(id) }

func cmdTUI(a app, args []string) error {
	fs := flag.NewFlagSet("tui", flag.ContinueOnError)
	window := fs.String("window", "", "tmux window id the popup was opened over")
	if err := fs.Parse(args); err != nil {
		return err
	}
	origin, _ := a.resolveWindow(*window)
	final, err := tea.NewProgram(NewModel(appActions{a}, origin), tea.WithAltScreen()).Run()
	if err != nil {
		return err
	}
	if m, ok := final.(Model); ok && m.RestoredWindow() != "" && os.Getenv("TMUX") != "" {
		return a.Tmux.SwitchClient(m.RestoredWindow())
	}
	return nil
}
