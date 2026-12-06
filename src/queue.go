package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// ClaudeRef identifies the Claude Code session that was running in a pane.
type ClaudeRef struct {
	SessionID string `json:"sessionId"`
	Name      string `json:"name"`
	Summary   string `json:"summary"`
}

// PaneEntry records one pane of a shelved window.
type PaneEntry struct {
	Index   int        `json:"index"`
	Cwd     string     `json:"cwd"`
	Command string     `json:"command"`
	Claude  *ClaudeRef `json:"claude"`
}

// Entry is one shelved tmux window.
type Entry struct {
	ID          string      `json:"id"`
	ShelvedAt   time.Time   `json:"shelvedAt"`
	Session     string      `json:"session"`
	WindowIndex int         `json:"windowIndex"`
	WindowName  string      `json:"windowName"`
	Layout      string      `json:"layout"`
	Panes       []PaneEntry `json:"panes"`
}

// Item is a queue file as loaded: either a parsed Entry or the error reading it.
type Item struct {
	ID    string
	Entry *Entry
	Err   error
}

// Queue stores one JSON file per entry in Dir.
type Queue struct {
	Dir string
}

// DefaultDataDir returns $BB_DATA_DIR, or ~/.local/share/bb.
func DefaultDataDir() string {
	if d := os.Getenv("BB_DATA_DIR"); d != "" {
		return d
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".local", "share", "bb")
}

// NewQueue returns the queue stored under dataDir/queue.
func NewQueue(dataDir string) Queue {
	return Queue{Dir: filepath.Join(dataDir, "queue")}
}

// NewEntryID builds an entry id from the shelve time and window name.
func NewEntryID(t time.Time, windowName string) string {
	return fmt.Sprintf("%d-%s", t.UnixNano(), slugify(windowName))
}

// slugify reduces s to lowercase ASCII letters/digits joined by single dashes.
func slugify(s string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(s) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			if dash && b.Len() > 0 {
				b.WriteByte('-')
			}
			dash = false
			b.WriteRune(r)
		} else {
			dash = true
		}
	}
	out := b.String()
	if len(out) > 40 {
		out = strings.TrimRight(out[:40], "-")
	}
	if out == "" {
		return "window"
	}
	return out
}

func (q Queue) path(id string) string {
	return filepath.Join(q.Dir, id+".json")
}

// Save writes e atomically to <Dir>/<e.ID>.json.
func (q Queue) Save(e Entry) error {
	if err := os.MkdirAll(q.Dir, 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(e, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(q.Dir, ".tmp-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	if _, err := tmp.Write(append(data, '\n')); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), q.path(e.ID))
}

// Load returns all entries, newest first; unreadable files are listed last.
func (q Queue) Load() ([]Item, error) {
	files, err := os.ReadDir(q.Dir)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var items []Item
	for _, f := range files {
		name := f.Name()
		if f.IsDir() || !strings.HasSuffix(name, ".json") || strings.HasPrefix(name, ".") {
			continue
		}
		id := strings.TrimSuffix(name, ".json")
		e, err := q.Get(id)
		if err != nil {
			items = append(items, Item{ID: id, Err: err})
			continue
		}
		items = append(items, Item{ID: id, Entry: &e})
	}
	sort.SliceStable(items, func(i, j int) bool {
		a, b := items[i], items[j]
		if (a.Err == nil) != (b.Err == nil) {
			return a.Err == nil
		}
		if a.Err != nil {
			return a.ID < b.ID
		}
		return a.Entry.ShelvedAt.After(b.Entry.ShelvedAt)
	})
	return items, nil
}

// Get reads one entry by id.
func (q Queue) Get(id string) (Entry, error) {
	var e Entry
	data, err := os.ReadFile(q.path(id))
	if err != nil {
		return e, err
	}
	if err := json.Unmarshal(data, &e); err != nil {
		return e, fmt.Errorf("parse %s: %w", id, err)
	}
	return e, nil
}

// Delete removes one entry by id.
func (q Queue) Delete(id string) error {
	return os.Remove(q.path(id))
}
