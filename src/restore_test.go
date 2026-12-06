package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestChooseIndex(t *testing.T) {
	if idx, free := chooseIndex(3, []int{0, 1, 2}); idx != 3 || !free {
		t.Fatalf("free index: %d %v", idx, free)
	}
	if _, free := chooseIndex(1, []int{0, 1, 2}); free {
		t.Fatal("taken index reported free")
	}
}

func TestResumeCommand(t *testing.T) {
	if got := resumeCommand("claude", "abc-123"); got != "claude --resume 'abc-123'" {
		t.Fatalf("got %q", got)
	}
	if got := resumeCommand("claude", "a'b"); got != `claude --resume 'a'\''b'` {
		t.Fatalf("got %q", got)
	}
}

// fakeClaude writes a script that appends its args to a log; returns script and log paths.
func fakeClaude(t *testing.T) (string, string) {
	t.Helper()
	dir := t.TempDir()
	log := filepath.Join(dir, "calls.log")
	script := filepath.Join(dir, "fakeclaude")
	body := "#!/bin/sh\necho \"$*\" >> '" + log + "'\n"
	if err := os.WriteFile(script, []byte(body), 0o700); err != nil {
		t.Fatal(err)
	}
	return script, log
}

func waitForFile(t *testing.T, path, want string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		data, _ := os.ReadFile(path)
		if strings.Contains(string(data), want) {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s never contained %q; got %q", path, want, data)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func (e *testEnv) restorer(claudeCmd string) Restorer {
	return Restorer{Tmux: e.tm, Claude: e.cf.claude(), Queue: e.q, ClaudeCmd: claudeCmd, Home: e.t.TempDir()}
}

// manualEntry saves an entry with one Claude pane and one shell pane in dir.
func (e *testEnv) manualEntry(session string, index int, name, dir, layout string) Entry {
	e.t.Helper()
	en := Entry{
		ID: NewEntryID(time.Now(), name), ShelvedAt: time.Now(), Session: session,
		WindowIndex: index, WindowName: name, Layout: layout,
		Panes: []PaneEntry{
			{Index: 0, Cwd: dir, Command: "claude", Claude: &ClaudeRef{SessionID: "manual-1", Name: name}},
			{Index: 1, Cwd: dir, Command: "zsh"},
		},
	}
	if err := e.q.Save(en); err != nil {
		e.t.Fatal(err)
	}
	return en
}

func TestRestoreRoundTrip(t *testing.T) {
	e := newTestEnv(t)
	win, ids := e.window("bb-25", "idle", 1, 0)
	before, _ := e.tm.DescribeWindow(win)
	entry, err := e.shelver().ShelveWindow(win, false)
	if err != nil {
		t.Fatal(err)
	}
	e.endClaude(ids...)
	script, log := fakeClaude(t)

	res, err := e.restorer(script).Restore(entry.ID)
	if err != nil {
		t.Fatal(err)
	}
	info, err := e.tm.DescribeWindow(res.WindowID)
	if err != nil {
		t.Fatal(err)
	}
	if info.Index != before.Index || info.Name != "bb-25" || len(info.Panes) != 2 || info.Session != "base" {
		t.Fatalf("restored = %+v", info)
	}
	if info.Panes[0].Cwd != before.Panes[0].Cwd || info.Panes[1].Cwd != before.Panes[1].Cwd {
		t.Fatalf("cwds = %+v", info.Panes)
	}
	waitForFile(t, log, "--resume "+ids[0])
	if _, err := e.q.Get(entry.ID); err == nil {
		t.Fatal("entry not deleted")
	}
	if len(res.Warnings) != 0 {
		t.Fatalf("warnings: %v", res.Warnings)
	}
}

func TestRestoreRecreatesSession(t *testing.T) {
	e := newTestEnv(t)
	en := e.manualEntry("my.proj", 4, "w", t.TempDir(), "tiled")
	script, log := fakeClaude(t)
	res, err := e.restorer(script).Restore(en.ID)
	if err != nil {
		t.Fatal(err)
	}
	info, _ := e.tm.DescribeWindow(res.WindowID)
	if info.Session != "my.proj" || info.Index != 4 || len(info.Panes) != 2 {
		t.Fatalf("info = %+v", info)
	}
	waitForFile(t, log, "--resume manual-1")
}

func TestRestoreIndexTaken(t *testing.T) {
	e := newTestEnv(t)
	en := e.manualEntry("base", 0, "w", t.TempDir(), "tiled") // base:0 exists
	script, _ := fakeClaude(t)
	res, err := e.restorer(script).Restore(en.ID)
	if err != nil {
		t.Fatal(err)
	}
	info, _ := e.tm.DescribeWindow(res.WindowID)
	if info.Index == 0 || info.Session != "base" {
		t.Fatalf("info = %+v", info)
	}
}

func TestRestoreAlreadyRunning(t *testing.T) {
	e := newTestEnv(t)
	_, ids := e.window("live", "idle", 0, 0)
	en := e.manualEntry("base", 7, "w", t.TempDir(), "tiled")
	en.Panes[0].Claude.SessionID = ids[0]
	if err := e.q.Save(en); err != nil {
		t.Fatal(err)
	}
	before, _ := e.tm.SessionWindowIDs("base")
	_, err := e.restorer("true").Restore(en.ID)
	var are *AlreadyRunningError
	if !errors.As(err, &are) || are.SessionID != ids[0] || !strings.HasPrefix(are.Where, "base:@") {
		t.Fatalf("want AlreadyRunningError, got %v", err)
	}
	after, _ := e.tm.SessionWindowIDs("base")
	if len(after) != len(before) {
		t.Fatal("tmux changed")
	}
	if _, err := e.q.Get(en.ID); err != nil {
		t.Fatal("entry removed")
	}
}

func TestRestoreMissingClaudeCwd(t *testing.T) {
	e := newTestEnv(t)
	en := e.manualEntry("base", 7, "w", "/nonexistent/bb/dir", "tiled")
	before, _ := e.tm.SessionWindowIDs("base")
	if _, err := e.restorer("true").Restore(en.ID); err == nil || !strings.Contains(err.Error(), "/nonexistent/bb/dir") {
		t.Fatalf("want missing dir error, got %v", err)
	}
	after, _ := e.tm.SessionWindowIDs("base")
	if len(after) != len(before) {
		t.Fatal("tmux changed")
	}
	if _, err := e.q.Get(en.ID); err != nil {
		t.Fatal("entry removed")
	}
}

func TestRestoreMissingShellCwd(t *testing.T) {
	e := newTestEnv(t)
	en := e.manualEntry("base", 7, "w", t.TempDir(), "tiled")
	en.Panes[1].Cwd = "/nonexistent/bb/shell"
	if err := e.q.Save(en); err != nil {
		t.Fatal(err)
	}
	r := e.restorer("true")
	res, err := r.Restore(en.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Warnings) != 1 || !strings.Contains(res.Warnings[0], "/nonexistent/bb/shell") {
		t.Fatalf("warnings = %v", res.Warnings)
	}
	info, _ := e.tm.DescribeWindow(res.WindowID)
	home, _ := filepath.EvalSymlinks(r.Home)
	if info.Panes[1].Cwd != home {
		t.Fatalf("pane 1 cwd %q, want %q", info.Panes[1].Cwd, home)
	}
}

func TestRestoreBadLayout(t *testing.T) {
	e := newTestEnv(t)
	en := e.manualEntry("base", 7, "w", t.TempDir(), "garbage-layout")
	res, err := e.restorer("true").Restore(en.ID)
	if err != nil {
		t.Fatal(err)
	}
	if info, _ := e.tm.DescribeWindow(res.WindowID); len(info.Panes) != 2 {
		t.Fatalf("info = %+v", info)
	}
}

type failingSplitTmux struct{ Tmux }

func (failingSplitTmux) SplitWindow(string, string) (string, error) {
	return "", errors.New("injected split failure")
}

func TestRestoreFailureCleansUp(t *testing.T) {
	e := newTestEnv(t)
	en := e.manualEntry("base", 7, "w", t.TempDir(), "tiled")
	before, _ := e.tm.SessionWindowIDs("base")
	r := e.restorer("true")
	r.Tmux = failingSplitTmux{e.tm}
	if _, err := r.Restore(en.ID); err == nil || !strings.Contains(err.Error(), "injected") {
		t.Fatalf("want injected error, got %v", err)
	}
	after, _ := e.tm.SessionWindowIDs("base")
	if len(after) != len(before) {
		t.Fatalf("windows before %v after %v", before, after)
	}
	if _, err := e.q.Get(en.ID); err != nil {
		t.Fatal("entry removed")
	}
}

func TestRestoreSpecialNames(t *testing.T) {
	e := newTestEnv(t)
	dir := filepath.Join(t.TempDir(), "dir with space")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	en := e.manualEntry("base", 7, "my win: 'x' ✓", dir, "tiled")
	script, log := fakeClaude(t)
	res, err := e.restorer(script).Restore(en.ID)
	if err != nil {
		t.Fatal(err)
	}
	info, _ := e.tm.DescribeWindow(res.WindowID)
	realDir, _ := filepath.EvalSymlinks(dir)
	if info.Name != "my win: 'x' ✓" || info.Panes[0].Cwd != realDir {
		t.Fatalf("info = %+v", info)
	}
	waitForFile(t, log, "--resume manual-1")
}

func TestRestorePaneOrder(t *testing.T) {
	e := newTestEnv(t)
	dirs := []string{t.TempDir(), t.TempDir(), t.TempDir()}
	en := e.manualEntry("base", 7, "w", dirs[0], "tiled")
	en.Panes = append(en.Panes, PaneEntry{Index: 2, Cwd: dirs[2], Command: "zsh"})
	en.Panes[1].Cwd = dirs[1]
	if err := e.q.Save(en); err != nil {
		t.Fatal(err)
	}
	res, err := e.restorer("true").Restore(en.ID)
	if err != nil {
		t.Fatal(err)
	}
	info, _ := e.tm.DescribeWindow(res.WindowID)
	for i, d := range dirs {
		real, _ := filepath.EvalSymlinks(d)
		if info.Panes[i].Cwd != real {
			t.Fatalf("pane %d cwd %q, want %q", i, info.Panes[i].Cwd, real)
		}
	}
}

// TestRestoreWithLoginShell restores into the user's interactive zsh, whose
// startup can swallow keys typed before its prompt is ready.
func TestRestoreWithLoginShell(t *testing.T) {
	if _, err := os.Stat("/bin/zsh"); err != nil {
		t.Skip("zsh not installed")
	}
	e := newTestEnv(t)
	e.tm = newTestTmuxShell(t, "/bin/zsh")
	for i := range 2 {
		en := e.manualEntry("base", 10+i, "w", t.TempDir(), "tiled")
		en.Panes[0].Claude.SessionID = "zsh-" + string(rune('a'+i))
		if err := e.q.Save(en); err != nil {
			t.Fatal(err)
		}
		script, log := fakeClaude(t)
		if _, err := e.restorer(script).Restore(en.ID); err != nil {
			t.Fatal(err)
		}
		waitForFile(t, log, "--resume "+en.Panes[0].Claude.SessionID)
	}
}

func TestRestoreManyPanes(t *testing.T) {
	e := newTestEnv(t)
	en := e.manualEntry("fresh", 0, "many", t.TempDir(), "tiled")
	for i := 2; i < 8; i++ {
		en.Panes = append(en.Panes, PaneEntry{Index: i, Cwd: en.Panes[0].Cwd, Command: "zsh"})
	}
	if err := e.q.Save(en); err != nil {
		t.Fatal(err)
	}
	res, err := e.restorer("true").Restore(en.ID)
	if err != nil {
		t.Fatal(err)
	}
	if info, _ := e.tm.DescribeWindow(res.WindowID); len(info.Panes) != 8 {
		t.Fatalf("panes = %d", len(info.Panes))
	}
}

func TestRestoreDashName(t *testing.T) {
	e := newTestEnv(t)
	en := e.manualEntry("base", 7, "-wip", t.TempDir(), "tiled")
	res, err := e.restorer("true").Restore(en.ID)
	if err != nil {
		t.Fatal(err)
	}
	if info, _ := e.tm.DescribeWindow(res.WindowID); info.Name != "-wip" {
		t.Fatalf("name = %q", info.Name)
	}
}
