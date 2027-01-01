package app

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/lokal/desktop/internal/session"
	"github.com/fijar-lazuardy/lokal/desktop/internal/state"
)

// threadEdit is a rename in progress in the sidebar.
type threadEdit struct {
	id    string // its sidebar item; empty while none
	title *ui.Signal[string]
}

func (a *App) startRename(id, title string) {
	a.rename.id = id
	a.rename.title.Set(title)
}

// dropRename ends a rename whose thread left the sidebar mid-edit.
func (a *App) dropRename() {
	if a.rename.id == "" {
		return
	}
	for _, e := range a.envs {
		e.lock()
		defer e.unlock()
	}
	if !slices.ContainsFunc(a.sidebarRows(), func(r sideRow) bool { return r.key == a.rename.id }) {
		a.rename.id = ""
	}
}

// threadMenu fills a thread's context menu.
func (a *App) threadMenu(m *ui.Menu, e *Env, threadID string) { a.threadMenuWith(m, e, threadID, nil) }

// threadMenuWith is threadMenu with more items, above Delete.
func (a *App) threadMenuWith(m *ui.Menu, e *Env, threadID string, more func(*ui.Menu)) {
	e.lock()
	th, ok := e.summary(threadID)
	e.unlock()
	if !ok {
		return
	}
	item := func(m *ui.Menu, label, typ string, extra map[string]any) *ui.MenuItem {
		return m.Item(label).OnClick(a.do(func() { a.threadAction(e, typ, th.ID, extra) }))
	}
	id := itemID("thread", e.ID(), th.ID)
	// The rest arranges the sidebar, which has no row for a child thread.
	if !th.IsListed() {
		item(m, "Regenerate Title", "thread.metadata.update", map[string]any{"regenerateTitle": true})
		m.Separator()
		a.threadMenuEnd(m, e, th, more)
		return
	}
	m.Item("Rename").OnClick(a.do(func() { a.startRename(id, th.Title) }))
	item(m, "Regenerate Title", "thread.metadata.update", map[string]any{"regenerateTitle": true})
	a.groupSubmenu(m, []string{id})
	m.Separator()
	if th.IsPinned() {
		item(m, "Unpin", "thread.unpin", nil)
		if sidebarHeading(th) == pinnedHeading && !th.IsArchived() {
			move := func(label string, by int) {
				m.Item(label).Disabled(len(a.planPinMove(e, th.ID, by)) == 0).OnClick(a.do(func() { a.movePinned(e, th.ID, by) }))
			}
			move("Move Up", -1)
			move("Move Down", 1)
		}
	} else {
		m.Item("Pin").OnClick(a.do(func() { a.pin(e, th.ID) }))
	}
	item(m, "Mark as Unread", "thread.mark-unread", nil).Disabled(th.IsUnread())
	if th.IsSettled() {
		item(m, "Reopen", "thread.unsettle", map[string]any{"reason": "user"})
	} else {
		item(m, "Settle", "thread.settle", nil)
	}
	if th.IsSnoozed(time.Now()) {
		item(m, "Unsnooze", "thread.unsnooze", map[string]any{"reason": "user"})
	} else {
		m.Submenu("Snooze", func(m *ui.Menu) { a.snoozeMenu(m, e, th.ID) })

	}
	if th.IsArchived() {
		item(m, "Unarchive", "thread.unarchive", nil)
	} else {
		item(m, "Archive", "thread.archive", nil)
	}
	m.Separator()
	a.threadMenuEnd(m, e, th, more)
}

func (a *App) threadMenuEnd(m *ui.Menu, e *Env, th state.ThreadSummary, more func(*ui.Menu)) {
	e.lock()
	sideChats := a.canSideChat(e, th)
	e.unlock()
	if sideChats {
		m.Item("Start Side Chat").Disabled(a.sides.starting).OnClick(a.do(func() { a.startSideChat(e, th.ID, state.Citation{}) }))
	}
	label, link := threadReference(e, th)
	m.Item(label).OnClick(func() { copyText(link) })
	m.Item("Show changes panel").OnClick(a.do(func() {
		if a.page != pageThread || a.envID != e.ID() || a.threadID != th.ID {
			a.choose(itemID("thread", e.ID(), th.ID)) // the panel is the open thread's
			if a.rightPanelOpen[a.gitPanelKey(e)] {
				return
			}
		}
		a.toggleChangesPanel(e, a.threadCwd(e, th.ID))
	}))
	if more != nil {
		m.Separator()
		more(m)
	}
	m.Separator()
	m.Item("Delete…").Danger().OnClick(a.do(func() {
		a.confirmDelete = []string{itemID("thread", e.ID(), th.ID)}
		a.deleting.Set(true)
	}))
}

// threadAction dispatches a thread lifecycle command from the sidebar,
// where a failure shows.
func (a *App) threadAction(e *Env, typ, threadID string, extra map[string]any) {
	a.sidebarErr = ""
	e.lock()
	before, known := e.summary(threadID)
	e.unlock()
	a.dropUndo(e, typ, threadID)
	wasOpen := a.page == pageThread && a.envID == e.ID() && a.threadID == threadID
	a.threadCommand(e, typ, threadID, extra, "", func(err error) {
		if err == nil && known {
			a.offerUndo(e, typ, before, wasOpen)
		}
		switch {
		case err != nil:
			a.sidebarErr = friendly(err)
		case typ == "thread.delete":
			a.threadDeleted(e, threadID)
		}
	})
}

func (a *App) threadDeleted(e *Env, threadID string) {
	a.forgetDrafts(func(key string) bool { return key == e.ID()+"/"+threadID })
	if a.page == pageThread && a.envID == e.ID() && a.threadID == threadID {
		e.closeThread(threadID)
		a.page, a.threadID, a.selected = pageNone, "", ""
	}
}

// renameRow replaces a thread's row while the user edits its title.
func (a *App) renameRow() {
	id := a.rename.id
	stop := a.do(func() {
		if a.rename.id == id {
			a.rename.id = ""
		}
	})
	ui.Shortcut(0, ui.KeyEscape, stop)
	ui.TextInput(a.rename.title).OnSubmit(a.do(func() {
		if a.rename.id != id {
			return
		}
		a.rename.id = ""
		parts := strings.SplitN(id, "|", 3)
		e, title := a.env(parts[1]), strings.TrimSpace(a.rename.title.Peek())
		if e == nil {
			return
		}
		e.lock()
		th, ok := e.summary(parts[2])
		e.unlock()
		if ok && title != "" && title != th.Title {
			a.threadAction(e, "thread.metadata.update", th.ID, map[string]any{"title": title})
		}
	})).Label("Thread title").AutoFocus().OnFocusLeave(stop).Style(s.Dynamic(func() s.Attr {
		// Where the title of its row was, under the same size.
		m := threadMetrics(threadSize.Get())
		return s.Of(fontSize(m.title-1), s.Margin(0, 0, 0, m.slot*textScale.Get()+m.gap-3))
	}))
}

// threadAt is the thread of a sidebar item id, with no title once it is gone.
func (a *App) threadAt(id string) (*Env, state.ThreadSummary) {
	parts := strings.SplitN(id, "|", 3)
	if len(parts) == 3 {
		if e := a.env(parts[1]); e != nil {
			e.lock()
			defer e.unlock()
			th, _ := e.summary(parts[2])
			th.ID = parts[2]
			return e, th
		}
	}
	return nil, state.ThreadSummary{}
}

// deleteDialog asks before threads are deleted, since the server cannot undo it.
func (a *App) deleteDialog() {
	ui.Dialog(a.deleting, func(panel ui.Element) {
		panel.Style(s.BorderWidth(0))
		card().Style(s.Gap(14), s.Padding(18, 20), s.Width(fitWindow(380))).Children(func() {
			ui.Text(live(a, func() string {
				if n := len(a.confirmDelete); n > 1 {
					return "Delete " + count(n, "thread") + "?"
				}
				return "Delete thread?"
			})).Style(fontSize(15), s.FontWeight(600))
			ui.Text(func() string {
				a.rev.Get()
				var titles []string
				for _, id := range a.confirmDelete {
					if _, th := a.threadAt(id); th.Title != "" {
						titles = append(titles, th.Title)
					}
				}
				if len(titles) == 0 {
					titles = []string{"this thread"}
				}
				return "Delete " + titleList(titles) + "? This can't be undone."
			}).Style(s.TextColor(s.Palette.TextMuted))
			ui.Row().Style(s.Gap(8), s.Justify(s.End)).Children(func() {
				ui.Button("Cancel").OnClick(func() { a.deleting.Set(false) })
				dangerButton("Delete").OnClick(a.do(func() {
					a.deleting.Set(false)
					if len(a.confirmDelete) > 1 {
						a.runLot(lotActions[len(lotActions)-1], a.confirmDelete)
					} else if e, th := a.threadAt(a.confirmDelete[0]); e != nil {
						a.threadAction(e, "thread.delete", th.ID, nil)
					}
				}))
			})
		})
	})
}

// visit tells the server the user has seen a thread, which clears its
// unread marker on every client. Opening always counts, as the server ranks
// search by opens; otherwise it is skipped when nothing is unseen. visitedAt
// is the server's own updatedAt, as upstream sends, so a skewed local clock
// can neither leave the thread unread nor hide later activity.
func (a *App) visit(e *Env, threadID string, opened bool) {
	e.lock()
	visitedAt := ""
	for _, t := range e.shell.Threads {
		if t.ID == threadID && (opened || t.IsUnread()) {
			visitedAt = t.UpdatedAt
		}
	}
	e.unlock()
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
	e.lock()
	defer e.unlock()
	for _, t := range e.shell.Threads {
		if t.ID == a.threadID {
			return e, t, true
		}
	}
	return nil, state.ThreadSummary{}, false
}

func isoTime(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05.000Z") }
