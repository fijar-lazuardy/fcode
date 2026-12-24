package app

import (
	"runtime"
	"slices"

	"github.com/egoist/mygo/ui"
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
	CmdPinThread
	CmdArchiveThread
	CmdToggleChangesPanel
	CmdPalette
	CmdFind
	CmdBack
	CmdForward
	CmdCopyReference
	CmdStash
	CmdSearchFiles
	CmdZoomIn
	CmdZoomOut
	CmdZoomReset
)

// RunCommand runs cmd on the main thread, for the menu bar.
func (a *App) RunCommand(cmd Command) { a.post(func() { a.run(cmd) }) }

// HasOpenThread reports whether a thread is open, so the menu bar can grey
// the Thread actions out. Called on the main thread.
func (a *App) HasOpenThread() bool {
	e := a.env(a.envID)
	if e == nil || a.page != pageThread {
		return false
	}
	e.lock()
	defer e.unlock()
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
	if a.runZoom(cmd) {
		return
	}
	if len(a.envs) == 0 {
		return
	}
	if cmd == CmdPalette {
		// The menu bar's accelerator works over a dialog too.
		a.commands.Open.Set(!a.commands.Open.Peek() && !a.deleting.Peek())
		return
	}
	a.commands.Open.Set(false)
	switch cmd {
	case CmdNewThread:
		a.newThreadHere()
	case CmdFocusComposer:
		if a.page == pageThread || a.page == pageNewThread {
			a.refs.composer.Focus()
		}
	case CmdFind:
		a.openFind()
	case CmdSearchFiles:
		a.openFileSearch()
	case CmdStop:
		a.stopHere()
	case CmdNextThread:
		a.stepThread(1)
	case CmdPrevThread:
		a.stepThread(-1)
	case CmdStash:
		a.stashHere()
	case CmdBack:
		a.goHistory(-1)
	case CmdForward:
		a.goHistory(1)
	case CmdCopyReference:
		if e, th, ok := a.currentThread(); ok {
			_, link := threadReference(e, th)
			a.refs.window.WriteClipboard(link)
			a.toast = "Copied"
		}
	case CmdSettings:
		a.openSettings()
	case CmdToggleChangesPanel:
		a.toggleChangesPanelShortcut()
	case CmdRenameThread, CmdPinThread, CmdArchiveThread:
		e, th, ok := a.currentThread()
		switch {
		case !ok:
		case !th.IsListed():
			a.toast = "A child thread has no place in the sidebar to rename, pin or archive."
		case cmd == CmdRenameThread:
			a.startRename(itemID("thread", e.ID(), th.ID), th.Title)
		case cmd == CmdPinThread && th.IsPinned():
			a.threadAction(e, "thread.unpin", th.ID, nil)
		case cmd == CmdPinThread:
			a.pin(e, th.ID)
		case th.IsArchived():
			a.threadAction(e, "thread.unarchive", th.ID, nil)
		default:
			a.threadAction(e, "thread.archive", th.ID, nil)
		}
	}
}

func shortcutHelp() [][2]string {
	cmd := "Ctrl+"
	if runtime.GOOS == "darwin" {
		cmd = "⌘"
	}
	return [][2]string{
		{cmd + "K", "Search threads, projects and commands"},
		{cmd + "N", "New thread in the current project"},
		{cmd + "L", "Focus the message box"},
		{cmd + "Alt+Enter", "Send, and start a new thread"},
		{cmd + "Enter", "In a new thread: start it in the background"},
		{cmd + "S", "Stash the message, or bring one back"},
		{cmd + "F", "Find in the open thread"},
		{cmd + "Shift+F", "Search in the files of the open thread's folder"},
		{cmd + ".", "Stop the running turn"},
		{"Ctrl+Tab / Ctrl+Shift+Tab", "Next / previous thread"},
		{cmd + "[ / " + cmd + "]", "Back / forward"},
		{cmd + "+ / " + cmd + "−", "Zoom in / out"},
		{cmd + "0", "Actual size"},
		{cmd + ",", "Settings"},
	}
}

// shortcuts back the menu bar's accelerators, which take the keys first
// where the menu exists.
func (a *App) shortcuts() {
	bind := func(mods ui.Modifiers, key ui.Key, cmd Command) {
		ui.Shortcut(mods, key, a.do(func() { a.run(cmd) }))
	}
	bind(ui.Cmd, ui.KeyK, CmdPalette)
	bind(ui.Cmd, ui.KeyN, CmdNewThread)
	bind(ui.Cmd, ui.KeyL, CmdFocusComposer)
	bind(ui.Cmd, ui.KeyF, CmdFind)
	bind(ui.Cmd|ui.Shift, ui.KeyF, CmdSearchFiles)
	bind(ui.Cmd, ui.KeyS, CmdStash)
	bind(ui.Cmd, ui.KeyPeriod, CmdStop)
	// Ctrl on every platform, as browsers switch tabs; Alt+arrows belong to the text box.
	bind(ui.Ctrl, ui.KeyTab, CmdNextThread)
	bind(ui.Ctrl|ui.Shift, ui.KeyTab, CmdPrevThread)
	bind(ui.Cmd, ui.KeyBracketLeft, CmdBack)
	bind(ui.Cmd, ui.KeyBracketRight, CmdForward)
	// The side buttons of a mouse.
	bind(0, ui.KeyBack, CmdBack)
	bind(0, ui.KeyForward, CmdForward)
	bind(ui.Cmd, ui.KeyComma, CmdSettings)
	bind(ui.Cmd|ui.Shift, ui.KeyD, CmdToggleChangesPanel)
	zoomShortcuts(bind)
}

// newThreadHere opens the new-thread page of the project in view, else the
// first project in the sidebar.
func (a *App) newThreadHere() {
	envID, projectID := a.envID, a.projectID
	if e := a.env(envID); e != nil && a.page == pageThread {
		e.lock()
		for _, t := range e.shell.Threads {
			if t.ID == a.threadID {
				projectID = t.ProjectID
			}
		}
		e.unlock()
	}
	if projectID == "" || a.env(envID) == nil {
		envID, projectID = "", ""
		for _, e := range a.envs {
			e.lock()
			projects, _ := e.sorted()
			e.unlock()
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
	a.refs.composer.Focus()
}

func (a *App) stopHere() {
	e := a.env(a.envID)
	if e == nil || a.page != pageThread {
		return
	}
	e.lock()
	runID := ""
	if entry := e.threads[a.threadID]; entry != nil {
		if run := entry.data.ActiveRun(); run != nil {
			runID = run.ID
		}
	}
	e.unlock()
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
	i := slices.Index(ids, a.openRow)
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
