package app

import (
	"slices"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/fcode/desktop/internal/state"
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

	sectionLabel(r.title)
	card().Children(func() {
		ui.Show(func() bool { return len(presets()) == 0 && !adding() }, func() {
			ui.Text("None. The menu still has Pick a Time.").Style(muted, s.Padding(12, 16))
		})
		line := func(first func() bool) ui.Element {
			return ui.Column().Style(s.Padding(6, 16), s.Dynamic(func() s.Attr {
				if first() {
					return s.Attr{}
				}
				return s.Of(s.BorderWidth(1, 0, 0, 0), s.BorderColor(s.Palette.Border))
			}))
		}
		ui.For(presets, func(p state.SnoozePreset) state.SnoozePreset { return p }, func(p state.SnoozePreset) {
			line(func() bool { all := presets(); return len(all) > 0 && all[0] == p }).Children(func() {
				ui.Show(live(a, func() bool { return form() != nil && form().old != nil && *form().old == p }), func() { a.snoozePresetEditor(off) }, func() {
					ui.Row().Style(s.Gap(4), s.Align(s.Center), s.MinHeight(32)).Children(func() {
						ui.Text(p.Name()).Style(s.Grow(1), s.MinWidth(0))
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
			line(func() bool { return len(presets()) == 0 }).Children(func() { a.snoozePresetEditor(off) })
		})
	})
	a.settingNotes(r)
	ui.Show(func() bool { return !locked() }, func() {
		full := live(a, func() bool { return e.config.SnoozePresetsFull() })
		ui.Row().Style(s.Wrap(true), s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Button("Add choice").Disabled(func() bool { return off() || editing() || full() }).
				OnClick(a.do(func() { a.settings.snooze = newSnoozePresetForm(e, nil) }))
			ui.Show(live(a, func() bool { return !e.config.DefaultSnoozePresets() }), func() {
				ui.Button("Back to defaults").Disabled(func() bool { return off() || editing() }).
					OnClick(a.do(func() { a.saveSetting(r, state.ResetSnoozePatch(), nil) }))
			})
			ui.Show(full, func() { ui.Text("8 is the most.").Style(s.FontSize(12), muted) })
		})
	})
}

func (a *App) snoozePresetEditor(off func() bool) {
	f := a.settings.snooze
	ui.Column().Style(s.Gap(10), s.Padding(6, 0)).Children(func() {
		ui.Row().Style(s.Wrap(true), s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.SelectNamed(f.when, append([]string{afterSome}, state.SnoozeDays...), func(v string) string {
				if v == afterSome {
					return "In"
				}
				return state.SnoozeDayName(v)
			}).Label("Day").Disabled(off)
			ui.Show(func() bool { return f.when.Get() == afterSome }, func() {
				ui.NumberInput(f.amount, 1, state.MaxSnoozeMinutes, 1).Label("Amount")
				ui.Select(f.unit, []string{"minutes", "hours", "days"}).Label("Unit").Disabled(off)
			}, func() {
				ui.Text("at").Style(s.TextColor(s.Palette.TextMuted))
				ui.TimeInput(f.clock).Label("Time")
			})
		})
		failure := live(a, func() string { return f.err })
		ui.Show(func() bool { return failure() != "" }, func() {
			ui.Text(failure).Role(ui.RoleAlert).Style(s.FontSize(12), s.TextColor(s.Palette.Danger))
		})
		ui.Row().Style(s.Wrap(true), s.Gap(8), s.Justify(s.End)).Children(func() {
			ui.Button("Cancel").Disabled(off).OnClick(a.do(func() {
				a.settings.snooze = nil
				delete(a.settings.failed, snoozeSetting(f.e).id())
			}))
			ui.PrimaryButton("Save choice").Disabled(off).OnClick(a.do(a.saveSnoozePreset))
		})
	})
}
