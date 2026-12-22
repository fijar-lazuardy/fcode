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
	if projectID == "" {
		return
	}

	pp := a.getPRPanel(e, projectID)

	b := ui.ButtonBase().Label("Pull requests").Tooltip("Pull requests").Style(style.Padding(5), style.Radius(6))
	// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
	if pp.open {
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		b.Background(style.Palette.SurfacePressed)
	} else if b.Hovered() {
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		b.Background(style.Palette.SurfaceHover)
	}
	b.Children(func() {
		ui.Icon(iconGitPullRequest).Style(style.FontSize(15), style.TextColor(style.Palette.TextMuted))
	})
	// TODO(mygo 1.0): this handler changes pp.open, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
	b.OnClick(func() {
		pp.open = !pp.open
		if pp.open {
			a.loadPRList(e, projectID)
		}
	})
	a.prPopover(e, pp, projectID, b)
}

func (a *App) prPopover(e *Env, pp *prPanel, projectID string, anchor ui.Element) {
	// TODO(mygo 1.0): ui.PopoverBase takes a signal in 1.0, not a pointer: keep pp.open in a *ui.Signal and pass it
	p := ui.PopoverBase(anchor, &pp.open, func(panel ui.Element) {
		// TODO(mygo 1.0): .MaxWidth is an attribute now: put s.MaxWidth(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Width is an attribute now: put s.Width(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Margin is an attribute now: put s.Margin(…) in the element's Style, given a signal or a function of the state
		panel.Margin(6, 0, 0, 0).Width(fitWindow(540)).MaxWidth(720)
		// TODO(mygo 1.0): card no longer takes a context: give the key to the element it makes with .Key
		card().Style(style.Gap(10), style.Padding(12, 14)).Children(func() {
			if pp.selected != nil {
				a.prDetailView(e, pp, projectID)
			} else {
				a.prListView(e, pp, projectID)
			}
		})
	}).Key("pr-panel")

	if p.Dismissed() {
		pp.open = false
	}
}

func (a *App) prListView(e *Env, pp *prPanel, projectID string) {
	ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
		ui.Icon(iconGitPullRequest).Style(style.FontSize(14), style.TextColor(style.Palette.TextMuted))
		ui.Text("Pull requests").Style(style.FontWeight(600), style.FontSize(13))
		ui.Spacer()
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if pp.loading {
			ui.Spinner()
		}
		// TODO(mygo 1.0): this handler changes pp.entries, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
		iconButton(iconRefresh, "Refresh").OnClick(func() {
			pp.entries = nil
			a.loadPRList(e, projectID)
		})
		// TODO(mygo 1.0): this handler changes pp.open, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
		iconButton(iconX, "Close").OnClick(func() {
			pp.open = false
		})
	})

	// TODO(mygo 1.0): segmented no longer takes a context: give the key to the element it makes with .Key
	// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
	if segmented(&pp.stateIdx, "Open", "All", "Closed", "Merged").Label("Filter").Changed() {
		pp.entries = nil
		a.loadPRList(e, projectID)
	}

	a.prAuthorFilter(e, pp, projectID)

	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if pp.err != "" {
		ui.Text(pp.err).Style(style.FontSize(12), style.TextColor(style.Palette.Danger))
		return
	}

	configured := false
	for _, pr := range pp.providers {
		if pr.Configured {
			configured = true
		}
	}
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if !pp.loading && len(pp.providers) > 0 && !configured {
		ui.Text("No source control provider is configured for this project.").
			Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
		return
	}
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if !pp.loading && len(pp.entries) == 0 {
		ui.Text("No pull requests.").Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
		return
	}

	list := a.listState("pr-list-" + projectID)
	list.FollowEnd = false
	ui.List(list, len(pp.entries), func(i int) {
		a.prEntryRow(e, pp, projectID, pp.entries[i])
	}).Key("pr-entries").
		Style(style.MaxHeight(420), style.Gap(2))
}

// prAuthorFilter renders the "who opened the PR" control in the top bar: an
// anchored button showing the current choice, opening a picker of Anyone, Mine
// and every author who has opened a PR in the project.
func (a *App) prAuthorFilter(e *Env, pp *prPanel, projectID string) {
	label := "Anyone"
	if pp.authorLogin == "@me" {
		label = "Mine"
	} else if pp.authorLogin != "" {
		label = pp.authorLabel
	}
	ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
		ui.Text("Author").Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
		anchor := ui.ButtonBase().Key("pr-author-anchor").Label(label).
			Style(style.Padding(5, 8), style.Radius(8), style.Gap(6), style.Align(style.Center))
		// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
		if anchor.Hovered() {
			// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
			anchor.Background(style.Palette.SurfaceHover)
		}
		anchor.Children(func() {
			ui.Text(label).Style(style.FontSize(12), style.NoWrap(true))
			ui.Icon(iconChevron).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
		})
		// TODO(mygo 1.0): this handler changes pp.authorPickerOpen, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
		anchor.OnClick(func() {
			pp.authorPickerOpen = !pp.authorPickerOpen
			if pp.authorPickerOpen {
				a.loadPRAuthors(e, projectID)
			}
		})
		a.prAuthorPicker(e, pp, projectID, anchor)
	})
}

func (a *App) prAuthorPicker(e *Env, pp *prPanel, projectID string, anchor ui.Element) {
	if !pp.authorPickerOpen {
		return
	}

	choose := func(login, lbl string) {
		pp.authorPickerOpen = false
		if pp.authorLogin == login {
			return
		}
		pp.authorLogin = login
		pp.authorLabel = lbl
		pp.entries = nil
		a.loadPRList(e, projectID)
	}
	row := func(key, login, lbl string) {
		r := menuRow(key, lbl)
		r.Children(func() {
			ui.Text(lbl).Style(style.FontSize(12), style.NoWrap(true), style.Grow(1))
			if pp.authorLogin == login {
				ui.Icon(iconCheck).Style(style.FontSize(14))
			}
		})
		r.OnClick(func() {
			choose(login, lbl)
		})
	}
	// TODO(mygo 1.0): ui.PopoverBase takes a signal in 1.0, not a pointer: keep pp.authorPickerOpen in a *ui.Signal and pass it
	ui.PopoverBase(anchor, &pp.authorPickerOpen, func(panel ui.Element) {
		// TODO(mygo 1.0): .Width is an attribute now: put s.Width(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Margin is an attribute now: put s.Margin(…) in the element's Style, given a signal or a function of the state
		panel.Margin(4, 0, 0, 0).Width(240)
		// TODO(mygo 1.0): card no longer takes a context: give the key to the element it makes with .Key
		card().Style(style.Gap(2), style.Padding(6)).Children(func() {
			row("pr-author-any", "", "Anyone")
			row("pr-author-me", "@me", "Mine")
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if pp.authorsLoading {
				ui.Row().Style(style.Gap(6), style.Padding(6), style.Align(style.Center)).Children(func() {
					ui.Spinner()
					ui.Text("Loading…").Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
				})
			}
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if len(pp.authors) > 0 {
				sc := ui.ScrollView()
				// TODO(mygo 1.0): .MaxHeight is an attribute now: put s.MaxHeight(…) in the element's Style, given a signal or a function of the state
				sc.MaxHeight(260)
				sc.Children(func() {
					for i := range pp.authors {
						ac := pp.authors[i]
						row("pr-author-"+ac.Login, ac.Login, ac.label())
					}
				})
			}
		})
	}).Key("pr-author-pop")

}

func (a *App) prEntryRow(e *Env, pp *prPanel, projectID string, entry prListEntry) {
	c := ui.Current()
	t := c.Theme()
	b := ui.ButtonBase().Key(fmt.Sprintf("pr-%d", entry.Number)).Label(entry.Title).
		Style(style.Padding(8, 10), style.Radius(8), style.Gap(8), style.Align(style.Start), style.Justify(style.Start))
	// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
	if b.Hovered() {
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		b.Background(style.Palette.SurfaceHover)
	}
	b.Children(func() {
		prStateIcon(entry.State, entry.IsDraft)
		ui.Column().Style(style.Gap(3), style.Grow(1)).Children(func() {
			ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
				ui.Textf("#%d", entry.Number).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
				ui.Text(entry.Title).Style(style.FontSize(12), style.FontWeight(500), style.Grow(1), style.SingleLine(true))
			})
			ui.Row().Style(style.Gap(8), style.Align(style.Center), style.Wrap(true)).Children(func() {
				if author := entry.Author.label(); author != "" {
					// TODO(mygo 1.0): .TextColor(pal().subtle) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text(author).Style(style.FontSize(10), style.TextColor(pal().subtle), style.NoWrap(true))
				}
				if entry.ChecksState != "" {
					prChecksStateBadge(entry.ChecksState)
				}
				// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				if label := reviewDecisionLabel(entry.ReviewDecision); label != "" {
					// TODO(mygo 1.0): .TextColor(reviewDecisionColor(t, entry.ReviewDecision)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text(label).Style(style.FontSize(10), style.TextColor(reviewDecisionColor(t, entry.ReviewDecision)), style.NoWrap(true))
				}
				if entry.Additions > 0 {
					ui.Textf("+%d", entry.Additions).Style(style.FontSize(10), style.TextColor(style.Palette.Success))
				}
				if entry.Deletions > 0 {
					ui.Textf("-%d", entry.Deletions).Style(style.FontSize(10), style.TextColor(style.Palette.Danger))
				}
				for _, l := range entry.Labels {
					prLabelChip(l)
				}
			})
		})
	})
	b.OnClick(func() {
		a.loadPRDetail(e, projectID, entry)
	})
}

func (a *App) prDetailView(e *Env, pp *prPanel, projectID string) {
	c := ui.Current()
	t := c.Theme()
	entry := pp.selected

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
		// TODO(mygo 1.0): this handler changes pp.selected, pp.detail, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
		back.OnClick(func() {
			pp.selected = nil
			pp.detail = nil
		})
		ui.Spacer()
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if pp.detailLoading {
			ui.Spinner()
		}
		url := entry.URL
		if pp.detail != nil {
			url = pp.detail.URL
		}
		if url != "" {
			// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … }) (left as it is: the if has an init, an else, or leaves the function)
			if openBtn := iconButton(iconEye, "Open in browser"); openBtn.Clicked() {
				c.OpenURL(url)
			}
		}
		// TODO(mygo 1.0): this handler changes pp.open, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
		iconButton(iconX, "Close").OnClick(func() {
			pp.open = false
		})
	})

	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if pp.detailErr != "" {
		ui.Text(pp.detailErr).Style(style.FontSize(12), style.TextColor(style.Palette.Danger))
		return
	}
	d := pp.detail
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if d == nil {
		ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
			prStateIcon(entry.State, entry.IsDraft)
			ui.Textf("#%d  %s", entry.Number, entry.Title).Style(style.FontSize(13), style.FontWeight(600))
		})
		return
	}

	ui.ScrollView().Style(style.MaxHeight(440)).Children(func() {
		ui.Column().Style(style.Gap(10), style.Padding(0, 2)).Children(func() {
			ui.Row().Style(style.Gap(6), style.Align(style.Start)).Children(func() {
				prStateIcon(d.State, d.IsDraft)
				ui.Textf("#%d  %s", d.Number, d.Title).Style(style.FontSize(14), style.FontWeight(600), style.Grow(1))
			})

			// Metadata line
			ui.Row().Style(style.Gap(10), style.Align(style.Center), style.Wrap(true)).Children(func() {
				prStateBadge(d.State, d.IsDraft)
				// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				if author := d.Author.label(); author != "" {
					ui.Text("by "+author).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted), style.NoWrap(true))
				}
				ui.Row().Style(style.Gap(4), style.Align(style.Center)).Children(func() {
					ui.Icon(iconGitBranch).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
					ui.Text(d.HeadBranch+" → "+d.BaseBranch).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted), style.SingleLine(true), style.MaxWidth(260))
				})
			})

			ui.Row().Style(style.Gap(10), style.Align(style.Center), style.Wrap(true)).Children(func() {
				ui.Textf("%d file%s changed", d.ChangedFiles, plural(d.ChangedFiles)).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
				// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				if d.Additions > 0 {
					ui.Textf("+%d", d.Additions).Style(style.FontSize(11), style.TextColor(style.Palette.Success))
				}
				// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				if d.Deletions > 0 {
					ui.Textf("-%d", d.Deletions).Style(style.FontSize(11), style.TextColor(style.Palette.Danger))
				}
				// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				if m := mergeabilityLabel(d.Mergeability); m != "" {
					// TODO(mygo 1.0): .TextColor(mergeabilityColor(t, d.Mergeability)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text(m).Style(style.FontSize(11), style.TextColor(mergeabilityColor(t, d.Mergeability)), style.NoWrap(true))
				}
				// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				if pp.writing {
					ui.Spinner()
				}
			})

			a.prActionControls(e, pp, projectID, d)

			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if len(d.Labels) > 0 {
				ui.Row().Style(style.Gap(6), style.Align(style.Center), style.Wrap(true)).Children(func() {
					for _, l := range d.Labels {
						prLabelChip(l)
					}
				})
			}

			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if len(d.Reviewers) > 0 {
				ui.Column().Style(style.Gap(4)).Children(func() {
					sectionLabel("Reviewers")
					ui.Row().Style(style.Gap(8), style.Align(style.Center), style.Wrap(true)).Children(func() {
						for i := range d.Reviewers {
							ui.Text(d.Reviewers[i].label()).Style(style.FontSize(11), style.TextColor(style.Palette.Text), style.NoWrap(true))
						}
					})
				})
			}

			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if len(d.Checks) > 0 {
				ui.Column().Style(style.Gap(4)).Children(func() {
					sectionLabel("Checks")
					for _, ck := range d.Checks {
						a.prCheckRow(ck)
					}
				})
			}

			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if strings.TrimSpace(d.Body) != "" {
				ui.Column().Style(style.Gap(4)).Children(func() {
					sectionLabel("Description")
					ui.Column().Style(style.Padding(8, 10), style.Radius(8), style.Background(style.Palette.SurfaceHover)).Children(func() {
						markdown.View(d.Body, &a.md)
					})
				})
			}

			a.prConversation(pp, d)

			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if pp.writeErr != "" {
				ui.Text(pp.writeErr).Style(style.FontSize(12), style.TextColor(style.Palette.Danger))
			}

			a.prReviewComposer(e, pp, projectID, d)
			a.prCommentBox(e, pp, projectID, d)
		})
	})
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
	methods := d.mergeMethods()
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if len(methods) == 1 {
		ui.PrimaryButton("Merge").Disabled(pp.writing).OnClick(func() {
			a.runPRAction(e, projectID, "merge", methods[0])
		})
		return
	}
	anchor := ui.PrimaryButton("Merge…").Disabled(pp.writing)
	// TODO(mygo 1.0): this handler changes pp.mergeMenuOpen, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
	anchor.OnClick(func() {
		pp.mergeMenuOpen = !pp.mergeMenuOpen
	})
	// TODO(mygo 1.0): ui.PopoverBase takes a signal in 1.0, not a pointer: keep pp.mergeMenuOpen in a *ui.Signal and pass it
	ui.PopoverBase(anchor, &pp.mergeMenuOpen, func(panel ui.Element) {
		// TODO(mygo 1.0): .Width is an attribute now: put s.Width(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Margin is an attribute now: put s.Margin(…) in the element's Style, given a signal or a function of the state
		panel.Margin(4, 0, 0, 0).Width(240)
		// TODO(mygo 1.0): card no longer takes a context: give the key to the element it makes with .Key
		card().Style(style.Gap(2), style.Padding(6)).Children(func() {
			for _, m := range methods {
				method := m
				textMenuRow("mm-"+method, mergeMethodLabel(method)).OnClick(func() {
					pp.mergeMenuOpen = false
					a.runPRAction(e, projectID, "merge", method)
				})
			}
		})
	}).Key("pr-merge-pop")

}

// prReviewComposer offers the review verdicts the viewer may submit, with an
// optional body.
func (a *App) prReviewComposer(e *Env, pp *prPanel, projectID string, d *prDetail) {
	verdicts := d.offeredVerdicts()
	if len(verdicts) == 0 {
		return
	}
	ui.Column().Style(style.Gap(6)).Children(func() {
		ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
			sectionLabel("Review")
			ui.Spacer()
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if !pp.reviewOpen {
				// TODO(mygo 1.0): this handler changes pp.reviewOpen, pp.reviewVerdictIdx, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
				ui.Button("Add a review").Disabled(pp.writing).OnClick(func() {
					pp.reviewOpen = true
					if pp.reviewVerdictIdx >= len(verdicts) {
						pp.reviewVerdictIdx = 0
					}
				})
			}
		})
		if !pp.reviewOpen {
			return
		}
		// TODO(mygo 1.0): ui.TextAreaBase takes a signal in 1.0, not a pointer: keep pp.reviewBody in a *ui.Signal and pass it
		ui.TextAreaBase(&pp.reviewBody).
			Placeholder("Leave a review comment (optional)…").Lines(2, 8).Key("pr-review-body").
			Disabled(pp.writing)
		ui.Row().Style(style.Gap(8), style.Align(style.Center), style.Wrap(true)).Children(func() {
			ui.Spacer()
			ui.Button("Cancel").Disabled(pp.writing).OnClick(func() {
				pp.reviewOpen = false
			})
			// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			for _, v := range verdicts {
				verdict := v
				label := verdictLabel(verdict)
				disabled := pp.writing
				if verdict == "comment" && strings.TrimSpace(pp.reviewBody) == "" {
					disabled = true // a plain comment review needs a body
				}
				var btn ui.Element
				if verdict == "approve" {
					btn = ui.PrimaryButton(label)
				} else {
					btn = ui.Button(label)
				}
				btn.Disabled(disabled).OnClick(func() {
					a.submitPRReview(e, projectID, verdict, pp.reviewBody)
				})
			}
		})
	})
}

// prCommentBox posts a conversation comment on the pull request.
func (a *App) prCommentBox(e *Env, pp *prPanel, projectID string, d *prDetail) {
	if !d.canComment() {
		return
	}
	ui.Column().Style(style.Gap(6)).Children(func() {
		sectionLabel("Add a comment")
		// TODO(mygo 1.0): ui.TextAreaBase takes a signal in 1.0, not a pointer: keep pp.commentDraft in a *ui.Signal and pass it
		ui.TextAreaBase(&pp.commentDraft).
			Placeholder("Write a comment…").Lines(2, 8).Key("pr-comment-draft").
			Disabled(pp.writing)
		ui.Row().Children(func() {
			ui.Spacer()
			ui.PrimaryButton("Comment").
				Disabled(pp.writing || strings.TrimSpace(pp.commentDraft) == "").OnClick(func() {
				a.addPRComment(e, projectID, strings.TrimSpace(pp.commentDraft))
			})
		})
	})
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
				// TODO(mygo 1.0): .TextColor(pal().subtle) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(*cm.Path).Style(style.FontSize(10), style.TextColor(pal().subtle), style.SingleLine(true), style.MaxWidth(240))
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
	c := ui.Current()
	t := c.Theme()
	if ck.Placeholder {
		return
	}
	ui.Row().Key("check-"+ck.Name).Style(style.Gap(8), style.Align(style.Center), style.Padding(3, 4)).Children(func() {
		icon, color := checkStatusIcon(t, ck.Status)
		// TODO(mygo 1.0): .TextColor(color) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Icon(icon).Style(style.FontSize(13), style.TextColor(color))
		ui.Text(ck.Name).Style(style.FontSize(12), style.Grow(1), style.SingleLine(true))
		if ck.Required {
			// TODO(mygo 1.0): .TextColor(pal().subtle) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text("required").Style(style.FontSize(10), style.TextColor(pal().subtle))
		}
		if ck.URL != nil && *ck.URL != "" {
			// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … }) (left as it is: the if has an init, an else, or leaves the function)
			if b := iconButton(iconEye, "Open check"); b.Clicked() {
				c.OpenURL(*ck.URL)
			}
		}
	})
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
