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

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"

	"github.com/fijar-lazuardy/lokal/desktop/internal/session"
	"github.com/fijar-lazuardy/lokal/desktop/internal/state"
)

// The changes panel's width in DIPs: where it starts, and the least it and the
// chat beside it keep.
const (
	panelDefaultW = 420
	panelMinW     = 300
	panelMinChatW = 238
)

// loaded is the page's thread once the server sent it, else nil. Called with e locked.
func (a *App) loaded(e *Env) *state.Thread {
	if a.page == pageThread {
		if entry := e.threads[a.threadID]; entry != nil && entry.data.HasSnapshot {
			return entry.data
		}
	}
	return nil
}

// pageProject is the project of the page's thread, else nil. Called with e locked.
func (a *App) pageProject(e *Env) *state.Project {
	id := a.projectID
	if a.page == pageThread {
		th, _ := e.summary(a.threadID)
		id = th.ProjectID
	}
	for i := range e.shell.Projects {
		if e.shell.Projects[i].ID == id {
			return &e.shell.Projects[i]
		}
	}
	return nil
}

// pageProjectKey is the id of the page's project, or "". Called with e locked.
func (a *App) pageProjectKey(e *Env) string {
	if p := a.pageProject(e); p != nil {
		return p.ID
	}
	return ""
}

// workplace is where the page's thread works; a change of it makes what works
// there anew.
type workplace struct{ cwd, projectID string }

func (a *App) threadView(e *Env) {
	inThread := a.page == pageThread
	at := live(a, func() workplace {
		if p := a.pageProject(e); p != nil {
			if inThread {
				cwd, _ := e.workFolder(a.threadID)
				return workplace{cwd, p.ID}
			}
			return workplace{p.WorkspaceRoot, p.ID}
		}
		return workplace{}
	})
	mainW := a.mainWidth
	narrow := func() bool { return mainW() < 480 }
	pick := func(wide, slim float32) func() float32 {
		return func() float32 {
			if narrow() {
				return slim
			}
			return wide
		}
	}
	pad := style.PaddingX(pick(20, 12))

	// Less the panel's divider. Without room for both, the panel takes the
	// timeline's place until the header's toggle closes it.
	tight := func() bool { return mainW()-1 < panelMinW+panelMinChatW }
	panelOpen := live(a, func() bool {
		return inThread && at().cwd != "" && a.rightPanelOpen[a.gitPanelKey(e)]
	})
	panel := func() {
		ui.DynamicOn(at, func(w workplace) { a.changesPanel(e, w.cwd) })
	}

	ui.Column().Style(style.Grow(1), style.MinHeight(0)).Children(func() {
		ui.Row().Style(style.Gap(pick(10, 4)), pad, style.MinHeight(48), style.Align(style.Center)).Children(func() {
			a.parentLink(e, narrow)
			ui.Text(live(a, func() string { return a.threadHeading(e) })).
				Style(style.FontWeight(600), style.SingleLine(true), style.Grow(1), style.MinWidth(pick(80, 0)))
			ui.DynamicOn(at, func(w workplace) {
				if w.cwd == "" {
					return
				}
				ui.Show(narrow, func() {}, func() {
					ui.Row().Style(style.Gap(4), style.Align(style.Center), style.Padding(4, 8), style.Radius(6), style.Background(style.Palette.SurfaceHover)).Children(func() {
						ui.Icon(iconFolder).Style(fontSize(12), style.TextColor(style.Palette.TextMuted))
						ui.Text(shortenPath(w.cwd)).Style(fontSize(11), style.TextColor(style.Palette.TextMuted), style.SingleLine(true))
					})
				})
				if inThread {
					a.gitBranchBadge(e, w.cwd, narrow)
					a.prBadge(e, w.projectID)
					a.issueBadge(e, w.projectID)
				}
			})
			if !inThread {
				return
			}
			summary := live(a, func() state.ThreadSummary { th, _ := e.summary(a.threadID); return th })
			ui.Show(func() bool { st := summary().Status; return st != "" && st != "idle" && !narrow() }, func() {
				ui.Text(func() string { return summary().Status }).Style(fontSize(12), style.TextColor(style.Palette.TextMuted))
			})
			a.childHeaderStop(e, narrow)
			ui.Show(func() bool { return summary().ID != "" && !narrow() }, func() { a.detailsButton(e) })
			ui.Show(func() bool { return at().cwd != "" && !narrow() }, func() { a.scriptMenu(e) })
			ui.Show(func() bool { return at().cwd != "" }, func() {
				ui.DynamicOn(panelOpen, func(open bool) {
					label := "Show changes panel"
					if open {
						label = "Hide changes panel"
					}
					toggleIconButton(iconPanelRight, label, func() bool { return open }).
						OnClick(a.do(func() { a.toggleChangesPanel(e, a.threadCwd(e, a.threadID)) }))
				})
			})
			threadID := a.threadID
			ui.Show(func() bool { return summary().ID != "" }, func() {
				ui.ButtonBase().Label("Thread actions").Tooltip("Thread actions").
					Style(style.Padding(5), style.Radius(6), style.Hover(style.Background(style.Palette.SurfaceHover))).
					Children(func() { ui.Icon(iconMore).Style(fontSize(15), style.TextColor(style.Palette.TextMuted)) }).
					Menu(func(m *ui.Menu) { a.threadMenu(m, e, threadID) })
			})
		})
		a.threadBanners(e, pad)
		covered := func() bool { return panelOpen() && tight() }
		a.refs.panelCovers = covered
		chat := func() {
			ui.Column().Style(style.Grow(1), style.Shrink(1), style.MinHeight(0)).Children(func() {
				a.findBar()
				finding := live(a, func() bool { return a.find.open })
				ui.Show(func() bool { return covered() && !finding() }, panel, func() {
					ui.Show(live(a, func() bool { return a.inEmptySideChat(e) }), func() { a.sideChatIntro(e) }, func() { a.timeline(e) })
				})
				// The panel opened last goes before the bar, which goes before
				// one that was there.
				ui.Watch(covered, func(on, _ bool) {
					if on && finding() {
						a.do(a.closeFindBar)()
					}
				})
				ui.Column().Style(pad).Children(func() {
					centered(func() {
						a.aboveCards(e)
						a.requestCards(e)
						a.childRequestCards(e)
						a.queueView(e)
						ui.Show(live(a, func() bool { return a.readOnly(e) }), a.readOnlyNote, func() { a.composer(e) })
					})
				})
			})
		}
		ui.Split(a.rightPanelW, chat, func() {
			ui.Show(func() bool { return panelOpen() && !tight() }, panel)
		}).Second().Collapsed(func() bool { return !panelOpen() || tight() }).Reset(panelDefaultW).
			Limits(ui.SplitLimits{FirstMin: panelMinChatW, SecondMin: panelMinW}).
			Style(style.Grow(1), style.Shrink(1), style.MinHeight(0))
	})
}

// threadHeading is the page's title. Called with e locked.
func (a *App) threadHeading(e *Env) string {
	if a.page == pageThread {
		if s, _ := e.summary(a.threadID); !s.IsListed() {
			return childTitle(s)
		}
		if th := a.loaded(e); th != nil && th.Info.Title != "" {
			return th.Info.Title
		}
		if s, ok := e.summary(a.threadID); ok {
			return s.Title
		}
	} else if p := a.pageProject(e); p != nil {
		return "New thread in " + p.Title
	}
	return "New thread"
}

// timeline is what the thread did so far.
func (a *App) timeline(e *Env) {
	if a.page == pageNewThread {
		ui.Column().Style(style.Grow(1), style.Align(style.Center), style.Justify(style.Center), style.Gap(10)).Children(func() {
			ui.Icon(iconMessage).Style(fontSize(28), style.TextColor(pal.subtle))
			ui.Text("Send the first message to start the thread on the server.").Style(style.TextColor(style.Palette.TextMuted))
		})
		return
	}
	ui.Show(live(a, func() bool { return a.loaded(e) != nil }), func() {
		// Rows are ids, so an item that changes updates its row rather than
		// making it anew: a reply being written keeps what it shows.
		var cached struct {
			valid   bool
			th      *state.Thread
			visRev  uint64
			fold    bool
			openRev uint64
			envID   string
			tid     string
			rows    []timelineRow
			ids     []string
		}
		rows := ui.NewMemoFunc(live(a, func() []timelineRow {
			th := a.loaded(e)
			if th == nil {
				cached.valid, cached.rows, cached.ids = false, nil, nil
				return nil
			}
			if cached.valid && cached.th == th && cached.visRev == th.VisibleRev &&
				cached.fold == a.prefs.FoldWork && cached.openRev == a.openWorkRev &&
				cached.envID == a.envID && cached.tid == a.threadID {
				return cached.rows
			}
			out := a.timelineRows(th)
			idList := make([]string, len(out))
			for i, r := range out {
				idList[i] = r.id
			}
			cached.valid, cached.th, cached.visRev = true, th, th.VisibleRev
			cached.fold, cached.openRev, cached.envID, cached.tid = a.prefs.FoldWork, a.openWorkRev, a.envID, a.threadID
			cached.rows, cached.ids = out, idList
			return out
		}), sameSlice)
		ids := ui.NewMemoFunc(func() []string {
			_ = rows.Get()
			return cached.ids
		}, sameSlice)
		news := a.newsRow(e, rows)
		wentToNews, newsInView := ui.NewSignal(false), ui.NewSignal(false)
		var line *ui.Element // while its row is made
		var list *ui.ListElement[string, string]
		newsAbove := func(id string) {
			ui.Show(func() bool { return news() == id }, func() {
				el := newsLine()
				line = &el
				ui.OnCleanup(func() { line = nil })
			})
		}
		list = ui.List(ids, func(id string) string { return id }, func(id string, _ ui.ListRow) {
			if isFold(id) {
				centered(func() {
					newsAbove(id)
					a.foldedWork(e, id, rows)
				})
				return
			}
			var last state.TurnItem // shown until a row that lost its item goes
			at := 0                 // where the item was last
			item := ui.NewMemoFunc(live(a, func() state.TurnItem {
				th := a.loaded(e)
				if th == nil {
					return last
				}
				if at >= len(th.Visible) || th.Visible[at].SourceItemID != id {
					at = slices.IndexFunc(th.Visible, func(r state.Row) bool { return r.SourceItemID == id })
				}
				if at < 0 {
					at = 0
					return last
				}
				last = th.Visible[at].Item
				return last
			}), sameItem)
			centered(func() {
				newsAbove(id)
				ui.DynamicOn(func() string { return item.Get().Type }, func(typ string) { a.turnItem(e, typ, item) })
			})
		}).FollowEnd().FollowAnimation(ui.Smooth).
			Style(style.Grow(1), style.Padding(20, 20), style.Gap(14), style.Justify(style.End))
		list.Keep(a.findRow)
		a.refs.timeline = list
		a.keepPlace(e.ID()+"/"+a.threadID, list)
		if a.messages.jump != nil {
			a.post(a.jumpToMessage)
		}
		ui.AfterFrame(func() {
			in := false
			if line != nil {
				at, view := line.Bounds(), list.Bounds()
				in = at.H > 0 && at.Y+at.H > view.Y && at.Y < view.Y+view.H
			}
			if in != newsInView.Peek() {
				newsInView.Set(in)
			}
		})
		// From the end, where a thread opens: a line that glides by as the news
		// arrives has not been seen.
		ui.Show(func() bool {
			return list.AtEnd() && news() != "" && !newsInView.Get() && !wentToNews.Get() && a.selection.Get().Text == ""
		}, func() {
			ui.Row().Style(style.Justify(style.Center), style.Margin(0, 0, 8, 0)).Children(func() {
				pill("Go to what's new", iconArrowUp, func() {
					wentToNews.Set(true)
					if i := slices.Index(ids.Peek(), ui.Untrack(news)); i >= 0 {
						list.HoldPlace()
						list.ScrollTo(i, style.Start)
					}
				})
			})
		})
		a.quotePill(e)
		ui.Show(func() bool { return !list.AtEnd() && a.selection.Get().Text == "" }, func() {
			// Over the end of the timeline, without taking or giving any height.
			ui.Row().Style(style.Height(0), style.NoShrink(true), style.Justify(style.Center), style.Align(style.End)).Children(func() {
				ui.Row().Style(style.NoShrink(true), style.Padding(0, 0, 8, 0)).Children(func() { pill("Jump to latest", iconChevron, list.ScrollToEnd) })
			})
		})
	}, func() {
		ui.Column().Style(style.Grow(1), style.Align(style.Center), style.Justify(style.Center)).Children(func() { ui.Spinner() })
	})
}

// timelinePlace is where a timeline was left, for when the user comes back.
type timelinePlace struct {
	scroll *ui.ScrollState
	away   bool // scrolled away from the end, which it follows otherwise
}

// keepPlace has the timeline start where the last one of its thread was.
func (a *App) keepPlace(key string, list *ui.ListElement[string, string]) {
	p := a.places[key]
	if p != nil && p.away {
		list.HoldPlace()
	} else {
		p = &timelinePlace{scroll: ui.NewScrollState()}
		a.places[key] = p
	}
	list.TrackScroll(p.scroll)
	ui.Watch(list.AtEnd, func(end, _ bool) { p.away = !end })
}

// sameItem reports an item no event replaced: each decode has a Rev of its own.
func sameItem(a, b state.TurnItem) bool {
	if a.Rev != 0 || b.Rev != 0 {
		return a.ID == b.ID && a.Rev == b.Rev
	}
	return a.ID == b.ID && len(a.Raw) == len(b.Raw) && (len(a.Raw) == 0 || &a.Raw[0] == &b.Raw[0])
}

func commentIDs(comments []state.ReviewComment) []string {
	ids := make([]string, len(comments))
	for i, c := range comments {
		ids[i] = c.ContextID
	}
	return ids
}

// sentParts are a sent message's comments and its text without their links.
type sentParts struct {
	comments []state.ReviewComment
	text     string
}

// turnItem shows an item of the timeline, which may change while its row stays.
func (a *App) turnItem(e *Env, typ string, item *ui.Memo[state.TurnItem]) {
	text := func() string { return item.Get().Text }
	switch typ {
	case "user_message":
		quotes := func() []state.Citation { list, _ := state.Citations(text()); return list }
		// The comments of a message are records; its text only links to them.
		parts := ui.NewMemoFunc(func() sentParts {
			comments, rest := state.SentComments(text(), userRecords(item.Get().Raw))
			return sentParts{comments, rest}
		}, func(x, y sentParts) bool { return x.text == y.text && slices.Equal(x.comments, y.comments) })
		rest := func() string { _, rest := state.Citations(sentText(parts.Get().text)); return rest }
		ui.Row().Children(func() {
			ui.Spacer()
			ui.Column().Style(style.Gap(8), style.Padding(9, 14), style.Radius(16), style.Background(pal.message), style.MaxWidth(560)).Children(func() {
				ui.For(func() []chatAttachment { return messageAttachments(item.Get()) }, func(at chatAttachment) string { return at.ID },
					func(at chatAttachment) {
						if at.isImage() {
							a.picture(e, attachmentRef(e, at))
						} else {
							a.sentFile(e, at)
						}
					})
				sentQuotes(quotes)
				sentComments(func() []state.ReviewComment { return parts.Get().comments })
				ui.Show(func() bool { return strings.TrimSpace(rest()) != "" }, func() {
					a.markdownView(rest, &a.replyMD, func(v *markdown.ViewElement) { v.Style(breakLong(rest)).HighlightText(a.found(item.Peek().ID)) })
				})
			})
		})
	case "assistant_message":
		ui.Column().Children(func() {
			a.withMath(text, func() bool { return item.Get().Streaming }, func() {
				reply := markdown.Stream(text, func() bool { return !item.Get().Streaming }, &a.replyMD)
				reply.Style(breakLong(text))
				reply.HighlightText(a.found(item.Peek().ID))
				a.offerQuote(e, item, reply.Element)
			})
		})
	case "error":
		ui.Text(func() string { return failureText(item.Get().Raw) }).Selectable().Style(breakLong(func() string { return failureText(item.Get().Raw) }), style.TextColor(style.Palette.Danger))
	case "file_change":
		a.fileChangeTurnItem(e, item)
	case "checkpoint":
		a.checkpointTurnItem(e, item)
	case "proposed_plan":
		a.planCard(e, item)
	case "subagent":
		a.subagentItem(e, item)
	case "notification", "thread_created", "fork":
		a.linkedWorkItem(e, typ, item)
	case "dynamic_tool":
		a.toolItem(e, typ, item)
	default:
		a.workItem(e, typ, item)
	}
}

// workLabel names a work item by its type and the first detail that is not blank.
func workLabel(typ string, details ...string) string {
	label := map[string]string{
		"reasoning": "Thinking", "command_execution": "Ran", "file_change": "Edited files",
		"file_search": "Searched files", "web_search": "Searched the web", "todo_list": "Updated the plan",
		"proposed_plan": "Proposed a plan", "approval_request": "Asked for approval",
		"user_input_request": "Asked a question", "system_notice": "Notice", "compaction": "Compacted the context",
		"subagent": "Subagent", "dynamic_tool": "Tool", "checkpoint": "Checkpoint",
		"notification": "Notification", "thread_created": "Created thread", "fork": "Forked thread",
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
			if hasLongWord(line) {
				line = string([]rune(line)[:300]) + "…"
			}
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
		text += "\nRetry after " + state.DateClock(at.Local()) + "."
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

// send sends a message. With away, the user goes on to an empty new thread
// once the server has it, and stays with the message if that fails.
func (a *App) send(e *Env, text string, queue, away bool) {
	key := a.draftKey(e)
	a.sending[key], a.sendErr = text, ""
	atts, quotes := slices.Clone(a.attachments[key]), slices.Clone(a.quotes[key])
	comments := written(a.comments[key])
	a.closeCommentBox()
	restore := func(err error) {
		text, ok := a.unsentText(key), a.isSending(key)
		delete(a.sending, key)
		switch {
		case err == nil:
			a.dropSent(key, atts)
			a.dropQuotes(key, quotes)
			a.dropComments(key, commentIDs(comments))
		case ok: // else its thread is gone, and the draft with it
			a.sayNotSent(key, failedUpload("Not sent: ", err))
			a.putBack(key, text)
		}
	}
	if a.page == pageNewThread {
		a.launch(e, text, quotes, comments, atts, away, restore)
		return
	}
	mode := "start_immediately"
	if queue {
		mode = "queue_after_active"
	}
	id := session.NewID()
	cmd := map[string]any{
		"type": "message.dispatch", "commandId": id, "messageId": id, "threadId": a.threadID,
		"text": textToSend(quotes, comments, text, atts), "dispatchMode": map[string]any{"type": mode},
		"createdBy": "user", "creationSource": "web",
	}
	if context := commentContext(comments); context != nil {
		cmd["context"] = context
	}
	threadID := a.threadID
	e.lock()
	if th, _ := e.summary(threadID); th.Lineage.SideChat {
		cmd["titleSeed"] = titleFrom(titleText(text, quotes, comments, atts)) // names it after its first message
	}
	e.unlock()
	a.dispatchMessage(e, cmd, atts, func(err error) {
		restore(err)
		if err == nil && away && a.page == pageThread && a.envID == e.ID() && a.threadID == threadID {
			a.newThreadHere()
		}
	})
}

// isSending reports a message on its way from a draft. Another thread's can go
// meanwhile.
func (a *App) isSending(key string) bool { _, ok := a.sending[key]; return ok }

// sayNotSent says why a message failed: at its composer, or in a toast when
// the user is elsewhere by now.
func (a *App) sayNotSent(key, why string) {
	if now, ok := a.composing(); ok && now == key {
		a.sendErr = why
	} else if why != "" {
		a.toast = why
	}
}

// dispatchMessage uploads the files of a message and sends it, once the
// thread runs in the modes the user chose for it.
func (a *App) dispatchMessage(e *Env, cmd map[string]any, atts []attachment, done func(error)) {
	threadID := cmd["threadId"].(string)
	key := e.ID() + "/" + threadID
	a.afterModeChange(key, func(err error) {
		if err != nil {
			done(err)
			return
		}
		laterWithin(a, uploadTime(atts), func(ctx context.Context) (json.RawMessage, error) {
			uploaded, err := a.uploadAttachments(ctx, e, key, atts)
			if err != nil {
				return nil, err
			}
			cmd["attachments"] = uploaded
			return e.backend.Dispatch(ctx, cmd)
		}, func(_ json.RawMessage, err error) { done(err) })
	})
}

func (a *App) launch(e *Env, text string, quotes []quote, comments []state.ReviewComment, atts []attachment, away bool, done func(error)) {
	e.lock()
	var project *state.Project
	for i := range e.shell.Projects {
		if e.shell.Projects[i].ID == a.projectID {
			project = &e.shell.Projects[i]
		}
	}
	model, ok := a.currentModel(e, nil)
	modes, _, _ := a.currentModes(e, nil)
	team, leads := a.currentTeam(e, nil)
	knowsTeams := e.config.HasAgentTeams()
	e.unlock()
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
	named := titleText(text, quotes, comments, atts)
	id, threadID := session.NewID(), session.NewID()
	payload := map[string]any{
		"commandId": id, "threadId": threadID, "creationSource": "web", "projectId": project.ID,
		"title": titleFrom(named), "generateTitle": true, "modelSelection": model,
		"runtimeMode": modes.RuntimeMode, "interactionMode": modes.InteractionMode,
		"workspaceStrategy": strategy,
	}
	if knowsTeams {
		// The team shown, also when it is the default: that could change on the way.
		payload["agentTeamId"] = nil
		if leads {
			payload["agentTeamId"] = team.ID
		}
	}
	envID, projectID := e.ID(), project.ID
	draftKey := a.draftKey(e)
	issues := a.takeDraftIssues(draftKey)
	laterWithin(a, uploadTime(atts), func(ctx context.Context) (string, error) {
		uploaded, err := a.uploadAttachments(ctx, e, draftKey, atts)
		if err != nil {
			return "", err
		}
		message := map[string]any{"messageId": id, "text": textToSend(quotes, comments, text, atts), "attachments": uploaded}
		if context := commentContext(comments); context != nil {
			message["context"] = context
		}
		payload["initialMessage"] = message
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
			delete(a.teams, envID+"/new/"+projectID)
			a.linkIssues(e, threadID, text, issues)
		} else {
			a.draftIssues[draftKey] = append(issues, a.draftIssues[draftKey]...)
		}
		if err == nil && away {
			a.toast = "Started in the background: " + titleFrom(named)
			return
		}
		// Only follow the new thread if the user is still on this new-thread page.
		if err == nil && a.page == pageNewThread && a.envID == envID && a.projectID == projectID {
			a.choose(itemID("thread", envID, threadID))
		}
	})
}

// titleText is the part of a message to name its thread after.
func titleText(text string, quotes []quote, comments []state.ReviewComment, atts []attachment) string {
	if text == "" && len(quotes) > 0 {
		return firstNonEmpty(quotes[0].citation().Comment, quotes[0].Text)
	}
	if text == "" && len(comments) > 0 {
		return firstNonEmpty(comments[0].Text, comments[0].FilePath)
	}
	if text == "" && len(atts) > 0 {
		return atts[0].name
	}
	return text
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
