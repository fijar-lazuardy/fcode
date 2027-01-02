package app

import (
	"cmp"
	"slices"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/lokal/desktop/internal/state"
)

// sidebarPrefs is how the user arranged the projects. It is kept on this
// device: no server stores an order of projects, as they can be on several.
type sidebarPrefs struct {
	Collapsed []string `json:"collapsed,omitempty"` // projects, by sideProject.key
	Sort      string   `json:"sort,omitempty"`      // empty is by name
	Order     []string `json:"order,omitempty"`     // of byHand, by sideProject.key
	// ClosedGroups are the thread groups folded away, by threadGroupKey.
	ClosedGroups []string `json:"closedGroups,omitempty"`
	// Headings stores user overrides for Working/Settled fold state, by group key.
	Headings map[string]bool `json:"headings,omitempty"`
}

const (
	byName     = ""
	byActivity = "activity"
	byHand     = "manual"
)

var projectSorts = []struct{ id, label string }{
	{byName, "Name"}, {byActivity, "Latest activity"}, {byHand, "Manual order"},
}

// previewThreads is how many threads of a list show before "Show more".
const previewThreads = 6

type sideProject struct {
	env *Env
	state.Project
}

func (p sideProject) key() string { return projectKey(p.env, p.ID) }

func projectKey(e *Env, id string) string { return e.ID() + "|" + id }

// projects lists the projects of all servers in the user's order. Called with
// every env locked.
func (a *App) projects() []sideProject {
	var out []sideProject
	for _, e := range a.envs {
		for _, p := range e.shell.Projects {
			out = append(out, sideProject{e, p})
		}
	}
	name := func(x, y sideProject) int {
		return strings.Compare(strings.ToLower(x.Title), strings.ToLower(y.Title))
	}
	slices.SortStableFunc(out, name)
	switch a.prefs.Sidebar.Sort {
	case byActivity:
		at := map[string]string{}
		for _, p := range out {
			at[p.key()] = p.UpdatedAt // counts only without threads
		}
		for _, e := range a.envs {
			latest := map[string]string{}
			for _, t := range e.shell.Threads {
				if t.IsListed() && !t.IsArchived() {
					latest[t.ProjectID] = max(latest[t.ProjectID], t.UserActiveAt())
				}
			}
			for id, when := range latest {
				at[projectKey(e, id)] = when
			}
		}
		// ISO timestamps sort as strings.
		slices.SortStableFunc(out, func(x, y sideProject) int { return strings.Compare(at[y.key()], at[x.key()]) })
	case byHand:
		place := map[string]int{}
		for i, key := range a.prefs.Sidebar.Order {
			place[key] = i - len(a.prefs.Sidebar.Order) // projects not in it come last
		}
		slices.SortStableFunc(out, func(x, y sideProject) int { return cmp.Compare(place[x.key()], place[y.key()]) })
	}
	return out
}

// projectKeys is the order projects show in, by key.
func (a *App) projectKeys() []string {
	return live(a, func() []string {
		var out []string
		for _, p := range a.projects() {
			out = append(out, p.key())
		}
		return out
	})()
}

func (a *App) sortProjects(by string) {
	if by == byHand {
		a.prefs.Sidebar.Order = a.handOrder(a.projectKeys())
	}
	a.prefs.Sidebar.Sort = by
	a.saveSidebar()
}

// handOrder is the manual order with every project shown in it. It keeps those
// of a server that has not connected yet.
func (a *App) handOrder(shown []string) []string {
	order := a.prefs.Sidebar.Order
	return slices.Concat(order, dropKeys(shown, order))
}

// moveProject moves a project one place up (-1) or down (1). From another
// order, what shows becomes the manual one.
func (a *App) moveProject(key string, by int) {
	shown := a.projectKeys()
	i := slices.Index(shown, key)
	if i < 0 || i+by < 0 || i+by >= len(shown) {
		return
	}
	neighbor := shown[i+by]
	p := &a.prefs.Sidebar
	if p.Sort != byHand {
		p.Order, p.Sort = slices.Concat(shown, dropKeys(p.Order, shown)), byHand
	}
	order := dropKeys(a.handOrder(shown), []string{key})
	at := slices.Index(order, neighbor)
	if by > 0 {
		at++
	}
	p.Order = slices.Insert(order, at, key)
	a.saveSidebar()
}

// dropKeys returns a without what is in b.
func dropKeys(a, b []string) []string {
	return slices.DeleteFunc(slices.Clone(a), func(s string) bool { return slices.Contains(b, s) })
}

func (a *App) saveSidebar() {
	a.savePrefs("This change")
	a.sidebarErr = a.settings.err
}

func (a *App) projectIsCollapsed(key string) bool {
	return slices.Contains(a.prefs.Sidebar.Collapsed, key)
}

func (a *App) toggleProject(key string) {
	p := &a.prefs.Sidebar
	if a.projectIsCollapsed(key) {
		p.Collapsed = dropKeys(p.Collapsed, []string{key})
	} else {
		p.Collapsed = append(p.Collapsed, key)
	}
	a.saveSidebar()
}

// staysShown reports a thread that shows even where its list is folded away:
// the open one, one being renamed, and those selected.
func (a *App) staysShown(e *Env, th state.ThreadSummary) bool {
	id := itemID("thread", e.ID(), th.ID)
	return id == a.openRow || id == a.rename.id || a.isPicked(id)
}

// hiddenStatus says on a collapsed project what its hidden threads would. It
// is the zero value when that is nothing. Called with every env locked.
func (a *App) hiddenStatus(e *Env, projectID string) threadShown {
	return a.sidebarData().hidden[projectKey(e, projectID)]
}

// showMore is the row under the first threads of a list that shows or hides
// the rest.
func (a *App) showMore(key string) {
	label := live(a, func() string {
		if a.groupIsCollapsed(key, true) {
			return "Show more"
		}
		return "Show less"
	})
	listRow(label).
		Style(style.Padding(4, rowPad, 4, indent(rowPad, rowIcon, rowGap))).
		Children(func() { ui.Text(label).Style(textSmall, style.TextColor(style.Palette.TextMuted)) }).
		OnClick(a.do(func() { a.toggleGroup(key, true) }))
}

// projectOrderMenu fills the part of a project's menu that arranges projects.
func (a *App) projectOrderMenu(m *menu, key string) {
	shown := a.projectKeys()
	m.item(iconArrowUp, "Move up").disabled(len(shown) == 0 || shown[0] == key).onClick(a.do(func() { a.moveProject(key, -1) }))
	m.item(iconArrowDown, "Move down").disabled(len(shown) == 0 || shown[len(shown)-1] == key).onClick(a.do(func() { a.moveProject(key, 1) }))
	m.submenu(iconListTodo, "Sort projects by", func(m *menu) {
		for _, by := range projectSorts {
			m.item(nil, by.label).chosen(a.prefs.Sidebar.Sort == by.id).onClick(a.do(func() { a.sortProjects(by.id) }))
		}
	})
}
