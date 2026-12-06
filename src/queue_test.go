package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func sampleEntry(t time.Time, name string) Entry {
	return Entry{
		ID:          NewEntryID(t, name),
		ShelvedAt:   t,
		Session:     "proj",
		WindowIndex: 3,
		WindowName:  name,
		Layout:      "a1b2,200x50,0,0,1",
		Panes: []PaneEntry{
			{Index: 0, Cwd: "/tmp/x", Command: "claude", Claude: &ClaudeRef{SessionID: "abc", Name: name, Summary: "doing things"}},
			{Index: 1, Cwd: "/tmp/x", Command: "nvim"},
		},
	}
}

func TestSaveLoadRoundTrip(t *testing.T) {
	q := NewQueue(t.TempDir())
	e := sampleEntry(time.Date(2026, 12, 5, 20, 31, 0, 0, time.UTC), "bb-25")
	if err := q.Save(e); err != nil {
		t.Fatal(err)
	}
	items, err := q.Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].Err != nil {
		t.Fatalf("items = %+v", items)
	}
	got := items[0].Entry
	if got.ID != e.ID || got.WindowName != "bb-25" || len(got.Panes) != 2 ||
		got.Panes[0].Claude == nil || got.Panes[0].Claude.Summary != "doing things" ||
		got.Panes[1].Claude != nil || !got.ShelvedAt.Equal(e.ShelvedAt) {
		t.Fatalf("round trip mismatch: %+v", got)
	}
	one, err := q.Get(e.ID)
	if err != nil || one.ID != e.ID {
		t.Fatalf("Get = %+v, %v", one, err)
	}
}

func TestLoadNewestFirst(t *testing.T) {
	q := NewQueue(t.TempDir())
	base := time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC)
	for i, name := range []string{"old", "newest", "mid"} {
		offset := map[int]time.Duration{0: 0, 1: 2 * time.Hour, 2: time.Hour}[i]
		if err := q.Save(sampleEntry(base.Add(offset), name)); err != nil {
			t.Fatal(err)
		}
	}
	items, err := q.Load()
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, it := range items {
		names = append(names, it.Entry.WindowName)
	}
	if strings.Join(names, ",") != "newest,mid,old" {
		t.Fatalf("order = %v", names)
	}
}

func TestLoadUnreadableListed(t *testing.T) {
	q := NewQueue(t.TempDir())
	if err := q.Save(sampleEntry(time.Now(), "good")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(q.Dir, "999-broken.json"), []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	items, err := q.Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 || items[0].Err != nil || items[1].Err == nil || items[1].ID != "999-broken" {
		t.Fatalf("items = %+v", items)
	}
	if err := q.Delete("999-broken"); err != nil {
		t.Fatal(err)
	}
	items, _ = q.Load()
	if len(items) != 1 {
		t.Fatalf("after delete: %+v", items)
	}
}

func TestLoadMissingDir(t *testing.T) {
	q := NewQueue(filepath.Join(t.TempDir(), "nope"))
	items, err := q.Load()
	if err != nil || len(items) != 0 {
		t.Fatalf("items=%v err=%v", items, err)
	}
}

func TestSaveLeavesNoTempFiles(t *testing.T) {
	q := NewQueue(t.TempDir())
	e := sampleEntry(time.Now(), "w")
	if err := q.Save(e); err != nil {
		t.Fatal(err)
	}
	files, _ := os.ReadDir(q.Dir)
	if len(files) != 1 || files[0].Name() != e.ID+".json" {
		t.Fatalf("files = %v", files)
	}
}

func TestDeleteMissing(t *testing.T) {
	q := NewQueue(t.TempDir())
	if err := q.Delete("nope"); err == nil {
		t.Fatal("want error deleting missing entry")
	}
}

func TestSlugify(t *testing.T) {
	cases := map[string]string{
		"bb-25":                  "bb-25",
		"my win: 'x' ✓":          "my-win-x",
		"":                       "window",
		"✓✓":                     "window",
		strings.Repeat("a", 100): strings.Repeat("a", 40),
		"Hello__World":           "hello-world",
	}
	for in, want := range cases {
		if got := slugify(in); got != want {
			t.Errorf("slugify(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestNewEntryID(t *testing.T) {
	ts := time.Unix(0, 1796531534000000000)
	if got := NewEntryID(ts, "bb-25"); got != "1796531534000000000-bb-25" {
		t.Fatalf("got %q", got)
	}
}

func TestDefaultDataDir(t *testing.T) {
	t.Setenv("BB_DATA_DIR", "/custom/bb")
	if got := DefaultDataDir(); got != "/custom/bb" {
		t.Fatalf("got %q", got)
	}
	t.Setenv("BB_DATA_DIR", "")
	home, _ := os.UserHomeDir()
	if got := DefaultDataDir(); got != filepath.Join(home, ".local", "share", "bb") {
		t.Fatalf("got %q", got)
	}
}
