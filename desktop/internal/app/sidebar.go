package app

import (
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/fcode/desktop/internal/session"
	"github.com/fijar-lazuardy/fcode/desktop/internal/state"
)

func (a *App) sidebar() {
	on := func(page int) func() bool { return live(a, func() bool { return a.page == page }) }
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Background(pal.sidebar)).Children(func() {
		ui.Column().Style(style.Padding(10, 8, 0, 8)).Children(func() {
			ghostRow(iconSearch, "Search", never).Tooltip(live(a, func() string { return a.withKeys("Search threads, projects and commands", CmdPalette) })).
				OnClick(a.do(func() { a.run(CmdPalette) }))
		})
		ui.ScrollView().Style(style.Grow(1)).Children(func() {
			ui.Column().Style(style.Gap(1), style.Padding(10, 8)).Children(func() {
				ui.For(live(a, a.sidebarRows), func(r sideRow) string { return r.key }, a.sideRow)
			})
		})
		ui.Show(live(a, func() bool { return a.sidebarErr != "" }), func() {
			ui.Text(live(a, func() string { return a.sidebarErr })).Style(style.FontSize(12), style.TextColor(style.Palette.Danger), style.Padding(6, 16))
		})
		ui.Column().Style(style.Gap(2), style.Padding(8), style.BorderColor(style.Palette.Border), style.BorderWidth(1, 0, 0, 0)).Children(func() {
			ghostRow(iconFolderAdd, "Add project", on(pageAddProject)).OnClick(a.do(a.openAddProject))
			ui.Show(live(a, a.hasArchived), func() {
				shown := live(a, func() bool { return a.showArchived })
				ghostRow(iconArchive, func() string {
					if shown() {
						return "Hide archived"
					}
					return "Show archived"
				}, shown).OnClick(a.do(func() { a.showArchived = !a.showArchived }))
			})
			ghostRow(iconGauge, "Usage", on(pageUsage)).OnClick(a.do(func() {
				if a.page != pageUsage {
					a.openUsage()
				}
			}))
			ghostRow(iconSettings, "Settings", on(pageSettings)).OnClick(a.do(a.openSettings))
		})
	})
}

func (a *App) hasArchived() bool {
	return slices.ContainsFunc(a.envs, func(e *Env) bool {
		return slices.ContainsFunc(e.shell.Threads, func(t state.ThreadSummary) bool { return t.IsArchived() && t.IsListed() })
	})
}

// sorted is the sidebar's order below the Pinned section: projects by title and
// their threads newest first, without archived and child threads. Called with
// e.mu held.
func (e *Env) sorted() ([]state.Project, []state.ThreadSummary) {
	projects := slices.Clone(e.shell.Projects)
	slices.SortFunc(projects, func(x, y state.Project) int {
		return strings.Compare(strings.ToLower(x.Title), strings.ToLower(y.Title))
	})
	threads := slices.DeleteFunc(slices.Clone(e.shell.Threads), func(t state.ThreadSummary) bool {
		return t.IsArchived() || !t.IsListed() || sidebarHeading(t) == pinnedHeading
	})
	// ISO timestamps sort as strings.
	slices.SortStableFunc(threads, func(x, y state.ThreadSummary) int { return strings.Compare(y.UpdatedAt, x.UpdatedAt) })
	return projects, threads
}

// archived lists a project's archived threads, newest first. Called with e.mu held.
func (e *Env) archived(projectID string) []state.ThreadSummary {
	var out []state.ThreadSummary
	for _, t := range e.shell.Threads {
		if t.IsArchived() && t.IsListed() && t.ProjectID == projectID {
			out = append(out, t)
		}
	}
	slices.SortStableFunc(out, func(x, y state.ThreadSummary) int { return strings.Compare(y.UpdatedAt, x.UpdatedAt) })
	return out
}

// threadOrder lists the sidebar's thread item ids top to bottom, as shown.
func (a *App) threadOrder() []string {
	for _, e := range a.envs {
		e.lock()
		defer e.unlock()
	}
	var ids []string
	for _, r := range a.sidebarRows() {
		if r.kind == threadItem {
			ids = append(ids, r.key)
		}
	}
	return ids
}

// sideRow is a line of the sidebar. A row whose value changes is made anew,
// so it names what it shows and looks the rest up in bindings.
type sideRow struct {
	kind rowKind
	key  string // unique; a thread keeps its key when it changes groups
	env  *Env
	id   string // project or thread id

	group, label     string // of a groupRow, as defaultCollapsed; group also of a moreRow
	defaultCollapsed bool
}

type rowKind int

const (
	pinnedRow rowKind = iota // the heading of the Pinned section
	projectRow
	emptyRow // an environment without projects
	groupRow
	moreRow // shows or hides the rest of a long list
	threadItem
)

// sidebarRows lists the sidebar top to bottom: the pinned threads of every
// project, then the projects. Within a project: a Working group (active or
// waiting on the user), the open threads, then a collapsed Settled group. Of a
// long list only the start shows at first.
// Called with every env locked.
func (a *App) sidebarRows() []sideRow {
	var rows []sideRow
	for i, p := range a.pinned() {
		if i == 0 {
			rows = append(rows, sideRow{kind: pinnedRow, key: "pinned"})
		}
		rows = append(rows, sideRow{kind: threadItem, key: itemID("thread", p.env.ID(), p.ID), env: p.env, id: p.ID})
	}
	threadsOf := map[*Env][]state.ThreadSummary{}
	for _, e := range a.envs {
		_, threadsOf[e] = e.sorted()
	}
	for _, p := range a.projects() {
		e := p.env
		rows = append(rows, sideRow{kind: projectRow, key: "project|" + p.key(), env: e, id: p.ID})
		add := func(threads []state.ThreadSummary) {
			for _, th := range threads {
				rows = append(rows, sideRow{kind: threadItem, key: itemID("thread", e.ID(), th.ID), env: e, id: th.ID})
			}
		}
		addStaying := func(threads []state.ThreadSummary) {
			for _, th := range threads {
				if a.staysShown(e, th) {
					add([]state.ThreadSummary{th})
				}
			}
		}
		// long is add for a list that can grow without end.
		long := func(key string, threads []state.ThreadSummary) {
			if len(threads) <= previewThreads {
				add(threads)
				return
			}
			key = p.key() + "|" + key
			if a.groupIsCollapsed(key, true) {
				add(threads[:previewThreads])
				addStaying(threads[previewThreads:])
			} else {
				add(threads)
			}
			rows = append(rows, sideRow{kind: moreRow, key: "more|" + key, env: e, id: p.ID, group: key})
		}
		// group is omitted when empty.
		group := func(key, label string, threads []state.ThreadSummary, defaultCollapsed bool, show func()) {
			if len(threads) == 0 {
				return
			}
			ckey := p.key() + "|" + key
			rows = append(rows, sideRow{kind: groupRow, key: "grp|" + ckey, env: e, id: p.ID, group: ckey, label: label, defaultCollapsed: defaultCollapsed})
			if a.groupIsCollapsed(ckey, defaultCollapsed) {
				addStaying(threads)
			} else {
				show()
			}
		}
		var working, open, settled, archived []state.ThreadSummary
		for _, th := range threadsOf[e] {
			if th.ProjectID != p.ID {
				continue
			}
			switch sidebarHeading(th) {
			case workingHeading:
				working = append(working, th)
			case settledHeading:
				settled = append(settled, th)
			default:
				open = append(open, th)
			}
		}
		if a.showArchived {
			archived = e.archived(p.ID)
		}
		if a.projectIsCollapsed(p.key()) {
			addStaying(slices.Concat(working, open, settled, archived))
			continue
		}
		group("working", workingHeading, working, false, func() { add(working) })
		long("more", open)
		group("settled", settledHeading, settled, true, func() { long("more-settled", settled) })
		add(archived)
	}
	for _, e := range a.envs {
		if len(e.shell.Projects) == 0 {
			rows = append(rows, sideRow{kind: projectRow, key: "project|" + e.ID() + "|", env: e}, sideRow{kind: emptyRow, key: "empty|" + e.ID(), env: e})
		}
	}
	return rows
}

func (a *App) sideRow(r sideRow) {
	switch r.kind {
	case pinnedRow:
		pinnedHeader()
	case projectRow:
		a.projectHeader(r.env, r.id)
	case emptyRow:
		ui.Text(live(a, func() string { return connectionWord(r.env.conn) })).
			Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.Padding(4, 10, 4, 32))
	case groupRow:
		a.threadGroup(r)
	case moreRow:
		a.showMore(r.group)
	case threadItem:
		a.threadRow(r.env, r.id)
	}
}

// threadGroup is the heading of a collapsible group, with its count.
func (a *App) threadGroup(r sideRow) {
	count := live(a, func() string {
		n := 0
		for _, th := range r.env.shell.Threads {
			if th.ProjectID == r.id && !th.IsArchived() && th.IsListed() && sidebarHeading(th) == r.label {
				n++
			}
		}
		return strconv.Itoa(n)
	})
	ui.ButtonBase().Label(r.label).
		Style(style.Padding(3, 10, 3, 10), style.Margin(4, 0, 1, 0), style.Radius(6), style.Gap(6), style.Align(style.Center), style.Justify(style.Start), style.Hover(style.Background(pal.sidebarHover))).
		Children(func() {
			ui.Icon(iconChevron).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted),
				style.Rotate(live(a, func() float32 { return chevronRotation(a.groupIsCollapsed(r.group, r.defaultCollapsed)) })))
			ui.Text(r.label).Style(style.FontSize(12), style.FontWeight(600), style.TextColor(style.Palette.TextMuted))
			ui.Text(count).Style(style.FontSize(11), style.TextColor(pal.subtle))
			ui.Spacer()
			unread := live(a, func() bool {
				return a.groupIsCollapsed(r.group, r.defaultCollapsed) && slices.ContainsFunc(r.env.shell.Threads, func(t state.ThreadSummary) bool {
					return t.ProjectID == r.id && !t.IsArchived() && t.IsListed() && sidebarHeading(t) == r.label && t.IsUnread() && !a.staysShown(r.env, t)
				})
			})
			ui.Show(unread, func() { threadStatusMark(threadShown{unread: true}) })
		}).
		OnClick(a.do(func() { a.toggleGroup(r.group, r.defaultCollapsed) }))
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

// projectHeader is a project's name, which folds it away, with its new-thread
// button; or the name of an environment without projects.
func (a *App) projectHeader(e *Env, projectID string) {
	title := live(a, func() string {
		if p, ok := e.project(projectID); ok {
			return a.projectName(e, p)
		}
		return e.Label()
	})
	name := func() { ui.Text(title).Style(style.FontWeight(500), style.SingleLine(true), style.Grow(1)) }
	row := ui.Row().Style(style.Gap(2), style.Margin(8, 0, 2, 0), style.Align(style.Center))
	if projectID == "" {
		row.Style(style.Gap(8), style.Padding(4, 4, 4, 10)).Children(func() {
			ui.Icon(iconFolder).Style(style.FontSize(15), style.TextColor(style.Palette.TextMuted))
			name()
		})
		return
	}
	key := projectKey(e, projectID)
	collapsed := live(a, func() bool { return a.projectIsCollapsed(key) })
	status := ui.NewMemoFunc(live(a, func() threadShown { return a.hiddenStatus(e, projectID) }), func(x, y threadShown) bool { return reflect.DeepEqual(x, y) })
	row.Children(func() {
		ui.ButtonBase().Label(title).Expanded(func() bool { return !collapsed() }).
			Style(style.Grow(1), style.MinWidth(0), style.Gap(8), style.Padding(4, 6, 4, 10), style.Radius(6), style.Align(style.Center), style.Justify(style.Start), style.Hover(style.Background(pal.sidebarHover))).
			Children(func() {
				a.projectIcon(e, projectID)
				name()
				ui.Dynamic(func() { threadStatusMark(status.Get()) })
				ui.Icon(iconChevron).Style(style.FontSize(11), style.TextColor(pal.subtle), style.Rotate(func() float32 { return chevronRotation(collapsed()) }))
			}).
			OnClick(a.do(func() { a.toggleProject(key) }))
		id := itemID("new", e.ID(), projectID)
		ui.ButtonBase().Label("New thread").Tooltip(func() string { return "New thread in " + title() }).
			Style(style.Padding(5), style.Margin(0, 4, 0, 0), style.Radius(6), lit(live(a, func() bool { return a.selected == id }), pal.sidebarPick, pal.sidebarHover)).
			Children(func() { ui.Icon(iconNewThread).Style(style.FontSize(14), style.TextColor(style.Palette.TextMuted)) }).
			OnClick(a.do(func() { a.choose(id) }))
	})
	row.ContextMenu(func(m *ui.Menu) { a.projectMenu(m, e, projectID) })
}

// threadShown is what a thread's row shows, besides its background.
type threadShown struct {
	state.ThreadSummary
	unread       bool
	snoozed      bool   // until a time that passes by itself
	driver, name string // of the provider; empty while unknown
	from         string // the project of a row in the Pinned section
}

func (a *App) threadRow(e *Env, threadID string) {
	id := itemID("thread", e.ID(), threadID)
	selected := live(a, func() bool { return a.openRow == id })
	th := ui.NewMemoFunc(live(a, func() threadShown {
		out := threadShown{}
		out.ThreadSummary, _ = e.summary(threadID)
		out.unread = out.IsUnread() && a.selected != id
		out.snoozed = out.IsSnoozed(time.Now())
		out.from = a.pinnedFrom(e, out.ThreadSummary)
		if prov, ok := e.config.Provider(out.ProviderInstanceID); ok {
			out.driver, out.name = prov.Driver, prov.Name()
		}
		return out
	}), func(x, y threadShown) bool { return reflect.DeepEqual(x, y) })
	ui.Show(live(a, func() bool { return a.rename.id == id }), a.renameRow, func() {
		ui.ButtonBase().Label(func() string { return threadTitle(th.Get().ThreadSummary) }).
			// The border is always there, so that picking a row does not move the others.
			Style(style.Padding(5, 9), style.BorderWidth(1), style.Radius(themeRadius), style.Gap(8), style.Align(style.Start), style.Justify(style.Start),
				lit(selected, pal.sidebarPick, pal.sidebarHover),
				style.Dynamic(func() style.Attr {
					if !selected() || ui.Current().Theme().Dark {
						return style.BorderColor(style.Transparent)
					}
					return style.Of(style.BorderColor(style.Palette.Border),
						style.Shadow(style.BoxShadow{Y: 1, Blur: 2, Color: style.RGBA(0, 0, 0, 0.06)}))
				})).
			Children(func() { ui.Dynamic(func() { a.threadRowContent(th.Get()) }) }).
			ContextMenu(func(m *ui.Menu) { a.threadMenu(m, e, threadID) }).
			OnClick(a.do(func() { a.choose(id) }))
	})
}

func threadTitle(th state.ThreadSummary) string {
	if th.Title == "" {
		return "Untitled"
	}
	return th.Title
}

func (a *App) threadRowContent(th threadShown) {
	// Provider glyph as a leading avatar, like the agent badge in T3.
	ui.Row().Style(style.Width(18), style.Justify(style.Center)).Children(func() {
		if th.name != "" {
			providerIcon(th.driver, th.name, 14)
		} else {
			ui.Icon(iconMessageCircle).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
		}
	})
	ui.Column().Style(style.Gap(2), style.Grow(1)).Children(func() {
		ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
			text := ui.Text(threadTitle(th.ThreadSummary)).Style(style.SingleLine(true), style.Grow(1))
			switch {
			case th.unread:
				text.Style(style.FontWeight(600))
			case th.IsSettled() || th.IsArchived():
				text.Style(style.TextColor(style.Palette.TextMuted))
			}
			if th.IsPinned() && th.from == "" {
				ui.Icon(iconPin).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted)).Label("Pinned")
			}
			threadStatusMark(th)
		})
		a.threadMeta(th)
	})
}

// threadStatusMark is the run state shown on a row: a pill for live or waiting
// work, or an unread dot.
func threadStatusMark(th threadShown) {
	switch {
	case th.NeedsUser():
		statusPill("needs you", style.Palette.Warning)
	case th.ActiveRunID != nil:
		statusPill("running", style.Palette.Accent)
	case th.IsArchived():
		statusPill("archived", style.Palette.TextMuted)
	case th.snoozed:
		statusPill("snoozed", style.Palette.TextMuted)
	case th.unread:
		ui.Box().Style(style.Width(7), style.Height(7), style.Radius(4), style.Background(style.Palette.Accent), style.NoShrink(true)).Label("Unread")
	}
}

// threadMeta is what stands below a thread's title: the branch, its pull
// request, and when the thread last changed. A pinned row says its project first.
func (a *App) threadMeta(th threadShown) {
	branch := ""
	if th.Branch != nil {
		branch = *th.Branch
	}
	pr, hasPR := th.LinkedPullRequest()
	age := func() {
		ui.Text(live(a, func() string { return relTime(th.UpdatedAt) })).Style(style.FontSize(10), style.TextColor(pal.subtle), style.NoWrap(true))
	}
	if th.from != "" {
		ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
			ui.Icon(iconFolder).Style(style.FontSize(10), style.TextColor(style.Palette.TextMuted))
			ui.Text(th.from).Style(style.FontSize(10), style.TextColor(style.Palette.TextMuted), style.SingleLine(true), style.Grow(1))
			age()
		})
	}
	if branch == "" && !hasPR && (th.from != "" || relTime(th.UpdatedAt) == "") {
		return
	}
	ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
		if branch != "" {
			ui.Icon(iconGitBranch).Style(style.FontSize(10), style.TextColor(style.Palette.TextMuted))
			ui.Text(branch).Style(style.FontSize(10), style.TextColor(style.Palette.TextMuted), style.SingleLine(true), style.MaxWidth(116))
		}
		if hasPR {
			color := prStateColor(pr.State())
			ui.Icon(iconGitPullRequest).Style(style.FontSize(10), style.TextColor(color))
			ui.Textf("#%d", pr.Number).Style(style.FontSize(10), style.TextColor(color), style.NoWrap(true))
		}
		ui.Spacer()
		if th.from == "" {
			age()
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

func prStateColor(state string) style.Color {
	switch state {
	case "merged":
		return style.Palette.Accent
	case "closed":
		return style.Palette.Danger
	case "open":
		return style.Palette.Success
	}
	return style.Palette.TextMuted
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
	kind := live(a, func() session.Kind { return e.conn.Kind })
	ui.DynamicOn(kind, func(kind session.Kind) {
		var action string
		switch kind {
		case session.Ready, session.Stopped:
			return
		case session.Offline:
			action = "Retry now"
			c := ui.Current()
			var tick, stop func()
			tick = a.do(func() { stop = c.After(time.Second, tick) }) // keep the countdown current
			stop = c.After(time.Second, tick)
			ui.OnCleanup(func() { stop() })
		case session.AuthRequired:
			action = "Pair again"
		case session.VersionMismatch:
			action = "Retry"
		}
		ui.Row().Style(style.Gap(10), style.Padding(8, 16), style.Align(style.Center), style.Background(style.Palette.Surface),
			style.BorderColor(style.Palette.Border), style.BorderWidth(0, 0, 1, 0)).Children(func() {
			ui.Text(live(a, func() string { return connectionText(e) })).Label("Connection").Style(style.Grow(1))
			if action == "" {
				ui.Spinner()
				return
			}
			ui.Button(action).OnClick(a.do(func() {
				if kind == session.AuthRequired {
					a.openPair(strings.TrimSuffix(e.cred.HTTPBase, "/"))
					return
				}
				e.backend.Retry()
			}))
		})
	})
}

// connectionText says how the connection is. Called with e locked.
func connectionText(e *Env) string {
	switch e.conn.Kind {
	case session.Connecting:
		return "Connecting to " + e.Label() + "…"
	case session.Offline:
		wait := time.Until(e.conn.RetryAt).Round(time.Second)
		text := fmt.Sprintf("%s is unreachable. Retrying in %s.", e.Label(), max(wait, 0))
		if e.conn.Err != nil {
			text += " (" + e.conn.Err.Error() + ")"
		}
		return text
	case session.AuthRequired:
		return e.Label() + " no longer accepts this device's session. Pair again with a new code."
	case session.VersionMismatch:
		return "This app and " + e.Label() + " speak different protocol versions. Update one of them."
	}
	return ""
}
