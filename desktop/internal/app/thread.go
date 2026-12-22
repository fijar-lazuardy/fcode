package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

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

// The changes panel's width in DIPs: where it starts, and the least it and the
// chat beside it keep.
const (
	panelDefaultW = 420
	panelMinW     = 300
	panelMinChatW = 238
)

// fitPanel limits a remembered panel width to what room, the width the chat and
// the panel share, has to give.
func fitPanel(room, panelW float32) float32 {
	return max(min(panelW, room-panelMinChatW), panelMinW)
}

// panelWidthFromPercent converts the chat's percentage of room to the panel's
// width.
func panelWidthFromPercent(room, chatPct float32) float32 {
	return room * (100 - chatPct) / 100
}

// chatPercent is the chat's percentage of room beside a panel panelW wide.
func chatPercent(room, panelW float32) float32 {
	if room <= 0 {
		return 50
	}
	return min(max(100*(room-panelW)/room, 0), 100)
}

func (a *App) threadView(c *ui.Context, e *Env) {
	t := c.Theme()
	e.mu.Lock()
	defer e.mu.Unlock()

	var th *state.Thread
	var project *state.Project
	title, status := "New thread", ""
	if a.page == pageThread {
		if entry := e.threads[a.threadID]; entry != nil {
			th = entry.data
		}
		for _, s := range e.shell.Threads {
			if s.ID == a.threadID {
				title, status = s.Title, s.Status
				// Find the project for this thread
				for i := range e.shell.Projects {
					if e.shell.Projects[i].ID == s.ProjectID {
						project = &e.shell.Projects[i]
						break
					}
				}
			}
		}
		if th != nil && th.HasSnapshot && th.Info.Title != "" {
			title = th.Info.Title
		}
	} else {
		for i := range e.shell.Projects {
			if e.shell.Projects[i].ID == a.projectID {
				project = &e.shell.Projects[i]
				title = "New thread in " + project.Title
			}
		}
	}

	cwd := ""
	if project != nil {
		cwd = project.WorkspaceRoot
	}

	var summary *state.ThreadSummary
	if a.page == pageThread {
		for _, s := range e.shell.Threads {
			if s.ID == a.threadID {
				summary = &s
				break
			}
		}
	}

	winW, _ := c.Size()
	narrow := winW-a.sidebarWidth < 480
	gap, pad, minTitle := float32(10), float32(20), float32(80)
	if narrow {
		gap, pad, minTitle = 4, 12, 0
	}
	ui.Column(c).Grow(1).Children(func() {
		ui.Row(c).Gap(gap).Padding(0, pad).Height(48).AlignItems(ui.Center).BorderWidth(0, 0, 1, 0).BorderColor(t.Border).Children(func() {
			ui.Text(c, title).FontWeight(600).SingleLine().Grow(1).MinWidth(minTitle)
			if cwd != "" && !narrow {
				ui.Row(c).Gap(4).AlignItems(ui.Center).Padding(4, 8).Radius(6).Background(t.SurfaceHover).Children(func() {
					ui.Icon(c, iconFolder).FontSize(12).TextColor(t.TextMuted)
					ui.Text(c, shortenPath(cwd)).FontSize(11).TextColor(t.TextMuted).SingleLine()
				})
			}
			if cwd != "" && a.page == pageThread {
				a.gitBranchBadge(c, e, cwd, narrow)
				if project != nil {
					a.prBadge(c, e, project.ID)
					a.issueBadge(c, e, project.ID)
				}
			}
			if status != "" && status != "idle" && !narrow {
				ui.Text(c, status).FontSize(12).TextColor(t.TextMuted)
			}
			if cwd != "" && a.page == pageThread {
				label := "Show changes panel"
				if a.rightPanelOpen[a.gitPanelKey(e)] {
					label = "Hide changes panel"
				}
				btn := toggleIconButton(c, iconPanelRight, label, a.rightPanelOpen[a.gitPanelKey(e)])
				if btn.Clicked() {
					a.toggleChangesPanel(e, cwd)
				}
			}
			if summary != nil {
				more := ui.ButtonBase(c).Label("Thread actions").Tooltip("Thread actions").Padding(5).Radius(6)
				if more.Hovered() {
					more.Background(t.SurfaceHover)
				}
				more.Children(func() { ui.Icon(c, iconMore).FontSize(15).TextColor(t.TextMuted) })
				more.Menu(func(m *ui.Menu) { a.threadMenu(m, e, *summary, itemID("thread", e.ID(), summary.ID)) })
			}
		})
		composerRow := func() {
			ui.Column(c).Padding(0, pad).Children(func() {
				centered(c, func() {
					if th != nil && th.HasSnapshot {
						a.requestCards(c, e, th)
						a.queueView(c, e, th)
					}
					a.composer(c, e, th)
				})
			})
		}
		panelOpen := cwd != "" && a.page == pageThread && a.rightPanelOpen[a.gitPanelKey(e)]
		chat := func() {
			switch {
			case a.page == pageNewThread:
				ui.Column(c).Grow(1).Center().Gap(10).Children(func() {
					ui.Icon(c, iconMessage).FontSize(28).TextColor(pal(c).subtle)
					ui.Text(c, "Send the first message to start the thread on the server.").TextColor(t.TextMuted)
				})
			case th == nil || !th.HasSnapshot:
				ui.Column(c).Grow(1).Center().Children(func() { ui.Spinner(c) })
			default:
				rows := th.Visible
				list := a.listState(e.ID() + "/" + th.ID)
				list.Key = func(i int) any { return rows[i].SourceItemID }
				ui.List(c.Key(e.ID()+"/"+th.ID), list, len(rows), func(i int) {
					centered(c, func() { a.turnItem(c, e, rows[i].Item) })
				}).Grow(1).Padding(20, 20).Gap(14).Justify(ui.End)
				if !list.AtEnd() {
					ui.Row(c).Justify(ui.Center).Margin(-44, 0, 8, 0).Children(func() {
						b := ui.ButtonBase(c).Label("Jump to latest").Padding(5, 12, 5, 10).Gap(6).Radius(999).AlignItems(ui.Center).
							Background(pal(c).card).Border(1, t.Border).Shadow(0, 2, 6, 0, ui.RGBA(0, 0, 0, 0.08))
						b.Children(func() {
							ui.Icon(c, iconChevron).FontSize(14).TextColor(t.TextMuted)
							ui.Text(c, "Jump to latest").FontSize(12)
						})
						if b.Clicked() {
							list.ScrollToEnd()
						}
					})
				}
			}
		}
		room := winW - a.sidebarWidth - 2 // less the sidebar's divider and the panel's
		switch {
		case panelOpen && room < panelMinW+panelMinChatW:
			// No room for both: the panel takes the chat's place until the
			// header's toggle closes it.
			a.changesPanel(c, e, cwd)
			composerRow()
		case panelOpen:
			// Grow (not Fill): the split takes the leftover height and can
			// shrink below the panel's content. Fill sized it to the full
			// column height plus the panel's unbounded content, pushing the
			// composer out of the window.
			// Chat first, panel second: the split's percentage is the CHAT's, so
			// a drag right narrows the panel and a drag left widens it.
			// The composer lives inside the chat pane, so resizing the panel
			// moves the text and the input together.
			chatPane := func() {
				ui.Column(c).Grow(1).Shrink(1).MinHeight(0).Children(func() {
					chat()
					composerRow()
				})
			}
			panel := func() { a.changesPanel(c, e, cwd) }
			chatPct := chatPercent(room, fitPanel(room, a.rightPanelW))
			shown := chatPct
			ui.SplitPercent(c, &chatPct, chatPane, panel).SplitReset(chatPercent(room, panelDefaultW)).Grow(1).Shrink(1).MinHeight(0)
			if chatPct != shown { // moved by the user; a window too small for the width does not change it
				a.rightPanelW = fitPanel(room, panelWidthFromPercent(room, chatPct))
			}
		default:
			chat()
			composerRow()
		}
	})
}

func (a *App) turnItem(c *ui.Context, e *Env, it state.TurnItem) {
	t := c.Theme()
	switch it.Type {
	case "user_message":
		images := messageImages(it)
		ui.Row(c).Children(func() {
			ui.Spacer(c)
			ui.Column(c).Gap(8).Padding(9, 14).Radius(16).Background(pal(c).message).MaxWidth(560).Children(func() {
				for _, at := range images {
					a.messageImage(c, e, at)
				}
				if strings.TrimSpace(it.Text) != "" {
					markdown.View(c, it.Text, &a.md)
				}
			})
		})
	case "assistant_message":
		ui.Column(c).Children(func() {
			if it.Streaming {
				markdown.Stream(c, it.Text, &a.md)
			} else {
				markdown.View(c, it.Text, &a.md)
			}
		})
	case "error":
		ui.Text(c, failureText(it.Raw)).Wrap().Selectable().TextColor(t.Danger)
	case "file_change", "checkpoint":
		a.turnItemExpanded(c, e, it)
	case "proposed_plan":
		a.planCard(c, e, it)
	default:
		a.workItem(c, e, it)
	}
}

// summary is the collapsed one-line row of a work item.
func summary(it state.TurnItem) string {
	s := workLabel(it.Type, it.Title, rawString(it.Raw, "input"), rawString(it.Raw, "prompt"), it.Text)
	if it.Status != "" && it.Status != "completed" {
		s += " · " + it.Status
	}
	return s
}

// workLabel names a work item by its type and the first detail that is not blank.
func workLabel(typ string, details ...string) string {
	label := map[string]string{
		"reasoning": "Thinking", "command_execution": "Ran", "file_change": "Edited files",
		"file_search": "Searched files", "web_search": "Searched the web", "todo_list": "Updated the plan",
		"proposed_plan": "Proposed a plan", "approval_request": "Asked for approval",
		"user_input_request": "Asked a question", "system_notice": "Notice", "compaction": "Compacted the context",
		"subagent": "Subagent", "dynamic_tool": "Tool", "checkpoint": "Checkpoint",
		"run_interrupt_request": "Stop requested", "run_interrupt_result": "Stopped",
	}[typ]
	if label == "" {
		label = strings.ReplaceAll(typ, "_", " ")
	}
	if detail := firstLine(details...); detail != "" {
		label += ": " + detail
	}
	return label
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

// failureText is why an error item failed, and when a usage limit ends.
func failureText(raw json.RawMessage) string {
	var item struct {
		Failure struct {
			Message string `json:"message"`
			ResetAt string `json:"resetAt"`
		} `json:"failure"`
	}
	_ = json.Unmarshal(raw, &item)
	text := firstNonEmpty(strings.TrimSpace(item.Failure.Message), "Error")
	if at, err := time.Parse(time.RFC3339, item.Failure.ResetAt); err == nil {
		text += "\nRetry after " + at.Local().Format("Jan 2, 15:04") + "."
	}
	return text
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

func (a *App) send(e *Env, text string, queue bool) {
	a.sending, a.sendErr = true, ""
	key := a.draftKey(e)
	atts := slices.Clone(a.attachments[key])
	restore := func(err error) {
		a.sending = false
		if err == nil {
			a.dropSent(key, atts)
		}
		if err != nil {
			a.sendErr = "Not sent: " + friendly(err)
			if a.drafts[key] == "" {
				a.drafts[key] = text
			}
		}
	}
	if a.page == pageNewThread {
		a.launch(e, text, atts, restore)
		return
	}
	mode := "start_immediately"
	if queue {
		mode = "queue_after_active"
	}
	id := session.NewID()
	cmd := map[string]any{
		"type": "message.dispatch", "commandId": id, "messageId": id, "threadId": a.threadID,
		"text": text, "dispatchMode": map[string]any{"type": mode},
		"createdBy": "user", "creationSource": "web",
	}
	a.dispatchMessage(e, cmd, atts, restore)
}

// dispatchMessage uploads the images of a message and sends it, once the
// thread runs in the modes the user chose for it.
func (a *App) dispatchMessage(e *Env, cmd map[string]any, atts []attachment, done func(error)) {
	threadID, id := cmd["threadId"].(string), cmd["messageId"].(string)
	a.afterModeChange(e.ID()+"/"+threadID, func(err error) {
		if err != nil {
			done(err)
			return
		}
		later(a, func(ctx context.Context) (json.RawMessage, error) {
			persisted, err := persistAttachments(ctx, e, threadID, id, atts)
			if err != nil {
				return nil, err
			}
			cmd["attachments"] = persisted
			return e.backend.Dispatch(ctx, cmd)
		}, func(_ json.RawMessage, err error) { done(err) })
	})
}

func (a *App) launch(e *Env, text string, atts []attachment, done func(error)) {
	e.mu.Lock()
	var project *state.Project
	for i := range e.shell.Projects {
		if e.shell.Projects[i].ID == a.projectID {
			project = &e.shell.Projects[i]
		}
	}
	model, ok := a.currentModel(e, nil)
	modes, _, _ := a.currentModes(e, nil)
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
	id, threadID := session.NewID(), session.NewID()
	payload := map[string]any{
		"commandId": id, "threadId": threadID, "creationSource": "web", "projectId": project.ID,
		"title": titleFrom(text), "generateTitle": true, "modelSelection": model,
		"runtimeMode": modes.RuntimeMode, "interactionMode": modes.InteractionMode,
		"workspaceStrategy": strategy,
	}
	envID, projectID := e.ID(), project.ID
	later(a, func(ctx context.Context) (string, error) {
		persisted, err := persistAttachments(ctx, e, threadID, id, atts)
		if err != nil {
			return "", err
		}
		payload["initialMessage"] = map[string]any{"messageId": id, "text": text, "attachments": persisted}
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
			delete(a.modes, envID+"/new/"+projectID)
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

// shortenPath returns a shortened version of an absolute path, showing ~ for home.
func shortenPath(path string) string {
	home, err := os.UserHomeDir()
	if err == nil && strings.HasPrefix(path, home) {
		path = "~" + path[len(home):]
	}
	// Keep last 2-3 components for readability
	parts := strings.Split(path, "/")
	if len(parts) > 3 {
		path = "…/" + strings.Join(parts[len(parts)-2:], "/")
	}
	return path
}
