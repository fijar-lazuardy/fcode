package app

import (
	"runtime"
	"slices"

	"github.com/egoist/mygo/ui"
)

func shortcutHelp() [][2]string {
	cmd := "Ctrl+"
	if runtime.GOOS == "darwin" {
		cmd = "⌘"
	}
	return [][2]string{
		{cmd + "N", "New thread in the current project"},
		{cmd + "L", "Focus the message box"},
		{cmd + ".", "Stop the running turn"},
		{"Ctrl+Tab / Ctrl+Shift+Tab", "Next / previous thread"},
		{cmd + ",", "Settings"},
	}
}

func (a *App) shortcuts(c *ui.Context) {
	if len(a.envs) == 0 {
		return
	}
	c.OnWindowShortcut(ui.Cmd, ui.KeyN, a.newThreadHere)
	c.OnWindowShortcut(ui.Cmd, ui.KeyL, func() {
		if a.page == pageThread || a.page == pageNewThread {
			a.composerFocus.Focus(c)
		}
	})
	c.OnWindowShortcut(ui.Cmd, ui.KeyPeriod, a.stopHere)
	// Ctrl on every platform, as browsers switch tabs; Alt+arrows belong to the text box.
	c.OnWindowShortcut(ui.Ctrl, ui.KeyTab, func() { a.stepThread(1) })
	c.OnWindowShortcut(ui.Ctrl|ui.Shift, ui.KeyTab, func() { a.stepThread(-1) })
	c.OnWindowShortcut(ui.Cmd, ui.KeyComma, a.openSettings)
}

// newThreadHere opens the new-thread page of the project in view, else the
// first project in the sidebar.
func (a *App) newThreadHere() {
	envID, projectID := a.envID, a.projectID
	if e := a.env(envID); e != nil && a.page == pageThread {
		e.mu.Lock()
		for _, t := range e.shell.Threads {
			if t.ID == a.threadID {
				projectID = t.ProjectID
			}
		}
		e.mu.Unlock()
	}
	if projectID == "" || a.env(envID) == nil {
		envID, projectID = "", ""
		for _, e := range a.envs {
			e.mu.Lock()
			projects, _ := e.sorted()
			e.mu.Unlock()
			if len(projects) > 0 {
				envID, projectID = e.ID(), projects[0].ID
				break
			}
		}
	}
	if projectID == "" {
		return
	}
	a.choose(itemID("new", envID, projectID))
	a.composerFocus.Focus()
}

func (a *App) stopHere() {
	e := a.env(a.envID)
	if e == nil || a.page != pageThread {
		return
	}
	e.mu.Lock()
	runID := ""
	if entry := e.threads[a.threadID]; entry != nil {
		if run := entry.data.ActiveRun(); run != nil {
			runID = run.ID
		}
	}
	e.mu.Unlock()
	if runID != "" && !a.stopping[runID] {
		a.stop(e, a.threadID, runID)
	}
}

// stepThread moves through the sidebar's threads, wrapping at the ends.
func (a *App) stepThread(by int) {
	ids := a.threadOrder()
	if len(ids) == 0 {
		return
	}
	i := slices.Index(ids, a.selected)
	switch {
	case i < 0 && by > 0:
		i = 0
	case i < 0:
		i = len(ids) - 1
	default:
		i = (i + by + len(ids)) % len(ids)
	}
	a.choose(ids[i])
}
