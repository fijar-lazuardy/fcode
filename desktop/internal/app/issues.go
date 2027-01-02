package app

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// issuePanel holds the issue browser state for one project. It lists the
// project's issues (across every standalone tracker scope the project is bound
// to) and opens one for its detail, comments and events. The server's issue
// service is authoritative; this step only reads.
type issuePanel struct {
	loading        bool
	err            string
	stateIdx       *ui.Signal[int] // filter: 0 open, 1 all, 2 closed
	involvementIdx *ui.Signal[int] // filter: 0 all, 1 assigned, 2 authored
	entries        []issueListEntry
	trackers       []issueTracker
	scopes         []issueScopeRef
	loadKey        string // the filter the list was last requested for
	loadSeq        int    // numbers list requests; only the newest one's reply counts
	scroll         *ui.ScrollState

	selected      *issueListEntry
	detail        *issueDetail
	detailSeq     int // numbers detail requests; only the newest one's replies count
	detailLoading bool
	detailErr     string

	// Writes (gated on the detail's capabilities + viewerPermissions).
	commentDraft    *ui.Signal[string]
	writing         bool // a comment/setState/update is in flight for the open issue
	statePickerOpen *ui.Signal[bool]
	writeErr        string

	// Comment pagination: cursor for the next older page ("" once whole).
	commentsCursor  string
	commentsLoading bool
	commentsErr     string

	// Title/body edit mode.
	editing   bool
	editTitle *ui.Signal[string]
	editBody  *ui.Signal[string]

	// Label / assignee candidate pickers.
	candidates         *issueCandidates
	candidatesLoading  bool
	labelPickerOpen    *ui.Signal[bool]
	labelDraft         map[string]bool // label name -> selected
	assigneePickerOpen *ui.Signal[bool]
	assigneeDraft      map[string]bool // candidate id -> selected; nil until candidates are known

	// New-issue composer (list view).
	composing     bool
	newTitle      *ui.Signal[string]
	newBody       *ui.Signal[string]
	createScope   string // scope key the new issue is filed under
	creating      bool
	scopePickOpen *ui.Signal[bool]
	createErr     string
}

func newIssuePanel() *issuePanel {
	return &issuePanel{
		stateIdx:           ui.NewSignal(0),
		involvementIdx:     ui.NewSignal(0),
		scroll:             ui.NewScrollState(),
		commentDraft:       ui.NewSignal(""),
		statePickerOpen:    ui.NewSignal(false),
		editTitle:          ui.NewSignal(""),
		editBody:           ui.NewSignal(""),
		labelPickerOpen:    ui.NewSignal(false),
		assigneePickerOpen: ui.NewSignal(false),
		newTitle:           ui.NewSignal(""),
		newBody:            ui.NewSignal(""),
		scopePickOpen:      ui.NewSignal(false),
	}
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
	ProjectID      string         `json:"projectId"`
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
		ip = newIssuePanel()
		a.issuePanels[key] = ip
	}
	return ip
}

// loadIssueList fetches the project's issues for the chosen filters, replacing
// any load still running for older ones.
func (a *App) loadIssueList(e *Env, projectID string) {
	ip := a.getIssuePanel(e, projectID)
	wantState := issueStateFilters[ip.stateIdx.Peek()]
	wantInvolvement := issueInvolvementFilters[ip.involvementIdx.Peek()]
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
	ip.commentDraft.Set("")
	ip.commentsCursor = ""
	ip.commentsErr = ""
	ip.candidates = nil
	ip.candidatesLoading = false
	ip.labelPickerOpen.Set(false)
	ip.assigneePickerOpen.Set(false)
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
			if ip.detail == nil {
				ip.detailErr = friendly(err)
			} else {
				ip.writeErr = friendly(err)
			}
			return
		}
		ip.detail, ip.detailErr = &res, ""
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
		ip.commentDraft.Set("")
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
		ip.newTitle.Set("")
		ip.newBody.Set("")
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
		ip.seedAssignees()
	})
}

// seedAssignees starts the open assignee picker from the current assignees,
// once candidates are known.
func (ip *issuePanel) seedAssignees() {
	if !ip.assigneePickerOpen.Peek() || ip.assigneeDraft != nil || ip.candidates == nil || ip.detail == nil {
		return
	}
	ip.assigneeDraft = map[string]bool{}
	for _, cur := range ip.detail.Assignees {
		for _, cand := range ip.candidates.Assignees {
			if cand.Login == cur.Login || cand.ID == cur.Login {
				ip.assigneeDraft[cand.ID] = true
			}
		}
	}
}

// issueBadge is the header's issues button, which opens the panel's tab.
func (a *App) issueBadge(e *Env, projectID string, narrow func() bool) {
	if projectID == "" {
		return
	}
	a.panelTabButton(e, iconCircleDot, "Issues", panelIssues, narrow)
}

// issueTab is the panel's issues: the list, or the one opened from it.
func (a *App) issueTab(e *Env, projectID string) {
	if projectID == "" {
		emptyPage(iconCircleDot, "No project", "Issues are listed by project.", nil)
		return
	}
	ip := a.getIssuePanel(e, projectID)
	ui.Column().Style(style.Grow(1), style.Shrink(1), style.MinHeight(0), caret).Children(func() {
		// The pointer is new each time an issue is opened.
		ui.DynamicOn(live(a, func() *issueListEntry { return ip.selected }), func(entry *issueListEntry) {
			if entry != nil {
				a.issueDetailView(e, ip, projectID, entry)
			} else {
				a.issueListView(e, ip, projectID)
			}
		})
	})
}

// reloadIssueList asks again, for a filter that changed or a refresh.
func (a *App) reloadIssueList(e *Env, ip *issuePanel, projectID string) {
	ip.entries = nil
	a.loadIssueList(e, projectID)
}

// rereadIssues is the user's Refresh of the tab.
func (a *App) rereadIssues(e *Env, projectID string) {
	ip := a.getIssuePanel(e, projectID)
	if ip.selected == nil {
		a.reloadIssueList(e, ip, projectID)
		return
	}
	if ip.detailLoading {
		return
	}
	ip.detailLoading, ip.detailErr, ip.writeErr = true, "", ""
	a.refreshIssueDetail(e, projectID)
}

var issueStateNames = []string{"Open", "All", "Closed"}
var issueInvolvementNames = []string{"Everyone's", "Assigned", "Authored"}

func (a *App) issueListView(e *Env, ip *issuePanel, projectID string) {
	filterRow(func() {
		filter := func(label string, names []string, at *ui.Signal[int]) {
			dropdown(label, func() []string { return names }, at.Get, func(i int) {
				a.do(func() {
					if at.Peek() != i {
						at.Set(i)
						a.reloadIssueList(e, ip, projectID)
					}
				})()
			})
		}
		filter("State", issueStateNames, ip.stateIdx)
		filter("Involvement", issueInvolvementNames, ip.involvementIdx)
		ui.Spacer()
		why := live(a, ip.cannotCreate)
		iconButton(iconNewThread, "New issue").
			Tooltip(func() string { return firstNonEmpty(why(), "New issue") }).
			Disabled(func() bool { return why() != "" }).
			Style(style.Disabled(style.Opacity(0.4))).
			OnClick(a.do(func() {
				ip.composing = !ip.composing
				ip.createErr = ""
				if ip.composing && ip.createScope == "" && len(ip.scopes) > 0 {
					ip.createScope = ip.scopes[0].Scope
				}
			}))
	})

	ui.Show(live(a, func() bool { return ip.composing }), func() {
		ui.Column().Style(style.PaddingX(16), style.PaddingBottom(8), style.NoShrink(true)).Children(func() { a.issueComposer(e, ip, projectID) })
	})

	ui.DynamicOn(live(a, ip.listNote), func(n issueListNote) {
		switch {
		case n.failed:
			ui.Text(n.text).Style(textSmall, style.TextColor(style.Palette.Danger), style.Padding(8, 16))
		case n.text != "":
			emptyPage(iconCircleDot, n.text, n.help, nil)
		default:
			ui.Column().Style(style.Grow(1), style.Shrink(1), style.MinHeight(0), style.PaddingX(8), style.PaddingBottom(8)).Children(func() {
				ui.List(live(a, func() []issueListEntry { return ip.entries }),
					func(entry issueListEntry) string { return entry.key() },
					func(entry issueListEntry, _ ui.ListRow) { a.issueEntryRow(e, projectID, entry) }).
					Style(style.Grow(1), style.Shrink(1), style.MinHeight(0), style.Gap(listGap)).TrackScroll(ip.scroll)
			})
		}
	})
}

// cannotCreate says why no issue can be written now, "" if one can.
func (ip *issuePanel) cannotCreate() string {
	switch {
	case len(ip.scopes) > 0:
		return ""
	case ip.loading:
		return "New issue: still loading"
	case !slices.ContainsFunc(ip.trackers, func(tr issueTracker) bool { return tr.Configured }):
		return "New issue: connect an issue tracker in Settings first"
	}
	return "New issue: this project's tracker does not take new issues here"
}

// issueListNote is what the issue list says in place of issues.
type issueListNote struct {
	text   string // empty while the list shows
	help   string
	failed bool
}

func (ip *issuePanel) listNote() issueListNote {
	switch {
	case ip.err != "":
		return issueListNote{text: ip.err, failed: true}
	case ip.loading:
		return issueListNote{}
	case len(ip.trackers) == 0:
		return issueListNote{text: "No issue tracker", help: "Connect one for this project in Settings."}
	case !slices.ContainsFunc(ip.trackers, func(tr issueTracker) bool { return tr.Configured }):
		for _, tr := range ip.trackers {
			if tr.Detail != "" {
				return issueListNote{text: "Tracker not ready", help: tr.Detail}
			}
		}
		return issueListNote{text: "Tracker not reachable", help: "Refresh to try again."}
	case len(ip.entries) == 0 && ip.cannotCreate() != "":
		return issueListNote{text: "No issues", help: "Change the filters above to see others."}
	case len(ip.entries) == 0:
		return issueListNote{text: "No issues", help: "Change the filters above, or add one with New issue."}
	}
	return issueListNote{}
}

// issueEntryRow is an issue on two lines: the title, then its number and
// author. Who it is assigned to, labels and comments are in the tooltip.
func (a *App) issueEntryRow(e *Env, projectID string, entry issueListEntry) {
	muted := style.Of(style.TextColor(style.Palette.TextMuted))
	parts := []string{entry.DisplayKey}
	if author := entry.Author.label(); author != "" {
		parts = append(parts, author)
	}
	if name := entry.State.Name; entry.State.Category == "closed" || name != "" && !strings.EqualFold(name, "open") {
		parts = append(parts, firstNonEmpty(name, "Closed"))
	}

	tip := entry.Title
	var assignees, labels []string
	for i := range entry.Assignees {
		if name := entry.Assignees[i].label(); name != "" {
			assignees = append(assignees, name)
		}
	}
	for _, l := range entry.Labels {
		labels = append(labels, l.Name)
	}
	if len(assignees) > 0 {
		tip += "\nAssigned to " + strings.Join(assignees, ", ")
	}
	if len(labels) > 0 {
		tip += "\n" + strings.Join(labels, ", ")
	}
	if n := entry.CommentCount; n > 0 {
		tip += fmt.Sprintf("\n%d comment%s", n, plural(n))
	}

	panelRow(entry.Title, tip, func() { issueStateIcon(entry.State) }, entry.Title, []ui.Span{{Text: strings.Join(parts, " · "), Style: muted}}).
		OnClick(a.do(func() { a.loadIssueDetail(e, projectID, entry) }))
}

func (a *App) issueDetailView(e *Env, ip *issuePanel, projectID string, entry *issueListEntry) {
	last := &issueDetail{} // shown until a view that lost its issue goes
	detail := func() *issueDetail {
		if ip.detail != nil {
			last = ip.detail
		}
		return last
	}
	url := func() string {
		if ip.detail != nil {
			return ip.detail.URL
		}
		return entry.URL
	}
	back := a.do(func() { ip.selected, ip.detail = nil, nil })
	panelBackRow(back, func() {
		backButton("Back to list").OnClick(back)
		ui.Text("All issues").Style(textControl, style.TextColor(style.Palette.TextMuted), style.SingleLine(true), style.NoWrap(true))
		ui.Spacer()
		ui.Show(live(a, func() bool {
			d := ip.detail
			return d != nil && d.Writable && d.Capabilities.Edit && d.ViewerPermissions.Edit && !ip.editing
		}), func() {
			iconButton(iconNewThread, "Edit title and description").OnClick(a.do(func() {
				d := detail()
				ip.editing = true
				ip.editTitle.Set(d.Title)
				ip.editBody.Set(d.Body)
				ip.writeErr = ""
			}))
		})
		ui.Show(live(a, func() bool { return url() != "" }), func() {
			iconButton(iconEye, "Open in browser").OnClick(func() { ui.Current().OpenURL(url()) })
		})
	})

	const (
		loading = iota
		failed
		loaded
	)
	ui.DynamicOn(live(a, func() int {
		switch {
		case ip.detailErr != "":
			return failed
		case ip.detail == nil:
			return loading
		}
		return loaded
	}), func(phase int) {
		switch phase {
		case failed:
			ui.Text(live(a, func() string { return ip.detailErr })).Style(textSmall, style.TextColor(style.Palette.Danger), style.Padding(8, 16))
		case loading:
			ui.Row().Style(style.Gap(8), style.Align(style.Start), style.Padding(12, 16)).Children(func() {
				issueStateIcon(entry.State)
				ui.Text(entry.DisplayKey+"  "+entry.Title).Style(textControl, style.FontWeight(600), style.Grow(1), style.Shrink(1), style.MinWidth(0))
			})
		case loaded:
			ui.Column().Style(style.Grow(1), style.Shrink(1), style.MinHeight(0)).Children(func() {
				ui.ScrollView().Style(style.Grow(1), style.Shrink(1), style.MinHeight(0)).Children(func() {
					ui.Column().Style(style.Gap(16), style.Padding(16)).Children(func() { a.issueDetailBody(e, ip, projectID, detail) })
				})
				a.issueBottomBar(e, ip, projectID, detail)
			})
		}
	})
}

// issueDetailBody shows a loaded issue; detail is read in bindings only, as a
// refresh replaces it while the view, with what is typed in it, stays.
func (a *App) issueDetailBody(e *Env, ip *issuePanel, projectID string, detail func() *issueDetail) {
	author := live(a, func() string { return detail().Author.label() })
	ui.Column().Style(style.Gap(4)).Children(func() {
		ui.Text(live(a, func() string {
			if d := detail(); !ip.editing {
				return d.Title
			}
			return detail().DisplayKey
		})).Style(textSection, style.FontWeight(600), style.Grow(1), style.Shrink(1), style.MinWidth(0))
		ui.Row().Style(style.Gap(8), style.Align(style.Center), style.Wrap(true)).Children(func() {
			ui.Text(live(a, func() string {
				key := detail().DisplayKey
				if a := author(); a != "" {
					return key + " by " + a
				}
				return key
			})).Style(textSmall, style.TextColor(style.Palette.TextMuted), style.NoWrap(true))
			ui.Show(live(a, func() bool { return ip.writing }), func() { ui.Spinner() })
		})
	})

	fact := func(label string, body func()) {
		ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
			ui.Text(label).Style(textSmall, style.TextColor(style.Palette.TextMuted), style.Width(scaled(96)), style.NoShrink(true))
			ui.Row().Style(style.Gap(8), style.Align(style.Center), style.Wrap(true), style.Grow(1), style.MinWidth(0)).Children(body)
		})
	}

	canAssignees := live(a, func() bool {
		d := detail()
		return d.Writable && d.Capabilities.Assignees && d.ViewerPermissions.Assignees
	})
	assignees := live(a, func() []prActor { return detail().Assignees })
	canLabels := live(a, func() bool {
		d := detail()
		return d.Writable && d.Capabilities.Labels && d.ViewerPermissions.Labels
	})
	labels := live(a, func() []prLabel { return detail().Labels })

	ui.Column().Style(style.Gap(8)).Children(func() {
		fact("Status", func() {
			a.issueStateControl(e, ip, projectID, detail)
		})
		ui.Show(func() bool { return len(assignees()) > 0 || canAssignees() }, func() {
			fact("Assigned to", func() {
				forEach(assignees, func(as prActor) {
					ui.Text(as.label()).Style(textSmall, style.TextColor(style.Palette.Text), style.NoWrap(true))
				})
				ui.Show(func() bool { return len(assignees()) == 0 }, func() {
					ui.Text("None").Style(textSmall, style.TextColor(style.Palette.TextMuted))
				})
				ui.Show(canAssignees, func() { a.issueAssigneePicker(e, ip, projectID) })
			})
		})
		ui.Show(func() bool { return len(labels()) > 0 || canLabels() }, func() {
			fact("Labels", func() {
				forEach(labels, prLabelChip)
				ui.Show(canLabels, func() { a.issueLabelPicker(e, ip, projectID) })
			})
		})
	})

	ui.Show(live(a, func() bool { return !ip.editing }), func() {
		ui.Row().Children(func() {
			mainButton("Start thread").Tooltip("Write to an agent about this issue in a new thread").
				OnClick(a.do(func() { a.startIssueThread(e, projectID, detail()) }))
		})
	})

	body := live(a, func() string { return detail().Body })
	ui.Show(live(a, func() bool { return ip.editing }), func() { a.issueEditForm(e, ip, projectID) }, func() {
		ui.Show(func() bool { return strings.TrimSpace(body()) != "" }, func() {
			ui.Column().Style(style.Gap(8)).Children(func() {
				sectionLabel("Description")
				a.markdownView(body, &a.md, nil)
			})
		})
	})

	comments := live(a, func() []issueComment { return detail().Comments })
	ui.Show(func() bool { return len(comments()) > 0 }, func() {
		ui.Column().Style(style.Gap(8)).Children(func() {
			ui.DynamicOn(func() int { return len(comments()) }, func(n int) { sectionLabel(fmt.Sprintf("Comments (%d)", n)) })
			forEach(comments, a.issueCommentRow)
			ui.Show(live(a, func() bool { return ip.commentsCursor != "" }), func() {
				ui.Show(live(a, func() bool { return ip.commentsLoading }), func() {
					ui.Row().Style(style.Gap(8)).Children(func() {
						ui.Spinner()
						ui.Text("Loading older comments…").Style(textSmall, style.TextColor(style.Palette.TextMuted))
					})
				}, func() {
					normalButton("Load older comments").OnClick(a.do(func() { a.loadMoreComments(e, projectID) }))
				})
			})
			ui.Show(live(a, func() bool { return ip.commentsErr != "" }), func() {
				ui.Text(live(a, func() string { return ip.commentsErr })).Style(textSmall, style.TextColor(style.Palette.Danger))
			})
		})
	})

	events := live(a, func() []issueEvent { return detail().Events })
	ui.Show(func() bool { return len(events()) > 0 }, func() {
		ui.Column().Style(style.Gap(4)).Children(func() {
			sectionLabel("Activity")
			forEach(events, func(ev issueEvent) {
				ui.Text(issueEventLine(ev)).Style(textSmall, style.TextColor(style.Palette.TextMuted))
			})
		})
	})

	ui.Show(live(a, func() bool { return ip.writeErr != "" }), func() {
		ui.Text(live(a, func() string { return ip.writeErr })).Style(textSmall, style.TextColor(style.Palette.Danger))
	})
}

// issueBottomBar pins the comment box to the bottom of the issue detail view.
func (a *App) issueBottomBar(e *Env, ip *issuePanel, projectID string, detail func() *issueDetail) {
	ui.Show(live(a, func() bool {
		d := detail()
		return d.Writable && d.Capabilities.Comment && d.ViewerPermissions.Comment
	}), func() {
		writing := live(a, func() bool { return ip.writing })
		ui.Column().Style(style.Gap(8), style.Padding(12, 16), style.NoShrink(true),
			style.Background(style.Palette.Background), style.BorderWidth(1, 0, 0, 0), style.BorderColor(style.Palette.Border)).Children(func() {
			areaField(ip.commentDraft).Placeholder("Write a comment…").Lines(2, 6).Disabled(writing)
			ui.Row().Style(style.Justify(style.End)).Children(func() {
				normalButton("Comment").
					Disabled(func() bool { return writing() || strings.TrimSpace(ip.commentDraft.Get()) == "" }).
					OnClick(a.do(func() { a.addIssueComment(e, projectID, strings.TrimSpace(ip.commentDraft.Peek())) }))
			})
		})
	})
}

// forEach makes a row for each item, in order. Rows are kept by place, as what
// the server lists need not have ids of its own.
func forEach[T any](items func() []T, row func(T)) {
	type placed struct {
		at   int
		item T
	}
	ui.For(func() []placed {
		var out []placed
		for i, item := range items() {
			out = append(out, placed{i, item})
		}
		return out
	}, func(p placed) int { return p.at }, func(p placed) { row(p.item) })
}

// issueStateControl renders the current state: a picker when the viewer may
// change it, a plain badge otherwise.
func (a *App) issueStateControl(e *Env, ip *issuePanel, projectID string, detail func() *issueDetail) {
	state := live(a, func() issueState { return detail().State })
	ui.Show(live(a, func() bool {
		d := detail()
		return d.Writable && d.ViewerPermissions.SetState && len(d.States) > 0
	}), func() {
		label := func() string {
			if name := state().Name; name != "" {
				return name
			}
			return "State"
		}
		color := func() style.Color { return issueStateColor(state()) }
		anchor := chooserButton(label, ip.statePickerOpen.Get).Disabled(live(a, func() bool { return ip.writing })).
			Children(func() {
				ui.Box().Style(style.Width(scaled(8)), style.Height(scaled(8)), style.Radius(999), style.Background(color), style.NoShrink(true))
				ui.Text(label).Style(textControl, style.SingleLine(true))
				dropdownArrow()
			}).
			OnClick(func() { ip.statePickerOpen.Set(!ip.statePickerOpen.Peek()) })
		choicePanel(anchor, ip.statePickerOpen, 220, ui.Placement{Offset: 4}, "", live(a, func() []choice {
			var out []choice
			for _, st := range detail().States {
				out = append(out, choice{key: "st-" + st.Name, label: st.Name, chosen: live(a, func() bool { return detail().State.Name == st.Name }), pick: a.do(func() {
					ip.statePickerOpen.Set(false)
					if st.Name != detail().State.Name {
						a.setIssueState(e, projectID, st.Name)
					}
				})})
			}
			return out
		}))
	}, func() { ui.DynamicOn(state, issueStateBadge) })
}

// issueComposer is the new-issue form in the list view.
func (a *App) issueComposer(e *Env, ip *issuePanel, projectID string) {
	creating := live(a, func() bool { return ip.creating })
	card().Style(style.Gap(8), style.Padding(12), style.Background(style.Palette.SurfaceHover)).Children(func() {
		ui.Row().Style(style.Align(style.Center)).Children(func() {
			ui.Text("New issue").Style(style.FontWeight(600), textControl, style.Grow(1))
			ui.Show(creating, func() { ui.Spinner() })
		})
		ui.Show(live(a, func() bool { return len(ip.scopes) > 1 }), func() { a.issueScopeSelect(ip) })
		textField(ip.newTitle).Placeholder("Short summary").Label("Title").Disabled(creating).AutoFocus()
		areaField(ip.newBody).Placeholder("Describe the issue (optional)").Lines(3, 10).Disabled(creating)
		ui.Show(live(a, func() bool { return ip.createErr != "" }), func() {
			ui.Text(live(a, func() string { return ip.createErr })).Style(textSmall, style.TextColor(style.Palette.Danger))
		})
		ui.Row().Style(style.Gap(8)).Children(func() {
			ui.Spacer()
			quietButton("Cancel").Disabled(creating).OnClick(a.do(func() { ip.composing = false }))
			mainButton("Create").
				Disabled(func() bool { return creating() || strings.TrimSpace(ip.newTitle.Get()) == "" }).
				OnClick(a.do(func() {
					if scope, ok := ip.scopeByKey(ip.createScope); ok {
						a.createIssue(e, projectID, scope, strings.TrimSpace(ip.newTitle.Peek()), ip.newBody.Peek())
					}
				}))
		})
	})
}

// issueScopeSelect picks which scope a new issue is filed under.
func (a *App) issueScopeSelect(ip *issuePanel) {
	ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
		ui.Text("In").Style(textSmall, style.TextColor(style.Palette.TextMuted))
		anchor := normalButton(live(a, func() string {
			if sc, ok := ip.scopeByKey(ip.createScope); ok {
				return sc.Scope
			}
			return ip.createScope
		})).Disabled(live(a, func() bool { return ip.creating })).
			OnClick(func() { ip.scopePickOpen.Set(!ip.scopePickOpen.Peek()) })
		choicePanel(anchor, ip.scopePickOpen, 220, ui.Placement{Offset: 4}, "", live(a, func() []choice {
			var out []choice
			for _, sc := range ip.scopes {
				out = append(out, choice{key: "nsc-" + sc.Scope, label: sc.Scope, chosen: live(a, func() bool { return ip.createScope == sc.Scope }), pick: a.do(func() {
					ip.createScope = sc.Scope
					ip.scopePickOpen.Set(false)
				})})
			}
			return out
		}))
	})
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
	ui.Column().Style(style.Gap(4), style.Padding(12), style.Radius(12), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Background(style.Palette.Surface)).Children(func() {
		if author := cm.Author.label(); author != "" {
			ui.Text(author).Style(textSmall, style.FontWeight(600), style.TextColor(style.Palette.Text))
		}
		if strings.TrimSpace(cm.Body) != "" {
			a.markdownView(func() string { return cm.Body }, &a.md, nil)
		}
	})
}

// issueEditForm swaps the title and description for editable fields.
func (a *App) issueEditForm(e *Env, ip *issuePanel, projectID string) {
	writing := live(a, func() bool { return ip.writing })
	ui.Column().Style(style.Gap(8)).Children(func() {
		textField(ip.editTitle).Placeholder("Short summary").Label("Title").Disabled(writing).AutoFocus()
		areaField(ip.editBody).Placeholder("Description (markdown)").Lines(3, 12).Disabled(writing)
		ui.Row().Style(style.Gap(8)).Children(func() {
			ui.Spacer()
			quietButton("Cancel").Disabled(writing).OnClick(a.do(func() { ip.editing = false }))
			mainButton("Save").
				Disabled(func() bool { return writing() || strings.TrimSpace(ip.editTitle.Get()) == "" }).
				OnClick(a.do(func() {
					a.updateIssue(e, projectID, map[string]any{
						"title": strings.TrimSpace(ip.editTitle.Peek()),
						"body":  ip.editBody.Peek(),
					}, func() { ip.editing = false })
				}))
		})
	})
}

// issueLabelPicker toggles the issue's labels against the scope's candidates.
func (a *App) issueLabelPicker(e *Env, ip *issuePanel, projectID string) {
	anchor := normalButton("Edit labels").Disabled(live(a, func() bool { return ip.writing })).OnClick(a.do(func() {
		ip.labelPickerOpen.Set(!ip.labelPickerOpen.Peek())
		if !ip.labelPickerOpen.Peek() || ip.detail == nil {
			return
		}
		ip.labelDraft = map[string]bool{}
		for _, l := range ip.detail.Labels {
			ip.labelDraft[l.Name] = true
		}
		a.loadIssueCandidates(e, projectID)
	}))
	options := func() []issueOption {
		var out []issueOption
		if ip.candidates != nil {
			for _, l := range ip.candidates.Labels {
				out = append(out, issueOption{l.Name, l.Name})
			}
		}
		return out
	}
	a.issueCheckPicker(ip, anchor, ip.labelPickerOpen, "No labels available.", options, func() map[string]bool { return ip.labelDraft }, func() {
		a.updateIssue(e, projectID, map[string]any{"labels": selectedKeys(ip.labelDraft)}, nil)
	})
}

// issueAssigneePicker toggles the issue's assignees against the candidates.
func (a *App) issueAssigneePicker(e *Env, ip *issuePanel, projectID string) {
	anchor := normalButton("Edit").Disabled(live(a, func() bool { return ip.writing })).OnClick(a.do(func() {
		ip.assigneePickerOpen.Set(!ip.assigneePickerOpen.Peek())
		if ip.assigneePickerOpen.Peek() {
			ip.assigneeDraft = nil
			ip.seedAssignees()
			a.loadIssueCandidates(e, projectID)
		}
	}))
	options := func() []issueOption {
		var out []issueOption
		if ip.candidates != nil {
			for _, cand := range ip.candidates.Assignees {
				out = append(out, issueOption{cand.ID, cand.label()})
			}
		}
		return out
	}
	a.issueCheckPicker(ip, anchor, ip.assigneePickerOpen, "No assignable people.", options, func() map[string]bool { return ip.assigneeDraft }, func() {
		a.updateIssue(e, projectID, map[string]any{"assignees": selectedKeys(ip.assigneeDraft)}, nil)
	})
}

// issueOption is a candidate of a label or assignee picker.
type issueOption struct{ id, label string }

// issueCheckPicker is the popover both pickers share: the candidates to toggle
// in the draft, and Apply.
func (a *App) issueCheckPicker(ip *issuePanel, anchor ui.Element, open *ui.Signal[bool], none string, options func() []issueOption, draft func() map[string]bool, apply func()) {
	const (
		loading = iota
		empty
		ready
	)
	framedPopover(anchor, open, 260, style.Of(style.Padding(4), style.Gap(listGap)), ui.Placement{Offset: 4}, func() {
		ui.DynamicOn(live(a, func() int {
			switch {
			case ip.candidatesLoading && ip.candidates == nil:
				return loading
			case len(options()) == 0:
				return empty
			}
			return ready
		}), func(phase int) {
			switch phase {
			case loading:
				ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
					ui.Spinner()
					ui.Text("Loading…").Style(textSmall, style.TextColor(style.Palette.TextMuted))
				})
			case empty:
				ui.Text(none).Style(textSmall, style.TextColor(style.Palette.TextMuted))
			case ready:
				query := searchWhenMany(func() int { return len(options()) }, nil)
				ui.ScrollView().Style(style.MaxHeight(260)).Children(func() {
					forEach(live(a, func() []issueOption {
						return slices.DeleteFunc(slices.Clone(options()), func(o issueOption) bool { return !matches(query.Get(), o.label) })
					}), func(o issueOption) {
						issueCheckRow(o.label, live(a, func() bool { return draft()[o.id] })).
							OnClick(a.do(func() { draft()[o.id] = !draft()[o.id] }))
					})
				})
				ui.Row().Children(func() {
					ui.Spacer()
					mainButton("Apply").Disabled(live(a, func() bool { return ip.writing })).OnClick(a.do(func() {
						open.Set(false)
						apply()
					}))
				})
			}
		})
	})
}

// issueCheckRow is a row with a check at its right when selected.
func issueCheckRow(label string, selected func() bool) ui.Element {
	return listRow(label, selected).Children(func() {
		ui.Text(label).Style(textControl, style.Grow(1), style.SingleLine(true))
		checkMark(selected)
	})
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

func issueStateColor(s issueState) style.Color {
	if s.Category == "closed" {
		return style.Palette.Accent
	}
	return style.Palette.Success
}

func issueStateIcon(s issueState) ui.Element {
	return ui.Icon(iconCircleDot).Style(iconSize(16), style.TextColor(issueStateColor(s)), style.NoShrink(true))
}

func issueStateBadge(s issueState) {
	color := issueStateColor(s)
	label := s.Name
	switch {
	case label != "":
	case s.Category != "":
		label = strings.ToUpper(s.Category[:1]) + s.Category[1:]
	default:
		label = "Unknown"
	}
	ui.Row().Style(style.Gap(8), style.Align(style.Center), style.NoShrink(true)).Children(func() {
		ui.Box().Style(style.Width(scaled(8)), style.Height(scaled(8)), style.Radius(999), style.Background(color), style.NoShrink(true))
		ui.Text(label).Style(textSmall, style.TextColor(style.Palette.TextMuted), style.NoWrap(true))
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
