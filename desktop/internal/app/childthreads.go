package app

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/lokal/desktop/internal/session"
	"github.com/fijar-lazuardy/lokal/desktop/internal/state"
)

const readOnlyText = "This subagent runs on its own and cannot take messages."

// childState is what a child thread is up to, in the order the list shows them.
type childState int

const (
	childNeedsYou childState = iota
	childWorking
	childFailed
	childDone
	childStopped
	childRolledBack
	childIdle
)

var childStates = []struct {
	word  string
	color func() s.Color
}{
	childNeedsYou:   {wordNeedsYou, func() s.Color { return s.Palette.Warning }},
	childWorking:    {wordRunning, func() s.Color { return s.Palette.Accent }},
	childFailed:     {wordFailed, func() s.Color { return s.Palette.Danger }},
	childDone:       {wordDone, func() s.Color { return s.Palette.Success }},
	childStopped:    {wordStopped, pal.textFaint},
	childRolledBack: {wordRolledBack, pal.textFaint},
	childIdle:       {"", pal.textFaint},
}

// childStop describes how to stop a child thread from its row or header.
// All fields are comparable so childRow can be compared with == and slices.Equal.
type childStop struct {
	kind        string // "", "workflow", "native", or "app_owned"
	parentID    string
	parentRunID string
	subagentID  string
	childID     string
	childRunID  string
	threadStop  bool
}

func (c childStop) ok() bool { return c.kind != "" }

func (c childStop) key() string {
	if c.subagentID != "" {
		return "subagent:" + c.kind + ":" + c.parentID + ":" + c.subagentID
	}
	return "child:" + c.childID + ":" + c.childRunID
}

// childRow is a line of the list of child threads.
type childRow struct {
	id, title string
	state     childState
	stop      childStop

	// Of a team's task: what it does, who does it, and what a review found.
	role, model, outcome, verdictTask string
}

func cachedThread(e *Env, id string) *state.Thread {
	if id == "" {
		return nil
	}
	if entry := e.threads[id]; entry != nil && entry.data.HasSnapshot {
		return entry.data
	}
	return nil
}

func findNativeStop(parent *state.Thread, childID string) state.SubagentStop {
	if parent == nil {
		return state.SubagentStop{}
	}
	for i := len(parent.Subagents) - 1; i >= 0; i-- {
		sub := parent.Subagents[i]
		if sub.ChildThreadID == nil || *sub.ChildThreadID != childID {
			continue
		}
		if stop := sub.StopTarget(); stop.Kind == "native" || stop.Kind == "workflow" {
			return stop
		}
	}
	return state.SubagentStop{}
}

func findAppOwnedSubagent(parent *state.Thread, childID, parentID string) (subagentID, runID, threadID string, active bool) {
	if parent == nil {
		return "", "", "", false
	}
	for i := len(parent.Subagents) - 1; i >= 0; i-- {
		sub := parent.Subagents[i]
		if sub.Origin != "app_owned" || sub.ChildThreadID == nil || *sub.ChildThreadID != childID || !sub.Active() {
			continue
		}
		stop := sub.StopTarget()
		tid := stop.ThreadID
		if tid == "" {
			tid = parentID
		}
		return stop.SubagentID, stop.RunID, tid, true
	}
	for i := len(parent.TurnItems) - 1; i >= 0; i-- {
		it := parent.TurnItems[i]
		if it.Type != "subagent" || it.ChildThreadID != childID || rawString(it.Raw, "origin") != "app_owned" {
			continue
		}
		if it.Status != "pending" && it.Status != "running" && it.Status != "waiting" {
			continue
		}
		rid := ""
		if it.RunID != nil {
			rid = *it.RunID
		}
		tid := it.ThreadID
		if tid == "" {
			tid = parentID
		}
		return rawString(it.Raw, "subagentId"), rid, tid, true
	}
	return "", "", "", false
}

// childStopFor resolves the stop action for child thread t under parentID. Called with e locked.
func childStopFor(e *Env, parentID string, t state.ThreadSummary) childStop {
	parent := cachedThread(e, parentID)
	if t.IsNativeSubagent() {
		stop := findNativeStop(parent, t.ID)
		if !stop.OK() {
			return childStop{}
		}
		return childStop{
			kind:        stop.Kind,
			parentID:    stop.ThreadID,
			parentRunID: stop.RunID,
			subagentID:  stop.SubagentID,
			childID:     t.ID,
		}
	}
	subagentID, parentRunID, resolvedParentID, subActive := findAppOwnedSubagent(parent, t.ID, parentID)
	if !t.HasLiveRun() && !subActive {
		return childStop{}
	}
	childRunID := ""
	if t.ActiveRunID != nil {
		childRunID = *t.ActiveRunID
	}
	hasParentSubStop := subagentID != "" && parentRunID != ""
	if childRunID == "" && !e.config.ThreadStop && !hasParentSubStop {
		return childStop{}
	}
	return childStop{
		kind:        "app_owned",
		parentID:    resolvedParentID,
		parentRunID: parentRunID,
		subagentID:  subagentID,
		childID:     t.ID,
		childRunID:  childRunID,
		threadStop:  e.config.ThreadStop,
	}
}

func (a *App) stopChild(e *Env, target childStop) {
	if !target.ok() {
		return
	}
	key := target.key()
	if a.stopping[key] {
		return
	}
	a.stopping[key] = true
	a.sendErr = ""
	later(a, func(ctx context.Context) (json.RawMessage, error) {
		switch target.kind {
		case "workflow":
			return e.backend.Call(ctx, "orchestration.stopWorkflow", map[string]any{
				"threadId":   target.parentID,
				"subagentId": target.subagentID,
			})
		case "native":
			return e.backend.Dispatch(ctx, map[string]any{
				"type":       "subagent.stop",
				"commandId":  session.NewID(),
				"threadId":   target.parentID,
				"runId":      target.parentRunID,
				"subagentId": target.subagentID,
			})
		case "app_owned":
			hasChildStop := target.childRunID != "" || target.threadStop
			if target.subagentID != "" && target.parentRunID != "" {
				res, err := e.backend.Dispatch(ctx, map[string]any{
					"type":       "subagent.stop",
					"commandId":  session.NewID(),
					"threadId":   target.parentID,
					"runId":      target.parentRunID,
					"subagentId": target.subagentID,
				})
				if !hasChildStop {
					return res, err
				}
			}
			if target.childRunID != "" {
				return e.backend.Dispatch(ctx, map[string]any{
					"type":      "run.interrupt",
					"commandId": session.NewID(),
					"threadId":  target.childID,
					"runId":     target.childRunID,
					"holdQueue": true,
				})
			}
			if target.threadStop {
				return e.backend.Dispatch(ctx, map[string]any{
					"type":      "thread.stop",
					"commandId": session.NewID(),
					"threadId":  target.childID,
				})
			}
		}
		return nil, nil
	}, func(_ json.RawMessage, err error) {
		delete(a.stopping, key)
		if err != nil {
			a.sendErr = "Not stopped: " + friendly(err)
		}
	})
}

// childRows lists the direct children of the page's thread, those that need
// something first, then the newest. Called with e locked.
func (a *App) childRows(e *Env) []childRow {
	var children []state.ThreadSummary
	for _, t := range e.shell.Children(a.threadID) {
		if !t.IsArchived() {
			children = append(children, t)
		}
	}
	if len(children) == 0 {
		return nil // the usual case, asked on every streamed token
	}
	slices.SortStableFunc(children, func(x, y state.ThreadSummary) int { return strings.Compare(y.UpdatedAt, x.UpdatedAt) })
	reported := map[string]string{}
	if th := a.loaded(e); th != nil {
		for _, it := range th.TurnItems {
			if it.ChildThreadID != "" {
				reported[it.ChildThreadID] = it.Status
			}
		}
	}
	rows := make([]childRow, len(children))
	for i, t := range children {
		rows[i] = childRow{id: t.ID, title: childTitle(t), state: stateOfChild(t, reported[t.ID]), stop: childStopFor(e, a.threadID, t)}
		teamTask(e, a.loaded(e), t, &rows[i])
	}
	slices.SortStableFunc(rows, func(x, y childRow) int { return int(min(x.state, childFailed) - min(y.state, childFailed)) })
	return rows
}

// teamTask fills in what a child that is a team's task does. Its role is that
// of the first task it was given, its verdict the newest one there is.
func teamTask(e *Env, parent *state.Thread, t state.ThreadSummary, r *childRow) {
	if parent == nil {
		return
	}
	var sel state.ModelSelection
	for _, task := range parent.Subagents {
		if task.Origin != "app_owned" || task.ChildThreadID == nil || *task.ChildThreadID != t.ID {
			continue
		}
		if r.role == "" {
			if task.Role == "" {
				return
			}
			r.role = task.Role
		}
		if task.ModelSelection != nil {
			sel = *task.ModelSelection
		}
		if v := task.ReviewVerdict; v != nil {
			r.outcome, r.verdictTask = v.Outcome, task.ID
		}
	}
	if r.role == "" {
		return
	}
	var own state.ModelSelection
	if json.Unmarshal(t.ModelSelection, &own) == nil && own.Model != "" {
		sel = own
	}
	if _, m, ok := e.config.Model(sel); ok {
		r.model = m.DisplayName()
	} else {
		r.model = sel.Model
	}
}

// stateOfChild prefers the child's own runs. A provider's own subagent has
// none, so reported, the status of its item on the parent, speaks for it.
func stateOfChild(t state.ThreadSummary, reported string) childState {
	status := t.Status
	if status == "" || status == "idle" {
		status = reported
	}
	switch {
	case t.AsksParent() || t.ChildNeedsUser:
		return childNeedsYou
	case t.HasLiveRun():
		return childWorking
	}
	switch status {
	case "queued", "pending", "preparing", "starting", "running", "waiting":
		return childWorking
	case "completed":
		return childDone
	case "failed":
		return childFailed
	case "interrupted", "cancelled":
		return childStopped
	case "rolled_back":
		return childRolledBack
	}
	return childIdle
}

var (
	subagentPrefix = regexp.MustCompile(`(?i)^Subagent:\s*`)
	subagentPath   = regexp.MustCompile(`^/root/(?:[^/]+/)*([^/]+)/?$`)
)

// childTitle is formatSubagentDisplayTitle in
// packages/client-runtime/src/state/subagentDisplay.ts.
func childTitle(t state.ThreadSummary) string {
	title := subagentPrefix.ReplaceAllString(threadTitle(t), "")
	if m := subagentPath.FindStringSubmatch(title); m != nil {
		words := strings.Fields(strings.ReplaceAll(m[1], "_", " "))
		for i, w := range words {
			r := []rune(w)
			words[i] = strings.ToUpper(string(r[:1])) + string(r[1:])
		}
		if len(words) > 0 {
			return strings.Join(words, " ")
		}
	}
	return title
}

// childCounts counts the children by state for the right-hand summary.
func childCounts(rows []childRow) string {
	var parts []string
	for st, look := range childStates {
		n := 0
		for _, r := range rows {
			if r.state == childState(st) {
				n++
			}
		}
		if n > 0 && look.word != "" {
			parts = append(parts, fmt.Sprintf("%d %s", n, strings.ToLower(look.word)))
		}
	}
	return strings.Join(parts, ", ")
}

// childSummary counts the children by state.
func childSummary(rows []childRow) string {
	title := fmt.Sprintf("%d child thread%s", len(rows), plural(len(rows)))
	if rest := childCounts(rows); rest != "" {
		return title + " · " + rest
	}
	return title
}

const childListMax float32 = 150

// childList names the threads the page's thread handed work to. It is open
// while one is live, and folded to its header once all are over.
func (a *App) childList(e *Env) {
	if a.page != pageThread {
		return
	}
	key := e.ID() + "/" + a.threadID
	rows := ui.NewMemoFunc(live(a, func() []childRow { return a.childRows(e) }), slices.Equal)
	open := live(a, func() bool { return a.childListOpen(key, rows.Get()) })
	ui.Show(func() bool { return len(rows.Get()) > 0 }, func() {
		chatCard().Style(s.Margin(0, 0, 8, 0), s.Padding(8, 12), s.Gap(4)).Children(func() {
			title := func() string { return fmt.Sprintf("%d child thread%s", len(rows.Get()), plural(len(rows.Get()))) }
			counts := func() string { return childCounts(rows.Get()) }
			// Expand above the toggle bar so toggling never shifts the button
			// out from under the user's cursor.
			ui.Show(open, func() {
				ui.Column().Style(s.Padding(0, 0, 4, 0), s.BorderWidth(0, 0, 1, 0), s.BorderColor(s.Palette.Border)).Children(func() {
					ui.ScrollView().Style(s.MaxHeight(childListMax)).Children(func() {
						ui.Column().Style(s.Gap(listGap)).Children(func() {
							ui.For(rows.Get, func(r childRow) string { return r.id }, func(r childRow) { a.childRow(e, r) })
						})
					})
				})
			})
			listRow(func() string { return childSummary(rows.Get()) }).Expanded(open).
				Style(tall(32), s.Padding(0, 4), s.Gap(8)).
				Children(func() {
					ui.Icon(iconChevron).Style(iconSize(12), s.TextColor(s.Palette.TextMuted), s.NoShrink(true),
						s.Rotate(func() float32 {
							if open() {
								return 0
							}
							return 180
						}))
					ui.Text(title).Style(textBody, semibold, s.NoWrap(true))
					ui.Spacer()
					ui.Show(func() bool { return counts() != "" }, func() {
						ui.Text(counts).Style(textSmall, s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.MinWidth(0), s.Shrink(1))
					})
				}).
				OnClick(a.do(func() { a.childrenOpen[key] = !open() }))
		})
	})
}

func (a *App) childListOpen(key string, rows []childRow) bool {
	if open, chosen := a.childrenOpen[key]; chosen {
		return open
	}
	return len(rows) > 0 && rows[0].state <= childWorking
}

// childListHeight is about what childList takes of the page. Called with e locked.
func (a *App) childListHeight(e *Env) float32 {
	if a.page != pageThread {
		return 0
	}
	rows := a.childRows(e)
	switch {
	case len(rows) == 0:
		return 0
	case a.childListOpen(e.ID()+"/"+a.threadID, rows):
		var h float32
		for _, r := range rows {
			h += 28
			if r.role != "" && a.narrowRows(e) {
				h += 16
				if r.state == childDone && verdicts[r.outcome].word != "" {
					h += 28
				}
			}
		}
		return 45 + min(childListMax, h*textScale.Peek())
	}
	return 45
}

func childDot[C s.Color | func() s.Color](color C) {
	ui.Box().Style(s.Width(8), s.Height(8), s.Radius(999), s.NoShrink(true), s.Background(color))
}

// narrowRows says that a team task's row has no room for its role beside the
// title, so it goes below. Called with e locked.
func (a *App) narrowRows(e *Env) bool {
	if a.refs.window == nil {
		return false
	}
	w := a.mainWidth()
	if w >= panelMinW+panelMinChatW && a.rightPanelOpen[a.gitPanelKey(e)] {
		w -= a.rightPanelW.Get() // beside the thread
	}
	return w < 560
}

func (a *App) childRow(e *Env, r childRow) {
	look := childStates[r.state]
	word := look.word
	verdict, judged := verdicts[r.outcome]
	judged = judged && r.state == childDone
	label := r.title
	meta := ""
	if r.role != "" {
		meta = roleName(r.role)
		label += ", " + meta
		if r.model != "" {
			meta += " · " + r.model
			label += ", " + r.model
		}
	}
	if judged {
		word = "" // the verdict beside the row says it
	} else if word != "" {
		label += ", " + word
	}
	below := live(a, func() bool { return meta != "" && a.narrowRows(e) })
	wide := func() bool { return !below() }
	status := func() {
		if word != "" {
			ui.Row().Style(s.Gap(8), s.Align(s.Center), s.NoShrink(true)).Children(func() {
				childDot(look.color)
				ui.Text(word).Style(textSmall, s.NoWrap(true), s.NoShrink(true), s.TextColor(s.Palette.TextMuted))
			})
		}
	}
	muted := func() {
		ui.Text(meta).Style(textSmall, s.TextColor(pal.textFaint), s.SingleLine(true), s.MinWidth(0), s.Shrink(1))
	}
	ui.Column().Children(func() {
		ui.Row().Style(s.Gap(4), s.Align(s.Center)).Children(func() {
			listRow(label).
				Style(tall(32), s.Grow(1), s.MinWidth(0), s.Padding(0, 8)).
				Children(func() {
					ui.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
						ui.Text(r.title).Style(textControl, s.SingleLine(true), s.MinWidth(0))
						ui.Show(below, func() {
							ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
								muted()
								status()
							})
						})
					})
					ui.Show(wide, func() {
						if meta != "" {
							muted()
						}
						status()
					})
					ui.Icon(iconChevron).Style(iconSize(12), s.Rotate(-90), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
				}).
				OnClick(a.do(func() { a.choose(itemID("thread", e.ID(), r.id)) }))
			if judged {
				ui.Show(wide, func() { a.verdictButton(e, r, verdict) })
			}
			if r.stop.ok() {
				a.childStopButton(e, r.title, r.stop)
			}
		})
		// A narrow list keeps the title's room for the title.
		if judged {
			ui.Show(below, func() {
				ui.Row().Style(s.Padding(0, 8, 4, 24)).Children(func() { a.verdictButton(e, r, verdict) })
			})
		}
	})
}

func (a *App) childStopButton(e *Env, title string, stop childStop) {
	busy := live(a, func() bool { return a.stopping[stop.key()] })
	quietButton("Stop").Label("Stop " + title).Disabled(busy).OnClick(a.do(func() { a.stopChild(e, stop) }))
}

// childHeaderStop shows Stop in an unlisted child thread's header when stoppable.
func (a *App) childHeaderStop(e *Env, narrow func() bool) {
	if a.page != pageThread {
		return
	}
	type target struct {
		title string
		stop  childStop
	}
	ui.DynamicOn(live(a, func() target {
		t, ok := e.summary(a.threadID)
		if !ok || t.IsListed() {
			return target{}
		}
		stop := childStopFor(e, t.Lineage.ParentThreadID, t)
		if !stop.ok() {
			return target{}
		}
		return target{title: childTitle(t), stop: stop}
	}), func(tg target) {
		if !tg.stop.ok() {
			return
		}
		busy := live(a, func() bool { return a.stopping[tg.stop.key()] })
		ui.DynamicOn(narrow, func(slim bool) {
			var text func() string
			if !slim {
				text = func() string { return "Stop" }
			}
			stop := barButton(iconStop, "Stop "+tg.title, text, never).Disabled(busy).
				Style(s.Disabled(s.Opacity(0.4)))
			if slim {
				stop.Style(tightSize(narrow))
			}
			stop.
				OnClick(a.do(func() { a.stopChild(e, tg.stop) }))
		})
	})
}

// subagentItem is the timeline row of a subagent, with a way into its thread.
func (a *App) subagentItem(e *Env, item *ui.Memo[state.TurnItem]) {
	child := live(a, func() string {
		id := item.Get().ChildThreadID
		if _, ok := e.summary(id); !ok {
			return "" // deleted, or on another server
		}
		return id
	})
	ui.Row().Style(s.Gap(8), s.Align(s.Start)).Children(func() {
		ui.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() { a.workItem(e, "subagent", item) })
		ui.Show(func() bool { return child() != "" }, func() {
			quietButton("Open").Label("Open subagent").OnClick(a.do(func() { a.choose(itemID("thread", e.ID(), child())) }))
		})
	})
}

// parentLink leads from a child thread back to its parent, in the header.
func (a *App) parentLink(e *Env, narrow func() bool) {
	if a.page != pageThread {
		return
	}
	type parent struct{ id, title string }
	ui.DynamicOn(live(a, func() parent {
		if t, _ := e.summary(a.threadID); !t.IsListed() {
			if p, ok := e.summary(t.Lineage.ParentThreadID); ok {
				return parent{p.ID, threadTitle(p)}
			}
		}
		return parent{}
	}), func(p parent) {
		if p.id == "" {
			return
		}
		// Narrow, every point is the title's.
		ui.DynamicOn(narrow, func(slim bool) {
			label := "Back to " + p.title
			var text func() string
			if !slim {
				text = func() string { return p.title }
			}
			back := barButton(iconArrowLeft, label, text, never).Style(tightSize(narrow))
			if !slim {
				back.Style(s.Shrink(1), s.MinWidth(scaled(28)), s.MaxWidth(scaled(200)), s.Margin(0, 8, 0, 0))
			}
			back.
				OnClick(a.do(func() { a.choose(itemID("thread", e.ID(), p.id)) }))
		})
	})
}

// readOnly reports that the open thread takes no messages. Called with e locked.
func (a *App) readOnly(e *Env) bool {
	if a.page != pageThread {
		return false
	}
	t, _ := e.summary(a.threadID)
	return t.IsNativeSubagent()
}

// readOnlyNote takes the composer's place.
func (a *App) readOnlyNote() {
	ui.Column().Style(s.Gap(8), s.Padding(4, 0, 16, 0)).Children(func() {
		a.sendError()
		card().Style(s.Padding(12, 16)).Children(func() {
			ui.Text(readOnlyText).Style(s.TextColor(s.Palette.TextMuted))
		})
	})
}

// childRequestCards lets the user answer what the threads below this one ask.
func (a *App) childRequestCards(e *Env) {
	if a.page != pageThread {
		return
	}
	requests := live(a, func() []pendingRequest {
		var out []pendingRequest
		for _, t := range e.shell.AskingBelow(a.threadID) {
			if entry := e.asking[t.ID]; entry != nil && entry.data.HasSnapshot {
				for _, p := range pendingRequests(entry.data) {
					p.from = childTitle(t)
					out = append(out, p)
				}
			}
		}
		return out
	})
	size := ui.Current().Size()
	ui.Show(func() bool { return len(requests()) > 0 }, func() {
		ui.ScrollView().Style(s.MaxHeight(func() float32 { return size.Get().Height * 0.4 })).Children(func() {
			ui.For(requests, func(p pendingRequest) string { return p.threadID + "/" + p.id }, func(p pendingRequest) { a.answerCard(e, p) })
		})
	})
}

// syncChildren follows the open thread: the row lit for it, and the streams of
// the threads below it that ask something, as the shell does not say what.
func (a *App) syncChildren() {
	a.openRow = a.selected
	for _, e := range a.envs {
		e.lock()
		var asking []string
		if a.page == pageThread && a.envID == e.ID() {
			for _, t := range e.shell.AskingBelow(a.threadID) {
				asking = append(asking, t.ID)
			}
			if t, ok := e.summary(a.threadID); ok {
				a.openRow = itemID("thread", e.ID(), e.shell.ListedAncestor(t).ID)
			}
		}
		e.watchAsking(asking)
		e.unlock()
	}
}

// watchAsking keeps exactly the streams of ids. They stay out of threads, whose
// limit would let many children push out the open one. Called with e locked.
func (e *Env) watchAsking(ids []string) {
	for id, entry := range e.asking {
		if !slices.Contains(ids, id) {
			entry.sub.Close()
			delete(e.asking, id)
		}
	}
	for _, id := range ids {
		if e.asking[id] == nil {
			entry := &threadEntry{data: state.NewThread(id)}
			e.follow(entry)
			e.asking[id] = entry
		}
	}
}
