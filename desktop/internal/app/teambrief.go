package app

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"unicode/utf16"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"

	"github.com/fijar-lazuardy/lokal/desktop/internal/state"
)

// teamPlanQuestion is the id of the server's question for approving a plan.
const teamPlanQuestion = "team_plan_approval"

// The server's limits on a brief (AgentTeamBriefContent).
const (
	maxBriefGoal   = 1000
	maxBriefChecks = 20
	maxBriefCheck  = 500
	maxBriefLimits = 2000
	maxBriefPlan   = 8000
)

// briefTexts is a brief as its text fields have it, with one check a line.
type briefTexts struct{ goal, checks, limits, plan string }

func textsOf(b state.TeamBrief) briefTexts {
	return briefTexts{b.Goal, strings.Join(b.DoneWhen, "\n"), b.Limits, b.Plan}
}

func (t briefTexts) trimmed() briefTexts {
	return briefTexts{strings.TrimSpace(t.goal), strings.TrimSpace(t.checks), strings.TrimSpace(t.limits), strings.TrimSpace(t.plan)}
}

// doneWhen lists the checks. Untouched ones stay as they are in was, where a
// check may have more than a line.
func (t briefTexts) doneWhen(was state.TeamBrief) []string {
	if strings.TrimSpace(t.checks) == textsOf(was).trimmed().checks {
		return was.DoneWhen
	}
	out := []string{}
	for _, line := range strings.Split(t.checks, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			out = append(out, line)
		}
	}
	return out
}

// problem says why the server would not take this edit of was, or is "".
func (t briefTexts) problem(was state.TeamBrief) string {
	t = t.trimmed()
	// The server counts as JavaScript does.
	over := func(text string, limit int) bool { return len(utf16.Encode([]rune(text))) > limit }
	tooLong := func(what string, limit int) string {
		return fmt.Sprintf("%s can have at most %d characters.", what, limit)
	}
	checks := t.doneWhen(was)
	switch {
	case t.goal == "":
		return "Write a goal."
	case over(t.goal, maxBriefGoal):
		return tooLong("The goal", maxBriefGoal)
	case len(checks) == 0:
		return "Add at least one check."
	case len(checks) > maxBriefChecks:
		return fmt.Sprintf("There can be at most %d checks.", maxBriefChecks)
	case slices.ContainsFunc(checks, func(c string) bool { return over(c, maxBriefCheck) }):
		return tooLong("A check", maxBriefCheck)
	case over(t.limits, maxBriefLimits):
		return tooLong("The limits", maxBriefLimits)
	case t.plan == "":
		return "Write a plan."
	case over(t.plan, maxBriefPlan):
		return tooLong("The plan", maxBriefPlan)
	}
	return ""
}

// briefDraft is what the user is writing about a plan: their own version of
// it, or what the lead should change. It belongs to a thread and the revision
// it was begun on, and outlives its card.
type briefDraft struct {
	revision string
	editing  bool
	base     briefTexts

	goal, checks, limits, plan, feedback *ui.Signal[string]
}

func newBriefDraft(b state.TeamBrief, editing bool) *briefDraft {
	d := &briefDraft{editing: editing, goal: ui.NewSignal(""), checks: ui.NewSignal(""),
		limits: ui.NewSignal(""), plan: ui.NewSignal(""), feedback: ui.NewSignal("")}
	d.fill(b)
	return d
}

func (d *briefDraft) fill(b state.TeamBrief) {
	d.revision, d.base = b.RevisionID, textsOf(b)
	d.goal.Set(d.base.goal)
	d.checks.Set(d.base.checks)
	d.limits.Set(d.base.limits)
	d.plan.Set(d.base.plan)
}

func (d *briefDraft) texts() briefTexts {
	return briefTexts{d.goal.Get(), d.checks.Get(), d.limits.Get(), d.plan.Get()}
}

// written reports words of the user's own, which a newer plan may not replace.
func (d *briefDraft) written() bool {
	if d.editing {
		return d.texts().trimmed() != d.base.trimmed()
	}
	return strings.TrimSpace(d.feedback.Get()) != ""
}

// openBrief is the brief of the open thread. Called with e locked.
func (a *App) openBrief(e *Env) state.TeamBrief {
	if th := a.loaded(e); th != nil && th.Info.TeamBrief != nil {
		return *th.Info.TeamBrief
	}
	return state.TeamBrief{}
}

// asksForPlan reports the request that the open thread's brief waits on. One
// being answered stays so, as the brief moves on before the request does.
// Called with e locked.
func (a *App) asksForPlan(e *Env, p pendingRequest) bool {
	b := a.openBrief(e)
	return p.threadID == a.threadID && b.RevisionID != "" && (b.PendingApprovalRequestID == p.id || a.responding[p.id] && a.planAnswers[p.id])
}

// syncBriefDraft follows the open thread's brief: a draft for a plan that was
// answered goes, and one with nothing written takes over the newer plan.
func (a *App) syncBriefDraft() {
	e := a.env(a.envID)
	if a.page != pageThread || e == nil {
		return
	}
	e.lock()
	defer e.unlock()
	key := e.ID() + "/" + a.threadID
	d, b := a.briefDrafts[key], a.openBrief(e)
	switch {
	case d == nil || b.RevisionID == "":
	case b.PendingApprovalRequestID == "":
		delete(a.briefDrafts, key)
	case b.RevisionID != d.revision && !d.written():
		d.fill(b)
	}
}

// teamPlanCard has the user approve, change or edit a team's plan.
func (a *App) teamPlanCard(e *Env, p pendingRequest, busy func() bool) {
	titledCard(p, "Approve this plan?", 10, func() {
		ui.DynamicOn(live(a, func() string { return a.openBrief(e).RevisionID }), func(string) {
			// What is shown and what is answered are the same revision.
			a.planForm(e, p, ui.Untrack(live(a, func() state.TeamBrief { return a.openBrief(e) })), busy)
		})
	})
}

type planMode int

const (
	planReading planMode = iota
	planEditing
	planRequesting
)

func (a *App) planForm(e *Env, p pendingRequest, brief state.TeamBrief, busy func() bool) {
	key := e.ID() + "/" + p.threadID
	draft := func() *briefDraft { return a.briefDrafts[key] }
	scroll := func(children func()) { a.cardScroll(e, 440, 10, children) }
	outdated := live(a, func() bool { d := draft(); return d != nil && d.revision != brief.RevisionID })
	ui.Show(func() bool { return outdated() && !busy() }, func() {
		ui.Row().Style(s.Wrap(true), s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Text("The lead changed the plan while you were writing.").Role(ui.RoleAlert).
				Style(fontSize(12), s.TextColor(s.Palette.Warning))
			ui.Button("See the new plan").OnClick(a.do(func() { delete(a.briefDrafts, key) }))
			ui.Show(live(a, func() bool { d := draft(); return d != nil && d.editing }), func() {
				ui.Button("Keep my version").OnClick(a.do(func() {
					if d := draft(); d != nil {
						d.revision, d.base = brief.RevisionID, textsOf(brief)
					}
				}))
			})
		})
	})
	mode := live(a, func() planMode {
		switch d := draft(); {
		case d == nil:
			return planReading
		case d.editing:
			return planEditing
		}
		return planRequesting
	})
	ui.DynamicOn(mode, func(m planMode) {
		d := ui.Untrack(live(a, draft))
		if d == nil {
			m = planReading
		}
		answer := func(decision, feedback string, edited *briefTexts) {
			payload := map[string]any{"threadId": p.threadID, "revisionId": brief.RevisionID, "decision": decision}
			if feedback != "" {
				payload["feedback"] = feedback
			}
			if edited != nil {
				payload["brief"] = briefPayload(*edited, brief)
			}
			a.answerTeamBrief(e, p, payload)
		}
		buttons := func(children func()) {
			ui.Row().Style(s.Wrap(true), s.Gap(8), s.Align(s.Center)).Children(func() {
				children()
				a.dismissPlanButton(e, p, busy)
				ui.Show(busy, func() { ui.Spinner() })
			})
		}
		switch m {
		case planReading:
			scroll(func() { a.briefText(key, brief) })
			buttons(func() {
				a.planFoldButton(key, brief)
				ui.PrimaryButton("Approve plan").Disabled(busy).OnClick(a.do(func() { answer("approve", "", nil) }))
				ui.Button("Request changes").Disabled(busy).OnClick(a.do(func() { a.briefDrafts[key] = newBriefDraft(brief, false) }))
				ui.Button("Edit").Disabled(busy).OnClick(a.do(func() { a.briefDrafts[key] = newBriefDraft(brief, true) }))
			})
		case planRequesting:
			scroll(func() { a.briefText(key, brief) })
			ui.TextArea(d.feedback).Lines(2, 5).Placeholder("What should the lead change?").Label("What to change").
				Disabled(busy).AutoFocus()
			blank := func() bool { return strings.TrimSpace(d.feedback.Get()) == "" }
			buttons(func() {
				a.planFoldButton(key, brief)
				ui.PrimaryButton("Send").Disabled(func() bool { return busy() || blank() }).
					OnClick(a.do(func() { answer("request_changes", strings.TrimSpace(d.feedback.Peek()), nil) }))
				ui.Button("Cancel").Disabled(busy).OnClick(a.do(func() { delete(a.briefDrafts, key) }))
			})
		case planEditing:
			field := func(label, name string, value *ui.Signal[string], low, high int) {
				ui.Column().Style(s.Gap(4)).Children(func() {
					detailHeading(label)
					ui.TextArea(value).Lines(low, high).Label(name).Disabled(busy)
				})
			}
			scroll(func() {
				field("Goal", "Edit goal", d.goal, 2, 4)
				field("Done when (one check a line)", "Edit checks", d.checks, 3, 8)
				field("Limits", "Edit limits", d.limits, 1, 4)
				field("Plan", "Edit plan", d.plan, 6, 14)
			})
			// Text the server already has needs no second look.
			changed := func() bool { return d.texts().trimmed() != textsOf(brief).trimmed() }
			problem := func() string {
				if !changed() {
					return ""
				}
				return d.texts().problem(brief)
			}
			ui.Show(func() bool { return problem() != "" }, func() {
				ui.Text(problem).Role(ui.RoleAlert).Style(fontSize(12), s.TextColor(s.Palette.Danger))
			})
			buttons(func() {
				ui.PrimaryButton("Approve my version").Disabled(func() bool { return busy() || outdated() || problem() != "" }).
					OnClick(a.do(func() {
						var edited *briefTexts
						if changed() {
							t := d.texts()
							edited = &t
						}
						answer("approve", "", edited)
					}))
				ui.Button("Discard edits").Disabled(busy).OnClick(a.do(func() { delete(a.briefDrafts, key) }))
			})
		}
	})
}

// briefPayload is an edited brief as the server takes it, without empty parts.
func briefPayload(t briefTexts, was state.TeamBrief) map[string]any {
	t = t.trimmed()
	out := map[string]any{"goal": t.goal, "doneWhen": t.doneWhen(was), "plan": t.plan}
	if t.limits != "" {
		out["limits"] = t.limits
	}
	return out
}

// briefText is the brief to read, with a long plan folded.
func (a *App) briefText(key string, b state.TeamBrief) {
	part := func(title string, content func()) {
		ui.Column().Style(s.Gap(4)).Children(func() {
			detailHeading(title)
			content()
		})
	}
	text := func(t string) {
		ui.Text(t).Selectable().Style(breakLong(func() string { return t }))
	}
	part("Goal", func() { text(b.Goal) })
	part("Done when", func() { checkList(b.DoneWhen) })
	if b.Limits != "" {
		part("Limits", func() { text(b.Limits) })
	}
	if b.Plan == "" {
		return
	}
	part("Plan", func() {
		view := func(md string) {
			a.markdownView(func() string { return md }, &a.md, func(v *markdown.ViewElement) { v.Style(breakLong(func() string { return md })) })
		}
		if !longPlan(b.Plan) {
			view(b.Plan)
			return
		}
		open := a.planShownWhole(key, b)
		ui.Show(open, func() { view(b.Plan) }, func() {
			ui.Column().Style(s.MaxHeight(416), s.Overflow(s.Clip)).Children(func() { view(planPreview(b.Plan)) })
		})
	})
}

func (a *App) planShownWhole(key string, b state.TeamBrief) func() bool {
	return live(a, func() bool { return a.planOpen[key+"/"+b.RevisionID] })
}

// planFoldButton is with the card's buttons, where a long plan cannot push it away.
func (a *App) planFoldButton(key string, b state.TeamBrief) {
	if !longPlan(b.Plan) {
		return
	}
	open := a.planShownWhole(key, b)
	ui.Button(func() string {
		if open() {
			return "Show less"
		}
		return "Show all"
	}).OnClick(a.do(func() { a.planOpen[key+"/"+b.RevisionID] = !a.planOpen[key+"/"+b.RevisionID] }))
}

func checkList(checks []string) {
	ui.Column().Style(s.Gap(2)).Children(func() {
		for _, check := range checks {
			ui.Row().Style(s.Gap(8), s.Align(s.Start)).Children(func() {
				ui.Text("•").Style(s.TextColor(s.Palette.TextMuted))
				ui.Text(check).Selectable().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), breakLong(func() string { return check }))
			})
		}
	})
}

func (a *App) answerTeamBrief(e *Env, p pendingRequest, payload map[string]any) {
	if a.responding[p.id] {
		return
	}
	a.responding[p.id], a.planAnswers[p.id], a.sendErr = true, true, ""
	later(a, func(ctx context.Context) (json.RawMessage, error) {
		return e.backend.Call(ctx, "orchestration.answerTeamBrief", payload)
	}, func(_ json.RawMessage, err error) {
		if err != nil {
			delete(a.responding, p.id)
			a.sendErr = "Not answered: " + friendly(err)
			return
		}
		delete(a.briefDrafts, e.ID()+"/"+p.threadID)
	})
}

func (a *App) dismissPlanButton(e *Env, p pendingRequest, busy func() bool) {
	ui.Button("Dismiss").Disabled(busy).OnClick(a.do(func() {
		a.responding[p.id], a.planAnswers[p.id], a.sendErr = true, true, ""
		a.command(e, map[string]any{"type": "thread.user-input.dismiss", "threadId": p.threadID, "requestId": p.id},
			"Not answered: ", func(err error) {
				if err != nil {
					delete(a.responding, p.id)
					return
				}
				delete(a.briefDrafts, e.ID()+"/"+p.threadID)
			})
	}))
}

var planStatusText = map[state.PlanStatus]string{
	state.PlanWaiting:          "Waiting for you",
	state.PlanApproved:         "Approved",
	state.PlanChangesRequested: "You asked for changes",
	state.PlanNotApproved:      "Not approved",
}

// planSummary is the open thread's team plan, empty without one.
type planSummary struct{ revision, status string }

func (a *App) teamPlanNow(e *Env) func() planSummary {
	return live(a, func() planSummary {
		th := a.loaded(e)
		if th == nil || th.Info.TeamBrief == nil {
			return planSummary{}
		}
		team, ok := e.config.AgentTeam(th.Info.AgentTeamID)
		return planSummary{th.Info.TeamBrief.RevisionID, planStatusText[th.PlanStatus(ok && team.PlanApproval)]}
	})
}

// teamPlanSection says in the ring popup what the thread's team is after:
// three lines of its goal until asked for all of it.
func (a *App) teamPlanSection(e *Env, now func() planSummary) {
	ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
		detailHeading("Team plan")
		ui.Spacer()
		ui.Text(func() string { return now().status }).Style(fontSize(12), s.TextColor(func() s.Color {
			switch now().status {
			case planStatusText[state.PlanApproved]:
				return s.Palette.Success
			case planStatusText[state.PlanWaiting]:
				return s.Palette.Warning
			}
			return s.Palette.TextMuted
		}))
	})
	ui.DynamicOn(func() string { return now().revision }, func(string) {
		b := ui.Untrack(live(a, func() state.TeamBrief { return a.openBrief(e) }))
		goal := breakLong(func() string { return b.Goal })
		ui.DynamicOn(a.ring.planOpen.Get, func(all bool) {
			ui.Column().Style(s.Gap(4), fontSize(13)).Children(func() {
				if !all {
					ui.Text(b.Goal).Style(goal, s.MaxLines(3))
					return
				}
				ui.Text(b.Goal).Selectable().Style(goal)
				checkList(b.DoneWhen)
			})
		})
	})
	label := func() string {
		if a.ring.planOpen.Get() {
			return "Show less"
		}
		return "Show all"
	}
	ui.ButtonBase().Label(label).Style(s.Justify(s.Start), s.AlignSelf(s.Start), s.Padding(0, 4), s.Margin(0, -4), s.Radius(4), s.Hover(s.Background(s.Palette.SurfaceHover))).
		Children(func() { ui.Text(label).Style(fontSize(13), s.FontWeight(600), s.TextColor(s.Palette.Accent)) }).
		OnClick(func() { a.ring.planOpen.Set(!a.ring.planOpen.Peek()) })
}
