package app

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/fcode/desktop/internal/session"
	"github.com/fijar-lazuardy/fcode/desktop/internal/state"
)

func (a *App) sidebar() {
	p := pal()
	// TODO(mygo 1.0): .Background(p.sidebar) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Background(p.sidebar)).Children(func() {
		picked := "" // chosen after the env locks are released
		a.renameDrawn, a.archivedTotal = false, 0
		renaming := a.rename.id
		ui.ScrollView().Style(style.Grow(1)).Children(func() {
			ui.Column().Style(style.Gap(1), style.Padding(10, 8)).Children(func() {
				for _, e := range a.envs {
					a.envSections(e, &picked)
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
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if a.sidebarErr != "" {
			ui.Text(a.sidebarErr).Style(style.FontSize(12), style.TextColor(style.Palette.Danger), style.Padding(6, 16))
		}
		ui.Column().Style(style.Gap(2), style.Padding(8), style.BorderColor(style.Palette.Border), style.BorderWidth(1, 0, 0, 0)).Children(func() {
			ghostRow(iconFolderAdd, "Add project", a.page == pageAddProject).OnClick(func() {
				a.openAddProject()
			})
			if a.archivedTotal > 0 {
				label := "Show archived"
				if a.showArchived {
					label = "Hide archived"
				}
				// TODO(mygo 1.0): this handler changes a.showArchived, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
				ghostRow(iconArchive, label, a.showArchived).OnClick(func() {
					a.showArchived = !a.showArchived
				})
			}
			// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … })
			if ghostRow(iconGauge, "Usage", a.page == pageUsage).Clicked() && a.page != pageUsage {
				a.openUsage()
			}
			ghostRow(iconSettings, "Settings", a.page == pageSettings).OnClick(func() {
				a.openSettings()
			})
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

func (a *App) envSections(e *Env, picked *string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	projects, threads := e.sorted()
	for _, t := range e.shell.Threads {
		if t.IsArchived() {
			a.archivedTotal++
		}
	}

	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if len(projects) == 0 {
		a.projectHeader(e, e.Label(), "", picked)
		ui.Text(connectionWord(e.conn)).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.Padding(4, 10, 4, 32))
		return
	}
	for _, p := range projects {
		title := p.Title
		if len(a.envs) > 1 {
			title += " · " + e.Label()
		}
		a.projectHeader(e, title, p.ID, picked)

		// Within a project: a Working group (active or waiting on the user), the
		// open threads, then a collapsed Settled group. Pinned threads stay in the
		// open list so they are always visible. threads is already pinned-first.
		var working, open, settled []state.ThreadSummary
		for _, th := range threads {
			if th.ProjectID != p.ID {
				continue
			}
			switch {
			case th.IsWorking():
				working = append(working, th)
			case th.IsSettled() && !th.IsPinned():
				settled = append(settled, th)
			default:
				open = append(open, th)
			}
		}
		a.threadGroup(e, p.ID, "working", "Working", working, picked, false)
		for _, th := range open {
			a.threadRow(e, th, picked)
		}
		a.threadGroup(e, p.ID, "settled", "Settled", settled, picked, true)
		if a.showArchived {
			for _, th := range e.archived(p.ID) {
				a.threadRow(e, th, picked)
			}
		}
	}
}

// threadGroup renders a collapsible Working/Settled group with its count. It is
// omitted when empty; defaultCollapsed sets the state until the user toggles it.
func (a *App) threadGroup(e *Env, projectID, key, label string, threads []state.ThreadSummary, picked *string, defaultCollapsed bool) {
	c := ui.Current()
	if len(threads) == 0 {
		return
	}
	t, p := c.Theme(), pal()
	ckey := e.ID() + "|" + projectID + "|" + key
	collapsed := a.groupIsCollapsed(ckey, defaultCollapsed)
	b := ui.ButtonBase().Key("grp|"+ckey).Label(label).Style(style.Padding(3, 10, 3, 10), style.Margin(4, 0, 1, 0), style.Radius(6), style.Gap(6), style.Align(style.Center), style.Justify(style.Start))
	// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
	if b.Hovered() {
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		b.Background(p.sidebarHover)
	}
	b.Children(func() {
		// TODO(mygo 1.0): transforms are attributes in 1.0 (s.X, s.Y, s.Scale, s.Rotate…, or s.Pose(s.Transform{…})), animated with ui.Animate(…); ui.Transforms([]s.Transform{…}) composes them in the order given, as the calls did
		ui.Icon(iconChevron).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted)).Rotate(chevronRotation(collapsed))
		ui.Text(label).Style(style.FontSize(12), style.FontWeight(600), style.TextColor(style.Palette.TextMuted))
		// TODO(mygo 1.0): .TextColor(p.subtle) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Textf("%d", len(threads)).Style(style.FontSize(11), style.TextColor(p.subtle))
	})
	b.OnClick(func() {
		a.toggleGroup(ckey, defaultCollapsed)
	})
	if !collapsed {
		for _, th := range threads {
			a.threadRow(e, th, picked)
		}
	}
}

func (a *App) groupIsCollapsed(key string, def bool) bool {
	if v, ok := a.groupCollapse[key]; ok {
		return v
	}
	return def
}

func (a *App) toggleGroup(key string, def bool) {
	if a.groupCollapse == nil {
		a.groupCollapse = map[string]bool{}
	}
	a.groupCollapse[key] = !a.groupIsCollapsed(key, def)
}

func chevronRotation(collapsed bool) float32 {
	if collapsed {
		return -90
	}
	return 0
}

// projectHeader is a project's name with its new-thread button.
func (a *App) projectHeader(e *Env, title, projectID string, picked *string) {
	c := ui.Current()
	t, p := c.Theme(), pal()
	ui.Row().Key("project|"+e.ID()+"|"+projectID).Style(style.Gap(8), style.Padding(4, 4, 4, 10), style.Margin(8, 0, 2, 0), style.Align(style.Center)).Children(func() {
		ui.Icon(iconFolder).Style(style.FontSize(15), style.TextColor(style.Palette.TextMuted))
		ui.Text(title).Style(style.FontWeight(500), style.SingleLine(true), style.Grow(1))
		if projectID == "" {
			return
		}
		id := itemID("new", e.ID(), projectID)
		b := ui.ButtonBase().Label("New thread").Tooltip("New thread in "+title).Style(style.Padding(5), style.Radius(6))
		// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
		if a.selected == id {
			// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
			b.Background(p.sidebarPick)
		} else if b.Hovered() {
			// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
			b.Background(p.sidebarHover)
		}
		b.Children(func() { ui.Icon(iconNewThread).Style(style.FontSize(14), style.TextColor(style.Palette.TextMuted)) })
		// TODO(mygo 1.0): this handler changes *picked, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
		b.OnClick(func() {
			*picked = id
		})
	})
}

func (a *App) threadRow(e *Env, th state.ThreadSummary, picked *string) {
	c := ui.Current()
	t, p := c.Theme(), pal()
	id := itemID("thread", e.ID(), th.ID)
	if a.rename.id == id {
		a.renameRow(e, th)
		return
	}
	label := th.Title
	if label == "" {
		label = "Untitled"
	}
	b := ui.ButtonBase().Key(id).Label(label).Style(style.Padding(6, 10), style.Radius(t.Radius), style.Gap(8), style.Align(style.Start), style.Justify(style.Start))
	// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
	switch {
	case a.selected == id:
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		b.Background(p.sidebarPick)
		if !t.Dark {
			// TODO(mygo 1.0): .Border is an attribute now: put s.BorderWidth(…), s.BorderColor(…) in the element's Style, given a signal or a function of the state
			// TODO(mygo 1.0): .Shadow is an attribute now: put s.Shadow(s.BoxShadow{X, Y, Blur, Spread, Color}) in the element's Style, given a signal or a function of the state; an element's shadows, outer and inset, are one s.Shadow(first, more…), in their order
			b.Shadow(0, 1, 2, 0, style.RGBA(0, 0, 0, 0.06)).Border(1, style.Palette.Border)
		}
	case b.Hovered():
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		b.Background(p.sidebarHover)
	}
	unread := th.IsUnread() && a.selected != id
	b.Children(func() {
		// Provider glyph as a leading avatar, like the agent badge in T3.
		ui.Row().Style(style.Width(18), style.Justify(style.Center)).Children(func() {
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if prov, ok := e.config.Provider(th.ProviderInstanceID); ok {
				providerIcon(prov.Driver, prov.Name(), 14)
			} else {
				ui.Icon(iconMessageCircle).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
			}
		})
		ui.Column().Style(style.Gap(2), style.Grow(1)).Children(func() {
			ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
				text := ui.Text(label).Style(style.SingleLine(true), style.Grow(1))
				switch {
				case unread:
					// TODO(mygo 1.0): .FontWeight is an attribute now: put s.FontWeight(…) in the element's Style, given a signal or a function of the state
					text.FontWeight(600)
				case th.IsSettled() || th.IsArchived():
					// TODO(mygo 1.0): .TextColor is an attribute now: put s.TextColor(…) in the element's Style, given a signal or a function of the state
					text.TextColor(style.Palette.TextMuted)
				}
				if th.IsPinned() {
					ui.Icon(iconPin).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted)).Label("Pinned")
				}
				threadStatusMark(th, unread)
			})
			a.threadMeta(th)
		})
	})
	b.ContextMenu(func(m *ui.Menu) { a.threadMenu(m, e, th, id) })
	// TODO(mygo 1.0): this handler changes *picked, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
	b.OnClick(func() {
		*picked = id
	})
}

// threadStatusMark is the run state shown on a row: a pill for live or waiting
// work, or an unread dot.
func threadStatusMark(th state.ThreadSummary, unread bool) {
	switch {
	case th.PendingRuntimeRequest != nil:
		statusPill("needs you", style.Palette.Warning)
	case th.ActiveRunID != nil:
		statusPill("running", style.Palette.Accent)
	case th.IsArchived():
		statusPill("archived", style.Palette.TextMuted)
	case th.IsSnoozed(time.Now()):
		statusPill("snoozed", style.Palette.TextMuted)
	case unread:
		ui.Box().Style(style.Width(7), style.Height(7), style.Radius(4), style.Background(style.Palette.Accent), style.NoShrink(true)).Label("Unread")
	}
}

// threadMeta is the second line of a thread row: the branch, its pull request,
// and when the thread last changed.
func (a *App) threadMeta(th state.ThreadSummary) {
	c := ui.Current()
	t := c.Theme()
	rel := relTime(th.UpdatedAt)
	branch := ""
	if th.Branch != nil {
		branch = *th.Branch
	}
	pr, hasPR := th.LinkedPullRequest()
	if branch == "" && !hasPR && rel == "" {
		return
	}
	ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
		if branch != "" {
			ui.Icon(iconGitBranch).Style(style.FontSize(10), style.TextColor(style.Palette.TextMuted))
			ui.Text(branch).Style(style.FontSize(10), style.TextColor(style.Palette.TextMuted), style.SingleLine(true), style.MaxWidth(116))
		}
		if hasPR {
			color := prStateColor(t, pr.State())
			// TODO(mygo 1.0): .TextColor(color) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Icon(iconGitPullRequest).Style(style.FontSize(10), style.TextColor(color))
			// TODO(mygo 1.0): .TextColor(color) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Textf("#%d", pr.Number).Style(style.FontSize(10), style.TextColor(color), style.NoWrap(true))
		}
		ui.Spacer()
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if rel != "" {
			// TODO(mygo 1.0): .TextColor(pal().subtle) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(rel).Style(style.FontSize(10), style.TextColor(pal().subtle), style.NoWrap(true))
		}
	})
}

// relTime is a compact "how long ago", like T3's row timestamps.
func relTime(iso string) string {
	if iso == "" {
		return ""
	}
	tm, err := time.Parse(time.RFC3339, iso)
	if err != nil {
		return ""
	}
	d := time.Since(tm)
	if d < 0 {
		d = 0
	}
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%ds", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh", int(d.Hours()))
	default:
		return fmt.Sprintf("%dd", int(d.Hours()/24))
	}
}

func prStateColor(t *ui.Theme, state string) style.Color {
	switch state {
	case "merged":
		return t.Accent
	case "closed":
		return t.Danger
	case "open":
		return t.Success
	}
	return t.TextMuted
}

// statusPill is a dot and a word in one color.
func statusPill(text string, color style.Color) {
	ui.Row().Style(style.Gap(5), style.Align(style.Center), style.NoShrink(true)).Children(func() {
		ui.Box().Style(style.Width(6), style.Height(6), style.Radius(3), style.Background(color))
		ui.Text(text).Style(style.FontSize(11), style.TextColor(color))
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
func (a *App) banner(e *Env) {
	c := ui.Current()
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
		// TODO(mygo 1.0): c.After(d) asked for a frame later; c.After(d, fn) runs fn then (returning a cancel func): change state in fn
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
	ui.Row().Style(style.Gap(10), style.Padding(8, 16), style.Align(style.Center), style.Background(style.Palette.Surface), style.BorderColor(style.Palette.
		Border), style.BorderWidth(0, 0, 1, 0)).Children(func() {
		ui.Text(text).Style(style.Grow(1)).Label("Connection")
		if action == "" {
			ui.Spinner()
			return
		}
		// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … }) (left as it is: the if has an init, an else, or leaves the function)
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if ui.Button(action).Clicked() {
			if conn.Kind == session.AuthRequired {
				a.openPair(strings.TrimSuffix(e.cred.HTTPBase, "/"))
				return
			}
			e.backend.Retry()
		}
	})
}
