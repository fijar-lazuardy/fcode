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

// changeLine is what a row shows whose changes open in the panel.
type changeLine struct {
	label, path          string // path "" opens all of the thread's changes
	additions, deletions int
	status, diff         string
}

func fileChangeLine(it state.TurnItem) changeLine {
	var raw struct {
		FileName  string `json:"fileName"`
		Additions int    `json:"additions"`
		Deletions int    `json:"deletions"`
		DiffStr   string `json:"diffStr"`
	}
	_ = json.Unmarshal(it.Raw, &raw)
	line := changeLine{label: "Edited files", path: firstNonEmpty(raw.FileName, firstLine(it.Title, it.Text)),
		additions: raw.Additions, deletions: raw.Deletions, diff: raw.DiffStr}
	if line.path != "" {
		line.label += ": " + line.path
	}
	if it.Status != "completed" {
		line.status = it.Status
	}
	return line
}

func checkpointLine(it state.TurnItem) changeLine {
	var cp struct {
		Files []checkpointFileSummary `json:"files"`
		Total struct {
			Count     int `json:"count"`
			Additions int `json:"additions"`
			Deletions int `json:"deletions"`
		} `json:"filesTotal"`
	}
	_ = json.Unmarshal(it.Raw, &cp)
	line := changeLine{label: "Checkpoint", additions: cp.Total.Additions, deletions: cp.Total.Deletions}
	if n := max(len(cp.Files), cp.Total.Count); n > 0 {
		line.label += fmt.Sprintf(" · %d file%s", n, plural(n))
	}
	return line
}

// fileChangeTurnItem renders a file_change row: its path, counts and an
// "Open diff" button that opens the changes panel. The diff itself is the
// panel's, not the row's, except for a failed edit, which keeps its raw diff
// inline because there is nothing to open.
func (a *App) fileChangeTurnItem(e *Env, item *ui.Memo[state.TurnItem]) {
	line := ui.NewMemo(func() changeLine { return fileChangeLine(item.Get()) })
	open := a.diffRow(e, "Edited files", iconFileDiff, line)
	ui.Show(func() bool { return line.Get().status != "failed" }, func() {
		ui.Button("Open diff").OnClick(open)
	}, func() {
		ui.DynamicOn(func() string { return line.Get().diff }, func(diff string) {
			if diff != "" {
				ui.Column().Style(s.Padding(4, 0, 0, 20)).Children(func() { a.diffBlock(diff) })
			}
		})
	})
}

// checkpointTurnItem renders a checkpoint row: its file count and an "Open
// diff" button for its turn range, without an inline diff.
func (a *App) checkpointTurnItem(e *Env, item *ui.Memo[state.TurnItem]) {
	open := a.diffRow(e, "Checkpoint", iconGitCommit, ui.NewMemo(func() changeLine { return checkpointLine(item.Get()) }))
	ui.Button("Open diff").OnClick(open)
}

// diffRow shows line as a button and returns what clicking it does.
func (a *App) diffRow(e *Env, name string, icon *ui.SVG, line *ui.Memo[changeLine]) func() {
	open := a.do(func() { a.openDiffFor(e, line.Peek().path) })
	ui.ButtonBase().Label(name).
		Style(s.Padding(2, 4), s.Radius(4), s.Gap(4), s.Align(s.Center), s.Justify(s.Start), s.Hover(s.Background(s.Palette.SurfaceHover))).
		Children(func() {
			ui.Icon(icon).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
			ui.DynamicOn(line.Get, func(l changeLine) {
				ui.Text(l.label).Style(s.Grow(1), s.SingleLine(true), s.TextColor(s.Palette.TextMuted), s.FontSize(12))
				if l.additions > 0 {
					ui.Textf("+%d", l.additions).Style(s.FontSize(10), s.TextColor(s.Palette.Success))
				}
				if l.deletions > 0 {
					ui.Textf("-%d", l.deletions).Style(s.FontSize(10), s.TextColor(s.Palette.Danger))
				}
				if l.status != "" {
					ui.Text("· "+l.status).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
				}
			})
		}).
		OnClick(open)
	return open
}

// openDiffFor opens the changes panel in the thread source, with the file's
// diff selected.
func (a *App) openDiffFor(e *Env, filePath string) {
	gp := a.getGitPanel(e)
	gp.view = 0
	gp.viewIdx.Set(0)
	gp.source = "thread"
	gp.sourceIdx.Set(1)
	gp.selectedFile = filePath
	key := a.gitPanelKey(e)
	if !a.rightPanelOpen[key] {
		a.rightPanelOpen[key] = true
	}
	a.loadThreadDiff(e, a.threadID)
}
