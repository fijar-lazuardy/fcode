package app

import (
	"regexp"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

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

// planToggle switches between planning and building.
func (a *App) planToggle(e *Env) {
	on := live(a, func() bool {
		modes, _, _ := a.currentModes(e, a.loaded(e))
		return modes.InteractionMode == state.PlanMode
	})
	either := func(planning, building string) func() string {
		return func() string {
			if on() {
				return planning
			}
			return building
		}
	}
	// A thread left in plan mode keeps the way out, whatever it runs on now.
	ui.Show(live(a, func() bool {
		_, p, ok := a.currentModes(e, a.loaded(e))
		return ok && (on() || p.OffersPlanMode())
	}), func() {
		fg := s.TextColor(func() s.Color {
			if on() {
				return s.Palette.Accent
			}
			return s.Palette.TextMuted
		})
		ui.ButtonBase().Label(either("Turn plan mode off", "Turn plan mode on")).
			Tooltip(either("Plan mode is on. Turn it off to build. Applies from the next turn.",
				"Plan mode: the agent proposes a plan before it changes anything. Applies from the next turn.")).
			Disabled(live(a, func() bool { return !a.modesOffered(e) })).
			Style(s.Padding(5, 8), s.Radius(8), s.Gap(6), s.Align(s.Center), lit(on, s.Palette.SurfacePressed, s.Palette.SurfacePressed)).
			Children(func() {
				ui.Icon(iconListTodo).Style(s.FontSize(15), fg)
				ui.Text("Plan").Style(fg, s.NoWrap(true), s.Dynamic(func() s.Attr {
					if on() {
						return s.FontWeight(600)
					}
					return s.Attr{}
				}))
			}).
			OnClick(a.do(func() {
				next := either(state.BuildMode, state.PlanMode)()
				if a.page == pageNewThread {
					key := a.draftKey(e)
					pick := a.modes[key]
					pick.InteractionMode = next
					a.modes[key] = pick
					return
				}
				a.setInteractionMode(e, a.threadID, next)
			}))
	})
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
func (a *App) planCard(e *Env, item func() state.TurnItem) {
	// PORT: planCard waits for its port to MyGo 1.0.
}
