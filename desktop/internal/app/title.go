package app

// windowSep separates the window's content from the app name.
const windowSep = " — "

// windowTitle is the title for the page on screen, reading the same status
// words as the sidebar pills. Call it on the main thread.
func (a *App) windowTitle() string {
	base := "fcode"
	switch a.page {
	case pageThread:
		e := a.env(a.envID)
		if e == nil {
			return base
		}
		e.lock()
		defer e.unlock()
		name, known := "", false
		for _, s := range e.shell.Threads {
			if s.ID == a.threadID {
				known, name = true, s.Title
				if th := e.threads[a.threadID]; th != nil && th.data.HasSnapshot && th.data.Info.Title != "" {
					name = th.data.Info.Title
				}
				break
			}
		}
		if !known {
			return base // selected but not in the shell yet: never flash a wrong name
		}
		if name == "" {
			name = "Untitled"
		}
		if status := titleStatus(e, a.threadID); status != "" {
			return name + " (" + status + ")" + windowSep + base
		}
		return name + windowSep + base
	case pageNewThread:
		e := a.env(a.envID)
		if e == nil {
			return base
		}
		e.lock()
		defer e.unlock()
		for _, p := range e.shell.Projects {
			if p.ID == a.projectID {
				return "New thread in " + p.Title + windowSep + base
			}
		}
		return base
	case pageProject:
		if e := a.env(a.envID); e != nil {
			e.lock()
			defer e.unlock()
			if p, ok := e.project(a.projectID); ok {
				return p.Title + " settings" + windowSep + base
			}
		}
		return base
	case pageAddProject:
		return "Add project" + windowSep + base
	case pagePair:
		return "Pair a server" + windowSep + base
	case pageSettings:
		return "Settings" + windowSep + base
	case pageUsage:
		return "Usage" + windowSep + base
	}
	return base
}

// titleStatus matches the sidebar pills: a pending request beats an active
// run. Caller holds e.mu.
func titleStatus(e *Env, id string) string {
	for _, s := range e.shell.Threads {
		if s.ID != id {
			continue
		}
		switch {
		case s.NeedsUser():
			return "needs you"
		case s.ActiveRunID != nil:
			return "running"
		}
	}
	return ""
}
