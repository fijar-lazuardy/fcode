package app

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	// palette holds the T3 web tokens (apps/web/src/index.css before the web app
	// was deleted) that ui.Theme has no field for.
)

type palette struct {
	sidebar      style.Color // sidebar background
	sidebarHover style.Color
	sidebarPick  style.Color // the selected sidebar row
	card         style.Color // composer, cards, popovers
	message      style.Color // the user's message bubble
	input        style.Color // field and composer borders
	subtle       style.Color // third-level text: hints, timestamps
}

var (
	lightPalette = palette{
		sidebar:      style.Hex("#fafafa"),
		sidebarHover: style.Hex("#f4f4f5"),
		sidebarPick:  style.Hex("#ffffff"),
		card:         style.Hex("#ffffff"),
		message:      style.Hex("#ebebed"),
		input:        style.Hex("#d4d4d8"),
		subtle:       style.Hex("#a1a1aa"),
	}
	darkPalette = palette{
		sidebar:      style.Hex("#111111"),
		sidebarHover: style.RGBA(255, 255, 255, 0.04),
		sidebarPick:  style.RGBA(255, 255, 255, 0.07),
		card:         style.Hex("#111111"),
		message:      style.Hex("#1e1e1e"),
		input:        style.RGBA(255, 255, 255, 0.11),
		subtle:       style.Hex("#737373"),
	}
)

type themeKey struct {
	dark     bool
	fontSize float32
}

func pal() *palette {
	c := ui.Current()
	if c.Theme().Dark {
		return &darkPalette
	}
	return &lightPalette
}

// fcodeTheme turns the system's light or dark theme into T3's zinc look,
// keeping the desktop's text scale.
func fcodeTheme(base *ui.Theme) *ui.Theme {
	t := *base
	if base.Dark {
		t.Background = style.Hex("#000000")
		t.Surface = style.Hex("#141414")
		t.SurfaceHover = style.Hex("#1f1f1f")
		t.SurfacePressed = style.Hex("#262626")
		t.Border = style.RGBA(255, 255, 255, 0.08)
		t.Text = style.Hex("#f5f5f5")
		t.TextMuted = style.Hex("#a3a3a3")
		t.Danger = style.Hex("#f87171")
		t.Warning = style.Hex("#fbbf24")
		t.Success = style.Hex("#34d399")
		t.Scrollbar = style.RGBA(255, 255, 255, 0.2)
		t.Inverse, t.InverseText = style.Hex("#262626"), style.Hex("#f5f5f5")
		t = *t.WithAccent(style.Oklch(0.571, 0.21, 264))
	} else {
		t.Background = style.Hex("#fcfcfc")
		t.Surface = style.Hex("#ffffff")
		t.SurfaceHover = style.Hex("#f4f4f5")
		t.SurfacePressed = style.Hex("#e4e4e7")
		t.Border = style.Hex("#e4e4e7")
		t.Text = style.Hex("#18181b")
		t.TextMuted = style.Hex("#71717a")
		t.Danger = style.Hex("#dc2626")
		t.Warning = style.Hex("#d97706")
		t.Success = style.Hex("#059669")
		t.Scrollbar = style.RGBA(0, 0, 0, 0.18)
		t = *t.WithAccent(style.Oklch(0.488, 0.217, 264))
	}
	t.Radius = 8
	t.ScrollbarWidth = 6
	return &t
}

// ghostRow is a full-width sidebar action: icon and label, a background only
// on hover.
func ghostRow(icon *ui.SVG, label string, active bool) ui.Element {
	c := ui.Current()
	t, p := c.Theme(), pal()
	b := ui.ButtonBase().Label(label).Style(style.Padding(6, 10), style.Radius(t.Radius), style.Gap(8), style.Align(style.Center), style.Justify(style.Start))
	fg := style.Palette.TextMuted
	// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
	switch {
	case active:
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		b.Background(p.sidebarPick)
		fg = style.Palette.Text
	case b.Hovered():
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		b.Background(p.sidebarHover)
	}
	b.Children(func() {
		ui.Icon(icon).Style(style.FontSize(15), style.TextColor(fg))
		ui.Text(label).Style(style.TextColor(fg))
	})
	return b
}

// card is a raised box: composer, approval and settings groups.
func card() ui.Element {
	c := ui.Current()
	t, p := c.Theme(), pal()
	// TODO(mygo 1.0): .Background(p.card) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	return ui.Column().Style(style.Radius(12), style.Background(p.card), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Shadow(style.BoxShadow{X: 0, Y: 1, Blur: 2, Spread: 0, Color: style.RGBA(0, 0, 0, 0.05)}))
}

// sectionLabel heads a group of settings, below a page title.
func sectionLabel(text string) ui.Element {
	return ui.Text(text).Style(style.FontSize(13), style.FontWeight(600), style.TextColor(style.Palette.TextMuted))
}

// contentWidth is T3's reading width for the timeline and the composer.
const contentWidth = 780

// centered holds a column at most contentWidth wide in the middle of the page.
func centered(children func()) ui.Element {
	return ui.Row().Style(style.Justify(style.Center)).Children(func() {
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.MaxWidth(contentWidth)).Children(children)
	})
}

// fitWindow is the width of a popover meant to be w wide: a window too narrow
// for it gets one between the margins of 4 that MyGo keeps around popovers.
func fitWindow(w float32) float32 {
	c := ui.Current()
	// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
	winW, _ := c.Size()
	return min(w, winW-8)
}

// segmented is ui.Segmented on a zinc track, so the white chosen segment
// stands out from it as T3's tabs do. Segments that do not fit go on a next line.
func segmented(selected *int, labels ...string) ui.Element {
	c := ui.Current()
	t := c.Theme()
	s := ui.Segmented(selected, labels...).Style(style.Wrap(true), style.Shrink(1))
	if !t.Dark {
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		s.Background(style.Palette.SurfaceHover)
	}
	return s
}
