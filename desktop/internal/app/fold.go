package app

// A window narrower than foldBelow has no room for the sidebar beside the
// page: it folds away, and opens over the page instead.

import "github.com/egoist/mygo/ui"

const foldBelow = 720

// slim reports that the window is too narrow for the sidebar beside the page.
func (a *App) slim() bool {
	return a.refs.window != nil && a.refs.window.Size().Get().Width < foldBelow
}

// folded reports that the sidebar is not beside the page: there is no room, or
// the user put it away.
func (a *App) folded() bool { return a.slim() || a.sidebarHidden.Get() }

// openSidebar opens the folded sidebar, on the open thread's row.
func (a *App) openSidebar() {
	a.focusRow = a.openRow
	a.showSidebar()
}

// showSidebar opens the sidebar where it is folded, for what only shows there:
// a rename, a selection, a filter or the archived threads.
func (a *App) showSidebar() {
	if a.folded() {
		a.sidebarOpen.Set(true)
	}
}

func (a *App) closeSidebar() {
	a.sidebarOpen.Set(false)
	a.focusRow = ""
}

// followFold closes the sidebar over the page once it stands beside it.
func (a *App) followFold() {
	ui.Watch(a.folded, func(folded, _ bool) {
		if !folded {
			a.closeSidebar()
		}
	})
}

// sayHiddenSidebarError repeats an error that only the sidebar shows while the
// sidebar is folded away.
func (a *App) sayHiddenSidebarError() {
	if a.sidebarErr == a.sidebarSaid {
		return
	}
	a.sidebarSaid = a.sidebarErr
	if a.sidebarErr != "" && a.folded() && !a.sidebarOpen.Peek() {
		a.fail(a.sidebarErr)
	}
}

// nav is the sidebar, or the pages of Settings in its place.
func (a *App) nav() {
	ui.Show(live(a, func() bool { return a.page == pageSettings }), a.settingsNav, a.sidebar)
}

// sidebarTip is a label with the keys that do it.
func (a *App) sidebarTip(label string) func() string {
	return live(a, func() string { return a.withKeys(label, CmdToggleSidebar) })
}

// sidebarButton brings the folded sidebar back.
func (a *App) sidebarButton() ui.Element {
	return iconButton(iconPanelLeft, "Show sidebar").Tooltip(a.sidebarTip("Show sidebar")).OnClick(a.do(a.toggleSidebar))
}

// toggleSidebar shows or hides the sidebar: over the page in a narrow window,
// else beside it.
func (a *App) toggleSidebar() {
	switch {
	case a.sidebarOpen.Peek():
		a.closeSidebar()
	case a.slim():
		a.openSidebar()
	default:
		a.prefs.SidebarHidden = !a.prefs.SidebarHidden
		a.sidebarHidden.Set(a.prefs.SidebarHidden)
		a.savePrefs("The sidebar")
	}
}

// escapeInSidebar ends the rename, then the selection, before Escape closes
// the sidebar over the page.
func (a *App) escapeInSidebar() bool {
	switch {
	case a.rename.id != "":
		a.do(func() { a.rename.id = "" })()
	case len(a.picks.ids) > 0:
		a.do(a.clearPicks)()
	default:
		return false
	}
	return true
}

// sidebarOverlay is the folded sidebar, over the left of the page.
func (a *App) sidebarOverlay() {
	sideSheet(a.sidebarOpen, "Sidebar", a.sidebarWidth.Get, a.escapeInSidebar, func() {
		// A dialog keeps the keys from the window behind it, shortcuts too.
		a.shortcuts()
		a.nav()
	})
}
