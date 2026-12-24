package app

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/fcode/desktop/internal/state"
)

// snoozeForm is the dialog that snoozes a thread until a time of choice.
type snoozeForm struct {
	open   *ui.Signal[bool]
	target string // sidebar item id of the thread
	date   *ui.Signal[time.Time]
	clock  *ui.Signal[time.Time]
	err    string
}

func newSnoozeForm() snoozeForm {
	return snoozeForm{open: ui.NewSignal(false), date: ui.NewSignal(time.Time{}), clock: ui.NewSignal(time.Time{})}
}

func (a *App) snooze(e *Env, threadID string, until time.Time) {
	a.threadAction(e, "thread.snooze", threadID, map[string]any{"snoozedUntil": isoTime(until)})
}

// snoozeAs snoozes for a choice shown earlier. A duration counts from now, and
// a time of a day stays the one shown, if it has not passed.
func (a *App) snoozeAs(e *Env, threadID string, choice state.SnoozeChoice) {
	now := time.Now()
	if choice.Preset.Kind == "after" {
		choice, _ = choice.Preset.At(now)
	}
	if !choice.Until.After(now) {
		a.sidebarErr = "That snooze time has passed. Choose another time."
		return
	}
	a.snooze(e, threadID, choice.Until)
}

// snoozeMenu fills the Snooze submenu of a thread.
func (a *App) snoozeMenu(m *ui.Menu, e *Env, threadID string) {
	e.lock()
	choices := e.config.SnoozeChoices(time.Now())
	e.unlock()
	for _, c := range choices {
		m.Item(c.Label + ", " + c.When).OnClick(a.do(func() { a.snoozeAs(e, threadID, c) }))
	}
	if len(choices) > 0 {
		m.Separator()
	}
	m.Item("Pick a Time…").OnClick(a.do(func() { a.openSnooze(e, threadID) }))
}

func (a *App) openSnooze(e *Env, threadID string) {
	f := &a.snoozing
	at := time.Now().Add(time.Hour).Truncate(time.Minute)
	f.target, f.err = itemID("thread", e.ID(), threadID), ""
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
	if e, th := a.threadAt(f.target); e != nil {
		a.snooze(e, th.ID, until)
	}
}

func (a *App) snoozeDialog() {
	f := &a.snoozing
	ui.Dialog(f.open, func(panel ui.Element) {
		panel.Style(s.BorderWidth(0))
		card().Style(s.Gap(14), s.Padding(18, 20), s.Width(380)).Children(func() {
			ui.Text("Snooze until").Style(s.FontSize(15), s.FontWeight(600))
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
