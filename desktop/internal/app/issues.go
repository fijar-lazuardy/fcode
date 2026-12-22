package app

import (
	"context"
	"encoding/json"
	"fmt"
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
	if projectID == "" {
		return
	}

	ip := a.getIssuePanel(e, projectID)

	b := ui.ButtonBase().Label("Issues").Tooltip("Issues").Style(style.Padding(5), style.Radius(6))
	// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
	if ip.open {
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		b.Background(style.Palette.SurfacePressed)
	} else if b.Hovered() {
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		b.Background(style.Palette.SurfaceHover)
	}
	b.Children(func() {
		ui.Icon(iconCircleDot).Style(style.FontSize(15), style.TextColor(style.Palette.TextMuted))
	})
	// TODO(mygo 1.0): this handler changes ip.open, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
	b.OnClick(func() {
		ip.open = !ip.open
		if ip.open {
			a.loadIssueList(e, projectID)
		}
	})
	a.issuePopover(e, ip, projectID, b)
}

func (a *App) issuePopover(e *Env, ip *issuePanel, projectID string, anchor ui.Element) {
	// TODO(mygo 1.0): ui.PopoverBase takes a signal in 1.0, not a pointer: keep ip.open in a *ui.Signal and pass it
	p := ui.PopoverBase(anchor, &ip.open, func(panel ui.Element) {
		// TODO(mygo 1.0): .MaxWidth is an attribute now: put s.MaxWidth(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Width is an attribute now: put s.Width(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Margin is an attribute now: put s.Margin(…) in the element's Style, given a signal or a function of the state
		panel.Margin(6, 0, 0, 0).Width(fitWindow(540)).MaxWidth(720)
		// TODO(mygo 1.0): card no longer takes a context: give the key to the element it makes with .Key
		card().Style(style.Gap(10), style.Padding(12, 14)).Children(func() {
			if ip.selected != nil {
				a.issueDetailView(e, ip, projectID)
			} else {
				a.issueListView(e, ip, projectID)
			}
		})
	}).Key("issue-panel")

	if p.Dismissed() {
		ip.open = false
	}
}

func (a *App) issueListView(e *Env, ip *issuePanel, projectID string) {
	ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
		ui.Icon(iconCircleDot).Style(style.FontSize(14), style.TextColor(style.Palette.TextMuted))
		ui.Text("Issues").Style(style.FontWeight(600), style.FontSize(13))
		ui.Spacer()
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if ip.loading {
			ui.Spinner()
		}
		if len(ip.scopes) > 0 {
			// TODO(mygo 1.0): this handler changes ip.composing, ip.createErr, ip.createScope, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
			iconButton(iconNewThread, "New issue").OnClick(func() {
				ip.composing = !ip.composing
				ip.createErr = ""
				if ip.composing && ip.createScope == "" {
					ip.createScope = ip.scopes[0].Scope
				}
			})
		}
		// TODO(mygo 1.0): this handler changes ip.entries, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
		iconButton(iconRefresh, "Refresh").OnClick(func() {
			ip.entries = nil
			a.loadIssueList(e, projectID)
		})
		// TODO(mygo 1.0): this handler changes ip.open, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
		iconButton(iconX, "Close").OnClick(func() {
			ip.open = false
		})
	})

	if ip.composing {
		a.issueComposer(e, ip, projectID)
	}

	ui.Row().Style(style.Gap(8), style.Align(style.Center), style.Wrap(true)).Children(func() {
		// TODO(mygo 1.0): segmented no longer takes a context: give the key to the element it makes with .Key
		// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
		if segmented(&ip.stateIdx, "Open", "All", "Closed").Label("State").Changed() {
			ip.entries = nil
			a.loadIssueList(e, projectID)
		}
		// TODO(mygo 1.0): segmented no longer takes a context: give the key to the element it makes with .Key
		// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
		if segmented(&ip.involvementIdx, "All", "Assigned", "Authored").Label("Involvement").Changed() {
			ip.entries = nil
			a.loadIssueList(e, projectID)
		}
	})

	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if ip.err != "" {
		ui.Text(ip.err).Style(style.FontSize(12), style.TextColor(style.Palette.Danger))
		return
	}

	configured := false
	for _, tr := range ip.trackers {
		if tr.Configured {
			configured = true
		}
	}
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if !ip.loading && len(ip.trackers) == 0 {
		ui.Text("No issue tracker is connected for this project. Connect one in Settings.").
			Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
		return
	}
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if !ip.loading && !configured {
		detail := "The connected tracker is not reachable right now."
		for _, tr := range ip.trackers {
			if tr.Detail != "" {
				detail = tr.Detail
				break
			}
		}
		ui.Text(detail).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
		return
	}
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if !ip.loading && len(ip.entries) == 0 {
		ui.Text("No issues.").Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
		return
	}

	list := a.listState("issue-list-" + projectID)
	list.FollowEnd = false
	ui.List(list, len(ip.entries), func(i int) {
		a.issueEntryRow(e, ip, projectID, ip.entries[i])
	}).Key("issue-entries").
		Style(style.MaxHeight(420), style.Gap(2))
}

func (a *App) issueEntryRow(e *Env, ip *issuePanel, projectID string, entry issueListEntry) {
	b := ui.ButtonBase().Key("issue-"+entry.Tracker+"-"+entry.Key).Label(entry.Title).
		Style(style.Padding(8, 10), style.Radius(8), style.Gap(8), style.Align(style.Start), style.Justify(style.Start))
	// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
	if b.Hovered() {
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		b.Background(style.Palette.SurfaceHover)
	}
	b.Children(func() {
		issueStateIcon(entry.State)
		ui.Column().Style(style.Gap(3), style.Grow(1)).Children(func() {
			ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
				ui.Text(entry.DisplayKey).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
				ui.Text(entry.Title).Style(style.FontSize(12), style.FontWeight(500), style.Grow(1), style.SingleLine(true))
			})
			ui.Row().Style(style.Gap(8), style.Align(style.Center), style.Wrap(true)).Children(func() {
				if author := entry.Author.label(); author != "" {
					// TODO(mygo 1.0): .TextColor(pal().subtle) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text(author).Style(style.FontSize(10), style.TextColor(pal().subtle), style.NoWrap(true))
				}
				for i := range entry.Assignees {
					if name := entry.Assignees[i].label(); name != "" {
						// TODO(mygo 1.0): .TextColor(pal().subtle) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Text("→ "+name).Style(style.FontSize(10), style.TextColor(pal().subtle), style.NoWrap(true))
					}
				}
				if entry.CommentCount > 0 {
					ui.Row().Style(style.Gap(3), style.Align(style.Center)).Children(func() {
						ui.Icon(iconMessageCircle).Style(style.FontSize(10), style.TextColor(style.Palette.TextMuted))
						ui.Textf("%d", entry.CommentCount).Style(style.FontSize(10), style.TextColor(style.Palette.TextMuted))
					})
				}
				for _, l := range entry.Labels {
					prLabelChip(l)
				}
			})
		})
	})
	b.OnClick(func() {
		a.loadIssueDetail(e, projectID, entry)
	})
}

func (a *App) issueDetailView(e *Env, ip *issuePanel, projectID string) {
	c := ui.Current()
	entry := ip.selected

	ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
		back := ui.ButtonBase().Label("Back to list").Tooltip("Back").Style(style.Padding(4, 8), style.Radius(6), style.Gap(4), style.Align(style.Center))
		// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
		if back.Hovered() {
			// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
			back.Background(style.Palette.SurfaceHover)
		}
		back.Children(func() {
			// TODO(mygo 1.0): transforms are attributes in 1.0 (s.X, s.Y, s.Scale, s.Rotate…, or s.Pose(s.Transform{…})), animated with ui.Animate(…); ui.Transforms([]s.Transform{…}) composes them in the order given, as the calls did
			ui.Icon(iconChevron).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted)).Rotate(90)
			ui.Text("Back").Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
		})
		// TODO(mygo 1.0): this handler changes ip.selected, ip.detail, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
		back.OnClick(func() {
			ip.selected = nil
			ip.detail = nil
		})
		ui.Spacer()
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if ip.detailLoading {
			ui.Spinner()
		}
		if d := ip.detail; d != nil && d.Writable && d.Capabilities.Edit && d.ViewerPermissions.Edit && !ip.editing {
			// TODO(mygo 1.0): this handler changes ip.editing, ip.editTitle, ip.editBody, ip.writeErr, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
			iconButton(iconNewThread, "Edit title and description").OnClick(func() {
				ip.editing = true
				ip.editTitle = d.Title
				ip.editBody = d.Body
				ip.writeErr = ""
			})
		}
		url := entry.URL
		if ip.detail != nil {
			url = ip.detail.URL
		}
		if url != "" {
			// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … }) (left as it is: the if has an init, an else, or leaves the function)
			if openBtn := iconButton(iconEye, "Open in browser"); openBtn.Clicked() {
				c.OpenURL(url)
			}
		}
		// TODO(mygo 1.0): this handler changes ip.open, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
		iconButton(iconX, "Close").OnClick(func() {
			ip.open = false
		})
	})

	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if ip.detailErr != "" {
		ui.Text(ip.detailErr).Style(style.FontSize(12), style.TextColor(style.Palette.Danger))
		return
	}
	d := ip.detail
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if d == nil {
		ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
			issueStateIcon(entry.State)
			ui.Text(entry.DisplayKey+"  "+entry.Title).Style(style.FontSize(13), style.FontWeight(600))
		})
		return
	}

	ui.ScrollView().Style(style.MaxHeight(440)).Children(func() {
		ui.Column().Style(style.Gap(10), style.Padding(0, 2)).Children(func() {
			ui.Row().Style(style.Gap(6), style.Align(style.Start)).Children(func() {
				issueStateIcon(d.State)
				heading := d.DisplayKey
				if !ip.editing {
					heading += "  " + d.Title
				}
				ui.Text(heading).Style(style.FontSize(14), style.FontWeight(600), style.Grow(1))
			})

			ui.Row().Style(style.Gap(10), style.Align(style.Center), style.Wrap(true)).Children(func() {
				a.issueStateControl(e, ip, projectID, d)
				// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				if author := d.Author.label(); author != "" {
					ui.Text("by "+author).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted), style.NoWrap(true))
				}
				// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				if ip.writing {
					ui.Spinner()
				}
			})

			canAssignees := d.Writable && d.Capabilities.Assignees && d.ViewerPermissions.Assignees
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if len(d.Assignees) > 0 || canAssignees {
				ui.Row().Style(style.Gap(8), style.Align(style.Center), style.Wrap(true)).Children(func() {
					sectionLabel("Assignees")
					for i := range d.Assignees {
						ui.Text(d.Assignees[i].label()).Style(style.FontSize(11), style.TextColor(style.Palette.Text), style.NoWrap(true))
					}
					if len(d.Assignees) == 0 {
						ui.Text("none").Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
					}
					if canAssignees {
						a.issueAssigneePicker(e, ip, projectID, d)
					}
				})
			}

			canLabels := d.Writable && d.Capabilities.Labels && d.ViewerPermissions.Labels
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if len(d.Labels) > 0 || canLabels {
				ui.Row().Style(style.Gap(6), style.Align(style.Center), style.Wrap(true)).Children(func() {
					for _, l := range d.Labels {
						prLabelChip(l)
					}
					if canLabels {
						a.issueLabelPicker(e, ip, projectID, d)
					}
				})
			}

			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if ip.editing {
				a.issueEditForm(e, ip, projectID)
			} else if strings.TrimSpace(d.Body) != "" {
				ui.Column().Style(style.Gap(4)).Children(func() {
					sectionLabel("Description")
					ui.Column().Style(style.Padding(8, 10), style.Radius(8), style.Background(style.Palette.SurfaceHover)).Children(func() {
						markdown.View(d.Body, &a.md)
					})
				})
			}

			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if len(d.Comments) > 0 {
				ui.Column().Style(style.Gap(6)).Children(func() {
					sectionLabel(fmt.Sprintf("Comments (%d)", len(d.Comments)))
					for i := range d.Comments {
						a.issueCommentRow(d.Comments[i])
					}
					if ip.commentsCursor != "" {
						// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … })
						if ip.commentsLoading {
							ui.Row().Style(style.Gap(6)).Children(func() {
								ui.Spinner()
								ui.Text("Loading older comments…").Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
							})
						} else if ui.Button("Load older comments").Clicked() {
							a.loadMoreComments(e, projectID)
						}
					}
					if ip.commentsErr != "" {
						ui.Text(ip.commentsErr).Style(style.FontSize(11), style.TextColor(style.Palette.Danger))
					}
				})
			}

			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if len(d.Events) > 0 {
				ui.Column().Style(style.Gap(3)).Children(func() {
					sectionLabel("Activity")
					for _, ev := range d.Events {
						ui.Text(issueEventLine(ev)).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
					}
				})
			}

			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if ip.writeErr != "" {
				ui.Text(ip.writeErr).Style(style.FontSize(12), style.TextColor(style.Palette.Danger))
			}

			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if d.Writable && d.Capabilities.Comment && d.ViewerPermissions.Comment {
				ui.Column().Style(style.Gap(6)).Children(func() {
					sectionLabel("Add a comment")
					// TODO(mygo 1.0): ui.TextAreaBase takes a signal in 1.0, not a pointer: keep ip.commentDraft in a *ui.Signal and pass it
					ui.TextAreaBase(&ip.commentDraft).
						Placeholder("Write a comment…").Lines(2, 8).Key("issue-comment-" + d.Key).
						Disabled(ip.writing)
					ui.Row().Children(func() {
						ui.Spacer()
						ui.PrimaryButton("Comment").
							Disabled(ip.writing || strings.TrimSpace(ip.commentDraft) == "").OnClick(func() {
							a.addIssueComment(e, projectID, strings.TrimSpace(ip.commentDraft))
						})
					})
				})
			}
		})
	})
}

// issueStateControl renders the current state: a picker when the viewer may
// change it, a plain badge otherwise.
func (a *App) issueStateControl(e *Env, ip *issuePanel, projectID string, d *issueDetail) {
	if !d.Writable || !d.ViewerPermissions.SetState || len(d.States) == 0 {
		issueStateBadge(d.State)
		return
	}

	color := style.Palette.Success
	if d.State.Category == "closed" {
		color = style.Palette.Accent
	}
	label := d.State.Name
	if label == "" {
		label = "State"
	}
	anchor := ui.ButtonBase().Key("issue-state-btn").Label(label).Style(style.Padding(2, 8), style.Radius(999), style.Background(tintOf(color)), style.Gap(4), style.Align(style.Center)).Disabled(ip.writing)
	anchor.Children(func() {
		ui.Text(label).Style(style.FontSize(10), style.FontWeight(600), style.TextColor(color))
		ui.Icon(iconChevron).Style(style.FontSize(9), style.TextColor(color))
	})
	// TODO(mygo 1.0): this handler changes ip.statePickerOpen, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
	anchor.OnClick(func() {
		ip.statePickerOpen = !ip.statePickerOpen
	})
	// TODO(mygo 1.0): ui.PopoverBase takes a signal in 1.0, not a pointer: keep ip.statePickerOpen in a *ui.Signal and pass it
	ui.PopoverBase(anchor, &ip.statePickerOpen, func(panel ui.Element) {
		// TODO(mygo 1.0): .Width is an attribute now: put s.Width(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Margin is an attribute now: put s.Margin(…) in the element's Style, given a signal or a function of the state
		panel.Margin(4, 0, 0, 0).Width(220)
		// TODO(mygo 1.0): card no longer takes a context: give the key to the element it makes with .Key
		card().Style(style.Gap(2), style.Padding(6)).Children(func() {
			for i := range d.States {
				st := d.States[i]
				textMenuRow("st-"+st.Name, st.Name).OnClick(func() {
					ip.statePickerOpen = false
					if st.Name != d.State.Name {
						a.setIssueState(e, projectID, st.Name)
					}
				})
			}
		})
	}).Key("issue-state-pop")

}

// issueComposer is the new-issue form in the list view.
func (a *App) issueComposer(e *Env, ip *issuePanel, projectID string) {
	// TODO(mygo 1.0): card no longer takes a context: give the key to the element it makes with .Key
	card().Style(style.Gap(8), style.Padding(10, 12), style.Background(style.Palette.SurfaceHover)).Children(func() {
		ui.Row().Style(style.Align(style.Center)).Children(func() {
			ui.Text("New issue").Style(style.FontWeight(600), style.FontSize(12), style.Grow(1))
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if ip.creating {
				ui.Spinner()
			}
		})
		if len(ip.scopes) > 1 {
			a.issueScopeSelect(e, ip)
		}
		// TODO(mygo 1.0): ui.TextInput takes a signal in 1.0, not a pointer: keep ip.newTitle in a *ui.Signal and pass it
		ui.TextInput(&ip.newTitle).
			Placeholder("Short summary").Key("issue-new-title").Label("Title").
			Disabled(ip.creating).AutoFocus()
		// TODO(mygo 1.0): ui.TextAreaBase takes a signal in 1.0, not a pointer: keep ip.newBody in a *ui.Signal and pass it
		ui.TextAreaBase(&ip.newBody).
			Placeholder("Describe the issue (optional)").Lines(3, 10).Key("issue-new-body").
			Disabled(ip.creating)
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if ip.createErr != "" {
			ui.Text(ip.createErr).Style(style.FontSize(12), style.TextColor(style.Palette.Danger))
		}
		ui.Row().Style(style.Gap(8)).Children(func() {
			ui.Spacer()
			// TODO(mygo 1.0): this handler changes ip.composing, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
			ui.Button("Cancel").Disabled(ip.creating).OnClick(func() {
				ip.composing = false
			})
			ui.PrimaryButton("Create").
				Disabled(ip.creating || strings.TrimSpace(ip.newTitle) == "").OnClick(func() {
				if scope, ok := ip.scopeByKey(ip.createScope); ok {
					a.createIssue(e, projectID, scope, strings.TrimSpace(ip.newTitle), ip.newBody)
				}
			})
		})
	})
}

// issueScopeSelect picks which scope a new issue is filed under.
func (a *App) issueScopeSelect(e *Env, ip *issuePanel) {
	ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
		ui.Text("In").Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
		label := ip.createScope
		if sc, ok := ip.scopeByKey(ip.createScope); ok {
			label = sc.Scope
		}
		anchor := ui.Button(label).Disabled(ip.creating)
		// TODO(mygo 1.0): this handler changes ip.scopePickOpen, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
		anchor.OnClick(func() {
			ip.scopePickOpen = !ip.scopePickOpen
		})
		// TODO(mygo 1.0): ui.PopoverBase takes a signal in 1.0, not a pointer: keep ip.scopePickOpen in a *ui.Signal and pass it
		ui.PopoverBase(anchor, &ip.scopePickOpen, func(panel ui.Element) {
			// TODO(mygo 1.0): .Width is an attribute now: put s.Width(…) in the element's Style, given a signal or a function of the state
			// TODO(mygo 1.0): .Margin is an attribute now: put s.Margin(…) in the element's Style, given a signal or a function of the state
			panel.Margin(4, 0, 0, 0).Width(220)
			// TODO(mygo 1.0): card no longer takes a context: give the key to the element it makes with .Key
			card().Style(style.Gap(2), style.Padding(6)).Children(func() {
				for i := range ip.scopes {
					sc := ip.scopes[i]
					// TODO(mygo 1.0): this handler changes ip.createScope, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
					textMenuRow("nsc-"+sc.Scope, sc.Scope).OnClick(func() {
						ip.createScope = sc.Scope
						ip.scopePickOpen = false
					})
				}
			})
		}).Key("issue-new-scope")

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
	ui.Column().Style(style.Gap(6)).Children(func() {
		// TODO(mygo 1.0): ui.TextInput takes a signal in 1.0, not a pointer: keep ip.editTitle in a *ui.Signal and pass it
		ui.TextInput(&ip.editTitle).
			Placeholder("Short summary").Key("issue-edit-title").Label("Title").
			Disabled(ip.writing).AutoFocus()
		// TODO(mygo 1.0): ui.TextAreaBase takes a signal in 1.0, not a pointer: keep ip.editBody in a *ui.Signal and pass it
		ui.TextAreaBase(&ip.editBody).
			Placeholder("Description (markdown)").Lines(3, 12).Key("issue-edit-body").
			Disabled(ip.writing)
		ui.Row().Style(style.Gap(8)).Children(func() {
			ui.Spacer()
			// TODO(mygo 1.0): this handler changes ip.editing, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
			ui.Button("Cancel").Disabled(ip.writing).OnClick(func() {
				ip.editing = false
			})
			ui.PrimaryButton("Save").
				Disabled(ip.writing || strings.TrimSpace(ip.editTitle) == "").OnClick(func() {
				a.updateIssue(e, projectID, map[string]any{
					"title": strings.TrimSpace(ip.editTitle),
					"body":  ip.editBody,
				}, func() { ip.editing = false })
			})
		})
	})
}

// issueLabelPicker toggles the issue's labels against the scope's candidates.
func (a *App) issueLabelPicker(e *Env, ip *issuePanel, projectID string, d *issueDetail) {
	anchor := ui.Button("Edit labels").Key("issue-labels-edit").Disabled(ip.writing)
	// TODO(mygo 1.0): this handler changes ip.labelPickerOpen, ip.labelDraft, ip.labelDraft[l.Name], which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
	anchor.OnClick(func() {
		ip.labelPickerOpen = !ip.labelPickerOpen
		if ip.labelPickerOpen {
			ip.labelDraft = map[string]bool{}
			for _, l := range d.Labels {
				ip.labelDraft[l.Name] = true
			}
			a.loadIssueCandidates(e, projectID)
		}
	})
	// TODO(mygo 1.0): ui.PopoverBase takes a signal in 1.0, not a pointer: keep ip.labelPickerOpen in a *ui.Signal and pass it
	ui.PopoverBase(anchor, &ip.labelPickerOpen, func(panel ui.Element) {
		// TODO(mygo 1.0): .Width is an attribute now: put s.Width(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Margin is an attribute now: put s.Margin(…) in the element's Style, given a signal or a function of the state
		panel.Margin(4, 0, 0, 0).Width(260)
		// TODO(mygo 1.0): card no longer takes a context: give the key to the element it makes with .Key
		card().Style(style.Gap(4), style.Padding(8)).Children(func() {
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if ip.candidatesLoading && ip.candidates == nil {
				ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
					ui.Spinner()
					ui.Text("Loading…").Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
				})
				return
			}
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if ip.candidates == nil || len(ip.candidates.Labels) == 0 {
				ui.Text("No labels available.").Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
				return
			}
			sc := ui.ScrollView()
			// TODO(mygo 1.0): .MaxHeight is an attribute now: put s.MaxHeight(…) in the element's Style, given a signal or a function of the state
			sc.MaxHeight(260)
			sc.Children(func() {
				for i := range ip.candidates.Labels {
					name := ip.candidates.Labels[i].Name
					// TODO(mygo 1.0): this handler changes ip.labelDraft[name], which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
					issueCheckRow("lb-"+name, name, ip.labelDraft[name]).OnClick(func() {
						ip.labelDraft[name] = !ip.labelDraft[name]
					})
				}
			})
			ui.Row().Children(func() {
				ui.Spacer()
				ui.PrimaryButton("Apply").Disabled(ip.writing).OnClick(func() {
					ip.labelPickerOpen = false
					a.updateIssue(e, projectID, map[string]any{"labels": selectedKeys(ip.labelDraft)}, nil)
				})
			})
		})
	}).Key("issue-labels-pop")

}

// issueAssigneePicker toggles the issue's assignees against the candidates.
func (a *App) issueAssigneePicker(e *Env, ip *issuePanel, projectID string, d *issueDetail) {
	anchor := ui.Button("Edit").Key("issue-assignees-edit").Disabled(ip.writing)
	// TODO(mygo 1.0): this handler changes ip.assigneePickerOpen, ip.assigneeDraft, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
	anchor.OnClick(func() {
		ip.assigneePickerOpen = !ip.assigneePickerOpen
		if ip.assigneePickerOpen {
			ip.assigneeDraft = nil // unseeded; seeded once candidates load
			a.loadIssueCandidates(e, projectID)
		}
	})
	// Seed the draft from the current assignees the first time candidates are known.
	if ip.assigneePickerOpen && ip.assigneeDraft == nil && ip.candidates != nil {
		ip.assigneeDraft = map[string]bool{}
		for _, cur := range d.Assignees {
			for _, cand := range ip.candidates.Assignees {
				if cand.Login == cur.Login || cand.ID == cur.Login {
					ip.assigneeDraft[cand.ID] = true
				}
			}
		}
	}
	// TODO(mygo 1.0): ui.PopoverBase takes a signal in 1.0, not a pointer: keep ip.assigneePickerOpen in a *ui.Signal and pass it
	ui.PopoverBase(anchor, &ip.assigneePickerOpen, func(panel ui.Element) {
		// TODO(mygo 1.0): .Width is an attribute now: put s.Width(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Margin is an attribute now: put s.Margin(…) in the element's Style, given a signal or a function of the state
		panel.Margin(4, 0, 0, 0).Width(260)
		// TODO(mygo 1.0): card no longer takes a context: give the key to the element it makes with .Key
		card().Style(style.Gap(4), style.Padding(8)).Children(func() {
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if ip.candidatesLoading && ip.candidates == nil {
				ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
					ui.Spinner()
					ui.Text("Loading…").Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
				})
				return
			}
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if ip.candidates == nil || len(ip.candidates.Assignees) == 0 {
				ui.Text("No assignable people.").Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
				return
			}
			sc := ui.ScrollView()
			// TODO(mygo 1.0): .MaxHeight is an attribute now: put s.MaxHeight(…) in the element's Style, given a signal or a function of the state
			sc.MaxHeight(260)
			sc.Children(func() {
				for i := range ip.candidates.Assignees {
					cand := ip.candidates.Assignees[i]
					// TODO(mygo 1.0): this handler changes ip.assigneeDraft[cand.ID], which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
					issueCheckRow("as-"+cand.ID, cand.label(), ip.assigneeDraft[cand.ID]).OnClick(func() {
						ip.assigneeDraft[cand.ID] = !ip.assigneeDraft[cand.ID]
					})
				}
			})
			ui.Row().Children(func() {
				ui.Spacer()
				ui.PrimaryButton("Apply").Disabled(ip.writing).OnClick(func() {
					ip.assigneePickerOpen = false
					a.updateIssue(e, projectID, map[string]any{"assignees": selectedKeys(ip.assigneeDraft)}, nil)
				})
			})
		})
	}).Key("issue-assignees-pop")

}

// issueCheckRow is a menu row with a leading check when selected.
func issueCheckRow(key, label string, selected bool) ui.Element {
	b := ui.ButtonBase().Key(key).Label(label).Style(style.Padding(6, 8), style.Radius(6), style.Gap(8), style.Align(style.Center), style.Justify(style.Start))
	// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
	if b.Hovered() {
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		b.Background(style.Palette.SurfaceHover)
	}
	b.Children(func() {
		if selected {
			ui.Icon(iconCheck).Style(style.FontSize(13), style.TextColor(style.Palette.Accent))
		} else {
			ui.Box().Style(style.Width(13))
		}
		ui.Text(label).Style(style.FontSize(12), style.Grow(1), style.SingleLine(true))
	})
	return b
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
