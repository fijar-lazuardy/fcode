package app

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

// prPanel holds the pull request browser state for one project. It lists the
// project's pull requests and opens one for its detail, checks, reviewers and
// labels. The server's source-control provider is authoritative; the client
// only reads.
type prPanel struct {
	open      bool
	loading   bool
	err       string
	stateIdx  int // segmented control: 0 open, 1 all, 2 closed, 3 merged
	entries   []prListEntry
	providers []prProvider
	loadKey   string // the filter the list was last requested for
	loadSeq   int    // numbers list requests; only the newest one's reply counts

	// Author filter: "" = anyone, "@me" = the signed-in viewer, else a login.
	// Options are fetched lazily the first time the picker opens.
	authorLogin      string
	authorLabel      string // display label for a selected login
	authors          []prActor
	authorsLoaded    bool
	authorsLoading   bool
	authorPickerOpen bool

	// detail view: non-empty selected opens the detail of entries[selected-1-equivalent]
	selected      *prListEntry
	detail        *prDetail
	detailSeq     int // numbers detail requests; only the newest one's replies count
	detailLoading bool
	detailErr     string

	// Activity (conversation + commits) loaded alongside the detail.
	activity        *prActivity
	activityLoading bool

	// Writes, gated on the detail's capabilities + viewerPermissions.
	commentDraft string
	writing      bool // a comment/review/action is in flight for the open PR
	writeErr     string

	// Review composer.
	reviewOpen       bool
	reviewVerdictIdx int
	reviewBody       string

	// Action menu and merge-method picker.
	actionMenuOpen bool
	mergeMenuOpen  bool
}

type prActor struct {
	Login string  `json:"login"`
	Name  *string `json:"name"`
}

func (a *prActor) label() string {
	if a == nil {
		return ""
	}
	if a.Name != nil && *a.Name != "" {
		return *a.Name
	}
	return a.Login
}

type prLabel struct {
	Name  string  `json:"name"`
	Color *string `json:"color"`
}

type prCheck struct {
	Name        string  `json:"name"`
	Status      string  `json:"status"`
	Description *string `json:"description"`
	URL         *string `json:"url"`
	Required    bool    `json:"required"`
	Placeholder bool    `json:"placeholder"`
}

type prProvider struct {
	Host         string `json:"host"`
	Kind         string `json:"kind"`
	Configured   bool   `json:"configured"`
	ProjectCount int    `json:"projectCount"`
}

type prListEntry struct {
	Provider       string    `json:"provider"`
	Host           string    `json:"host"`
	ProjectID      string    `json:"projectId"`
	Repository     string    `json:"repository"`
	Number         int       `json:"number"`
	Title          string    `json:"title"`
	URL            string    `json:"url"`
	Author         *prActor  `json:"author"`
	HeadBranch     string    `json:"headBranch"`
	BaseBranch     string    `json:"baseBranch"`
	State          string    `json:"state"`
	IsDraft        bool      `json:"isDraft"`
	Additions      int       `json:"additions"`
	Deletions      int       `json:"deletions"`
	Labels         []prLabel `json:"labels"`
	ReviewDecision string    `json:"reviewDecision"`
	ChecksState    string    `json:"checksState"`
}

type prListResult struct {
	Providers []prProvider  `json:"providers"`
	Entries   []prListEntry `json:"entries"`
	Errors    []struct {
		ProjectTitle string `json:"projectTitle"`
		Message      string `json:"message"`
	} `json:"errors"`
	Truncated bool `json:"truncated"`
}

type prDetail struct {
	Repository   string    `json:"repository"`
	Number       int       `json:"number"`
	Title        string    `json:"title"`
	Body         string    `json:"body"`
	URL          string    `json:"url"`
	Author       *prActor  `json:"author"`
	State        string    `json:"state"`
	IsDraft      bool      `json:"isDraft"`
	Mergeability string    `json:"mergeability"`
	Additions    int       `json:"additions"`
	Deletions    int       `json:"deletions"`
	ChangedFiles int       `json:"changedFiles"`
	HeadBranch   string    `json:"headBranch"`
	BaseBranch   string    `json:"baseBranch"`
	Reviewers    []prActor `json:"reviewers"`
	Labels       []prLabel `json:"labels"`
	Checks       []prCheck `json:"checks"`

	HeadSha          string              `json:"headSha"`
	AutoMergeEnabled bool                `json:"autoMergeEnabled"`
	Capabilities     prCapabilities      `json:"capabilities"`
	ViewerPerms      prViewerPermissions `json:"viewerPermissions"`
	MergeCaps        prMergeCapabilities `json:"mergeCapabilities"`
}

type prReviewCapabilities struct {
	InlineComment bool     `json:"inlineComment"`
	Reply         bool     `json:"reply"`
	Resolve       bool     `json:"resolve"`
	Verdicts      []string `json:"verdicts"`
}

type prCapabilities struct {
	Comment      bool                 `json:"comment"`
	Actions      []string             `json:"actions"`
	MergeMethods []string             `json:"mergeMethods"`
	Review       prReviewCapabilities `json:"review"`
}

type prViewerPermissions struct {
	Actions  []string `json:"actions"`
	Comment  bool     `json:"comment"`
	Verdicts []string `json:"verdicts"`
}

type prMergeCapabilities struct {
	Merge       bool `json:"merge"`
	Squash      bool `json:"squash"`
	Rebase      bool `json:"rebase"`
	FastForward bool `json:"fast-forward"`
}

// prComment is one entry of a pull request's conversation (an issue comment, a
// review summary, or a review's line comment).
type prComment struct {
	ID          string   `json:"id"`
	Kind        string   `json:"kind"`
	Author      *prActor `json:"author"`
	Body        string   `json:"body"`
	CreatedAt   string   `json:"createdAt"`
	URL         *string  `json:"url"`
	Path        *string  `json:"path"`
	ReviewState *string  `json:"reviewState"`
}

type prCommit struct {
	Oid             string `json:"oid"`
	MessageHeadline string `json:"messageHeadline"`
}

type prActivity struct {
	Comments     []prComment `json:"comments"`
	CommentCount int         `json:"commentCount"`
	Commits      []prCommit  `json:"commits"`
}

var prStateFilters = []string{"open", "all", "closed", "merged"}

func (a *App) prPanelKey(e *Env, projectID string) string {
	return e.ID() + "/" + projectID + "/pr"
}

func (a *App) getPRPanel(e *Env, projectID string) *prPanel {
	key := a.prPanelKey(e, projectID)
	if a.prPanels == nil {
		a.prPanels = map[string]*prPanel{}
	}
	pp := a.prPanels[key]
	if pp == nil {
		pp = &prPanel{}
		a.prPanels[key] = pp
	}
	return pp
}

// loadPRList fetches the project's pull requests for the chosen state and
// author, replacing any load still running for an older choice.
// Never takes e.mu, so the view may call it while holding it.
func (a *App) loadPRList(e *Env, projectID string) {
	pp := a.getPRPanel(e, projectID)
	wantState := prStateFilters[pp.stateIdx]
	wantAuthor := pp.authorLogin
	wantKey := wantState + "/" + wantAuthor
	if pp.loadKey == wantKey && (pp.loading || pp.entries != nil) {
		return
	}
	pp.loadKey = wantKey
	pp.loadSeq++
	seq := pp.loadSeq
	pp.loading = true
	pp.err = ""
	later(a, func(ctx context.Context) (prListResult, error) {
		var res prListResult
		payload := map[string]any{
			"state":     wantState,
			"projectId": projectID,
			"limit":     100,
		}
		if wantAuthor != "" {
			payload["filters"] = map[string]any{"author": wantAuthor}
		}
		raw, err := e.backend.Call(ctx, "pullRequests.list", payload)
		if err == nil {
			err = json.Unmarshal(raw, &res)
		}
		return res, err
	}, func(res prListResult, err error) {
		if seq != pp.loadSeq {
			return
		}
		pp.loading = false
		if err != nil {
			pp.err = friendly(err)
			return
		}
		pp.entries = res.Entries
		pp.providers = res.Providers
		if len(res.Errors) > 0 && len(res.Entries) == 0 {
			pp.err = res.Errors[0].Message
		}
	})
}

// loadPRAuthors fetches the authors who have opened pull requests in the
// project, to populate the author filter. Non-fatal: on failure the picker
// still offers Anyone and Mine. Never takes e.mu.
func (a *App) loadPRAuthors(e *Env, projectID string) {
	pp := a.getPRPanel(e, projectID)
	if pp.authorsLoading || pp.authorsLoaded {
		return
	}
	pp.authorsLoading = true
	later(a, func(ctx context.Context) ([]prActor, error) {
		var res struct {
			Authors []prActor `json:"authors"`
		}
		raw, err := e.backend.Call(ctx, "pullRequests.filterOptions", map[string]any{
			"kind":      "authors",
			"projectId": projectID,
		})
		if err == nil {
			err = json.Unmarshal(raw, &res)
		}
		return res.Authors, err
	}, func(authors []prActor, err error) {
		pp.authorsLoading = false
		if err != nil {
			return
		}
		pp.authors = authors
		pp.authorsLoaded = true
	})
}

// prRef builds the wire identity of a pull request from a list entry.
func prRef(entry *prListEntry) map[string]any {
	ref := map[string]any{
		"projectId":  entry.ProjectID,
		"repository": entry.Repository,
		"number":     entry.Number,
	}
	if entry.Host != "" {
		ref["host"] = entry.Host
	}
	return ref
}

// key identifies the pull request a reply belongs to; "" when none is open.
func (entry *prListEntry) key() string {
	if entry == nil {
		return ""
	}
	return fmt.Sprintf("%s/%s#%d", entry.Host, entry.Repository, entry.Number)
}

// loadPRDetail opens one pull request's detail view and its activity.
func (a *App) loadPRDetail(e *Env, projectID string, entry prListEntry) {
	pp := a.getPRPanel(e, projectID)
	pp.selected = &entry
	pp.detail = nil
	pp.detailErr = ""
	pp.detailLoading = true
	pp.activity = nil
	pp.writeErr = ""
	pp.commentDraft = ""
	pp.reviewOpen = false
	pp.reviewBody = ""
	pp.actionMenuOpen = false
	pp.mergeMenuOpen = false
	a.refreshPRDetail(e, projectID)
}

// loadPRActivity fetches the pull request's conversation and commits.
func (a *App) loadPRActivity(e *Env, projectID string, ref map[string]any) {
	pp := a.getPRPanel(e, projectID)
	pp.activityLoading = true
	seq := pp.detailSeq
	later(a, func(ctx context.Context) (prActivity, error) {
		var res prActivity
		raw, err := e.backend.Call(ctx, "pullRequests.activity", ref)
		if err == nil {
			err = json.Unmarshal(raw, &res)
		}
		return res, err
	}, func(res prActivity, err error) {
		if seq != pp.detailSeq {
			return
		}
		pp.activityLoading = false
		if err != nil {
			return // the detail still renders; activity is supplementary
		}
		pp.activity = &res
	})
}

// refreshPRDetail fetches the open PR and its activity, replacing any fetch
// still running for it or for one opened before.
func (a *App) refreshPRDetail(e *Env, projectID string) {
	pp := a.getPRPanel(e, projectID)
	if pp.selected == nil {
		return
	}
	pp.detailSeq++
	seq := pp.detailSeq
	ref := prRef(pp.selected)
	later(a, func(ctx context.Context) (prDetail, error) {
		var res prDetail
		raw, err := e.backend.Call(ctx, "pullRequests.detail", ref)
		if err == nil {
			err = json.Unmarshal(raw, &res)
		}
		return res, err
	}, func(res prDetail, err error) {
		if seq != pp.detailSeq {
			return
		}
		pp.detailLoading = false
		if err != nil {
			if pp.detail == nil {
				pp.detailErr = friendly(err)
			} else {
				pp.writeErr = friendly(err)
			}
			return
		}
		pp.detail = &res
	})
	a.loadPRActivity(e, projectID, ref)
}

// addPRComment posts a conversation comment on the open PR, then refreshes it.
func (a *App) addPRComment(e *Env, projectID, body string) {
	pp := a.getPRPanel(e, projectID)
	if pp.selected == nil || pp.writing {
		return
	}
	pp.writing = true
	pp.writeErr = ""
	key := pp.selected.key()
	payload := prRef(pp.selected)
	payload["body"] = body
	later(a, func(ctx context.Context) (struct{}, error) {
		_, err := e.backend.Call(ctx, "pullRequests.comment", payload)
		return struct{}{}, err
	}, func(_ struct{}, err error) {
		pp.writing = false
		if pp.selected.key() != key {
			return
		}
		if err != nil {
			pp.writeErr = friendly(err)
			return
		}
		pp.commentDraft = ""
		a.refreshPRDetail(e, projectID)
	})
}

// submitPRReview posts a review (approve / request-changes / comment) with an
// optional body, then refreshes the PR.
func (a *App) submitPRReview(e *Env, projectID, verdict, body string) {
	pp := a.getPRPanel(e, projectID)
	if pp.selected == nil || pp.writing {
		return
	}
	pp.writing = true
	pp.writeErr = ""
	key := pp.selected.key()
	payload := prRef(pp.selected)
	payload["verdict"] = verdict
	payload["body"] = body
	payload["comments"] = []any{}
	if pp.detail != nil && pp.detail.HeadSha != "" {
		payload["expectedHeadSha"] = pp.detail.HeadSha
	}
	later(a, func(ctx context.Context) (struct{}, error) {
		_, err := e.backend.Call(ctx, "pullRequests.submitReview", payload)
		return struct{}{}, err
	}, func(_ struct{}, err error) {
		pp.writing = false
		if pp.selected.key() != key {
			return
		}
		if err != nil {
			pp.writeErr = friendly(err)
			return
		}
		pp.reviewOpen = false
		pp.reviewBody = ""
		a.refreshPRDetail(e, projectID)
	})
}

// runPRAction performs a pull-request action (merge/close/reopen/ready/draft),
// then refreshes the PR. mergeMethod is sent only for a merge.
func (a *App) runPRAction(e *Env, projectID, action, mergeMethod string) {
	pp := a.getPRPanel(e, projectID)
	if pp.selected == nil || pp.writing {
		return
	}
	pp.writing = true
	pp.writeErr = ""
	key := pp.selected.key()
	payload := prRef(pp.selected)
	payload["action"] = action
	if action == "merge" {
		if mergeMethod != "" {
			payload["mergeMethod"] = mergeMethod
		}
		if pp.detail != nil && pp.detail.HeadSha != "" {
			payload["expectedHeadSha"] = pp.detail.HeadSha
		}
	}
	later(a, func(ctx context.Context) (struct{}, error) {
		_, err := e.backend.Call(ctx, "pullRequests.runAction", payload)
		return struct{}{}, err
	}, func(_ struct{}, err error) {
		pp.writing = false
		if pp.selected.key() != key {
			return
		}
		if err != nil {
			pp.writeErr = friendly(err)
			return
		}
		pp.actionMenuOpen = false
		pp.mergeMenuOpen = false
		a.refreshPRDetail(e, projectID)
	})
}

// prBadge renders the pull-requests button in the thread header and its
// popover. projectID is the thread's project.
func (a *App) prBadge(e *Env, projectID string) {
	// PORT: prBadge waits for its port to MyGo 1.0.
}

func (a *App) prPopover(e *Env, pp *prPanel, projectID string, anchor ui.Element) {
	// PORT: prPopover waits for its port to MyGo 1.0.
}

func (a *App) prListView(e *Env, pp *prPanel, projectID string) {
	// PORT: prListView waits for its port to MyGo 1.0.
}

// prAuthorFilter renders the "who opened the PR" control in the top bar: an
// anchored button showing the current choice, opening a picker of Anyone, Mine
// and every author who has opened a PR in the project.
func (a *App) prAuthorFilter(e *Env, pp *prPanel, projectID string) {
	// PORT: prAuthorFilter waits for its port to MyGo 1.0.
}

func (a *App) prAuthorPicker(e *Env, pp *prPanel, projectID string, anchor ui.Element) {
	// PORT: prAuthorPicker waits for its port to MyGo 1.0.
}

func (a *App) prEntryRow(e *Env, pp *prPanel, projectID string, entry prListEntry) {
	// PORT: prEntryRow waits for its port to MyGo 1.0.
}

func (a *App) prDetailView(e *Env, pp *prPanel, projectID string) {
	// PORT: prDetailView waits for its port to MyGo 1.0.
}

// prActionControls renders the pull-request actions the viewer may run (merge,
// close, reopen, mark ready/draft). Merge gets a method picker.
func (a *App) prActionControls(e *Env, pp *prPanel, projectID string, d *prDetail) {
	merge := d.canAct("merge")
	var others []string
	for _, action := range []string{"ready", "draft", "close", "reopen"} {
		if d.canAct(action) {
			others = append(others, action)
		}
	}
	if !merge && len(others) == 0 {
		return
	}
	ui.Row().Style(style.Gap(8), style.Align(style.Center), style.Wrap(true)).Children(func() {
		if merge {
			a.prMergeControl(e, pp, projectID, d)
		}
		for _, action := range others {
			act := action
			ui.Button(actionLabel(act)).Disabled(pp.writing).OnClick(func() {
				a.runPRAction(e, projectID, act, "")
			})
		}
	})
}

// prMergeControl is the merge button; with more than one method it opens a
// picker, otherwise it merges with the only method.
func (a *App) prMergeControl(e *Env, pp *prPanel, projectID string, d *prDetail) {
	// PORT: prMergeControl waits for its port to MyGo 1.0.
}

// prReviewComposer offers the review verdicts the viewer may submit, with an
// optional body.
func (a *App) prReviewComposer(e *Env, pp *prPanel, projectID string, d *prDetail) {
	// PORT: prReviewComposer waits for its port to MyGo 1.0.
}

// prCommentBox posts a conversation comment on the pull request.
func (a *App) prCommentBox(e *Env, pp *prPanel, projectID string, d *prDetail) {
	// PORT: prCommentBox waits for its port to MyGo 1.0.
}

// prConversation renders the pull request's comments timeline from its activity.
func (a *App) prConversation(pp *prPanel, d *prDetail) {
	act := pp.activity
	if act == nil || len(act.Comments) == 0 {
		return
	}
	ui.Column().Style(style.Gap(6)).Children(func() {
		sectionLabel(fmt.Sprintf("Conversation (%d)", len(act.Comments)))
		for i := range act.Comments {
			a.prCommentRow(act.Comments[i])
		}
	})
}

func (a *App) prCommentRow(cm prComment) {
	ui.Column().Key("pr-cmt-"+cm.ID).Style(style.Gap(3), style.Padding(8, 10), style.Radius(8), style.Background(style.Palette.SurfaceHover)).Children(func() {
		ui.Row().Style(style.Gap(6), style.Align(style.Center), style.Wrap(true)).Children(func() {
			if author := cm.Author.label(); author != "" {
				ui.Text(author).Style(style.FontSize(11), style.FontWeight(600), style.TextColor(style.Palette.Text))
			}
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if label := prCommentKindLabel(cm); label != "" {
				ui.Text(label).Style(style.FontSize(10), style.TextColor(style.Palette.TextMuted), style.NoWrap(true))
			}
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if cm.Path != nil && *cm.Path != "" {
				// TODO(mygo 1.0): .TextColor(pal.subtle) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(*cm.Path).Style(style.FontSize(10), style.TextColor(pal.subtle), style.SingleLine(true), style.MaxWidth(240))
			}
		})
		if strings.TrimSpace(cm.Body) != "" {
			markdown.View(cm.Body, &a.md)
		}
	})
}

// prCommentKindLabel describes a non-conversation comment (a review verdict or
// a line comment); a plain issue comment gets no tag.
func prCommentKindLabel(cm prComment) string {
	switch cm.Kind {
	case "review":
		if cm.ReviewState != nil {
			switch *cm.ReviewState {
			case "approved":
				return "approved"
			case "changes-requested", "changes_requested":
				return "requested changes"
			case "commented":
				return "reviewed"
			}
		}
		return "reviewed"
	case "review-comment":
		return "line comment"
	}
	return ""
}

// --- write gating (mirrors the mobile client's permission logic) ------------

func (d *prDetail) canComment() bool {
	return d.Capabilities.Comment && d.ViewerPerms.Comment
}

// offeredVerdicts is the review verdicts the viewer may submit on an open PR,
// in the host's advertised order.
func (d *prDetail) offeredVerdicts() []string {
	if d.State != "open" {
		return nil
	}
	var out []string
	for _, v := range d.Capabilities.Review.Verdicts {
		if slices.Contains(d.ViewerPerms.Verdicts, v) {
			out = append(out, v)
		}
	}
	return out
}

// mergeMethods is the merge methods the host offers and the repository allows.
func (d *prDetail) mergeMethods() []string {
	var out []string
	for _, m := range d.Capabilities.MergeMethods {
		allowed := false
		switch m {
		case "merge":
			allowed = d.MergeCaps.Merge
		case "squash":
			allowed = d.MergeCaps.Squash
		case "rebase":
			allowed = d.MergeCaps.Rebase
		case "fast-forward":
			allowed = d.MergeCaps.FastForward
		}
		if allowed {
			out = append(out, m)
		}
	}
	return out
}

// canAct reports whether the viewer may run action on the open PR right now.
func (d *prDetail) canAct(action string) bool {
	if !slices.Contains(d.Capabilities.Actions, action) ||
		!slices.Contains(d.ViewerPerms.Actions, action) {
		return false
	}
	switch action {
	case "reopen":
		return d.State == "closed"
	case "close":
		return d.State == "open"
	case "ready":
		return d.State == "open" && d.IsDraft
	case "draft":
		return d.State == "open" && !d.IsDraft
	case "merge":
		return d.State == "open" && !d.IsDraft && d.Mergeability != "conflicting" && len(d.mergeMethods()) > 0
	}
	return false
}

func verdictLabel(v string) string {
	switch v {
	case "approve":
		return "Approve"
	case "request-changes":
		return "Request changes"
	case "comment":
		return "Comment"
	}
	return v
}

func mergeMethodLabel(m string) string {
	switch m {
	case "merge":
		return "Create a merge commit"
	case "squash":
		return "Squash and merge"
	case "rebase":
		return "Rebase and merge"
	case "fast-forward":
		return "Fast-forward"
	}
	return m
}

func actionLabel(action string) string {
	switch action {
	case "close":
		return "Close"
	case "reopen":
		return "Reopen"
	case "ready":
		return "Mark ready for review"
	case "draft":
		return "Convert to draft"
	}
	return action
}

func (a *App) prCheckRow(ck prCheck) {
	// PORT: prCheckRow waits for its port to MyGo 1.0.
}

// --- small rendering helpers -------------------------------------------------

func prStateIcon(state string, isDraft bool) {
	color := style.Palette.Success
	switch state {
	case "merged":
		color = style.Palette.Accent
	case "closed":
		color = style.Palette.Danger
	}
	if isDraft {
		color = style.Palette.TextMuted
	}
	ui.Icon(iconGitPullRequest).Style(style.FontSize(14), style.TextColor(color))
}

func prStateBadge(state string, isDraft bool) {
	label, color := "Open", style.Palette.Success
	switch state {
	case "merged":
		label, color = "Merged", style.Palette.Accent
	case "closed":
		label, color = "Closed", style.Palette.Danger
	}
	if isDraft {
		label = "Draft"
		color = style.Palette.TextMuted
	}
	// TODO(mygo 1.0): .Background(tintOf(color)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Row().Style(style.Padding(2, 8), style.Radius(999), style.Background(tintOf(color))).Children(func() {
		ui.Text(label).Style(style.FontSize(10), style.FontWeight(600), style.TextColor(color))
	})
}

func prChecksStateBadge(state string) {
	label, color := state, style.Palette.TextMuted
	switch state {
	case "passing":
		label, color = "checks pass", style.Palette.Success
	case "failing":
		label, color = "checks fail", style.Palette.Danger
	case "pending":
		label, color = "checks running", style.Palette.Warning
	}
	ui.Text(label).Style(style.FontSize(10), style.TextColor(color), style.NoWrap(true))
}

func prLabelChip(l prLabel) {
	color := style.Palette.TextMuted
	if l.Color != nil {
		if parsed, ok := parseHexColor(*l.Color); ok {
			color = parsed
		}
	}
	ui.Row().Key("lbl-"+l.Name).Style(style.Padding(1, 7), style.Radius(999), style.BorderWidth(1), style.BorderColor(color)).Children(func() {
		ui.Text(l.Name).Style(style.FontSize(10), style.TextColor(color), style.NoWrap(true))
	})
}

func checkStatusIcon(t *ui.Theme, status string) (*ui.SVG, style.Color) {
	switch status {
	case "success":
		return iconCheck, t.Success
	case "failure", "action-required":
		return iconX, t.Danger
	case "cancelled", "skipped", "neutral":
		return iconX, t.TextMuted
	default: // pending
		return iconRefresh, t.Warning
	}
}

func reviewDecisionLabel(d string) string {
	switch d {
	case "approved":
		return "approved"
	case "changes-requested":
		return "changes requested"
	case "review-required":
		return "review required"
	}
	return ""
}

func reviewDecisionColor(t *ui.Theme, d string) style.Color {
	switch d {
	case "approved":
		return t.Success
	case "changes-requested":
		return t.Danger
	}
	return t.TextMuted
}

func mergeabilityLabel(m string) string {
	if m == "conflicting" {
		return "conflicts"
	}
	return ""
}

func mergeabilityColor(t *ui.Theme, m string) style.Color {
	if m == "conflicting" {
		return t.Danger
	}
	return t.TextMuted
}

// tintOf makes a faint fill from a foreground color for badges. A fresh Color
// is built rather than copying fields, since Color caches a wide-gamut value.
func tintOf(c style.Color) style.Color {
	return style.RGBA(c.R, c.G, c.B, 0.14)
}

// parseHexColor parses "#rrggbb" or "rrggbb" into a ui.Color.
func parseHexColor(s string) (style.Color, bool) {
	s = strings.TrimPrefix(strings.TrimSpace(s), "#")
	if len(s) != 6 {
		return style.Color{}, false
	}
	var r, g, b int
	if _, err := fmt.Sscanf(s, "%02x%02x%02x", &r, &g, &b); err != nil {
		return style.Color{}, false
	}
	return style.RGBA(uint8(r), uint8(g), uint8(b), 1), true
}
