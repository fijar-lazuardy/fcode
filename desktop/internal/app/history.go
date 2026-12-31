package app

import (
	"slices"
)

// historyLimit is how many places back and forward remember.
const historyLimit = 100

// location is a place the user can come back to. Pairing and adding a project
// are not: they are over once done, and going back from them returns to the
// place they were opened over.
type location struct {
	page     int
	env      string // of a thread or a project
	id       string // thread or project id
	settings string // the settings page shown
}

// history is where the user has been; at is the entry in view, or the one an
// empty or passing page covers.
type history struct {
	entries []location
	at      int
}

func (a *App) here() (location, bool) {
	switch a.page {
	case pageThread:
		return location{page: a.page, env: a.envID, id: a.threadID}, true
	case pageNewThread, pageProject:
		return location{page: a.page, env: a.envID, id: a.projectID}, true
	case pageSettings:
		return location{page: a.page, settings: a.settings.page}, true
	case pageUsage:
		return location{page: a.page}, true
	}
	return location{}, false
}

// syncHistory records a move, whatever made it. Going back or forward sets
// h.at first, so it is not one.
func (a *App) syncHistory() {
	h := &a.history
	l, ok := a.here()
	if !ok || len(h.entries) > 0 && h.entries[h.at] == l {
		return
	}
	if len(h.entries) > 0 {
		h.entries = h.entries[:h.at+1]
	}
	h.entries = append(h.entries, l)
	if len(h.entries) > historyLimit {
		h.entries = slices.Delete(h.entries, 0, len(h.entries)-historyLimit)
	}
	h.at = len(h.entries) - 1
}

// historyStep is the entry one step back (-1) or forward (1), past those that
// are gone, or -1 for none. Called with every env locked.
func (a *App) historyStep(by int) int {
	h := &a.history
	now, ok := a.here()
	i := h.at + by
	if !ok && by < 0 {
		i = h.at
	}
	for ; i >= 0 && i < len(h.entries); i += by {
		if l := h.entries[i]; (!ok || l != now) && a.reachable(l) {
			return i
		}
	}
	return -1
}

// reachable reports a place that still exists. Called with every env locked.
func (a *App) reachable(l location) bool {
	if l.page != pageThread && l.page != pageNewThread && l.page != pageProject {
		return true
	}
	e := a.env(l.env)
	if e == nil {
		return false
	}
	if l.page == pageThread {
		_, ok := e.summary(l.id)
		return ok
	}
	_, ok := e.project(l.id)
	return ok
}

func (a *App) goHistory(by int) {
	i := live(a, func() int { return a.historyStep(by) })()
	if i < 0 {
		return
	}
	a.history.at = i
	switch l := a.history.entries[i]; l.page {
	case pageThread:
		a.choose(itemID("thread", l.env, l.id))
	case pageNewThread:
		a.choose(itemID("new", l.env, l.id))
	case pageProject:
		a.openProjectSettings(a.env(l.env), l.id)
	case pageSettings:
		if a.page == pageUsage && a.usage.settings != nil {
			a.closeUsage() // keeps where Settings were opened from
		}
		a.openSettings()
		a.showSettingsPage(l.settings)
	case pageUsage:
		a.openUsage()
	}
}
