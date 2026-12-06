package main

import (
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
)

// AlreadyRunningError means a Claude session in the entry is live elsewhere.
type AlreadyRunningError struct {
	SessionID string
	Where     string
}

func (e *AlreadyRunningError) Error() string {
	return fmt.Sprintf("claude session %s is already running in %s", e.SessionID, e.Where)
}

// Restorer recreates shelved windows.
type Restorer struct {
	Tmux      TmuxAPI
	Claude    Claude
	Queue     Queue
	ClaudeCmd string // command typed before "--resume <id>"
	Home      string // fallback cwd for non-Claude panes whose cwd is gone
}

// RestoreResult reports the restored window and any non-fatal warnings.
type RestoreResult struct {
	WindowID string
	Warnings []string
}

// chooseIndex returns wanted and whether it is free among taken indexes.
func chooseIndex(wanted int, taken []int) (int, bool) {
	return wanted, !slices.Contains(taken, wanted)
}

// shellQuote single-quotes s for POSIX shells.
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// resumeCommand is the line typed into a pane to resume a Claude session.
func resumeCommand(cmd, sessionID string) string {
	return cmd + " --resume " + shellQuote(sessionID)
}

func dirExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.IsDir()
}

// Restore recreates the entry's window, resumes its Claude sessions and
// removes the entry. On failure after the window is created, the window is
// killed and the entry kept.
func (r Restorer) Restore(id string) (RestoreResult, error) {
	var res RestoreResult
	e, err := r.Queue.Get(id)
	if err != nil {
		return res, err
	}
	if len(e.Panes) == 0 {
		return res, fmt.Errorf("entry %s has no panes", id)
	}

	live, err := r.Claude.LiveSessions()
	if err != nil {
		return res, err
	}
	cwds := make([]string, len(e.Panes))
	for i, p := range e.Panes {
		cwds[i] = p.Cwd
		if p.Claude != nil {
			for _, s := range live {
				if s.SessionID == p.Claude.SessionID {
					return res, &AlreadyRunningError{SessionID: s.SessionID, Where: s.Window}
				}
			}
			if !dirExists(p.Cwd) {
				return res, fmt.Errorf("directory not found for claude session %s: %s", p.Claude.SessionID, p.Cwd)
			}
		} else if !dirExists(p.Cwd) {
			res.Warnings = append(res.Warnings, fmt.Sprintf("pane %d: directory not found: %s (using %s)", p.Index, p.Cwd, r.Home))
			cwds[i] = r.Home
		}
	}

	win, firstPane, err := r.createWindow(e, cwds[0])
	if err != nil {
		return res, err
	}
	if err := r.fillWindow(e, win, firstPane, cwds); err != nil {
		_ = r.Tmux.KillWindow(win)
		return res, err
	}
	if err := r.Queue.Delete(e.ID); err != nil {
		res.Warnings = append(res.Warnings, "could not remove queue entry: "+err.Error())
	}
	res.WindowID = win
	return res, nil
}

func (r Restorer) createWindow(e Entry, cwd string) (string, string, error) {
	if r.Tmux.HasSession(e.Session) {
		taken, err := r.Tmux.WindowIndexes(e.Session)
		if err != nil {
			return "", "", err
		}
		target := sessionTarget(e.Session)
		if idx, free := chooseIndex(e.WindowIndex, taken); free {
			target += strconv.Itoa(idx)
		}
		return r.Tmux.NewWindow(target, cwd)
	}
	win, pane, idx, err := r.Tmux.NewSession(e.Session, cwd)
	if err != nil {
		return "", "", err
	}
	if idx != e.WindowIndex {
		_ = r.Tmux.MoveWindow(win, sessionTarget(e.Session)+strconv.Itoa(e.WindowIndex))
	}
	return win, pane, nil
}

func (r Restorer) fillWindow(e Entry, win, firstPane string, cwds []string) error {
	panes := []string{firstPane}
	for _, cwd := range cwds[1:] {
		p, err := r.Tmux.SplitWindow(panes[len(panes)-1], cwd)
		if err != nil {
			return err
		}
		panes = append(panes, p)
		// Re-tile after each split so the newest pane never runs out of room.
		_ = r.Tmux.SelectLayout(win, "tiled")
	}
	if err := r.Tmux.SelectLayout(win, e.Layout); err != nil {
		if err := r.Tmux.SelectLayout(win, "tiled"); err != nil {
			return err
		}
	}
	if err := r.Tmux.RenameWindow(win, e.WindowName); err != nil {
		return err
	}
	for i, p := range e.Panes {
		if p.Claude == nil {
			continue
		}
		if err := r.Tmux.SendKeys(panes[i], resumeCommand(r.ClaudeCmd, p.Claude.SessionID)); err != nil {
			return err
		}
	}
	return nil
}
