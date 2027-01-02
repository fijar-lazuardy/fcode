package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"hash/maphash"
	"slices"
	"strconv"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/lokal/desktop/internal/rpc"
	"github.com/fijar-lazuardy/lokal/desktop/internal/session"
	"github.com/fijar-lazuardy/lokal/desktop/internal/state"
)

// teamWatch is what is known of where the work of a thread's team stands.
type teamWatch struct {
	teamID string
	key    uint64 // of what the answer depends on, see teamKey
	stale  bool   // to be asked for
	conn   int    // the connection last asked over, see Env.connects
	asking bool
	answer state.TeamProgress
	// changing are the steps the user skips or undoes. They are true once the
	// server has answered, and leave with the next progress asked for.
	changing map[string]bool
}

var teamKeySeed = maphash.MakeSeed()

// teamKey changes when the server's answer about th may. It is worked out at
// every change of the app, streamed text included, so it only hashes what the
// server's rules read. Called with e locked.
func teamKey(e *Env, th *state.Thread) uint64 {
	var h maphash.Hash
	h.SetSeed(teamKeySeed)
	add := func(values ...string) {
		for _, v := range values {
			h.WriteString(v)
			h.WriteByte(0)
		}
	}
	deref := func(v *string) string {
		if v == nil {
			return ""
		}
		return *v
	}
	add(th.Info.AgentTeamID, deref(th.Info.ArchivedAt))
	h.Write(e.config.AgentTeamRaw(th.Info.AgentTeamID))
	h.Write(th.Info.TeamSkips)
	if b := th.Info.TeamBrief; b != nil && b.Decision != nil {
		d := b.Decision
		add(d.RevisionID, d.Status, d.TeamID, deref(d.AfterRunID), d.DecidedAt)
	}
	for _, r := range th.Runs {
		add(r.ID, r.Status)
	}
	if n := len(th.Messages); n > 0 {
		add(strconv.Itoa(n), th.Messages[n-1].ID)
	}
	for _, r := range th.RuntimeRequests {
		if r.Kind == "user_input" { // an answer lets a lead out of rounds go on
			add(r.ID, r.Status)
		}
	}
	for _, task := range th.Subagents {
		if task.Origin != "app_owned" {
			continue
		}
		add(task.ID, task.Status, deref(task.CompletedAt))
		if task.ReviewVerdict != nil {
			add(task.ReviewVerdict.Outcome)
		}
		// A deleted child's task no longer counts as running.
		if task.Active() && task.ChildThreadID != nil {
			if _, ok := e.summary(*task.ChildThreadID); !ok {
				add("gone")
			}
		}
	}
	return h.Sum64()
}

// syncTeamProgress asks where the open thread's team stands: as the thread
// opens, when the answer may have changed, and after a reconnect. One request
// for a thread is on its way at a time.
func (a *App) syncTeamProgress() {
	e := a.env(a.envID)
	open := ""
	if a.page == pageThread && e != nil {
		open = e.ID() + "/" + a.threadID
	}
	opened := open != a.teamWatched
	a.teamWatched = open
	if opened {
		clear(a.verdictsOpen)
	}
	if open == "" {
		return
	}
	threadID, w := a.threadID, a.teamWatches[open]
	e.lock()
	ready := e.conn.Kind == session.Ready
	if w != nil && (opened || w.conn != e.connects) {
		w.stale, w.conn = true, e.connects
	}
	th := a.loaded(e)
	if th == nil {
		e.unlock()
		return
	}
	if th.Info.AgentTeamID == "" || !e.config.HasAgentTeams() {
		delete(a.teamWatches, open)
		e.unlock()
		return
	}
	if w == nil {
		w = &teamWatch{stale: true, conn: e.connects, changing: map[string]bool{}}
		a.teamWatches[open] = w
	}
	if w.teamID != th.Info.AgentTeamID {
		w.teamID, w.answer = th.Info.AgentTeamID, state.TeamProgress{}
	}
	if key := teamKey(e, th); key != w.key {
		w.key, w.stale = key, true
	}
	e.unlock()
	if !w.stale || w.asking || !ready {
		return
	}
	w.stale, w.asking = false, true
	var settled []string
	for step, answered := range w.changing {
		if answered {
			settled = append(settled, step)
		}
	}
	teamID := w.teamID
	later(a, func(ctx context.Context) (state.TeamProgress, error) {
		var p state.TeamProgress
		raw, err := e.backend.Call(ctx, "orchestration.getTeamProgress", map[string]any{"threadId": threadID})
		if err == nil {
			err = json.Unmarshal(raw, &p)
		}
		return p, err
	}, func(p state.TeamProgress, err error) {
		w.asking = false
		for _, step := range settled {
			delete(w.changing, step)
		}
		var refused *rpc.FailError
		switch {
		case teamID != w.teamID:
		case err == nil:
			w.answer = p
		case errors.As(err, &refused):
			w.answer = state.TeamProgress{} // a server without the request
		}
	})
}

// openTeamWatch is what is known of the open thread's team, or nil.
func (a *App) openTeamWatch(e *Env) *teamWatch {
	return a.teamWatches[e.ID()+"/"+a.threadID]
}

func (a *App) skipTeamStep(e *Env, step string, skipped bool) {
	w, threadID := a.openTeamWatch(e), a.threadID
	if w == nil {
		return
	}
	if _, on := w.changing[step]; on {
		return
	}
	w.changing[step], a.sendErr = false, ""
	later(a, func(ctx context.Context) (json.RawMessage, error) {
		return e.backend.Call(ctx, "orchestration.setTeamStepSkipped", map[string]any{"threadId": threadID, "step": step, "skipped": skipped})
	}, func(_ json.RawMessage, err error) {
		w.changing[step], w.stale = true, true
		if err != nil {
			failed := "Not skipped: "
			if !skipped {
				failed = "Skip not undone: "
			}
			if a.page == pageThread && a.envID == e.ID() && a.threadID == threadID {
				a.sendErr = failed + friendly(err)
			} else {
				a.fail(failed + friendly(err))
			}
		}
	})
}

// roleName is a role as the Teams page calls it.
func roleName(role string) string {
	if text, ok := teamRoleText[role]; ok {
		return text.title
	}
	return role
}

// The marks of a step differ in shape, so they read without color.
var stepLooks = map[string]struct {
	word  string
	icon  *ui.SVG
	color s.Color
}{
	"todo":    {"To do", iconCircle, s.Palette.TextMuted},
	"running": {wordRunning, iconCircleDot, s.Palette.Accent},
	"done":    {wordDone, iconCheck, s.Palette.Success},
	"skipped": {"Skipped", iconSkip, s.Palette.TextMuted},
}

func roundsText(limit int) string {
	switch limit {
	case 0:
		return "This team allows no fix after a failed review. Reply to let it go on."
	case 1:
		return "The lead used its one fix round. Reply to let it go on."
	}
	return fmt.Sprintf("The lead used its %d fix rounds. Reply to let it go on.", limit)
}

type stepRow struct {
	state.TeamStep
	busy bool
}

// anyRoom is more than the steps and the child list are ever tall.
const anyRoom = 10000

// roomAboveCards is how tall the steps and the child list may be together: a
// team's thread that waits for the user keeps its card and message box in
// reach, however short the window. Called with e locked.
func (a *App) roomAboveCards(e *Env, window float32) float32 {
	w := a.openTeamWatch(e)
	th := a.loaded(e)
	if a.page != pageThread || th == nil || w == nil || len(w.answer.Steps) == 0 && (w.answer.Rounds == nil || !w.answer.Rounds.Waiting) {
		return anyRoom
	}
	requests := pendingRequests(th)
	for _, t := range e.shell.AskingBelow(a.threadID) {
		if entry := e.asking[t.ID]; entry != nil && entry.data.HasSnapshot {
			requests = append(requests, pendingRequests(entry.data)...)
		}
	}
	if len(requests) == 0 {
		return anyRoom
	}
	// About the most a card, the header and the message box take besides the
	// card's text, as in a narrow window, and the least of that text.
	return max(40, window-440-80)
}

// aboveCards holds what a thread shows above its cards.
func (a *App) aboveCards(e *Env) {
	a.refs.steps = nil
	if a.page != pageThread {
		return
	}
	size := ui.Current().Size()
	room := live(a, func() float32 { return a.roomAboveCards(e, size.Get().Height) })
	ui.Column().Style(s.Dynamic(func() s.Attr {
		if r := room(); r < anyRoom {
			return s.Of(s.MaxHeight(r), s.Overflow(s.Scroll))
		}
		return s.Of()
	})).Children(func() {
		a.teamSteps(e)
		a.childList(e)
	})
}

// teamSteps shows where a Fixed team's work stands, with what the user may skip,
// and that a lead out of fix rounds waits for them.
func (a *App) teamSteps(e *Env) {
	steps := ui.NewMemoFunc(live(a, func() []stepRow {
		w := a.openTeamWatch(e)
		if w == nil || a.page != pageThread {
			return nil
		}
		var out []stepRow
		for _, step := range w.answer.Steps {
			_, busy := w.changing[step.Step]
			out = append(out, stepRow{step, busy})
		}
		return out
	}), slices.Equal)
	waiting := live(a, func() string {
		if w := a.openTeamWatch(e); w != nil && a.page == pageThread {
			if r := w.answer.Rounds; r != nil && r.Waiting {
				return roundsText(r.Limit)
			}
		}
		return ""
	})
	// Always there, so that the cards can ask how tall it is.
	box := ui.Column()
	a.refs.steps = box.Size()
	box.Children(func() {
		ui.Show(func() bool { return len(steps.Get()) > 0 || waiting() != "" }, func() {
			ui.Column().Style(s.Gap(4), s.Padding(0, 4, 8, 4)).Children(func() {
				ui.Show(func() bool { return len(steps.Get()) > 0 }, func() {
					ui.Row().Label("Team steps").Style(s.Wrap(true), s.Gap(4), s.Align(s.Center)).Children(func() {
						ui.For(steps.Get, func(r stepRow) string { return r.Step }, func(r stepRow) { a.teamStep(e, r) })
					})
				})
				ui.Show(func() bool { return waiting() != "" }, func() {
					ui.Row().Style(s.Gap(8), s.Align(s.Start), s.Padding(0, 8)).Children(func() {
						ui.Icon(iconCircleAlert).Style(iconSize(16), s.TextColor(s.Palette.Warning), s.NoShrink(true))
						ui.Text(waiting).Role(ui.RoleStatus).Style(textSmall, s.Grow(1), s.Basis(0), s.MinWidth(0))
					})
				})
			})
		})
	})
}

func (a *App) teamStep(e *Env, r stepRow) {
	look, known := stepLooks[r.State]
	if !known {
		look = stepLooks["todo"]
		look.word = r.State
	}
	name := roleName(r.Step)
	label := name + ": " + look.word
	content := func() {
		switch r.State {
		case "done":
			ui.Icon(iconCheck).Style(iconSize(12), s.TextColor(s.Palette.Success), s.NoShrink(true))
		case "running":
			ui.Box().Style(s.Width(8), s.Height(8), s.Radius(999), s.Background(s.Palette.Accent), s.NoShrink(true))
		case "skipped":
			ui.Icon(iconSkip).Style(iconSize(12), s.TextColor(pal.textFaint), s.NoShrink(true))
		default:
			ui.Box().Style(s.Width(8), s.Height(8), s.Radius(999), s.Background(pal.textFaint), s.NoShrink(true))
		}
		text := ui.Text(name).Style(textSmall, s.NoWrap(true), s.Strikethrough(r.State == "skipped"))
		if r.State == "running" {
			text.Style(semibold, s.TextColor(s.Palette.Text))
		} else {
			text.Style(s.TextColor(s.Palette.TextMuted))
		}
	}
	narrow := live(a, func() bool { return a.narrowRows(e) })
	chip := s.Of(s.Gap(8), s.Align(s.Center), s.Padding(4, 8), s.Radius(8))
	if !r.CanSkip && !r.CanUndo {
		ui.Row().Label(label).Style(chip).Children(content)
		return
	}
	item, skip := "Skip this step", true
	if !r.CanSkip {
		item, skip = "Undo skip", false
	}
	step := chipButton(label, never).Disabled(r.busy).
		Style(chip, s.Hover(s.Background(s.Palette.SurfaceHover)), s.Disabled(s.Opacity(0.5))).
		Children(func() {
			content()
			ui.Show(func() bool { return !narrow() }, func() {
				ui.Icon(iconChevron).Style(iconSize(12), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
			})
		})
	menuButton(step, s.Start, nil, func(m *menu) {
		m.item(iconSkip, item).onClick(a.do(func() { a.skipTeamStep(e, r.Step, skip) }))
	})
}

type verdictLook struct {
	word  string
	icon  *ui.SVG
	color s.Color
}

var verdicts = map[string]verdictLook{
	"pass":         {"Pass", iconCheck, s.Palette.Success},
	"fail":         {"Fail", iconX, s.Palette.Danger},
	"not_verified": {"Not verified", iconTriangleAlert, s.Palette.Warning},
	"missing":      {"No verdict", iconCircleAlert, s.Palette.Warning},
}

// verdictButton shows a finished review's verdict, which opens what it found.
func (a *App) verdictButton(e *Env, r childRow, verdict verdictLook) {
	key := e.ID() + "/" + r.id
	open := a.verdictsOpen[key]
	if open == nil {
		open = ui.NewSignal(false)
		a.verdictsOpen[key] = open
	}
	b := ui.ButtonBase().Label("Verdict of "+r.title+": "+verdict.word).
		Style(s.Padding(4, 8), s.Radius(8), s.Gap(8), s.Align(s.Center), s.NoShrink(true), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
			s.Margin(0, 8, 0, 0), // the list's scroll bar
			lit(open.Get, s.Palette.SurfacePressed, s.Palette.SurfaceHover)).
		Children(func() {
			ui.Icon(verdict.icon).Style(iconSize(12), s.TextColor(verdict.color))
			ui.Text(verdict.word).Style(textSmall, s.NoWrap(true), s.TextColor(verdict.color))
		}).
		OnClick(a.do(func() { open.Set(!open.Peek()) }))
	fit := fitWindow(420)
	ui.PopoverBase(b, open, func(panel ui.Element) {
		panel.Style(popupLook, s.Width(fit))
		size := ui.Current().Size()
		ui.ScrollView().Style(s.MaxHeight(func() float32 { return min(360, size.Get().Height*0.6) })).Children(func() {
			verdictDetails(ui.Untrack(live(a, func() state.ReviewVerdict { return a.verdict(e, r.verdictTask) })))
		})
	}, ui.Placement{Align: s.End, Offset: 6})
}

// verdict is what the review task id found. Called with e locked.
func (a *App) verdict(e *Env, id string) state.ReviewVerdict {
	if th := a.loaded(e); th != nil {
		for _, task := range th.Subagents {
			if task.ID == id && task.ReviewVerdict != nil {
				return *task.ReviewVerdict
			}
		}
	}
	return state.ReviewVerdict{}
}

func verdictDetails(v state.ReviewVerdict) {
	text := func(t string, style ...s.Attr) {
		ui.Text(t).Selectable().Style(append(style, breakLong(func() string { return t }))...)
	}
	ui.Column().Style(s.Gap(12), s.Padding(12, 16), textControl).Children(func() {
		if len(v.Checks) == 0 && len(v.Findings) == 0 {
			text("The reviewer gave no checks or findings.", s.TextColor(s.Palette.TextMuted))
		}
		for _, check := range v.Checks {
			look, known := verdicts[check.Status]
			if !known || check.Status == "missing" { // an outcome, not a check's status
				look.word, look.icon, look.color = check.Status, iconCircle, s.Palette.TextMuted
			}
			ui.Row().Style(s.Gap(8), s.Align(s.Start)).Children(func() {
				ui.Icon(look.icon).Style(iconSize(16), s.TextColor(look.color), s.NoShrink(true))
				ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(4)).Children(func() {
					text(check.Check)
					ui.Text(look.word).Style(textSmall, s.FontWeight(600), s.TextColor(look.color))
					if check.Reason != "" {
						text(check.Reason, textSmall, s.TextColor(s.Palette.TextMuted))
					}
				})
			})
		}
		if len(v.Findings) > 0 {
			ui.Column().Style(s.Gap(4)).Children(func() {
				detailHeading("Findings")
				checkList(v.Findings)
			})
		}
	})
}
