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
			Style(s.Padding(5, 6), s.Radius(8), s.Gap(4), s.Align(s.Center), lit(on, s.Palette.SurfacePressed, s.Palette.SurfacePressed)).
			Children(func() {
				ui.Icon(iconListTodo).Style(fontSize(15), fg)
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
	key := e.ID() + "/" + th.ID
	a.sending[key], a.sendErr = "", ""
	id := session.NewID()
	a.dispatchMessage(e, map[string]any{
		"type": "message.dispatch", "commandId": id, "messageId": id, "threadId": th.ID,
		"text": implementPrompt + strings.TrimSpace(p.Markdown), "dispatchMode": map[string]any{"type": "start_immediately"},
		"createdBy": "user", "creationSource": "web",
		"sourcePlanRef": map[string]any{"threadId": p.ThreadID, "planId": p.ID},
	}, nil, func(err error) {
		delete(a.sending, key)
		if err != nil {
			delete(a.implementing, p.ID)
			a.sayNotSent(key, "Plan not implemented: "+friendly(err))
		}
	})
}

// planShown is what a plan's card shows besides its text.
type planShown struct {
	state                    string // Writing…, Implemented, Replaced or ""
	long, open, canImplement bool
	enabled                  bool // Implement can be pressed now
}

func (a *App) planCard(e *Env, item *ui.Memo[state.TurnItem]) {
	key := e.ID() + "/" + item.Peek().ID
	parts := ui.NewMemo(func() [2]string {
		title, body := planText(item.Get().Markdown)
		return [2]string{title, body}
	})
	body := func() string { return parts.Get()[1] }
	shown := ui.NewMemo(live(a, func() planShown {
		it := item.Get()
		out := planShown{long: longPlan(it.Markdown) && !it.Streaming, open: a.planOpen[key]}
		th := a.loaded(e)
		switch {
		case it.Streaming:
			out.state = "Writing…"
		case th != nil && th.PlanImplemented(it.PlanID):
			out.state = "Implemented"
		case th != nil && th.PlanSuperseded(it.PlanID):
			out.state = "Replaced"
		}
		if th != nil {
			plan, ok := th.OpenPlan()
			out.canImplement = ok && plan.ID == it.PlanID && !a.readOnly(e)
			out.enabled = out.canImplement && e.conn.Kind == session.Ready && !a.isSending(a.draftKey(e)) && !a.changingMode(e, th) && !a.implementing[plan.ID]
		}
		return out
	}))
	card().Style(s.Gap(10), s.Padding(12, 14)).Children(func() {
		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Icon(iconListTodo).Style(fontSize(15), s.TextColor(s.Palette.Accent))
			ui.Text(func() string { return parts.Get()[0] }).Style(s.SingleLine(true), s.FontWeight(600), s.Grow(1), s.Basis(0), s.MinWidth(0))
			ui.DynamicOn(func() string { return shown.Get().state }, func(state string) {
				switch state {
				case "":
				case "Implemented":
					ui.Row().Style(s.Gap(4), s.Align(s.Center)).Children(func() {
						ui.Icon(iconCheck).Style(fontSize(12), s.TextColor(s.Palette.Success))
						ui.Text(state).Style(fontSize(12), s.TextColor(s.Palette.Success), s.NoWrap(true))
					})
				default:
					ui.Text(state).Style(fontSize(12), s.TextColor(s.Palette.TextMuted), s.NoWrap(true))
				}
			})
			ui.ButtonBase().Label("Copy plan").Style(s.Padding(2, 8), s.Radius(6), s.Hover(s.Background(s.Palette.SurfaceHover))).
				Children(func() { ui.Text("Copy").Style(fontSize(12), s.TextColor(s.Palette.TextMuted)) }).
				OnClick(func() { copyText(strings.TrimRight(item.Peek().Markdown, " \t\r\n") + "\n") })
		})
		ui.Show(func() bool { p := shown.Get(); return p.long && !p.open }, func() {
			// A few very long lines pass the line count, so cap the height too.
			ui.Column().Style(s.MaxHeight(416), s.Overflow(s.Clip)).Children(func() {
				a.markdownView(func() string { return planPreview(body()) }, &a.md, func(v *markdown.ViewElement) { v.Style(breakLong(body)) })
			})
		}, func() {
			a.withMath(body, func() bool { return item.Get().Streaming }, func() {
				markdown.Stream(body, func() bool { return !item.Get().Streaming }, &a.md).Style(breakLong(body))
			})
		})
		ui.Show(func() bool { p := shown.Get(); return p.long || p.canImplement }, func() {
			ui.Row().Style(s.Wrap(true), s.GapX(8), s.GapY(6), s.Align(s.Center)).Children(func() {
				ui.Show(func() bool { return shown.Get().long }, func() {
					ui.Button(func() string {
						if shown.Get().open {
							return "Show less"
						}
						return "Show all"
					}).OnClick(a.do(func() {
						a.planOpen[key] = !a.planOpen[key]
						a.refs.timeline.HoldPlace()
					}))
				})
				ui.Show(func() bool { return shown.Get().canImplement }, func() {
					ui.Row().Style(s.Grow(1), s.Basis(110), s.Justify(s.End)).Children(func() {
						ui.PrimaryButton("Implement").Tooltip("Leave plan mode and build this plan").
							Disabled(func() bool { return !shown.Get().enabled }).
							OnClick(a.do(func() {
								e.lock()
								defer e.unlock()
								if th := a.loaded(e); th != nil {
									if plan, ok := th.OpenPlan(); ok && plan.ID == item.Peek().PlanID {
										a.implementPlan(e, th, plan)
									}
								}
							}))
					})
				})
			})
		})
	})
}
