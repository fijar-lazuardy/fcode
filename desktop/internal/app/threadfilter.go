package app

import (
	"slices"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/command"

	"github.com/fijar-lazuardy/lokal/desktop/internal/state"
)

// threadFilter narrows the sidebar to one list of threads of all projects.
type threadFilter struct {
	label, none string // none is shown when no thread has it
	has         func(state.ThreadSummary) bool
}

// The first two are what threadStatusMark says on a row.
var threadFilters = []*threadFilter{
	{"Needs you", "No thread needs you.", state.ThreadSummary.NeedsUser},
	{"Running", "No thread is running.", func(t state.ThreadSummary) bool { return isRunning(t) && !t.NeedsUser() }},
	{"Unread", "No thread is unread.", state.ThreadSummary.IsUnread},
	{"Has a pull request", "No thread has a pull request.", func(t state.ThreadSummary) bool { _, ok := t.LinkedPullRequest(); return ok }},
}

// setFilter shows only what f has, or everything for nil.
func (a *App) setFilter(f *threadFilter) {
	a.filter, a.filterKept = f, ""
	a.clearPicks()
	a.showSidebar()
}

// syncFilter keeps the open thread in the list it was opened from: reading an
// unread one would take its row away.
func (a *App) syncFilter() {
	if a.filter == nil || a.filterKept == a.openRow {
		return
	}
	a.filterKept = ""
	if _, th := a.threadAt(a.openRow); a.filter.has(th) {
		a.filterKept = a.openRow
	}
}

// filteredRows lists the threads the filter has, newest first. Called with
// every env locked.
func (a *App) filteredRows() []sideRow {
	type match struct {
		row     sideRow
		updated string
	}
	var found []match
	for _, e := range a.envs {
		for _, t := range e.shell.Threads {
			id := itemID("thread", e.ID(), t.ID)
			if t.IsListed() && !t.IsArchived() && (a.filter.has(t) || id == a.filterKept || id == a.rename.id || a.isPicked(id)) {
				found = append(found, match{sideRow{kind: threadItem, key: id, env: e, id: t.ID}, t.UpdatedAt})
			}
		}
	}
	if len(found) == 0 {
		return []sideRow{{kind: noMatchRow, key: "none", label: a.filter.none}}
	}
	slices.SortStableFunc(found, func(x, y match) int { return strings.Compare(y.updated, x.updated) })
	rows := make([]sideRow, len(found))
	for i, m := range found {
		rows[i] = m.row
	}
	return rows
}

func (a *App) filterButton() {
	open := ui.NewSignal(false)
	active := live(a, func() bool { return a.filter != nil })
	button := toggleIconButton(iconFilter, "Filter threads", func() bool { return open.Get() || active() })
	menuButton(button, style.Start, open, func(m *menu) {
		m.item(nil, "All threads").chosen(a.filter == nil).onClick(a.do(func() { a.setFilter(nil) }))
		m.separator()
		for _, f := range threadFilters {
			m.item(nil, f.label).chosen(a.filter == f).onClick(a.do(func() { a.setFilter(f) }))
		}
		// A filtered list holds no archived threads.
		if a.filter == nil && live(a, a.hasArchived)() {
			m.separator()
			label := "Show archived"
			if a.showArchived {
				label = "Hide archived"
			}
			m.item(nil, label).onClick(a.do(func() { a.showArchived = !a.showArchived }))
		}
	})
}

// filterBar says that a filter is on. A click anywhere on it ends that.
func (a *App) filterBar() {
	ui.Show(live(a, func() bool { return a.filter != nil }), func() {
		label := live(a, func() string {
			if a.filter == nil {
				return ""
			}
			return a.filter.label
		})
		listRow(func() string { return "Clear filter: " + label() }, func() bool { return true }).Tooltip("Show all threads").
			Style(style.Margin(8, 0, 0, 0)).
			Children(func() {
				ui.Icon(iconFilter).Style(iconSize(16), style.TextColor(style.Palette.TextMuted))
				ui.Text(label).Style(style.SingleLine(true), style.Grow(1), style.MinWidth(0))
				ui.Icon(iconX).Style(iconSize(16), style.TextColor(style.Palette.TextMuted))
			}).
			OnClick(a.do(func() { a.setFilter(nil) }))
	})
}

func (a *App) paletteFilters(add func(id, title, detail, keywords string, run func()) *command.Item) {
	for _, f := range threadFilters {
		if f != a.filter {
			add("filter|"+f.label, "Filter threads: "+strings.ToLower(f.label), "In the sidebar", "show only", func() { a.setFilter(f) })
		}
	}
	if a.filter != nil {
		add("filter", "Show all threads", "Clear the filter", "sidebar", func() { a.setFilter(nil) })
	}
}

// waiting lists the threads that need the user as the sidebar orders them,
// folded away or not. Called with every env locked.
func (a *App) waiting() []string {
	var out []string
	add := func(e *Env, t state.ThreadSummary) {
		if t.NeedsUser() {
			out = append(out, itemID("thread", e.ID(), t.ID))
		}
	}
	for _, p := range a.pinned() {
		add(p.env, p.ThreadSummary)
	}
	threads := map[*Env][]*state.ThreadSummary{}
	for _, e := range a.envs {
		threads[e] = e.sortedThreads()
	}
	for _, p := range a.projects() {
		for _, t := range threads[p.env] {
			if t.ProjectID == p.ID {
				add(p.env, *t)
			}
		}
	}
	return out
}

// openWaiting opens the next thread that needs the user, wrapping at the end.
func (a *App) openWaiting() {
	ids := live(a, a.waiting)()
	i := slices.Index(ids, a.openRow)
	switch {
	case len(ids) == 0:
		a.toast = "No thread needs you."
	case i >= 0 && len(ids) == 1:
		a.toast = "No other thread needs you."
	default:
		a.choose(ids[(i+1)%len(ids)])
	}
}
