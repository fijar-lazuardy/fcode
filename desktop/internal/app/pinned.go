package app

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/fcode/desktop/internal/session"
	"github.com/fijar-lazuardy/fcode/desktop/internal/state"
)

const (
	pinnedHeading  = "Pinned"
	workingHeading = "Working"
	settledHeading = "Settled"
)

// sidebarHeading is what a listed thread stands under in the sidebar, "" being
// its project itself. A thread stands in one place only. A snoozed one leaves
// the Pinned section and comes back when it wakes, as on mobile.
func sidebarHeading(th state.ThreadSummary) string {
	switch {
	case th.IsPinned() && !th.IsSettled() && !th.IsSnoozed(time.Now()):
		return pinnedHeading
	case th.IsWorking():
		return workingHeading
	case th.IsSettled():
		return settledHeading
	}
	return ""
}

type pinnedThread struct {
	env *Env
	state.ThreadSummary
}

func (p pinnedThread) key() string {
	if p.PinOrderKey == nil {
		return ""
	}
	return *p.PinOrderKey
}

// pinned is the Pinned section top to bottom: by order key, then those without
// one, newest first (sortPinnedThreadsByOrderKey in packages/client-runtime).
// Called with every env locked.
func (a *App) pinned() []pinnedThread {
	var out []pinnedThread
	for _, e := range a.envs {
		for _, t := range e.shell.Threads {
			if t.IsListed() && !t.IsArchived() && sidebarHeading(t) == pinnedHeading {
				out = append(out, pinnedThread{e, t})
			}
		}
	}
	slices.SortStableFunc(out, func(x, y pinnedThread) int {
		if (x.key() == "") != (y.key() == "") {
			return boolOrder(x.key() != "")
		}
		return cmp.Or(strings.Compare(x.key(), y.key()), keylessOrder(x, y), strings.Compare(x.ID, y.ID), strings.Compare(x.env.ID(), y.env.ID()))
	})
	return out
}

func keylessOrder(x, y pinnedThread) int {
	if x.key() != "" {
		return 0
	}
	return strings.Compare(y.CreatedAt, x.CreatedAt) // ISO timestamps sort as strings
}

// pin pins a thread at the top of the section, as every client does.
func (a *App) pin(e *Env, threadID string) {
	var extra map[string]any
	if key := state.PinKeyBetween("", a.firstPin()); key != "" {
		extra = map[string]any{"orderKey": key}
	}
	a.threadAction(e, "thread.pin", threadID, extra)
}

// firstPin is the order key at the top of the section, "" for none.
func (a *App) firstPin() string {
	first := ""
	for _, e := range a.envs {
		e.lock()
		for _, t := range e.shell.Threads {
			if t.IsPinned() && t.PinOrderKey != nil && (first == "" || *t.PinOrderKey < first) {
				first = *t.PinOrderKey
			}
		}
		e.unlock()
	}
	return first
}

type pinWrite struct {
	env     *Env
	id, key string
}

// planPinMove is what moving a pinned thread one place up (-1) or down (1)
// writes. It is empty at the ends, and when a server that has to take a new key
// is away: half of the keys would leave the threads in some other order.
func (a *App) planPinMove(e *Env, threadID string, by int) []pinWrite {
	for _, e := range a.envs {
		e.lock()
		defer e.unlock()
	}
	threads := a.pinned()
	from := slices.IndexFunc(threads, func(p pinnedThread) bool { return p.env == e && p.ID == threadID })
	to := from + by
	if from < 0 || to < 0 || to >= len(threads) {
		return nil
	}
	threads[from], threads[to] = threads[to], threads[from]
	keys := make([]string, len(threads))
	for i, p := range threads {
		keys[i] = p.key()
	}
	var reserved []string
	for _, e := range a.envs {
		for _, t := range e.shell.Threads {
			if t.PinOrderKey != nil && !slices.ContainsFunc(threads, func(p pinnedThread) bool { return p.env == e && p.ID == t.ID }) {
				reserved = append(reserved, *t.PinOrderKey)
			}
		}
	}
	var out []pinWrite
	for i, key := range state.PlanPinMove(keys, to, reserved) {
		if threads[i].env.conn.Kind != session.Ready {
			return nil
		}
		out = append(out, pinWrite{threads[i].env, threads[i].ID, key})
	}
	return out
}

func (a *App) movePinned(e *Env, threadID string, by int) {
	for _, w := range a.planPinMove(e, threadID, by) {
		a.threadAction(w.env, "thread.pin.reorder", w.id, map[string]any{"orderKey": w.key})
	}
}

// pinnedFrom names where a row of the Pinned section or a filtered list is from,
// and is "" for other rows. Called with e locked.
func (a *App) pinnedFrom(e *Env, th state.ThreadSummary) string {
	if a.filter == nil && sidebarHeading(th) != pinnedHeading || th.IsArchived() {
		return ""
	}
	for _, p := range e.shell.Projects {
		if p.ID == th.ProjectID {
			return a.projectName(e, p)
		}
	}
	return e.Label()
}

// projectName is a project's title, with its server when there are several.
func (a *App) projectName(e *Env, p state.Project) string {
	if len(a.envs) > 1 {
		return p.Title + " · " + e.Label()
	}
	return p.Title
}

func pinnedHeader() {
	ui.Row().Style(style.Gap(8), style.Padding(4, 4, 4, 10), style.Margin(0, 0, 2, 0), style.Align(style.Center)).Children(func() {
		ui.Icon(iconPin).Style(style.FontSize(15), style.TextColor(style.Palette.TextMuted))
		ui.Text(pinnedHeading).Style(style.FontWeight(500))
	})
}
