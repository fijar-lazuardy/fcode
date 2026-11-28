package app

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/fcode/desktop/internal/session"
	"github.com/fijar-lazuardy/fcode/desktop/internal/state"
)

func (a *App) sidebar(c *ui.Context) {
	ui.Column(c).Fill().Children(func() {
		selected := a.selected
		if ui.Sidebar(c, &selected, func() {
			for _, e := range a.envs {
				a.envSections(c, e)
			}
		}).Grow(1).Changed() {
			a.choose(selected)
		}
		ui.Row(c).Gap(8).Padding(10, 12).Children(func() {
			if ui.Button(c, "Add project").Clicked() {
				a.openAddProject()
			}
			if ui.Button(c, "Settings").Clicked() {
				a.openSettings()
			}
		})
	})
}

// sorted is the sidebar's order: projects by title, threads newest first.
// Called with e.mu held.
func (e *Env) sorted() ([]state.Project, []state.ThreadSummary) {
	projects := slices.Clone(e.shell.Projects)
	slices.SortFunc(projects, func(x, y state.Project) int {
		return strings.Compare(strings.ToLower(x.Title), strings.ToLower(y.Title))
	})
	threads := slices.Clone(e.shell.Threads)
	// ISO timestamps sort as strings.
	slices.SortStableFunc(threads, func(x, y state.ThreadSummary) int { return strings.Compare(y.UpdatedAt, x.UpdatedAt) })
	return projects, threads
}

// threadOrder lists the sidebar's thread item ids top to bottom.
func (a *App) threadOrder() []string {
	var ids []string
	for _, e := range a.envs {
		e.mu.Lock()
		projects, threads := e.sorted()
		e.mu.Unlock()
		for _, p := range projects {
			for _, t := range threads {
				if t.ProjectID == p.ID {
					ids = append(ids, itemID("thread", e.ID(), t.ID))
				}
			}
		}
	}
	return ids
}

func (a *App) envSections(c *ui.Context, e *Env) {
	e.mu.Lock()
	defer e.mu.Unlock()
	projects, threads := e.sorted()

	if len(projects) == 0 {
		title := e.Label()
		ui.SidebarSection(c, title, nil, func() {
			ui.SidebarItem(c, itemID("none", e.ID(), ""), nil, connectionWord(e.conn))
		})
		return
	}
	for _, p := range projects {
		title := p.Title
		if len(a.envs) > 1 {
			title += " · " + e.Label()
		}
		ui.SidebarSection(c, title, nil, func() {
			ui.SidebarItem(c, itemID("new", e.ID(), p.ID), nil, "New thread")
			for _, t := range threads {
				if t.ProjectID != p.ID {
					continue
				}
				label := t.Title
				if label == "" {
					label = "Untitled"
				}
				ui.SidebarItem(c, itemID("thread", e.ID(), t.ID), nil, label).Children(func() {
					switch {
					case t.PendingRuntimeRequest != nil:
						ui.Badge(c, "needs you")
					case t.ActiveRunID != nil:
						ui.Badge(c, "running")
					}
				})
			}
		})
	}
}

func connectionWord(s session.State) string {
	switch s.Kind {
	case session.Ready:
		return "No projects yet"
	case session.Offline:
		return "Offline"
	case session.AuthRequired:
		return "Pair again"
	case session.VersionMismatch:
		return "Version mismatch"
	}
	return "Connecting…"
}

// banner shows the connection when it is anything but ready.
func (a *App) banner(c *ui.Context, e *Env) {
	t := c.Theme()
	e.mu.Lock()
	conn := e.conn
	e.mu.Unlock()
	var text string
	var action string
	switch conn.Kind {
	case session.Ready:
		return
	case session.Connecting:
		text = "Connecting to " + e.Label() + "…"
	case session.Offline:
		wait := time.Until(conn.RetryAt).Round(time.Second)
		text = fmt.Sprintf("%s is unreachable. Retrying in %s.", e.Label(), max(wait, 0))
		if conn.Err != nil {
			text += " (" + conn.Err.Error() + ")"
		}
		action = "Retry now"
		c.After(time.Second) // keep the countdown current
	case session.AuthRequired:
		text = e.Label() + " no longer accepts this device's session. Pair again with a new code."
		action = "Pair again"
	case session.VersionMismatch:
		text = "This app and " + e.Label() + " speak different protocol versions. Update one of them."
		action = "Retry"
	case session.Stopped:
		return
	}
	ui.Row(c).Gap(10).Padding(8, 16).AlignItems(ui.Center).Background(t.Surface).
		BorderWidth(0, 0, 1, 0).BorderColor(t.Border).Children(func() {
		ui.Text(c, text).Wrap().Grow(1).Label("Connection")
		if action == "" {
			ui.Spinner(c)
			return
		}
		if ui.Button(c, action).Clicked() {
			if conn.Kind == session.AuthRequired {
				a.openPair(strings.TrimSuffix(e.cred.HTTPBase, "/"))
				return
			}
			e.backend.Retry()
		}
	})
}
