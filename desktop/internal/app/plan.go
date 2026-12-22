package app

import (
	"regexp"
	"strings"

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
func (a *App) planToggle(c *ui.Context, e *Env, th *state.Thread) {
	t := c.Theme()
	modes, p, ok := a.currentModes(e, th)
	on := modes.InteractionMode == state.PlanMode
	// A thread left in plan mode keeps the way out, whatever it runs on now.
	if !ok || (!on && !p.OffersPlanMode()) {
		return
	}
	label, next, fg := "Turn plan mode on", state.PlanMode, t.TextMuted
	tip := "Plan mode: the agent proposes a plan before it changes anything. Applies from the next turn."
	if on {
		label, next, fg = "Turn plan mode off", state.BuildMode, t.Accent
		tip = "Plan mode is on. Turn it off to build. Applies from the next turn."
	}
	enabled := e.conn.Kind == session.Ready && !a.changingMode(e, th) && !a.sending
	b := ui.ButtonBase(c).Label(label).Tooltip(tip).Disabled(!enabled).Padding(5, 8).Radius(8).Gap(6).AlignItems(ui.Center)
	if on || b.Hovered() {
		b.Background(t.SurfacePressed)
	}
	b.Children(func() {
		ui.Icon(c, iconListTodo).FontSize(15).TextColor(fg)
		text := ui.Text(c, "Plan").TextColor(fg).NoWrap()
		if on {
			text.FontWeight(600)
		}
	})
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
func (a *App) planCard(c *ui.Context, e *Env, it state.TurnItem) {
	t := c.Theme()
	var th *state.Thread
	if entry := e.threads[a.threadID]; entry != nil {
		th = entry.data
	}
	title, body := planText(it.Markdown)
	key := e.ID() + "/" + it.ID
	long, open := longPlan(it.Markdown) && !it.Streaming, a.planOpen[key]
	card(c).Gap(10).Padding(12, 14).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, iconListTodo).FontSize(15).TextColor(t.Accent)
			ui.Text(c, title).SingleLine().FontWeight(600).Grow(1).Basis(0).MinWidth(0)
			switch {
			case it.Streaming:
				ui.Text(c, "Writing…").FontSize(12).TextColor(t.TextMuted).NoWrap()
			case th != nil && th.PlanImplemented(it.PlanID):
				ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
					ui.Icon(c, iconCheck).FontSize(12).TextColor(t.Success)
					ui.Text(c, "Implemented").FontSize(12).TextColor(t.Success).NoWrap()
				})
			case th != nil && th.PlanSuperseded(it.PlanID):
				ui.Text(c, "Replaced").FontSize(12).TextColor(t.TextMuted).NoWrap()
			}
			b := ui.ButtonBase(c).Label("Copy plan").Padding(2, 8).Radius(6)
			if b.Hovered() {
				b.Background(t.SurfaceHover)
			}
			b.Children(func() { ui.Text(c, "Copy").FontSize(12).TextColor(t.TextMuted) })
			if b.Clicked() {
				c.WriteClipboard(strings.TrimRight(it.Markdown, " \t\r\n") + "\n")
				c.Toast("Copied")
			}
		})
		switch {
		case it.Streaming:
			markdown.Stream(c, body, &a.md)
		case long && !open:
			// A few very long lines pass the line count, so cap the height too.
			ui.Column(c).MaxHeight(416).Clip().Children(func() { markdown.View(c, planPreview(body), &a.md) })
		default:
			markdown.View(c, body, &a.md)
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
		ui.Row(c).Wrap().GapX(8).GapY(6).AlignItems(ui.Center).Children(func() {
			if long {
				label := "Show all"
				if open {
					label = "Show less"
				}
				if ui.Button(c, label).Clicked() {
					a.planOpen[key] = !open
					a.listState(e.ID() + "/" + a.threadID).HoldPlace()
				}
			}
			if !canImplement {
				return
			}
			ui.Row(c).Grow(1).Basis(110).Justify(ui.End).Children(func() {
				enabled := e.conn.Kind == session.Ready && !a.sending && !a.changingMode(e, th) && !a.implementing[plan.ID]
				if ui.PrimaryButton(c, "Implement").Tooltip("Leave plan mode and build this plan").Disabled(!enabled).Clicked() {
					a.implementPlan(e, th, plan)
				}
			})
		})
	})
}
