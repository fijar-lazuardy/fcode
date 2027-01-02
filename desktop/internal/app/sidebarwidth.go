package app

import (
	"time"

	"github.com/egoist/mygo/ui"
)

const (
	sidebarW    = 240 // until the user drags it
	sidebarMinW = 200
	sidebarMaxW = 360
	mainMinW    = 440 // the top bar needs it
)

var sidebarLimits = ui.SplitLimits{FirstMin: sidebarMinW, FirstMax: sidebarMaxW, SecondMin: mainMinW}

// savedSidebarWidth is the width to show for what settings.json holds. The
// file keeps what it had until the divider is dragged.
func savedSidebarWidth(w float32) float32 {
	if w <= 0 {
		return sidebarW
	}
	return min(max(w, sidebarMinW), sidebarMaxW)
}

// sidebarRoom is the width the sidebar takes of the window.
func (a *App) sidebarRoom() float32 {
	if a.folded() {
		return 0
	}
	return min(a.sidebarWidth.Get(), a.refs.window.Size().Get().Width-mainMinW)
}

// mainWidth is the width inside the page.
func (a *App) mainWidth() float32 {
	w := a.refs.window.Size().Get().Width
	if a.folded() {
		return w
	}
	return w - a.sidebarRoom() - 1 // the line between
}

// keepSidebarWidth saves what the divider is dragged to. A double click on it
// goes back to the usual width.
func (a *App) keepSidebarWidth() {
	ui.Watch(a.sidebarWidth.Get, func(w, _ float32) {
		if w == a.sidebarShown {
			return
		}
		a.sidebarShown = w
		if w == sidebarW {
			a.prefs.SidebarWidth = 0
		} else {
			a.prefs.SidebarWidth = w
		}
		a.saveSidebarSoon()
	})
}

// saveSidebarSoon writes the settings once a drag has paused, not at each move.
func (a *App) saveSidebarSoon() {
	if a.sidebarUnsaved {
		return
	}
	a.sidebarUnsaved = true
	a.opts.after(500*time.Millisecond, func() { a.post(a.flushSidebarWidth) })
}

func (a *App) flushSidebarWidth() {
	if a.sidebarUnsaved {
		a.sidebarUnsaved = false
		a.savePrefs("The sidebar width")
	}
}
