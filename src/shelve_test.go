package main

import (
	"errors"
	"testing"
)

func TestShelveWindow(t *testing.T) {
	e := newTestEnv(t)
	win, ids := e.window("bb-25", "idle", 1, 0)
	before, _ := e.tm.DescribeWindow(win)

	entry, err := e.shelver().ShelveWindow(win, false)
	if err != nil {
		t.Fatal(err)
	}
	if e.windowExists(win) {
		t.Fatal("window still exists after shelve")
	}
	items, _ := e.q.Load()
	if len(items) != 1 || items[0].ID != entry.ID {
		t.Fatalf("queue = %+v", items)
	}
	got := items[0].Entry
	if got.Session != "base" || got.WindowIndex != before.Index || got.WindowName != "bb-25" || got.Layout != before.Layout {
		t.Fatalf("entry = %+v", got)
	}
	if len(got.Panes) != 2 || got.Panes[0].Claude == nil || got.Panes[1].Claude != nil {
		t.Fatalf("panes = %+v", got.Panes)
	}
	c := got.Panes[0].Claude
	if c.SessionID != ids[0] || c.Name != "bb-25" || c.Summary != "Recap for "+ids[0]+"." {
		t.Fatalf("claude ref = %+v", c)
	}
	if got.Panes[1].Cwd != before.Panes[1].Cwd || got.Panes[1].Command == "" {
		t.Fatalf("pane 1 = %+v", got.Panes[1])
	}
}

func TestShelveBusy(t *testing.T) {
	e := newTestEnv(t)
	win, _ := e.window("busy-one", "busy", 0, 0)
	_, err := e.shelver().ShelveWindow(win, false)
	if !errors.Is(err, ErrBusy) {
		t.Fatalf("want ErrBusy, got %v", err)
	}
	if !e.windowExists(win) {
		t.Fatal("window killed despite busy")
	}
	if items, _ := e.q.Load(); len(items) != 0 {
		t.Fatalf("queue not empty: %+v", items)
	}
}

func TestShelveBusyForce(t *testing.T) {
	e := newTestEnv(t)
	win, _ := e.window("busy-one", "busy", 0, 0)
	if _, err := e.shelver().ShelveWindow(win, true); err != nil {
		t.Fatal(err)
	}
	if e.windowExists(win) {
		t.Fatal("window still exists")
	}
}

func TestShelveNoClaude(t *testing.T) {
	e := newTestEnv(t)
	win, _ := e.window("plain", "idle", 1)
	_, err := e.shelver().ShelveWindow(win, false)
	if !errors.Is(err, ErrNoClaude) {
		t.Fatalf("want ErrNoClaude, got %v", err)
	}
	if !e.windowExists(win) {
		t.Fatal("plain window was killed")
	}
}

func TestShelveTwoClaudePanes(t *testing.T) {
	e := newTestEnv(t)
	win, ids := e.window("pair", "idle", 1, 0, 1)
	entry, err := e.shelver().ShelveWindow(win, false)
	if err != nil {
		t.Fatal(err)
	}
	if entry.Panes[0].Claude.SessionID != ids[0] || entry.Panes[1].Claude.SessionID != ids[1] {
		t.Fatalf("panes = %+v", entry.Panes)
	}
}

func TestShelveSession(t *testing.T) {
	e := newTestEnv(t)
	w1, _ := e.window("one", "idle", 0, 0)
	w2, _ := e.window("two", "idle", 1, 1)
	plain, _ := e.window("plain", "idle", 0)
	entries, err := e.shelver().ShelveSession(w1, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 || e.windowExists(w1) || e.windowExists(w2) || !e.windowExists(plain) {
		t.Fatalf("entries=%d w1=%v w2=%v plain=%v", len(entries), e.windowExists(w1), e.windowExists(w2), e.windowExists(plain))
	}
}

func TestShelveSessionBusyChecksAllFirst(t *testing.T) {
	e := newTestEnv(t)
	w1, _ := e.window("one", "idle", 0, 0)
	w2, _ := e.window("two", "busy", 0, 0)
	_, err := e.shelver().ShelveSession(w1, false)
	var be *BusyError
	if !errors.As(err, &be) || len(be.Windows) != 1 || be.Windows[0] != "two" {
		t.Fatalf("want BusyError for two, got %v", err)
	}
	if !e.windowExists(w1) || !e.windowExists(w2) {
		t.Fatal("windows shelved despite busy")
	}
}
