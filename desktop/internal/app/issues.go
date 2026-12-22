package app

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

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
func (a *App) issueBadge(c *ui.Context, e *Env, projectID string) {
	if projectID == "" {
		return
	}
	t := c.Theme()
	ip := a.getIssuePanel(e, projectID)

	b := ui.ButtonBase(c).Label("Issues").Tooltip("Issues").Padding(5).Radius(6)
	if ip.open {
		b.Background(t.SurfacePressed)
	} else if b.Hovered() {
		b.Background(t.SurfaceHover)
	}
	b.Children(func() {
		ui.Icon(c, iconCircleDot).FontSize(15).TextColor(t.TextMuted)
	})
	if b.Clicked() {
		ip.open = !ip.open
		if ip.open {
			a.loadIssueList(e, projectID)
		}
	}
	a.issuePopover(c, e, ip, projectID, b)
}

func (a *App) issuePopover(c *ui.Context, e *Env, ip *issuePanel, projectID string, anchor ui.Element) {
	p := ui.PopoverBase(c.Key("issue-panel"), anchor, &ip.open, func(panel ui.Element) {
		panel.Margin(6, 0, 0, 0).Width(fitWindow(c, 540)).MaxWidth(720)
		card(c.Key("issue-panel-card")).Gap(10).Padding(12, 14).Children(func() {
			if ip.selected != nil {
				a.issueDetailView(c, e, ip, projectID)
			} else {
				a.issueListView(c, e, ip, projectID)
			}
		})
	})
	if p.Dismissed() {
		ip.open = false
	}
}

func (a *App) issueListView(c *ui.Context, e *Env, ip *issuePanel, projectID string) {
	t := c.Theme()
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Icon(c, iconCircleDot).FontSize(14).TextColor(t.TextMuted)
		ui.Text(c, "Issues").FontWeight(600).FontSize(13)
		ui.Spacer(c)
		if ip.loading {
			ui.Spinner(c)
		}
		if len(ip.scopes) > 0 {
			if iconButton(c, iconNewThread, "New issue").Clicked() {
				ip.composing = !ip.composing
				ip.createErr = ""
				if ip.composing && ip.createScope == "" {
					ip.createScope = ip.scopes[0].Scope
				}
			}
		}
		if iconButton(c, iconRefresh, "Refresh").Clicked() {
			ip.entries = nil
			a.loadIssueList(e, projectID)
		}
		if iconButton(c, iconX, "Close").Clicked() {
			ip.open = false
		}
	})

	if ip.composing {
		a.issueComposer(c, e, ip, projectID)
	}

	ui.Row(c).Gap(8).AlignItems(ui.Center).Wrap().Children(func() {
		if segmented(c.Key("issue-state"), &ip.stateIdx, "Open", "All", "Closed").Label("State").Changed() {
			ip.entries = nil
			a.loadIssueList(e, projectID)
		}
		if segmented(c.Key("issue-involvement"), &ip.involvementIdx, "All", "Assigned", "Authored").Label("Involvement").Changed() {
			ip.entries = nil
			a.loadIssueList(e, projectID)
		}
	})

	if ip.err != "" {
		ui.Text(c, ip.err).Wrap().FontSize(12).TextColor(t.Danger)
		return
	}

	configured := false
	for _, tr := range ip.trackers {
		if tr.Configured {
			configured = true
		}
	}
	if !ip.loading && len(ip.trackers) == 0 {
		ui.Text(c, "No issue tracker is connected for this project. Connect one in Settings.").
			Wrap().FontSize(12).TextColor(t.TextMuted)
		return
	}
	if !ip.loading && !configured {
		detail := "The connected tracker is not reachable right now."
		for _, tr := range ip.trackers {
			if tr.Detail != "" {
				detail = tr.Detail
				break
			}
		}
		ui.Text(c, detail).Wrap().FontSize(12).TextColor(t.TextMuted)
		return
	}
	if !ip.loading && len(ip.entries) == 0 {
		ui.Text(c, "No issues.").FontSize(12).TextColor(t.TextMuted)
		return
	}

	list := a.listState("issue-list-" + projectID)
	list.FollowEnd = false
	ui.List(c.Key("issue-entries"), list, len(ip.entries), func(i int) {
		a.issueEntryRow(c, e, ip, projectID, ip.entries[i])
	}).MaxHeight(420).Gap(2)
}

func (a *App) issueEntryRow(c *ui.Context, e *Env, ip *issuePanel, projectID string, entry issueListEntry) {
	t := c.Theme()
	b := ui.ButtonBase(c.Key("issue-"+entry.Tracker+"-"+entry.Key)).Label(entry.Title).
		Padding(8, 10).Radius(8).Gap(8).AlignItems(ui.Start).Justify(ui.Start)
	if b.Hovered() {
		b.Background(t.SurfaceHover)
	}
	b.Children(func() {
		issueStateIcon(c, entry.State)
		ui.Column(c).Gap(3).Grow(1).Children(func() {
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				ui.Text(c, entry.DisplayKey).FontSize(11).TextColor(t.TextMuted)
				ui.Text(c, entry.Title).FontSize(12).FontWeight(500).Grow(1).SingleLine()
			})
			ui.Row(c).Gap(8).AlignItems(ui.Center).Wrap().Children(func() {
				if author := entry.Author.label(); author != "" {
					ui.Text(c, author).FontSize(10).TextColor(pal(c).subtle).NoWrap()
				}
				for i := range entry.Assignees {
					if name := entry.Assignees[i].label(); name != "" {
						ui.Text(c, "→ "+name).FontSize(10).TextColor(pal(c).subtle).NoWrap()
					}
				}
				if entry.CommentCount > 0 {
					ui.Row(c).Gap(3).AlignItems(ui.Center).Children(func() {
						ui.Icon(c, iconMessageCircle).FontSize(10).TextColor(t.TextMuted)
						ui.Text(c, fmt.Sprintf("%d", entry.CommentCount)).FontSize(10).TextColor(t.TextMuted)
					})
				}
				for _, l := range entry.Labels {
					prLabelChip(c, l)
				}
			})
		})
	})
	if b.Clicked() {
		a.loadIssueDetail(e, projectID, entry)
	}
}

func (a *App) issueDetailView(c *ui.Context, e *Env, ip *issuePanel, projectID string) {
	t := c.Theme()
	entry := ip.selected

	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		back := ui.ButtonBase(c).Label("Back to list").Tooltip("Back").Padding(4, 8).Radius(6).Gap(4).AlignItems(ui.Center)
		if back.Hovered() {
			back.Background(t.SurfaceHover)
		}
		back.Children(func() {
			ui.Icon(c, iconChevron).FontSize(12).TextColor(t.TextMuted).Rotate(90)
			ui.Text(c, "Back").FontSize(12).TextColor(t.TextMuted)
		})
		if back.Clicked() {
			ip.selected = nil
			ip.detail = nil
		}
		ui.Spacer(c)
		if ip.detailLoading {
			ui.Spinner(c)
		}
		if d := ip.detail; d != nil && d.Writable && d.Capabilities.Edit && d.ViewerPermissions.Edit && !ip.editing {
			if iconButton(c, iconNewThread, "Edit title and description").Clicked() {
				ip.editing = true
				ip.editTitle = d.Title
				ip.editBody = d.Body
				ip.writeErr = ""
			}
		}
		url := entry.URL
		if ip.detail != nil {
			url = ip.detail.URL
		}
		if url != "" {
			if openBtn := iconButton(c, iconEye, "Open in browser"); openBtn.Clicked() {
				c.OpenURL(url)
			}
		}
		if iconButton(c, iconX, "Close").Clicked() {
			ip.open = false
		}
	})

	if ip.detailErr != "" {
		ui.Text(c, ip.detailErr).Wrap().FontSize(12).TextColor(t.Danger)
		return
	}
	d := ip.detail
	if d == nil {
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			issueStateIcon(c, entry.State)
			ui.Text(c, entry.DisplayKey+"  "+entry.Title).FontSize(13).FontWeight(600).Wrap()
		})
		return
	}

	ui.Scroll(c).MaxHeight(440).Children(func() {
		ui.Column(c).Gap(10).Padding(0, 2).Children(func() {
			ui.Row(c).Gap(6).AlignItems(ui.Start).Children(func() {
				issueStateIcon(c, d.State)
				heading := d.DisplayKey
				if !ip.editing {
					heading += "  " + d.Title
				}
				ui.Text(c, heading).FontSize(14).FontWeight(600).Wrap().Grow(1)
			})

			ui.Row(c).Gap(10).AlignItems(ui.Center).Wrap().Children(func() {
				a.issueStateControl(c, e, ip, projectID, d)
				if author := d.Author.label(); author != "" {
					ui.Text(c, "by "+author).FontSize(11).TextColor(t.TextMuted).NoWrap()
				}
				if ip.writing {
					ui.Spinner(c)
				}
			})

			canAssignees := d.Writable && d.Capabilities.Assignees && d.ViewerPermissions.Assignees
			if len(d.Assignees) > 0 || canAssignees {
				ui.Row(c).Gap(8).AlignItems(ui.Center).Wrap().Children(func() {
					sectionLabel(c, "Assignees")
					for i := range d.Assignees {
						ui.Text(c, d.Assignees[i].label()).FontSize(11).TextColor(t.Text).NoWrap()
					}
					if len(d.Assignees) == 0 {
						ui.Text(c, "none").FontSize(11).TextColor(t.TextMuted)
					}
					if canAssignees {
						a.issueAssigneePicker(c, e, ip, projectID, d)
					}
				})
			}

			canLabels := d.Writable && d.Capabilities.Labels && d.ViewerPermissions.Labels
			if len(d.Labels) > 0 || canLabels {
				ui.Row(c).Gap(6).AlignItems(ui.Center).Wrap().Children(func() {
					for _, l := range d.Labels {
						prLabelChip(c, l)
					}
					if canLabels {
						a.issueLabelPicker(c, e, ip, projectID, d)
					}
				})
			}

			if ip.editing {
				a.issueEditForm(c, e, ip, projectID)
			} else if strings.TrimSpace(d.Body) != "" {
				ui.Column(c).Gap(4).Children(func() {
					sectionLabel(c, "Description")
					ui.Column(c).Padding(8, 10).Radius(8).Background(t.SurfaceHover).Children(func() {
						markdown.View(c, d.Body, &a.md)
					})
				})
			}

			if len(d.Comments) > 0 {
				ui.Column(c).Gap(6).Children(func() {
					sectionLabel(c, fmt.Sprintf("Comments (%d)", len(d.Comments)))
					for i := range d.Comments {
						a.issueCommentRow(c, d.Comments[i])
					}
					if ip.commentsCursor != "" {
						if ip.commentsLoading {
							ui.Row(c).Gap(6).Children(func() {
								ui.Spinner(c)
								ui.Text(c, "Loading older comments…").FontSize(11).TextColor(t.TextMuted)
							})
						} else if ui.Button(c, "Load older comments").Clicked() {
							a.loadMoreComments(e, projectID)
						}
					}
					if ip.commentsErr != "" {
						ui.Text(c, ip.commentsErr).Wrap().FontSize(11).TextColor(t.Danger)
					}
				})
			}

			if len(d.Events) > 0 {
				ui.Column(c).Gap(3).Children(func() {
					sectionLabel(c, "Activity")
					for _, ev := range d.Events {
						ui.Text(c, issueEventLine(ev)).FontSize(11).TextColor(t.TextMuted).Wrap()
					}
				})
			}

			if ip.writeErr != "" {
				ui.Text(c, ip.writeErr).Wrap().FontSize(12).TextColor(t.Danger)
			}

			if d.Writable && d.Capabilities.Comment && d.ViewerPermissions.Comment {
				ui.Column(c).Gap(6).Children(func() {
					sectionLabel(c, "Add a comment")
					ui.TextAreaBase(c.Key("issue-comment-"+d.Key), &ip.commentDraft).
						Placeholder("Write a comment…").Lines(2, 8).Disabled(ip.writing)
					ui.Row(c).Children(func() {
						ui.Spacer(c)
						if ui.PrimaryButton(c, "Comment").
							Disabled(ip.writing || strings.TrimSpace(ip.commentDraft) == "").Clicked() {
							a.addIssueComment(e, projectID, strings.TrimSpace(ip.commentDraft))
						}
					})
				})
			}
		})
	})
}

// issueStateControl renders the current state: a picker when the viewer may
// change it, a plain badge otherwise.
func (a *App) issueStateControl(c *ui.Context, e *Env, ip *issuePanel, projectID string, d *issueDetail) {
	if !d.Writable || !d.ViewerPermissions.SetState || len(d.States) == 0 {
		issueStateBadge(c, d.State)
		return
	}
	t := c.Theme()
	color := t.Success
	if d.State.Category == "closed" {
		color = t.Accent
	}
	label := d.State.Name
	if label == "" {
		label = "State"
	}
	anchor := ui.ButtonBase(c.Key("issue-state-btn")).Label(label).Padding(2, 8).Radius(999).
		Background(tintOf(color)).Gap(4).AlignItems(ui.Center).Disabled(ip.writing)
	anchor.Children(func() {
		ui.Text(c, label).FontSize(10).FontWeight(600).TextColor(color)
		ui.Icon(c, iconChevron).FontSize(9).TextColor(color)
	})
	if anchor.Clicked() {
		ip.statePickerOpen = !ip.statePickerOpen
	}
	ui.PopoverBase(c.Key("issue-state-pop"), anchor, &ip.statePickerOpen, func(panel ui.Element) {
		panel.Margin(4, 0, 0, 0).Width(220)
		card(c.Key("issue-state-card")).Gap(2).Padding(6).Children(func() {
			for i := range d.States {
				st := d.States[i]
				if textMenuRow(c, "st-"+st.Name, st.Name).Clicked() {
					ip.statePickerOpen = false
					if st.Name != d.State.Name {
						a.setIssueState(e, projectID, st.Name)
					}
				}
			}
		})
	})
}

// issueComposer is the new-issue form in the list view.
func (a *App) issueComposer(c *ui.Context, e *Env, ip *issuePanel, projectID string) {
	t := c.Theme()
	card(c.Key("issue-composer")).Gap(8).Padding(10, 12).Background(t.SurfaceHover).Children(func() {
		ui.Row(c).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "New issue").FontWeight(600).FontSize(12).Grow(1)
			if ip.creating {
				ui.Spinner(c)
			}
		})
		if len(ip.scopes) > 1 {
			a.issueScopeSelect(c, e, ip)
		}
		ui.TextInput(c.Key("issue-new-title"), &ip.newTitle).Label("Title").
			Placeholder("Short summary").Disabled(ip.creating).AutoFocus()
		ui.TextAreaBase(c.Key("issue-new-body"), &ip.newBody).
			Placeholder("Describe the issue (optional)").Lines(3, 10).Disabled(ip.creating)
		if ip.createErr != "" {
			ui.Text(c, ip.createErr).Wrap().FontSize(12).TextColor(t.Danger)
		}
		ui.Row(c).Gap(8).Children(func() {
			ui.Spacer(c)
			if ui.Button(c, "Cancel").Disabled(ip.creating).Clicked() {
				ip.composing = false
			}
			if ui.PrimaryButton(c, "Create").
				Disabled(ip.creating || strings.TrimSpace(ip.newTitle) == "").Clicked() {
				if scope, ok := ip.scopeByKey(ip.createScope); ok {
					a.createIssue(e, projectID, scope, strings.TrimSpace(ip.newTitle), ip.newBody)
				}
			}
		})
	})
}

// issueScopeSelect picks which scope a new issue is filed under.
func (a *App) issueScopeSelect(c *ui.Context, e *Env, ip *issuePanel) {
	t := c.Theme()
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Text(c, "In").FontSize(12).TextColor(t.TextMuted)
		label := ip.createScope
		if sc, ok := ip.scopeByKey(ip.createScope); ok {
			label = sc.Scope
		}
		anchor := ui.Button(c, label).Disabled(ip.creating)
		if anchor.Clicked() {
			ip.scopePickOpen = !ip.scopePickOpen
		}
		ui.PopoverBase(c.Key("issue-new-scope"), anchor, &ip.scopePickOpen, func(panel ui.Element) {
			panel.Margin(4, 0, 0, 0).Width(220)
			card(c.Key("issue-new-scope-card")).Gap(2).Padding(6).Children(func() {
				for i := range ip.scopes {
					sc := ip.scopes[i]
					if textMenuRow(c, "nsc-"+sc.Scope, sc.Scope).Clicked() {
						ip.createScope = sc.Scope
						ip.scopePickOpen = false
					}
				}
			})
		})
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

func (a *App) issueCommentRow(c *ui.Context, cm issueComment) {
	t := c.Theme()
	ui.Column(c.Key("cmt-"+cm.ID)).Gap(3).Padding(8, 10).Radius(8).Background(t.SurfaceHover).Children(func() {
		if author := cm.Author.label(); author != "" {
			ui.Text(c, author).FontSize(11).FontWeight(600).TextColor(t.Text)
		}
		if strings.TrimSpace(cm.Body) != "" {
			markdown.View(c, cm.Body, &a.md)
		}
	})
}

// issueEditForm swaps the title and description for editable fields.
func (a *App) issueEditForm(c *ui.Context, e *Env, ip *issuePanel, projectID string) {
	ui.Column(c).Gap(6).Children(func() {
		ui.TextInput(c.Key("issue-edit-title"), &ip.editTitle).Label("Title").
			Placeholder("Short summary").Disabled(ip.writing).AutoFocus()
		ui.TextAreaBase(c.Key("issue-edit-body"), &ip.editBody).
			Placeholder("Description (markdown)").Lines(3, 12).Disabled(ip.writing)
		ui.Row(c).Gap(8).Children(func() {
			ui.Spacer(c)
			if ui.Button(c, "Cancel").Disabled(ip.writing).Clicked() {
				ip.editing = false
			}
			if ui.PrimaryButton(c, "Save").
				Disabled(ip.writing || strings.TrimSpace(ip.editTitle) == "").Clicked() {
				a.updateIssue(e, projectID, map[string]any{
					"title": strings.TrimSpace(ip.editTitle),
					"body":  ip.editBody,
				}, func() { ip.editing = false })
			}
		})
	})
}

// issueLabelPicker toggles the issue's labels against the scope's candidates.
func (a *App) issueLabelPicker(c *ui.Context, e *Env, ip *issuePanel, projectID string, d *issueDetail) {
	anchor := ui.Button(c.Key("issue-labels-edit"), "Edit labels").Disabled(ip.writing)
	if anchor.Clicked() {
		ip.labelPickerOpen = !ip.labelPickerOpen
		if ip.labelPickerOpen {
			ip.labelDraft = map[string]bool{}
			for _, l := range d.Labels {
				ip.labelDraft[l.Name] = true
			}
			a.loadIssueCandidates(e, projectID)
		}
	}
	ui.PopoverBase(c.Key("issue-labels-pop"), anchor, &ip.labelPickerOpen, func(panel ui.Element) {
		panel.Margin(4, 0, 0, 0).Width(260)
		card(c.Key("issue-labels-card")).Gap(4).Padding(8).Children(func() {
			if ip.candidatesLoading && ip.candidates == nil {
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Spinner(c)
					ui.Text(c, "Loading…").FontSize(12).TextColor(c.Theme().TextMuted)
				})
				return
			}
			if ip.candidates == nil || len(ip.candidates.Labels) == 0 {
				ui.Text(c, "No labels available.").FontSize(12).TextColor(c.Theme().TextMuted)
				return
			}
			sc := ui.Scroll(c)
			sc.MaxHeight(260)
			sc.Children(func() {
				for i := range ip.candidates.Labels {
					name := ip.candidates.Labels[i].Name
					if issueCheckRow(c, "lb-"+name, name, ip.labelDraft[name]).Clicked() {
						ip.labelDraft[name] = !ip.labelDraft[name]
					}
				}
			})
			ui.Row(c).Children(func() {
				ui.Spacer(c)
				if ui.PrimaryButton(c, "Apply").Disabled(ip.writing).Clicked() {
					ip.labelPickerOpen = false
					a.updateIssue(e, projectID, map[string]any{"labels": selectedKeys(ip.labelDraft)}, nil)
				}
			})
		})
	})
}

// issueAssigneePicker toggles the issue's assignees against the candidates.
func (a *App) issueAssigneePicker(c *ui.Context, e *Env, ip *issuePanel, projectID string, d *issueDetail) {
	anchor := ui.Button(c.Key("issue-assignees-edit"), "Edit").Disabled(ip.writing)
	if anchor.Clicked() {
		ip.assigneePickerOpen = !ip.assigneePickerOpen
		if ip.assigneePickerOpen {
			ip.assigneeDraft = nil // unseeded; seeded once candidates load
			a.loadIssueCandidates(e, projectID)
		}
	}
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
	ui.PopoverBase(c.Key("issue-assignees-pop"), anchor, &ip.assigneePickerOpen, func(panel ui.Element) {
		panel.Margin(4, 0, 0, 0).Width(260)
		card(c.Key("issue-assignees-card")).Gap(4).Padding(8).Children(func() {
			if ip.candidatesLoading && ip.candidates == nil {
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Spinner(c)
					ui.Text(c, "Loading…").FontSize(12).TextColor(c.Theme().TextMuted)
				})
				return
			}
			if ip.candidates == nil || len(ip.candidates.Assignees) == 0 {
				ui.Text(c, "No assignable people.").FontSize(12).TextColor(c.Theme().TextMuted)
				return
			}
			sc := ui.Scroll(c)
			sc.MaxHeight(260)
			sc.Children(func() {
				for i := range ip.candidates.Assignees {
					cand := ip.candidates.Assignees[i]
					if issueCheckRow(c, "as-"+cand.ID, cand.label(), ip.assigneeDraft[cand.ID]).Clicked() {
						ip.assigneeDraft[cand.ID] = !ip.assigneeDraft[cand.ID]
					}
				}
			})
			ui.Row(c).Children(func() {
				ui.Spacer(c)
				if ui.PrimaryButton(c, "Apply").Disabled(ip.writing).Clicked() {
					ip.assigneePickerOpen = false
					a.updateIssue(e, projectID, map[string]any{"assignees": selectedKeys(ip.assigneeDraft)}, nil)
				}
			})
		})
	})
}

// issueCheckRow is a menu row with a leading check when selected.
func issueCheckRow(c *ui.Context, key, label string, selected bool) ui.Element {
	t := c.Theme()
	b := ui.ButtonBase(c.Key(key)).Label(label).Padding(6, 8).Radius(6).Gap(8).AlignItems(ui.Center).Justify(ui.Start)
	if b.Hovered() {
		b.Background(t.SurfaceHover)
	}
	b.Children(func() {
		if selected {
			ui.Icon(c, iconCheck).FontSize(13).TextColor(t.Accent)
		} else {
			ui.Box(c).Width(13)
		}
		ui.Text(c, label).FontSize(12).Grow(1).SingleLine()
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

func issueStateIcon(c *ui.Context, s issueState) {
	t := c.Theme()
	color := t.Success
	if s.Category == "closed" {
		color = t.Accent
	}
	ui.Icon(c, iconCircleDot).FontSize(14).TextColor(color)
}

func issueStateBadge(c *ui.Context, s issueState) {
	t := c.Theme()
	color := t.Success
	if s.Category == "closed" {
		color = t.Accent
	}
	label := s.Name
	if label == "" {
		label = strings.ToUpper(s.Category[:1]) + s.Category[1:]
	}
	ui.Row(c).Padding(2, 8).Radius(999).Background(tintOf(color)).Children(func() {
		ui.Text(c, label).FontSize(10).FontWeight(600).TextColor(color)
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
