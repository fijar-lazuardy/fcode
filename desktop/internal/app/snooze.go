package app

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/fcode/desktop/internal/state"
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
func (a *App) snoozeMenu(m *ui.Menu, e *Env, threadID string) {
	a.snoozeTimes(m, e, func(c state.SnoozeChoice) { a.snoozeAs(e, threadID, c) },
		func() { a.openSnooze(itemID("thread", e.ID(), threadID)) })
}

func (a *App) snoozeTimes(m *ui.Menu, e *Env, choose func(state.SnoozeChoice), other func()) {
	e.lock()
	choices := e.config.SnoozeChoices(time.Now())
	e.unlock()
	for _, c := range choices {
		m.Item(c.Label + ", " + c.When).OnClick(a.do(func() { choose(c) }))
	}
	if len(choices) > 0 {
		m.Separator()
	}
	m.Item("Pick a Time…").OnClick(a.do(other))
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
	ui.Dialog(f.open, func(panel ui.Element) {
		panel.Style(s.BorderWidth(0))
		card().Style(s.Gap(14), s.Padding(18, 20), s.Width(fitWindow(380))).Children(func() {
			ui.Text("Snooze until").Style(fontSize(15), s.FontWeight(600))
			ui.Row().Style(s.Gap(8)).Children(func() {
				ui.DateInput(f.date).Label("Date").Style(s.Grow(1))
				ui.TimeInput(f.clock).Label("Time").Style(s.Grow(1))
			})
			ui.Show(live(a, func() bool { return f.err != "" }), func() {
				ui.Text(live(a, func() string { return f.err })).Role(ui.RoleAlert).Style(s.TextColor(s.Palette.Danger))
			})
			ui.Row().Style(s.Gap(8), s.Justify(s.End)).Children(func() {
				ui.Button("Cancel").OnClick(func() { f.open.Set(false) })
				ui.PrimaryButton("Snooze").OnClick(a.do(a.submitSnooze))
			})
		})
	})
}
