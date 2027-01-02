package app

import (
	"github.com/egoist/mygo/ui"
)

// A view runs once; what it shows later changes only through bindings. The
// app's state is plain Go rather than a signal per field, so everything
// follows one signal, a.rev, which changed() moves after any change:
//
//   - what is shown reads state inside live(a, fn), given to a property, to
//     ui.Show, ui.DynamicOn or ui.For;
//   - what changes state runs in a.do (handlers), later (background work) or
//     a.post (outside the view), which all end in changed().
//
// A binding whose value stays the same updates nothing, so a change costs the
// reads of what is on screen and no layout.

// live returns fn as a binding of the app's state. It runs with every
// environment locked, so it may read them freely; a slice of theirs that
// outlives it has to be cloned.
func live[T any](a *App, fn func() T) func() T {
	return func() T {
		a.rev.Get()
		for _, e := range a.envs {
			e.lock()
			defer e.unlock()
		}
		return fn()
	}
}

// do returns fn as an event handler, after which bindings run again.
func (a *App) do(fn func()) func() {
	return func() {
		fn()
		a.changed()
	}
}

// post runs fn on the main thread from anywhere.
func (a *App) post(fn func()) { a.win.Update(a.do(fn)) }

// redraw has bindings run again after a stream goroutine changed an
// environment, once however many changes land before the main thread is free.
func (a *App) redraw() {
	if a.redrawing.Swap(true) {
		return
	}
	a.win.Update(func() {
		a.redrawing.Store(false)
		a.changed()
	})
}

// changed brings what depends on the state up to date. Main thread only, in
// handlers; never in a view's body or a binding.
func (a *App) changed() {
	a.reconcile()
	a.syncWindow()
	a.autosaveDrafts()
	a.rev.Set(a.rev.Peek() + 1)
}

// reconcile applies what follows from a change by itself, such as dropping a
// pick the server has caught up with. Bindings only read, so it goes here.
func (a *App) reconcile() {
	a.dropRename()
	a.loadShownTrackers()
	a.syncServerSettings()
	a.syncProviderSignIn()
	a.loadProjectIcons()
	a.openCreated()
	a.syncSideChats()
	a.leaveGoneProject()
	a.dropUsageFilters()
	a.loadMissingSpending()
	a.syncSpendTitles()
	a.syncWorkFolder()
	a.syncRunEnd()
	a.syncChanges()
	a.markStaleComments()
	a.syncRuns()
	a.syncDevServers()
	a.syncFind()
	a.syncChildren()
	a.syncFilter()
	a.syncPicks()
	a.reconcileComposer()
	a.openRestored()
	a.syncHistory()
	a.syncUpkeep()
	a.syncWorkOutput()
	a.syncBriefDraft()
	a.syncTeamProgress()
	a.syncTeamDrag()
	a.closeStaleQuestions()
}

// syncWindow passes the window's title, the menu bar's state and toasts on.
func (a *App) syncWindow() {
	if t := a.windowTitle(); t != a.title && a.opts.SetTitle != nil {
		a.title = t
		a.opts.SetTitle(t)
	}
	if open := a.HasOpenThread(); open != a.threadMenuOn {
		a.threadMenuOn = open
		if a.setThreadMenuEnabled != nil {
			a.setThreadMenuEnabled(open)
		}
	}
	a.sayHiddenSidebarError()
	a.queueToast()
}

// viewRefs are the elements handlers reach, set as the view is made.
type viewRefs struct {
	window   *ui.Context
	composer ui.Element
	steps    ui.Reader[ui.Size] // of the team's steps, above the cards
	timeline *ui.ListElement[string, string]
	message  *ui.TextAreaElement    // composer, for its caret
	box      *ui.Signal[messageBox] // which short messages keep clear of
	find     *ui.TextInputElement

	fileSearch  *ui.TextInputElement
	panelCovers func() bool           // the side panel has the timeline's place
	threads     map[string]ui.Element // rows of the sidebar, by item id
}
