package app

import (
	"context"
	"encoding/json"
	"fmt"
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
	loadState string // the list state the current entries were fetched for

	// detail view: non-empty selected opens the detail of entries[selected-1-equivalent]
	selected      *prListEntry
	detail        *prDetail
	detailLoading bool
	detailErr     string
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

// loadPRList fetches the project's pull requests for the chosen state filter.
// Never takes e.mu, so the view may call it while holding it.
func (a *App) loadPRList(e *Env, projectID string) {
	pp := a.getPRPanel(e, projectID)
	wantState := prStateFilters[pp.stateIdx]
	if pp.loading || (pp.loadState == wantState && pp.entries != nil) {
		return
	}
	pp.loading = true
	pp.err = ""
	later(a, func(ctx context.Context) (prListResult, error) {
		var res prListResult
		raw, err := e.backend.Call(ctx, "pullRequests.list", map[string]any{
			"state":     wantState,
			"projectId": projectID,
			"limit":     100,
		})
		if err == nil {
			err = json.Unmarshal(raw, &res)
		}
		return res, err
	}, func(res prListResult, err error) {
		pp.loading = false
		if err != nil {
			pp.err = friendly(err)
			return
		}
		pp.entries = res.Entries
		pp.providers = res.Providers
		pp.loadState = wantState
		if len(res.Errors) > 0 && len(res.Entries) == 0 {
			pp.err = res.Errors[0].Message
		}
	})
}

// loadPRDetail opens one pull request's detail view.
func (a *App) loadPRDetail(e *Env, projectID string, entry prListEntry) {
	pp := a.getPRPanel(e, projectID)
	pp.selected = &entry
	pp.detail = nil
	pp.detailErr = ""
	pp.detailLoading = true
	ref := map[string]any{
		"projectId":  entry.ProjectID,
		"repository": entry.Repository,
		"number":     entry.Number,
	}
	if entry.Host != "" {
		ref["host"] = entry.Host
	}
	later(a, func(ctx context.Context) (prDetail, error) {
		var res prDetail
		raw, err := e.backend.Call(ctx, "pullRequests.detail", ref)
		if err == nil {
			err = json.Unmarshal(raw, &res)
		}
		return res, err
	}, func(res prDetail, err error) {
		pp.detailLoading = false
		if err != nil {
			pp.detailErr = friendly(err)
			return
		}
		pp.detail = &res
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
			pp.loadState = ""
			a.loadPRList(e, projectID)
		}
		if iconButton(c, iconX, "Close").Clicked() {
			pp.open = false
		}
	})

	if segmented(c.Key("pr-state"), &pp.stateIdx, "Open", "All", "Closed", "Merged").Label("Filter").Changed() {
		pp.entries = nil
		pp.loadState = ""
		a.loadPRList(e, projectID)
	}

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
			})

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
		})
	})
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
