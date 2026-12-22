package app

import (
	"context"
	"encoding/json"
	"sort"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

// issuePanel holds the issue browser state for one project. It lists the
// project's issues (across every standalone tracker scope the project is bound
// to) and opens one for its detail, comments and events. The server's issue
// service is authoritative; this step only reads.
type issuePanel struct {
	open           bool
	loading        bool
	err            string
	stateIdx       int // segmented: 0 open, 1 all, 2 closed
	involvementIdx int // segmented: 0 all, 1 assigned, 2 authored
	entries        []issueListEntry
	trackers       []issueTracker
	scopes         []issueScopeRef
	loadKey        string // the filter the list was last requested for
	loadSeq        int    // numbers list requests; only the newest one's reply counts

	selected      *issueListEntry
	detail        *issueDetail
	detailSeq     int // numbers detail requests; only the newest one's replies count
	detailLoading bool
	detailErr     string

	// Writes (gated on the detail's capabilities + viewerPermissions).
	commentDraft    string
	writing         bool // a comment/setState/update is in flight for the open issue
	statePickerOpen bool
	writeErr        string

	// Comment pagination: cursor for the next older page ("" once whole).
	commentsCursor  string
	commentsLoading bool
	commentsErr     string

	// Title/body edit mode.
	editing   bool
	editTitle string
	editBody  string

	// Label / assignee candidate pickers.
	candidates         *issueCandidates
	candidatesLoading  bool
	labelPickerOpen    bool
	labelDraft         map[string]bool // label name -> selected
	assigneePickerOpen bool
	assigneeDraft      map[string]bool // candidate id -> selected

	// New-issue composer (list view).
	composing     bool
	newTitle      string
	newBody       string
	createScope   string // scope key the new issue is filed under
	creating      bool
	scopePickOpen bool
	createErr     string
}

type issueState struct {
	Category    string `json:"category"` // "open" | "closed"
	Name        string `json:"name"`
	CloseReason string `json:"closeReason"`
}

type issueTracker struct {
	Tracker    string `json:"tracker"`
	Host       string `json:"host"`
	Configured bool   `json:"configured"`
	Detail     string `json:"detail"`
}

type issueListEntry struct {
	Tracker      string     `json:"tracker"`
	Host         string     `json:"host"`
	Scope        string     `json:"scope"`
	Key          string     `json:"key"`
	DisplayKey   string     `json:"displayKey"`
	Title        string     `json:"title"`
	URL          string     `json:"url"`
	Author       *prActor   `json:"author"`
	State        issueState `json:"state"`
	Assignees    []prActor  `json:"assignees"`
	Labels       []prLabel  `json:"labels"`
	CommentCount int        `json:"commentCount"`
	ProjectID    string     `json:"projectId"`
	ProjectTitle string     `json:"projectTitle"`
}

type issueScopeRef struct {
	ProjectID string `json:"projectId"`
	Tracker   string `json:"tracker"`
	Host      string `json:"host"`
	Scope     string `json:"scope"`
}

type issueListResult struct {
	Trackers []issueTracker   `json:"trackers"`
	Entries  []issueListEntry `json:"entries"`
	Errors   []struct {
		ProjectTitle string `json:"projectTitle"`
		Message      string `json:"message"`
	} `json:"errors"`
	Scopes []issueScopeRef `json:"scopes"`
}

type issueCapabilities struct {
	Create    bool `json:"create"`
	Edit      bool `json:"edit"`
	Comment   bool `json:"comment"`
	Labels    bool `json:"labels"`
	Assignees bool `json:"assignees"`
}

type issueViewerPermissions struct {
	SetState  bool `json:"setState"`
	Comment   bool `json:"comment"`
	Edit      bool `json:"edit"`
	Labels    bool `json:"labels"`
	Assignees bool `json:"assignees"`
}

type issueLabelCandidate struct {
	Name  string  `json:"name"`
	Color *string `json:"color"`
}

type issueAssigneeCandidate struct {
	Login string  `json:"login"`
	Name  *string `json:"name"`
	ID    string  `json:"id"`
}

func (ac issueAssigneeCandidate) label() string {
	if ac.Name != nil && *ac.Name != "" {
		return *ac.Name
	}
	return ac.Login
}

type issueCandidates struct {
	Labels    []issueLabelCandidate    `json:"labels"`
	Assignees []issueAssigneeCandidate `json:"assignees"`
	Truncated bool                     `json:"truncated"`
}

type issueComment struct {
	ID        string   `json:"id"`
	Author    *prActor `json:"author"`
	Body      string   `json:"body"`
	CreatedAt string   `json:"createdAt"`
	URL       *string  `json:"url"`
}

type issueCommentsPage struct {
	Comments   []issueComment `json:"comments"`
	NextCursor *string        `json:"nextCursor"`
}

type issueEvent struct {
	ID     string   `json:"id"`
	Kind   string   `json:"kind"`
	Actor  *prActor `json:"actor"`
	Detail *string  `json:"detail"`
}

type issueDetail struct {
	Tracker        string         `json:"tracker"`
	Host           string         `json:"host"`
	Scope          string         `json:"scope"`
	Key            string         `json:"key"`
	DisplayKey     string         `json:"displayKey"`
	Title          string         `json:"title"`
	URL            string         `json:"url"`
	Author         *prActor       `json:"author"`
	State          issueState     `json:"state"`
	Assignees      []prActor      `json:"assignees"`
	Labels         []prLabel      `json:"labels"`
	States         []issueState   `json:"states"`
	Body           string         `json:"body"`
	Comments       []issueComment `json:"comments"`
	CommentsCursor *string        `json:"commentsCursor"`
	Events         []issueEvent   `json:"events"`

	Writable          bool                   `json:"writable"`
	Capabilities      issueCapabilities      `json:"capabilities"`
	ViewerPermissions issueViewerPermissions `json:"viewerPermissions"`
}

var issueStateFilters = []string{"open", "all", "closed"}
var issueInvolvementFilters = []string{"all", "assigned", "authored"}

func (a *App) issuePanelKey(e *Env, projectID string) string {
	return e.ID() + "/" + projectID + "/issues"
}

func (a *App) getIssuePanel(e *Env, projectID string) *issuePanel {
	key := a.issuePanelKey(e, projectID)
	if a.issuePanels == nil {
		a.issuePanels = map[string]*issuePanel{}
	}
	ip := a.issuePanels[key]
	if ip == nil {
		ip = &issuePanel{}
		a.issuePanels[key] = ip
	}
	return ip
}

// loadIssueList fetches the project's issues for the chosen filters, replacing
// any load still running for older ones. Never takes e.mu, so the view may call
// it while holding it.
func (a *App) loadIssueList(e *Env, projectID string) {
	ip := a.getIssuePanel(e, projectID)
	wantState := issueStateFilters[ip.stateIdx]
	wantInvolvement := issueInvolvementFilters[ip.involvementIdx]
	wantKey := wantState + "/" + wantInvolvement
	if ip.loadKey == wantKey && (ip.loading || ip.entries != nil) {
		return
	}
	ip.loadKey = wantKey
	ip.loadSeq++
	seq := ip.loadSeq
	ip.loading = true
	ip.err = ""
	later(a, func(ctx context.Context) (issueListResult, error) {
		var res issueListResult
		raw, err := e.backend.Call(ctx, "issues.list", map[string]any{
			"state":       wantState,
			"involvement": wantInvolvement,
			"projectId":   projectID,
			"limit":       100,
		})
		if err == nil {
			err = json.Unmarshal(raw, &res)
		}
		return res, err
	}, func(res issueListResult, err error) {
		if seq != ip.loadSeq {
			return
		}
		ip.loading = false
		if err != nil {
			ip.err = friendly(err)
			return
		}
		ip.entries = res.Entries
		ip.trackers = res.Trackers
		ip.scopes = res.Scopes
		if len(res.Errors) > 0 && len(res.Entries) == 0 {
			ip.err = res.Errors[0].Message
		}
	})
}

// loadIssueDetail opens one issue's detail view.
func (a *App) loadIssueDetail(e *Env, projectID string, entry issueListEntry) {
	ip := a.getIssuePanel(e, projectID)
	ip.selected = &entry
	ip.detail = nil
	ip.detailErr = ""
	ip.detailLoading = true
	ip.editing = false
	ip.writeErr = ""
	ip.commentDraft = ""
	ip.commentsCursor = ""
	ip.commentsErr = ""
	ip.candidates = nil
	ip.candidatesLoading = false
	ip.labelPickerOpen = false
	ip.assigneePickerOpen = false
	a.refreshIssueDetail(e, projectID)
}

// key identifies the issue a reply belongs to; "" when none is open.
func (entry *issueListEntry) key() string {
	if entry == nil {
		return ""
	}
	return strings.Join([]string{entry.Tracker, entry.Host, entry.Scope, entry.Key}, "/")
}

// cursorOf flattens a nullable wire cursor to "" (whole) or its value.
func cursorOf(c *string) string {
	if c == nil {
		return ""
	}
	return *c
}

// issueRef builds the wire identity of the open issue from its selected entry.
func issueRef(entry *issueListEntry) map[string]any {
	ref := map[string]any{
		"projectId": entry.ProjectID,
		"tracker":   entry.Tracker,
		"scope":     entry.Scope,
		"key":       entry.Key,
	}
	if entry.Host != "" {
		ref["host"] = entry.Host
	}
	return ref
}

// refreshIssueDetail fetches the open issue, keeping the view and replacing any
// fetch still running for it, its older comments, or an issue opened before.
func (a *App) refreshIssueDetail(e *Env, projectID string) {
	ip := a.getIssuePanel(e, projectID)
	if ip.selected == nil {
		return
	}
	ip.detailSeq++
	seq := ip.detailSeq
	ip.commentsLoading = false
	ref := issueRef(ip.selected)
	later(a, func(ctx context.Context) (issueDetail, error) {
		var res issueDetail
		raw, err := e.backend.Call(ctx, "issues.detail", ref)
		if err == nil {
			err = json.Unmarshal(raw, &res)
		}
		return res, err
	}, func(res issueDetail, err error) {
		if seq != ip.detailSeq {
			return
		}
		ip.detailLoading = false
		if err != nil {
			ip.detailErr = friendly(err)
			return
		}
		ip.detail = &res
		ip.commentsCursor = cursorOf(res.CommentsCursor)
		ip.commentsErr = ""
	})
}

// loadMoreComments fetches the next older page of comments and appends it.
func (a *App) loadMoreComments(e *Env, projectID string) {
	ip := a.getIssuePanel(e, projectID)
	if ip.selected == nil || ip.commentsLoading || ip.commentsCursor == "" {
		return
	}
	ip.commentsLoading = true
	ip.commentsErr = ""
	seq := ip.detailSeq
	payload := issueRef(ip.selected)
	payload["cursor"] = ip.commentsCursor
	later(a, func(ctx context.Context) (issueCommentsPage, error) {
		var res issueCommentsPage
		raw, err := e.backend.Call(ctx, "issues.comments", payload)
		if err == nil {
			err = json.Unmarshal(raw, &res)
		}
		return res, err
	}, func(res issueCommentsPage, err error) {
		if seq != ip.detailSeq {
			return
		}
		ip.commentsLoading = false
		if err != nil {
			ip.commentsErr = friendly(err)
			return
		}
		if ip.detail != nil {
			ip.detail.Comments = append(ip.detail.Comments, res.Comments...)
		}
		ip.commentsCursor = cursorOf(res.NextCursor)
	})
}

// addIssueComment posts a comment on the open issue, then refreshes it.
func (a *App) addIssueComment(e *Env, projectID, body string) {
	ip := a.getIssuePanel(e, projectID)
	if ip.selected == nil || ip.writing {
		return
	}
	ip.writing = true
	ip.writeErr = ""
	key := ip.selected.key()
	payload := issueRef(ip.selected)
	payload["body"] = body
	later(a, func(ctx context.Context) (struct{}, error) {
		_, err := e.backend.Call(ctx, "issues.comment", payload)
		return struct{}{}, err
	}, func(_ struct{}, err error) {
		ip.writing = false
		if ip.selected.key() != key {
			return
		}
		if err != nil {
			ip.writeErr = friendly(err)
			return
		}
		ip.commentDraft = ""
		a.refreshIssueDetail(e, projectID)
	})
}

// setIssueState moves the open issue to the named state, then refreshes it.
func (a *App) setIssueState(e *Env, projectID, state string) {
	ip := a.getIssuePanel(e, projectID)
	if ip.selected == nil || ip.writing {
		return
	}
	ip.writing = true
	ip.writeErr = ""
	key := ip.selected.key()
	payload := issueRef(ip.selected)
	payload["state"] = state
	later(a, func(ctx context.Context) (struct{}, error) {
		_, err := e.backend.Call(ctx, "issues.setState", payload)
		return struct{}{}, err
	}, func(_ struct{}, err error) {
		ip.writing = false
		if ip.selected.key() != key {
			return
		}
		if err != nil {
			ip.writeErr = friendly(err)
			return
		}
		a.refreshIssueDetail(e, projectID)
	})
}

// createIssue files a new issue in the chosen scope, then reloads the list.
func (a *App) createIssue(e *Env, projectID string, scope issueScopeRef, title, body string) {
	ip := a.getIssuePanel(e, projectID)
	if ip.creating {
		return
	}
	ip.creating = true
	ip.createErr = ""
	payload := map[string]any{
		"projectId": scope.ProjectID,
		"tracker":   scope.Tracker,
		"scope":     scope.Scope,
		"title":     title,
		"body":      body,
		"labels":    []string{},
		"assignees": []string{},
	}
	if scope.Host != "" {
		payload["host"] = scope.Host
	}
	later(a, func(ctx context.Context) (struct{}, error) {
		_, err := e.backend.Call(ctx, "issues.create", payload)
		return struct{}{}, err
	}, func(_ struct{}, err error) {
		ip.creating = false
		if err != nil {
			ip.createErr = friendly(err)
			return
		}
		ip.composing = false
		ip.newTitle = ""
		ip.newBody = ""
		ip.entries = nil
		ip.loadKey = "" // a list already loading may predate the new issue
		a.loadIssueList(e, projectID)
	})
}

// updateIssue rewrites the given fields on the open issue (title/body/labels/
// assignees), runs onDone on success, then refreshes the issue.
func (a *App) updateIssue(e *Env, projectID string, fields map[string]any, onDone func()) {
	ip := a.getIssuePanel(e, projectID)
	if ip.selected == nil || ip.writing {
		return
	}
	ip.writing = true
	ip.writeErr = ""
	key := ip.selected.key()
	payload := issueRef(ip.selected)
	for k, v := range fields {
		payload[k] = v
	}
	later(a, func(ctx context.Context) (struct{}, error) {
		_, err := e.backend.Call(ctx, "issues.update", payload)
		return struct{}{}, err
	}, func(_ struct{}, err error) {
		ip.writing = false
		if ip.selected.key() != key {
			return
		}
		if err != nil {
			ip.writeErr = friendly(err)
			return
		}
		if onDone != nil {
			onDone()
		}
		a.refreshIssueDetail(e, projectID)
	})
}

// loadIssueCandidates reads the open issue's scope labels and assignable people
// the first time a picker opens.
func (a *App) loadIssueCandidates(e *Env, projectID string) {
	ip := a.getIssuePanel(e, projectID)
	if ip.selected == nil || ip.candidatesLoading || ip.candidates != nil {
		return
	}
	ip.candidatesLoading = true
	entry := ip.selected
	key := entry.key()
	ref := map[string]any{
		"projectId": entry.ProjectID,
		"tracker":   entry.Tracker,
		"scope":     entry.Scope,
	}
	if entry.Host != "" {
		ref["host"] = entry.Host
	}
	later(a, func(ctx context.Context) (issueCandidates, error) {
		var res issueCandidates
		raw, err := e.backend.Call(ctx, "issues.candidates", ref)
		if err == nil {
			err = json.Unmarshal(raw, &res)
		}
		return res, err
	}, func(res issueCandidates, err error) {
		if ip.selected.key() != key {
			return
		}
		ip.candidatesLoading = false
		if err != nil {
			ip.writeErr = friendly(err)
			return
		}
		ip.candidates = &res
	})
}

// issueBadge renders the issues button in the thread header and its popover.
func (a *App) issueBadge(e *Env, projectID string) {
	// PORT: issueBadge waits for its port to MyGo 1.0.
}

func (a *App) issuePopover(e *Env, ip *issuePanel, projectID string, anchor ui.Element) {
	// PORT: issuePopover waits for its port to MyGo 1.0.
}

func (a *App) issueListView(e *Env, ip *issuePanel, projectID string) {
	// PORT: issueListView waits for its port to MyGo 1.0.
}

func (a *App) issueEntryRow(e *Env, ip *issuePanel, projectID string, entry issueListEntry) {
	// PORT: issueEntryRow waits for its port to MyGo 1.0.
}

func (a *App) issueDetailView(e *Env, ip *issuePanel, projectID string) {
	// PORT: issueDetailView waits for its port to MyGo 1.0.
}

// issueStateControl renders the current state: a picker when the viewer may
// change it, a plain badge otherwise.
func (a *App) issueStateControl(e *Env, ip *issuePanel, projectID string, d *issueDetail) {
	// PORT: issueStateControl waits for its port to MyGo 1.0.
}

// issueComposer is the new-issue form in the list view.
func (a *App) issueComposer(e *Env, ip *issuePanel, projectID string) {
	// PORT: issueComposer waits for its port to MyGo 1.0.
}

// issueScopeSelect picks which scope a new issue is filed under.
func (a *App) issueScopeSelect(e *Env, ip *issuePanel) {
	// PORT: issueScopeSelect waits for its port to MyGo 1.0.
}

func (ip *issuePanel) scopeByKey(key string) (issueScopeRef, bool) {
	for i := range ip.scopes {
		if ip.scopes[i].Scope == key {
			return ip.scopes[i], true
		}
	}
	if len(ip.scopes) > 0 {
		return ip.scopes[0], true
	}
	return issueScopeRef{}, false
}

func (a *App) issueCommentRow(cm issueComment) {
	ui.Column().Key("cmt-"+cm.ID).Style(style.Gap(3), style.Padding(8, 10), style.Radius(8), style.Background(style.Palette.SurfaceHover)).Children(func() {
		if author := cm.Author.label(); author != "" {
			ui.Text(author).Style(style.FontSize(11), style.FontWeight(600), style.TextColor(style.Palette.Text))
		}
		if strings.TrimSpace(cm.Body) != "" {
			markdown.View(cm.Body, &a.md)
		}
	})
}

// issueEditForm swaps the title and description for editable fields.
func (a *App) issueEditForm(e *Env, ip *issuePanel, projectID string) {
	// PORT: issueEditForm waits for its port to MyGo 1.0.
}

// issueLabelPicker toggles the issue's labels against the scope's candidates.
func (a *App) issueLabelPicker(e *Env, ip *issuePanel, projectID string, d *issueDetail) {
	// PORT: issueLabelPicker waits for its port to MyGo 1.0.
}

// issueAssigneePicker toggles the issue's assignees against the candidates.
func (a *App) issueAssigneePicker(e *Env, ip *issuePanel, projectID string, d *issueDetail) {
	// PORT: issueAssigneePicker waits for its port to MyGo 1.0.
}

// issueCheckRow is a menu row with a leading check when selected.
func issueCheckRow(key, label string, selected bool) ui.Element {
	// PORT: issueCheckRow waits for its port to MyGo 1.0.
	return ui.Box()
}

// selectedKeys returns the keys whose value is true, sorted for stable payloads.
func selectedKeys(m map[string]bool) []string {
	out := []string{}
	for k, v := range m {
		if v {
			out = append(out, k)
		}
	}
	sort.Strings(out)
	return out
}

// --- small rendering helpers -------------------------------------------------

func issueStateIcon(s issueState) {
	color := style.Palette.Success
	if s.Category == "closed" {
		color = style.Palette.Accent
	}
	ui.Icon(iconCircleDot).Style(style.FontSize(14), style.TextColor(color))
}

func issueStateBadge(s issueState) {
	color := style.Palette.Success
	if s.Category == "closed" {
		color = style.Palette.Accent
	}
	label := s.Name
	if label == "" {
		label = strings.ToUpper(s.Category[:1]) + s.Category[1:]
	}
	ui.Row().Style(style.Padding(2, 8), style.Radius(999), style.Background(tintOf(color))).Children(func() {
		ui.Text(label).Style(style.FontSize(10), style.FontWeight(600), style.TextColor(color))
	})
}

func issueEventLine(ev issueEvent) string {
	who := ev.Actor.label()
	if who == "" {
		who = "Someone"
	}
	detail := ""
	if ev.Detail != nil {
		detail = *ev.Detail
	}
	switch ev.Kind {
	case "closed":
		return who + " closed this"
	case "reopened":
		return who + " reopened this"
	case "state-changed":
		if detail != "" {
			return who + " changed status to " + detail
		}
		return who + " changed the status"
	case "assigned":
		return who + " assigned " + detail
	case "unassigned":
		return who + " unassigned " + detail
	case "renamed":
		if detail != "" {
			return who + " renamed this to " + detail
		}
		return who + " renamed this"
	case "labeled":
		return who + " added label " + detail
	case "unlabeled":
		return who + " removed label " + detail
	case "referenced":
		return who + " referenced this"
	}
	return who + " updated this"
}
