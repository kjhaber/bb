# bb — back burner

Shelve idle Claude Code tmux windows into a queue, browse them with Claude's own
recap of where each session left off, and restore them when it's time to pick
the work back up.

## The problem

Running many Claude Code sessions at once — one tmux window each — is powerful,
but every open window competes for attention. Some of that work isn't urgent:
it's waiting on you, or on something else, and can sit for a day. `bb` takes
those windows off the tmux server entirely and keeps just enough to bring them
back: the window's session, index, name, layout, each pane's working
directory, and the Claude session id (plus Claude's recap) for each Claude pane.

## How it works

- **Shelve** saves the window to `~/.local/share/bb/queue/<id>.json`, then
  closes it. Claude's conversation lives in its transcript, so nothing is lost;
  `bb` refuses (or asks, in the TUI) when Claude is mid-turn.
- **Restore** recreates the window in its original session (creating the
  session if needed, using the original index when free), splits it to the
  same panes and layout, and types `claude --resume <id>` into each Claude
  pane's shell. Other panes come back as a shell in their old directory;
  servers and editors are not restarted.
- The **recap** is the "while you were away" summary Claude writes after a
  period of inactivity. If you've talked to Claude since that summary, `bb`
  shows Claude's last reply instead.

## Install

```sh
brew install kjhaber/tap/bb
```

**tmux binding** (add to `~/.tmux.conf`):

```
bind-key B display-popup -E -w '80%' -h '80%' 'bb tui'
```

Inside the popup, bb asks tmux for the client's current window, which is the
window under the popup. (`display-popup` does not expand formats such as
`#{window_id}` in its command, so the window can't be passed in.)

### Build from source

```sh
git clone https://github.com/kjhaber/bb && cd bb
make all              # fmt, lint, test, build → build/bb
make install          # copies build/bb to ~/.local/bin/bb
```

Requires Go 1.26+ and tmux 3.2+.

tmux 3.6 and earlier rewrite `.` and `:` in session names to `_`, while 3.7+
keeps them. A window shelved from a dotted session under tmux 3.7+ may not
restore into that session under an older tmux.

## Usage

### TUI keys

| Key | Action |
|---|---|
| `b` | Shelve the window the popup was opened from |
| `B` | Shelve every window in that session that has a Claude pane (asks first; may close the session) |
| `r` / Enter | Restore the selected entry and switch to it |
| `D` | Delete the selected entry (asks first) |
| `j`/`k`, arrows | Move the selection |
| `q` / Esc | Close |

### CLI

```
bb [tui] [--window ID]                    open the TUI (default)
bb shelve [--window ID] [--all] [--force] shelve the current (or given) window
bb list                                   list shelved windows, newest first
bb restore <id>                           restore one entry
bb --version
```

### Environment

| Variable | Default | Purpose |
|---|---|---|
| `BB_DATA_DIR` | `~/.local/share/bb` | Where the `queue/` directory lives |
| `BB_CLAUDE_CMD` | `claude` | Command typed before `--resume <id>` on restore |
| `BB_TMUX_SOCKET` | (default server) | tmux socket name (`-L`), mainly for tests |
| `CLAUDE_CONFIG_DIR` | `~/.claude` | Where Claude Code keeps `sessions/` and `projects/` |

## Limitations

- Only Claude Code sessions are resumed; other panes get a fresh shell.
- A window with no live Claude session can't be shelved.
- `bb` reads Claude Code's internal session files, whose format may change. If
  the recap can't be read it's left blank; shelving still works.

## Manual smoke test

Automated tests cover shelve/restore against a real (isolated) tmux server with
a fake `claude`. Before a release, also check by hand:

1. `prefix B` opens the popup over a Claude window.
2. `b` closes that window; it appears at the top of the list with a recap.
3. `r` restores it, the popup closes, you land in the window, and Claude resumes
   the conversation.
4. `B` asks for confirmation, then shelves every Claude window in the session.
5. `D` asks for confirmation and removes an entry.

## License

MIT
