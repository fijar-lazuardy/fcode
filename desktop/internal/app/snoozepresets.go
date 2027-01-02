package app

import (
	"slices"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/lokal/desktop/internal/state"
)

// afterSome stands among the days of a preset for a duration.
const afterSome = "after"

var snoozeUnits = []struct {
	name    string
	minutes int
}{{"days", 24 * 60}, {"hours", 60}, {"minutes", 1}}

type snoozePresetForm struct {
	e      *Env
	old    *state.SnoozePreset // nil for a new one
	when   *ui.Signal[string]  // afterSome or a day
	amount *ui.Signal[float64]
	unit   *ui.Signal[string]
	clock  *ui.Signal[time.Time]
	err    string
}

func newSnoozePresetForm(e *Env, old *state.SnoozePreset) *snoozePresetForm {
	f := &snoozePresetForm{
		e: e, old: old, when: ui.NewSignal(afterSome), amount: ui.NewSignal(2.0), unit: ui.NewSignal("hours"),
		clock: ui.NewSignal(time.Date(2000, 1, 1, 9, 0, 0, 0, time.Local)),
	}
	switch {
	case old == nil:
	case old.Kind == "after":
		for _, u := range snoozeUnits {
			if old.Minutes%u.minutes == 0 {
				f.amount.Set(float64(old.Minutes / u.minutes))
				f.unit.Set(u.name)
				break
			}
		}
	default:
		f.when.Set(old.Day)
		if at, err := time.ParseInLocation("15:04", old.Time, time.Local); err == nil {
			f.clock.Set(at)
		}
	}
	return f
}

func (f *snoozePresetForm) preset() state.SnoozePreset {
	if f.when.Peek() != afterSome {
		return state.SnoozePreset{Kind: "at", Day: f.when.Peek(), Time: f.clock.Peek().Format("15:04")}
	}
	minutes := int(f.amount.Peek())
	for _, u := range snoozeUnits {
		if u.name == f.unit.Peek() {
			minutes *= u.minutes
		}
	}
	return state.SnoozePreset{Kind: "after", Minutes: minutes}
}

func snoozeSetting(e *Env) setting {
	return setting{e: e, key: "snoozePresets", title: "Snooze choices"}
}

func (a *App) saveSnoozePreset() {
	f := a.settings.snooze
	if f == nil {
		return
	}
	p := f.preset()
	f.err = ""
	if f.old != nil && *f.old == p {
		a.settings.snooze = nil
		return
	}
	f.e.lock()
	listed := slices.Contains(f.e.config.SnoozePresets(), p)
	full := f.old == nil && f.e.config.SnoozePresetsFull()
	patch := f.e.config.SnoozePatch(f.old, &p)
	f.e.unlock()
	switch {
	case p.Minutes > state.MaxSnoozeMinutes:
		f.err = "At most 30 days."
	case listed:
		f.err = "This choice is already in the list."
	case full:
		f.err = "The list is full. Remove a choice first."
	default:
		a.saveSetting(snoozeSetting(f.e), patch, func(err error) {
			if err == nil && a.settings.snooze == f {
				a.settings.snooze = nil
			}
		})
	}
}

func (a *App) snoozePresets(e *Env) {
	r := snoozeSetting(e)
	muted := s.TextColor(s.Palette.TextMuted)
	off := a.settingOff(r)
	locked := live(a, r.locked)
	presets := live(a, func() []state.SnoozePreset { return e.config.SnoozePresets() })
	form := func() *snoozePresetForm {
		if f := a.settings.snooze; f != nil && f.e == e {
			return f
		}
		return nil
	}
	editing := live(a, func() bool { return form() != nil })
	adding := live(a, func() bool { return form() != nil && form().old == nil })

	serverHeading(e, nil)
	settingsCard(func() {
		ui.Row().Style(s.Wrap(true), s.GapX(16), s.GapY(8), s.Padding(12, 0), s.Align(s.Center)).Children(func() {
			ui.Column().Style(s.Grow(1), s.Basis(120), s.MinWidth(0), s.Gap(4)).Children(func() {
				ui.Text(r.title).Style(textBody)
				ui.Text("What the snooze menu offers.").Style(textSmall, muted)
			})
			ui.Show(func() bool { return !locked() }, func() {
				full := live(a, func() bool { return e.config.SnoozePresetsFull() })
				ui.Row().Style(s.Wrap(true), s.Gap(8), s.Align(s.Center), s.Shrink(0)).Children(func() {
					ui.Show(live(a, func() bool { return !e.config.DefaultSnoozePresets() }), func() {
						normalButton("Back to defaults").Disabled(func() bool { return off() || editing() }).
							OnClick(a.do(func() { a.saveSetting(r, state.ResetSnoozePatch(), nil) }))
					})
					normalButton("Add choice", withIcon(iconPlus)).Disabled(func() bool { return off() || editing() || full() }).
						OnClick(a.do(func() { a.settings.snooze = newSnoozePresetForm(e, nil) }))
				})
			})
		})
		ui.Show(func() bool { return len(presets()) == 0 && !adding() }, func() {
			divided(func() {
				ui.Text("None. The menu still has Pick a time.").Style(textControl, muted, s.Padding(12, 0))
			})
		})
		ui.For(presets, func(p state.SnoozePreset) state.SnoozePreset { return p }, func(p state.SnoozePreset) {
			divided(func() {
				ui.Show(live(a, func() bool { return form() != nil && form().old != nil && *form().old == p }), func() { a.snoozePresetEditor(off) }, func() {
					ui.Row().Style(s.Gap(4), s.Padding(8, 0), s.Align(s.Center), tall(32)).Children(func() {
						ui.Text(p.Name()).Style(textBody, s.Grow(1), s.MinWidth(0))
						ui.Show(func() bool { return !locked() }, func() {
							blocked := func() bool { return off() || editing() }
							iconButton(iconPencil, "Edit "+p.Name()).Disabled(blocked).
								OnClick(a.do(func() { a.settings.snooze = newSnoozePresetForm(e, &p) }))
							iconButton(iconX, "Remove "+p.Name()).Disabled(blocked).OnClick(a.do(func() {
								e.lock()
								patch := e.config.SnoozePatch(&p, nil)
								e.unlock()
								a.saveSetting(r, patch, nil)
							}))
						})
					})
				})
			})
		})
		ui.Show(adding, func() {
			divided(func() { a.snoozePresetEditor(off) })
		})
	})
	a.settingNotes(r)
	ui.Show(live(a, func() bool { return !locked() && e.config.SnoozePresetsFull() }), func() {
		footNote("8 is the most.")
	})
}

func (a *App) snoozePresetEditor(off func() bool) {
	f := a.settings.snooze
	ui.Column().Style(s.Gap(12), s.Padding(12, 0)).Children(func() {
		ui.Row().Style(s.Wrap(true), s.Gap(8), s.Align(s.Center)).Children(func() {
			selectBox(f.when, append([]string{afterSome}, state.SnoozeDays...), func(v string) string {
				if v == afterSome {
					return "In"
				}
				return state.SnoozeDayName(v)
			}).Label("Day").Disabled(off)
			ui.Show(func() bool { return f.when.Get() == afterSome }, func() {
				numberField(f.amount, 1, state.MaxSnoozeMinutes, 1).Label("Amount")
				selectBox(f.unit, []string{"minutes", "hours", "days"}).Label("Unit").Disabled(off)
			}, func() {
				ui.Text("at").Style(s.TextColor(s.Palette.TextMuted))
				timeField(f.clock).Label("Time")
			})
		})
		failure := live(a, func() string { return f.err })
		ui.Show(func() bool { return failure() != "" }, func() {
			ui.Text(failure).Role(ui.RoleAlert).Style(textSmall, s.TextColor(s.Palette.Danger))
		})
		buttonRow(func() {
			quietButton("Cancel").Disabled(off).OnClick(a.do(func() {
				a.settings.snooze = nil
				delete(a.settings.failed, snoozeSetting(f.e).id())
			}))
			mainButton("Save choice").Disabled(off).OnClick(a.do(a.saveSnoozePreset))
		})
	})
}
