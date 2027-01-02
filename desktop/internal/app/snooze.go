package app

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/lokal/desktop/internal/state"
)

// snoozeForm is the dialog that snoozes threads until a time of choice.
type snoozeForm struct {
	open    *ui.Signal[bool]
	targets []string // sidebar item ids of the threads
	date    *ui.Signal[time.Time]
	clock   *ui.Signal[time.Time]
	err     string
}

func newSnoozeForm() snoozeForm {
	return snoozeForm{open: ui.NewSignal(false), date: ui.NewSignal(time.Time{}), clock: ui.NewSignal(time.Time{})}
}

func (a *App) snooze(e *Env, threadID string, until time.Time) {
	a.threadAction(e, "thread.snooze", threadID, map[string]any{"snoozedUntil": isoTime(until)})
}

func (a *App) snoozeAs(e *Env, threadID string, choice state.SnoozeChoice) {
	if until, ok := a.snoozeUntil(choice); ok {
		a.snooze(e, threadID, until)
	}
}

// snoozeUntil is when a choice shown earlier ends. A duration counts from now,
// and a time of a day stays the one shown, if it has not passed.
func (a *App) snoozeUntil(choice state.SnoozeChoice) (until time.Time, ok bool) {
	now := time.Now()
	if choice.Preset.Kind == "after" {
		choice, _ = choice.Preset.At(now)
	}
	if !choice.Until.After(now) {
		a.sidebarErr = "That snooze time has passed. Choose another time."
		return until, false
	}
	return choice.Until, true
}

// snoozeMenu fills the Snooze submenu of a thread.
func (a *App) snoozeMenu(m *menu, e *Env, threadID string) {
	a.snoozeTimes(m, e, func(c state.SnoozeChoice) { a.snoozeAs(e, threadID, c) },
		func() { a.openSnooze(itemID("thread", e.ID(), threadID)) })
}

func (a *App) snoozeTimes(m *menu, e *Env, choose func(state.SnoozeChoice), other func()) {
	e.lock()
	choices := e.config.SnoozeChoices(time.Now())
	e.unlock()
	for _, c := range choices {
		m.item(nil, c.Label+", "+c.When).onClick(a.do(func() { choose(c) }))
	}
	m.separator()
	m.item(nil, "Pick a time…").onClick(a.do(other))
}

func (a *App) openSnooze(ids ...string) {
	f := &a.snoozing
	at := time.Now().Add(time.Hour).Truncate(time.Minute)
	f.targets, f.err = ids, ""
	f.date.Set(at)
	f.clock.Set(at)
	f.open.Set(true)
}

func (a *App) submitSnooze() {
	f := &a.snoozing
	y, m, d := f.date.Peek().Date()
	clock := f.clock.Peek()
	until := time.Date(y, m, d, clock.Hour(), clock.Minute(), 0, 0, time.Local)
	if !until.After(time.Now()) {
		f.err = "Choose a time in the future."
		return
	}
	f.open.Set(false)
	if len(f.targets) > 1 {
		a.snoozeAll(f.targets, until)
	} else if e, th := a.threadAt(f.targets[0]); e != nil {
		a.snooze(e, th.ID, until)
	}
}

func (a *App) snoozeDialog() {
	f := &a.snoozing
	dialog(f.open, func() string { return "Snooze until" }, func() {
		ui.Column().Style(s.Gap(12)).Children(func() {
			choices := live(a, func() []state.SnoozeChoice {
				if len(f.targets) == 0 {
					return nil
				}
				e, _ := a.threadAt(f.targets[0])
				if e == nil {
					return nil
				}
				list := e.config.SnoozeChoices(time.Now())
				if len(list) > 4 {
					list = list[:4]
				}
				return list
			})
			ui.Show(func() bool { return len(choices()) > 0 }, func() {
				ui.Column().Style(s.Gap(listGap)).Children(func() {
					ui.For(choices, func(c state.SnoozeChoice) string { return c.Label + "|" + c.When }, func(c state.SnoozeChoice) {
						chosen := func() bool {
							y1, m1, d1 := f.date.Get().Date()
							clk := f.clock.Get()
							y2, m2, d2 := c.Until.Local().Date()
							return y1 == y2 && m1 == m2 && d1 == d2 && clk.Hour() == c.Until.Local().Hour() && clk.Minute() == c.Until.Local().Minute()
						}
						listRow(c.Label, chosen).Style(s.Width(s.Fill), s.PaddingX(12)).Children(func() {
							ui.Text(c.Label).Style(textControl, s.Grow(1), s.SingleLine(true))
							ui.Text(c.When).Style(textSmall, s.TextColor(pal.textFaint), s.NoWrap(true))
						}).OnClick(a.do(func() {
							if until, ok := a.snoozeUntil(c); ok {
								local := until.Local()
								f.date.Set(local)
								f.clock.Set(local)
								f.err = ""
							}
						}))
					})
				})
			})
			ui.Column().Style(s.Gap(4)).Children(func() {
				var date ui.Element
				ui.Row().Style(s.Gap(8)).Children(func() {
					ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(4)).Children(func() {
						ui.Text("Date").Style(textSmall, s.TextColor(s.Palette.TextMuted))
						date = dateField(f.date).Label("Date").Style(s.Width(s.Fill))
					})
					ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(4)).Children(func() {
						ui.Text("Time").Style(textSmall, s.TextColor(s.Palette.TextMuted))
						timeField(f.clock).Label("Time").Style(s.Width(s.Fill))
					})
				})
				fieldProblem(date, live(a, func() string { return f.err }))
			})
		})
	}, func() {
		quietButton("Cancel").OnClick(func() { f.open.Set(false) })
		mainButton("Snooze").OnClick(a.do(a.submitSnooze))
	})
}
