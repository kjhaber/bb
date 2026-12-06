package main

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// ErrBusy means a Claude session in the window is mid-turn.
var ErrBusy = errors.New("claude is busy")

// ErrNoClaude means the window has no live Claude session to resume later.
var ErrNoClaude = errors.New("no Claude session in this window")

// BusyError lists the windows whose Claude sessions are busy.
type BusyError struct {
	Windows []string
}

func (e *BusyError) Error() string {
	return "claude is busy in: " + strings.Join(e.Windows, ", ")
}

// Is makes errors.Is(err, ErrBusy) true for a BusyError.
func (e *BusyError) Is(target error) bool { return target == ErrBusy }

// Shelver moves tmux windows into the queue.
type Shelver struct {
	Tmux   TmuxAPI
	Claude Claude
	Queue  Queue
	Now    func() time.Time
}

// windowPlan is a described window matched against live Claude sessions.
type windowPlan struct {
	info   WindowInfo
	claude map[string]ClaudeSession // by pane id
	busy   bool
}

func (s Shelver) plan(windowID string, live []ClaudeSession) (windowPlan, error) {
	info, err := s.Tmux.DescribeWindow(windowID)
	if err != nil {
		return windowPlan{}, err
	}
	p := windowPlan{info: info, claude: map[string]ClaudeSession{}}
	for _, pane := range info.Panes {
		for _, cs := range live {
			if cs.PaneID == pane.ID {
				p.claude[pane.ID] = cs
				if cs.Status == "busy" {
					p.busy = true
				}
			}
		}
	}
	return p, nil
}

func (s Shelver) shelvePlan(p windowPlan) (Entry, error) {
	now := s.Now()
	e := Entry{
		ID:          NewEntryID(now, p.info.Name),
		ShelvedAt:   now,
		Session:     p.info.Session,
		WindowIndex: p.info.Index,
		WindowName:  p.info.Name,
		Layout:      p.info.Layout,
	}
	for _, pane := range p.info.Panes {
		pe := PaneEntry{Index: pane.Index, Cwd: pane.Cwd, Command: pane.Command}
		if cs, ok := p.claude[pane.ID]; ok {
			pe.Claude = &ClaudeRef{SessionID: cs.SessionID, Name: cs.Name, Summary: s.Claude.Recap(cs.SessionID)}
		}
		e.Panes = append(e.Panes, pe)
	}
	if err := s.Queue.Save(e); err != nil {
		return Entry{}, fmt.Errorf("save entry: %w", err)
	}
	if err := s.Tmux.KillWindow(p.info.ID); err != nil {
		_ = s.Queue.Delete(e.ID)
		return Entry{}, err
	}
	return e, nil
}

// ShelveWindow saves the window to the queue and closes it.
func (s Shelver) ShelveWindow(windowID string, force bool) (Entry, error) {
	live, err := s.Claude.LiveSessions()
	if err != nil {
		return Entry{}, err
	}
	p, err := s.plan(windowID, live)
	if err != nil {
		return Entry{}, err
	}
	if len(p.claude) == 0 {
		return Entry{}, ErrNoClaude
	}
	if p.busy && !force {
		return Entry{}, &BusyError{Windows: []string{p.info.Name}}
	}
	return s.shelvePlan(p)
}

// ShelveSession shelves every window containing a Claude session in the
// session that windowID belongs to. Busy status is checked across all windows
// before any is shelved.
func (s Shelver) ShelveSession(windowID string, force bool) ([]Entry, error) {
	origin, err := s.Tmux.DescribeWindow(windowID)
	if err != nil {
		return nil, err
	}
	ids, err := s.Tmux.SessionWindowIDs(origin.Session)
	if err != nil {
		return nil, err
	}
	live, err := s.Claude.LiveSessions()
	if err != nil {
		return nil, err
	}
	var plans []windowPlan
	var busy []string
	for _, id := range ids {
		p, err := s.plan(id, live)
		if err != nil {
			return nil, err
		}
		if len(p.claude) == 0 {
			continue
		}
		if p.busy {
			busy = append(busy, p.info.Name)
		}
		plans = append(plans, p)
	}
	if len(plans) == 0 {
		return nil, ErrNoClaude
	}
	if len(busy) > 0 && !force {
		return nil, &BusyError{Windows: busy}
	}
	var entries []Entry
	var errs []error
	for _, p := range plans {
		e, err := s.shelvePlan(p)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", p.info.Name, err))
			continue
		}
		entries = append(entries, e)
	}
	if len(errs) > 0 {
		return entries, fmt.Errorf("shelved %d, failed %d: %w", len(entries), len(errs), errors.Join(errs...))
	}
	return entries, nil
}
