package app

import (
	"fmt"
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
	a.refs.threads = map[string]ui.Element{}
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Background(pal.sidebar)).Children(func() {
		ui.Column().Style(style.Padding(10, 8, 0, 8)).Children(func() {
			ui.Row().Style(style.Gap(2), style.Align(style.Center)).Children(func() {
				ghostRow(iconSearch, "Search", never).Tooltip(live(a, func() string { return a.withKeys("Search threads, projects and commands", CmdPalette) })).
					Style(style.Grow(1)).OnClick(a.do(func() { a.run(CmdPalette) }))
				a.filterButton()
			})
			a.filterBar()
		})
		// Only the rows in view are made: each asks its state at every change.
		rows := ui.NewMemoFunc(live(a, a.sidebarRows), sameSlice)
		list := ui.List(rows, func(r sideRow) string { return r.key }, func(r sideRow, _ ui.ListRow) { a.sideRow(r) }).KeepOffset(true).
			Style(style.Grow(1), style.Gap(1), style.Padding(10, 8))
		renamed := live(a, func() int {
			return slices.IndexFunc(rows.Get(), func(r sideRow) bool { return r.kind == threadItem && r.key == a.rename.id })
		})
		kept := []int(nil)
		ui.Watch(renamed, func(i, _ int) {
			if kept = nil; i >= 0 {
				kept = []int{i}
				list.ScrollTo(i, 0)
			}
		})
		list.Keep(func() []int { return kept }) // what was typed so far, as the user scrolls away
		ui.Show(live(a, func() bool { return a.sidebarErr != "" }), func() {
			ui.Text(live(a, func() string { return a.sidebarErr })).Style(fontSize(12), style.TextColor(style.Palette.Danger), style.Padding(6, 16))
		})
		a.pickBar()
		ui.Column().Style(style.Gap(2), style.Padding(8)).Children(func() {
			ghostRow(iconFolderAdd, "Add project", on(pageAddProject)).OnClick(a.do(a.openAddProject))
			ui.Show(live(a, func() bool { return a.filter == nil && a.hasArchived() }), func() {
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
	return a.sidebarData().hasArchived
}

// sortedProjects are a server's projects by title. Called with e.mu held.
func (e *Env) sortedProjects() []state.Project {
	projects := slices.Clone(e.shell.Projects)
	slices.SortFunc(projects, func(x, y state.Project) int {
		return strings.Compare(strings.ToLower(x.Title), strings.ToLower(y.Title))
	})
	return projects
}

// sortedThreads are the threads below the Pinned section, newest first,
// without archived and child ones. Called with e.mu held, as they are the
// shell's own.
func (e *Env) sortedThreads() []*state.ThreadSummary {
	return e.newest(func(t *state.ThreadSummary) bool {
		return !t.IsArchived() && t.IsListed() && sidebarHeading(*t) != pinnedHeading
	})
}

// archived lists a project's archived threads, newest first. Called with e.mu held.
func (e *Env) archived(projectID string) []*state.ThreadSummary {
	return e.newest(func(t *state.ThreadSummary) bool { return t.ProjectID == projectID && t.IsArchived() && t.IsListed() })
}

func (e *Env) newest(keep func(*state.ThreadSummary) bool) []*state.ThreadSummary {
	var out []*state.ThreadSummary
	for i := range e.shell.Threads {
		if t := &e.shell.Threads[i]; keep(t) {
			out = append(out, t)
		}
	}
	// ISO timestamps sort as strings.
	slices.SortStableFunc(out, func(x, y *state.ThreadSummary) int { return strings.Compare(y.UpdatedAt, x.UpdatedAt) })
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

	group, label     string // of a groupRow, as defaultCollapsed; group also of a moreRow, label of a noMatchRow
	defaultCollapsed bool

	// of a threadGroupRow, whose group is its threadGroupKey; groupID also of
	// the threads under one
	groupID, color string
}

type rowKind int

const (
	pinnedRow rowKind = iota // the heading of the Pinned section
	projectRow
	emptyRow // an environment without projects
	groupRow
	moreRow // shows or hides the rest of a long list
	threadItem
	threadGroupRow // the heading of one of the user's thread groups
	noMatchRow     // no thread has what the filter asks for
)

// sidebarRows lists the sidebar top to bottom: the pinned threads of every
// project, then the projects. Within a project: a Working group (active or
// waiting on the user), the open threads, then a collapsed Settled group. Of a
// long list only the start shows at first.
// Called with every env locked.
func (a *App) sidebarRows() []sideRow {
	if a.filter != nil {
		return a.filteredRows()
	}
	return a.sidebarData().rows
}

type groupStats struct {
	count  int
	unread bool        // unread and not staying shown
	urgent threadShown // the most urgent of its threads, of a thread group
}

type envShellKey struct {
	env      *Env
	shellRev uint64
	projects int
}

type sidebarCache struct {
	valid       bool
	envs        []envShellKey
	showArch    bool
	openRow     string
	renameID    string
	picks       []string
	sort        string
	collapsed   []string
	order       []string
	closed      []string // thread groups
	groupRev    uint64
	nextWake    time.Time
	rows        []sideRow
	groups      map[string]groupStats  // keyed by groupRow.group
	hidden      map[string]threadShown // keyed by projectKey(e, projectID)
	hasArchived bool
}

// sidebarData caches the derived sidebar rows, group stats, and collapsed
// project indicators until shell or sidebar state changes (or a snooze wakes).
// Called with every env locked.
func (a *App) sidebarData() *sidebarCache {
	now := time.Now()
	if !a.sidebarCacheMatches(now) {
		a.buildSidebar(now)
	}
	return &a.sidebarCache
}

func (a *App) sidebarCacheMatches(now time.Time) bool {
	c := &a.sidebarCache
	if !c.valid || len(c.envs) != len(a.envs) {
		return false
	}
	if !c.nextWake.IsZero() && !now.Before(c.nextWake) {
		return false
	}
	if c.showArch != a.showArchived || c.openRow != a.openRow || c.renameID != a.rename.id ||
		c.sort != a.prefs.Sidebar.Sort || c.groupRev != a.groupCollapseRev {
		return false
	}
	if !slices.Equal(c.picks, a.picks.ids) || !slices.Equal(c.collapsed, a.prefs.Sidebar.Collapsed) || !slices.Equal(c.order, a.prefs.Sidebar.Order) || !slices.Equal(c.closed, a.prefs.Sidebar.ClosedGroups) {
		return false
	}
	for i, e := range a.envs {
		if c.envs[i] != (envShellKey{env: e, shellRev: e.shell.Rev, projects: len(e.shell.Projects)}) {
			return false
		}
	}
	return true
}

func byNewest(x, y *state.ThreadSummary) int { return strings.Compare(y.UpdatedAt, x.UpdatedAt) }

func (a *App) buildSidebar(now time.Time) {
	rows := make([]sideRow, 0, len(a.sidebarCache.rows))
	groups := map[string]groupStats{}
	hidden := map[string]threadShown{}
	var nextWake time.Time
	hasArchived := false

	for i, p := range a.pinned() {
		if i == 0 {
			rows = append(rows, sideRow{kind: pinnedRow, key: "pinned"})
		}
		rows = append(rows, sideRow{kind: threadItem, key: itemID("thread", p.env.ID(), p.ID), env: p.env, id: p.ID})
	}
	threadsOf := map[string][]*state.ThreadSummary{} // by sideProject.key
	archivedOf := map[string][]*state.ThreadSummary{}
	envKeys := make([]envShellKey, len(a.envs))
	for idx, e := range a.envs {
		envKeys[idx] = envShellKey{env: e, shellRev: e.shell.Rev, projects: len(e.shell.Projects)}
		for i := range e.shell.Threads {
			th := &e.shell.Threads[i]
			// A snoozed thread is out of the Pinned section and of its group.
			if (th.IsPinned() || th.Group != nil) && !th.IsSettled() && th.SnoozedUntil != nil {
				if until, err := time.Parse(time.RFC3339, *th.SnoozedUntil); err == nil && until.After(now) {
					if nextWake.IsZero() || until.Before(nextWake) {
						nextWake = until
					}
				}
			}
			if !th.IsListed() {
				continue
			}
			if th.IsArchived() {
				hasArchived = true
				if a.showArchived {
					key := projectKey(e, th.ProjectID)
					archivedOf[key] = append(archivedOf[key], th)
				}
				continue
			}
			if sidebarHeading(*th) == pinnedHeading {
				continue
			}
			key := projectKey(e, th.ProjectID)
			threadsOf[key] = append(threadsOf[key], th)
		}
	}
	for _, p := range a.projects() {
		e := p.env
		pkey := p.key()
		rows = append(rows, sideRow{kind: projectRow, key: "project|" + pkey, env: e, id: p.ID})
		add := func(threads []*state.ThreadSummary) {
			for _, th := range threads {
				rows = append(rows, sideRow{kind: threadItem, key: itemID("thread", e.ID(), th.ID), env: e, id: th.ID})
			}
		}
		addStaying := func(threads []*state.ThreadSummary) {
			for _, th := range threads {
				if a.staysShown(e, *th) {
					add([]*state.ThreadSummary{th})
				}
			}
		}
		// long is add for a list that can grow without end.
		long := func(key string, threads []*state.ThreadSummary) {
			if len(threads) <= previewThreads {
				add(threads)
				return
			}
			key = pkey + "|" + key
			if a.groupIsCollapsed(key, true) {
				add(threads[:previewThreads])
				addStaying(threads[previewThreads:])
			} else {
				add(threads)
			}
			rows = append(rows, sideRow{kind: moreRow, key: "more|" + key, env: e, id: p.ID, group: key})
		}
		// group is omitted when empty.
		group := func(key, label string, threads []*state.ThreadSummary, defaultCollapsed bool, show func()) {
			if len(threads) == 0 {
				return
			}
			ckey := pkey + "|" + key
			unread := slices.ContainsFunc(threads, func(th *state.ThreadSummary) bool {
				return th.IsUnread() && !a.staysShown(e, *th)
			})
			groups[ckey] = groupStats{count: len(threads), unread: unread}
			rows = append(rows, sideRow{kind: groupRow, key: "grp|" + ckey, env: e, id: p.ID, group: ckey, label: label, defaultCollapsed: defaultCollapsed})
			if a.groupIsCollapsed(ckey, defaultCollapsed) {
				addStaying(threads)
			} else {
				show()
			}
		}
		list := threadsOf[pkey]
		slices.SortStableFunc(list, byNewest)
		var working, open, settled []*state.ThreadSummary
		for _, th := range list {
			switch sidebarHeading(*th) {
			case workingHeading:
				working = append(working, th)
			case settledHeading:
				settled = append(settled, th)
			default:
				open = append(open, th)
			}
		}
		archived := archivedOf[pkey]
		if len(archived) > 1 {
			slices.SortStableFunc(archived, byNewest)
		}
		if a.projectIsCollapsed(pkey) {
			var st threadShown
			for _, th := range list {
				if a.staysShown(e, *th) {
					continue
				}
				st.ChildNeedsUser = st.ChildNeedsUser || th.NeedsUser()
				st.unread = st.unread || th.IsUnread()
				if th.ActiveRunID != nil {
					st.ActiveRunID = th.ActiveRunID
				}
			}
			if st.ChildNeedsUser || st.unread || st.ActiveRunID != nil {
				hidden[pkey] = st
			}
			addStaying(slices.Concat(working, open, settled, archived))
			continue
		}
		members := map[string][]*state.ThreadSummary{}
		working = takeGrouped(working, members, now)
		open = takeGrouped(open, members, now)
		group("working", workingHeading, working, false, func() { add(working) })
		for _, list := range sortedGroups(members) {
			g, _ := e.groupNamed(list[0].Group.ID) // also by its threads that stand elsewhere
			gkey := threadGroupKey(e, p.ID, g.ID)
			groups[gkey] = groupStats{count: len(list), urgent: a.mostUrgent(e, list)}
			rows = append(rows, sideRow{kind: threadGroupRow, key: "tgrp|" + gkey, env: e, id: p.ID, group: gkey, groupID: g.ID, label: g.Name, color: g.Color()})
			shown := list
			if slices.Contains(a.prefs.Sidebar.ClosedGroups, gkey) {
				shown = slices.DeleteFunc(slices.Clone(list), func(th *state.ThreadSummary) bool { return !a.staysShown(e, *th) })
			}
			for _, th := range shown {
				rows = append(rows, sideRow{kind: threadItem, key: itemID("thread", e.ID(), th.ID), env: e, id: th.ID, groupID: g.ID, color: g.Color()})
			}
		}
		long("more", open)
		group("settled", settledHeading, settled, true, func() { long("more-settled", settled) })
		add(archived)
	}
	for _, e := range a.envs {
		if len(e.shell.Projects) == 0 {
			rows = append(rows, sideRow{kind: projectRow, key: "project|" + e.ID() + "|", env: e}, sideRow{kind: emptyRow, key: "empty|" + e.ID(), env: e})
		}
	}
	a.sidebarCache = sidebarCache{
		valid:       true,
		envs:        envKeys,
		showArch:    a.showArchived,
		openRow:     a.openRow,
		renameID:    a.rename.id,
		picks:       slices.Clone(a.picks.ids),
		sort:        a.prefs.Sidebar.Sort,
		collapsed:   slices.Clone(a.prefs.Sidebar.Collapsed),
		order:       slices.Clone(a.prefs.Sidebar.Order),
		closed:      slices.Clone(a.prefs.Sidebar.ClosedGroups),
		groupRev:    a.groupCollapseRev,
		nextWake:    nextWake,
		rows:        rows,
		groups:      groups,
		hidden:      hidden,
		hasArchived: hasArchived,
	}
}

func (a *App) sideRow(r sideRow) {
	switch r.kind {
	case pinnedRow:
		pinnedHeader()
	case projectRow:
		a.projectHeader(r.env, r.id)
	case emptyRow:
		ui.Text(live(a, func() string { return connectionWord(r.env.conn) })).
			Style(fontSize(12), style.TextColor(style.Palette.TextMuted), style.Padding(4, 10, 4, 32))
	case noMatchRow:
		ui.Text(r.label).Style(style.TextColor(style.Palette.TextMuted), style.Padding(6, 10))
	case groupRow:
		a.threadGroup(r)
	case moreRow:
		a.showMore(r.group)
	case threadGroupRow:
		a.threadGroupHeader(r)
	case threadItem:
		if r.groupID == "" {
			a.threadRow(r.env, r.id)
			return
		}
		// A line in the group's color ties its threads to the heading.
		ui.Column().Style(style.Margin(0, 0, 0, 15), style.Padding(0, 0, 0, 5), style.BorderWidth(0, 0, 0, 2), style.BorderColor(groupColor(r.color).Alpha(0.45))).
			Children(func() { a.threadRow(r.env, r.id) })
	}
}

// threadGroup is the heading of a collapsible group, with its count.
func (a *App) threadGroup(r sideRow) {
	count := live(a, func() string { return strconv.Itoa(a.sidebarData().groups[r.group].count) })
	ui.ButtonBase().Label(r.label).
		Style(style.Padding(3, 10, 3, 10), style.Margin(4, 0, 1, 0), style.Radius(6), style.Gap(6), style.Align(style.Center), style.Justify(style.Start), hoverBg(pal.sidebarHover)).
		Children(func() {
			ui.Icon(iconChevron).Style(fontSize(11), style.TextColor(style.Palette.TextMuted),
				style.Rotate(live(a, func() float32 { return chevronRotation(a.groupIsCollapsed(r.group, r.defaultCollapsed)) })))
			ui.Text(r.label).Style(fontSize(12), style.FontWeight(600), style.TextColor(style.Palette.TextMuted))
			ui.Text(count).Style(fontSize(11), style.TextColor(pal.subtle))
			ui.Spacer()
			unread := live(a, func() bool {
				return a.groupIsCollapsed(r.group, r.defaultCollapsed) && a.sidebarData().groups[r.group].unread
			})
			ui.Show(unread, func() { threadStatusMark(threadShown{unread: true}, headerPill) })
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
	a.groupCollapseRev++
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
			ui.Icon(iconFolder).Style(fontSize(15), style.TextColor(style.Palette.TextMuted))
			name()
		})
		return
	}
	key := projectKey(e, projectID)
	collapsed := live(a, func() bool { return a.projectIsCollapsed(key) })
	status := ui.NewMemoFunc(live(a, func() threadShown { return a.hiddenStatus(e, projectID) }), sameThreadShown)
	row.Children(func() {
		ui.ButtonBase().Label(title).Expanded(func() bool { return !collapsed() }).
			Style(style.Grow(1), style.MinWidth(0), style.Gap(8), style.Padding(4, 6, 4, 10), style.Radius(6), style.Align(style.Center), style.Justify(style.Start), hoverBg(pal.sidebarHover)).
			Children(func() {
				a.projectIcon(e, projectID)
				name()
				ui.Dynamic(func() { threadStatusMark(status.Get(), headerPill) })
				ui.Icon(iconChevron).Style(fontSize(11), style.TextColor(pal.subtle), style.Rotate(func() float32 { return chevronRotation(collapsed()) }))
			}).
			OnClick(a.do(func() { a.toggleProject(key) }))
		id := itemID("new", e.ID(), projectID)
		ui.ButtonBase().Label("New thread").Tooltip(func() string { return "New thread in " + title() }).
			Style(style.Padding(5), style.Margin(0, 4, 0, 0), style.Radius(6), lit(live(a, func() bool { return a.selected == id }), pal.sidebarPick, pal.sidebarHover)).
			Children(func() { ui.Icon(iconNewThread).Style(fontSize(14), style.TextColor(style.Palette.TextMuted)) }).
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
	from         string // the project of a row in the Pinned section or a filtered list
	picked       bool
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
		out.picked = a.isPicked(id)
		if prov, ok := e.config.Provider(out.ProviderInstanceID); ok {
			out.driver, out.name = prov.Driver, prov.Name()
		}
		return out
	}), sameThreadShown)
	rows := a.refs.threads
	picked := live(a, func() bool { return a.isPicked(id) })
	ui.Show(live(a, func() bool { return a.rename.id == id }), a.renameRow, func() {
		row := ui.ButtonBase().Label(func() string { return threadTitle(th.Get().ThreadSummary) }).
			// The border is always there, so that picking a row does not move the others.
			Style(threadRowRoom(), style.BorderWidth(1), style.BorderColor(style.Transparent), style.Radius(10), style.Align(style.Center), style.Justify(style.Start),
				lit(selected, pal.sidebarPick, pal.sidebarHover),
				// Outlined, so that picked rows differ from the open one.
				style.Dynamic(func() style.Attr {
					if !picked() {
						return style.Attr{}
					}
					return style.Of(style.BorderColor(style.Palette.Accent.Alpha(0.7)), style.Background(style.Palette.Accent.Alpha(0.08)), style.Hover(style.Background(style.Palette.Accent.Alpha(0.16))))
				})).
			AccessSelected(picked).
			Children(func() { ui.Dynamic(func() { a.threadRowContent(th.Get()) }) }).
			ContextMenu(func(m *ui.Menu) {
				if a.isPicked(id) {
					a.pickMenu(m)
					return
				}
				a.threadMenu(m, e, threadID)
			}).
			OnKey(func(k ui.KeyEvent) bool { return a.threadKey(id, k) }).
			OnClick(a.do(func() { a.clickThread(id) }))
		rows[id] = row
		ui.OnCleanup(func() {
			if rows[id] == row {
				delete(rows, id)
			}
		})
	})
}

func sameSlice[T comparable](x, y []T) bool {
	if len(x) != len(y) {
		return false
	}
	if len(x) == 0 || &x[0] == &y[0] {
		return true
	}
	return slices.Equal(x, y)
}

func ptrEqual(a, b *string) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

func sameThreadShown(x, y threadShown) bool {
	if x.unread != y.unread || x.snoozed != y.snoozed || x.driver != y.driver || x.name != y.name || x.from != y.from || x.picked != y.picked {
		return false
	}
	if x.ID != y.ID || x.ProjectID != y.ProjectID || x.Title != y.Title || x.Status != y.Status ||
		x.UpdatedAt != y.UpdatedAt || x.ProviderInstanceID != y.ProviderInstanceID || x.ChildNeedsUser != y.ChildNeedsUser {
		return false
	}
	if !ptrEqual(x.ActiveRunID, y.ActiveRunID) || !ptrEqual(x.PinnedAt, y.PinnedAt) || !ptrEqual(x.ArchivedAt, y.ArchivedAt) ||
		!ptrEqual(x.SettledAt, y.SettledAt) || !ptrEqual(x.SettledOverride, y.SettledOverride) || !ptrEqual(x.Branch, y.Branch) {
		return false
	}
	if (x.PendingRuntimeRequest != nil) != (y.PendingRuntimeRequest != nil) ||
		(x.PendingRuntimeRequest != nil && *x.PendingRuntimeRequest != *y.PendingRuntimeRequest) {
		return false
	}
	xpr, xok := x.LinkedPullRequest()
	ypr, yok := y.LinkedPullRequest()
	return xok == yok && (!xok || (xpr.Number == ypr.Number && xpr.State() == ypr.State()))
}

func threadTitle(th state.ThreadSummary) string {
	if th.Title == "" {
		return "Untitled"
	}
	return th.Title
}

// threadRowRoom is the padding of a thread's row and the room beside its icon.
func threadRowRoom() style.Attr {
	return style.Dynamic(func() style.Attr {
		m := threadMetrics(threadSize.Get())
		return style.Of(style.Padding(m.padY, m.padX), style.Gap(m.gap))
	})
}

func (a *App) threadRowContent(th threadShown) {
	m := threadMetrics(threadSize.Get())
	// Provider glyph as a leading avatar, like the agent badge in T3.
	slot := ui.Row().Style(style.Width(scaled(m.slot)), style.NoShrink(true), style.Justify(style.Center), style.Align(style.Center))
	if m.tiled {
		slot.Style(style.Height(scaled(m.slot)), style.Radius(8), style.Background(tileColor(th)))
	}
	slot.Children(func() {
		if th.picked {
			ui.Icon(iconCheck).Style(fontSize(m.icon), style.TextColor(style.Palette.Accent))
		} else if th.name != "" {
			providerIcon(th.driver, th.name, m.icon)
		} else {
			ui.Icon(iconMessageCircle).Style(fontSize(m.icon*0.85), style.TextColor(style.Palette.TextMuted))
		}
	})
	ui.Column().Style(style.Gap(m.line), style.Grow(1), style.MinWidth(0)).Children(func() {
		ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
			text := ui.Text(threadTitle(th.ThreadSummary)).Style(fontSize(m.title), style.SingleLine(true), style.Grow(1), style.MinWidth(0))
			switch {
			case th.unread:
				text.Style(style.FontWeight(600))
			case th.IsSettled() || th.IsArchived():
				text.Style(style.TextColor(style.Palette.TextMuted))
			}
			if th.IsPinned() && th.from == "" {
				ui.Icon(iconPin).Style(fontSize(m.pill), style.TextColor(style.Palette.TextMuted)).Label("Pinned")
			}
			if th.statusWord() == "" || th.statusOnTitle() {
				threadStatusMark(th, m.pill)
			}
		})
		a.threadMeta(th, m)
	})
}

// tileColor grounds a row's icon in its provider's own color, neutral for an
// icon without one.
func tileColor(th threadShown) style.Color {
	switch {
	case th.picked:
		return style.Palette.Accent.Alpha(0.18)
	case th.driver == "claudeAgent":
		return claudeOrange.Alpha(0.18)
	}
	return style.Palette.Text.Alpha(0.08)
}

// statusWord names the run state of a row, "" when it has none to say.
func (th threadShown) statusWord() string {
	switch {
	case th.NeedsUser():
		return "needs you"
	case th.ActiveRunID != nil:
		return "running"
	case th.IsArchived():
		return "archived"
	case th.snoozed:
		return "snoozed"
	}
	return ""
}

// statusOnTitle reports a row whose last line a branch and a pull request fill.
// Else the pill stands there, leaving the title its room.
func (th threadShown) statusOnTitle() bool {
	_, hasPR := th.LinkedPullRequest()
	return th.from == "" && hasPR && th.Branch != nil && *th.Branch != ""
}

// threadStatusMark is the run state shown on a row: a pill for live or waiting
// work, or an unread dot.
func threadStatusMark(th threadShown, size float32) {
	switch word := th.statusWord(); {
	case word == "needs you":
		statusPill(word, style.Palette.Warning, size)
	case word == "running":
		statusPill(word, style.Palette.Accent, size)
	case word != "":
		statusPill(word, style.Palette.TextMuted, size)
	case th.unread:
		dot := scaled(7 * size / headerPill)
		ui.Box().Style(style.Width(dot), style.Height(dot), style.Radius(999), style.Background(style.Palette.Accent), style.NoShrink(true)).Label("Unread")
	}
}

// threadMeta is what stands below a thread's title: the branch, its pull
// request, and when the thread last changed. A row outside its project says that first.
func (a *App) threadMeta(th threadShown, m rowMetrics) {
	branch := ""
	if th.Branch != nil {
		branch = *th.Branch
	}
	pr, hasPR := th.LinkedPullRequest()
	// end is what closes the last line: the status and the age.
	end := func() {
		if th.statusWord() != "" && !th.statusOnTitle() {
			threadStatusMark(th, m.pill)
		}
		ui.Text(live(a, func() string { return relTime(th.UpdatedAt) })).Style(fontSize(m.detail), style.TextColor(pal.subtle), style.NoWrap(true), style.NoShrink(true))
	}
	if th.from != "" {
		ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
			ui.Icon(iconFolder).Style(fontSize(m.detail), style.TextColor(style.Palette.TextMuted))
			ui.Text(th.from).Style(fontSize(m.detail), style.TextColor(style.Palette.TextMuted), style.SingleLine(true), style.Grow(1))
			end()
		})
	}
	if branch == "" && !hasPR && (th.from != "" || relTime(th.UpdatedAt) == "" && th.statusWord() == "") {
		return
	}
	ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
		if branch != "" {
			// With no room left the icon goes with the name.
			ui.Row().Style(style.Gap(6), style.Align(style.Center), style.MinWidth(0), style.Shrink(1), style.Overflow(style.Clip)).Children(func() {
				ui.Icon(iconGitBranch).Style(fontSize(m.detail), style.TextColor(style.Palette.TextMuted), style.NoShrink(true))
				ui.Text(branch).Style(fontSize(m.detail), style.TextColor(style.Palette.TextMuted), style.SingleLine(true), style.MinWidth(0), style.Shrink(1), style.MaxWidth(scaled(11.6*m.detail)))
			})
		}
		if hasPR {
			color := prStateColor(pr.State())
			ui.Icon(iconGitPullRequest).Style(fontSize(m.detail), style.TextColor(color))
			ui.Textf("#%d", pr.Number).Style(fontSize(m.detail), style.TextColor(color), style.NoWrap(true), style.NoShrink(true))
		}
		ui.Spacer()
		if th.from == "" {
			end()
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

// headerPill is the size of a status on a heading, which thread size leaves be.
const headerPill = 11

// statusPill is a word on a tint of its color.
func statusPill(text string, color style.Color, size float32) {
	ui.Text(text).Style(fontSize(size), style.FontWeight(500), style.NoWrap(true), style.NoShrink(true), style.PaddingX(scaled(7*size/headerPill)), style.Radius(999),
		style.Dynamic(func() style.Attr {
			fg, bg := pillColors(ui.Current().Theme(), color)
			return style.Of(style.TextColor(fg), style.Background(bg))
		}))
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
