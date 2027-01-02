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
	a.showSidebar()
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
func (a *App) threadMenu(m *menu, e *Env, threadID string) { a.threadMenuWith(m, e, threadID, nil) }

// threadMenuWith is threadMenu with more items among the details. The common
// actions come first and Delete last.
func (a *App) threadMenuWith(m *menu, e *Env, threadID string, more func(*menu)) {
	e.lock()
	th, ok := e.summary(threadID)
	e.unlock()
	if !ok {
		return
	}
	item := func(icon *ui.SVG, label, typ string, extra map[string]any) *menuEntry {
		return m.item(icon, label).onClick(a.do(func() { a.threadAction(e, typ, th.ID, extra) }))
	}
	// A shortcut acts on the open thread, so it shows in that one's menu only.
	keys := func(cmd Command) ui.KeyShortcut {
		if a.page == pageThread && a.envID == e.ID() && a.threadID == th.ID {
			return a.keys[cmd]
		}
		return ui.KeyShortcut{}
	}
	copyLink := func() {
		label, link := threadReference(e, th)
		m.item(iconCopy, label).keys(keys(CmdCopyReference)).onClick(func() { a.copyText(link) })
	}
	id := itemID("thread", e.ID(), th.ID)
	// The rest arranges the sidebar, which has no row for a child thread.
	if !th.IsListed() {
		copyLink()
		m.separator()
		item(iconRefresh, "Regenerate title", "thread.metadata.update", map[string]any{"regenerateTitle": true})
		a.threadDetailsItems(m, e, th, more)
		a.threadDeleteItem(m, e, th)
		return
	}
	m.item(iconPencil, "Rename").keys(keys(CmdRenameThread)).onClick(a.do(func() { a.startRename(id, th.Title) }))
	copyLink()
	a.groupSubmenu(m, []string{id})
	if th.IsPinned() {
		item(iconPin, "Unpin", "thread.unpin", nil).keys(keys(CmdPinThread))
		if sidebarHeading(th) == pinnedHeading && !th.IsArchived() {
			move := func(icon *ui.SVG, label string, by int) {
				m.item(icon, label).disabled(len(a.planPinMove(e, th.ID, by)) == 0).onClick(a.do(func() { a.movePinned(e, th.ID, by) }))
			}
			move(iconArrowUp, "Move up", -1)
			move(iconArrowDown, "Move down", 1)
		}
	} else {
		m.item(iconPin, "Pin").keys(keys(CmdPinThread)).onClick(a.do(func() { a.pin(e, th.ID) }))
	}
	item(iconCircleDot, "Mark as unread", "thread.mark-unread", nil).disabled(th.IsUnread())
	if th.IsSettled() {
		item(iconInbox, "Reopen", "thread.unsettle", map[string]any{"reason": "user"})
	} else {
		item(iconCheck, "Settle", "thread.settle", nil)
	}
	if th.IsSnoozed(time.Now()) {
		item(iconClock, "Unsnooze", "thread.unsnooze", map[string]any{"reason": "user"})
	} else {
		m.submenu(iconClock, "Snooze", func(m *menu) { a.snoozeMenu(m, e, th.ID) })
	}
	m.separator()
	item(iconRefresh, "Regenerate title", "thread.metadata.update", map[string]any{"regenerateTitle": true})
	a.threadDetailsItems(m, e, th, more)
	if th.IsArchived() {
		item(iconArchive, "Unarchive", "thread.unarchive", nil).keys(keys(CmdArchiveThread))
	} else {
		item(iconArchive, "Archive", "thread.archive", nil).keys(keys(CmdArchiveThread))
	}
	a.threadDeleteItem(m, e, th)
}

func (a *App) threadDetailsItems(m *menu, e *Env, th state.ThreadSummary, more func(*menu)) {
	e.lock()
	sideChats := a.canSideChat(e, th)
	e.unlock()
	if sideChats {
		m.item(iconMessage, "Start side chat").disabled(a.sides.starting).onClick(a.do(func() { a.startSideChat(e, th.ID, state.Citation{}) }))
	}
	show := m.item(iconPanelRight, "Show changes panel").onClick(a.do(func() {
		if a.page != pageThread || a.envID != e.ID() || a.threadID != th.ID {
			a.choose(itemID("thread", e.ID(), th.ID)) // the panel is the open thread's
			if a.rightPanelOpen[a.gitPanelKey(e)] {
				return
			}
		}
		a.toggleChangesPanel(e, a.threadCwd(e, th.ID))
	}))
	if a.page == pageThread && a.envID == e.ID() && a.threadID == th.ID {
		show.keys(a.keys[CmdToggleChangesPanel])
	}
	if more != nil {
		more(m)
	}
}

func (a *App) threadDeleteItem(m *menu, e *Env, th state.ThreadSummary) {
	m.separator()
	m.item(iconTrash, "Delete…").danger().onClick(a.do(func() {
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
	textField(a.rename.title).OnSubmit(a.do(func() {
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
		// The field's text starts where the row's title was: after the row's
		// padding, icon and gap, less the field's own border and padding.
		return s.Of(m.titleText(), s.Margin(0, 0, 0, indent(m.padX, m.slot*textScale.Get(), m.gap, -12, -1)))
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
	several := func() bool {
		a.rev.Get()
		return len(a.confirmDelete) > 1
	}
	dialog(a.deleting, func() string {
		if several() {
			return "Delete " + count(len(a.confirmDelete), "thread") + "?"
		}
		return "Delete this thread?"
	}, func() {
		ui.Text(func() string {
			if !several() {
				return a.deleteOneText()
			}
			var titles []string
			for _, id := range a.confirmDelete {
				if _, th := a.threadAt(id); th.Title != "" {
					titles = append(titles, th.Title)
				}
			}
			if len(titles) == 0 {
				titles = []string{"these threads"}
			}
			return "Delete " + titleList(titles) + "? This can't be undone."
		}).Style(s.TextColor(s.Palette.TextMuted))
	}, func() {
		quietButton("Cancel").AutoFocus().OnClick(func() { a.deleting.Set(false) })
		ui.Show(several, func() {
			finalDeleteButton("Delete").OnClick(a.do(a.answerDelete))
		}, func() {
			finalDeleteButton("Delete thread").OnClick(a.do(a.answerDelete))
		})
	})
}

// deleteOneText says what deleting the one thread asked about takes with it.
func (a *App) deleteOneText() string {
	name, kept := "This thread", "Your code stays as it is."
	if len(a.confirmDelete) == 1 {
		e, th := a.threadAt(a.confirmDelete[0])
		if th.Title != "" {
			name = "“" + th.Title + "”"
		}
		if e != nil && th.WorktreePath != nil && *th.WorktreePath != "" {
			e.lock()
			deletes := e.config.DeletesWorktrees(th.ProjectID)
			e.unlock()
			if deletes {
				kept = "This server also deletes the thread's worktree folder when its cleanup rules allow it. Commits and branches stay; files Git does not have can be lost."
			}
		}
	}
	return name + " and its messages are removed for good. " + kept
}

// answerDelete deletes what the question is about, once.
func (a *App) answerDelete() {
	if !a.deleting.Peek() {
		return
	}
	ids := a.confirmDelete
	a.confirmDelete = nil
	a.deleting.Set(false)
	if len(ids) > 1 {
		a.runLot(lotActions[len(lotActions)-1], ids)
	} else if len(ids) == 1 {
		if e, th := a.threadAt(ids[0]); e != nil {
			a.threadAction(e, "thread.delete", th.ID, nil)
		}
	}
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
