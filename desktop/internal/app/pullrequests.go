package app

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// prPanel holds the pull request browser state for one project. It lists the
// project's pull requests and opens one for its detail, checks, reviewers and
// labels. The server's source-control provider is authoritative; the client
// only reads.
type prPanel struct {
	loading   bool
	err       string
	stateIdx  *ui.Signal[int] // segmented control: 0 open, 1 all, 2 closed, 3 merged
	entries   []prListEntry
	providers []prProvider
	loadKey   string // the filter the list was last requested for
	loadSeq   int    // numbers list requests; only the newest one's reply counts
	scroll    *ui.ScrollState

	// Author filter: "" = anyone, "@me" = the signed-in viewer, else a login.
	// Options are fetched lazily the first time the picker opens.
	authorLogin      string
	authorLabel      string // display label for a selected login
	authors          []prActor
	authorsLoaded    bool
	authorsLoading   bool
	authorPickerOpen *ui.Signal[bool]
	authorQuery      *ui.Signal[string]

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
	commentDraft *ui.Signal[string]
	writing      bool // a comment/review/action is in flight for the open PR
	writeErr     string

	// Review composer.
	reviewOpen       bool
	reviewVerdictIdx int
	reviewBody       *ui.Signal[string]

	// Action menu and merge-method picker.
	actionMenuOpen bool
	mergeMenuOpen  *ui.Signal[bool]

	prReview
}

func newPRPanel() *prPanel {
	pp := &prPanel{
		stateIdx:         ui.NewSignal(0),
		scroll:           ui.NewScrollState(),
		authorPickerOpen: ui.NewSignal(false),
		authorQuery:      ui.NewSignal(""),
		commentDraft:     ui.NewSignal(""),
		reviewBody:       ui.NewSignal(""),
		mergeMenuOpen:    ui.NewSignal(false),
	}
	pp.startReview()
	return pp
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
	Provider     string    `json:"provider"`
	Viewer       string    `json:"viewer"`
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
	Diff         bool                 `json:"diff"`
	Labels       bool                 `json:"labels"`
	Reviewers    prReviewerCaps       `json:"reviewers"`
	Comment      bool                 `json:"comment"`
	Actions      []string             `json:"actions"`
	MergeMethods []string             `json:"mergeMethods"`
	Review       prReviewCapabilities `json:"review"`
}

type prReviewerCaps struct {
	Request        bool `json:"request"`
	ListCandidates bool `json:"listCandidates"`
}

type prViewerPermissions struct {
	Resolve          bool     `json:"resolve"`
	RequestReviewers bool     `json:"requestReviewers"`
	Labels           *bool    `json:"labels"` // allowed unless false
	Actions          []string `json:"actions"`
	Comment          bool     `json:"comment"`
	Verdicts         []string `json:"verdicts"`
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

	ReviewThreads    []prThread `json:"reviewThreads"`
	OverviewThreads  []prThread `json:"overviewThreads"`
	CommentsCut      bool       `json:"commentsTruncated"`
	ReviewThreadsCut bool       `json:"reviewThreadsTruncated"`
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
		pp = newPRPanel()
		a.prPanels[key] = pp
	}
	return pp
}

// loadPRList fetches the project's pull requests for the chosen state and
// author, replacing any load still running for an older choice.
func (a *App) loadPRList(e *Env, projectID string) {
	pp := a.getPRPanel(e, projectID)
	wantState := prStateFilters[pp.stateIdx.Peek()]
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
		pp.scroll.ScrollTo(0, 0)
		pp.providers = res.Providers
		if len(res.Errors) > 0 && len(res.Entries) == 0 {
			pp.err = res.Errors[0].Message
		}
	})
}

// loadPRAuthors fetches the authors who have opened pull requests in the
// project, to populate the author filter. Non-fatal: on failure the picker
// still offers Anyone and Mine.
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

// back returns to the list, and lets go of what was read of the pull request.
// The numbers go up so that a late reply does not bring it back.
func (pp *prPanel) back() {
	pp.selected, pp.detail, pp.activity = nil, nil, nil
	pp.detailLoading, pp.activityLoading = false, false
	pp.detailSeq++
	pp.diff = prDiff{seq: pp.diff.seq + 1}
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
	pp.startReview()
	pp.reviewOpen = false
	pp.actionMenuOpen = false
	pp.mergeMenuOpen.Set(false)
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
		a.followPRHead(e, projectID)
	})
	a.loadPRActivity(e, projectID, ref)
}

// addPRComment posts a conversation comment on the open PR, then refreshes it.
func (a *App) addPRComment(e *Env, projectID, body string) {
	pp := a.getPRPanel(e, projectID)
	draft := pp.commentDraft
	a.postPR(e, projectID, prPost{
		tag: "pullRequests.comment", fields: map[string]any{"body": body},
		count: func(act *prActivity) int { return act.countComments(pp.viewer(), "issue-comment", body) },
		done:  func() { draft.Set("") },
	})
}

// submitPRReview posts a review (approve / request-changes / comment) with an
// optional body and the comments written on lines, then refreshes the PR.
func (a *App) submitPRReview(e *Env, projectID, verdict, body string) {
	pp := a.getPRPanel(e, projectID)
	draft, lines := pp.draft, pp.draft.written()
	comments := make([]any, len(lines))
	for i, l := range lines {
		comments[i] = l.wire()
	}
	fields := map[string]any{"verdict": verdict, "body": body, "comments": comments}
	if pp.detail != nil && pp.detail.HeadSha != "" {
		fields["expectedHeadSha"] = pp.detail.HeadSha
	}
	post := prPost{tag: "pullRequests.submitReview", fields: fields, done: func() {
		draft.review.Set("")
		draft.lines = nil
		if pp.draft == draft {
			pp.reviewOpen = false
		}
	}}
	// An approval without a word can only be told from another's by its author.
	if viewer := pp.viewer(); viewer != "" || !blank(body) || len(lines) > 0 {
		post.count = func(act *prActivity) int {
			n := 0
			if viewer != "" || !blank(body) {
				n = act.countComments(viewer, "review", body)
			}
			for _, l := range lines {
				n += act.countReplies(viewer, func(t prThread) bool { return t.Path == l.path }, l.text.Peek())
			}
			return n
		}
	}
	a.postPR(e, projectID, post)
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
		pp.mergeMenuOpen.Set(false)
		a.refreshPRDetail(e, projectID)
	})
}

// prBadge is the header's pull-requests button, which opens the panel's tab.
func (a *App) prBadge(e *Env, projectID string, narrow func() bool) {
	if projectID == "" {
		return
	}
	a.panelTabButton(e, iconGitPullRequest, "Pull requests", panelPRs, narrow)
}

// prTab is the panel's pull requests: the list, or the one opened from it.
func (a *App) prTab(e *Env, projectID string) {
	if projectID == "" {
		emptyPage(iconGitPullRequest, "No project", "Pull requests are listed by project.", nil)
		return
	}
	pp := a.getPRPanel(e, projectID)
	ui.Column().Style(style.Grow(1), style.Shrink(1), style.MinHeight(0), caret).Children(func() {
		ui.DynamicOn(live(a, func() string { return pp.selected.key() }), func(key string) {
			if key != "" {
				a.prDetailView(e, pp, projectID, *pp.selected)
			} else {
				a.prListView(e, pp, projectID)
			}
		})
	})
}

// reloadPRList asks again, for a filter that changed or a refresh.
func (a *App) reloadPRList(e *Env, pp *prPanel, projectID string) {
	pp.entries = nil
	a.loadPRList(e, projectID)
}

var prStateNames = []string{"Open", "All", "Closed", "Merged"}

func (a *App) prListView(e *Env, pp *prPanel, projectID string) {
	filterRow(func() {
		dropdown("State", func() []string { return prStateNames }, pp.stateIdx.Get, func(i int) {
			a.do(func() {
				if pp.stateIdx.Peek() != i {
					pp.stateIdx.Set(i)
					a.reloadPRList(e, pp, projectID)
				}
			})()
		})
		a.prAuthorFilter(e, pp, projectID)
	})

	failure := live(a, func() string { return pp.err })
	ui.Show(func() bool { return failure() != "" }, func() {
		ui.Text(failure).Style(textSmall, style.TextColor(style.Palette.Danger), style.Padding(8, 16))
	}, func() {
		type note struct{ title, help string }
		ui.DynamicOn(live(a, func() note {
			title, help := pp.listNotice()
			return note{title, help}
		}), func(n note) {
			if n.title != "" {
				emptyPage(iconGitPullRequest, n.title, n.help, nil)
				return
			}
			ui.Column().Style(style.Grow(1), style.Shrink(1), style.MinHeight(0), style.PaddingX(8), style.PaddingBottom(8)).Children(func() {
				ui.List(live(a, func() []prListEntry { return pp.entries }), func(entry prListEntry) string { return entry.key() },
					func(entry prListEntry, _ ui.ListRow) { a.prEntryRow(e, projectID, entry) }).
					Style(style.Grow(1), style.Shrink(1), style.MinHeight(0), style.Gap(listGap)).TrackScroll(pp.scroll)
			})
		})
	})
}

// listNotice is what the list says when it has nothing to show, else "".
func (pp *prPanel) listNotice() (title, help string) {
	configured := slices.ContainsFunc(pp.providers, func(p prProvider) bool { return p.Configured })
	switch {
	case pp.loading:
		return "", ""
	case len(pp.providers) > 0 && !configured:
		return "No source control provider", "Connect one for this project in Settings."
	case len(pp.entries) == 0:
		return "No pull requests", "Change the filters above, or create one from Changes."
	}
	return "", ""
}

// prAuthorFilter shows who opened the pull requests listed, and opens a picker
// of Anyone, Mine and every author in the project.
func (a *App) prAuthorFilter(e *Env, pp *prPanel, projectID string) {
	label := live(a, func() string {
		switch pp.authorLogin {
		case "":
			return "Anyone"
		case "@me":
			return "Mine"
		}
		return pp.authorLabel
	})
	anchor := chipButton(label, pp.authorPickerOpen.Get).Tooltip("Author").Expanded(pp.authorPickerOpen.Get).
		Style(style.Shrink(1)).
		Children(func() {
			ui.Text(label).Style(textControl, style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
			ui.Icon(iconChevron).Style(iconSize(12), style.TextColor(style.Palette.TextMuted), style.NoShrink(true))
		}).
		OnClick(a.do(func() {
			pp.authorPickerOpen.Set(!pp.authorPickerOpen.Peek())
			if pp.authorPickerOpen.Peek() {
				pp.authorQuery.Set("")
				a.loadPRAuthors(e, projectID)
			}
		}))
	a.prAuthorPicker(e, pp, projectID, anchor)
}

func (a *App) prAuthorPicker(e *Env, pp *prPanel, projectID string, anchor ui.Element) {
	row := func(key, login, lbl string) {
		on := live(a, func() bool { return pp.authorLogin == login })
		listRow(lbl, on).Key(key).Children(func() {
			ui.Text(lbl).Style(textControl, style.SingleLine(true), style.Grow(1), style.MinWidth(0))
			checkMark(on)
		}).OnClick(a.do(func() {
			pp.authorPickerOpen.Set(false)
			if pp.authorLogin == login {
				return
			}
			pp.authorLogin = login
			pp.authorLabel = lbl
			a.reloadPRList(e, pp, projectID)
		}))
	}
	shown := live(a, func() []prActor {
		query := strings.ToLower(strings.TrimSpace(pp.authorQuery.Get()))
		var out []prActor
		for _, ac := range pp.authors {
			if strings.Contains(strings.ToLower(ac.label()+" "+ac.Login), query) {
				out = append(out, ac)
			}
		}
		return out
	})
	popover(anchor, pp.authorPickerOpen, 220, ui.Placement{Offset: 6}, func() {
		searchField(pp.authorQuery).Placeholder("Find an author").Label("Find an author").AutoFocus()
		row("pr-author-any", "", "Anyone")
		row("pr-author-me", "@me", "Mine")
		ui.Show(live(a, func() bool { return pp.authorsLoading }), func() {
			ui.Text("Loading…").Style(textSmall, style.Padding(8), style.TextColor(style.Palette.TextMuted))
		})
		ui.Show(live(a, func() bool { return len(shown()) > 0 }), func() {
			ui.ScrollView().Style(style.MaxHeight(260)).Children(func() {
				ui.For(shown, func(ac prActor) string { return ac.Login },
					func(ac prActor) { row("pr-author-"+ac.Login, ac.Login, ac.label()) })
			})
		})
	})
}

// prEntryRow is a pull request on two lines: the title, then its number,
// author and state. Labels and the size of the change are in the tooltip.
func (a *App) prEntryRow(e *Env, projectID string, entry prListEntry) {
	muted := style.Of(style.TextColor(style.Palette.TextMuted))
	var spans []ui.Span
	part := func(text string, look style.Attr) {
		if len(spans) > 0 {
			spans = append(spans, ui.Span{Text: " · ", Style: muted})
		}
		spans = append(spans, ui.Span{Text: text, Style: look})
	}
	part(fmt.Sprintf("#%d", entry.Number), muted)
	if author := entry.Author.label(); author != "" {
		part(author, muted)
	}
	state := "Open"
	switch {
	case entry.State == "merged":
		state = "Merged"
		part(state, muted)
	case entry.State == "closed":
		state = "Closed"
		part(state, muted)
	case entry.IsDraft:
		state = "Draft"
		part(state, muted)
	}
	switch entry.ChecksState {
	case "":
	case "passing":
		part("Checks pass", style.Of(style.TextColor(style.Palette.Success)))
	case "failing":
		part("Checks fail", style.Of(style.TextColor(style.Palette.Danger)))
	case "pending":
		part("Checks running", style.Of(style.TextColor(style.Palette.Warning)))
	default:
		part(entry.ChecksState, muted)
	}
	if label := reviewDecisionLabel(entry.ReviewDecision); label != "" {
		part(label, muted)
	}

	tip := entry.Title + "\n" + state
	if entry.Additions > 0 || entry.Deletions > 0 {
		tip += fmt.Sprintf(" · +%d −%d", entry.Additions, entry.Deletions)
	}
	var labels []string
	for _, l := range entry.Labels {
		labels = append(labels, l.Name)
	}
	if len(labels) > 0 {
		tip += "\n" + strings.Join(labels, ", ")
	}

	panelRow(entry.Title, tip, func() { prStateIcon(entry.State, entry.IsDraft) }, entry.Title, spans).
		OnClick(a.do(func() { a.loadPRDetail(e, projectID, entry) }))
}

// panelRow is a two-line row of the panel's lists.
func panelRow(label, tip string, icon func(), title string, detail []ui.Span) ui.Element {
	return listRow(label).Tooltip(tip).
		Style(style.Width(style.Fill), style.Padding(4, 8), tall(48), style.Align(style.Start)).
		Children(func() {
			ui.Row().Style(style.Height(scaled(16)), style.Align(style.Center), style.NoShrink(true)).Children(icon)
			ui.Column().Style(style.Gap(4), style.Grow(1), style.Shrink(1), style.MinWidth(0)).Children(func() {
				ui.Text(title).Style(textControl, style.SingleLine(true))
				ui.Spans(detail).Style(textSmall, style.SingleLine(true))
			})
		})
}

// prDetailView shows the pull request opened from entry.
func (a *App) prDetailView(e *Env, pp *prPanel, projectID string, entry prListEntry) {
	c := ui.Current()
	url := live(a, func() string {
		if pp.detail != nil {
			return pp.detail.URL
		}
		return entry.URL
	})
	back := a.do(pp.back)
	panelBackRow(back, func() {
		backButton("Back to list").OnClick(back)
		ui.Text("All pull requests").Style(textControl, style.TextColor(style.Palette.TextMuted), style.SingleLine(true), style.NoWrap(true))
		ui.Show(live(a, func() bool { return pp.detail != nil && pp.detail.Capabilities.Diff }), func() {
			dropdown("Show", func() []string { return prViews }, pp.tab.Get, func(i int) {
				a.do(func() {
					pp.tab.Set(i)
					a.showPRTab(e, projectID)
				})()
			})
		})
		ui.Spacer()
		ui.Show(func() bool { return url() != "" }, func() {
			iconButton(iconEye, "Open in browser").OnClick(func() { c.OpenURL(url()) })
		})
	})

	unsent := live(a, func() string { return pp.writeErr })
	ui.Show(func() bool { return unsent() != "" }, func() {
		ui.Text(unsent).Style(textSmall, style.TextColor(style.Palette.Danger), style.Padding(4, 16))
	})

	failure := live(a, func() string { return pp.detailErr })
	ui.Show(func() bool { return failure() != "" }, func() {
		ui.Text(failure).Style(textSmall, style.TextColor(style.Palette.Danger), style.Padding(8, 16))
	}, func() {
		ui.Show(live(a, func() bool { return pp.detail != nil }), func() {
			a.prDetailTabs(e, pp, projectID)
		}, func() {
			ui.Row().Style(style.Gap(8), style.Align(style.Start), style.Padding(12, 16)).Children(func() {
				prStateIcon(entry.State, entry.IsDraft)
				ui.Textf("#%d  %s", entry.Number, entry.Title).Style(textControl, style.FontWeight(600), style.Grow(1), style.Shrink(1), style.MinWidth(0))
			})
		})
	})
}

var prViews = []string{"Overview", "Changes"}

// backToList returns from a pull request or issue to the list.
// prStatus is what a pull request's icon and badge depend on.
type prStatus struct {
	state string
	draft bool
}

// prDetailBody shows the loaded detail. A refresh replaces it, so everything
// follows it in bindings and what is typed or scrolled stays.
func (a *App) prDetailBody(e *Env, pp *prPanel, projectID string, d func() *prDetail) {
	status := func() prStatus { return prStatus{d().State, d().IsDraft} }
	// optional shows text while there is any.
	optional := func(text func() string, attrs ...style.Attr) {
		ui.Show(func() bool { return text() != "" }, func() { ui.Text(text).Style(append(attrs, textSmall)...) })
	}
	count := func(sign string, n func() int) func() string {
		return func() string {
			if n := n(); n > 0 {
				return fmt.Sprintf("%s%d", sign, n)
			}
			return ""
		}
	}

	ui.ScrollView().Style(style.Grow(1), style.Shrink(1), style.MinHeight(0)).Children(func() {
		ui.Column().Style(style.Gap(16), style.Padding(16)).Children(func() {
			ui.Column().Style(style.Gap(4)).Children(func() {
				ui.Text(func() string { return d().Title }).
					Style(textSection, style.FontWeight(600), style.Grow(1), style.Shrink(1), style.MinWidth(0))
				ui.Row().Style(style.Gap(8), style.Align(style.Center), style.Wrap(true)).Children(func() {
					ui.DynamicOn(status, func(st prStatus) { prStateBadge(st.state, st.draft) })
					ui.Text(func() string { return fmt.Sprintf("#%d", d().Number) }).
						Style(textSmall, style.TextColor(style.Palette.TextMuted), style.NoWrap(true))
					optional(func() string {
						if author := d().Author.label(); author != "" {
							return "by " + author
						}
						return ""
					}, style.TextColor(style.Palette.TextMuted), style.NoWrap(true))
					ui.Show(live(a, func() bool { return pp.writing }), func() { ui.Spinner() })
				})
			})

			ui.Column().Style(style.Gap(8)).Children(func() {
				a.prDetailFactRow("Branch", func() {
					ui.Text(func() string { return d().HeadBranch + " → " + d().BaseBranch }).
						Style(textSmall, style.SingleLine(true), style.MinWidth(0), style.Shrink(1)).TruncateMiddle()
				})
				a.prDetailFactRow("Changes", func() {
					ui.Row().Style(style.Gap(8), style.Align(style.Center), style.Wrap(true)).Children(func() {
						ui.Text(func() string { n := d().ChangedFiles; return fmt.Sprintf("%d file%s", n, plural(n)) }).
							Style(textSmall, style.NoWrap(true))
						optional(count("+", func() int { return d().Additions }), style.Font(monoFont), style.TextColor(style.Palette.Success))
						optional(count("-", func() int { return d().Deletions }), style.Font(monoFont), style.TextColor(style.Palette.Danger))
						optional(func() string { return mergeabilityLabel(d().Mergeability) },
							style.TextColor(func() style.Color { return mergeabilityColor(d().Mergeability) }), style.NoWrap(true))
					})
				})
				a.prReviewers(e, pp, projectID, d)
				ui.Show(func() bool { return len(d().Checks) > 0 }, func() {
					a.prDetailFactRow("Checks", func() {
						ui.For(func() []checkLine { return checkLines(d().Checks) }, func(ck checkLine) int { return ck.index },
							func(ck checkLine) { a.prCheckRow(e, pp, projectID, ck) })
					})
				})
				a.prLabels(e, pp, projectID, d)
			})

			a.prActionControls(e, pp, projectID, d)

			body := func() string { return d().Body }
			ui.Show(func() bool { return strings.TrimSpace(body()) != "" }, func() {
				ui.Column().Style(style.Gap(8)).Children(func() {
					sectionLabel("Description")
					a.markdownView(body, &a.md, nil)
				})
			})

			a.prThreads(e, pp, projectID, d)
			a.prConversation(pp)
			a.prReviewComposer(e, pp, projectID, d)
		})
	})
}

// prActionControls renders the pull-request actions the viewer may run (view
// changes, close, reopen, mark ready/draft). Merge lives in the pinned bottom bar.
func (a *App) prActionControls(e *Env, pp *prPanel, projectID string, d func() *prDetail) {
	canDiff := func() bool { return d().Capabilities.Diff }
	actions := func() []string {
		return slices.DeleteFunc([]string{"ready", "draft", "close", "reopen"}, func(act string) bool { return !d().canAct(act) })
	}
	ui.Show(func() bool { return canDiff() || len(actions()) > 0 }, func() {
		ui.Row().Style(style.Gap(8), style.Align(style.Center), style.Wrap(true)).Children(func() {
			ui.Show(canDiff, func() {
				normalButton("View changes").OnClick(a.do(func() {
					pp.tab.Set(1)
					a.showPRTab(e, projectID)
				}))
			})
			ui.For(actions, func(act string) string { return act }, func(act string) {
				normalButton(actionLabel(act)).Disabled(live(a, func() bool { return pp.writing })).
					OnClick(a.do(func() { a.runPRAction(e, projectID, act, "") }))
			})
		})
	})
}

// prMergeControl is the merge button; with more than one method it opens a
// picker, otherwise it merges with the only method.
func (a *App) prMergeControl(e *Env, pp *prPanel, projectID string, d func() *prDetail, primary func() bool) {
	writing := live(a, func() bool { return pp.writing })
	ui.DynamicOn(func() string {
		isMain := "0"
		if primary() {
			isMain = "1"
		}
		return isMain + ":" + strings.Join(d().mergeMethods(), " ")
	}, func(state string) {
		isMain, joined, _ := strings.Cut(state, ":")
		btn := normalButton[string]
		if isMain == "1" {
			btn = mainButton[string]
		}
		methods := strings.Fields(joined)
		if len(methods) == 1 {
			btn("Merge").Disabled(writing).
				OnClick(a.do(func() { a.runPRAction(e, projectID, "merge", methods[0]) }))
			return
		}
		anchor := btn("Merge…").Disabled(writing).
			OnClick(func() { pp.mergeMenuOpen.Set(!pp.mergeMenuOpen.Peek()) })
		popover(anchor, pp.mergeMenuOpen, 240, ui.Placement{Side: ui.SideTop, Align: style.End, Offset: 6}, func() {
			for _, method := range methods {
				textRow(mergeMethodLabel(method)).Key("mm-" + method).OnClick(a.do(func() {
					pp.mergeMenuOpen.Set(false)
					a.runPRAction(e, projectID, "merge", method)
				}))
			}
		})
	})
}

// prReviewComposer offers the review verdicts the viewer may submit, with an
// optional body.
func (a *App) prReviewComposer(e *Env, pp *prPanel, projectID string, d func() *prDetail) {
	verdicts := func() []string { return d().offeredVerdicts() }
	writing := live(a, func() bool { return pp.writing })
	open := live(a, func() bool { return pp.reviewOpen })
	ui.Show(func() bool { return len(verdicts()) > 0 }, func() {
		ui.Column().Style(style.Gap(8)).Children(func() {
			ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
				sectionLabel("Review")
				ui.Spacer()
				ui.Show(open, func() {}, func() {
					normalButton("Add a review").Disabled(writing).OnClick(a.do(func() {
						pp.reviewOpen = true
						if pp.reviewVerdictIdx >= len(verdicts()) {
							pp.reviewVerdictIdx = 0
						}
					}))
				})
			})
			ui.Show(open, func() {
				a.prLineDrafts(pp, d)
				areaField(pp.reviewBody).
					Placeholder("Leave a review comment (optional)…").Lines(2, 8).Disabled(writing)
				ui.Row().Style(style.Gap(8), style.Align(style.Center), style.Wrap(true)).Children(func() {
					ui.Spacer()
					quietButton("Cancel").Disabled(writing).OnClick(a.do(func() { pp.reviewOpen = false }))
					ui.For(func() []string { return approveLast(verdicts()) }, func(v string) string { return v }, func(verdict string) {
						button := normalButton[string]
						if verdict == "approve" {
							button = mainButton[string]
						}
						button(verdictLabel(verdict)).Disabled(func() bool {
							return writing() || !d().reviewSays(verdict, pp.reviewBody.Get(), pp.draft.count())
						}).OnClick(a.do(func() { a.submitPRReview(e, projectID, verdict, pp.reviewBody.Peek()) }))
					})
				})
			})
		})
	})
}

// prBottomBar pins the comment box and merge action to the bottom of the PR detail.
func (a *App) prBottomBar(e *Env, pp *prPanel, projectID string, d func() *prDetail) {
	canComment := func() bool { return d().canComment() }
	canMerge := func() bool { return d().canAct("merge") }
	writing := live(a, func() bool { return pp.writing })
	primary := live(a, func() bool { return !pp.reviewOpen && pp.replying == "" })
	ui.Show(func() bool { return canComment() || canMerge() }, func() {
		ui.Column().Style(style.Gap(8), style.Padding(12, 16), style.NoShrink(true),
			style.Background(style.Palette.Background), style.BorderWidth(1, 0, 0, 0), style.BorderColor(style.Palette.Border)).Children(func() {
			ui.Show(canComment, func() {
				areaField(pp.commentDraft).
					Placeholder("Write a comment…").Lines(2, 6).Label("Add a comment").Disabled(writing)
			})
			ui.Row().Style(style.Gap(8), style.Align(style.Center), style.Justify(style.End), style.Wrap(true)).Children(func() {
				ui.Show(canComment, func() {
					normalButton("Comment").
						Disabled(func() bool { return writing() || strings.TrimSpace(pp.commentDraft.Get()) == "" }).
						OnClick(a.do(func() { a.addPRComment(e, projectID, strings.TrimSpace(pp.commentDraft.Peek())) }))
				})
				ui.Show(canMerge, func() {
					a.prMergeControl(e, pp, projectID, d, primary)
				})
			})
		})
	})
}

// commentLine is what a comment's row shows, comparable so that a refresh
// keeps the rows of the comments that stayed the same.
type commentLine struct{ id, author, kind, path, body string }

// prConversation renders the pull request's comments timeline from its activity.
func (a *App) prConversation(pp *prPanel) {
	comments := live(a, func() []commentLine {
		if pp.activity == nil {
			return nil
		}
		inThread := pp.activity.threadComments()
		var lines []commentLine
		for _, cm := range pp.activity.Comments {
			if !inThread[cm.ID] {
				lines = append(lines, commentLine{cm.ID, cm.Author.label(), prCommentKindLabel(cm), deref(cm.Path), cm.Body})
			}
		}
		return lines
	})
	ui.Show(func() bool { return len(comments()) > 0 }, func() {
		ui.Column().Style(style.Gap(8)).Children(func() {
			ui.DynamicOn(func() int { return len(comments()) }, func(n int) { sectionLabel(fmt.Sprintf("Conversation (%d)", n)) })
			ui.For(comments, func(cm commentLine) string { return cm.id }, a.prCommentRow)
		})
	})
	ui.Show(live(a, func() bool { return pp.activity != nil && (pp.activity.CommentsCut || pp.activity.ReviewThreadsCut) }), func() {
		prNote("Some comments are left out. Open the pull request in your browser to see them all.")
	})
}

func (a *App) prCommentRow(cm commentLine) {
	ui.Column().Style(style.Gap(4), style.Padding(12), style.Radius(12), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Background(style.Palette.Surface)).Children(func() {
		ui.Row().Style(style.Gap(8), style.Align(style.Center), style.Wrap(true)).Children(func() {
			if cm.author != "" {
				ui.Text(cm.author).Style(textSmall, style.FontWeight(600), style.TextColor(style.Palette.Text))
			}
			if cm.kind != "" {
				ui.Text(cm.kind).Style(textSmall, style.TextColor(style.Palette.TextMuted), style.NoWrap(true))
			}
			if cm.path != "" {
				ui.Text(cm.path).Style(style.Font(monoFont), textSmall, style.TextColor(style.Palette.TextMuted), style.SingleLine(true), style.MaxWidth(240))
			}
		})
		if strings.TrimSpace(cm.body) != "" {
			a.markdownView(func() string { return cm.body }, &a.md, nil)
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

// checkLine is what a check's row shows. Checks may share a name, so rows
// are told apart by their place.
type checkLine struct {
	index             int
	name, status, url string
	description       string
	required          bool
}

func checkLines(checks []prCheck) []checkLine {
	var lines []checkLine
	for i, ck := range checks {
		if !ck.Placeholder {
			lines = append(lines, checkLine{i, ck.Name, ck.Status, deref(ck.URL), deref(ck.Description), ck.Required})
		}
	}
	return lines
}

func (a *App) prCheckRow(e *Env, pp *prPanel, projectID string, ck checkLine) {
	c := ui.Current()
	failed := ck.status == "failure"
	ui.Row().Style(style.Gap(8), style.Align(style.Center), style.PaddingY(4)).Children(func() {
		icon, color := checkStatusIcon(ck.status)
		ui.Icon(icon).Style(iconSize(16), style.TextColor(color))
		ui.Column().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0)).Children(func() {
			ui.Text(ck.name).Style(textControl, style.SingleLine(true))
			if failed && !blank(ck.description) {
				ui.Text(ck.description).Style(textSmall, style.TextColor(style.Palette.TextMuted))
			}
		})
		if ck.required {
			ui.Text("required").Style(textSmall, style.TextColor(style.Palette.TextMuted))
		}
		if failed {
			a.prFixMenu(e, pp, projectID, "Fix…", "Fix "+ck.name, func() []string { return []string{ck.prompt()} })
		}
		if ck.url != "" {
			iconButton(iconEye, "Open check").OnClick(func() { c.OpenURL(ck.url) })
		}
	})
}

// --- small rendering helpers -------------------------------------------------

func prStateIcon(state string, isDraft bool) ui.Element {
	color := style.Palette.Success
	switch state {
	case "merged":
		color = style.Palette.TextMuted
	case "closed":
		color = style.Palette.Danger
	}
	if isDraft {
		color = style.Palette.TextMuted
	}
	return ui.Icon(iconGitPullRequest).Style(iconSize(16), style.TextColor(color), style.NoShrink(true))
}

func prStateBadge(state string, isDraft bool) {
	label, color := "Open", style.Palette.Success
	switch state {
	case "merged":
		label, color = "Merged", style.Palette.TextMuted
	case "closed":
		label, color = "Closed", style.Palette.Danger
	}
	if isDraft {
		label = "Draft"
		color = style.Palette.TextMuted
	}
	ui.Row().Style(style.Gap(8), style.Align(style.Center), style.NoShrink(true)).Children(func() {
		ui.Box().Style(style.Width(scaled(8)), style.Height(scaled(8)), style.Radius(999), style.Background(color), style.NoShrink(true))
		ui.Text(label).Style(textSmall, style.TextColor(style.Palette.TextMuted), style.NoWrap(true))
	})
}

func prLabelChip(l prLabel) {
	color := style.Palette.TextMuted
	if l.Color != nil {
		if parsed, ok := parseHexColor(*l.Color); ok {
			color = parsed
		}
	}
	ui.Row().Style(style.Padding(4, 8), style.Radius(8), style.BorderWidth(1), style.BorderColor(color)).Children(func() {
		ui.Text(l.Name).Style(textSmall, style.TextColor(color), style.NoWrap(true))
	})
}

func checkStatusIcon(status string) (*ui.SVG, style.Color) {
	switch status {
	case "success":
		return iconCheck, style.Palette.Success
	case "failure", "action-required":
		return iconX, style.Palette.Danger
	case "cancelled", "skipped", "neutral":
		return iconX, style.Palette.TextMuted
	default: // pending
		return iconRefresh, style.Palette.Warning
	}
}

func reviewDecisionLabel(d string) string {
	switch d {
	case "approved":
		return "Approved"
	case "changes-requested":
		return "Changes requested"
	case "review-required":
		return "Needs review"
	}
	return ""
}

func mergeabilityLabel(m string) string {
	if m == "conflicting" {
		return "conflicts"
	}
	return ""
}

func mergeabilityColor(m string) style.Color {
	if m == "conflicting" {
		return style.Palette.Danger
	}
	return style.Palette.TextMuted
}

// deref is s's string, "" for nil.
func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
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

// approveLast is the verdicts with approving, the main button, at the end.
func approveLast(verdicts []string) []string {
	out := slices.Clone(verdicts)
	slices.SortStableFunc(out, func(a, b string) int {
		rank := func(v string) int {
			if v == "approve" {
				return 1
			}
			return 0
		}
		return rank(a) - rank(b)
	})
	return out
}
