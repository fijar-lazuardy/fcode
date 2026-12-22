package app

import "github.com/egoist/mygo/ui"

// palette holds the T3 web tokens (apps/web/src/index.css before the web app
// was deleted) that ui.Theme has no field for.
type palette struct {
	sidebar      ui.Color // sidebar background
	sidebarHover ui.Color
	sidebarPick  ui.Color // the selected sidebar row
	card         ui.Color // composer, cards, popovers
	message      ui.Color // the user's message bubble
	input        ui.Color // field and composer borders
	subtle       ui.Color // third-level text: hints, timestamps
}

var (
	lightPalette = palette{
		sidebar:      ui.Hex("#fafafa"),
		sidebarHover: ui.Hex("#f4f4f5"),
		sidebarPick:  ui.Hex("#ffffff"),
		card:         ui.Hex("#ffffff"),
		message:      ui.Hex("#ebebed"),
		input:        ui.Hex("#d4d4d8"),
		subtle:       ui.Hex("#a1a1aa"),
	}
	darkPalette = palette{
		sidebar:      ui.Hex("#111111"),
		sidebarHover: ui.RGBA(255, 255, 255, 0.04),
		sidebarPick:  ui.RGBA(255, 255, 255, 0.07),
		card:         ui.Hex("#111111"),
		message:      ui.Hex("#1e1e1e"),
		input:        ui.RGBA(255, 255, 255, 0.11),
		subtle:       ui.Hex("#737373"),
	}
)

type themeKey struct {
	dark     bool
	fontSize float32
}

func pal(c *ui.Context) *palette {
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
		t.Background = ui.Hex("#000000")
		t.Surface = ui.Hex("#141414")
		t.SurfaceHover = ui.Hex("#1f1f1f")
		t.SurfacePressed = ui.Hex("#262626")
		t.Border = ui.RGBA(255, 255, 255, 0.08)
		t.Text = ui.Hex("#f5f5f5")
		t.TextMuted = ui.Hex("#a3a3a3")
		t.Danger = ui.Hex("#f87171")
		t.Warning = ui.Hex("#fbbf24")
		t.Success = ui.Hex("#34d399")
		t.Scrollbar = ui.RGBA(255, 255, 255, 0.2)
		t.Inverse, t.InverseText = ui.Hex("#262626"), ui.Hex("#f5f5f5")
		t = *t.WithAccent(ui.Oklch(0.571, 0.21, 264))
	} else {
		t.Background = ui.Hex("#fcfcfc")
		t.Surface = ui.Hex("#ffffff")
		t.SurfaceHover = ui.Hex("#f4f4f5")
		t.SurfacePressed = ui.Hex("#e4e4e7")
		t.Border = ui.Hex("#e4e4e7")
		t.Text = ui.Hex("#18181b")
		t.TextMuted = ui.Hex("#71717a")
		t.Danger = ui.Hex("#dc2626")
		t.Warning = ui.Hex("#d97706")
		t.Success = ui.Hex("#059669")
		t.Scrollbar = ui.RGBA(0, 0, 0, 0.18)
		t = *t.WithAccent(ui.Oklch(0.488, 0.217, 264))
	}
	t.Radius = 8
	t.ScrollbarWidth = 6
	return &t
}

// ghostRow is a full-width sidebar action: icon and label, a background only
// on hover.
func ghostRow(c *ui.Context, icon *ui.SVG, label string, active bool) ui.Element {
	t, p := c.Theme(), pal(c)
	b := ui.ButtonBase(c).Label(label).Padding(6, 10).Radius(t.Radius).Gap(8).AlignItems(ui.Center).Justify(ui.Start)
	fg := t.TextMuted
	switch {
	case active:
		b.Background(p.sidebarPick)
		fg = t.Text
	case b.Hovered():
		b.Background(p.sidebarHover)
	}
	b.Children(func() {
		ui.Icon(c, icon).FontSize(15).TextColor(fg)
		ui.Text(c, label).TextColor(fg)
	})
	return b
}

// card is a raised box: composer, approval and settings groups.
func card(c *ui.Context) ui.Element {
	t, p := c.Theme(), pal(c)
	return ui.Column(c).Radius(12).Background(p.card).Border(1, t.Border).Shadow(0, 1, 2, 0, ui.RGBA(0, 0, 0, 0.05))
}

// sectionLabel heads a group of settings, below a page title.
func sectionLabel(c *ui.Context, text string) ui.Element {
	return ui.Text(c, text).FontSize(13).FontWeight(600).TextColor(c.Theme().TextMuted)
}

// contentWidth is T3's reading width for the timeline and the composer.
const contentWidth = 780

// centered holds a column at most contentWidth wide in the middle of the page.
func centered(c *ui.Context, children func()) ui.Element {
	return ui.Row(c).Justify(ui.Center).Children(func() {
		ui.Column(c).Grow(1).MinWidth(0).MaxWidth(contentWidth).Children(children)
	})
}

// fitWindow is the width of a popover meant to be w wide: a window too narrow
// for it gets one between the margins of 4 that MyGo keeps around popovers.
func fitWindow(c *ui.Context, w float32) float32 {
	winW, _ := c.Size()
	return min(w, winW-8)
}

// segmented is ui.Segmented on a zinc track, so the white chosen segment
// stands out from it as T3's tabs do. Segments that do not fit go on a next line.
func segmented(c *ui.Context, selected *int, labels ...string) ui.Element {
	t := c.Theme()
	s := ui.Segmented(c, selected, labels...).Wrap().Shrink(1)
	if !t.Dark {
		s.Background(t.SurfaceHover)
	}
	return s
}
