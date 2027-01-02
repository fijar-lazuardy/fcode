package app

// The window has no title bar of the system's: the top of the sidebar and of
// the page take its place, and move the window.

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// WindowControls are what the window buttons do.
type WindowControls struct {
	Minimize, ToggleMaximize, Close func()
}

// TitleBarHeight is the bar's height, which macOS centers its buttons in.
const TitleBarHeight = topBarH

const (
	topBarH = 40
	// windowButtonW is the width of each window button, which are as high as
	// the bar.
	windowButtonW = 40
	// barInset lines a button's icon up with those of the sidebar's rows.
	barInset = 10
)

// windowState is what the window buttons and the bar follow.
type windowState struct{ maximized, inactive *ui.Signal[bool] }

// SetWindowState says whether the window is maximized and has the focus.
func (a *App) SetWindowState(maximized, focused bool) {
	a.window.maximized.Set(maximized)
	a.window.inactive.Set(!focused)
}

// barInk fades what it styles while another app is in front. Dots and the
// ring keep their colors, as they say something.
func (a *App) barInk() s.Attr {
	return s.Dynamic(func() s.Attr {
		if a.window.inactive.Get() {
			return s.Opacity(0.5)
		}
		return s.Opacity(1)
	})
}

// barTight reports that the thread's bar has next to no room for its title:
// the thread menu then has the pull requests and the issues.
func (a *App) barTight() bool {
	return a.mainWidth() < 560*max(1, textScale.Get())
}

// barFrame is the height, the line below and the handle of a bar at the top
// of the window.
func barFrame() ui.Element {
	return ui.Row().DragWindow().Style(tall(topBarH), s.Align(s.Stretch), s.NoShrink(true),
		s.BorderWidth(0, 0, 1, 0), s.BorderColor(s.Palette.Border))
}

// windowBar is the top of the page, ending in the window buttons.
func (a *App) windowBar(gap func() float32, children func()) {
	system := ui.Current().TitleBar() // the room of macOS's buttons, else zero
	barFrame().Children(func() {
		ui.Row().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Align(s.Center), s.Gap(gap), s.Dynamic(func() s.Attr {
			left, right := float32(16), float32(8)
			if a.folded() {
				left = system.Get().Left + barInset
			}
			if a.opts.Controls != nil {
				right = 12
			}
			return s.Of(s.PaddingLeft(left), s.PaddingRight(right))
		})).Children(children)
		a.windowButtons()
	})
}

// plainBar is the windowBar of a page without a header of its own.
func (a *App) plainBar() {
	a.windowBar(func() float32 { return 0 }, func() {
		ui.Show(live(a, a.folded), func() { a.sidebarButton().Style(a.barInk()) })
	})
}

// sidebarHead is the top of the sidebar.
func (a *App) sidebarHead() {
	system := ui.Current().TitleBar()
	barFrame().Style(s.Align(s.Center), s.Gap(8), s.PaddingRight(8), s.Dynamic(func() s.Attr {
		return s.PaddingLeft(system.Get().Left + barInset)
	})).Children(func() {
		iconButton(iconPanelLeft, "Hide sidebar").Tooltip(a.sidebarTip("Hide sidebar")).Style(a.barInk()).OnClick(a.do(a.toggleSidebar))
		ui.Row().Style(s.Gap(8), s.Align(s.Center), s.MinWidth(0), a.barInk()).Children(func() {
			ui.Icon(iconLokal).Style(iconSize(20), s.NoShrink(true))
			ui.Text("Lokal").Style(textBody, semibold, s.SingleLine(true), s.MinWidth(0), s.Shrink(1))
		})
	})
}

// windowButtons are minimize, maximize and close, where the system does not
// draw them.
func (a *App) windowButtons() {
	do := a.opts.Controls
	if do == nil {
		return
	}
	button := func(label string, icon *ui.SVG, look, ink s.Attr, run func()) ui.Element {
		// Without a corner or a gap, so that the window's own corner closes it.
		return ui.ButtonBase().Group().Label(label).Tooltip(label).FocusRing(false).
			Style(s.Width(func() float32 {
				if a.barTight() {
					return windowButtonW
				}
				return windowButtonW * textScale.Get()
			}), s.NoShrink(true), s.Radius(0), s.Align(s.Center), s.Justify(s.Center), look).
			Children(func() {
				ui.Icon(icon).Style(iconSize(16), s.TextColor(s.Palette.TextMuted), ink, a.barInk())
			}).
			OnClick(run)
	}
	lit := s.GroupHover(s.TextColor(s.Palette.Text))
	ui.Row().Style(s.NoShrink(true), s.Align(s.Stretch)).Children(func() {
		button("Minimize", iconMinus, openLook(), lit, do.Minimize)
		ui.DynamicOn(a.window.maximized.Get, func(maximized bool) {
			label, icon := "Maximize", iconSquare
			if maximized {
				label, icon = "Restore", iconCopy
			}
			button(label, icon, openLook(), lit, do.ToggleMaximize).MaximizeButton()
		})
		red := s.Of(s.Hover(s.Background(s.Palette.Danger)), s.Pressed(s.Background(s.Palette.Danger.Alpha(0.85))))
		button("Close window", iconX, red, s.GroupHover(s.TextColor(s.Palette.Background)), do.Close)
	})
}
