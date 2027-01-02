package app

import (
	"slices"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/command"
)

const (
	commandBoxWidth   = 560
	commandBoxMaxList = 380
	commandPageStep   = 8
)

// commandBox holds the command box's state. Open and Query stay exported with
// the same names as MyGo's command.State so callers and tests keep working.
type commandBox struct {
	Open                          *ui.Signal[bool]
	Query                         *ui.Signal[string]
	Label, Placeholder, EmptyText string
	at                            *ui.Signal[int]
}

// commandRow is one rendered row inside the command box's ui.List. It holds
// only comparable fields so ui.List avoids rebuilding unchanged rows.
type commandRow struct {
	key      string
	heading  bool
	label    string
	id       string
	title    string
	detail   string
	shortcut string
	disabled bool
	icon     *ui.SVG
	snippet  string
	right    string
	isMsg    bool
}

func isSelectableRow(r commandRow) bool { return !r.heading && !r.disabled }

func firstSelectable(rows []commandRow) int {
	for i, r := range rows {
		if isSelectableRow(r) {
			return i
		}
	}
	return -1
}

func lastSelectable(rows []commandRow) int {
	for i := len(rows) - 1; i >= 0; i-- {
		if isSelectableRow(rows[i]) {
			return i
		}
	}
	return -1
}

// stepSelectable moves from cur by delta (+1 or -1), skipping section headings
// and disabled rows. When wrap is true, stepping past an end wraps around.
func stepSelectable(rows []commandRow, cur, delta int, wrap bool) int {
	n := len(rows)
	if n == 0 {
		return -1
	}
	if cur < 0 || cur >= n {
		if delta >= 0 {
			return firstSelectable(rows)
		}
		return lastSelectable(rows)
	}
	for step := 1; step <= n; step++ {
		next := cur + step*delta
		if wrap {
			next = ((next % n) + n) % n
		} else if next < 0 || next >= n {
			return cur
		}
		if isSelectableRow(rows[next]) {
			return next
		}
	}
	return cur
}

func pageSelectable(rows []commandRow, cur, count, delta int) int {
	if cur < 0 || cur >= len(rows) {
		if delta >= 0 {
			return firstSelectable(rows)
		}
		return lastSelectable(rows)
	}
	at := cur
	for range count {
		next := stepSelectable(rows, at, delta, false)
		if next == at {
			break
		}
		at = next
	}
	return at
}

func rowFromEntry(e paletteEntry) commandRow {
	shortcut := ""
	if e.Shortcut.Key != ui.KeyUnknown {
		shortcut = ui.ShortcutText(e.Shortcut.Mods, e.Shortcut.Key)
	}
	return commandRow{
		key:      e.ID,
		id:       e.ID,
		title:    e.Title,
		detail:   e.Detail,
		shortcut: shortcut,
		disabled: e.Disabled,
		icon:     e.icon,
		snippet:  e.snippet,
		right:    e.right,
		isMsg:    e.isMsg,
	}
}

// buildCommandRows groups entries under section headings while query is empty,
// or ranks them into a single list without headings using commandrank.go.
func buildCommandRows(entries []paletteEntry, query string) []commandRow {
	if strings.TrimSpace(query) == "" {
		var commands, recent, more []paletteEntry
		for _, e := range entries {
			switch e.group {
			case "commands":
				commands = append(commands, e)
			case "recent":
				recent = append(recent, e)
			default:
				more = append(more, e)
			}
		}
		var rows []commandRow
		addSection := func(heading string, group []paletteEntry) {
			if len(group) == 0 {
				return
			}
			rows = append(rows, commandRow{key: "heading|" + heading, heading: true, label: heading})
			for _, e := range group {
				rows = append(rows, rowFromEntry(e))
			}
		}
		addSection("Commands", commands)
		addSection("Recent threads", recent)
		addSection("More", more)
		return rows
	}
	items := make([]command.Item, len(entries))
	for i, e := range entries {
		items[i] = e.Item
	}
	order := rankCommandItems(items, query)
	rows := make([]commandRow, len(order))
	for i, idx := range order {
		rows[i] = rowFromEntry(entries[idx])
	}
	return rows
}

func commandListHeight(rows []commandRow, scale float32) float32 {
	if len(rows) == 0 {
		return 0
	}
	var total float32
	for i, r := range rows {
		if i > 0 {
			total += listGap
		}
		switch {
		case r.heading:
			total += 24 * scale
		case r.isMsg:
			total += 48 * scale
		default:
			total += 32 * scale
		}
	}
	return total
}

func commandDialog(s *commandBox, entries func() []paletteEntry, choose func(id string)) {
	ui.Watch(s.Open.Get, func(open, _ bool) {
		if !open {
			s.Query.Set("")
			s.at.Set(-1)
		}
	})
	topDialog(s.Open, s.Label, commandBoxWidth, func(panel ui.Element) {
		renderCommandDialog(s, entries, panel, choose)
	})
}

func renderCommandDialog(s *commandBox, readEntries func() []paletteEntry, panel ui.Element, choose func(id string)) {
	c := ui.Current()
	window := c.Size()
	shown := ui.NewSignalFunc[[]commandRow](nil, nil).OwnedWrite()
	chosen := ui.NewSignal("").OwnedWrite()
	msgCount := ui.NewSignal(0).OwnedWrite()
	var (
		rows       []commandRow
		list       *ui.ListElement[commandRow, string]
		in         *ui.TextInputElement
		lastQuery  string
		first      = true
		selected   = -1
		needScroll bool
	)

	sync := func(scroll bool) {
		id := ""
		if selected >= 0 && selected < len(rows) && isSelectableRow(rows[selected]) {
			id = rows[selected].id
		}
		s.at.Set(selected)
		chosen.Set(id)
		if scroll && selected >= 0 && list != nil {
			target := selected
			// Keep a section heading in view above the first row of its section.
			if target > 0 && rows[target-1].heading && target == firstSelectable(rows) {
				target--
			}
			list.ScrollTo(target, 0)
		}
	}

	pick := func(id string) {
		i := slices.IndexFunc(rows, func(r commandRow) bool { return isSelectableRow(r) && r.id == id })
		if i < 0 {
			return
		}
		s.Open.Set(false)
		choose(id)
	}

	moveTo := func(idx int, scroll bool) {
		if idx < 0 || idx >= len(rows) || !isSelectableRow(rows[idx]) || idx == selected {
			return
		}
		selected = idx
		sync(scroll)
	}

	countLabel := func() string {
		if strings.TrimSpace(s.Query.Get()) == "" {
			return ""
		}
		n := msgCount.Get()
		if n <= 0 {
			return ""
		}
		return count(n, "thread")
	}

	// Search field row (keeps keyboard focus while navigating the list).
	field := ui.Row().Style(style.NoShrink(true))
	field.Children(func() {
		in = findFieldWithCount(s.Query, countLabel)
		in.Placeholder(s.Placeholder).Label(s.Label).Role(ui.RoleComboBox).Focus()
		in.AutoComplete(ui.AutoCompleteList).HasPopup(ui.PopupListBox)
		in.Expanded(true)
		in.OnSubmit(func() {
			if in.Composing() {
				return
			}
			if id := chosen.Peek(); id != "" {
				pick(id)
			}
		})
		in.OnTextKey(func(k ui.TextKey) bool {
			if k.Mods != 0 {
				return false
			}
			switch k.Key {
			case ui.KeyHome:
				moveTo(firstSelectable(rows), true)
				return true
			case ui.KeyEnd:
				moveTo(lastSelectable(rows), true)
				return true
			}
			return false
		})
	})
	field.OnKey(func(k ui.KeyEvent) bool {
		if k.Mods != 0 {
			return false
		}
		switch k.Key {
		case ui.KeyDown:
			moveTo(stepSelectable(rows, selected, 1, true), true)
		case ui.KeyUp:
			moveTo(stepSelectable(rows, selected, -1, true), true)
		case ui.KeyPageDown:
			moveTo(pageSelectable(rows, selected, commandPageStep, 1), true)
		case ui.KeyPageUp:
			moveTo(pageSelectable(rows, selected, commandPageStep, -1), true)
		default:
			return false
		}
		return true
	})

	list = ui.List(shown, func(r commandRow) string { return r.key }, func(r commandRow, row ui.ListRow) {
		if r.heading {
			row.Element().Role(ui.RoleNone).FocusRing(false).
				Style(tall(24), style.NoShrink(true), style.Padding(4, 8), style.Align(style.Center)).
				Children(func() {
					ui.Text(r.label).Style(textSmall, style.SingleLine(true), style.TextColor(pal.textFaint))
				})
			return
		}
		el := row.Element()
		el.Label(r.title).Disabled(r.disabled).FocusRing(false)
		if r.detail != "" {
			el.Description(r.detail)
		}
		el.OnClick(func() { pick(r.id) })
		ui.Effect(func() {
			if row.Selected() {
				in.ActiveDescendant(el)
			}
		})
		if r.isMsg {
			drawMessageMatchRow(r)
		} else {
			drawCommandRow(r)
		}
	}).Select(chosen).RowLabel(func(r commandRow) string {
		if r.heading {
			return r.label
		}
		return r.title
	}).RowStyle(style.Of(style.Direction(style.Horizontal), style.Align(style.Center), style.Radius(4),
		style.Hover(style.Background(style.Palette.SurfaceHover)),
		style.Checked(style.Background(style.Palette.SurfacePressed))))

	in.Controls(list.Element)
	list.KeepFocus()
	list.EstimatedRowHeight(32 * textScale.Peek())
	list.Label(s.Label).Style(
		style.Gap(listGap),
		style.Padding(0),
		style.MinHeight(0),
		style.Height(func() float32 {
			want := commandListHeight(shown.Get(), textScale.Get())
			limit := max(min(window.Get().Height-200, commandBoxMaxList*textScale.Get()), 96)
			return min(want, limit)
		}),
	)
	ui.Effect(func() {
		if chosen.Get() == "" {
			in.ActiveDescendant(ui.Element{})
		}
	})

	ui.Show(func() bool { return len(shown.Get()) == 0 }, func() {
		ui.Text(s.EmptyText).Role(ui.RoleStatus).Style(textControl, style.Padding(12, 8), style.TextColor(style.Palette.TextMuted))
	})

	// Subtle hint bar matching more-19-search-messages.png.
	ui.Row().Style(style.NoShrink(true), style.Gap(16), style.Padding(8, 8, 4, 8),
		style.BorderWidth(1, 0, 0, 0), style.BorderColor(style.Palette.Border)).Children(func() {
		ui.Text("Enter to open").Style(textSmall, style.NoWrap(true), style.TextColor(pal.textFaint))
		ui.Text("Esc to close").Style(textSmall, style.NoWrap(true), style.TextColor(pal.textFaint))
	})

	ui.Effect(func() {
		entries, q := readEntries(), s.Query.Get()
		ui.Untrack(func() struct{} {
			next := buildCommandRows(entries, q)
			queryChanged := q != lastQuery
			prevID := ""
			if !first && !queryChanged && selected >= 0 && selected < len(rows) && isSelectableRow(rows[selected]) {
				prevID = rows[selected].id
			}
			rows = next
			msgCount.Set(countMatchedThreads(rows))
			shown.Set(rows)
			lastQuery = q
			selected = -1
			needScroll = false
			if prevID != "" {
				if idx := slices.IndexFunc(rows, func(r commandRow) bool { return isSelectableRow(r) && r.id == prevID }); idx >= 0 {
					selected = idx
				}
			}
			if selected < 0 {
				selected = firstSelectable(rows)
				needScroll = true
			}
			if first || queryChanged {
				needScroll = true
			}
			first = false
			sync(needScroll)
			return struct{}{}
		})
	})
}

func countMatchedThreads(rows []commandRow) int {
	hasMsg := false
	threads := map[string]struct{}{}
	for _, r := range rows {
		if !isSelectableRow(r) {
			continue
		}
		switch {
		case r.isMsg:
			if rest, ok := strings.CutPrefix(r.id, "message|"); ok {
				hasMsg = true
				threads[rest] = struct{}{}
			}
		case strings.HasPrefix(r.id, "thread|"):
			threads[strings.TrimPrefix(r.id, "thread|")] = struct{}{}
		}
	}
	if !hasMsg {
		return 0
	}
	return len(threads)
}

func drawCommandRow(r commandRow) {
	icon := r.icon
	if icon == nil {
		icon = iconChevron
	}
	fg, iconFg := inkText, inkMuted
	if r.disabled {
		fg, iconFg = pal.textFaint, pal.textFaint
	}
	right := r.right
	if right == "" && r.shortcut == "" {
		right = r.detail
	}
	ui.Row().Style(tall(32), style.Grow(1), style.MinWidth(0), style.Padding(0, 8), style.Gap(8), style.Align(style.Center)).Children(func() {
		ui.Icon(icon).Style(iconSize(16), style.TextColor(iconFg), style.NoShrink(true))
		ui.Text(r.title).Style(textControl, style.SingleLine(true), style.Grow(1), style.Shrink(1), style.MinWidth(0), style.TextColor(fg))
		switch {
		case r.shortcut != "":
			ui.Text(r.shortcut).Style(style.Font(monoFont), textSmall, style.NoWrap(true), style.NoShrink(true), style.TextColor(pal.textFaint))
		case right != "":
			ui.Text(right).Style(textSmall, style.SingleLine(true), style.Shrink(1), style.MinWidth(0), style.TextColor(pal.textFaint))
		}
	})
}

func drawMessageMatchRow(r commandRow) {
	icon := r.icon
	if icon == nil {
		icon = iconMessage
	}
	ui.Row().Style(tall(48), style.Grow(1), style.MinWidth(0), style.Padding(4, 8), style.Gap(8), style.Align(style.Center)).Children(func() {
		ui.Icon(icon).Style(iconSize(16), style.TextColor(style.Palette.TextMuted), style.NoShrink(true))
		ui.Column().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Gap(0)).Children(func() {
			ui.Text(r.title).Style(textControl, style.SingleLine(true), style.TextColor(style.Palette.Text))
			if r.snippet != "" {
				ui.Text(r.snippet).Style(textSmall, style.SingleLine(true), style.TextColor(style.Palette.TextMuted))
			}
		})
		if r.right != "" {
			ui.Text(r.right).Style(textSmall, style.NoWrap(true), style.NoShrink(true), style.TextColor(pal.textFaint))
		}
	})
}
