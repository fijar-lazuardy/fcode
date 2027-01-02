package app

import (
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
	CmdNextWaiting
	CmdSelectThreads
	CmdFindFile
	CmdToggleSidebar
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
		a.commands.Open.Set(!a.commands.Open.Peek() && !a.deleting.Peek() && !a.asking.open.Peek())
		return
	}
	a.commands.Open.Set(false)
	switch cmd {
	case CmdFocusComposer, CmdFind, CmdSearchFiles, CmdFindFile, CmdStash, CmdToggleChangesPanel:
		a.closeSidebar() // what they do shows on the page
	}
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
		a.openFileSearch(searchContents)
	case CmdFindFile:
		a.openFileSearch(searchNames)
	case CmdStop:
		a.stopHere()
	case CmdNextThread:
		a.stepThread(1)
	case CmdPrevThread:
		a.stepThread(-1)
	case CmdNextWaiting:
		a.openWaiting()
	case CmdSelectThreads:
		a.selectThreads()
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
			a.say("Copied")
		}
	case CmdSettings:
		a.openSettings()
	case CmdToggleSidebar:
		a.toggleSidebar()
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

// shortcuts back the menu bar's accelerators, which take the keys first
// where the menu exists.
func (a *App) shortcuts() {
	ui.For(live(a, a.boundKeys), func(b boundKey) boundKey { return b }, func(b boundKey) {
		ui.Shortcut(b.keys.Mods, b.keys.Key, a.do(func() {
			if b.script != "" {
				a.runScriptByKey(b.script)
				return
			}
			a.run(b.cmd)
		}))
	})
	ui.Show(live(a, a.zoomKeysAreOurs), func() {
		ui.Shortcut(plusKeys.Mods, plusKeys.Key, a.do(func() { a.run(CmdZoomIn) }))
	})
	// The side buttons of a mouse.
	ui.Shortcut(0, ui.KeyBack, a.do(func() { a.run(CmdBack) }))
	ui.Shortcut(0, ui.KeyForward, a.do(func() { a.run(CmdForward) }))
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
		if first := live(a, a.projects)(); len(first) > 0 {
			envID, projectID = first[0].env.ID(), first[0].ID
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
