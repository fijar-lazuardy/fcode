package app

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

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
func (a *App) prBadge(c *ui.Context, e *Env, projectID string) {
	if projectID == "" {
		return
	}
	t := c.Theme()
	pp := a.getPRPanel(e, projectID)

	b := ui.ButtonBase(c).Label("Pull requests").Tooltip("Pull requests").Padding(5).Radius(6)
	if pp.open {
		b.Background(t.SurfacePressed)
	} else if b.Hovered() {
		b.Background(t.SurfaceHover)
	}
	b.Children(func() {
		ui.Icon(c, iconGitPullRequest).FontSize(15).TextColor(t.TextMuted)
	})
	if b.Clicked() {
		pp.open = !pp.open
		if pp.open {
			a.loadPRList(e, projectID)
		}
	}
	a.prPopover(c, e, pp, projectID, b)
}

func (a *App) prPopover(c *ui.Context, e *Env, pp *prPanel, projectID string, anchor ui.Element) {
	p := ui.PopoverBase(c.Key("pr-panel"), anchor, &pp.open, func(panel ui.Element) {
		panel.Margin(6, 0, 0, 0).Width(540).MaxWidth(720)
		card(c.Key("pr-panel-card")).Gap(10).Padding(12, 14).Children(func() {
			if pp.selected != nil {
				a.prDetailView(c, e, pp, projectID)
			} else {
				a.prListView(c, e, pp, projectID)
			}
		})
	})
	if p.Dismissed() {
		pp.open = false
	}
}

func (a *App) prListView(c *ui.Context, e *Env, pp *prPanel, projectID string) {
	t := c.Theme()
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Icon(c, iconGitPullRequest).FontSize(14).TextColor(t.TextMuted)
		ui.Text(c, "Pull requests").FontWeight(600).FontSize(13)
		ui.Spacer(c)
		if pp.loading {
			ui.Spinner(c)
		}
		if iconButton(c, iconRefresh, "Refresh").Clicked() {
			pp.entries = nil
			a.loadPRList(e, projectID)
		}
		if iconButton(c, iconX, "Close").Clicked() {
			pp.open = false
		}
	})

	if segmented(c.Key("pr-state"), &pp.stateIdx, "Open", "All", "Closed", "Merged").Label("Filter").Changed() {
		pp.entries = nil
		a.loadPRList(e, projectID)
	}

	a.prAuthorFilter(c, e, pp, projectID)

	if pp.err != "" {
		ui.Text(c, pp.err).Wrap().FontSize(12).TextColor(t.Danger)
		return
	}

	configured := false
	for _, pr := range pp.providers {
		if pr.Configured {
			configured = true
		}
	}
	if !pp.loading && len(pp.providers) > 0 && !configured {
		ui.Text(c, "No source control provider is configured for this project.").
			Wrap().FontSize(12).TextColor(t.TextMuted)
		return
	}
	if !pp.loading && len(pp.entries) == 0 {
		ui.Text(c, "No pull requests.").FontSize(12).TextColor(t.TextMuted)
		return
	}

	list := a.listState("pr-list-" + projectID)
	list.FollowEnd = false
	ui.List(c.Key("pr-entries"), list, len(pp.entries), func(i int) {
		a.prEntryRow(c, e, pp, projectID, pp.entries[i])
	}).MaxHeight(420).Gap(2)
}

// prAuthorFilter renders the "who opened the PR" control in the top bar: an
// anchored button showing the current choice, opening a picker of Anyone, Mine
// and every author who has opened a PR in the project.
func (a *App) prAuthorFilter(c *ui.Context, e *Env, pp *prPanel, projectID string) {
	t := c.Theme()
	label := "Anyone"
	if pp.authorLogin == "@me" {
		label = "Mine"
	} else if pp.authorLogin != "" {
		label = pp.authorLabel
	}
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Text(c, "Author").FontSize(12).TextColor(t.TextMuted)
		anchor := ui.ButtonBase(c.Key("pr-author-anchor")).Label(label).
			Padding(5, 8).Radius(8).Gap(6).AlignItems(ui.Center)
		if anchor.Hovered() {
			anchor.Background(t.SurfaceHover)
		}
		anchor.Children(func() {
			ui.Text(c, label).FontSize(12).NoWrap()
			ui.Icon(c, iconChevron).FontSize(12).TextColor(t.TextMuted)
		})
		if anchor.Clicked() {
			pp.authorPickerOpen = !pp.authorPickerOpen
			if pp.authorPickerOpen {
				a.loadPRAuthors(e, projectID)
			}
		}
		a.prAuthorPicker(c, e, pp, projectID, anchor)
	})
}

func (a *App) prAuthorPicker(c *ui.Context, e *Env, pp *prPanel, projectID string, anchor ui.Element) {
	if !pp.authorPickerOpen {
		return
	}
	t := c.Theme()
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
		r := menuRow(c, key, lbl)
		r.Children(func() {
			ui.Text(c, lbl).FontSize(12).NoWrap().Grow(1)
			if pp.authorLogin == login {
				ui.Icon(c, iconCheck).FontSize(14)
			}
		})
		if r.Clicked() {
			choose(login, lbl)
		}
	}
	ui.PopoverBase(c.Key("pr-author-pop"), anchor, &pp.authorPickerOpen, func(panel ui.Element) {
		panel.Margin(4, 0, 0, 0).Width(240)
		card(c.Key("pr-author-card")).Gap(2).Padding(6).Children(func() {
			row("pr-author-any", "", "Anyone")
			row("pr-author-me", "@me", "Mine")
			if pp.authorsLoading {
				ui.Row(c).Gap(6).Padding(6).AlignItems(ui.Center).Children(func() {
					ui.Spinner(c)
					ui.Text(c, "Loading…").FontSize(12).TextColor(t.TextMuted)
				})
			}
			if len(pp.authors) > 0 {
				sc := ui.Scroll(c)
				sc.MaxHeight(260)
				sc.Children(func() {
					for i := range pp.authors {
						ac := pp.authors[i]
						row("pr-author-"+ac.Login, ac.Login, ac.label())
					}
				})
			}
		})
	})
}

func (a *App) prEntryRow(c *ui.Context, e *Env, pp *prPanel, projectID string, entry prListEntry) {
	t := c.Theme()
	b := ui.ButtonBase(c.Key(fmt.Sprintf("pr-%d", entry.Number))).Label(entry.Title).
		Padding(8, 10).Radius(8).Gap(8).AlignItems(ui.Start).Justify(ui.Start)
	if b.Hovered() {
		b.Background(t.SurfaceHover)
	}
	b.Children(func() {
		prStateIcon(c, entry.State, entry.IsDraft)
		ui.Column(c).Gap(3).Grow(1).Children(func() {
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				ui.Text(c, fmt.Sprintf("#%d", entry.Number)).FontSize(11).TextColor(t.TextMuted)
				ui.Text(c, entry.Title).FontSize(12).FontWeight(500).Grow(1).NoWrap().Ellipsis("…")
			})
			ui.Row(c).Gap(8).AlignItems(ui.Center).Wrap().Children(func() {
				if author := entry.Author.label(); author != "" {
					ui.Text(c, author).FontSize(10).TextColor(pal(c).subtle).NoWrap()
				}
				if entry.ChecksState != "" {
					prChecksStateBadge(c, entry.ChecksState)
				}
				if label := reviewDecisionLabel(entry.ReviewDecision); label != "" {
					ui.Text(c, label).FontSize(10).TextColor(reviewDecisionColor(t, entry.ReviewDecision)).NoWrap()
				}
				if entry.Additions > 0 {
					ui.Text(c, fmt.Sprintf("+%d", entry.Additions)).FontSize(10).TextColor(t.Success)
				}
				if entry.Deletions > 0 {
					ui.Text(c, fmt.Sprintf("-%d", entry.Deletions)).FontSize(10).TextColor(t.Danger)
				}
				for _, l := range entry.Labels {
					prLabelChip(c, l)
				}
			})
		})
	})
	if b.Clicked() {
		a.loadPRDetail(e, projectID, entry)
	}
}

func (a *App) prDetailView(c *ui.Context, e *Env, pp *prPanel, projectID string) {
	t := c.Theme()
	entry := pp.selected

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
			pp.selected = nil
			pp.detail = nil
		}
		ui.Spacer(c)
		if pp.detailLoading {
			ui.Spinner(c)
		}
		url := entry.URL
		if pp.detail != nil {
			url = pp.detail.URL
		}
		if url != "" {
			if openBtn := iconButton(c, iconEye, "Open in browser"); openBtn.Clicked() {
				c.OpenURL(url)
			}
		}
		if iconButton(c, iconX, "Close").Clicked() {
			pp.open = false
		}
	})

	if pp.detailErr != "" {
		ui.Text(c, pp.detailErr).Wrap().FontSize(12).TextColor(t.Danger)
		return
	}
	d := pp.detail
	if d == nil {
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			prStateIcon(c, entry.State, entry.IsDraft)
			ui.Text(c, fmt.Sprintf("#%d  %s", entry.Number, entry.Title)).FontSize(13).FontWeight(600).Wrap()
		})
		return
	}

	ui.Scroll(c).MaxHeight(440).Children(func() {
		ui.Column(c).Gap(10).Padding(0, 2).Children(func() {
			ui.Row(c).Gap(6).AlignItems(ui.Start).Children(func() {
				prStateIcon(c, d.State, d.IsDraft)
				ui.Text(c, fmt.Sprintf("#%d  %s", d.Number, d.Title)).FontSize(14).FontWeight(600).Wrap().Grow(1)
			})

			// Metadata line
			ui.Row(c).Gap(10).AlignItems(ui.Center).Wrap().Children(func() {
				prStateBadge(c, d.State, d.IsDraft)
				if author := d.Author.label(); author != "" {
					ui.Text(c, "by "+author).FontSize(11).TextColor(t.TextMuted).NoWrap()
				}
				ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
					ui.Icon(c, iconGitBranch).FontSize(11).TextColor(t.TextMuted)
					ui.Text(c, d.HeadBranch+" → "+d.BaseBranch).FontSize(11).TextColor(t.TextMuted).NoWrap().Ellipsis("…").MaxWidth(260)
				})
			})

			ui.Row(c).Gap(10).AlignItems(ui.Center).Wrap().Children(func() {
				ui.Text(c, fmt.Sprintf("%d file%s changed", d.ChangedFiles, plural(d.ChangedFiles))).FontSize(11).TextColor(t.TextMuted)
				if d.Additions > 0 {
					ui.Text(c, fmt.Sprintf("+%d", d.Additions)).FontSize(11).TextColor(t.Success)
				}
				if d.Deletions > 0 {
					ui.Text(c, fmt.Sprintf("-%d", d.Deletions)).FontSize(11).TextColor(t.Danger)
				}
				if m := mergeabilityLabel(d.Mergeability); m != "" {
					ui.Text(c, m).FontSize(11).TextColor(mergeabilityColor(t, d.Mergeability)).NoWrap()
				}
				if pp.writing {
					ui.Spinner(c)
				}
			})

			a.prActionControls(c, e, pp, projectID, d)

			if len(d.Labels) > 0 {
				ui.Row(c).Gap(6).AlignItems(ui.Center).Wrap().Children(func() {
					for _, l := range d.Labels {
						prLabelChip(c, l)
					}
				})
			}

			if len(d.Reviewers) > 0 {
				ui.Column(c).Gap(4).Children(func() {
					sectionLabel(c, "Reviewers")
					ui.Row(c).Gap(8).AlignItems(ui.Center).Wrap().Children(func() {
						for i := range d.Reviewers {
							ui.Text(c, d.Reviewers[i].label()).FontSize(11).TextColor(t.Text).NoWrap()
						}
					})
				})
			}

			if len(d.Checks) > 0 {
				ui.Column(c).Gap(4).Children(func() {
					sectionLabel(c, "Checks")
					for _, ck := range d.Checks {
						a.prCheckRow(c, ck)
					}
				})
			}

			if strings.TrimSpace(d.Body) != "" {
				ui.Column(c).Gap(4).Children(func() {
					sectionLabel(c, "Description")
					ui.Column(c).Padding(8, 10).Radius(8).Background(t.SurfaceHover).Children(func() {
						markdown.View(c, d.Body, &a.md)
					})
				})
			}

			a.prConversation(c, pp, d)

			if pp.writeErr != "" {
				ui.Text(c, pp.writeErr).Wrap().FontSize(12).TextColor(t.Danger)
			}

			a.prReviewComposer(c, e, pp, projectID, d)
			a.prCommentBox(c, e, pp, projectID, d)
		})
	})
}

// prActionControls renders the pull-request actions the viewer may run (merge,
// close, reopen, mark ready/draft). Merge gets a method picker.
func (a *App) prActionControls(c *ui.Context, e *Env, pp *prPanel, projectID string, d *prDetail) {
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
	ui.Row(c).Gap(8).AlignItems(ui.Center).Wrap().Children(func() {
		if merge {
			a.prMergeControl(c, e, pp, projectID, d)
		}
		for _, action := range others {
			act := action
			if ui.Button(c, actionLabel(act)).Disabled(pp.writing).Clicked() {
				a.runPRAction(e, projectID, act, "")
			}
		}
	})
}

// prMergeControl is the merge button; with more than one method it opens a
// picker, otherwise it merges with the only method.
func (a *App) prMergeControl(c *ui.Context, e *Env, pp *prPanel, projectID string, d *prDetail) {
	methods := d.mergeMethods()
	if len(methods) == 1 {
		if ui.PrimaryButton(c, "Merge").Disabled(pp.writing).Clicked() {
			a.runPRAction(e, projectID, "merge", methods[0])
		}
		return
	}
	anchor := ui.PrimaryButton(c, "Merge…").Disabled(pp.writing)
	if anchor.Clicked() {
		pp.mergeMenuOpen = !pp.mergeMenuOpen
	}
	ui.PopoverBase(c.Key("pr-merge-pop"), anchor, &pp.mergeMenuOpen, func(panel ui.Element) {
		panel.Margin(4, 0, 0, 0).Width(240)
		card(c.Key("pr-merge-card")).Gap(2).Padding(6).Children(func() {
			for _, m := range methods {
				method := m
				if menuRow(c, "mm-"+method, mergeMethodLabel(method)).Clicked() {
					pp.mergeMenuOpen = false
					a.runPRAction(e, projectID, "merge", method)
				}
			}
		})
	})
}

// prReviewComposer offers the review verdicts the viewer may submit, with an
// optional body.
func (a *App) prReviewComposer(c *ui.Context, e *Env, pp *prPanel, projectID string, d *prDetail) {
	verdicts := d.offeredVerdicts()
	if len(verdicts) == 0 {
		return
	}
	ui.Column(c).Gap(6).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			sectionLabel(c, "Review")
			ui.Spacer(c)
			if !pp.reviewOpen {
				if ui.Button(c, "Add a review").Disabled(pp.writing).Clicked() {
					pp.reviewOpen = true
					if pp.reviewVerdictIdx >= len(verdicts) {
						pp.reviewVerdictIdx = 0
					}
				}
			}
		})
		if !pp.reviewOpen {
			return
		}
		ui.TextAreaBase(c.Key("pr-review-body"), &pp.reviewBody).
			Placeholder("Leave a review comment (optional)…").Lines(2, 8).Disabled(pp.writing)
		ui.Row(c).Gap(8).AlignItems(ui.Center).Wrap().Children(func() {
			ui.Spacer(c)
			if ui.Button(c, "Cancel").Disabled(pp.writing).Clicked() {
				pp.reviewOpen = false
			}
			for _, v := range verdicts {
				verdict := v
				label := verdictLabel(verdict)
				disabled := pp.writing
				if verdict == "comment" && strings.TrimSpace(pp.reviewBody) == "" {
					disabled = true // a plain comment review needs a body
				}
				var btn ui.Element
				if verdict == "approve" {
					btn = ui.PrimaryButton(c, label)
				} else {
					btn = ui.Button(c, label)
				}
				if btn.Disabled(disabled).Clicked() {
					a.submitPRReview(e, projectID, verdict, pp.reviewBody)
				}
			}
		})
	})
}

// prCommentBox posts a conversation comment on the pull request.
func (a *App) prCommentBox(c *ui.Context, e *Env, pp *prPanel, projectID string, d *prDetail) {
	if !d.canComment() {
		return
	}
	ui.Column(c).Gap(6).Children(func() {
		sectionLabel(c, "Add a comment")
		ui.TextAreaBase(c.Key("pr-comment-draft"), &pp.commentDraft).
			Placeholder("Write a comment…").Lines(2, 8).Disabled(pp.writing)
		ui.Row(c).Children(func() {
			ui.Spacer(c)
			if ui.PrimaryButton(c, "Comment").
				Disabled(pp.writing || strings.TrimSpace(pp.commentDraft) == "").Clicked() {
				a.addPRComment(e, projectID, strings.TrimSpace(pp.commentDraft))
			}
		})
	})
}

// prConversation renders the pull request's comments timeline from its activity.
func (a *App) prConversation(c *ui.Context, pp *prPanel, d *prDetail) {
	act := pp.activity
	if act == nil || len(act.Comments) == 0 {
		return
	}
	ui.Column(c).Gap(6).Children(func() {
		sectionLabel(c, fmt.Sprintf("Conversation (%d)", len(act.Comments)))
		for i := range act.Comments {
			a.prCommentRow(c, act.Comments[i])
		}
	})
}

func (a *App) prCommentRow(c *ui.Context, cm prComment) {
	t := c.Theme()
	ui.Column(c.Key("pr-cmt-"+cm.ID)).Gap(3).Padding(8, 10).Radius(8).Background(t.SurfaceHover).Children(func() {
		ui.Row(c).Gap(6).AlignItems(ui.Center).Wrap().Children(func() {
			if author := cm.Author.label(); author != "" {
				ui.Text(c, author).FontSize(11).FontWeight(600).TextColor(t.Text)
			}
			if label := prCommentKindLabel(cm); label != "" {
				ui.Text(c, label).FontSize(10).TextColor(t.TextMuted).NoWrap()
			}
			if cm.Path != nil && *cm.Path != "" {
				ui.Text(c, *cm.Path).FontSize(10).TextColor(pal(c).subtle).NoWrap().Ellipsis("…").MaxWidth(240)
			}
		})
		if strings.TrimSpace(cm.Body) != "" {
			markdown.View(c, cm.Body, &a.md)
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

func (a *App) prCheckRow(c *ui.Context, ck prCheck) {
	t := c.Theme()
	if ck.Placeholder {
		return
	}
	ui.Row(c.Key("check-"+ck.Name)).Gap(8).AlignItems(ui.Center).Padding(3, 4).Children(func() {
		icon, color := checkStatusIcon(t, ck.Status)
		ui.Icon(c, icon).FontSize(13).TextColor(color)
		ui.Text(c, ck.Name).FontSize(12).Grow(1).NoWrap().Ellipsis("…")
		if ck.Required {
			ui.Text(c, "required").FontSize(10).TextColor(pal(c).subtle)
		}
		if ck.URL != nil && *ck.URL != "" {
			if b := iconButton(c, iconEye, "Open check"); b.Clicked() {
				c.OpenURL(*ck.URL)
			}
		}
	})
}

// --- small rendering helpers -------------------------------------------------

func prStateIcon(c *ui.Context, state string, isDraft bool) {
	t := c.Theme()
	color := t.Success
	switch state {
	case "merged":
		color = t.Accent
	case "closed":
		color = t.Danger
	}
	if isDraft {
		color = t.TextMuted
	}
	ui.Icon(c, iconGitPullRequest).FontSize(14).TextColor(color)
}

func prStateBadge(c *ui.Context, state string, isDraft bool) {
	t := c.Theme()
	label, color := "Open", t.Success
	switch state {
	case "merged":
		label, color = "Merged", t.Accent
	case "closed":
		label, color = "Closed", t.Danger
	}
	if isDraft {
		label = "Draft"
		color = t.TextMuted
	}
	ui.Row(c).Padding(2, 8).Radius(999).Background(tintOf(color)).Children(func() {
		ui.Text(c, label).FontSize(10).FontWeight(600).TextColor(color)
	})
}

func prChecksStateBadge(c *ui.Context, state string) {
	t := c.Theme()
	label, color := state, t.TextMuted
	switch state {
	case "passing":
		label, color = "checks pass", t.Success
	case "failing":
		label, color = "checks fail", t.Danger
	case "pending":
		label, color = "checks running", t.Warning
	}
	ui.Text(c, label).FontSize(10).TextColor(color).NoWrap()
}

func prLabelChip(c *ui.Context, l prLabel) {
	t := c.Theme()
	color := t.TextMuted
	if l.Color != nil {
		if parsed, ok := parseHexColor(*l.Color); ok {
			color = parsed
		}
	}
	ui.Row(c.Key("lbl-"+l.Name)).Padding(1, 7).Radius(999).Border(1, color).Children(func() {
		ui.Text(c, l.Name).FontSize(10).TextColor(color).NoWrap()
	})
}

func checkStatusIcon(t *ui.Theme, status string) (*ui.SVG, ui.Color) {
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

func reviewDecisionColor(t *ui.Theme, d string) ui.Color {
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

func mergeabilityColor(t *ui.Theme, m string) ui.Color {
	if m == "conflicting" {
		return t.Danger
	}
	return t.TextMuted
}

// tintOf makes a faint fill from a foreground color for badges. A fresh Color
// is built rather than copying fields, since Color caches a wide-gamut value.
func tintOf(c ui.Color) ui.Color {
	return ui.RGBA(c.R, c.G, c.B, 0.14)
}

// parseHexColor parses "#rrggbb" or "rrggbb" into a ui.Color.
func parseHexColor(s string) (ui.Color, bool) {
	s = strings.TrimPrefix(strings.TrimSpace(s), "#")
	if len(s) != 6 {
		return ui.Color{}, false
	}
	var r, g, b int
	if _, err := fmt.Sscanf(s, "%02x%02x%02x", &r, &g, &b); err != nil {
		return ui.Color{}, false
	}
	return ui.RGBA(uint8(r), uint8(g), uint8(b), 1), true
}
