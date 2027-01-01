package app

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown/parser"

	"github.com/fijar-lazuardy/lokal/desktop/internal/session"
	"github.com/fijar-lazuardy/lokal/desktop/internal/state"
)

const (
	notifyFetchTimeout     = 1500 * time.Millisecond
	maxNotifiedKeys        = 256
	maxNotifyTitle         = 60
	maxNotifySubtitle      = 80
	maxNotifyBody          = 180
	maxNotifyMarkdownInput = 4096
)

// Notification is a desktop notification sent to the OS.
type Notification struct {
	ID, Group, Title, Subtitle, Body string
}

// noticeKind is what a notice is about, as the settings file names it.
type noticeKind string

const (
	noticeFinished noticeKind = "finished"
	noticeFailed   noticeKind = "failed"
	noticeApproval noticeKind = "approval"
	noticeQuestion noticeKind = "question"
)

type noticeKey struct {
	envID, sourceThreadID string
	kind                  noticeKind
	alertID               string
}

// notice is a thread change worth a desktop notification.
type notice struct {
	kind              noticeKind
	threadID          string // target thread to open
	sourceThreadID    string // thread carrying the message/request (differs for child threads)
	projectID         string
	title             string // raw target thread title
	childName         string // child thread display title, when child thread
	requestID         string
	requestKind       string
	userOnly          bool
	runID             string
	hasPlan           bool
	lastError         string
	lastErrorClass    string
	usageLimitResetAt string
}

func (n notice) alertID() string {
	if n.requestID != "" {
		return n.requestID
	}
	return n.runID
}

func threadLinkURL(envID, threadID string) string {
	return "lokal://threads/" + state.LinkSegment(envID) + "/" + state.LinkSegment(threadID)
}

func (a *App) hasNotified(k noticeKey) bool {
	return k.alertID != "" && a.notifiedSet[k]
}

func (a *App) recordNotified(k noticeKey) {
	if k.alertID == "" || a.notifiedSet[k] {
		return
	}
	if a.notifiedSet == nil {
		a.notifiedSet = map[noticeKey]bool{}
	}
	if len(a.notifiedRing) >= maxNotifiedKeys {
		delete(a.notifiedSet, a.notifiedRing[0])
		a.notifiedRing = a.notifiedRing[1:]
	}
	a.notifiedRing = append(a.notifiedRing, k)
	a.notifiedSet[k] = true
}

func shellDeltaNotices(d state.ShellDelta, shell *state.Shell) []notice {
	if d.Full {
		return shellNotices(d.PrevAll, shell)
	}
	if !d.HasNext {
		return nil
	}
	if n, ok := threadNotice(d.Prev, d.Next, d.HadPrev, shell); ok {
		return []notice{n}
	}
	return nil
}

// shellNotices compares the thread list before and after a shell update:
// a new request for the user, or a turn that ended on its own. Child threads
// report to their parent, so only their requests count, under the listed
// thread the user knows them by.
func shellNotices(before []state.ThreadSummary, shell *state.Shell) []notice {
	prev := make(map[string]state.ThreadSummary, len(before))
	for _, t := range before {
		prev[t.ID] = t
	}
	var out []notice
	for _, t := range shell.Threads {
		p, ok := prev[t.ID]
		if n, emit := threadNotice(p, t, ok, shell); emit {
			out = append(out, n)
		}
	}
	return out
}

func threadNotice(p, t state.ThreadSummary, hadPrev bool, shell *state.Shell) (notice, bool) {
	if t.IsArchived() {
		return notice{}, false
	}
	if !t.IsListed() {
		if t.AsksUser() && !(p.AsksUser() && p.PendingRuntimeRequest.ID == t.PendingRuntimeRequest.ID) {
			root := shell.ListedAncestor(t)
			if root.IsArchived() {
				return notice{}, false
			}
			return childNotice(t, root), true
		}
		return notice{}, false
	}
	if !hadPrev {
		return notice{}, false
	}
	if r := t.PendingRuntimeRequest; r != nil && r.Kind != "auth_refresh" && (p.PendingRuntimeRequest == nil || p.PendingRuntimeRequest.ID != r.ID) {
		kind := noticeApproval
		if r.Kind == "user_input" {
			kind = noticeQuestion
		}
		return notice{
			kind:           kind,
			threadID:       t.ID,
			sourceThreadID: t.ID,
			projectID:      t.ProjectID,
			title:          t.Title,
			requestID:      r.ID,
			requestKind:    r.Kind,
			userOnly:       r.UserOnly,
		}, true
	}
	// Delegated threads report turn ends to the server that sent them.
	if t.DelegatedFrom != nil || p.IsArchived() {
		return notice{}, false
	}
	idle := t.ActiveRunID == nil && t.ActivityRunStatus == nil
	wasRunning := p.ActiveRunID != nil || p.ActivityRunStatus != nil
	if !idle || t.LatestRunStopRequested {
		return notice{}, false
	}
	switch t.Status {
	case "failed":
		if wasRunning {
			return notice{
				kind:              noticeFailed,
				threadID:          t.ID,
				sourceThreadID:    t.ID,
				projectID:         t.ProjectID,
				title:             t.Title,
				runID:             t.LatestRunID,
				lastError:         t.LastError,
				lastErrorClass:    t.LastErrorClass,
				usageLimitResetAt: t.UsageLimitResetAt,
			}, true
		}
	case "completed":
		wasHeld := !wasRunning && p.Status == "completed" && p.HoldsCompletion()
		if (wasRunning || wasHeld) && !t.HoldsCompletion() {
			return notice{
				kind:           noticeFinished,
				threadID:       t.ID,
				sourceThreadID: t.ID,
				projectID:      t.ProjectID,
				title:          t.Title,
				runID:          t.LatestRunID,
				hasPlan:        t.HasActionableProposedPlan,
			}, true
		}
	}
	return notice{}, false
}

// childNotice opens root, whose page shows the child's request to answer.
func childNotice(t, root state.ThreadSummary) notice {
	r := t.PendingRuntimeRequest
	kind := noticeApproval
	if r.Kind == "user_input" {
		kind = noticeQuestion
	}
	return notice{
		kind:           kind,
		threadID:       root.ID,
		sourceThreadID: t.ID,
		projectID:      root.ProjectID,
		title:          root.Title,
		childName:      childTitle(t),
		requestID:      r.ID,
		requestKind:    r.Kind,
		userOnly:       r.UserOnly,
	}
}

// pendingCount counts the threads the user finds something to answer on: a
// parent once however many children ask, and a child without a listed parent.
func pendingCount(shell *state.Shell) int {
	n := 0
	for _, t := range shell.Threads {
		if t.IsListed() && t.NeedsUser() || t.AsksUser() && shell.ListedAncestor(t).ID == t.ID {
			n++
		}
	}
	return n
}

// OpenNotification handles a click on a desktop notification ID.
// Main thread; it may arrive before Start on cold launch.
func (a *App) OpenNotification(id string) {
	if _, _, ok := threadLink(id); !ok {
		return
	}
	if a.win == nil {
		a.startLink = id
		return
	}
	a.post(func() {
		if envID, threadID, ok := threadLink(id); ok {
			a.openThreadTarget(envID, threadID)
		}
	})
}

func (a *App) dismissOverlays() {
	a.commands.Open.Set(false)
	a.viewing.Set(imageRef{})
	a.deleting.Set(false)
	a.confirmDelete = nil
	a.snoozing.open.Set(false)
	a.picker.open.Set(false)
	a.permissions.Set(false)
	a.teamMenu.Set(false)
	a.mention.open.Set(false)
	a.dismissMention()
	a.details.open.Set(false)
	a.closeBarPopups()
	a.stashOpen.Set(false)
	a.rename.id = ""
	// The panel's own popups; its tabs stay.
	for _, pp := range a.prPanels {
		for _, open := range []*ui.Signal[bool]{pp.authorPickerOpen, pp.mergeMenuOpen, pp.labels.open, pp.reviewers.open} {
			open.Set(false)
		}
	}
	for _, ip := range a.issuePanels {
		for _, open := range []*ui.Signal[bool]{ip.statePickerOpen, ip.labelPickerOpen, ip.assigneePickerOpen, ip.scopePickOpen} {
			open.Set(false)
		}
	}
	for _, open := range a.verdictsOpen {
		if open != nil {
			open.Set(false)
		}
	}
	a.closeFind()
}

func (a *App) revealThreadTarget(target, ancestor state.ThreadSummary) {
	if target.IsArchived() || ancestor.IsArchived() {
		if a.filter != nil {
			a.setFilter(nil)
		}
		a.showArchived = true
		return
	}
	if a.filter != nil && !a.filter.has(target) && !a.filter.has(ancestor) {
		a.setFilter(nil)
	}
}

func (a *App) openThreadTarget(envID, threadID string) {
	a.dismissOverlays()
	e := a.env(envID)
	if e == nil {
		a.toast = "That thread is on a server this computer is not paired with."
		return
	}
	e.lock()
	hasSnap := e.shell.HasSnapshot
	target, ok := e.summary(threadID)
	var ancestor state.ThreadSummary
	if ok {
		ancestor = e.shell.ListedAncestor(target)
	}
	e.unlock()
	if hasSnap && !ok {
		a.toast = "That thread is no longer available."
		return
	}
	if !hasSnap {
		a.pendingLinkTarget = itemID("thread", envID, threadID)
	} else {
		a.pendingLinkTarget = ""
		a.revealThreadTarget(target, ancestor)
	}
	if a.page == pageThread && a.envID == envID && a.threadID == threadID {
		a.visit(e, threadID, true)
		return
	}
	a.choose(itemID("thread", envID, threadID))
}

// shellChanged runs on the main thread after an env's thread list changed.
func (a *App) shellChanged(envID string, notes []notice) {
	// An open thread the server dropped, as one archived elsewhere, closes.
	if e := a.env(envID); e != nil && a.page == pageThread && a.envID == envID {
		e.lock()
		hasSnap := e.shell.HasSnapshot
		target, still := e.summary(a.threadID)
		var ancestor state.ThreadSummary
		if still {
			ancestor = e.shell.ListedAncestor(target)
		}
		e.unlock()
		if hasSnap {
			targetID := itemID("thread", envID, a.threadID)
			fromLink := a.pendingLinkTarget == targetID
			if fromLink {
				a.pendingLinkTarget = ""
			}
			if !still {
				if fromLink {
					a.toast = "That thread is no longer available."
				}
				a.leavePage()
				a.page, a.selected = pageNone, ""
			} else if fromLink {
				a.revealThreadTarget(target, ancestor)
			}
		}
	}
	if a.opts.SetBadge != nil {
		n := 0
		for _, e := range a.envs {
			e.lock()
			n += e.pending
			e.unlock()
		}
		if n != a.badge {
			a.badge = n
			a.opts.SetBadge(n)
		}
	}
	if a.opts.Notify == nil || (a.opts.Focused != nil && a.opts.Focused()) {
		return
	}
	for _, n := range notes {
		a.dispatchNotice(envID, n)
	}
}

func (a *App) dispatchNotice(envID string, n notice) {
	if slices.Contains(a.prefs.Muted, n.kind) {
		return
	}
	k := noticeKey{envID, n.sourceThreadID, n.kind, n.alertID()}
	if a.hasNotified(k) || (k.alertID != "" && a.notifying[k]) {
		return
	}
	e := a.env(envID)
	if e == nil {
		return
	}
	e.lock()
	projectTitle := projectTitleFor(e, n.projectID)
	shellOnly := n.kind == noticeFailed && strings.TrimSpace(n.lastError) != ""
	var cached *state.Thread
	if !shellOnly {
		cached = freshCachedNoticeThread(e, n)
	}
	ready := e.conn.Kind == session.Ready
	if shellOnly || cached != nil || !ready {
		// Format while holding e.lock so cached entry.data cannot race with stream writes.
		note := a.formatNotification(envID, e.Label(), projectTitle, n, cached)
		e.unlock()
		a.emitPreparedNotice(k, note)
		return
	}
	e.unlock()
	if k.alertID != "" {
		if a.notifying == nil {
			a.notifying = map[noticeKey]bool{}
		}
		a.notifying[k] = true
	}
	laterWithin(a, notifyFetchTimeout, func(ctx context.Context) (json.RawMessage, error) {
		return e.backend.Call(ctx, state.GetThreadProjectionRPC, map[string]any{"threadId": n.sourceThreadID})
	}, func(raw json.RawMessage, err error) {
		if k.alertID != "" {
			delete(a.notifying, k)
		}
		if a.opts.Notify == nil || (a.opts.Focused != nil && a.opts.Focused()) {
			return
		}
		if slices.Contains(a.prefs.Muted, n.kind) || a.hasNotified(k) {
			return
		}
		cur := a.env(envID)
		if cur == nil {
			return
		}
		cur.lock()
		target, targetOK := cur.summary(n.threadID)
		source, sourceOK := cur.summary(n.sourceThreadID)
		valid := targetOK && !target.IsArchived() && sourceOK && !source.IsArchived()
		if valid {
			valid = noticeStillRelevant(source, n)
			n.title = target.Title
			projectTitle = projectTitleFor(cur, target.ProjectID)
			n.projectID = target.ProjectID
			n.hasPlan = source.HasActionableProposedPlan
			n.lastError = source.LastError
			n.lastErrorClass = source.LastErrorClass
			n.usageLimitResetAt = source.UsageLimitResetAt
			if !source.IsListed() {
				n.childName = childTitle(source)
			}
		}
		cur.unlock()
		if !valid {
			return
		}
		var th *state.Thread
		if err == nil && len(raw) > 0 {
			th, _ = state.DecodeThreadProjection(n.sourceThreadID, raw)
		}
		a.emitPreparedNotice(k, a.formatNotification(envID, cur.Label(), projectTitle, n, th))
	})
}

func (a *App) emitPreparedNotice(k noticeKey, note Notification) {
	if a.opts.Notify == nil || (a.opts.Focused != nil && a.opts.Focused()) || slices.Contains(a.prefs.Muted, k.kind) || a.hasNotified(k) {
		return
	}
	a.recordNotified(k)
	a.opts.Notify(note)
}

func projectTitleFor(e *Env, projectID string) string {
	if projectID == "" {
		return ""
	}
	if p, ok := e.project(projectID); ok {
		return p.Title
	}
	return ""
}

func noticeStillRelevant(source state.ThreadSummary, n notice) bool {
	switch n.kind {
	case noticeApproval, noticeQuestion:
		return source.PendingRuntimeRequest != nil && source.PendingRuntimeRequest.ID == n.requestID &&
			(source.IsListed() || source.AsksUser())
	case noticeFinished:
		return source.Status == "completed" &&
			source.ActiveRunID == nil && source.ActivityRunStatus == nil &&
			!source.LatestRunStopRequested && !source.HoldsCompletion() &&
			(n.runID == "" || source.LatestRunID == "" || source.LatestRunID == n.runID)
	case noticeFailed:
		return source.Status == "failed" &&
			source.ActiveRunID == nil && source.ActivityRunStatus == nil &&
			!source.LatestRunStopRequested &&
			(n.runID == "" || source.LatestRunID == "" || source.LatestRunID == n.runID)
	}
	return false
}

// freshCachedNoticeThread returns a cached thread snapshot only when it holds
// the exact record that triggered n. Called with e locked.
func freshCachedNoticeThread(e *Env, n notice) *state.Thread {
	for _, entry := range []*threadEntry{e.threads[n.sourceThreadID], e.asking[n.sourceThreadID]} {
		if entry != nil && entry.data.HasSnapshot && threadHasNoticeRecord(entry.data, n) {
			return entry.data
		}
	}
	return nil
}

func threadHasNoticeRecord(th *state.Thread, n notice) bool {
	switch n.kind {
	case noticeApproval:
		return findApprovalItem(th, n.requestID) != nil
	case noticeQuestion:
		return findQuestionOrAgentItem(th, n.requestID) != nil
	case noticeFinished:
		if n.hasPlan {
			return findPlanMarkdown(th, n.runID) != ""
		}
		return findFinishedMessage(th, n.runID) != ""
	case noticeFailed:
		msg, _ := findErrorDetail(th, n.runID)
		return msg != ""
	}
	return false
}

func (a *App) formatNotification(envID, envLabel, projectTitle string, n notice, th *state.Thread) Notification {
	group := envID
	if n.projectID != "" {
		group = envID + "/" + n.projectID
	}
	title := sanitizeNotificationText(n.title)
	if title == "" {
		title = "Untitled"
	}
	title = truncateRunes(title, maxNotifyTitle)

	detail, detailKind := a.notificationDetail(n, th)
	cue := noticeCue(n, detailKind)
	var subParts []string
	if p := sanitizeNotificationText(projectTitle); p != "" {
		subParts = append(subParts, p)
	}
	if len(a.envs) >= 2 {
		if l := sanitizeNotificationText(envLabel); l != "" {
			subParts = append(subParts, l)
		}
	}
	subParts = append(subParts, cue)
	subtitle := truncateRunes(strings.Join(subParts, " · "), maxNotifySubtitle)

	body := formatNoticeBody(n, detail)
	return Notification{
		ID:       threadLinkURL(envID, n.threadID),
		Group:    group,
		Title:    title,
		Subtitle: subtitle,
		Body:     truncateRunes(sanitizeNotificationText(body), maxNotifyBody),
	}
}

func noticeCue(n notice, detailKind string) string {
	switch n.kind {
	case noticeFinished:
		if n.hasPlan {
			return "Plan ready"
		}
		return "Finished"
	case noticeFailed:
		return "Failed"
	case noticeApproval:
		return "Approval needed"
	case noticeQuestion:
		if n.userOnly || detailKind == secretRequest || detailKind == linkRequest {
			return "Input needed"
		}
		return "Question"
	}
	return ""
}

func formatNoticeBody(n notice, detail string) string {
	if child := sanitizeNotificationText(n.childName); child != "" {
		if detail != "" {
			return "“" + child + "”: " + detail
		}
		switch n.kind {
		case noticeApproval:
			return "“" + child + "” needs your approval"
		case noticeQuestion:
			if n.userOnly {
				return "“" + child + "” needs input"
			}
			return "“" + child + "” asked a question"
		}
	}
	if detail != "" {
		return detail
	}
	switch n.kind {
	case noticeFinished:
		if n.hasPlan {
			return "Proposed a plan ready for review."
		}
		return "Waiting for your next message."
	case noticeFailed:
		return "Turn failed."
	case noticeApproval:
		return approvalFallback(n.requestKind)
	case noticeQuestion:
		if n.userOnly {
			return "Input needed."
		}
		return "Waiting for your answer."
	}
	return ""
}

func (a *App) notificationDetail(n notice, th *state.Thread) (detail, detailKind string) {
	switch n.kind {
	case noticeFinished:
		if n.hasPlan {
			md := findPlanMarkdown(th, n.runID)
			if md == "" {
				return "", ""
			}
			heading, body := planText(md)
			heading = sanitizeNotificationText(heading)
			line := firstPlainLine(body, a.md.Extensions)
			if heading != "" && line != "" {
				return heading + ": " + line, ""
			}
			return firstNonEmpty(heading, line), ""
		}
		text := findFinishedMessage(th, n.runID)
		if text == "" {
			return "", ""
		}
		return sanitizeNotificationText(plainMarkdown(clipUTF8(text, maxNotifyMarkdownInput), false, a.md.Extensions)), ""

	case noticeFailed:
		msg := sanitizeNotificationText(n.lastError)
		resetAt := n.usageLimitResetAt
		if msg == "" || resetAt == "" {
			itemMsg, itemReset := findErrorDetail(th, n.runID)
			if msg == "" {
				msg = sanitizeNotificationText(itemMsg)
			}
			if resetAt == "" {
				resetAt = itemReset
			}
		}
		if n.lastErrorClass == "usage_limit" && resetAt != "" {
			if at, err := time.Parse(time.RFC3339, resetAt); err == nil {
				retry := "Retry after " + state.Clock(at.Local())
				if msg == "" {
					return retry, ""
				}
				if !strings.HasSuffix(msg, ".") && !strings.HasSuffix(msg, "!") && !strings.HasSuffix(msg, "?") {
					msg += "."
				}
				return msg + " " + retry, ""
			}
		}
		return msg, ""

	case noticeApproval:
		item := findApprovalItem(th, n.requestID)
		if item == nil {
			return "", ""
		}
		var ap struct {
			RequestKind string `json:"requestKind"`
			Prompt      string `json:"prompt"`
			Title       string `json:"title"`
			Reason      string `json:"reason"`
			AppName     string `json:"appName"`
		}
		_ = json.Unmarshal(item.Raw, &ap)
		text := firstNonEmpty(
			sanitizeNotificationText(ap.Prompt),
			sanitizeNotificationText(ap.Title),
			sanitizeNotificationText(ap.Reason),
		)
		kind := firstNonEmpty(ap.RequestKind, n.requestKind)
		if text != "" {
			if appName := sanitizeNotificationText(ap.AppName); appName != "" {
				text = appName + ": " + text
			}
			return approvalPrefix(kind) + text, kind
		}
		return approvalFallback(kind), kind

	case noticeQuestion:
		item := findQuestionOrAgentItem(th, n.requestID)
		if item == nil {
			return "", ""
		}
		switch item.Type {
		case "user_input_request":
			qs := parseQuestions(*item)
			if len(qs) == 0 {
				return "", ""
			}
			q := firstNonEmpty(sanitizeNotificationText(qs[0].Question), sanitizeNotificationText(qs[0].Header))
			if q != "" && len(qs) > 1 {
				q += fmt.Sprintf(" (+%d more)", len(qs)-1)
			}
			return q, item.Type
		case secretRequest:
			req := parseAgentRequest(*item)
			label := sanitizeNotificationText(req.Label)
			reason := sanitizeNotificationText(req.Reason)
			out := "Secret needed"
			if label != "" {
				out += ": " + label
			}
			if reason != "" {
				out += " — " + reason
			}
			return out, secretRequest
		case linkRequest:
			req := parseAgentRequest(*item)
			reason := sanitizeNotificationText(req.Reason)
			if reason != "" {
				return "Link server: " + reason, linkRequest
			}
			return "Link server", linkRequest
		}
	}
	return "", ""
}

func approvalPrefix(kind string) string {
	switch kind {
	case "command":
		return "Run command: "
	case "file-change":
		return "Edit file: "
	case "file-read":
		return "Read file: "
	case "mcp-elicitation":
		return "MCP: "
	}
	return ""
}

func approvalFallback(kind string) string {
	switch kind {
	case "command":
		return "Approve command"
	case "file-change":
		return "Approve file change"
	case "file-read":
		return "Approve file read"
	case "mcp-elicitation":
		return "Approve MCP request"
	}
	return "Needs your approval."
}

func findApprovalItem(th *state.Thread, requestID string) *state.TurnItem {
	if th == nil || requestID == "" {
		return nil
	}
	for i := len(th.TurnItems) - 1; i >= 0; i-- {
		it := &th.TurnItems[i]
		if it.Type == "approval_request" && it.RequestID == requestID {
			return it
		}
	}
	return nil
}

func findQuestionOrAgentItem(th *state.Thread, requestID string) *state.TurnItem {
	if th == nil || requestID == "" {
		return nil
	}
	for i := len(th.TurnItems) - 1; i >= 0; i-- {
		it := &th.TurnItems[i]
		switch it.Type {
		case "user_input_request":
			if it.RequestID == requestID && len(parseQuestions(*it)) > 0 {
				return it
			}
		case secretRequest, linkRequest:
			if it.ID == requestID {
				return it
			}
		}
	}
	return nil
}

func findFinishedMessage(th *state.Thread, runID string) string {
	if th == nil {
		return ""
	}
	for i := len(th.TurnItems) - 1; i >= 0; i-- {
		it := th.TurnItems[i]
		if it.Type != "assistant_message" || it.Streaming || (it.Status != "" && it.Status != "completed") {
			continue
		}
		if runID != "" && (it.RunID == nil || *it.RunID != runID) {
			continue
		}
		if strings.TrimSpace(it.Text) != "" {
			return it.Text
		}
	}
	return ""
}

func findPlanMarkdown(th *state.Thread, runID string) string {
	if th == nil {
		return ""
	}
	for i := len(th.TurnItems) - 1; i >= 0; i-- {
		it := th.TurnItems[i]
		if it.Type != "proposed_plan" || strings.TrimSpace(it.Markdown) == "" {
			continue
		}
		if runID != "" && (it.RunID == nil || *it.RunID != runID) {
			continue
		}
		return it.Markdown
	}
	for i := len(th.Plans) - 1; i >= 0; i-- {
		p := th.Plans[i]
		if strings.TrimSpace(p.Markdown) == "" {
			continue
		}
		if runID != "" && (p.RunID == nil || *p.RunID != runID) {
			continue
		}
		return p.Markdown
	}
	return ""
}

func findErrorDetail(th *state.Thread, runID string) (message, resetAt string) {
	if th == nil {
		return "", ""
	}
	for i := len(th.TurnItems) - 1; i >= 0; i-- {
		it := th.TurnItems[i]
		if it.Type != "error" {
			continue
		}
		if runID != "" && (it.RunID == nil || *it.RunID != runID) {
			continue
		}
		var errItem struct {
			Failure struct {
				Message string `json:"message"`
				ResetAt string `json:"resetAt"`
			} `json:"failure"`
		}
		_ = json.Unmarshal(it.Raw, &errItem)
		if strings.TrimSpace(errItem.Failure.Message) != "" {
			return errItem.Failure.Message, errItem.Failure.ResetAt
		}
	}
	return "", ""
}

func firstPlainLine(md string, ext parser.Extensions) string {
	for _, raw := range strings.Split(clipUTF8(md, maxNotifyMarkdownInput), "\n") {
		if s := sanitizeNotificationText(plainMarkdown(raw, false, ext)); s != "" {
			return s
		}
	}
	return ""
}

func clipUTF8(s string, maxBytes int) string {
	if len(s) <= maxBytes {
		return s
	}
	for maxBytes > 0 && !utf8.RuneStart(s[maxBytes]) {
		maxBytes--
	}
	return s[:maxBytes]
}

// sanitizeNotificationText removes invisible, bidi, and control characters
// (mirroring apps/server/src/notifications/sealedContent.ts:visibleText) and
// collapses whitespace onto one line.
func sanitizeNotificationText(text string) string {
	var b strings.Builder
	b.Grow(len(text))
	lastSpace := true
	for _, r := range text {
		switch {
		case r == '\r' || r == '\n' || r == '\t' || r == '\u2028' || r == '\u2029' || unicode.IsSpace(r):
			if !lastSpace {
				b.WriteByte(' ')
				lastSpace = true
			}
		case unicode.Is(unicode.Cf, r) || unicode.Is(unicode.Cc, r):
			// Drop invisible, bidi, and control characters.
		default:
			b.WriteRune(r)
			lastSpace = false
		}
	}
	return strings.TrimRight(b.String(), " ")
}

func truncateRunes(s string, max int) string {
	if max <= 0 {
		return ""
	}
	if utf8.RuneCountInString(s) <= max {
		return s
	}
	runes := []rune(s)
	return strings.TrimRight(string(runes[:max-1]), " ") + "…"
}
