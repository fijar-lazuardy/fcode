package app

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/fcode/desktop/internal/session"
)

// gitPanel holds the git operations state for a thread's workspace.
type gitPanel struct {
	open    bool
	loading bool
	running bool
	err     string
	result  string

	// vcs status fields
	isRepo         bool
	refName        string
	hasChanges     bool
	fileCount      int
	insertions     int
	deletions      int
	hasUpstream    bool
	aheadCount     int
	behindCount    int
	prURL          string
	prNumber       int
	sourceProvider string

	// user input
	commitMsg string
}

// vcsStatusResult matches the JSON shape of VcsRefreshStatusResult.
type vcsStatusResult struct {
	IsRepo                bool    `json:"isRepo"`
	RefName               *string `json:"refName"`
	HasWorkingTreeChanges bool    `json:"hasWorkingTreeChanges"`
	WorkingTree           struct {
		Files      []struct{} `json:"files"`
		Insertions int        `json:"insertions"`
		Deletions  int        `json:"deletions"`
	} `json:"workingTree"`
	HasUpstream    bool `json:"hasUpstream"`
	AheadCount     int  `json:"aheadCount"`
	BehindCount    int  `json:"behindCount"`
	SourceControlProvider *struct {
		Kind string `json:"kind"`
		Name string `json:"name"`
	} `json:"sourceControlProvider"`
	Pr *struct {
		Number int    `json:"number"`
		URL    string `json:"url"`
		Title  string `json:"title"`
		State  string `json:"state"`
	} `json:"pr"`
}

// gitRunResult matches the JSON shape of GitRunStackedActionResult.
type gitRunResult struct {
	Action string `json:"action"`
	Branch struct {
		Status string  `json:"status"`
		Name   *string `json:"name"`
	} `json:"branch"`
	Commit struct {
		Status    string  `json:"status"`
		CommitSha *string `json:"commitSha"`
		Subject   *string `json:"subject"`
	} `json:"commit"`
	Push struct {
		Status string  `json:"status"`
		Branch *string `json:"branch"`
	} `json:"push"`
	Pr struct {
		Status string  `json:"status"`
		URL    *string `json:"url"`
		Number *int    `json:"number"`
		Title  *string `json:"title"`
	} `json:"pr"`
	Toast struct {
		Title       string `json:"title"`
		Description string `json:"description"`
	} `json:"toast"`
}

func (a *App) gitPanelKey(e *Env) string {
	return e.ID() + "/" + a.threadID + "/git"
}

func (a *App) getGitPanel(e *Env) *gitPanel {
	key := a.gitPanelKey(e)
	if a.gitPanels == nil {
		a.gitPanels = map[string]*gitPanel{}
	}
	gp := a.gitPanels[key]
	if gp == nil {
		gp = &gitPanel{}
		a.gitPanels[key] = gp
	}
	return gp
}

func (a *App) loadGitStatus(e *Env, cwd string) {
	gp := a.getGitPanel(e)
	if gp.loading || cwd == "" {
		return
	}
	gp.loading = true
	gp.err = ""
	later(a, func(ctx context.Context) (vcsStatusResult, error) {
		var res vcsStatusResult
		raw, err := e.backend.Call(ctx, "vcs.refreshStatus", map[string]any{"cwd": cwd})
		if err == nil {
			err = json.Unmarshal(raw, &res)
		}
		return res, err
	}, func(res vcsStatusResult, err error) {
		gp.loading = false
		if err != nil {
			gp.err = friendly(err)
			return
		}
		gp.isRepo = res.IsRepo
		if res.RefName != nil {
			gp.refName = *res.RefName
		} else {
			gp.refName = ""
		}
		gp.hasChanges = res.HasWorkingTreeChanges
		gp.fileCount = len(res.WorkingTree.Files)
		gp.insertions = res.WorkingTree.Insertions
		gp.deletions = res.WorkingTree.Deletions
		gp.hasUpstream = res.HasUpstream
		gp.aheadCount = res.AheadCount
		gp.behindCount = res.BehindCount
		if res.Pr != nil {
			gp.prURL = res.Pr.URL
			gp.prNumber = res.Pr.Number
		} else {
			gp.prURL = ""
			gp.prNumber = 0
		}
		if res.SourceControlProvider != nil {
			gp.sourceProvider = res.SourceControlProvider.Kind
		}
	})
}

func (a *App) runGitAction(e *Env, cwd, action string) {
	gp := a.getGitPanel(e)
	if gp.running {
		return
	}
	gp.running = true
	gp.err, gp.result = "", ""

	input := map[string]any{
		"actionId": session.NewID(),
		"cwd":      cwd,
		"action":   action,
	}
	if msg := strings.TrimSpace(gp.commitMsg); msg != "" {
		input["commitMessage"] = msg
	}
	if a.threadID != "" {
		input["threadId"] = a.threadID
	}

	later(a, func(ctx context.Context) (gitRunResult, error) {
		var res gitRunResult
		raw, err := e.backend.Call(ctx, "git.runStackedAction", input)
		if err == nil {
			err = json.Unmarshal(raw, &res)
		}
		return res, err
	}, func(res gitRunResult, err error) {
		gp.running = false
		if err != nil {
			gp.err = friendly(err)
			return
		}
		gp.result = res.Toast.Title
		if res.Toast.Description != "" {
			gp.result += " — " + res.Toast.Description
		}
		if strings.Contains(action, "commit") && res.Commit.Status == "created" {
			gp.commitMsg = ""
		}
		// Refresh status after the action
		gp.loading = false
		a.loadGitStatus(e, cwd)
	})
}

// gitBranchBadge renders the git branch indicator in the thread header.
// Called with e.mu held.
func (a *App) gitBranchBadge(c *ui.Context, e *Env, cwd string) {
	t := c.Theme()
	gp := a.getGitPanel(e)
	if !gp.isRepo && !gp.loading {
		return
	}
	label := gp.refName
	if label == "" {
		label = "git"
	}

	b := ui.ButtonBase(c).Label("Git operations").Tooltip("Git operations").Padding(4, 8).Radius(6).Gap(4).AlignItems(ui.Center)
	if gp.open {
		b.Background(t.SurfacePressed)
	} else if b.Hovered() {
		b.Background(t.SurfaceHover)
	}
	b.Children(func() {
		ui.Icon(c, iconGitBranch).FontSize(12).TextColor(t.TextMuted)
		ui.Text(c, label).FontSize(11).TextColor(t.TextMuted).NoWrap()
		if gp.hasChanges {
			ui.Box(c).Size(6, 6).Radius(3).Background(t.Warning)
		}
		if gp.aheadCount > 0 {
			ui.Text(c, fmt.Sprintf("↑%d", gp.aheadCount)).FontSize(10).TextColor(t.TextMuted)
		}
	})
	if b.Clicked() {
		gp.open = !gp.open
		if gp.open {
			a.loadGitStatus(e, cwd)
		}
	}
}

// gitActionPanel renders the expanded git operations card below the header.
// Called with e.mu held.
func (a *App) gitActionPanel(c *ui.Context, e *Env, cwd string) {
	gp := a.getGitPanel(e)
	if !gp.open || !gp.isRepo {
		return
	}
	t := c.Theme()
	ready := e.conn.Kind == session.Ready && !gp.running

	centered(c, func() {
		card(c.Key("git-panel")).Gap(10).Padding(12, 14).Margin(0, 20, 0, 20).Children(func() {
			// Header: branch info
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, iconGitBranch).FontSize(14).TextColor(t.TextMuted)
				ui.Text(c, gp.refName).FontWeight(600).FontSize(13)
				ui.Spacer(c)
				if gp.loading {
					ui.Spinner(c)
				}
				if iconButton(c, iconX, "Close git panel").Clicked() {
					gp.open = false
				}
			})

			// Status summary
			if gp.hasChanges {
				summary := fmt.Sprintf("%d changed file", gp.fileCount)
				if gp.fileCount != 1 {
					summary += "s"
				}
				if gp.insertions > 0 || gp.deletions > 0 {
					summary += fmt.Sprintf("  (+%d / -%d)", gp.insertions, gp.deletions)
				}
				ui.Text(c, summary).FontSize(12).TextColor(t.TextMuted)
			} else {
				ui.Text(c, "Working tree clean").FontSize(12).TextColor(t.Success)
			}

			// Remote status
			if gp.hasUpstream {
				var parts []string
				if gp.aheadCount > 0 {
					parts = append(parts, fmt.Sprintf("%d ahead", gp.aheadCount))
				}
				if gp.behindCount > 0 {
					parts = append(parts, fmt.Sprintf("%d behind", gp.behindCount))
				}
				if len(parts) > 0 {
					ui.Text(c, strings.Join(parts, ", ")+" of remote").FontSize(12).TextColor(t.TextMuted)
				}
			}

			// PR link
			if gp.prURL != "" {
				ui.Text(c, fmt.Sprintf("PR #%d", gp.prNumber)).FontSize(12).TextColor(t.Accent)
			}

			// Commit message input
			ui.Column(c).Gap(4).Children(func() {
				sectionLabel(c, "Commit message")
				ui.TextAreaBase(c.Key("git-commit-msg"), &gp.commitMsg).
					Placeholder("Leave empty for auto-generated message").
					Label("Commit message").Lines(2, 4)
			})

			// Action buttons
			ui.Row(c).Gap(8).AlignItems(ui.Center).Wrap().Children(func() {
				canCommit := ready && gp.hasChanges
				canPush := ready
				canPR := ready && gp.sourceProvider != ""

				if gitActionButton(c, iconGitCommit, "Commit", canCommit, gp.running).Clicked() {
					a.runGitAction(e, cwd, "commit")
				}
				if gitActionButton(c, iconUpload, "Push", canPush, gp.running).Clicked() {
					a.runGitAction(e, cwd, "push")
				}
				if gitActionButton(c, iconGitPullRequest, "Create PR", canPR, gp.running).Clicked() {
					a.runGitAction(e, cwd, "create_pr")
				}
				ui.Box(c).Width(1).Height(20).Background(t.Border)
				if gitActionButton(c, iconArrowUp, "Commit & Push", canCommit, gp.running).Clicked() {
					a.runGitAction(e, cwd, "commit_push")
				}
				if gitActionButton(c, iconGitPullRequest, "Commit, Push & PR", canCommit && gp.sourceProvider != "", gp.running).Clicked() {
					a.runGitAction(e, cwd, "commit_push_pr")
				}
			})

			// Error or result
			if gp.err != "" {
				ui.Text(c, gp.err).Wrap().FontSize(12).TextColor(t.Danger)
			}
			if gp.result != "" {
				ui.Text(c, gp.result).Wrap().FontSize(12).TextColor(t.Success)
			}
		})
	})
}

// gitActionButton is a small labeled button for git actions.
func gitActionButton(c *ui.Context, icon *ui.SVG, label string, enabled, busy bool) ui.Element {
	t := c.Theme()
	b := ui.ButtonBase(c).Label(label).Tooltip(label).Padding(6, 10).Radius(8).Gap(6).AlignItems(ui.Center).Disabled(!enabled)
	fg := t.TextMuted
	if enabled {
		fg = t.Text
		if b.Hovered() {
			b.Background(t.SurfaceHover)
		}
	}
	b.Border(1, t.Border)
	b.Children(func() {
		if busy {
			ui.Spinner(c)
		} else {
			ui.Icon(c, icon).FontSize(14).TextColor(fg)
		}
		ui.Text(c, label).FontSize(12).TextColor(fg)
	})
	return b
}
