package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"

	"github.com/fijar-lazuardy/fcode/desktop/internal/session"
	"github.com/fijar-lazuardy/fcode/desktop/internal/state"
)

func (a *App) listState(key string) *ui.ListState {
	l := a.lists[key]
	if l == nil {
		l = &ui.ListState{FollowEnd: true, FollowAnimation: &ui.Smooth}
		a.lists[key] = l
	}
	return l
}

func (a *App) threadView(c *ui.Context, e *Env) {
	t := c.Theme()
	e.mu.Lock()
	defer e.mu.Unlock()

	var th *state.Thread
	title, status := "New thread", ""
	if a.page == pageThread {
		if entry := e.threads[a.threadID]; entry != nil {
			th = entry.data
		}
		for _, s := range e.shell.Threads {
			if s.ID == a.threadID {
				title, status = s.Title, s.Status
			}
		}
		if th != nil && th.HasSnapshot && th.Info.Title != "" {
			title = th.Info.Title
		}
	} else {
		for _, p := range e.shell.Projects {
			if p.ID == a.projectID {
				title = "New thread in " + p.Title
			}
		}
	}

	ui.Column(c).Grow(1).Children(func() {
		ui.Row(c).Gap(10).Padding(12, 20).AlignItems(ui.Center).BorderWidth(0, 0, 1, 0).BorderColor(t.Border).Children(func() {
			ui.Text(c, title).Bold().FontSize(15).NoWrap().Ellipsis("…").Grow(1)
			if status != "" && status != "idle" {
				ui.Text(c, status).TextColor(t.TextMuted)
			}
		})
		switch {
		case a.page == pageNewThread:
			ui.Column(c).Grow(1).Center().Children(func() {
				ui.Text(c, "Send the first message to start the thread on the server.").TextColor(t.TextMuted)
			})
		case th == nil || !th.HasSnapshot:
			ui.Column(c).Grow(1).Center().Children(func() { ui.Spinner(c) })
		default:
			rows := th.Visible
			list := a.listState(e.ID() + "/" + th.ID)
			list.Key = func(i int) any { return rows[i].SourceItemID }
			ui.List(c.Key(e.ID()+"/"+th.ID), list, len(rows), func(i int) {
				a.turnItem(c, rows[i].Item)
			}).Grow(1).Padding(16, 20).Gap(12).Justify(ui.End)
			if !list.AtEnd() {
				ui.Row(c).Padding(0, 20).Children(func() {
					if ui.Button(c, "Jump to latest").Clicked() {
						list.ScrollToEnd()
					}
				})
			}
		}
		if th != nil && th.HasSnapshot {
			a.requestCards(c, e, th)
		}
		a.composer(c, e, th)
	})
}

func (a *App) turnItem(c *ui.Context, it state.TurnItem) {
	t := c.Theme()
	switch it.Type {
	case "user_message":
		ui.Row(c).Children(func() {
			ui.Spacer(c)
			ui.Text(c, it.Text).Wrap().Selectable().Padding(8, 12).Radius(14).Background(t.Surface).MaxWidth(560)
		})
	case "assistant_message":
		ui.Column(c).MaxWidth(780).Children(func() {
			if it.Streaming {
				markdown.Stream(c, it.Text, &a.md)
			} else {
				markdown.View(c, it.Text, &a.md)
			}
		})
	case "error":
		ui.Text(c, firstLine(it.Text, rawString(it.Raw, "message"), "Error")).Wrap().TextColor(t.Danger)
	default:
		ui.Text(c, summary(it)).NoWrap().Ellipsis("…").TextColor(t.TextMuted).FontSize(12)
	}
}

// summary is the collapsed one-line row of a work item.
func summary(it state.TurnItem) string {
	label := map[string]string{
		"reasoning": "Thinking", "command_execution": "Ran", "file_change": "Edited files",
		"file_search": "Searched files", "web_search": "Searched the web", "todo_list": "Updated the plan",
		"proposed_plan": "Proposed a plan", "approval_request": "Asked for approval",
		"user_input_request": "Asked a question", "system_notice": "Notice", "compaction": "Compacted the context",
		"subagent": "Subagent", "dynamic_tool": "Tool", "checkpoint": "Checkpoint",
		"run_interrupt_request": "Stop requested", "run_interrupt_result": "Stopped",
	}[it.Type]
	if label == "" {
		label = strings.ReplaceAll(it.Type, "_", " ")
	}
	detail := firstLine(it.Title, rawString(it.Raw, "input"), rawString(it.Raw, "prompt"), it.Text)
	s := label
	if detail != "" {
		s += ": " + detail
	}
	if it.Status != "" && it.Status != "completed" {
		s += " · " + it.Status
	}
	return s
}

func firstLine(candidates ...string) string {
	for _, s := range candidates {
		if s = strings.TrimSpace(s); s != "" {
			line, _, _ := strings.Cut(s, "\n")
			return line
		}
	}
	return ""
}

func rawString(raw json.RawMessage, field string) string {
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil {
		return ""
	}
	var s string
	_ = json.Unmarshal(fields[field], &s)
	return s
}

func (a *App) draftKey(e *Env) string {
	if a.page == pageNewThread {
		return e.ID() + "/new/" + a.projectID
	}
	return e.ID() + "/" + a.threadID
}

// composer is called with e.mu held.
func (a *App) composer(c *ui.Context, e *Env, th *state.Thread) {
	t := c.Theme()
	key := a.draftKey(e)
	draft := a.drafts[key]
	var active *state.Run
	if th != nil {
		active = th.ActiveRun()
	}
	ready := e.conn.Kind == session.Ready
	ui.Column(c).Gap(6).Padding(12, 20).BorderWidth(1, 0, 0, 0).BorderColor(t.Border).Children(func() {
		if a.sendErr != "" {
			ui.Text(c, a.sendErr).Wrap().TextColor(t.Danger)
		}
		ui.Row(c).Gap(8).AlignItems(ui.End).Children(func() {
			placeholder := "Message (Enter sends, Shift+Enter breaks the line)"
			if active != nil {
				placeholder = "Queue a follow-up for after this run"
			}
			ui.TextArea(c.Key(key), &draft).Placeholder(placeholder).Label("Message").Lines(1, 8).Grow(1).AutoFocus().Bind(&a.composerFocus).
				OnTextKey(func(k ui.TextKey) bool {
					if k.Key != ui.KeyEnter || k.Mods != 0 {
						return false
					}
					if text := strings.TrimSpace(k.Text()); text != "" && ready && !a.sending {
						k.SetText("")
						a.drafts[key] = ""
						a.send(e, text, active != nil)
					}
					return true
				})
			if a.sending {
				ui.Spinner(c)
			}
		})
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			a.modelPicker(c, e, th)
			if a.page == pageNewThread {
				a.workspacePicker(c, e)
			}
			ui.Spacer(c)
			if active != nil && ui.Button(c, "Stop").Disabled(a.stopping[active.ID] || !ready).Clicked() {
				a.stop(e, a.threadID, active.ID)
			}
		})
	})
	if a.drafts[key] != "" || draft != "" {
		a.drafts[key] = draft
	}
}

func (a *App) send(e *Env, text string, queue bool) {
	a.sending, a.sendErr = true, ""
	key := a.draftKey(e)
	restore := func(err error) {
		a.sending = false
		if err != nil {
			a.sendErr = "Not sent: " + friendly(err)
			if a.drafts[key] == "" {
				a.drafts[key] = text
			}
		}
	}
	if a.page == pageNewThread {
		a.launch(e, text, restore)
		return
	}
	mode := "start_immediately"
	if queue {
		mode = "queue_after_active"
	}
	id := session.NewID()
	cmd := map[string]any{
		"type": "message.dispatch", "commandId": id, "messageId": id, "threadId": a.threadID,
		"text": text, "attachments": []any{}, "dispatchMode": map[string]any{"type": mode},
		"createdBy": "user", "creationSource": "web",
	}
	later(a, func(ctx context.Context) (json.RawMessage, error) {
		return e.backend.Dispatch(ctx, cmd)
	}, func(_ json.RawMessage, err error) { restore(err) })
}

func (a *App) launch(e *Env, text string, done func(error)) {
	e.mu.Lock()
	var project *state.Project
	for i := range e.shell.Projects {
		if e.shell.Projects[i].ID == a.projectID {
			project = &e.shell.Projects[i]
		}
	}
	model, ok := a.currentModel(e, nil)
	e.mu.Unlock()
	strategy, err := a.workspaceStrategy(a.draftKey(e))
	switch {
	case project == nil:
		err = errors.New("the project is gone")
	case !ok:
		err = errors.New("no provider is ready on the server; sign one in there first")
	}
	if err != nil {
		done(err)
		return
	}
	id := session.NewID()
	payload := map[string]any{
		"commandId": id, "creationSource": "web", "projectId": project.ID,
		"title": titleFrom(text), "generateTitle": true, "modelSelection": model,
		"runtimeMode": "full-access", "interactionMode": "default",
		"workspaceStrategy": strategy,
		"initialMessage":    map[string]any{"messageId": id, "text": text, "attachments": []any{}},
	}
	envID, projectID := e.ID(), project.ID
	later(a, func(ctx context.Context) (string, error) {
		raw, err := e.backend.Call(ctx, "orchestration.launchThread", payload)
		if err != nil {
			return "", err
		}
		var res struct {
			ThreadID string `json:"threadId"`
		}
		if err := json.Unmarshal(raw, &res); err != nil || res.ThreadID == "" {
			return "", fmt.Errorf("unexpected launch reply %.80s", raw)
		}
		return res.ThreadID, nil
	}, func(threadID string, err error) {
		done(err)
		if err == nil {
			delete(a.models, envID+"/new/"+projectID)
		}
		// Only follow the new thread if the user is still on this new-thread page.
		if err == nil && a.page == pageNewThread && a.envID == envID && a.projectID == projectID {
			a.choose(itemID("thread", envID, threadID))
		}
	})
}

func titleFrom(text string) string {
	line := firstLine(text)
	if r := []rune(line); len(r) > 60 {
		line = string(r[:60]) + "…"
	}
	if line == "" {
		line = "New thread"
	}
	return line
}
