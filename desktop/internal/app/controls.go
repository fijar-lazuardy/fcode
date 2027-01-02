package app

// The shared controls: buttons, fields and choosers. Screens use these rather
// than MyGo's widgets, so that every control has one look.

import (
	"slices"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// buttonOption adds to one of the buttons below.
type buttonOption func(*buttonParts)

type buttonParts struct {
	icon *ui.SVG
	busy func() bool
}

// withIcon puts an icon before the word.
func withIcon(icon *ui.SVG) buttonOption { return func(p *buttonParts) { p.icon = icon } }

// busyWhile keeps the word and shows a ring in the icon's place while busy
// holds. It does not disable the button.
func busyWhile(busy func() bool) buttonOption { return func(p *buttonParts) { p.busy = busy } }

// textButton is the frame every button with a word has: 28 high and as wide as
// its words.
func textButton[V ui.StringValue](label V, look style.Attr, ink func() style.Color, weight int, options []buttonOption) ui.Element {
	var parts buttonParts
	for _, o := range options {
		o(&parts)
	}
	return ui.ButtonBase().Label(label).
		Style(style.Width(style.Fit), high(28), style.Padding(0, 12), style.Gap(8), style.Radius(8),
			style.Align(style.Center), style.Justify(style.Center), style.BorderWidth(1), look).
		Children(func() {
			icon := func() {
				if parts.icon != nil {
					ui.Icon(parts.icon).Style(iconSize(16), style.TextColor(ink))
				}
			}
			if parts.busy != nil {
				ui.Show(parts.busy, func() { ring(ink) }, icon)
			} else {
				icon()
			}
			ui.Text(label).Style(textControl, style.FontWeight(weight), style.NoWrap(true), style.MaxLines(1), style.TextColor(ink))
		})
}

// filledLook fades a filled button under the pointer and more while pressed.
// It has no border colour of its own, which would fade twice at the edge.
func filledLook(fill style.Color) style.Attr {
	at := func(opacity float32) style.Attr {
		return style.Of(style.Background(fill.Alpha(opacity)), style.BorderColor(style.Transparent))
	}
	return style.Of(at(1), style.Hover(at(0.85)), style.Pressed(at(0.70)))
}

// openLook is what a bare button shows under the pointer and while pressed.
func openLook() style.Attr {
	return style.Of(style.Hover(style.Background(style.Palette.SurfaceHover)), style.Pressed(style.Background(style.Palette.SurfacePressed)))
}

func borderedLook() style.Attr {
	return style.Of(style.BorderColor(pal.fieldBorder), openLook())
}

func inkText() style.Color   { return style.Palette.Text }
func inkMuted() style.Color  { return style.Palette.TextMuted }
func inkDanger() style.Color { return style.Palette.Danger }

// mainButton is the next step of a view; a view has one.
func mainButton[V ui.StringValue](label V, options ...buttonOption) ui.Element {
	return textButton(label, filledLook(style.Palette.Accent), func() style.Color { return style.Palette.AccentText }, 600, options)
}

// normalButton is every other button with a word.
func normalButton[V ui.StringValue](label V, options ...buttonOption) ui.Element {
	return textButton(label, borderedLook(), inkText, 400, options)
}

// quietButton cancels, dismisses, declines or leads to more.
func quietButton[V ui.StringValue](label V, options ...buttonOption) ui.Element {
	return textButton(label, style.Of(style.BorderColor(style.Transparent), openLook()), inkMuted, 400, options)
}

// deleteButton opens the question about deleting something.
func deleteButton[V ui.StringValue](label V, options ...buttonOption) ui.Element {
	return textButton(label, borderedLook(), inkDanger, 400, options)
}

// finalDeleteButton goes through with what cannot be undone.
func finalDeleteButton[V ui.StringValue](label V, options ...buttonOption) ui.Element {
	return textButton(label, filledLook(style.Palette.Danger), func() style.Color { return style.Palette.Background }, 600, options)
}

// ring is the small turning ring of something at work.
func ring(ink func() style.Color) {
	ui.Spinner().Style(style.Width(scaled(12)), high(12), style.TextColor(ink))
}

// buttonRow holds a group of buttons at the bottom right. Give them quiet,
// normal, main.
func buttonRow(children func()) ui.Element {
	return ui.Row().Style(style.Wrap(true), style.Gap(8), style.Align(style.Center), style.Justify(style.End)).Children(children)
}

// iconButton is a quiet square button showing only an icon. Its label is its
// tooltip.
func iconButton[V ui.StringValue](icon *ui.SVG, label V) ui.Element {
	return toggleIconButton(icon, label, never)
}

// toggleIconButton is a quiet icon button that stays lit while active.
func toggleIconButton[V ui.StringValue](icon *ui.SVG, label V, active func() bool) ui.Element {
	return barButton(icon, label, nil, active)
}

// plainIconButton is a 28 by 28 button without a border, for what is drawn in
// it. Its label is its tooltip too.
func plainIconButton[V ui.StringValue](label V) ui.Element {
	return ui.ButtonBase().Label(label).Tooltip(label).
		Style(style.Width(scaled(28)), high(28), style.NoShrink(true), style.Radius(8), style.Align(style.Center), style.Justify(style.Center),
			openLook())
}

// linkButton is a button that reads as a link in running text, without the
// padding that would set it in from what it follows.
func linkButton[V ui.StringValue](label V) ui.Element {
	return ui.ButtonBase().Label(label).
		Style(style.AlignSelf(style.Start), style.Justify(style.Start), style.MinWidth(0), style.Padding(4, 0), style.Radius(4), openLook())
}

// barButton is a button of the top bar and the right panel: an icon, with text
// beside it unless text is nil. It is grey while hovered, darker while open.
func barButton[V ui.StringValue](icon *ui.SVG, label V, text func() string, open func() bool) ui.Element {
	ink := func() style.Color {
		if open() {
			return style.Palette.Text
		}
		return style.Palette.TextMuted
	}
	size := style.Of(style.Width(scaled(28)), style.NoShrink(true))
	if text != nil {
		size = style.Of(style.Padding(0, 8), style.Gap(8))
	}
	return ui.ButtonBase().Label(label).Tooltip(label).
		Style(size, style.Height(scaled(28)), style.Radius(8), style.Align(style.Center), style.Justify(style.Center),
			lit(open, style.Palette.SurfacePressed, style.Palette.SurfaceHover)).
		Children(func() {
			ui.Icon(icon).Style(iconSize(16), style.TextColor(ink))
			if text != nil {
				ui.Text(text).Style(textSmall, style.SingleLine(true), style.MinWidth(0), style.Shrink(1), style.TextColor(ink))
			}
		})
}

// roundButton is the composer's send or stop button, filled with fill while it
// can be pressed and quiet otherwise.
func roundButton(icon *ui.SVG, label string, fill, ink style.Color, enabled, busy func() bool) ui.Element {
	pick := func(on, off style.Color) func() style.Color {
		return func() style.Color {
			if enabled() {
				return on
			}
			return off
		}
	}
	return ui.ButtonBase().Label(label).Tooltip(label).Disabled(func() bool { return !enabled() }).
		Style(style.Width(scaled(28)), high(28), style.NoShrink(true), style.Radius(999), style.Align(style.Center), style.Justify(style.Center),
			style.Background(pick(fill, style.Palette.SurfacePressed))).
		Children(func() {
			ui.Show(busy, func() { ui.Spinner().Style(style.Width(scaled(12)), high(12)) }, func() {
				ui.Icon(icon).Style(iconSize(16), style.TextColor(pick(ink, style.Palette.TextMuted)))
			})
		})
}

// composerArea is the borderless text area inside the message box.
func composerArea(value *ui.Signal[string]) *ui.TextAreaElement {
	return ui.TextAreaBase(value)
}

// tileButton is a surface button with a border and 8 corners, for files and
// links inside chat messages.
func tileButton[V ui.StringValue](label V) ui.Element {
	return ui.ButtonBase().Label(label).
		Style(style.Padding(8, 12), style.Radius(8), style.Gap(8), style.Align(style.Center), style.Justify(style.Start),
			style.MinWidth(0), style.Shrink(1), style.Background(style.Palette.Surface),
			style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Hover(style.Background(style.Palette.SurfaceHover)))
}

// floatingPill is a pill button that floats over the timeline.
func floatingPill(label string, icon *ui.SVG, onClick func()) {
	ui.ButtonBase().Label(label).
		Style(style.Padding(4, 12, 4, 8), style.Gap(8), style.Radius(999), style.Align(style.Center),
			style.Background(pal.popup), style.BorderWidth(1), style.BorderColor(style.Palette.Border),
			style.Shadow(popupShadow), openLook()).
		Children(func() {
			ui.Icon(icon).Style(iconSize(16), style.TextColor(style.Palette.TextMuted))
			ui.Text(label).Style(textSmall)
		}).
		OnClick(onClick)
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

// fieldLook is the frame of every field and date or time entry. The focus
// shows as an accent border, so the fields have no focus ring.
func fieldLook() style.Attr {
	return style.Dynamic(func() style.Attr {
		border := pal.fieldBorder()
		return style.Of(textControl, style.Radius(8), style.Background(style.Palette.Surface), style.BorderWidth(1), style.BorderColor(border),
			style.Hover(style.BorderColor(border)), style.Focused(style.BorderColor(style.Palette.Accent)),
			style.Invalid(style.BorderColor(style.Palette.Danger)), style.CaretColor(style.Palette.Accent))
	})
}

// textField is a field of one line, 32 high.
func textField(value *ui.Signal[string]) *ui.TextInputElement {
	t := ui.TextInput(value)
	t.Style(fieldLook(), style.Padding(4, 12), tall(32)).FocusRing(false)
	return t
}

// numberField is a field for a number between min and max, with its steps.
// It is a row of widgets, which take the theme's look.
func numberField(value *ui.Signal[float64], min, max, step float64) *ui.NumberInputElement {
	t := ui.NumberInput(value, min, max, step)
	t.Style(tall(32))
	return t
}

// areaField is a field of many lines.
func areaField(value *ui.Signal[string]) *ui.TextAreaElement {
	t := ui.TextArea(value)
	t.Style(fieldLook(), style.Padding(4, 12), tall(32)).FocusRing(false)
	return t
}

// findField is a search field without the button that clears it, whose Escape
// goes on to what holds it.
func findField(query *ui.Signal[string]) *ui.TextInputElement {
	t := textField(query)
	t.Search()
	t.Style(style.PaddingLeft(indent(8, 16, 8)))
	t.Children(func() {
		ui.Box().Style(style.Position(style.Absolute), style.Top(0), style.Bottom(0), style.Left(8), style.Justify(style.Center)).Children(func() {
			ui.Icon(iconSearch).Style(iconSize(16), style.TextColor(style.Palette.TextMuted))
		})
	})
	return t
}

// searchField is a findField with a button that clears it, which Escape does
// too.
func searchField(query *ui.Signal[string]) *ui.TextInputElement {
	t := findField(query)
	t.Style(style.PaddingRight(indent(8, 16, 8)))
	clear := func() {
		query.Set("")
		t.SetChanged()
	}
	t.OnKey(func(k ui.KeyEvent) bool {
		if k.Key != ui.KeyEscape || k.Mods != 0 || query.Peek() == "" {
			return false
		}
		clear()
		return true
	})
	t.Children(func() {
		ui.Show(func() bool { return query.Get() != "" }, func() {
			ui.Box().Style(style.Position(style.Absolute), style.Top(0), style.Bottom(0), style.Right(8), style.Justify(style.Center)).Children(func() {
				ui.ButtonBase().Label("Clear").Tooltip("Clear").Style(style.Radius(4), style.Cursor(style.CursorDefault), openLook()).
					Children(func() { ui.Icon(iconX).Style(iconSize(16), style.TextColor(style.Palette.TextMuted)) }).
					OnClick(clear)
			})
		})
	})
	return t
}

// findFieldWithCount is a search field with a short status count shown inside
// its right edge without ever colliding with the typed query at any text scale.
func findFieldWithCount(query *ui.Signal[string], count func() string) *ui.TextInputElement {
	var field *ui.TextInputElement
	focused := ui.NewSignal(false)
	ui.Row().Style(fieldLook(), tall(32), style.Padding(0, 8), style.Gap(8), style.Align(style.Center), style.Grow(1), style.MinWidth(120),
		style.Dynamic(func() style.Attr {
			border := pal.fieldBorder()
			if focused.Get() {
				border = style.Palette.Accent
			}
			return style.Of(style.BorderColor(border), style.Hover(style.BorderColor(border)))
		})).Children(func() {
		ui.Icon(iconSearch).Style(iconSize(16), style.TextColor(style.Palette.TextMuted), style.NoShrink(true))
		field = ui.TextInputBase(query)
		field.Search().FocusRing(false).Style(textControl, style.Grow(1), style.MinWidth(0), style.Padding(4, 0))
		field.OnFocus(func(on bool) { focused.Set(on) })
		ui.Show(func() bool { return count() != "" }, func() {
			ui.Text(count).Role(ui.RoleStatus).Style(textSmall, style.TextColor(pal.textFaint), style.NoWrap(true), style.NoShrink(true))
		})
	})
	return field
}

// fieldProblem marks a field as wrong while problem says why, and says it on a
// line below. Call it just after the field, in a column.
func fieldProblem(field ui.Element, problem func() string) {
	field.Invalid(func() bool { return problem() != "" })
	ui.Show(func() bool { return problem() != "" }, func() {
		line := ui.Text(problem).Style(textSmall, style.TextColor(style.Palette.Danger))
		field.ErrorMessage(line)
	})
}

// dateField and timeField take a date or a time in the system's format.
func dateField(value *ui.Signal[time.Time]) ui.Element {
	return ui.DateInput(value).Style(fieldLook(), tall(32))
}

func timeField(value *ui.Signal[time.Time]) *ui.TimeInputElement {
	t := ui.TimeInput(value)
	t.Style(fieldLook(), tall(32))
	return t
}

// dropdownLook is the frame of a chooser that opens a list: a normal button.
func dropdownLook() style.Attr {
	return style.Of(high(28), style.MinWidth(0), style.MaxWidth(style.Percent(100)), style.Padding(0, 12), style.Gap(8), style.Radius(8),
		style.Align(style.Center), style.BorderWidth(1), borderedLook())
}

func dropdownArrow() {
	ui.Icon(iconChevron).Style(iconSize(12), style.NoShrink(true), style.TextColor(style.Palette.TextMuted))
}

// dropdown is a chooser showing the option chosen, which opens a menu of all.
// label names it to a screen reader.
func dropdown[V ui.StringValue](label V, options func() []string, chosen func() int, choose func(int)) ui.Element {
	open := ui.NewSignal(false)
	shown := func() string {
		if all, i := options(), chosen(); i >= 0 && i < len(all) {
			return all[i]
		}
		return ""
	}
	name := stringValue(label)
	button := ui.ButtonBase().Label(func() string { return name() + ": " + shown() }).Tooltip(label).
		Style(dropdownLook(), lit(open.Get, style.Palette.SurfacePressed, style.Palette.SurfaceHover)).
		Children(func() {
			ui.Text(shown).Style(textControl, style.SingleLine(true))
			dropdownArrow()
		})
	return menuButton(button, style.Start, open, func(m *menu) {
		at := chosen()
		for i, option := range options() {
			m.item(nil, option).chosen(i == at).onClick(func() { choose(i) })
		}
	})
}

// stringValue reads what a ui.StringValue holds.
func stringValue[V ui.StringValue](v V) func() string {
	switch x := any(v).(type) {
	case string:
		return func() string { return x }
	case func() string:
		return x
	case *ui.Signal[string]:
		return x.Get
	case *ui.Memo[string]:
		return x.Get
	}
	panic("app: unsupported string value")
}

// stringsValue reads what a ui.ListValue of strings holds.
func stringsValue[V ui.ListValue[string]](v V) func() []string {
	switch x := any(v).(type) {
	case []string:
		return func() []string { return x }
	case func() []string:
		return x
	case *ui.Signal[[]string]:
		return x.Get
	case *ui.Memo[[]string]:
		return x.Get
	}
	panic("app: unsupported list value")
}

// virtualOptions is the most options a selectBox makes all rows of at once.
const virtualOptions = 60

// selectBox is a list that also takes typing, with the dropdown's look. name,
// when given, is what an option shows as.
func selectBox[V ui.ListValue[string]](selected *ui.Signal[string], options V, name ...func(string) string) ui.Element {
	read := stringsValue(options)
	shown := func(v string) string {
		if len(name) > 0 {
			return name[0](v)
		}
		return v
	}
	open := ui.NewSignal(false)
	sel := ui.SelectBaseOpen(selected, open)
	el := sel.Trigger.Style(dropdownLook(), textControl, lit(open.Get, style.Palette.SurfacePressed, style.Palette.SurfaceHover)).Value(func() string { return shown(selected.Get()) })
	el.Children(func() {
		ui.Text(func() string { return shown(selected.Get()) }).Style(textControl, style.SingleLine(true))
		dropdownArrow()
	})
	sel.Popup(func(panel ui.Element) {
		panel.Style(popupLook, style.Padding(4), style.Gap(listGap), style.MaxHeight(320), style.MaxWidth(fitWindow(420)))
		fill := func(o string, item ui.Element) {
			on := func() bool { return selected.Get() == o }
			item.Label(shown(o)).FocusRing(false).
				Style(tall(32), style.NoShrink(true), style.Padding(0, 8), style.Gap(8), style.Align(style.Center), style.Radius(8),
					lit(on, style.Palette.SurfacePressed, style.Palette.SurfaceHover), style.Focused(style.Background(style.Palette.SurfaceHover))).
				Children(func() {
					ui.Text(shown(o)).Style(textControl, style.SingleLine(true), style.Grow(1), style.MinWidth(0))
					checkMark(on)
				})
			if ui.Untrack(on) {
				// As in the menus: it stays grey as chosen, and a ring says
				// where the keyboard is.
				pressed := style.Background(style.Palette.SurfacePressed)
				item.FocusRing(true).FocusRingOffset(-2).Style(pressed, style.Hover(pressed), style.Focused(pressed))
			}
		}
		opts := read()
		if len(opts) > virtualOptions {
			list := sel.Items(opts, fill)
			if len(name) > 0 {
				list.ItemLabel(name[0])
			}
			return
		}
		for _, o := range opts {
			fill(o, sel.Item(o))
		}
	})
	return el
}

// The joined buttons' own sizes, which the rules except from the scale.
const (
	joinedPad    = 2
	joinedGap    = 2
	joinedCorner = 6
)

// joined is two to four short choices side by side. Where its container has no
// room for them, it is a dropdown instead. OnChange on it runs as the user
// chooses either way.
func joined[V ui.StringValue](label V, selected *ui.Signal[int], choices ...string) ui.Element {
	box := ui.Column().Style(style.Align(style.Start), style.MinWidth(0), style.Shrink(1))
	box.Children(func() {
		group := ui.SegmentedBase(selected)
		row := group.Group.Label(label)
		var items []ui.Element
		// The row may be narrower than its choices, which do not shrink, so
		// their widths say what it needs. It keeps that room while it does not
		// show, so that the box stays as wide as the choices ask and the swap
		// cannot flip back and forth.
		fits := ui.NewMemo(func() bool {
			have := box.Size().Get().Width
			need := 2*(joinedPad+1) + float32(len(items)-1)*joinedGap
			for _, item := range items {
				need += item.Size().Get().Width
			}
			return have == 0 || have >= need-0.5
		})
		row.Children(func() {
			for i, choice := range choices {
				ink := func() style.Color {
					if selected.Get() == i {
						return style.Palette.Text
					}
					return style.Palette.TextMuted
				}
				items = append(items, group.Segment().Label(choice).
					Style(style.Padding(0, 8), style.Radius(joinedCorner), style.Align(style.Center), style.Justify(style.Center),
						lit(func() bool { return selected.Get() == i }, style.Palette.SurfacePressed, style.Palette.SurfaceHover)).
					Children(func() { ui.Text(choice).Style(textControl, style.SingleLine(true), style.TextColor(ink)) }))
			}
		})
		row.Style(style.NoShrink(true), style.Align(style.Stretch), style.Padding(joinedPad), style.Gap(joinedGap), style.Radius(8),
			style.BorderWidth(1), style.BorderColor(pal.fieldBorder),
			style.Dynamic(func() style.Attr {
				if fits.Get() {
					return style.Height(scaled(28))
				}
				// Wrapped, so that nothing reaches past the box.
				return style.Of(style.Invisible(true), style.Wrap(true), style.Height(0), style.Padding(0, joinedPad), style.BorderWidth(0, 1), style.Overflow(style.Clip))
			}))
		row.OnChange(func() { box.SetChanged() })
		var drop ui.Element
		// The swap keeps the focus on the chooser.
		ui.Watch(fits.Get, func(now, _ bool) {
			switch {
			case !now && slices.ContainsFunc(items, ui.Element.Focused):
				ui.Current().Post(func() { drop.Focus() })
			case now && drop.Focused():
				if i := selected.Peek(); i >= 0 && i < len(items) {
					ui.Current().Post(func() { items[i].Focus() })
				}
			}
		})
		ui.Show(func() bool { return !fits.Get() }, func() {
			drop = dropdown(label, func() []string { return choices }, selected.Get, func(i int) {
				if selected.Peek() != i {
					selected.Set(i)
					box.SetChanged()
				}
			})
		})
	})
	return box
}

// toggle is an on or off switch, 32 by 20. Name it with Label.
func toggle(on *ui.Signal[bool]) ui.Element {
	s := ui.SwitchBase(on).Style(style.Width(scaled(32)), high(20), style.Radius(999), style.NoShrink(true))
	drawSwitch(s, s, on)
	return s
}

// labelledToggle is a toggle with its name beside it, which turns it too.
func labelledToggle(on *ui.Signal[bool], label string) ui.Element {
	s := ui.SwitchBase(on).Label(label).Style(style.Gap(8), style.Align(style.Center))
	s.Children(func() {
		track := ui.Box().Style(style.Width(scaled(32)), high(20), style.Radius(999), style.NoShrink(true))
		drawSwitch(s, track, on)
		ui.Text(label).Style(textControl)
	})
	return s
}

// drawSwitch paints the track and knob of the switch s into track.
func drawSwitch(s, track ui.Element, on *ui.Signal[bool]) {
	track.Draw(func(p *ui.Painter, r ui.Rect) {
		t := p.Theme()
		inset := r.H / 10
		d := r.H - 2*inset
		fill, knob, x := t.SurfacePressed, t.TextMuted, r.X+inset
		if on.Peek() {
			fill, knob, x = t.Accent, t.AccentText, r.X+r.W-inset-d
		}
		p.Fill(r, t.Resolve(fill), r.H/2)
		p.Fill(ui.Rect{X: x, Y: r.Y + inset, W: d, H: d}, t.Resolve(knob), d/2)
	})
	ui.Effect(func() { on.Get(); s.Repaint(); track.Repaint() })
}

// settingRow is a setting: its name and a line about it on the left, and its
// control on the right, which goes below where there is no room.
func settingRow(title string, detail func() string, control func()) {
	ui.Row().Style(style.Wrap(true), style.Padding(12, 16), style.GapX(16), style.GapY(8), style.Align(style.Center)).Children(func() {
		ui.Column().Style(style.Grow(1), style.Basis(110), style.MinWidth(0), style.Gap(4)).Children(func() {
			ui.Text(title).Style(textBody, style.MinWidth(0))
			if detail != nil {
				ui.Text(detail).Style(textSmall, style.TextColor(style.Palette.TextMuted))
			}
		})
		control()
	})
}
