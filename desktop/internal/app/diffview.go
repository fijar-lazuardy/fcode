package app

import (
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
func (a *App) turnItemExpanded(e *Env, item func() state.TurnItem) {
	it := item() // PORT: follow item in bindings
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
	// PORT: fileChangeTurnItem waits for its port to MyGo 1.0.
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

// checkpointTurnItem renders a checkpoint row: its file count and an "Open
// diff" button for its turn range, without an inline diff.
func (a *App) checkpointTurnItem(e *Env, it state.TurnItem) {
	// PORT: checkpointTurnItem waits for its port to MyGo 1.0.
}
