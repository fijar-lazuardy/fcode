package app

import (
	"time"

	"github.com/egoist/mygo/ui"
)

const (
	sidebarNarrowW = 260
	sidebarWideW   = 340
	// Saved widths are kept within what a divider can be dragged to.
	sidebarMinW = 40
	sidebarMaxW = 800
	// sidebarAutoMark is what a double click on the divider asks for: the
	// split can only name a size, and a drag, which moves by fractions of a
	// pixel at most, does not land on this one.
	sidebarAutoMark = 40.0123
)

// autoSidebarWidth is the sidebar's width until the user drags it: it grows
// from a window 1100 wide to one 1600 wide.
func autoSidebarWidth(window float32) float32 {
	return min(max(sidebarNarrowW+(window-1100)*(sidebarWideW-sidebarNarrowW)/500, sidebarNarrowW), sidebarWideW)
}

// sidebarLimits keeps a wide sidebar from crowding out a smaller window,
// without forgetting its width.
func sidebarLimits(room float32) ui.SplitLimits {
	return ui.SplitLimits{FirstMax: min(max(sidebarWideW, room-360), sidebarMaxW)}
}

// sidebarRoom is the width the sidebar takes of the window.
func (a *App) sidebarRoom() float32 {
	return min(a.sidebarWidth.Get(), sidebarLimits(a.refs.window.Size().Get().Width).FirstMax)
}

// mainWidth is the width inside the page's panel.
func (a *App) mainWidth() float32 {
	w := a.refs.window.Size().Get().Width
	return w - a.sidebarRoom() - panelMargin(w) - 2
}

// keepSidebarWidth follows the window until the divider is dragged, and saves
// what it was dragged to.
func (a *App) keepSidebarWidth(c *ui.Context) {
	size := c.Size()
	follow := func() {
		a.sidebarShown = autoSidebarWidth(size.Peek().Width)
		a.sidebarWidth.Set(a.sidebarShown)
	}
	ui.Watch(func() float32 { return autoSidebarWidth(size.Get().Width) }, func(_, _ float32) {
		if a.prefs.SidebarWidth == 0 {
			follow()
		}
	})
	ui.Watch(a.sidebarWidth.Get, func(w, _ float32) {
		if w == a.sidebarShown {
			return
		}
		if w == sidebarAutoMark {
			a.prefs.SidebarWidth = 0
			follow()
		} else {
			a.sidebarShown, a.prefs.SidebarWidth = w, w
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
