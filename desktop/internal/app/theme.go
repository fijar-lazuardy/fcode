package app

import (
	"slices"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// palette holds the T3 web tokens (apps/web/src/index.css before the web app
// was deleted) that ui.Theme has no field for. They follow light and dark.
type palette struct {
	sidebar      style.Color // sidebar background
	sidebarHover style.Color
	sidebarPick  style.Color // the selected sidebar row
	card         style.Color // composer, cards, popovers
	message      style.Color // the user's message bubble
	input        style.Color // field and composer borders
	subtle       style.Color // third-level text: hints, timestamps
}

var pal = palette{
	sidebar:      style.LightDark(style.Hex("#fafafa"), style.Hex("#111111")),
	sidebarHover: style.LightDark(style.Hex("#f4f4f5"), style.RGBA(255, 255, 255, 0.04)),
	sidebarPick:  style.LightDark(style.Hex("#ffffff"), style.RGBA(255, 255, 255, 0.07)),
	card:         style.LightDark(style.Hex("#ffffff"), style.Hex("#111111")),
	message:      style.LightDark(style.Hex("#ebebed"), style.Hex("#1e1e1e")),
	input:        style.LightDark(style.Hex("#d4d4d8"), style.RGBA(255, 255, 255, 0.11)),
	subtle:       style.LightDark(style.Hex("#a1a1aa"), style.Hex("#737373")),
}

const themeRadius = 8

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
	t.Radius = themeRadius
	t.ScrollbarWidth = 6
	return &t
}

// ghostRow is a full-width sidebar action: icon and label, a background only
// on hover or while active, which it follows.
func ghostRow[V ui.StringValue](icon *ui.SVG, label V, active func() bool) ui.Element {
	fg := func() style.Color {
		if active() {
			return style.Palette.Text
		}
		return style.Palette.TextMuted
	}
	return ui.ButtonBase().Label(label).
		Style(style.Padding(6, 10), style.Radius(themeRadius), style.Gap(8), style.Align(style.Center), style.Justify(style.Start), lit(active, pal.sidebarPick, pal.sidebarHover)).
		Children(func() {
			ui.Icon(icon).Style(style.FontSize(15), style.TextColor(fg))
			ui.Text(label).Style(style.TextColor(fg))
		})
}

// caret colors the caret of the text fields inside an element. A popover does
// not inherit it from the window, so those with fields set it again.
var caret = style.CaretColor(style.Palette.Accent)

// never is ghostRow's active for a row that is never lit.
func never() bool { return false }

// lit paints an element's background while on holds, else while hovered.
func lit(on func() bool, active, hover style.Color) style.Attr {
	return style.Dynamic(func() style.Attr {
		if on() {
			return style.Background(active)
		}
		return style.Hover(style.Background(hover))
	})
}

// card is a raised box: composer, approval and settings groups.
func card() ui.Element {
	return ui.Column().Style(style.Radius(12), style.Background(pal.card), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Shadow(style.BoxShadow{Y: 1, Blur: 2, Color: style.RGBA(0, 0, 0, 0.05)}))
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
func fitWindow(w float32) func() style.Length {
	size := ui.Current().Size()
	return func() style.Length { return style.Length(min(w, size.Get().Width-8)) }
}

// segmented is ui.Segmented on a zinc track, so the white chosen segment
// stands out from it as T3's tabs do. Segments that do not fit go on a next line.
func segmented(selected *ui.Signal[int], labels ...string) *ui.ChoiceElement {
	s := ui.Segmented(selected, labels...)
	s.Style(style.Wrap(true), style.Shrink(1), style.Dynamic(func() style.Attr {
		if ui.Current().Theme().Dark {
			return style.Attr{}
		}
		return style.Background(style.Palette.SurfaceHover)
	}))
	for i := range labels {
		s.Choice(i).Style(style.Padding(4, 8))
	}
	return s
}

// iconButton is a quiet square button showing only an icon.
func iconButton[V ui.StringValue](icon *ui.SVG, label V) ui.Element {
	return toggleIconButton(icon, label, never)
}

// toggleIconButton is a quiet icon button that stays lit while active.
func toggleIconButton[V ui.StringValue](icon *ui.SVG, label V, active func() bool) ui.Element {
	return ui.ButtonBase().Label(label).Tooltip(label).
		Style(style.Padding(6), style.Radius(8), lit(active, style.Palette.SurfacePressed, style.Palette.SurfacePressed)).
		Children(func() {
			ui.Icon(icon).Style(style.FontSize(16), style.TextColor(func() style.Color {
				if active() {
					return style.Palette.Text
				}
				return style.Palette.TextMuted
			}))
		})
}

// roundButton is the composer's send or stop button.
func roundButton(icon *ui.SVG, label string, enabled, busy func() bool) ui.Element {
	pick := func(on, off style.Color) func() style.Color {
		return func() style.Color {
			if enabled() {
				return on
			}
			return off
		}
	}
	return ui.ButtonBase().Label(label).Tooltip(label).Disabled(func() bool { return !enabled() }).
		Style(style.Width(32), style.Height(32), style.Radius(999), style.Align(style.Center), style.Justify(style.Center),
			style.Background(pick(style.Palette.Text, style.Palette.SurfacePressed))).
		Children(func() {
			ui.Show(busy, func() { ui.Spinner() }, func() {
				ui.Icon(icon).Style(style.FontSize(16), style.TextColor(pick(style.Palette.Background, style.Palette.TextMuted)))
			})
		})
}

// keepFocus gives the focus back to one of els once busy ends, as disabling
// takes it away. Call what it returns before busy begins.
func keepFocus(busy func() bool, els ...ui.Element) func() {
	held := -1
	ui.Watch(busy, func(on, _ bool) {
		if !on && held >= 0 {
			els[held].Focus()
			held = -1
		}
	})
	return func() {
		held = slices.IndexFunc(els, ui.Element.Focused)
	}
}

// dangerButton is the button that goes through with what cannot be undone.
func dangerButton(label string) ui.Element {
	red, hover, pressed := style.Hex("#dc2626"), style.Hex("#b91c1c"), style.Hex("#991b1b")
	return ui.Button(label).Style(style.TextColor(style.Hex("#ffffff")), style.Background(red), style.BorderColor(red),
		style.Hover(style.Background(hover)), style.Pressed(style.Background(pressed)))
}
