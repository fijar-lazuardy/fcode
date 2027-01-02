package app

// The shared menus, popovers and rows. Screens use these rather than MyGo's
// widgets, so that every popup and list has one look.

import (
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// popupLook is the frame of every popup. It scrolls where the window has no
// room for all of it.
var popupLook = style.Of(style.Radius(12), style.Background(pal.popup), style.BorderWidth(1), style.BorderColor(style.Palette.Border),
	style.Shadow(popupShadow), style.Overflow(style.Scroll))

// menu is a menu being built. It is MyGo's ui.Menu with rows of our own, as
// those of ui.Menu hold their check marks on the left.
type menu struct{ entries []*menuEntry }

type menuEntry struct {
	label         string
	icon          *ui.SVG
	shortcut      ui.KeyShortcut
	on            *bool // nil for an action, else whether the choice is made
	off, red      bool
	run           func()
	sub           *menu
	separatorOnly bool
	caption       bool // names the part of a flattened submenu
}

// item adds a row; icon may be nil.
func (m *menu) item(icon *ui.SVG, label string) *menuEntry {
	it := &menuEntry{icon: icon, label: label}
	m.entries = append(m.entries, it)
	return it
}

func (m *menu) separator() { m.entries = append(m.entries, &menuEntry{separatorOnly: true}) }

func (m *menu) submenu(icon *ui.SVG, label string, build func(*menu)) {
	sub := &menu{}
	build(sub)
	m.item(icon, label).sub = sub
}

func (it *menuEntry) onClick(fn func()) *menuEntry { it.run = fn; return it }
func (it *menuEntry) disabled(off bool) *menuEntry { it.off = off; return it }
func (it *menuEntry) danger() *menuEntry           { it.red = true; return it }

// keys shows the shortcut doing the same, which the view handles itself.
func (it *menuEntry) keys(k ui.KeyShortcut) *menuEntry { it.shortcut = k; return it }

// chosen makes the row one of a choice, with a check at its right while on.
func (it *menuEntry) chosen(on bool) *menuEntry { it.on = &on; return it }

// contextMenu gives el a menu that a right-click, the menu key or Shift+F10
// opens. build runs as it opens, and a menu it leaves empty does not show.
func contextMenu(el ui.Element, build func(*menu)) ui.Element {
	parts := ui.ContextMenuBase(el, ui.NewSignal(false))
	parts.Popup(func(panel ui.Element) { showMenu(parts, panel, build) })
	return el
}

// menuButton makes trigger open a menu 6 from it, lined up as align says. open,
// when not nil, is whether it shows.
func menuButton(trigger ui.Element, align style.Alignment, open *ui.Signal[bool], build func(*menu)) ui.Element {
	if open == nil {
		open = ui.NewSignal(false)
	}
	parts := trigger.MenuBase(open)
	parts.Popup(func(panel ui.Element) { showMenu(parts, panel, build) }, ui.Placement{Align: align, Offset: 6})
	return trigger
}

func showMenu(parts *ui.MenuParts, panel ui.Element, build func(*menu)) {
	m := &menu{}
	ui.Untrack(func() bool { build(m); return true })
	if len(m.entries) == 0 {
		ui.Current().Post(parts.Close)
		return
	}
	drawMenu(parts, panel, m)
}

func drawMenu(parts *ui.MenuParts, panel ui.Element, m *menu) {
	panel.Style(popupLook, style.Padding(4), style.Gap(listGap), style.MinWidth(scaled(200)), style.MaxWidth(fitWindow(420)))
	// A window too narrow for two menus side by side lists a submenu's items
	// here: MyGo would put part of it outside the window.
	flat := ui.Current().Size().Peek().Width < 640*textScale.Peek()
	entries := m.entries
	if flat {
		entries = flatten(entries)
	}
	icons := false
	for _, it := range entries {
		icons = icons || it.icon != nil
	}
	line, rows := false, 0
	for _, it := range entries {
		if it.separatorOnly {
			line = rows > 0
			continue
		}
		if line {
			parts.Separator().Style(style.Height(1), style.Margin(4, 0), style.NoShrink(true), style.Background(style.Palette.Border))
			line = false
		}
		rows++
		if it.caption {
			ui.Text(it.label).Style(textSmall, style.Padding(4, 8), style.NoShrink(true), style.TextColor(style.Palette.TextMuted))
			continue
		}
		var row ui.Element
		if it.sub != nil {
			sub := parts.Submenu()
			row = sub.Trigger
			sub.Popup(func(panel ui.Element) { drawMenu(sub, panel, it.sub) })
		} else {
			row = parts.Item()
			if it.run != nil {
				row.OnClick(it.run)
			}
		}
		drawMenuRow(row, it, icons)
	}
}

// flatten turns each submenu into a captioned part of its menu.
func flatten(entries []*menuEntry) (out []*menuEntry) {
	for _, it := range entries {
		if it.sub == nil {
			out = append(out, it)
			continue
		}
		out = append(out, &menuEntry{separatorOnly: true}, &menuEntry{caption: true, label: it.label})
		out = append(out, flatten(it.sub.entries)...)
		out = append(out, &menuEntry{separatorOnly: true})
	}
	return out
}

func drawMenuRow(row ui.Element, it *menuEntry, icons bool) {
	ink, iconInk := style.Palette.Text, style.Palette.TextMuted
	if it.red {
		ink, iconInk = style.Palette.Danger, style.Palette.Danger
	}
	row.Label(it.label).Disabled(it.off).FocusRing(false).
		Style(tall(32), style.NoShrink(true), style.Padding(0, 8), style.Gap(8), style.Align(style.Center), style.Radius(8),
			style.Focused(style.Background(style.Palette.SurfaceHover)), style.Pressed(style.Background(style.Palette.SurfacePressed)))
	if it.on != nil {
		row.Role(ui.RoleMenuItemRadio).Checked(*it.on)
		if *it.on {
			// It stays grey as chosen under the pointer too, so a ring says
			// where the keyboard is.
			pressed := style.Background(style.Palette.SurfacePressed)
			row.FocusRing(true).FocusRingOffset(-2).Style(pressed, style.Hover(pressed), style.Focused(pressed))
		}
	}
	if !it.shortcut.IsZero() {
		row.KeyShortcuts(it.shortcut.Mods, it.shortcut.Key)
	}
	row.Children(func() {
		if icons {
			ui.Box().Style(style.Width(scaled(16)), style.NoShrink(true)).Children(func() {
				if it.icon != nil {
					ui.Icon(it.icon).Style(iconSize(16), style.TextColor(iconInk))
				}
			})
		}
		ui.Text(it.label).Style(textControl, style.SingleLine(true), style.Grow(1), style.Shrink(1), style.MinWidth(0), style.TextColor(ink))
		switch {
		case it.sub != nil:
			ui.Icon(iconChevron).Style(iconSize(12), style.Rotate(-90), style.TextColor(style.Palette.TextMuted))
		case it.on != nil:
			// The room is kept, so that choosing does not change the width.
			ui.Box().Style(style.Width(scaled(16)), style.NoShrink(true)).Children(func() {
				if *it.on {
					ui.Icon(iconCheck).Style(iconSize(16), style.TextColor(ink))
				}
			})
		case !it.shortcut.IsZero():
			ui.Text(keysText(it.shortcut)).Style(style.Font(monoFont), textSmall, style.NoWrap(true), style.TextColor(pal.textFaint))
		}
	})
}

// listRow is a row of a list or popover, 32 high or more for two lines, grey
// under the pointer and while selected holds. The caller draws its content.
func listRow[V ui.StringValue](label V, selected ...func() bool) ui.Element {
	on := never
	if len(selected) > 0 && selected[0] != nil {
		on = selected[0]
	}
	return ui.ButtonBase().Label(label).
		Style(tall(32), style.Padding(4, 8), style.Gap(8), style.Radius(8), style.Align(style.Center), style.Justify(style.Start),
			lit(on, style.Palette.SurfacePressed, style.Palette.SurfaceHover))
}

// textRow is a listRow that shows only its label.
func textRow(label string) ui.Element {
	r := listRow(label)
	r.Children(func() { ui.Text(label).Style(textControl, style.SingleLine(true), style.Grow(1), style.MinWidth(0)) })
	return r
}

// sidebarRow is a row of the sidebar or Settings: an icon and a label, grey
// while active.
func sidebarRow[V ui.StringValue](icon *ui.SVG, label V, active func() bool) ui.Element {
	fg := func() style.Color {
		if active() {
			return style.Palette.Text
		}
		return style.Palette.TextMuted
	}
	return listRow(label, active).Children(func() {
		ui.Icon(icon).Style(iconSize(16), style.TextColor(fg))
		ui.Text(label).Style(style.TextColor(fg))
	})
}

// checkMark stands at the right of a row that is the choice made.
func checkMark(on func() bool) {
	ui.Show(on, func() { ui.Icon(iconCheck).Style(iconSize(16), style.NoShrink(true)) })
}

// chipButton is a quiet button of 28 that opens a popover, grey while open.
func chipButton[V ui.StringValue](label V, open func() bool) ui.Element {
	return ui.ButtonBase().Label(label).
		Style(high(28), style.Padding(0, 8), style.Gap(8), style.Radius(8), style.Align(style.Center), style.Justify(style.Center), style.MinWidth(0),
			lit(open, style.Palette.SurfacePressed, style.Palette.SurfaceHover))
}

// chooserButton is a dropdown that opens a popover of its own.
func chooserButton[V ui.StringValue](label V, open func() bool) ui.Element {
	return ui.ButtonBase().Label(label).
		Style(dropdownLook(), style.Shrink(1), lit(open, style.Palette.SurfacePressed, style.Palette.SurfaceHover))
}

// pictureButton is a picture that opens larger. The caller styles it.
func pictureButton(label string) ui.Element {
	return ui.ButtonBase().Label(label).Style(style.Cursor(style.CursorPointer))
}

// splitPart is one half of a split button. The caller styles it.
func splitPart[V ui.StringValue](label V) ui.Element { return ui.ButtonBase().Label(label) }

// popover is a popup of w by anchor holding whatever body makes.
func popover(anchor ui.Element, open *ui.Signal[bool], w float32, place ui.Placement, body func()) {
	framedPopover(anchor, open, w, style.Of(style.Padding(4), style.Gap(listGap)), place, body)
}

// framedPopover is a popover whose inside is laid out as inner says, or by the
// body itself when it is empty.
func framedPopover(anchor ui.Element, open *ui.Signal[bool], w float32, inner style.Attr, place ui.Placement, body func()) {
	ui.PopoverBase(anchor, open, func(panel ui.Element) {
		panel.Style(popupLook, style.Width(fitWindow(w)), inner, caret)
		body()
	}, place)
}

// sideSheet is a panel of width at the left of the dimmed window, as high as
// it. It keeps the focus; Escape and a press outside close it, but escape gets
// the key first and reports whether it took it.
func sideSheet(open *ui.Signal[bool], label string, width func() float32, escape func() bool, body func()) {
	ui.DialogBase(open, func(back, panel ui.Element) {
		window := ui.Current().Size()
		back.Style(style.Justify(style.Start), style.Align(style.Start), style.Background(dimmer))
		panel.Label(label).Style(
			style.Width(func() style.Length { return style.Length(min(width(), window.Get().Width-48)) }),
			style.Height(style.Fill), style.Background(pal.sidebar), style.Shadow(popupShadow),
			style.BorderWidth(0, 1, 0, 0), style.BorderColor(style.Palette.Border), caret)
		panel.OnKey(func(k ui.KeyEvent) bool { return k.Key == ui.KeyEscape && k.Mods == 0 && escape() })
		body()
	})
}

// colorSwatches are round buttons to pick one of the named colours.
func (a *App) colorSwatches(names []string, chosen *ui.Signal[string], off func() bool) {
	ui.Row().Style(style.Wrap(true), style.Gap(4)).Children(func() {
		for _, name := range names {
			ui.ButtonBase().Label("Color "+name).Tooltip(name).Disabled(off).
				Style(style.Width(scaled(24)), high(24), style.Radius(999), style.Align(style.Center), style.Justify(style.Center), style.Background(groupColor(name))).
				Children(func() {
					ui.Show(func() bool { return chosen.Get() == name }, func() {
						ui.Icon(iconCheck).Style(iconSize(16), style.TextColor(projectCheck))
					})
				}).
				OnClick(a.do(func() { chosen.Set(name) }))
		}
	})
}

// choice is one row of a choicePanel.
type choice struct {
	key, label, detail string
	note               string // a line under the label
	icon               func()
	chosen             func() bool
	pick               func()
}

// choicesBare is the most choices a popup shows without a search field.
const choicesBare = 8

// choicePanel is a popover to pick one of choices from.
func choicePanel(anchor ui.Element, open *ui.Signal[bool], w float32, place ui.Placement, none string, choices func() []choice) {
	popover(anchor, open, w, place, func() { choiceRows(choices, none) })
}

// searchWhenMany adds a search field above a list of more than choicesBare, and
// returns what is searched for. Enter picks the first match.
func searchWhenMany(count func() int, submit func(query string)) *ui.Signal[string] {
	query := ui.NewSignal("")
	ui.Show(func() bool { return count() > choicesBare }, func() {
		field := findField(query)
		field.Placeholder("Search…").Label("Search").AutoFocus()
		if submit != nil {
			field.OnSubmit(func() { submit(query.Peek()) })
		}
	})
	return query
}

// matches reports whether every word of query is in one of texts.
func matches(query string, texts ...string) bool {
	all := strings.ToLower(strings.Join(texts, " "))
	for _, word := range strings.Fields(strings.ToLower(query)) {
		if !strings.Contains(all, word) {
			return false
		}
	}
	return true
}

// choiceRows are the rows of a popover to pick one of choices from, under a
// search field when they are many. The check is on the right.
func choiceRows(choices func() []choice, none string) {
	found := func(query string) []choice {
		var out []choice
		for _, c := range choices() {
			if matches(query, c.label, c.detail, c.note) {
				out = append(out, c)
			}
		}
		return out
	}
	query := searchWhenMany(func() int { return len(choices()) }, func(q string) {
		if f := found(q); len(f) > 0 {
			f[0].pick()
		}
	})
	shown := func() []choice { return found(query.Get()) }
	if none != "" {
		ui.Show(func() bool { return len(shown()) == 0 }, func() {
			ui.Text(none).Style(textSmall, style.TextColor(style.Palette.TextMuted), style.Padding(8))
		})
	}
	ui.ScrollView().Style(style.MaxHeight(320), style.Shrink(1), style.MinHeight(0)).Children(func() {
		ui.Column().Style(style.Gap(listGap)).Children(func() {
			ui.For(shown, func(c choice) string { return c.key }, func(c choice) {
				on := c.chosen
				if on == nil {
					on = never
				}
				listRow(c.label, on).Key(c.key).AccessSelected(on).Description(c.note).Style(style.NoShrink(true)).Children(func() {
					if c.icon != nil {
						c.icon()
					}
					ui.Column().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0)).Children(func() {
						ui.Text(c.label).Style(textControl, style.SingleLine(true))
						if c.note != "" {
							ui.Text(c.note).Style(textSmall, style.TextColor(style.Palette.TextMuted))
						}
					})
					if c.detail != "" {
						ui.Text(c.detail).Style(textSmall, style.NoWrap(true), style.TextColor(style.Palette.TextMuted))
					}
					checkMark(on)
				}).OnClick(c.pick)
			})
		})
	})
}
