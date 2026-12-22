package app

import (
	"regexp"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"

	"github.com/fijar-lazuardy/fcode/desktop/internal/session"
	"github.com/fijar-lazuardy/fcode/desktop/internal/state"
)

// implementPrompt is T3's PLAN_IMPLEMENTATION_PROMPT_PREFIX.
const implementPrompt = "PLEASE IMPLEMENT THIS PLAN:\n"

var (
	planHeading = regexp.MustCompile(`(?m)^[ \t]{0,3}#{1,6}[ \t]+(.+)$`)
	headingLine = regexp.MustCompile(`^\s{0,3}#{1,6}\s+(.+)$`)
)

// planText splits a plan into its title and the rest, without the heading the
// card already shows. Ported from packages/shared/src/proposedPlanText.ts.
func planText(md string) (title, body string) {
	title = "Proposed plan"
	if m := planHeading.FindStringSubmatch(md); m != nil && strings.TrimSpace(m[1]) != "" {
		title = strings.TrimSpace(m[1])
	}
	lines := strings.Split(strings.ReplaceAll(strings.TrimSpace(md), "\r\n", "\n"), "\n")
	skipBlank := func() {
		for len(lines) > 0 && strings.TrimSpace(lines[0]) == "" {
			lines = lines[1:]
		}
	}
	if headingLine.MatchString(lines[0]) {
		lines = lines[1:]
	}
	skipBlank()
	if len(lines) > 0 {
		if m := headingLine.FindStringSubmatch(lines[0]); m != nil && strings.EqualFold(strings.TrimSpace(m[1]), "summary") {
			lines = lines[1:]
			skipBlank()
		}
	}
	return title, strings.Join(lines, "\n")
}

func longPlan(md string) bool { return len(md) > 900 || strings.Count(md, "\n") >= 20 }

// planPreview is the first ten lines of a long plan that say something.
func planPreview(body string) string {
	seen := 0
	for i, rest := 0, body; ; {
		line, after, more := strings.Cut(rest, "\n")
		if strings.TrimSpace(line) != "" {
			if seen == 10 {
				return strings.TrimSpace(body[:i])
			}
			seen++
		}
		if !more {
			return body
		}
		i, rest = i+len(line)+1, after
	}
}

// planToggle switches between planning and building. Called with e.mu held.
func (a *App) planToggle(e *Env, th *state.Thread) {
	modes, p, ok := a.currentModes(e, th)
	on := modes.InteractionMode == state.PlanMode
	// A thread left in plan mode keeps the way out, whatever it runs on now.
	if !ok || (!on && !p.OffersPlanMode()) {
		return
	}
	label, next, fg := "Turn plan mode on", state.PlanMode, s.Palette.TextMuted
	tip := "Plan mode: the agent proposes a plan before it changes anything. Applies from the next turn."
	if on {
		label, next, fg = "Turn plan mode off", state.BuildMode, s.Palette.Accent
		tip = "Plan mode is on. Turn it off to build. Applies from the next turn."
	}
	enabled := e.conn.Kind == session.Ready && !a.changingMode(e, th) && !a.sending
	b := ui.ButtonBase().Label(label).Tooltip(tip).Disabled(!enabled).Style(s.Padding(5, 8), s.Radius(8), s.Gap(6), s.Align(s.Center))
	// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
	if on || b.Hovered() {
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		b.Background(s.Palette.SurfacePressed)
	}
	b.Children(func() {
		ui.Icon(iconListTodo).Style(s.FontSize(15), s.TextColor(fg))
		text := ui.Text("Plan").Style(s.TextColor(fg), s.NoWrap(true))
		if on {
			// TODO(mygo 1.0): .FontWeight is an attribute now: put s.FontWeight(…) in the element's Style, given a signal or a function of the state
			text.FontWeight(600)
		}
	})
	// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … })
	if !b.Clicked() {
		return
	}
	if a.page == pageNewThread {
		key := a.draftKey(e)
		pick := a.modes[key]
		pick.InteractionMode = next
		a.modes[key] = pick
		return
	}
	a.setInteractionMode(e, th.ID, next)
}

func (a *App) setInteractionMode(e *Env, threadID, mode string) {
	a.changeMode(e, threadID, "thread.interaction-mode.set", "interactionMode", mode, "Plan mode not changed: ")
}

// implementPlan leaves plan mode and sends the plan back as the next message,
// with a reference that marks it implemented on the server.
func (a *App) implementPlan(e *Env, th *state.Thread, p state.Plan) {
	a.implementing[p.ID] = true
	if th.Info.InteractionMode != state.BuildMode {
		a.setInteractionMode(e, th.ID, state.BuildMode)
	}
	a.sending, a.sendErr = true, ""
	id := session.NewID()
	a.dispatchMessage(e, map[string]any{
		"type": "message.dispatch", "commandId": id, "messageId": id, "threadId": th.ID,
		"text": implementPrompt + strings.TrimSpace(p.Markdown), "dispatchMode": map[string]any{"type": "start_immediately"},
		"createdBy": "user", "creationSource": "web",
		"sourcePlanRef": map[string]any{"threadId": p.ThreadID, "planId": p.ID},
	}, nil, func(err error) {
		a.sending = false
		if err != nil {
			delete(a.implementing, p.ID)
			a.sendErr = "Plan not implemented: " + friendly(err)
		}
	})
}

// planCard is called with e.mu held.
func (a *App) planCard(e *Env, it state.TurnItem) {
	c := ui.Current()
	var th *state.Thread
	if entry := e.threads[a.threadID]; entry != nil {
		th = entry.data
	}
	title, body := planText(it.Markdown)
	key := e.ID() + "/" + it.ID
	long, open := longPlan(it.Markdown) && !it.Streaming, a.planOpen[key]
	card().Style(s.Gap(10), s.Padding(12, 14)).Children(func() {
		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Icon(iconListTodo).Style(s.FontSize(15), s.TextColor(s.Palette.Accent))
			ui.Text(title).Style(s.SingleLine(true), s.FontWeight(600), s.Grow(1), s.Basis(0), s.MinWidth(0))
			switch {
			case it.Streaming:
				ui.Text("Writing…").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.NoWrap(true))
			case th != nil && th.PlanImplemented(it.PlanID):
				ui.Row().Style(s.Gap(4), s.Align(s.Center)).Children(func() {
					ui.Icon(iconCheck).Style(s.FontSize(12), s.TextColor(s.Palette.Success))
					ui.Text("Implemented").Style(s.FontSize(12), s.TextColor(s.Palette.Success), s.NoWrap(true))
				})
			case th != nil && th.PlanSuperseded(it.PlanID):
				ui.Text("Replaced").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.NoWrap(true))
			}
			b := ui.ButtonBase().Label("Copy plan").Style(s.Padding(2, 8), s.Radius(6))
			// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
			if b.Hovered() {
				// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
				b.Background(s.Palette.SurfaceHover)
			}
			b.Children(func() { ui.Text("Copy").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted)) })
			b.OnClick(func() {
				c.WriteClipboard(strings.TrimRight(it.Markdown, " \t\r\n") + "\n")
				c.Toast("Copied")
			})
		})
		// TODO(mygo 1.0): this switch runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		switch {
		case it.Streaming:
			markdown.Stream(body, &a.md)
		case long && !open:
			// A few very long lines pass the line count, so cap the height too.
			ui.Column().Style(s.MaxHeight(416), s.Overflow(s.Clip)).Children(func() { markdown.View(planPreview(body), &a.md) })
		default:
			markdown.View(body, &a.md)
		}
		var plan state.Plan
		canImplement := false
		if th != nil {
			plan, canImplement = th.OpenPlan()
			canImplement = canImplement && plan.ID == it.PlanID
		}
		if !long && !canImplement {
			return
		}
		ui.Row().Style(s.Wrap(true), s.GapX(8), s.GapY(6), s.Align(s.Center)).Children(func() {
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if long {
				label := "Show all"
				if open {
					label = "Show less"
				}
				// TODO(mygo 1.0): this handler changes a.planOpen[key], which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
				ui.Button(label).OnClick(func() {
					a.planOpen[key] = !open
					a.listState(e.ID() + "/" + a.threadID).HoldPlace()
				})
			}
			if !canImplement {
				return
			}
			ui.Row().Style(s.Grow(1), s.Basis(110), s.Justify(s.End)).Children(func() {
				enabled := e.conn.Kind == session.Ready && !a.sending && !a.changingMode(e, th) && !a.implementing[plan.ID]
				ui.PrimaryButton("Implement").Tooltip("Leave plan mode and build this plan").Disabled(!enabled).OnClick(func() {
					a.implementPlan(e, th, plan)
				})
			})
		})
	})
}
