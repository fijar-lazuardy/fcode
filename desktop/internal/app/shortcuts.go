package app

import (
	"runtime"
	"slices"

	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/fcode/desktop/internal/state"
)

// Command is an action of the menu bar and of its window shortcut.
type Command int

const (
	CmdNewThread Command = iota
	CmdFocusComposer
	CmdStop
	CmdNextThread
	CmdPrevThread
	CmdSettings
	CmdRenameThread
	CmdTogglePin
	CmdArchiveThread
	CmdToggleChangesPanel
)

// RunCommand runs cmd on the main thread, for the menu bar.
func (a *App) RunCommand(cmd Command) { a.win.Update(func() { a.run(cmd) }) }

// HasOpenThread reports whether a thread is open, so the menu bar can grey
// the Thread actions out. Called on the main thread.
func (a *App) HasOpenThread() bool {
	e := a.env(a.envID)
	if e == nil || a.page != pageThread {
		return false
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, s := range e.shell.Threads {
		if s.ID == a.threadID {
			return true
		}
	}
	return false
}

// SetThreadMenuEnabled sets how the menu bar greys the Thread actions in or
// out; main.go wires it to the app menu.
func (a *App) SetThreadMenuEnabled(fn func(bool)) { a.setThreadMenuEnabled = fn }

func (a *App) run(cmd Command) {
	if len(a.envs) == 0 {
		return
	}
	switch cmd {
	case CmdNewThread:
		a.newThreadHere()
	case CmdFocusComposer:
		if a.page == pageThread || a.page == pageNewThread {
			a.composerFocus.Focus()
		}
	case CmdStop:
		a.stopHere()
	case CmdNextThread:
		a.stepThread(1)
	case CmdPrevThread:
		a.stepThread(-1)
	case CmdSettings:
		a.openSettings()
	case CmdToggleChangesPanel:
		a.toggleChangesPanelShortcut()
	case CmdRenameThread, CmdTogglePin, CmdArchiveThread:
		e := a.env(a.envID)
		if e == nil || a.page != pageThread {
			return // the menu acts on the open thread
		}
		e.mu.Lock()
		var th state.ThreadSummary
		found := false
		for _, s := range e.shell.Threads {
			if s.ID == a.threadID {
				th, found = s, true
				break
			}
		}
		e.mu.Unlock()
		if !found {
			return
		}
		switch cmd {
		case CmdRenameThread:
			a.openRename(e, th)
		case CmdTogglePin:
			a.setPinned(e, th.ID, th.PinnedAt == nil)
		case CmdArchiveThread:
			if th.ActiveRunID == nil {
				a.setArchived(e, th.ID, true, nil)
			}
		}
	}
}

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

// shortcuts back the menu bar's accelerators, which take the keys first
// where the menu exists.
func (a *App) shortcuts(c *ui.Context) {
	bind := func(mods ui.Modifiers, key ui.Key, cmd Command) {
		c.OnWindowShortcut(mods, key, func() { a.run(cmd) })
	}
	bind(ui.Cmd, ui.KeyN, CmdNewThread)
	bind(ui.Cmd, ui.KeyL, CmdFocusComposer)
	bind(ui.Cmd, ui.KeyPeriod, CmdStop)
	// Ctrl on every platform, as browsers switch tabs; Alt+arrows belong to the text box.
	bind(ui.Ctrl, ui.KeyTab, CmdNextThread)
	bind(ui.Ctrl|ui.Shift, ui.KeyTab, CmdPrevThread)
	bind(ui.Cmd, ui.KeyComma, CmdSettings)
	bind(ui.Cmd|ui.Shift, ui.KeyD, CmdToggleChangesPanel)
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
