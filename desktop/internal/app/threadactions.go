package app

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/fcode/desktop/internal/state"
)

// archivedForm is the Settings list of archived threads, fetched when
// Settings opens.
type archivedForm struct {
	loaded bool
	err    string
	byEnv  map[string]*state.ArchivedShell
}

type renameForm struct {
	open      bool
	envID     string
	threadID  string
	text      string
	startedAs string // the title the field opened with; saving it is a no-op
	err       string
	busy      bool
	focus     ui.Handle
}

func (a *App) renameThread(e *Env, threadID, title string, done func(error)) {
	a.command(e, map[string]any{
		"type": "thread.metadata.update", "threadId": threadID, "title": title,
	}, "", done)
}

func (a *App) setPinned(e *Env, threadID string, pinned bool) {
	cmd := map[string]any{"type": "thread.unpin", "threadId": threadID}
	if pinned {
		cmd["type"] = "thread.pin"
	}
	a.command(e, cmd, "", func(err error) {
		if err != nil {
			a.toast = "Couldn't " + verb(pinned, "pin", "unpin") + ": " + friendly(err)
		}
	})
}

func (a *App) setArchived(e *Env, threadID string, archived bool, done func(error)) {
	cmd := map[string]any{"type": "thread.unarchive", "threadId": threadID}
	if archived {
		cmd["type"] = "thread.archive"
	}
	a.command(e, cmd, "", func(err error) {
		if err != nil {
			a.toast = "Couldn't " + verb(archived, "archive", "unarchive") + ": " + friendly(err)
		}
		if done != nil {
			done(err)
		}
	})
}

func verb(on bool, a, b string) string {
	if on {
		return a
	}
	return b
}

// openRename starts the rename modal of one thread.
func (a *App) openRename(e *Env, th state.ThreadSummary) {
	a.rename = renameForm{open: true, envID: e.ID(), threadID: th.ID, text: th.Title, startedAs: th.Title}
	a.rename.focus.SelectAll() // typing replaces the title
}

// threadMenu fills the menu of a thread row or of the header's ⋯ button.
// Callers hold e.mu while drawing; the handlers only capture IDs.
func (a *App) threadMenu(m *ui.Menu, e *Env, th state.ThreadSummary) {
	id, pinned, running := th.ID, th.PinnedAt != nil, th.ActiveRunID != nil
	label := "Archive"
	if running {
		label = "Archive (stop the turn first)"
	}
	if m.Item("Rename…").Chosen() {
		a.openRename(e, th)
	}
	if pinned {
		if m.Item("Unpin").Chosen() {
			a.setPinned(e, id, false)
		}
	} else if m.Item("Pin").Chosen() {
		a.setPinned(e, id, true)
	}
	m.Separator()
	if m.Item("Show changes panel").Chosen() {
		a.toggleChangesPanel(e, a.threadCwd(e, th.ProjectID))
	}
	m.Separator()
	if m.Item(label).Disabled(running).Chosen() {
		a.setArchived(e, id, true, nil)
	}
}

// renameModal draws the rename dialog; nil while closed.
func (a *App) renameModal(c *ui.Context) {
	if !a.rename.open {
		return
	}
	f, t := &a.rename, c.Theme()
	open := &f.open
	ui.Modal(c, open, func() {
		ui.Text(c, "Rename thread").FontSize(16).FontWeight(600)
		submit := ui.TextInput(c.Key("rename-title"), &f.text).Label("Title").Bind(&f.focus).Disabled(f.busy).Submitted()
		if f.err != "" {
			ui.Text(c, f.err).Wrap().TextColor(t.Danger)
		}
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			if ui.PrimaryButton(c, "Rename").Disabled(f.busy).Clicked() {
				submit = true
			}
			if ui.Button(c, "Cancel").Disabled(f.busy).Clicked() {
				f.open = false
			}
			if f.busy {
				ui.Spinner(c)
			}
		})
		if submit && !f.busy {
			a.saveRename()
		}
	})
}

func (a *App) saveRename() {
	f := &a.rename
	title := strings.TrimSpace(f.text)
	if title == "" || title == f.startedAs {
		f.open = false
		return
	}
	e := a.env(f.envID)
	if e == nil {
		f.open = false
		return
	}
	f.busy, f.err = true, ""
	threadID := f.threadID
	a.renameThread(e, threadID, title, func(err error) {
		if err != nil {
			f.busy = false
			f.err = "Not renamed: " + friendly(err)
			return
		}
		f.open, f.busy = false, false
	})
}

// refreshArchived fetches the archived threads of every server, for the
// Settings list.
func (a *App) refreshArchived() {
	for _, e := range slices.Clone(a.envs) {
		archived := e
		later(a, func(ctx context.Context) (json.RawMessage, error) {
			return archived.backend.Call(ctx, state.ArchivedShellRPC, map[string]any{})
		}, func(raw json.RawMessage, err error) {
			f := &a.archived
			f.loaded = true
			delete(f.byEnv, archived.ID())
			if err != nil {
				f.err = archived.ID() + ": " + friendly(err)
				return
			}
			var s state.ArchivedShell
			if err := json.Unmarshal(raw, &s); err != nil {
				f.err = archived.ID() + ": " + err.Error()
				return
			}
			f.byEnv[archived.ID()], f.err = &s, ""
		})
	}
}

func (a *App) unarchive(e *Env, threadID string) {
	a.setArchived(e, threadID, false, func(err error) {
		if err != nil {
			return
		}
		// The row goes at once; the thread returns through the shell stream.
		if s := a.archived.byEnv[e.ID()]; s != nil {
			s.Threads = slices.DeleteFunc(s.Threads, func(t state.ArchivedThread) bool { return t.ID == threadID })
		}
	})
}
