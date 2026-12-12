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
	p := pal(c)
	ui.Column(c).Fill().Background(p.sidebar).Children(func() {
		picked := "" // chosen after the env locks are released
		a.renameDrawn, a.archivedTotal = false, 0
		renaming := a.rename.id
		ui.Scroll(c).Grow(1).Children(func() {
			ui.Column(c).Gap(1).Padding(10, 8).Children(func() {
				for _, e := range a.envs {
					a.envSections(c, e, &picked)
				}
			})
		})
		if picked != "" {
			a.choose(picked)
		}
		if renaming != "" && a.rename.id == renaming && !a.renameDrawn {
			a.rename = threadEdit{} // its thread went away mid-edit
		}
		queued := a.queued
		a.queued = nil
		for _, fn := range queued {
			fn()
		}
		if a.sidebarErr != "" {
			ui.Text(c, a.sidebarErr).Wrap().FontSize(12).TextColor(c.Theme().Danger).Padding(6, 16)
		}
		ui.Column(c).Gap(2).Padding(8).BorderWidth(1, 0, 0, 0).BorderColor(c.Theme().Border).Children(func() {
			if ghostRow(c, iconFolderAdd, "Add project", a.page == pageAddProject).Clicked() {
				a.openAddProject()
			}
			if a.archivedTotal > 0 {
				label := "Show archived"
				if a.showArchived {
					label = "Hide archived"
				}
				if ghostRow(c, iconArchive, label, a.showArchived).Clicked() {
					a.showArchived = !a.showArchived
				}
			}
			if ghostRow(c, iconSettings, "Settings", a.page == pageSettings).Clicked() {
				a.openSettings()
			}
		})
	})
}

// sorted is the sidebar's order: projects by title, then pinned threads
// before the rest, each newest first. Archived threads are left out.
// Called with e.mu held.
func (e *Env) sorted() ([]state.Project, []state.ThreadSummary) {
	projects := slices.Clone(e.shell.Projects)
	slices.SortFunc(projects, func(x, y state.Project) int {
		return strings.Compare(strings.ToLower(x.Title), strings.ToLower(y.Title))
	})
	threads := slices.DeleteFunc(slices.Clone(e.shell.Threads), state.ThreadSummary.IsArchived)
	// ISO timestamps sort as strings.
	slices.SortStableFunc(threads, func(x, y state.ThreadSummary) int {
		if x.IsPinned() != y.IsPinned() {
			return boolOrder(x.IsPinned())
		}
		return strings.Compare(y.UpdatedAt, x.UpdatedAt)
	})
	return projects, threads
}

// archived lists a project's archived threads, newest first. Called with e.mu held.
func (e *Env) archived(projectID string) []state.ThreadSummary {
	var out []state.ThreadSummary
	for _, t := range e.shell.Threads {
		if t.IsArchived() && t.ProjectID == projectID {
			out = append(out, t)
		}
	}
	slices.SortStableFunc(out, func(x, y state.ThreadSummary) int { return strings.Compare(y.UpdatedAt, x.UpdatedAt) })
	return out
}

// threadOrder lists the sidebar's thread item ids top to bottom.
func (a *App) threadOrder() []string {
	var ids []string
	for _, e := range a.envs {
		e.mu.Lock()
		projects, threads := e.sorted()
		for _, p := range projects {
			for _, t := range threads {
				if t.ProjectID == p.ID {
					ids = append(ids, itemID("thread", e.ID(), t.ID))
				}
			}
			if a.showArchived {
				for _, t := range e.archived(p.ID) {
					ids = append(ids, itemID("thread", e.ID(), t.ID))
				}
			}
		}
		e.mu.Unlock()
	}
	return ids
}

func (a *App) envSections(c *ui.Context, e *Env, picked *string) {
	t := c.Theme()
	e.mu.Lock()
	defer e.mu.Unlock()
	projects, threads := e.sorted()
	for _, t := range e.shell.Threads {
		if t.IsArchived() {
			a.archivedTotal++
		}
	}

	if len(projects) == 0 {
		a.projectHeader(c, e, e.Label(), "", picked)
		ui.Text(c, connectionWord(e.conn)).FontSize(12).TextColor(t.TextMuted).Padding(4, 10, 4, 32)
		return
	}
	for _, p := range projects {
		title := p.Title
		if len(a.envs) > 1 {
			title += " · " + e.Label()
		}
		a.projectHeader(c, e, title, p.ID, picked)
		for _, th := range threads {
			if th.ProjectID == p.ID {
				a.threadRow(c, e, th, picked)
			}
		}
		if a.showArchived {
			for _, th := range e.archived(p.ID) {
				a.threadRow(c, e, th, picked)
			}
		}
	}
}

// projectHeader is a project's name with its new-thread button.
func (a *App) projectHeader(c *ui.Context, e *Env, title, projectID string, picked *string) {
	t, p := c.Theme(), pal(c)
	ui.Row(c.Key("project|"+e.ID()+"|"+projectID)).Gap(8).Padding(4, 4, 4, 10).Margin(8, 0, 2, 0).AlignItems(ui.Center).Children(func() {
		ui.Icon(c, iconFolder).FontSize(15).TextColor(t.TextMuted)
		ui.Text(c, title).FontWeight(500).NoWrap().Ellipsis("…").Grow(1)
		if projectID == "" {
			return
		}
		id := itemID("new", e.ID(), projectID)
		b := ui.ButtonBase(c).Label("New thread").Tooltip("New thread in " + title).Padding(5).Radius(6)
		if a.selected == id {
			b.Background(p.sidebarPick)
		} else if b.Hovered() {
			b.Background(p.sidebarHover)
		}
		b.Children(func() { ui.Icon(c, iconNewThread).FontSize(14).TextColor(t.TextMuted) })
		if b.Clicked() {
			*picked = id
		}
	})
}

func (a *App) threadRow(c *ui.Context, e *Env, th state.ThreadSummary, picked *string) {
	t, p := c.Theme(), pal(c)
	id := itemID("thread", e.ID(), th.ID)
	if a.rename.id == id {
		a.renameRow(c, e, th)
		return
	}
	label := th.Title
	if label == "" {
		label = "Untitled"
	}
	b := ui.ButtonBase(c.Key(id)).Label(label).Padding(6, 10, 6, 33).Radius(t.Radius).Gap(8).AlignItems(ui.Center).Justify(ui.Start)
	switch {
	case a.selected == id:
		b.Background(p.sidebarPick)
		if !t.Dark {
			b.Shadow(0, 1, 2, 0, ui.RGBA(0, 0, 0, 0.06)).Border(1, t.Border)
		}
	case b.Hovered():
		b.Background(p.sidebarHover)
	}
	unread := th.IsUnread() && a.selected != id
	b.Children(func() {
		text := ui.Text(c, label).NoWrap().Ellipsis("…").Grow(1)
		switch {
		case unread:
			text.FontWeight(600)
		case th.IsSettled() || th.IsArchived():
			text.TextColor(t.TextMuted)
		}
		if th.IsPinned() {
			ui.Icon(c, iconPin).FontSize(12).TextColor(t.TextMuted).Label("Pinned")
		}
		switch {
		case th.PendingRuntimeRequest != nil:
			statusPill(c, "needs you", t.Warning)
		case th.ActiveRunID != nil:
			statusPill(c, "running", t.Accent)
		case th.IsArchived():
			statusPill(c, "archived", t.TextMuted)
		case th.IsSnoozed(time.Now()):
			statusPill(c, "snoozed", t.TextMuted)
		case unread:
			ui.Box(c).Size(7, 7).Radius(4).Background(t.Accent).Shrink(0).Label("Unread")
		}
	})
	b.ContextMenu(func(m *ui.Menu) { a.threadMenu(m, e, th, id) })
	if b.Clicked() {
		*picked = id
	}
}

// statusPill is a dot and a word in one color.
func statusPill(c *ui.Context, text string, color ui.Color) {
	ui.Row(c).Gap(5).AlignItems(ui.Center).Shrink(0).Children(func() {
		ui.Box(c).Size(6, 6).Radius(3).Background(color)
		ui.Text(c, text).FontSize(11).TextColor(color)
	})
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
