package app

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/fcode/desktop/internal/session"
	"github.com/fijar-lazuardy/fcode/desktop/internal/state"
)

// threadEdit is a rename in progress in the sidebar.
type threadEdit struct{ id, title string }

// threadMenu fills a sidebar thread's context menu. It runs under e.mu, so
// anything that dispatches waits in a.queued until the lock is released.
func (a *App) threadMenu(m *ui.Menu, e *Env, th state.ThreadSummary, id string) {
	do := func(typ string, extra map[string]any) {
		a.queued = append(a.queued, func() { a.threadAction(e, typ, th.ID, extra) })
	}
	if m.Item("Rename").Chosen() {
		a.rename = threadEdit{id, th.Title}
	}
	if m.Item("Regenerate Title").Chosen() {
		do("thread.metadata.update", map[string]any{"regenerateTitle": true})
	}
	m.Separator()
	if th.IsPinned() {
		if m.Item("Unpin").Chosen() {
			do("thread.unpin", nil)
		}
	} else if m.Item("Pin").Chosen() {
		do("thread.pin", nil)
	}
	if m.Item("Mark as Unread").Disabled(th.IsUnread()).Chosen() {
		do("thread.mark-unread", nil)
	}
	if th.IsSettled() {
		if m.Item("Reopen").Chosen() {
			do("thread.unsettle", map[string]any{"reason": "user"})
		}
	} else if m.Item("Settle").Chosen() {
		do("thread.settle", nil)
	}
	if th.IsSnoozed(time.Now()) {
		if m.Item("Unsnooze").Chosen() {
			do("thread.unsnooze", map[string]any{"reason": "user"})
		}
	} else {
		m.Submenu("Snooze", func(m *ui.Menu) {
			now := time.Now()
			if m.Item("For 1 Hour").Chosen() {
				do("thread.snooze", map[string]any{"snoozedUntil": isoTime(now.Add(time.Hour))})
			}
			if m.Item("Until Tomorrow").Chosen() {
				y, mo, d := now.Date()
				do("thread.snooze", map[string]any{"snoozedUntil": isoTime(time.Date(y, mo, d+1, 9, 0, 0, 0, now.Location()))})
			}
		})
	}
	if th.IsArchived() {
		if m.Item("Unarchive").Chosen() {
			do("thread.unarchive", nil)
		}
	} else if m.Item("Archive").Chosen() {
		do("thread.archive", nil)
	}
	m.Separator()
	if m.Item("Show changes panel").Chosen() {
		a.queued = append(a.queued, func() { a.toggleChangesPanel(e, a.threadCwd(e, th.ProjectID)) })
	}
	m.Separator()
	if m.Item("Delete…").Danger().Chosen() {
		a.confirmDelete = id
	}
}

// threadAction dispatches a thread lifecycle command from the sidebar,
// where a failure shows.
func (a *App) threadAction(e *Env, typ, threadID string, extra map[string]any) {
	a.sidebarErr = ""
	a.threadCommand(e, typ, threadID, extra, "", func(err error) {
		if err == nil && typ == "thread.delete" {
			a.forgetDrafts(func(key string) bool { return key == e.ID()+"/"+threadID })
		}
		switch {
		case err != nil:
			a.sidebarErr = friendly(err)
		case typ == "thread.delete" && a.page == pageThread && a.envID == e.ID() && a.threadID == threadID:
			e.closeThread(threadID)
			a.page, a.threadID, a.selected = pageNone, "", ""
		}
	})
}

// renameRow replaces a thread's row while the user edits its title.
func (a *App) renameRow(c *ui.Context, e *Env, th state.ThreadSummary) {
	a.renameDrawn = true
	input := ui.TextInput(c.Key(a.rename.id+"|rename"), &a.rename.title).Label("Thread title").AutoFocus().
		FontSize(13).Margin(0, 0, 0, 23)
	c.OnWindowShortcut(0, ui.KeyEscape, func() { a.rename = threadEdit{} })
	switch {
	case input.Submitted():
		title := strings.TrimSpace(a.rename.title)
		a.rename = threadEdit{}
		if title != "" && title != th.Title {
			a.queued = append(a.queued, func() {
				a.threadAction(e, "thread.metadata.update", th.ID, map[string]any{"title": title})
			})
		}
	case input.FocusLeft():
		a.rename = threadEdit{}
	}
}

// deleteDialog asks before a thread is deleted, since the server cannot undo it.
func (a *App) deleteDialog(c *ui.Context) {
	parts := strings.SplitN(a.confirmDelete, "|", 3)
	var e *Env
	if len(parts) == 3 {
		e = a.env(parts[1])
	}
	if e == nil {
		a.confirmDelete = ""
		return
	}
	threadID, title := parts[2], "this thread"
	e.mu.Lock()
	for _, t := range e.shell.Threads {
		if t.ID == threadID && t.Title != "" {
			title = "“" + t.Title + "”"
		}
	}
	e.mu.Unlock()
	open := true
	ui.Modal(c, &open, func() {
		card(c).Gap(14).Padding(18, 20).Width(380).Children(func() {
			ui.Text(c, "Delete thread?").FontSize(15).FontWeight(600)
			ui.Text(c, "Delete "+title+"? This can't be undone.").Wrap().TextColor(c.Theme().TextMuted)
			ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
				if ui.Button(c, "Cancel").Clicked() {
					open = false
				}
				if ui.PrimaryButton(c, "Delete").Clicked() {
					open = false
					a.threadAction(e, "thread.delete", threadID, nil)
				}
			})
		})
	})
	if !open {
		a.confirmDelete = ""
	}
}

// visit tells the server the user has seen a thread, which clears its
// unread marker on every client. Opening always counts, as the server ranks
// search by opens; otherwise it is skipped when nothing is unseen. visitedAt
// is the server's own updatedAt, as upstream sends, so a skewed local clock
// can neither leave the thread unread nor hide later activity.
func (a *App) visit(e *Env, threadID string, opened bool) {
	e.mu.Lock()
	visitedAt := ""
	for _, t := range e.shell.Threads {
		if t.ID == threadID && (opened || t.IsUnread()) {
			visitedAt = t.UpdatedAt
		}
	}
	e.mu.Unlock()
	if visitedAt == "" {
		return
	}
	cmd := map[string]any{"type": "thread.visit", "commandId": session.NewID(), "threadId": threadID,
		"visitedAt": visitedAt, "opened": opened}
	later(a, func(ctx context.Context) (json.RawMessage, error) {
		return e.backend.Dispatch(ctx, cmd)
	}, func(json.RawMessage, error) {}) // a missed visit only leaves a marker on
}

// currentThread is the summary of the thread on screen.
func (a *App) currentThread() (*Env, state.ThreadSummary, bool) {
	e := a.env(a.envID)
	if e == nil || a.page != pageThread {
		return nil, state.ThreadSummary{}, false
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, t := range e.shell.Threads {
		if t.ID == a.threadID {
			return e, t, true
		}
	}
	return nil, state.ThreadSummary{}, false
}

func isoTime(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05.000Z") }
