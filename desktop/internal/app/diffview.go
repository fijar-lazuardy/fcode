package app

import (
	"encoding/json"
	"fmt"

	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/fcode/desktop/internal/state"
)

type checkpointFileSummary struct {
	Path      string `json:"path"`
	Kind      string `json:"kind"`
	Additions int    `json:"additions"`
	Deletions int    `json:"deletions"`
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

// fileChangeTurnItem renders a file_change row: its path, counts and an
// "Open diff" button that opens the changes panel. The diff itself is the
// panel's, not the row's, except for a failed edit, which keeps its raw diff
// inline because there is nothing to open.
func (a *App) fileChangeTurnItem(c *ui.Context, e *Env, it state.TurnItem) {
	t := c.Theme()

	filePath := firstLine(it.Title, rawString(it.Raw, "fileName"), it.Text)
	var raw struct {
		FileName  string `json:"fileName"`
		Additions *int   `json:"additions"`
		Deletions *int   `json:"deletions"`
		DiffStr   string `json:"diffStr"`
	}
	_ = json.Unmarshal(it.Raw, &raw)
	if raw.FileName != "" {
		filePath = raw.FileName
	}
	additions, deletions := 0, 0
	if raw.Additions != nil {
		additions = *raw.Additions
	}
	if raw.Deletions != nil {
		deletions = *raw.Deletions
	}

	b := ui.ButtonBase(c).Label("Edited files").Padding(2, 4).Radius(4).Gap(4).AlignItems(ui.Center).Justify(ui.Start)
	if b.Hovered() {
		b.Background(t.SurfaceHover)
	}
	b.Children(func() {
		ui.Icon(c, iconFileDiff).FontSize(12).TextColor(t.TextMuted)
		label := "Edited files"
		if filePath != "" {
			label += ": " + filePath
		}
		ui.Text(c, label).NoWrap().Ellipsis("…").TextColor(t.TextMuted).FontSize(12)
		if additions > 0 {
			ui.Text(c, fmt.Sprintf("+%d", additions)).FontSize(10).TextColor(t.Success)
		}
		if deletions > 0 {
			ui.Text(c, fmt.Sprintf("-%d", deletions)).FontSize(10).TextColor(t.Danger)
		}
		if it.Status != "" && it.Status != "completed" {
			ui.Text(c, "· "+it.Status).FontSize(11).TextColor(t.TextMuted)
		}
	})
	if b.Clicked() {
		a.openDiffFor(e, filePath)
	}
	if it.Status != "failed" {
		if ui.Button(c, "Open diff").Clicked() {
			a.openDiffFor(e, filePath)
		}
	}

	// A failed edit keeps its raw diff inline: nothing to open.
	if it.Status == "failed" && raw.DiffStr != "" {
		ui.Column(c).Padding(4, 0, 0, 20).Children(func() {
			a.diffBlock(c, raw.DiffStr)
		})
	}
}

// openDiffFor opens the changes panel in the thread source, with the file's
// diff selected.
func (a *App) openDiffFor(e *Env, filePath string) {
	gp := a.getGitPanel(e)
	gp.source = "thread"
	gp.sourceIdx = 1
	gp.selectedFile = filePath
	key := a.gitPanelKey(e)
	if !a.rightPanelOpen[key] {
		a.rightPanelOpen[key] = true
	}
	a.loadThreadDiff(e, a.threadID)
}

// checkpointTurnItem renders a checkpoint row: its file count and an "Open
// diff" button for its turn range, without an inline diff.
func (a *App) checkpointTurnItem(c *ui.Context, e *Env, it state.TurnItem) {
	t := c.Theme()

	// Extract checkpoint metadata
	var cp struct {
		Files []checkpointFileSummary `json:"files"`
		Total *struct {
			Count     int `json:"count"`
			Additions int `json:"additions"`
			Deletions int `json:"deletions"`
		} `json:"filesTotal"`
	}
	_ = json.Unmarshal(it.Raw, &cp)

	fileCount := len(cp.Files)
	if cp.Total != nil && cp.Total.Count > fileCount {
		fileCount = cp.Total.Count
	}

	b := ui.ButtonBase(c).Label("Checkpoint").Padding(2, 4).Radius(4).Gap(4).AlignItems(ui.Center).Justify(ui.Start)
	if b.Hovered() {
		b.Background(t.SurfaceHover)
	}
	b.Children(func() {
		ui.Icon(c, iconGitCommit).FontSize(12).TextColor(t.TextMuted)
		label := "Checkpoint"
		if fileCount > 0 {
			label += fmt.Sprintf(" · %d file%s", fileCount, plural(fileCount))
		}
		ui.Text(c, label).NoWrap().Ellipsis("…").TextColor(t.TextMuted).FontSize(12)
		if cp.Total != nil && cp.Total.Additions > 0 {
			ui.Text(c, fmt.Sprintf("+%d", cp.Total.Additions)).FontSize(10).TextColor(t.Success)
		}
		if cp.Total != nil && cp.Total.Deletions > 0 {
			ui.Text(c, fmt.Sprintf("-%d", cp.Total.Deletions)).FontSize(10).TextColor(t.Danger)
		}
	})
	if b.Clicked() {
		a.openDiffFor(e, "")
	}
	if ui.Button(c, "Open diff").Clicked() {
		a.openDiffFor(e, "")
	}
}
