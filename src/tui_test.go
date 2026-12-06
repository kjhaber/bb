package main

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

type fakeActions struct {
	items       []Item
	calls       []string
	shelveErrs  []error // returned in order by ShelveWindow/ShelveSession
	restoreErr  error
	loadCount   int
	restoredWin string
}

func (f *fakeActions) Load() ([]Item, error) { f.loadCount++; return f.items, nil }

func (f *fakeActions) nextShelveErr() error {
	if len(f.shelveErrs) == 0 {
		return nil
	}
	err := f.shelveErrs[0]
	f.shelveErrs = f.shelveErrs[1:]
	return err
}

func (f *fakeActions) ShelveWindow(w string, force bool) error {
	f.calls = append(f.calls, "window:"+w+":"+boolStr(force))
	return f.nextShelveErr()
}

func (f *fakeActions) ShelveSession(w string, force bool) (int, error) {
	f.calls = append(f.calls, "session:"+w+":"+boolStr(force))
	return 2, f.nextShelveErr()
}

func (f *fakeActions) Restore(id string) (RestoreResult, error) {
	f.calls = append(f.calls, "restore:"+id)
	return RestoreResult{WindowID: f.restoredWin}, f.restoreErr
}

func (f *fakeActions) Delete(id string) error {
	f.calls = append(f.calls, "delete:"+id)
	return nil
}

func boolStr(b bool) string {
	if b {
		return "force"
	}
	return "noforce"
}

func twoItems() []Item {
	a := sampleEntry(time.Now(), "first")
	a.ID = "id-first"
	a.Panes[0].Claude.Summary = "Recap of the first window."
	b := sampleEntry(time.Now().Add(-time.Hour), "second")
	b.ID = "id-second"
	return []Item{{ID: a.ID, Entry: &a}, {ID: b.ID, Entry: &b}}
}

func key(s string) tea.KeyMsg {
	switch s {
	case "enter":
		return tea.KeyMsg{Type: tea.KeyEnter}
	case "esc":
		return tea.KeyMsg{Type: tea.KeyEsc}
	case "down":
		return tea.KeyMsg{Type: tea.KeyDown}
	}
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)}
}

func press(m Model, keys ...string) (Model, tea.Cmd) {
	var cmd tea.Cmd
	for _, k := range keys {
		var tm tea.Model
		tm, cmd = m.Update(key(k))
		m = tm.(Model)
	}
	return m, cmd
}

func isQuit(cmd tea.Cmd) bool {
	if cmd == nil {
		return false
	}
	_, ok := cmd().(tea.QuitMsg)
	return ok
}

func TestKeyB(t *testing.T) {
	f := &fakeActions{items: twoItems()}
	m := NewModel(f, "@5")
	loads := f.loadCount
	m, cmd := press(m, "b")
	if strings.Join(f.calls, ",") != "window:@5:noforce" || f.loadCount != loads+1 || isQuit(cmd) {
		t.Fatalf("calls=%v loads=%d", f.calls, f.loadCount)
	}
	if !strings.Contains(m.status, "shelved") {
		t.Fatalf("status %q", m.status)
	}
}

func TestBusyPromptThenForce(t *testing.T) {
	f := &fakeActions{items: twoItems(), shelveErrs: []error{&BusyError{Windows: []string{"w"}}}}
	m := NewModel(f, "@5")
	m, _ = press(m, "b")
	if !strings.Contains(m.View(), "busy") {
		t.Fatalf("no busy prompt:\n%s", m.View())
	}
	press(m, "y")
	if strings.Join(f.calls, ",") != "window:@5:noforce,window:@5:force" {
		t.Fatalf("calls=%v", f.calls)
	}
}

func TestBusyPromptCancel(t *testing.T) {
	f := &fakeActions{items: twoItems(), shelveErrs: []error{&BusyError{Windows: []string{"w"}}}}
	m := NewModel(f, "@5")
	m, _ = press(m, "b", "n")
	if len(f.calls) != 1 || m.mode != modeList {
		t.Fatalf("calls=%v mode=%v", f.calls, m.mode)
	}
}

func TestShelveAllConfirm(t *testing.T) {
	f := &fakeActions{items: twoItems()}
	m := NewModel(f, "@5")
	m, _ = press(m, "B")
	if len(f.calls) != 0 || !strings.Contains(m.View(), "may close") {
		t.Fatalf("calls=%v view:\n%s", f.calls, m.View())
	}
	_, cmd := press(m, "y")
	if strings.Join(f.calls, ",") != "session:@5:noforce" || !isQuit(cmd) {
		t.Fatalf("calls=%v quit=%v", f.calls, isQuit(cmd))
	}
}

func TestShelveAllBusyThenForce(t *testing.T) {
	f := &fakeActions{items: twoItems(), shelveErrs: []error{&BusyError{Windows: []string{"w"}}}}
	m := NewModel(f, "@5")
	_, cmd := press(m, "B", "y", "y")
	if strings.Join(f.calls, ",") != "session:@5:noforce,session:@5:force" || !isQuit(cmd) {
		t.Fatalf("calls=%v", f.calls)
	}
}

func TestDeleteConfirm(t *testing.T) {
	f := &fakeActions{items: twoItems()}
	m := NewModel(f, "@5")
	press(m, "down", "D", "y")
	if strings.Join(f.calls, ",") != "delete:id-second" {
		t.Fatalf("calls=%v", f.calls)
	}
}

func TestDeleteCancel(t *testing.T) {
	f := &fakeActions{items: twoItems()}
	m := NewModel(f, "@5")
	press(m, "D", "n")
	if len(f.calls) != 0 {
		t.Fatalf("calls=%v", f.calls)
	}
}

func TestRestoreQuitsWithWindow(t *testing.T) {
	f := &fakeActions{items: twoItems(), restoredWin: "@9"}
	m := NewModel(f, "@5")
	m, cmd := press(m, "enter")
	if strings.Join(f.calls, ",") != "restore:id-first" || !isQuit(cmd) || m.RestoredWindow() != "@9" {
		t.Fatalf("calls=%v quit=%v win=%q", f.calls, isQuit(cmd), m.RestoredWindow())
	}
	f2 := &fakeActions{items: twoItems(), restoredWin: "@9"}
	press(NewModel(f2, ""), "r")
	if strings.Join(f2.calls, ",") != "restore:id-first" {
		t.Fatalf("r calls=%v", f2.calls)
	}
}

func TestRestoreErrorShownInStatus(t *testing.T) {
	f := &fakeActions{items: twoItems(), restoreErr: &AlreadyRunningError{SessionID: "abc", Where: "proj:@3"}}
	m := NewModel(f, "@5")
	m, cmd := press(m, "r")
	if isQuit(cmd) || !strings.Contains(m.View(), "already running") {
		t.Fatalf("view:\n%s", m.View())
	}
}

func TestNoOriginWindow(t *testing.T) {
	f := &fakeActions{items: twoItems()}
	m := NewModel(f, "")
	m, _ = press(m, "b")
	if len(f.calls) != 0 || !strings.Contains(m.status, "no origin window") {
		t.Fatalf("calls=%v status=%q", f.calls, m.status)
	}
}

func TestQuitKeys(t *testing.T) {
	for _, k := range []string{"q", "esc"} {
		_, cmd := press(NewModel(&fakeActions{}, ""), k)
		if !isQuit(cmd) {
			t.Errorf("%s did not quit", k)
		}
	}
}

func TestViewShowsRecap(t *testing.T) {
	m := NewModel(&fakeActions{items: twoItems()}, "")
	tm, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	view := tm.(Model).View()
	for _, want := range []string{"first", "second", "Recap of the first window."} {
		if !strings.Contains(view, want) {
			t.Errorf("view missing %q:\n%s", want, view)
		}
	}
}

func TestViewEmptyAndUnreadable(t *testing.T) {
	m := NewModel(&fakeActions{}, "")
	if !strings.Contains(m.View(), "Nothing on the back burner") {
		t.Fatalf("view:\n%s", m.View())
	}
	m = NewModel(&fakeActions{items: []Item{{ID: "bad", Err: errors.New("parse fail")}}}, "")
	if !strings.Contains(m.View(), "unreadable") {
		t.Fatalf("view:\n%s", m.View())
	}
}

func manyItems(n int) []Item {
	var items []Item
	for i := range n {
		e := sampleEntry(time.Now().Add(-time.Duration(i)*time.Minute), fmt.Sprintf("win-%02d", i))
		e.Panes[0].Claude.Summary = strings.Repeat("recap line\n", 5)
		items = append(items, Item{ID: e.ID, Entry: &e})
	}
	return items
}

func TestViewFitsAndScrolls(t *testing.T) {
	m := NewModel(&fakeActions{items: manyItems(50)}, "")
	tm, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 20})
	m = tm.(Model)
	check := func(want string) {
		t.Helper()
		v := m.View()
		if h := lipgloss.Height(v); h > 20 {
			t.Fatalf("view height %d > 20", h)
		}
		if !strings.Contains(v, "bb — back burner") || !strings.Contains(v, want) {
			t.Fatalf("view missing title or %q:\n%s", want, v)
		}
	}
	check("win-00")
	for range 30 {
		m, _ = press(m, "down")
	}
	check("win-30")
}
