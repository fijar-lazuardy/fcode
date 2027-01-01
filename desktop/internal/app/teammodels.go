package app

import (
	"slices"
	"strconv"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/lokal/desktop/internal/session"
	"github.com/fijar-lazuardy/lokal/desktop/internal/state"
)

// The columns every model row of a team has, before textScale, so that a
// setting never moves.
const (
	teamRankWidth      = 24
	teamReasoningWidth = 148
	teamFastWidth      = 68
	teamMoreWidth      = 28
	teamColumnGap      = 8
	teamSettingsWidth  = teamReasoningWidth + teamColumnGap + teamFastWidth
	teamControlHeight  = 32
	teamModelMenuWidth = 300
	teamMoreMenuWidth  = 190
	// teamNarrowWidth is the inside of a card at which the settings go below
	// their model.
	teamNarrowWidth = 520
)

const (
	noExtraSettings = "No extra settings"
	readOnlyNotice  = "This provider may still change files. Read-only work isn't enforced for it."
	goneNotice      = "Unavailable now, so this work would fail. Choose another model."
)

var teamSlide = &ui.Transition{Position: true, Pose: true, Animation: ui.Animation{Duration: 180 * time.Millisecond, Ease: ui.EaseOut}}

// teamDrag is a model being dragged by its number to another place of a role.
type teamDrag struct {
	e              *Env // with id and part, the role it belongs to
	id, part, key  string
	order          string // the role's models as the drag began
	from, to       int
	startY, dy     float32
	rows           *[]ui.Rect // where the role's rows were as the drag began; a pointer keeps a drag comparable
	moving, placed bool       // placed: let go, and being saved
}

// offset is how far the dragged row shows from its place in the preview.
func (d teamDrag) offset() float32 {
	rows := *d.rows
	top, gap := rows[0].Y, float32(0)
	if len(rows) > 1 {
		gap = rows[1].Y - rows[0].Y - rows[0].H
	}
	for i, before := 0, 0; before < d.to && i < len(rows); i++ {
		if i != d.from {
			top += rows[i].H + gap
			before++
		}
	}
	return rows[d.from].Y + d.dy - top
}

// target is the place the dragged row's middle is over.
func (d teamDrag) target() int {
	rows := *d.rows
	middle := rows[d.from].Y + rows[d.from].H/2 + d.dy
	to := 0
	for i, r := range rows {
		if i != d.from && r.Y+r.H/2 < middle {
			to++
		}
	}
	return to
}

func modelIdentity(sel state.ModelSelection) string { return sel.InstanceID + "\x00" + sel.Model }

func teamOrder(c *state.Config, id, part string) string {
	var out []string
	for _, sel := range teamModels(c, id, part) {
		out = append(out, modelIdentity(sel))
	}
	return strings.Join(out, "\n")
}

// syncTeamDrag drops a drag whose rows are gone: the team closed, the page
// left, or the server changed the order under it.
func (a *App) syncTeamDrag() {
	drag := a.settings.teamDrag
	if drag == nil {
		return
	}
	d := drag.Peek()
	if d.e == nil {
		return
	}
	shown := a.page == pageSettings && a.settings.page == teamsPage && a.settings.team.open == d.e.ID()+"/"+d.id && a.env(d.e.ID()) == d.e
	if shown {
		d.e.lock()
		shown = d.e.conn.Kind == session.Ready && (d.placed || teamOrder(&d.e.config, d.id, d.part) == d.order)
		d.e.unlock()
	}
	if !shown {
		drag.Set(teamDrag{})
	}
}

// teamModels are the models of the lead or of a role, first choice first.
func teamModels(c *state.Config, id, part string) []state.ModelSelection {
	t, ok := c.AgentTeam(id)
	if !ok {
		return nil
	}
	if part == "lead" {
		return []state.ModelSelection{t.Lead}
	}
	if m, ok := t.Roles[part]; ok {
		return m.Models()
	}
	return nil
}

// teamPart is the lead or a role of a team as its section of the editor.
type teamPart struct {
	a           *App
	e           *Env
	id, part    string
	title       string
	r           setting // where the part's errors and lock show
	off, ranked func() bool
	order       func() []string // identities of the ranked rows, "" for the one row otherwise
	rows        map[string]ui.Element
}

// teamNarrow says whether the editor's card is too narrow for one line a
// model. It follows the page (settingsColumn), not a measure of the last
// frame, so that the first frame is right.
func (a *App) teamNarrow() bool {
	width := a.mainWidth()
	padding := float32(24)
	if width < 480 {
		padding = 12
	}
	inner := min(640, width-2*padding) - 2
	// Larger text needs more room, but a card at its widest stays on one line.
	return inner <= min(teamNarrowWidth*textScale.Get(), 636)
}

func (a *App) teamSection(e *Env, id, part, title, does, unset string) {
	p := &teamPart{a: a, e: e, id: id, part: part, title: title, r: a.teamSetting(e, id, part, title), rows: map[string]ui.Element{}}
	p.off = a.settingOff(p.r)
	p.ranked = live(a, func() bool {
		return part != "lead" && e.config.AgentTeamFallbacks && (part != "advisor" || len(teamModels(&e.config, id, part)) > 1)
	})
	has := live(a, func() bool { return len(teamModels(&e.config, id, part)) > 0 })
	memo := ui.NewMemoFunc(live(a, func() []string {
		var keys []string
		if p.ranked() {
			for _, sel := range teamModels(&e.config, id, part) {
				keys = append(keys, modelIdentity(sel))
			}
		}
		if len(keys) == 0 {
			return []string{""}
		}
		if d := a.settings.teamDrag.Get(); d.moving && p.owns(d) {
			if from := slices.Index(keys, d.key); from >= 0 && d.to < len(keys) {
				keys = slices.Insert(slices.Delete(keys, from, from+1), d.to, d.key)
			}
		}
		return keys
	}), slices.Equal)
	p.order = memo.Get

	ui.Column().Style(s.Gap(12), s.Padding(16)).Children(func() {
		// Instructions goes below the title when they can't share a line.
		ui.Row().Style(s.Gap(12), s.Align(s.Start), s.Wrap(true)).Children(func() {
			ui.Column().Style(s.Grow(1), s.Basis(scaled(140)), s.MinWidth(0)).Children(func() {
				ui.Text(title).Style(s.FontWeight(500))
				ui.Text(func() string {
					if unset != "" && !has() {
						return does + " " + unset
					}
					return does
				}).Style(fontSize(13), s.TextColor(s.Palette.TextMuted))
			})
			if part != "lead" {
				ui.Show(has, func() { p.instructionsButton() })
			}
		})
		if part != "lead" {
			ui.Show(live(a, func() bool { return has() && a.settings.team.notes[part] }), func() { a.teamInstructions(e, id, part) })
		}
		ui.Column().Style(s.Gap(8)).Children(func() {
			ui.Column().Style(s.Dynamic(func() s.Attr {
				if a.teamNarrow() {
					return s.Gap(14)
				}
				return s.Gap(8)
			})).Children(func() {
				ui.For(memo.Get, func(key string) string { return key }, func(key string) { p.row(key) })
			})
			if part != "lead" && part != "advisor" {
				ui.Show(live(a, func() bool {
					n := len(teamRoleModels(&e.config, id, part))
					return n > 0 && n <= state.MaxTeamBackups
				}), func() { p.addBackup() })
			}
		})
		a.settingNotes(p.r)
	})
}

// owns says whether the drag is of this part's rows.
func (p *teamPart) owns(d teamDrag) bool { return d.e == p.e && d.id == p.id && d.part == p.part }

func (p *teamPart) instructionsButton() {
	a, e := p.a, p.e
	open := live(a, func() bool { return a.settings.team.notes[p.part] })
	written := live(a, func() bool {
		t, _ := e.config.AgentTeam(p.id)
		return t.Roles[p.part].Instructions != ""
	})
	ui.ButtonBase().Label(func() string {
		if open() {
			return "Hide instructions: " + p.title
		}
		return "Instructions: " + p.title
	}).Tooltip("Added to everything it is asked to do.").
		Style(s.Height(scaled(28)), s.Padding(0, 8), s.Margin(-4, -8, 0, 0), s.Radius(8), s.Gap(6), s.Align(s.Center), s.MinWidth(0), s.Shrink(1), s.MaxWidth(s.Percent(100)),
			s.TextColor(s.Palette.TextMuted), s.Hover(s.Background(s.Palette.SurfaceHover))).
		Children(func() {
			ui.Icon(iconFileText).Style(fontSize(14))
			ui.Text("Instructions").Style(fontSize(13), s.SingleLine(true), s.MinWidth(0), s.Shrink(1))
			ui.Show(written, func() {
				ui.Box().Style(s.Width(6), s.Height(6), s.Radius(3), s.Background(s.Palette.Accent))
			})
		}).
		OnClick(a.do(func() { a.settings.team.notes[p.part] = !a.settings.team.notes[p.part] }))
}

// row is one model: its number, the model, its settings and More. key is the
// model's identity, or "" for the only row of a part without an order.
func (p *teamPart) row(key string) {
	a, e := p.a, p.e
	selected := func(c *state.Config) *state.ModelSelection {
		for _, sel := range teamModels(c, p.id, p.part) {
			if key == "" || modelIdentity(sel) == key {
				return &sel
			}
		}
		return nil
	}
	index := func() int { return max(0, slices.Index(p.order(), key)) }
	name := func() string {
		if i := index(); i > 0 {
			return p.title + " backup " + strconv.Itoa(i)
		}
		return p.title
	}
	rowKey := p.r.key
	if key != "" {
		rowKey += "." + strings.Replace(key, "\x00", "/", 1)
	}
	m := modelSetting{key: rowKey, label: p.title, selected: selected, automaticName: "Not set"}
	shown := a.shownModel(e, m)

	el := ui.Column()
	p.rows[key] = el
	drag := a.settings.teamDrag
	el.Style(s.Radius(8), s.Dynamic(func() s.Attr {
		if d := drag.Get(); d.moving && !d.placed && p.owns(d) && d.key == key {
			return s.Of(s.Y(d.offset()), s.ZIndex(1), s.Background(pal.card()))
		}
		return ui.Animate(teamSlide)
	}))
	// On a narrow card the lines below the model also use the room under More.
	underMore := s.Dynamic(func() s.Attr {
		if a.teamNarrow() && p.ranked() {
			return s.Margin(0, -(teamColumnGap + teamMoreWidth*textScale.Get()), 0, 0)
		}
		return s.Attr{}
	})
	gone := func() bool { return shown().instance != "" && !shown().usable }
	unenforced := func() bool {
		return p.part != "lead" && p.part != "implementation" && shown().driver != "" && !slices.Contains(readOnlyDrivers, shown().driver)
	}
	el.Children(func() {
		ui.Row().Style(s.Gap(teamColumnGap), s.Align(s.Stretch)).Children(func() {
			ui.Show(p.ranked, func() { p.rank(key, index, name, shown) })
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(6)).Children(func() {
				ui.Box().Style(s.Dynamic(func() s.Attr {
					if a.teamNarrow() {
						return s.Of(s.Direction(s.Vertical), s.Align(s.Stretch), s.Gap(6))
					}
					return s.Of(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(teamColumnGap))
				})).Children(func() {
					p.modelField(key, rowKey, selected, name, shown)
					p.modelSettings(rowKey, selected, name, underMore)
				})
				ui.Show(func() bool { return gone() || unenforced() }, func() {
					ui.Column().Style(s.Gap(6), underMore).Children(func() {
						ui.Show(gone, func() { teamWarning(goneNotice) })
						ui.Show(unenforced, func() { teamWarning(readOnlyNotice) })
					})
				})
			})
			ui.Show(func() bool { return p.ranked() || !a.teamNarrow() }, func() {
				ui.Column().Style(s.Width(scaled(teamMoreWidth)), s.NoShrink(true)).Children(func() {
					ui.Show(func() bool { return p.ranked() && key != "" }, func() { p.more(key, rowKey, selected, index, name) })
				})
			})
		})
	})
}

func teamWarning(text string) {
	ui.Row().Style(s.Gap(6), s.Align(s.Start), s.TextColor(s.Palette.Warning)).Children(func() {
		ui.Icon(iconTriangleAlert).Style(fontSize(14), s.Margin(2, 0, 0, 0), s.NoShrink(true))
		ui.Text(text).Style(fontSize(13), s.Shrink(1), s.MinWidth(0))
	})
}

// rank is a model's number, which is dragged, or moved with the arrow keys, to
// change the order.
func (p *teamPart) rank(key string, index func() int, name func() string, shown func() shownModel) {
	a := p.a
	drag := a.settings.teamDrag
	hovered := ui.NewSignal(false)
	count := func() int {
		if key == "" {
			return 0
		}
		return len(p.order())
	}
	movable := func() bool { return count() > 1 && !p.off() }
	grip := func() bool {
		d := drag.Get()
		return movable() && (hovered.Get() || d.moving && p.owns(d) && d.key == key)
	}
	// Only what keeps it from ever moving: a save in flight must not take
	// away the button that has the focus.
	fixed := live(a, func() bool { return count() < 2 || p.r.locked() })
	first := func() bool { return index() == 0 }
	ink := func() s.Color {
		th := ui.Current().Theme()
		if first() {
			return th.AccentText
		}
		return th.TextMuted
	}
	label := func() string {
		return name() + ": " + shown().name + ", place " + strconv.Itoa(index()+1) + " of " + strconv.Itoa(max(1, count()))
	}
	look := s.Dynamic(func() s.Attr {
		th := ui.Current().Theme()
		gap := (teamControlHeight - teamRankWidth) / 2 * textScale.Get()
		look := s.Of(s.Margin(gap, 0, 0, 0), s.BorderWidth(1), s.BorderColor(th.Border))
		if first() {
			look = s.Of(s.Margin(gap, 0, 0, 0), s.BorderWidth(1), s.BorderColor(th.Accent), s.Background(th.Accent))
		}
		if movable() {
			cursor := s.CursorGrab
			if drag.Get().moving {
				cursor = s.CursorGrabbing
			}
			return s.Of(look, s.Cursor(cursor))
		}
		return look
	})
	circle := s.Of(s.Width(scaled(teamRankWidth)), s.Height(scaled(teamRankWidth)), s.NoShrink(true), s.Radius(999), s.Align(s.Center), s.Justify(s.Center))
	number := func() {
		ui.Text(func() string { return strconv.Itoa(index() + 1) }).Style(fontSize(12), s.FontWeight(600), s.TextColor(ink))
	}
	ui.Column().Style(s.Width(scaled(teamRankWidth)), s.NoShrink(true), s.Align(s.Center)).Children(func() {
		ui.Show(fixed, func() {
			ui.Box().Label(label).Style(circle, look).Children(number)
		}, func() {
			// Off, it stays focusable: disabled would drop the focus that
			// arrow keys move a model with.
			h := ui.ButtonBase().Label(label).AccessDisabled(func() bool { return p.off() }).Style(circle, look)
			h.Children(func() {
				ui.Show(grip, func() {
					ui.Icon(iconGrip).Style(fontSize(14), s.TextColor(ink))
				}, number)
			})
			h.OnHover(func(in bool) { hovered.Set(in) })
			h.OnKey(func(k ui.KeyEvent) bool {
				var by int
				switch k.Key {
				case ui.KeyUp:
					by = -1
				case ui.KeyDown:
					by = 1
				default:
					return false
				}
				if k.Mods != 0 {
					return false
				}
				if !p.owns(drag.Peek()) {
					a.do(func() { p.shift(key, by) })()
				}
				return true
			})
			h.OnPointer(func(ev ui.PointerEvent) { p.dragRank(key, ev) })
		})
		// The line that joins the numbers.
		ui.Show(func() bool { return index() < count()-1 }, func() {
			ui.Box().Style(s.Width(1), s.Grow(1), s.Dynamic(func() s.Attr {
				below := float32(-8)
				if a.teamNarrow() {
					below = -14
				}
				return s.Of(s.Margin(0, 0, below, 0), s.Background(ui.Current().Theme().TextMuted.Alpha(0.45)))
			}))
		})
	})
}

func (p *teamPart) dragRank(key string, ev ui.PointerEvent) {
	a := p.a
	drag := a.settings.teamDrag
	d := drag.Peek()
	switch ev.Kind {
	case ui.PointerPress:
		keys := ui.Untrack(p.order)
		from := slices.Index(keys, key)
		if ev.Button != 0 || from < 0 || len(keys) < 2 || d.placed || p.off() {
			return
		}
		d = teamDrag{e: p.e, id: p.id, part: p.part, key: key, order: strings.Join(keys, "\n"), from: from, to: from, startY: ev.Window.Y}
		var rows []ui.Rect
		for _, k := range keys {
			rows = append(rows, p.rows[k].LayoutBounds())
		}
		d.rows = &rows
		drag.Set(d)
	case ui.PointerMove:
		if !p.owns(d) || d.key != key || d.placed {
			return
		}
		d.dy = ev.Window.Y - d.startY
		if !d.moving && d.dy > -3 && d.dy < 3 {
			return
		}
		d.moving = true
		d.to = d.target()
		drag.Set(d)
	case ui.PointerRelease, ui.PointerCancel:
		if !p.owns(d) || d.key != key || d.placed {
			return
		}
		if !d.moving || d.to == d.from || ev.Kind == ui.PointerCancel || p.off() {
			drag.Set(teamDrag{})
			return
		}
		// The preview stays until the server has the order.
		d.placed = true
		drag.Set(d)
		to, rows := d.to, d.rows
		p.save(p.r.key+"."+strings.Replace(key, "\x00", "/", 1), func(team map[string]any) {
			if from := state.TeamModelIndex(team, p.part, identitySelection(key)); from >= 0 {
				state.MoveTeamModel(team, p.part, from, to)
			}
		}, func(error) {
			if drag.Peek().rows == rows { // not a drag begun since
				drag.Set(teamDrag{})
			}
		})
		a.changed()
	}
}

func identitySelection(key string) state.ModelSelection {
	instance, model, _ := strings.Cut(key, "\x00")
	return state.ModelSelection{InstanceID: instance, Model: model}
}

// save changes the team as the server has it. saveKey is the control that
// shows the change on its way. It says false, and never calls done, while it
// takes no change: one is on its way already, or policy locks teams.
func (p *teamPart) save(saveKey string, change func(team map[string]any), done func(error)) bool {
	if p.off() {
		return false
	}
	r := p.r
	r.send = func(patch map[string]any, sent func(error)) { p.a.changeSettings(p.e, saveKey, patch, sent) }
	p.a.saveTeam(r, p.id, change, done)
	return true
}

// shift moves the model of key by places in the role's order.
func (p *teamPart) shift(key string, by int) {
	p.save(p.r.key+"."+strings.Replace(key, "\x00", "/", 1), func(team map[string]any) {
		if i := state.TeamModelIndex(team, p.part, identitySelection(key)); i >= 0 {
			state.MoveTeamModel(team, p.part, i, i+by)
		}
	}, nil)
}

func (p *teamPart) modelField(key, rowKey string, selected func(c *state.Config) *state.ModelSelection, name func() string, shown func() shownModel) {
	a, e := p.a, p.e
	open := a.settingsMenu(e, rowKey)
	b := a.defaultButton(e, rowKey, open, p.off, func() string { return name() + ": " + shown().name }, func() {
		ui.DynamicOn(func() pickerProvider {
			m := shown()
			return pickerProvider{m.instance, m.driver, firstNonEmpty(m.instance, m.name)}
		}, func(v pickerProvider) {
			if v.instance == "" {
				ui.Icon(iconSparkles).Style(fontSize(16))
				return
			}
			providerIcon(v.driver, v.name, 16)
		})
		ui.Text(func() string { return shown().name }).Style(s.SingleLine(true), s.MinWidth(0), s.Shrink(1), s.Dynamic(func() s.Attr {
			if shown().instance == "" {
				return s.TextColor(s.Palette.TextMuted)
			}
			return s.TextColor(s.Palette.Text)
		}))
		ui.Spacer()
	}).Style(s.Height(scaled(teamControlHeight)), s.Padding(0, 10), s.Gap(8), s.MaxWidth(s.Percent(100)), s.Overflow(s.Clip), s.Dynamic(func() s.Attr {
		if a.teamNarrow() {
			return s.Attr{}
		}
		return s.Of(s.Grow(1), s.Basis(0))
	}))
	// Only once nothing is on its way: a disabled button takes no focus.
	focus := p.part + "\x00" + key
	ui.Watch(live(a, func() bool { return a.settings.team.focus == focus && !p.off() }), func(now, _ bool) {
		if now {
			a.settings.team.focus = ""
			b.Focus()
		}
	})

	current := live(a, func() [2]string {
		if sel := selected(&e.config); sel != nil {
			return [2]string{sel.InstanceID, sel.Model}
		}
		return [2]string{}
	})
	size := b.Size()
	p.modelMenu(b, open, teamModelMenu{
		width:   func() float32 { return max(size.Get().Width, teamModelMenuWidth*textScale.Get()) },
		current: current,
		notSet: live(a, func() bool {
			if p.part == "lead" {
				return false
			}
			if !e.config.AgentTeamFallbacks {
				return len(teamModels(&e.config, p.id, p.part)) > 0
			}
			return len(teamModels(&e.config, p.id, p.part)) == 1
		}),
		rank: func(instance, model string) int {
			for i, sel := range teamRoleModels(&e.config, p.id, p.part) {
				if sel.InstanceID == instance && sel.Model == model {
					return i + 1
				}
			}
			return 0
		},
		pick: func(sel *state.ModelSelection) {
			was := current()
			if sel != nil && was == [2]string{sel.InstanceID, sel.Model} {
				return // the same model keeps the settings the server has for it
			}
			if sel == nil && was == ([2]string{}) {
				return
			}
			// The focus follows the model to its row, which may be a new one.
			next := ""
			if sel != nil && key != "" {
				next = p.part + "\x00" + modelIdentity(*sel)
				a.settings.team.focus = next
			}
			sent := p.save(rowKey, func(team map[string]any) {
				switch {
				case sel == nil:
					if state.TeamModelCount(team, p.part) == 1 || !e.config.AgentTeamFallbacks {
						state.SetTeamMember(team, p.part, nil)
					}
				case p.part == "lead":
					team["lead"] = *sel
				case was == [2]string{}:
					state.SetTeamMember(team, p.part, sel)
				default:
					before := state.ModelSelection{InstanceID: was[0], Model: was[1]}
					if i := state.TeamModelIndex(team, p.part, before); i >= 0 {
						state.SetTeamModelAt(team, p.part, i, *sel)
					}
				}
			}, func(err error) {
				if next == "" || a.settings.team.focus != next {
					return
				}
				e.lock()
				defer e.unlock()
				has := slices.ContainsFunc(teamModels(&e.config, p.id, p.part), func(m state.ModelSelection) bool { return modelIdentity(m) == modelIdentity(*sel) })
				if err != nil || !has {
					a.settings.team.focus = ""
				}
			})
			if !sent {
				a.settings.team.focus = ""
			}
		},
	})
}

// teamModelMenu is what a list of models to choose from does.
type teamModelMenu struct {
	width   func() float32
	current func() [2]string
	notSet  func() bool
	rank    func(instance, model string) int // its place in the role, 0 for none
	hideOld bool                             // leaves out the models the role has
	pick    func(sel *state.ModelSelection)  // nil for Not set
}

func (p *teamPart) modelMenu(anchor ui.Element, open *ui.Signal[bool], menu teamModelMenu) {
	a, e := p.a, p.e
	query := a.settings.modelQuery
	models := ui.NewMemoFunc(live(a, func() []pickerModel {
		var out []pickerModel
		for _, provider := range usableProviders(&e.config, "") {
			out = append(out, pickerModels([]state.Provider{provider}, provider.InstanceID, query.Get())...)
		}
		if menu.hideOld {
			out = slices.DeleteFunc(out, func(m pickerModel) bool { return menu.rank(m.provider.instance, m.slug) > 0 })
		}
		return out
	}), slices.Equal)
	pick := func(sel *state.ModelSelection) func() {
		return a.do(func() {
			open.Set(false)
			menu.pick(sel)
		})
	}
	width := menu.width
	window := ui.Current().Size()
	ui.PopoverBase(anchor, open, func(panel ui.Element) {
		panel.Style(panelLook, s.Width(func() s.Length { return s.Length(min(width(), window.Get().Width-8)) }))
		ui.Column().Style(s.Gap(6), s.Padding(6)).Children(func() {
			ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Padding(6, 10), s.BorderColor(s.Palette.Border), s.BorderWidth(0, 0, 1, 0)).Children(func() {
				ui.Icon(iconSearch).Style(fontSize(16), s.TextColor(s.Palette.TextMuted))
				ui.TextInputBase(query).Placeholder("Search models…").Label("Search models").AutoFocus().Style(caret, s.Grow(1), s.MinWidth(0))
			})
			ui.ScrollView().Style(s.MaxHeight(320)).Children(func() {
				ui.Column().Children(func() {
					ui.Show(func() bool { return query.Get() == "" && menu.notSet() }, func() {
						teamModelMenuRow("not-set", "Not set", "", func() int { return 0 }, func() { ui.Icon(iconSparkles).Style(fontSize(16), s.TextColor(s.Palette.TextMuted)) },
							func() bool { return menu.current() == [2]string{} }).Disabled(p.off).OnClick(pick(nil))
					})
					ui.Show(func() bool { return len(models.Get()) == 0 }, func() {
						ui.Text("No models match.").Style(s.TextColor(s.Palette.TextMuted), s.Padding(8, 10))
					})
					ui.For(models.Get, func(m pickerModel) string { return m.provider.instance + "/" + m.slug }, func(m pickerModel) {
						id := [2]string{m.provider.instance, m.slug}
						chosen := func() bool { return menu.current() == id }
						rank := live(a, func() int {
							if chosen() {
								return 0
							}
							return menu.rank(m.provider.instance, m.slug)
						})
						teamModelMenuRow(id[0]+"/"+id[1], m.name, m.provider.name, rank, func() { providerIcon(m.provider.driver, m.provider.name, 16) }, chosen).
							Disabled(p.off).OnClick(pick(&state.ModelSelection{InstanceID: id[0], Model: id[1]}))
					})
				})
			})
		})
	}, ui.Placement{Align: s.Start, Offset: 6})
}

func teamModelMenuRow(key, name, provider string, rank func() int, icon func(), chosen func() bool) ui.Element {
	description := func() string {
		if n := rank(); n > 0 {
			return provider + ", place " + strconv.Itoa(n) + " in this role"
		}
		return provider
	}
	return teamMenuRow("team-model-"+key, name).Description(description).AccessSelected(chosen).Children(func() {
		icon()
		ui.Text(name).Style(s.SingleLine(true), s.MinWidth(0), s.Shrink(1))
		ui.Spacer()
		if provider != "" {
			ui.Text(provider).Style(fontSize(12), s.TextColor(s.Palette.TextMuted), s.NoWrap(true))
		}
		// Kept for every row, so that the providers line up.
		ui.Box().Style(s.Width(scaled(18)), s.Height(scaled(18)), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			ui.Show(func() bool { return rank() > 0 }, func() {
				ui.Box().Style(s.Width(scaled(18)), s.Height(scaled(18)), s.Radius(999), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
					ui.Text(func() string { return strconv.Itoa(rank()) }).Style(fontSize(11), s.TextColor(s.Palette.TextMuted))
				})
			}, func() {
				ui.Show(chosen, func() { ui.Icon(iconCheck).Style(fontSize(16)) })
			})
		})
	})
}

func teamMenuRow(key, label string) ui.Element {
	return menuRow(key, label).Style(s.Height(scaled(teamControlHeight)), s.Padding(0, 10), s.NoShrink(true), s.Disabled(s.Opacity(0.4)))
}

// modelSettings are the Reasoning and Fast columns of a row.
func (p *teamPart) modelSettings(rowKey string, selected func(c *state.Config) *state.ModelSelection, name func() string, underMore s.Attr) {
	a, e := p.a, p.e
	type shape struct {
		model, fast bool
		first       string // the option in the Reasoning column
	}
	now := live(a, func() shape {
		sel := selected(&e.config)
		if sel == nil {
			return shape{}
		}
		_, m, _ := e.config.Model(*sel)
		out := shape{model: true, fast: m.Boolean(fastMode) != nil}
		if rest := reasoningOptions(m); len(rest) > 0 {
			out.first = rest[0].ID
		}
		return out
	})
	ui.Show(func() bool { return now().model || !a.teamNarrow() }, func() {
		ui.Row().Style(s.MinWidth(0), s.Gap(teamColumnGap), s.Align(s.Center), underMore, s.Dynamic(func() s.Attr {
			if !a.teamNarrow() {
				return s.Of(s.Width(scaled(teamSettingsWidth)), s.Height(scaled(teamControlHeight)), s.NoShrink(true), s.AlignSelf(s.Start))
			}
			// Below their model they wrap when the card has no room for both.
			return s.Wrap(true)
		})).Children(func() {
			ui.DynamicOn(now, func(v shape) {
				switch {
				case !v.model:
				case !v.fast && v.first == "":
					ui.Text(noExtraSettings).Style(fontSize(13), s.TextColor(s.Palette.TextMuted), s.Padding(0, 10), s.MinWidth(0), s.Shrink(1))
				default:
					teamCell(teamReasoningWidth, func() {
						if v.first == "" {
							teamDash()
							return
						}
						p.reasoningButton(rowKey, v.first, selected, name)
					})
					teamCell(teamFastWidth, func() {
						if !v.fast {
							teamDash()
							return
						}
						p.fastButton(rowKey, selected, name)
					})
				}
			})
		})
	})
}

func teamCell(width float32, content func()) {
	ui.Column().Style(s.Width(scaled(width)), s.MaxWidth(s.Percent(100)), s.MinWidth(0), s.Shrink(1), s.Align(s.Stretch), s.Justify(s.Center)).Children(content)
}

func teamDash() {
	ui.Text("–").Style(s.TextColor(s.Palette.TextMuted), s.TextAlign(s.Center))
}

// reasoningOptions are a model's settings other than fast mode, its reasoning
// first: what the Reasoning menu holds.
func reasoningOptions(m state.Model) []state.OptionDescriptor {
	return slices.DeleteFunc(m.Options(), func(d state.OptionDescriptor) bool { return d.ID == fastMode && d.Type == "boolean" })
}

func (p *teamPart) saveOption(saveKey string, selected func(c *state.Config) *state.ModelSelection, id string, value any, done func(error)) bool {
	p.e.lock()
	sel := selected(&p.e.config)
	p.e.unlock()
	return sel != nil && p.save(saveKey, func(team map[string]any) { state.SetTeamModelOption(team, p.part, *sel, id, value) }, done)
}

func (p *teamPart) reasoningButton(rowKey, first string, selected func(c *state.Config) *state.ModelSelection, name func() string) {
	a, e := p.a, p.e
	type option struct {
		id, label string
		toggle    bool
	}
	// The model may change while its options are drawn.
	model := func() (state.ModelSelection, state.Model) {
		sel := selected(&e.config)
		if sel == nil {
			return state.ModelSelection{}, state.Model{}
		}
		_, m, _ := e.config.Model(*sel)
		return *sel, m
	}
	describe := func(id string) (state.OptionDescriptor, state.ModelSelection) {
		sel, m := model()
		for _, d := range m.Options() {
			if d.ID == id {
				return d, sel
			}
		}
		return state.OptionDescriptor{}, sel
	}
	options := live(a, func() []option {
		_, m := model()
		var out []option
		for _, d := range reasoningOptions(m) {
			out = append(out, option{d.ID, d.Label, d.Type == "boolean"})
		}
		return out
	})
	choices := func(o option) func() []state.OptionChoice {
		return live(a, func() []state.OptionChoice {
			if o.toggle {
				return []state.OptionChoice{{ID: "true", Label: "On"}, {ID: "false", Label: "Off"}}
			}
			d, _ := describe(o.id)
			return slices.Clone(d.Options)
		})
	}
	chosen := func(o option) func() string {
		return live(a, func() string {
			d, sel := describe(o.id)
			if o.toggle {
				if on, ok := sel.Option(o.id).(bool); ok {
					return strconv.FormatBool(on)
				}
				return strconv.FormatBool(d.BoolDefault())
			}
			value, _ := sel.Option(o.id).(string)
			return firstNonEmpty(value, d.Default())
		})
	}
	main := live(a, func() option {
		if all := options(); len(all) > 0 {
			return all[0]
		}
		return option{id: first}
	})
	value := live(a, func() string {
		o := main()
		now := chosen(o)()
		for _, c := range choices(o)() {
			if c.ID == now {
				return c.Label
			}
		}
		return now
	})
	key := rowKey + "." + first
	open := a.settingsMenu(e, key)
	b := a.defaultButton(e, key, open, p.off, func() string { return name() + " " + strings.ToLower(main().label) + ": " + value() }, func() {
		ui.Text(func() string { return main().label }).Style(s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.MinWidth(0), s.Shrink(1))
		// The label gives way to the value, which is cut only when very long.
		ui.Text(value).Style(s.SingleLine(true), s.NoShrink(true), s.MaxWidth(s.Percent(70)))
		ui.Spacer()
	}).Style(s.Height(scaled(teamControlHeight)), s.Padding(0, 10), s.Gap(5), s.MaxWidth(s.Percent(100)), s.Overflow(s.Clip))

	fit := fitWindow(teamReasoningWidth)
	ui.PopoverBase(b, open, func(panel ui.Element) {
		panel.Style(panelLook, s.Width(fit))
		ui.ScrollView().Style(s.MaxHeight(320)).Children(func() {
			ui.Column().Style(s.Padding(6)).Children(func() {
				ui.For(options, func(o option) string { return o.id + "/" + o.label }, func(o option) {
					list, now := choices(o), chosen(o)
					extra := live(a, func() bool { return o.id != main().id })
					ui.Show(extra, func() {
						ui.Text(o.label).Style(fontSize(12), s.TextColor(s.Palette.TextMuted), s.Padding(8, 10, 4, 10), s.Margin(4, 0, 0, 0),
							s.BorderColor(s.Palette.Border), s.BorderWidth(1, 0, 0, 0))
					})
					ui.For(list, func(c state.OptionChoice) string { return c.ID }, func(c state.OptionChoice) {
						on := func() bool { return now() == c.ID }
						row := teamMenuRow(key+"-"+o.id+"-"+c.ID, c.Label).Style(lit(on, s.Palette.SurfaceHover, s.Palette.SurfaceHover)).
							AccessSelected(on).Disabled(p.off).
							// Two options may offer the same words, such as On.
							Description(func() string {
								if extra() {
									return o.label
								}
								return ""
							})
						row.Children(func() {
							ui.Text(c.Label).Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true))
							ui.Show(on, func() { ui.Icon(iconCheck).Style(fontSize(16)) })
						}).OnClick(a.do(func() {
							open.Set(false)
							if ui.Untrack(now) == c.ID {
								return
							}
							var to any = c.ID
							if o.toggle {
								to = c.ID == "true"
							}
							p.saveOption(key, selected, o.id, to, nil)
						}))
					})
				})
			})
		})
	}, ui.Placement{Align: s.Start, Offset: 6})
}

func (p *teamPart) fastButton(rowKey string, selected func(c *state.Config) *state.ModelSelection, name func() string) {
	a, e := p.a, p.e
	stored := live(a, func() bool {
		sel := selected(&e.config)
		if sel == nil {
			return false
		}
		_, m, _ := e.config.Model(*sel)
		return sel.Fast(m)
	})
	on := ui.NewSignal(false)
	ui.Watch(stored, func(now, _ bool) { on.Set(now) })
	key := rowKey + "." + fastMode
	saving := live(a, func() bool { return e.saving[key] })
	tint := tintColor(func(c colorScheme) s.Color { return c.card })
	ink := func() s.Color {
		th := ui.Current().Theme()
		if on.Get() {
			return th.Accent
		}
		return th.TextMuted
	}
	ui.ToggleBase(on).Label(func() string { return name() + " fast mode" }).Disabled(func() bool { return saving() || p.off() }).
		Style(s.Direction(s.Horizontal), s.Height(scaled(teamControlHeight)), s.Radius(8), s.Gap(6), s.Align(s.Center), s.Justify(s.Center),
			s.BorderWidth(1), s.Overflow(s.Clip), s.Dynamic(func() s.Attr {
				if on.Get() {
					return s.Of(s.BorderColor(s.Palette.Accent), s.Background(tint()))
				}
				return s.Of(s.BorderColor(s.Palette.Border), s.Hover(s.Background(s.Palette.SurfaceHover)))
			})).
		Children(func() {
			ui.Show(saving, func() {
				ui.Spinner().Style(s.Width(14), s.Height(14))
			}, func() {
				ui.Icon(func() *ui.SVG {
					if on.Get() {
						return iconZapFilled
					}
					return iconZap
				}).Style(fontSize(14), s.TextColor(ink))
			})
			ui.Text("Fast").Style(s.Dynamic(func() s.Attr {
				if on.Get() {
					return s.TextColor(s.Palette.Text)
				}
				return s.TextColor(s.Palette.TextMuted)
			}))
		}).
		OnChange(a.do(func() {
			back := func(error) { on.Set(stored()) }
			if !p.saveOption(key, selected, fastMode, on.Peek(), back) {
				back(nil)
			}
		}))
}

func (p *teamPart) more(key, rowKey string, selected func(c *state.Config) *state.ModelSelection, index func() int, name func() string) {
	a, e := p.a, p.e
	menuKey := rowKey + ".more"
	open := a.settingsMenu(e, menuKey)
	b := ui.ButtonBase().Label(func() string { return "More: " + name() }).Disabled(p.off).
		Style(s.Width(scaled(teamMoreWidth)), s.Height(scaled(teamControlHeight)), s.Radius(8), s.Align(s.Center), s.Justify(s.Center),
			lit(open.Get, s.Palette.SurfacePressed, s.Palette.SurfaceHover)).
		Children(func() { ui.Icon(iconEllipsis).Style(fontSize(16), s.TextColor(s.Palette.TextMuted)) }).
		OnClick(a.do(func() { open.Set(!open.Peek()) }))
	count := func() int { return len(p.order()) }
	fit := fitWindow(teamMoreMenuWidth)
	ui.PopoverBase(b, open, func(panel ui.Element) {
		panel.Style(panelLook, s.Width(fit))
		ui.Column().Style(s.Padding(6)).Children(func() {
			item := func(text string, icon *ui.SVG, unable func() bool, change func(team map[string]any, at int)) {
				teamMenuRow(menuKey+"-"+text, text).Label(func() string { return text + ": " + name() }).
					Disabled(func() bool { return p.off() || unable != nil && unable() }).
					Children(func() {
						ui.Icon(icon).Style(fontSize(16), s.TextColor(s.Palette.TextMuted))
						ui.Text(text).Style(s.SingleLine(true), s.Grow(1))
					}).
					OnClick(a.do(func() {
						open.Set(false)
						p.save(rowKey, func(team map[string]any) {
							if at := state.TeamModelIndex(team, p.part, identitySelection(key)); at >= 0 {
								change(team, at)
							}
						}, nil)
					}))
			}
			first := func() bool { return index() == 0 }
			ui.Show(func() bool { return count() > 1 }, func() {
				item("Make first choice", iconArrowToTop, first, func(team map[string]any, at int) { state.MoveTeamModel(team, p.part, at, 0) })
				item("Move up", iconArrowUp, first, func(team map[string]any, at int) { state.MoveTeamModel(team, p.part, at, at-1) })
				item("Move down", iconArrowDown, func() bool { return index() >= count()-1 }, func(team map[string]any, at int) { state.MoveTeamModel(team, p.part, at, at+1) })
			})
			item("Remove", iconTrash, nil, func(team map[string]any, at int) { state.RemoveTeamModel(team, p.part, at) })
		})
	}, ui.Placement{Align: s.End, Offset: 6})
}

func (p *teamPart) addBackup() {
	a, e := p.a, p.e
	key := p.r.key + ".add"
	open := a.settingsMenu(e, key)
	saving := live(a, func() bool { return e.saving[key] })
	b := ui.ButtonBase().Label(p.title+": Add backup").Disabled(func() bool { return saving() || p.off() }).
		Style(s.Height(scaled(teamControlHeight)), s.Radius(8), s.Gap(8), s.Align(s.Center), s.Justify(s.Start), s.AlignSelf(s.Start), s.Padding(0, 8, 0, 0),
			s.TextColor(s.Palette.TextMuted), s.Hover(s.Background(s.Palette.SurfaceHover))).
		Children(func() {
			ui.Box().Style(s.Width(scaled(teamRankWidth)), s.Height(scaled(teamRankWidth)), s.Radius(999), s.BorderWidth(1), s.BorderStyle(s.Dashed),
				s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true), s.Dynamic(func() s.Attr {
					return s.BorderColor(ui.Current().Theme().TextMuted.Alpha(0.6))
				})).Children(func() {
				ui.Show(saving, func() {
					ui.Spinner().Style(s.Width(14), s.Height(14))
				}, func() {
					ui.Icon(iconPlus).Style(fontSize(14))
				})
			})
			ui.Text("Add backup")
		}).
		OnClick(a.do(func() {
			a.settings.modelQuery.Set("")
			open.Set(!open.Peek())
		}))
	p.modelMenu(b, open, teamModelMenu{
		width:   func() float32 { return teamModelMenuWidth * textScale.Get() },
		current: func() [2]string { return [2]string{} },
		notSet:  func() bool { return false },
		hideOld: true,
		rank: func(instance, model string) int {
			if slices.ContainsFunc(teamRoleModels(&e.config, p.id, p.part), func(sel state.ModelSelection) bool {
				return sel.InstanceID == instance && sel.Model == model
			}) {
				return 1
			}
			return 0
		},
		pick: func(sel *state.ModelSelection) {
			p.save(key, func(team map[string]any) {
				state.SetTeamModelAt(team, p.part, state.TeamModelCount(team, p.part), *sel)
			}, nil)
		},
	})
}
