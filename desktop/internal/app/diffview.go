package app

import (
	"encoding/json"
	"fmt"

	s "github.com/egoist/mygo/style"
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
func (a *App) turnItemExpanded(e *Env, it state.TurnItem) {
	switch it.Type {
	case "file_change":
		a.fileChangeTurnItem(e, it)
	case "checkpoint":
		a.checkpointTurnItem(e, it)
	default:
		ui.Text(summary(it)).Style(s.TextColor(s.Palette.TextMuted), s.FontSize(12))
	}
}

// fileChangeTurnItem renders a file_change row: its path, counts and an
// "Open diff" button that opens the changes panel. The diff itself is the
// panel's, not the row's, except for a failed edit, which keeps its raw diff
// inline because there is nothing to open.
func (a *App) fileChangeTurnItem(e *Env, it state.TurnItem) {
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

	b := ui.ButtonBase().Label("Edited files").Style(s.Padding(2, 4), s.Radius(4), s.Gap(4), s.Align(s.Center), s.Justify(s.Start))
	// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
	if b.Hovered() {
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		b.Background(s.Palette.SurfaceHover)
	}
	b.Children(func() {
		ui.Icon(iconFileDiff).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
		label := "Edited files"
		if filePath != "" {
			label += ": " + filePath
		}
		ui.Text(label).Style(s.Grow(1), s.SingleLine(true), s.TextColor(s.Palette.TextMuted), s.FontSize(12))
		if additions > 0 {
			ui.Textf("+%d", additions).Style(s.FontSize(10), s.TextColor(s.Palette.Success))
		}
		if deletions > 0 {
			ui.Textf("-%d", deletions).Style(s.FontSize(10), s.TextColor(s.Palette.Danger))
		}
		if it.Status != "" && it.Status != "completed" {
			ui.Text("· "+it.Status).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
		}
	})
	b.OnClick(func() {
		a.openDiffFor(e, filePath)
	})
	if it.Status != "failed" {
		ui.Button("Open diff").OnClick(func() {
			a.openDiffFor(e, filePath)
		})
	}

	// A failed edit keeps its raw diff inline: nothing to open.
	if it.Status == "failed" && raw.DiffStr != "" {
		ui.Column().Style(s.Padding(4, 0, 0, 20)).Children(func() {
			a.diffBlock(raw.DiffStr)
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
func (a *App) checkpointTurnItem(e *Env, it state.TurnItem) {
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

	b := ui.ButtonBase().Label("Checkpoint").Style(s.Padding(2, 4), s.Radius(4), s.Gap(4), s.Align(s.Center), s.Justify(s.Start))
	// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
	if b.Hovered() {
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		b.Background(s.Palette.SurfaceHover)
	}
	b.Children(func() {
		ui.Icon(iconGitCommit).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
		label := "Checkpoint"
		if fileCount > 0 {
			label += fmt.Sprintf(" · %d file%s", fileCount, plural(fileCount))
		}
		ui.Text(label).Style(s.Grow(1), s.SingleLine(true), s.TextColor(s.Palette.TextMuted), s.FontSize(12))
		if cp.Total != nil && cp.Total.Additions > 0 {
			ui.Textf("+%d", cp.Total.Additions).Style(s.FontSize(10), s.TextColor(s.Palette.Success))
		}
		if cp.Total != nil && cp.Total.Deletions > 0 {
			ui.Textf("-%d", cp.Total.Deletions).Style(s.FontSize(10), s.TextColor(s.Palette.Danger))
		}
	})
	b.OnClick(func() {
		a.openDiffFor(e, "")
	})
	ui.Button("Open diff").OnClick(func() {
		a.openDiffFor(e, "")
	})
}
