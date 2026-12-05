package app

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/fcode/desktop/internal/state"
)

// turnDiffState tracks expanded turn diffs per turn item.
type turnDiffState struct {
	expanded bool
	loading  bool
	err      string
	diff     string
	files    []checkpointFileSummary
}

type checkpointFileSummary struct {
	Path      string `json:"path"`
	Kind      string `json:"kind"`
	Additions int    `json:"additions"`
	Deletions int    `json:"deletions"`
}

// turnDiffResult matches OrchestrationGetTurnDiffResult.
type turnDiffResult struct {
	Diff         string `json:"diff"`
	Repositories []struct {
		Name         string `json:"name"`
		RelativePath string `json:"relativePath"`
		Diff         string `json:"diff"`
	} `json:"repositories"`
}

func (a *App) getTurnDiff(itemID string) *turnDiffState {
	if a.turnDiffs == nil {
		a.turnDiffs = map[string]*turnDiffState{}
	}
	td := a.turnDiffs[itemID]
	if td == nil {
		td = &turnDiffState{}
		a.turnDiffs[itemID] = td
	}
	return td
}

// loadTurnDiff loads the diff for a specific turn range.
func (a *App) loadTurnDiff(e *Env, itemID, threadID string, fromTurn, toTurn int) {
	td := a.getTurnDiff(itemID)
	if td.loading {
		return
	}
	td.loading = true
	td.err = ""
	later(a, func(ctx context.Context) (turnDiffResult, error) {
		var res turnDiffResult
		raw, err := e.backend.Call(ctx, "orchestration.getTurnDiff", map[string]any{
			"threadId":      threadID,
			"fromTurnCount": fromTurn,
			"toTurnCount":   toTurn,
		})
		if err == nil {
			err = json.Unmarshal(raw, &res)
		}
		return res, err
	}, func(res turnDiffResult, err error) {
		td.loading = false
		if err != nil {
			td.err = friendly(err)
			return
		}
		var buf strings.Builder
		if res.Diff != "" {
			buf.WriteString(res.Diff)
		}
		for _, repo := range res.Repositories {
			if repo.Diff != "" {
				buf.WriteString("\n")
				buf.WriteString(repo.Diff)
			}
		}
		td.diff = buf.String()
	})
}

// turnItemExpanded renders an expandable turn item that can show its diff.
// It wraps the standard summary line with a toggle and optional diff viewer.
func (a *App) turnItemExpanded(c *ui.Context, e *Env, it state.TurnItem) {
	t := c.Theme()

	switch it.Type {
	case "file_change":
		a.fileChangeTurnItem(c, e, it)
	case "checkpoint":
		a.checkpointTurnItem(c, e, it)
	default:
		ui.Text(c, summary(it)).NoWrap().Ellipsis("…").TextColor(t.TextMuted).FontSize(12)
	}
}

// fileChangeTurnItem renders a file_change item with expandable diff.
func (a *App) fileChangeTurnItem(c *ui.Context, e *Env, it state.TurnItem) {
	t := c.Theme()
	td := a.getTurnDiff(it.ID)

	// Extract file path from the item
	filePath := firstLine(it.Title, rawString(it.Raw, "filePath"), it.Text)

	b := ui.ButtonBase(c).Label("Edited files").Padding(2, 4).Radius(4).Gap(4).AlignItems(ui.Center).Justify(ui.Start)
	if b.Hovered() {
		b.Background(t.SurfaceHover)
	}
	b.Children(func() {
		if td.expanded {
			ui.Icon(c, iconChevron).FontSize(10).TextColor(t.TextMuted)
		} else {
			// Use a right-pointing chevron effect by rotating text
			ui.Text(c, "▸").FontSize(10).TextColor(t.TextMuted)
		}
		ui.Icon(c, iconFileDiff).FontSize(12).TextColor(t.TextMuted)
		label := "Edited files"
		if filePath != "" {
			label += ": " + filePath
		}
		ui.Text(c, label).NoWrap().Ellipsis("…").TextColor(t.TextMuted).FontSize(12)
		if it.Status != "" && it.Status != "completed" {
			ui.Text(c, "· "+it.Status).FontSize(11).TextColor(t.TextMuted)
		}

		if filePath != "" {
			if iconButton(c, iconMessageCircle, "Comment").Clicked() {
				a.prefillComposer(e, filePath)
			}
		}
	})
	if b.Clicked() {
		td.expanded = !td.expanded
	}

	if td.expanded {
		// Show inline diff info from the raw item
		a.fileChangeDetail(c, e, it)
	}
}

// fileChangeDetail renders the detail content of an expanded file_change item.
func (a *App) fileChangeDetail(c *ui.Context, e *Env, it state.TurnItem) {
	t := c.Theme()

	// Parse the raw item for diff/patch content
	var raw struct {
		Patches []struct {
			Path string `json:"path"`
			Diff string `json:"diff"`
		} `json:"patches"`
		FilePath string `json:"filePath"`
	}
	_ = json.Unmarshal(it.Raw, &raw)

	if len(raw.Patches) > 0 {
		for _, p := range raw.Patches {
			if p.Diff != "" {
				ui.Column(c).Padding(0, 0, 0, 20).Children(func() {
					a.diffBlockWithComments(c, e, p.Diff)
				})
			}
		}
	} else if it.Text != "" {
		ui.Column(c).Padding(4, 0, 0, 20).Children(func() {
			ui.Text(c, it.Text).Font("monospace").FontSize(11).Wrap().TextColor(t.TextMuted)
		})
	}
}

// checkpointTurnItem renders a checkpoint item with expandable full-turn diff.
func (a *App) checkpointTurnItem(c *ui.Context, e *Env, it state.TurnItem) {
	t := c.Theme()
	td := a.getTurnDiff(it.ID)

	// Extract checkpoint metadata
	var cp struct {
		TurnCount int                     `json:"turnCount"`
		Files     []checkpointFileSummary `json:"files"`
		Totals    *struct {
			Count     int `json:"count"`
			Additions int `json:"additions"`
			Deletions int `json:"deletions"`
		} `json:"totals"`
	}
	_ = json.Unmarshal(it.Raw, &cp)

	fileCount := len(cp.Files)
	if cp.Totals != nil && cp.Totals.Count > fileCount {
		fileCount = cp.Totals.Count
	}

	b := ui.ButtonBase(c).Label("Checkpoint").Padding(2, 4).Radius(4).Gap(4).AlignItems(ui.Center).Justify(ui.Start)
	if b.Hovered() {
		b.Background(t.SurfaceHover)
	}
	b.Children(func() {
		if td.expanded {
			ui.Icon(c, iconChevron).FontSize(10).TextColor(t.TextMuted)
		} else {
			ui.Text(c, "▸").FontSize(10).TextColor(t.TextMuted)
		}
		ui.Icon(c, iconGitCommit).FontSize(12).TextColor(t.TextMuted)

		label := "Checkpoint"
		if fileCount > 0 {
			label += fmt.Sprintf(" · %d file%s", fileCount, plural(fileCount))
		}
		ui.Text(c, label).NoWrap().Ellipsis("…").TextColor(t.TextMuted).FontSize(12)
	})
	if b.Clicked() {
		td.expanded = !td.expanded
		if td.expanded && td.diff == "" && !td.loading && cp.TurnCount > 0 {
			prevTurn := cp.TurnCount - 1
			if prevTurn < 0 {
				prevTurn = 0
			}
			a.loadTurnDiff(e, it.ID, it.ThreadID, prevTurn, cp.TurnCount)
		}
	}

	if td.expanded {
		ui.Column(c).Padding(4, 0, 0, 20).Gap(4).Children(func() {
			// File summary list from checkpoint metadata
			if len(cp.Files) > 0 {
				for _, f := range cp.Files {
					ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
						ui.Icon(c, iconFile).FontSize(11).TextColor(t.TextMuted)
						ui.Text(c, f.Path).FontSize(11).Font("monospace").Grow(1).NoWrap().Ellipsis("…")
						if f.Additions > 0 {
							ui.Text(c, fmt.Sprintf("+%d", f.Additions)).FontSize(10).TextColor(t.Success)
						}
						if f.Deletions > 0 {
							ui.Text(c, fmt.Sprintf("-%d", f.Deletions)).FontSize(10).TextColor(t.Danger)
						}
						if iconButton(c, iconMessageCircle, "Comment on "+f.Path).Clicked() {
							a.prefillComposer(e, f.Path)
						}
					})
				}
			}

			// Turn diff
			if td.loading {
				ui.Spinner(c)
			}
			if td.err != "" {
				ui.Text(c, td.err).Wrap().FontSize(12).TextColor(t.Danger)
			}
			if td.diff != "" {
				a.diffBlockWithComments(c, e, td.diff)
			}
		})
	}
}
