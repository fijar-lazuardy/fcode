package app

import (
	"context"
	"encoding/json"
	"slices"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/fcode/desktop/internal/session"
	"github.com/fijar-lazuardy/fcode/desktop/internal/state"
)

// command dispatches cmd with a fresh commandId; a failure shows in the
// composer, prefixed with failed, unless failed is empty.
func (a *App) command(e *Env, cmd map[string]any, failed string, done func(error)) {
	cmd["commandId"] = session.NewID()
	later(a, func(ctx context.Context) (json.RawMessage, error) {
		return e.backend.Dispatch(ctx, cmd)
	}, func(_ json.RawMessage, err error) {
		if err != nil && failed != "" {
			a.sendErr = failed + friendly(err)
		}
		if done != nil {
			done(err)
		}
	})
}

// threadCommand is the shared helper for thread lifecycle actions (F1).
// It builds a command with type and threadId plus optional extra fields.
func (a *App) threadCommand(e *Env, typ, threadID string, extra map[string]any, failed string, done func(error)) {
	cmd := map[string]any{"type": typ, "threadId": threadID}
	for k, v := range extra {
		cmd[k] = v
	}
	a.command(e, cmd, failed, done)
}

type approvalOption struct {
	Decision string `json:"decision"`
	Label    string `json:"label"`
	Warning  string `json:"warning"`
}

var defaultApprovalOptions = []approvalOption{
	{Decision: "accept", Label: "Allow once"},
	{Decision: "acceptForSession", Label: "Allow for this session"},
	{Decision: "decline", Label: "Decline"},
}

type pendingRequest struct {
	threadID         string // the thread that asks
	from             string // its title when that is a child of the open one
	id, kind, prompt string
	options          []approvalOption
	questions        []question   // non-nil for user_input requests
	agent            agentRequest // secret and link requests only
}

var approvalHeadings = map[string]string{
	"command":         "Run this command?",
	"file-read":       "Read these files?",
	"file-change":     "Make these changes?",
	"permission":      "Grant this permission?",
	"mcp-elicitation": "A tool is asking for input",
	"user_input":      "The agent asked a question",
	secretRequest:     "The agent needs a secret",
	linkRequest:       "Link another machine?",
}

// pendingRequests lists what the run waits on, joined with the approval items
// that describe them. Called with e.mu held.
func pendingRequests(th *state.Thread) []pendingRequest {
	return append(runtimeRequests(th), agentRequests(th)...)
}

func runtimeRequests(th *state.Thread) []pendingRequest {
	if !slices.ContainsFunc(th.RuntimeRequests, func(r state.RuntimeRequest) bool { return r.Status == "pending" }) {
		return nil // the usual case, asked on every streamed token
	}
	approvalItems := map[string]json.RawMessage{}
	questionItems := map[string]state.TurnItem{}
	for _, it := range th.TurnItems {
		switch it.Type {
		case "approval_request":
			approvalItems[rawString(it.Raw, "requestId")] = it.Raw
		case "user_input_request":
			questionItems[rawString(it.Raw, "requestId")] = it
		}
	}
	var out []pendingRequest
	for _, r := range th.RuntimeRequests {
		if r.Status != "pending" || approvalHeadings[r.Kind] == "" {
			continue
		}
		p := pendingRequest{threadID: th.ID, id: r.ID, kind: r.Kind}
		if r.Kind == "user_input" {
			if it, ok := questionItems[r.ID]; ok {
				p.questions = parseQuestions(it)
			}
		}
		var item struct {
			Title   string           `json:"title"`
			Prompt  string           `json:"prompt"`
			Reason  string           `json:"reason"`
			Options []approvalOption `json:"options"`
		}
		_ = json.Unmarshal(approvalItems[r.ID], &item)
		p.prompt = firstNonEmpty(item.Prompt, item.Title, item.Reason)
		p.options = item.Options
		if len(p.options) == 0 {
			p.options = defaultApprovalOptions
		}
		out = append(out, p)
	}
	return out
}

func firstNonEmpty(s ...string) string {
	for _, v := range s {
		if v != "" {
			return v
		}
	}
	return ""
}

// requestCards stays until the server marks the request resolved.
func (a *App) requestCards(e *Env) {
	ui.For(live(a, func() []pendingRequest {
		if th := a.loaded(e); th != nil {
			return pendingRequests(th)
		}
		return nil
	}), func(p pendingRequest) string { return p.id }, func(p pendingRequest) { a.answerCard(e, p) })
}

func (a *App) answerCard(e *Env, p pendingRequest) {
	busy := live(a, func() bool { return a.responding[p.id] })
	switch {
	case p.kind == "user_input" && len(p.questions) == 1 && p.questions[0].ID == teamPlanQuestion:
		// The brief may arrive after the request, or not at all from an older server.
		ui.Show(live(a, func() bool { return a.asksForPlan(e, p) }),
			func() { a.teamPlanCard(e, p, busy) }, func() { a.userInputCard(e, p, busy) })
		return
	case p.kind == "user_input" && len(p.questions) > 0:
		a.userInputCard(e, p, busy)
		return
	case p.kind == secretRequest:
		a.secretCard(e, p, busy)
		return
	case p.kind == linkRequest:
		a.linkCard(e, p, busy)
		return
	}
	requestCard(p, 10, func() {
		if p.prompt != "" {
			ui.Text(p.prompt).Selectable().Style(breakLong(func() string { return p.prompt }), style.Font("monospace"), style.FontSize(12.5), style.MaxLines(8),
				style.Padding(8, 10), style.Radius(8), style.Background(style.Palette.SurfaceHover))
		}
		ui.Row().Style(style.Wrap(true), style.Gap(8), style.Align(style.Center)).Children(func() {
			if p.kind == "user_input" {
				ui.Text("No questions to show.").Style(style.TextColor(style.Palette.TextMuted), style.Grow(1))
				a.dismissButton(e, p, busy)
				return
			}
			for _, o := range p.options {
				btn := ui.Button[string]
				if o.Decision == "accept" {
					btn = ui.PrimaryButton[string]
				}
				btn(o.Label).Disabled(busy).OnClick(a.do(func() {
					a.respond(e, p.id, map[string]any{
						"type": "runtime-request.respond", "threadId": p.threadID, "requestId": p.id, "decision": o.Decision,
					})
				}))
			}
			ui.Show(busy, func() { ui.Spinner() })
		})
		for _, o := range p.options {
			if o.Warning != "" {
				ui.Text(o.Label+": "+o.Warning).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
			}
		}
	})
}

func requestCard(p pendingRequest, gap float32, children func()) {
	titledCard(p, approvalHeadings[p.kind], gap, children)
}

func titledCard(p pendingRequest, heading string, gap float32, children func()) {
	card().Style(style.Gap(gap), style.Padding(12, 14), style.Margin(0, 0, 8, 0)).Children(func() {
		if p.from != "" {
			ui.Text("From “"+p.from+"”").Style(style.SingleLine(true), style.FontSize(12), style.TextColor(style.Palette.TextMuted))
		}
		ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
			ui.Box().Style(style.Width(7), style.Height(7), style.Radius(4), style.Background(style.Palette.Warning))
			ui.Text(heading).Style(style.FontWeight(600))
		})
		children()
	})
}

// cardScroll holds the text of a card, however long. The card's buttons go
// below it, so they stay in reach. rest is about what the rest of the card, the
// header and the message box take of the window.
func (a *App) cardScroll(e *Env, rest, gap float32, children func()) {
	size := ui.Current().Size()
	list := live(a, func() float32 { return a.childListHeight(e) })
	room := live(a, func() float32 { return a.roomAboveCards(e, size.Get().Height) })
	steps := a.refs.steps
	ui.ScrollView().Style(style.MaxHeight(func() float32 {
		h := size.Get().Height
		var line float32
		if steps != nil {
			line = steps.Get().Height
		}
		taken := rest
		if room() < anyRoom { // a narrow window wraps the card and the message box
			taken = max(rest, 360)
		}
		return max(80, min(h*0.6, h-taken-min(room(), list()+line)))
	})).Children(func() {
		ui.Column().Style(style.Gap(gap)).Children(children)
	})
}

func (a *App) dismissButton(e *Env, p pendingRequest, busy func() bool) {
	ui.Button("Dismiss").Disabled(busy).OnClick(a.do(func() {
		a.respond(e, p.id, map[string]any{"type": "thread.user-input.dismiss", "threadId": p.threadID, "requestId": p.id})
	}))
}

// userInputCard is a card with the agent's questions and selection controls.
func (a *App) userInputCard(e *Env, p pendingRequest, busy func() bool) {
	draft := a.questionDrafts[p.id]
	if draft == nil {
		draft = newQuestionDraft(p.questions)
		a.questionDrafts[p.id] = draft
	}
	requestCard(p, 12, func() {
		a.cardScroll(e, 320, 12, func() {
			for _, q := range p.questions {
				a.questionCard(p.id, q, draft[q.ID])
			}
		})
		a.uploadRow(questionKey(p.id, ""))
		answered := live(a, func() bool { return a.questionAnswers(p, draft) != nil })
		ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
			ui.PrimaryButton("Submit").Disabled(func() bool { return busy() || !answered() }).OnClick(a.do(func() {
				a.answerQuestions(e, p, a.questionAnswers(p, draft))
			}))
			a.dismissButton(e, p, busy)
			ui.Show(busy, func() { ui.Spinner() })
		})
	})
}

func (a *App) respond(e *Env, requestID string, cmd map[string]any) {
	a.responding[requestID] = true
	a.sendErr = ""
	a.command(e, cmd, "Not answered: ", func(err error) { a.responded(requestID, err) })
}

func (a *App) responded(requestID string, err error) {
	if err != nil {
		delete(a.responding, requestID)
		return
	}
	a.questionDrafts[requestID].clear() // its card may still show
	delete(a.questionDrafts, requestID)
	a.forgetQuestionFiles(requestID)
}

func (a *App) stop(e *Env, threadID, runID string) {
	a.stopping[runID] = true
	a.sendErr = ""
	a.command(e, map[string]any{"type": "run.interrupt", "threadId": threadID, "runId": runID, "holdQueue": true},
		"Not stopped: ", func(err error) {
			if err != nil {
				delete(a.stopping, runID)
			}
		})
}

// currentModel is what the composer will run with: the user's pick, else the
// thread's model, else the new-thread default. Called with e.mu held.
func (a *App) currentModel(e *Env, th *state.Thread) (state.ModelSelection, bool) {
	key := a.draftKey(e)
	var server state.ModelSelection
	ok := false
	if a.page == pageThread && th != nil && th.HasSnapshot {
		server = th.Info.ParsedModel
		ok = server.Model != ""
	} else if a.page == pageNewThread {
		for _, p := range e.shell.Projects {
			if p.ID == a.projectID {
				server, ok = e.config.NewThreadModel(p)
				if team, leads := a.currentTeam(e, nil); leads {
					server, ok = team.Lead, true
				}
			}
		}
	}
	if pick, picked := a.models[key]; picked && !(ok && a.modelReplaced(key, th)) {
		return pick, true
	}
	return server, ok
}

// modelReplaced reports that the stream is past the pick, so what the server
// has is newer: another client may have changed the model since.
func (a *App) modelReplaced(key string, th *state.Thread) bool {
	seq := a.modelSeqs[key]
	return a.page == pageThread && seq > 0 && th.Sequence >= seq
}

// modelCaughtUp reports a pick on the open thread that is over: the server has
// it, or something newer. Called with e.mu held.
func (a *App) modelCaughtUp(key string, th *state.Thread) bool {
	pick, picked := a.models[key]
	server := th.Info.ParsedModel
	if !picked || server.Model == "" {
		return false
	}
	return a.modelReplaced(key, th) || pick.Same(server)
}
