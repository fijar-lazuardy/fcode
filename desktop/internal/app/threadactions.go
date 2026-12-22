package app

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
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
	// TODO(mygo 1.0): this handler changes a.rename, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
	m.Item("Rename").OnClick(func() {
		a.rename = threadEdit{id, th.Title}
	})
	m.Item("Regenerate Title").OnClick(func() {
		do("thread.metadata.update", map[string]any{"regenerateTitle": true})
	})
	m.Separator()
	// TODO(mygo 1.0): Chosen() is gone: run the code in .OnClick(func() { … })
	if th.IsPinned() {
		m.Item("Unpin").OnClick(func() {
			do("thread.unpin", nil)
		})
	} else if m.Item("Pin").Chosen() {
		do("thread.pin", nil)
	}
	m.Item("Mark as Unread").Disabled(th.IsUnread()).OnClick(func() {
		do("thread.mark-unread", nil)
	})
	// TODO(mygo 1.0): Chosen() is gone: run the code in .OnClick(func() { … })
	if th.IsSettled() {
		m.Item("Reopen").OnClick(func() {
			do("thread.unsettle", map[string]any{"reason": "user"})
		})
	} else if m.Item("Settle").Chosen() {
		do("thread.settle", nil)
	}
	if th.IsSnoozed(time.Now()) {
		m.Item("Unsnooze").OnClick(func() {
			do("thread.unsnooze", map[string]any{"reason": "user"})
		})
	} else {
		m.Submenu("Snooze", func(m *ui.Menu) {
			now := time.Now()
			m.Item("For 1 Hour").OnClick(func() {
				do("thread.snooze", map[string]any{"snoozedUntil": isoTime(now.Add(time.Hour))})
			})
			m.Item("Until Tomorrow").OnClick(func() {
				y, mo, d := now.Date()
				do("thread.snooze", map[string]any{"snoozedUntil": isoTime(time.Date(y, mo, d+1, 9, 0, 0, 0, now.Location()))})
			})
		})
	}
	// TODO(mygo 1.0): Chosen() is gone: run the code in .OnClick(func() { … })
	if th.IsArchived() {
		m.Item("Unarchive").OnClick(func() {
			do("thread.unarchive", nil)
		})
	} else if m.Item("Archive").Chosen() {
		do("thread.archive", nil)
	}
	m.Separator()
	// TODO(mygo 1.0): this handler changes a.queued, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
	m.Item("Show changes panel").OnClick(func() {
		a.queued = append(a.queued, func() { a.toggleChangesPanel(e, a.threadCwd(e, th.ProjectID)) })
	})
	m.Separator()
	// TODO(mygo 1.0): this handler changes a.confirmDelete, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
	m.Item("Delete…").Danger().OnClick(func() {
		a.confirmDelete = id
	})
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
func (a *App) renameRow(e *Env, th state.ThreadSummary) {
	c := ui.Current()
	a.renameDrawn = true
	// TODO(mygo 1.0): ui.TextInput takes a signal in 1.0, not a pointer: keep a.rename.title in a *ui.Signal and pass it
	input := ui.TextInput(&a.rename.title).Key(a.rename.id+"|rename").Label("Thread title").AutoFocus().
		Style(s.FontSize(13), s.Margin(0, 0, 0, 23))
	// TODO(mygo 1.0): c.OnWindowShortcut is gone: ui.Shortcut(mods, key, fn), for as long as the component is shown
	c.OnWindowShortcut(0, ui.KeyEscape, func() { a.rename = threadEdit{} })
	// TODO(mygo 1.0): Submitted() is gone: run the code in .OnSubmit(func() { … })
	// TODO(mygo 1.0): FocusLeft() is gone: run the code in .OnFocusLeave(func() { … })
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
func (a *App) deleteDialog() {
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
	// TODO(mygo 1.0): ui.Modal takes a signal in 1.0, not a pointer: keep open in a *ui.Signal and pass it
	// TODO(mygo 1.0): ui.Modal is gone: use ui.Dialog(open, func(panel ui.Element) { … })
	ui.Modal(&open, func() {
		card().Style(s.Gap(14), s.Padding(18, 20), s.Width(380)).Children(func() {
			ui.Text("Delete thread?").Style(s.FontSize(15), s.FontWeight(600))
			ui.Text("Delete " + title + "? This can't be undone.").Style(s.TextColor(s.Palette.TextMuted))
			ui.Row().Style(s.Gap(8), s.Justify(s.End)).Children(func() {
				// TODO(mygo 1.0): this handler changes open, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
				ui.Button("Cancel").OnClick(func() {
					open = false
				})
				ui.PrimaryButton("Delete").OnClick(func() {
					open = false
					a.threadAction(e, "thread.delete", threadID, nil)
				})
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
