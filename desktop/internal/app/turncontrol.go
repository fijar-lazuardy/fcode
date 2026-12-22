package app

import (
	"context"
	"encoding/json"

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
	id, kind, prompt string
	options          []approvalOption
	questions        []question // non-nil for user_input requests
}

var approvalHeadings = map[string]string{
	"command":         "Run this command?",
	"file-read":       "Read these files?",
	"file-change":     "Make these changes?",
	"permission":      "Grant this permission?",
	"mcp-elicitation": "A tool is asking for input",
	"user_input":      "The agent asked a question",
}

// pendingRequests lists what the run waits on, joined with the approval items
// that describe them. Called with e.mu held.
func pendingRequests(th *state.Thread) []pendingRequest {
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
		p := pendingRequest{id: r.ID, kind: r.Kind}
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

// requestCards stays until the server marks the request resolved. Called with e.mu held.
func (a *App) requestCards(e *Env) {
	// PORT: requestCards waits for its port to MyGo 1.0.
}

// userInputCard renders a card with the agent's questions and selection controls.
func (a *App) userInputCard(e *Env, th *state.Thread, p pendingRequest, busy bool) {
	draft := a.questionDrafts[p.id]
	if draft == nil {
		draft = &questionDraft{}
		a.questionDrafts[p.id] = draft
	}
	// TODO(mygo 1.0): card no longer takes a context: give the key to the element it makes with .Key
	card().Style(style.Gap(12), style.Padding(12, 14), style.Margin(0, 0, 8, 0)).Children(func() {
		ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
			ui.Box().Style(style.Width(7), style.Height(7), style.Radius(4), style.Background(style.Palette.Warning))
			ui.Text(approvalHeadings[p.kind]).Style(style.FontWeight(600))
		})
		for _, q := range p.questions {
			a.questionCard(q, draft)
		}
		ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
			answers := draft.answers(p.questions)
			canSubmit := answers != nil
			ui.PrimaryButton("Submit").Disabled(busy || !canSubmit).OnClick(func() {
				a.respond(e, p.id, map[string]any{
					"type": "runtime-request.respond", "threadId": th.ID, "requestId": p.id,
					"answers": answers,
				})
			})
			ui.Button("Dismiss").Disabled(busy).OnClick(func() {
				a.respond(e, p.id, map[string]any{"type": "thread.user-input.dismiss", "threadId": th.ID, "requestId": p.id})
			})
			if busy {
				ui.Spinner()
			}
		})
	})
}

func (a *App) respond(e *Env, requestID string, cmd map[string]any) {
	a.responding[requestID] = true
	a.sendErr = ""
	a.command(e, cmd, "Not answered: ", func(err error) {
		if err != nil {
			delete(a.responding, requestID)
		} else {
			delete(a.questionDrafts, requestID)
		}
	})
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
		ok = json.Unmarshal(th.Info.ModelSelection, &server) == nil && server.Model != ""
	} else if a.page == pageNewThread {
		for _, p := range e.shell.Projects {
			if p.ID == a.projectID {
				server, ok = e.config.NewThreadModel(p.DefaultModelSelection)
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
	var server state.ModelSelection
	if !picked || json.Unmarshal(th.Info.ModelSelection, &server) != nil || server.Model == "" {
		return false
	}
	return a.modelReplaced(key, th) || pick.Same(server)
}
