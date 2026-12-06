package main

import (
	"errors"
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// Actions is what the TUI needs from the core.
type Actions interface {
	Load() ([]Item, error)
	ShelveWindow(windowID string, force bool) error
	ShelveSession(windowID string, force bool) (int, error)
	Restore(id string) (RestoreResult, error)
	Delete(id string) error
}

type mode int

const (
	modeList mode = iota
	modeConfirmDelete
	modeConfirmAll
	modeConfirmBusyOne
	modeConfirmBusyAll
)

// Model is the Bubble Tea model for the back-burner list.
type Model struct {
	a        Actions
	origin   string
	items    []Item
	cursor   int
	mode     mode
	prompt   string
	status   string
	restored string
	width    int
	height   int
}

// NewModel loads the queue and returns the initial model. originWindow is the
// window the popup was opened over ("" if unknown).
func NewModel(a Actions, originWindow string) Model {
	m := Model{a: a, origin: originWindow, width: 100, height: 24}
	m.reload()
	return m
}

// RestoredWindow is the window restored before quitting, or "".
func (m Model) RestoredWindow() string { return m.restored }

func (m *Model) reload() {
	items, err := m.a.Load()
	if err != nil {
		m.status = "error: " + err.Error()
	}
	m.items = items
	if m.cursor >= len(m.items) {
		m.cursor = max(len(m.items)-1, 0)
	}
}

func (m Model) selected() (Item, bool) {
	if m.cursor < len(m.items) {
		return m.items[m.cursor], true
	}
	return Item{}, false
}

// Init implements tea.Model.
func (m Model) Init() tea.Cmd { return nil }

// Update implements tea.Model.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
	case tea.KeyMsg:
		if m.mode != modeList {
			return m.confirm(msg.String())
		}
		return m.listKey(msg.String())
	}
	return m, nil
}

func (m Model) ask(md mode, prompt string) (tea.Model, tea.Cmd) {
	m.mode, m.prompt = md, prompt
	return m, nil
}

func (m Model) listKey(k string) (tea.Model, tea.Cmd) {
	m.status = ""
	switch k {
	case "q", "esc", "ctrl+c":
		return m, tea.Quit
	case "j", "down":
		if m.cursor < len(m.items)-1 {
			m.cursor++
		}
	case "k", "up":
		if m.cursor > 0 {
			m.cursor--
		}
	case "b":
		if m.origin == "" {
			m.status = "no origin window (open bb via the tmux binding, or pass --window)"
			return m, nil
		}
		return m.shelveOne(false)
	case "B":
		if m.origin == "" {
			m.status = "no origin window (open bb via the tmux binding, or pass --window)"
			return m, nil
		}
		return m.ask(modeConfirmAll, "Shelve all Claude windows in this session? It may close the session. (y/n)")
	case "r", "enter":
		return m.restore()
	case "D":
		if it, ok := m.selected(); ok {
			return m.ask(modeConfirmDelete, fmt.Sprintf("Delete %s? (y/n)", itemTitle(it)))
		}
	}
	return m, nil
}

func (m Model) confirm(k string) (tea.Model, tea.Cmd) {
	md := m.mode
	m.mode, m.prompt = modeList, ""
	if k != "y" && k != "Y" {
		m.status = "cancelled"
		return m, nil
	}
	switch md {
	case modeConfirmDelete:
		if it, ok := m.selected(); ok {
			if err := m.a.Delete(it.ID); err != nil {
				m.status = "error: " + err.Error()
			} else {
				m.status = "deleted " + itemTitle(it)
			}
			m.reload()
		}
	case modeConfirmBusyOne:
		return m.shelveOne(true)
	case modeConfirmAll:
		return m.shelveAll(false)
	case modeConfirmBusyAll:
		return m.shelveAll(true)
	}
	return m, nil
}

func (m Model) shelveOne(force bool) (tea.Model, tea.Cmd) {
	err := m.a.ShelveWindow(m.origin, force)
	if errors.Is(err, ErrBusy) {
		return m.ask(modeConfirmBusyOne, err.Error()+" — shelve anyway? (y/n)")
	}
	if err != nil {
		m.status = "error: " + err.Error()
		return m, nil
	}
	m.cursor = 0
	m.reload()
	m.status = "shelved current window"
	return m, nil
}

func (m Model) shelveAll(force bool) (tea.Model, tea.Cmd) {
	n, err := m.a.ShelveSession(m.origin, force)
	if errors.Is(err, ErrBusy) {
		return m.ask(modeConfirmBusyAll, err.Error()+" — shelve anyway? (y/n)")
	}
	if err != nil {
		m.reload()
		m.status = "error: " + err.Error()
		return m, nil
	}
	m.status = fmt.Sprintf("shelved %d windows", n)
	return m, tea.Quit
}

func (m Model) restore() (tea.Model, tea.Cmd) {
	it, ok := m.selected()
	if !ok {
		return m, nil
	}
	res, err := m.a.Restore(it.ID)
	if err != nil {
		var are *AlreadyRunningError
		if errors.As(err, &are) {
			m.status = "error: " + err.Error() + " (D deletes this entry)"
		} else {
			m.status = "error: " + err.Error()
		}
		return m, nil
	}
	m.restored = res.WindowID
	return m, tea.Quit
}

func itemTitle(it Item) string {
	if it.Entry == nil {
		return it.ID
	}
	return it.Entry.WindowName
}

var (
	styleTitle    = lipgloss.NewStyle().Bold(true)
	styleSelected = lipgloss.NewStyle().Reverse(true)
	styleDim      = lipgloss.NewStyle().Faint(true)
	styleWarn     = lipgloss.NewStyle().Foreground(lipgloss.Color("3"))
	styleBorder   = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).Padding(0, 1)
)

func ago(t time.Time) string {
	d := time.Since(t)
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh ago", int(d.Hours()))
	default:
		return fmt.Sprintf("%dd ago", int(d.Hours()/24))
	}
}

// View implements tea.Model.
func (m Model) View() string {
	footer := styleDim.Render("b shelve  B shelve all  r/⏎ restore  D delete  q quit")
	if m.prompt != "" {
		footer = styleWarn.Render(m.prompt)
	} else if m.status != "" {
		footer = m.status + "\n" + footer
	}
	// title + borders (2) + footer lines
	bodyH := max(m.height-3-lipgloss.Height(footer), 5)
	var body string
	if len(m.items) == 0 {
		body = styleDim.Render("Nothing on the back burner. Press b to shelve the current window.")
	} else {
		listW := max(m.width*2/5, 24)
		prevW := max(m.width-listW-4, 20)
		list := styleBorder.Width(listW - 2).Height(bodyH).Render(m.renderList(listW-4, bodyH))
		prev := styleBorder.Width(prevW - 2).Height(bodyH).Render(m.renderPreview(prevW-4, bodyH))
		body = lipgloss.JoinHorizontal(lipgloss.Top, list, prev)
	}
	return styleTitle.Render("bb — back burner") + "\n" + body + "\n" + footer
}

func truncate(s string, w int) string {
	r := []rune(s)
	if len(r) <= w {
		return s
	}
	return string(r[:max(w-1, 0)]) + "…"
}

func (m Model) renderList(w, h int) string {
	var b strings.Builder
	start := max(m.cursor-h+1, 0)
	for i := start; i < len(m.items) && i < start+h; i++ {
		it := m.items[i]
		var line string
		if it.Entry == nil {
			line = "⚠ unreadable: " + it.ID
		} else {
			e := it.Entry
			line = fmt.Sprintf("%s  %s:%d  %s", e.WindowName, e.Session, e.WindowIndex, ago(e.ShelvedAt))
		}
		line = truncate(line, w)
		if i == m.cursor {
			line = styleSelected.Render(line)
		}
		b.WriteString(line + "\n")
	}
	return strings.TrimRight(b.String(), "\n")
}

func (m Model) renderPreview(w, h int) string {
	return clipLines(m.preview(w), h)
}

// clipLines keeps at most h lines of s.
func clipLines(s string, h int) string {
	lines := strings.Split(s, "\n")
	if len(lines) > h {
		lines = lines[:h]
	}
	return strings.Join(lines, "\n")
}

func (m Model) preview(w int) string {
	it, ok := m.selected()
	if !ok {
		return ""
	}
	if it.Entry == nil {
		return styleWarn.Render("unreadable entry "+it.ID) + "\n\n" + it.Err.Error() + "\n\nPress D to delete it."
	}
	e := it.Entry
	var b strings.Builder
	b.WriteString(styleTitle.Render(e.WindowName) + "\n")
	b.WriteString(styleDim.Render(fmt.Sprintf("%s:%d · shelved %s", e.Session, e.WindowIndex, e.ShelvedAt.Local().Format("2006-01-02 15:04"))) + "\n")
	wrap := lipgloss.NewStyle().Width(w)
	for _, p := range e.Panes {
		b.WriteString("\n")
		if p.Claude != nil {
			b.WriteString(styleTitle.Render("◆ claude "+p.Claude.Name) + "\n")
			b.WriteString(styleDim.Render(truncate(p.Cwd, w)) + "\n")
			summary := p.Claude.Summary
			if summary == "" {
				summary = styleDim.Render("(no recap)")
			}
			b.WriteString(wrap.Render(summary) + "\n")
		} else {
			b.WriteString(truncate("· "+p.Command+"  "+p.Cwd, w) + "\n")
		}
	}
	return strings.TrimRight(b.String(), "\n")
}
