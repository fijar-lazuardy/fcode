package app

import (
	"context"
	"encoding/json"

	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/fcode/desktop/internal/session"
	"github.com/fijar-lazuardy/fcode/desktop/internal/state"
)

// command dispatches cmd with a fresh commandId; a failure shows in the composer.
func (a *App) command(e *Env, cmd map[string]any, failed string, done func(error)) {
	cmd["commandId"] = session.NewID()
	later(a, func(ctx context.Context) (json.RawMessage, error) {
		return e.backend.Dispatch(ctx, cmd)
	}, func(_ json.RawMessage, err error) {
		if err != nil {
			a.sendErr = failed + friendly(err)
		}
		if done != nil {
			done(err)
		}
	})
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
	items := map[string]json.RawMessage{}
	for _, it := range th.TurnItems {
		if it.Type == "approval_request" {
			items[rawString(it.Raw, "requestId")] = it.Raw
		}
	}
	var out []pendingRequest
	for _, r := range th.RuntimeRequests {
		if r.Status != "pending" || approvalHeadings[r.Kind] == "" {
			continue // dynamic tool calls and auth refreshes are not ours to answer
		}
		p := pendingRequest{id: r.ID, kind: r.Kind}
		var item struct {
			Title   string           `json:"title"`
			Prompt  string           `json:"prompt"`
			Reason  string           `json:"reason"`
			Options []approvalOption `json:"options"`
		}
		_ = json.Unmarshal(items[r.ID], &item)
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
func (a *App) requestCards(c *ui.Context, e *Env, th *state.Thread) {
	t := c.Theme()
	for _, p := range pendingRequests(th) {
		busy := a.responding[p.id]
		ui.Column(c.Key(p.id)).Gap(8).Padding(12, 14).Margin(0, 20, 8, 20).Radius(10).
			Background(t.Surface).Border(1, t.Border).Children(func() {
			ui.Text(c, approvalHeadings[p.kind]).Bold()
			if p.prompt != "" {
				ui.Text(c, p.prompt).Wrap().Selectable().Font("monospace").MaxLines(8)
			}
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				if p.kind == "user_input" {
					ui.Text(c, "Answering questions is not supported here yet.").TextColor(t.TextMuted).Grow(1)
					if ui.Button(c, "Dismiss").Disabled(busy).Clicked() {
						a.respond(e, p.id, map[string]any{"type": "thread.user-input.dismiss", "threadId": th.ID, "requestId": p.id})
					}
					return
				}
				for _, o := range p.options {
					btn := ui.Button
					if o.Decision == "accept" {
						btn = ui.PrimaryButton
					}
					if btn(c, o.Label).Disabled(busy).Clicked() {
						a.respond(e, p.id, map[string]any{
							"type": "runtime-request.respond", "threadId": th.ID, "requestId": p.id, "decision": o.Decision,
						})
					}
				}
				if busy {
					ui.Spinner(c)
				}
			})
			for _, o := range p.options {
				if o.Warning != "" {
					ui.Text(c, o.Label+": "+o.Warning).Wrap().FontSize(12).TextColor(t.TextMuted)
				}
			}
		})
	}
}

func (a *App) respond(e *Env, requestID string, cmd map[string]any) {
	a.responding[requestID] = true
	a.sendErr = ""
	a.command(e, cmd, "Not answered: ", func(err error) {
		if err != nil {
			delete(a.responding, requestID) // let them try again; on success the card goes when the server says so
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

type modelOption struct {
	label string
	sel   state.ModelSelection
}

// modelOptions lists the models of the providers that can run now. Called with e.mu held.
func modelOptions(cfg *state.Config) []modelOption {
	var out []modelOption
	for _, p := range cfg.Providers {
		if !p.Usable() {
			continue
		}
		for _, m := range p.Models {
			out = append(out, modelOption{
				label: p.Name() + " · " + firstNonEmpty(m.Name, m.Slug),
				sel:   state.ModelSelection{InstanceID: p.InstanceID, Model: m.Slug},
			})
		}
	}
	return out
}

func sameModel(x, y state.ModelSelection) bool {
	return x.InstanceID == y.InstanceID && x.Model == y.Model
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
	if pick, picked := a.models[key]; picked {
		if ok && a.page == pageThread && sameModel(pick, server) {
			delete(a.models, key) // the server caught up
		}
		return pick, true
	}
	return server, ok
}

// modelPicker is called with e.mu held.
func (a *App) modelPicker(c *ui.Context, e *Env, th *state.Thread) {
	options := modelOptions(&e.config)
	current, ok := a.currentModel(e, th)
	labels := make([]string, 0, len(options)+1)
	selected := ""
	for _, o := range options {
		labels = append(labels, o.label)
		if ok && sameModel(o.sel, current) {
			selected = o.label
		}
	}
	if ok && selected == "" { // a model the server no longer lists as ready
		selected = current.Model
		labels = append([]string{selected}, labels...)
	}
	if selected == "" {
		return // no model known yet: nothing honest to show
	}
	if !ui.Select(c.Key("model"), &selected, labels).Label("Model").Changed() {
		return
	}
	for _, o := range options {
		if o.label != selected {
			continue
		}
		key := a.draftKey(e)
		a.models[key] = o.sel
		if a.page == pageThread {
			a.command(e, map[string]any{"type": "thread.model-selection.set", "threadId": a.threadID, "modelSelection": o.sel},
				"Model not changed: ", func(err error) {
					if err != nil {
						delete(a.models, key)
					}
				})
		}
	}
}
