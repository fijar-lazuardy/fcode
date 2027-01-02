package app

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf16"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/command"

	"github.com/fijar-lazuardy/lokal/desktop/internal/session"
	"github.com/fijar-lazuardy/lokal/desktop/internal/state"
)

// A thread group is what its threads say: the server keeps it on each of them,
// so it is made by adding a thread and gone with the last one.

// groupNameLimit is what the server takes, in UTF-16 units.
const groupNameLimit = 80

// groupColors are the colors to pick from, in the contract's order. A new group
// takes the first of newGroupColors that no other has.
var groupColors = []string{"gray", "red", "orange", "amber", "yellow", "lime", "green", "emerald", "teal",
	"cyan", "sky", "blue", "indigo", "violet", "purple", "fuchsia", "pink", "rose"}

var newGroupColors = []string{"blue", "green", "violet", "orange", "pink", "teal", "red", "amber", "cyan", "indigo"}

func groupColor(name string) s.Color {
	if c, ok := projectColors[name]; ok {
		return c
	}
	return s.Palette.TextMuted
}

func threadGroupKey(e *Env, projectID, groupID string) string {
	return projectKey(e, projectID) + "|" + groupID
}

// takeGrouped moves the threads that stand in a group out of threads. A snoozed
// one stays where it is, as a pinned, settled or archived one never gets here.
func takeGrouped(threads []*state.ThreadSummary, groups map[string][]*state.ThreadSummary, now time.Time) []*state.ThreadSummary {
	rest := threads[:0:0]
	for _, th := range threads {
		if th.Group == nil || th.IsSnoozed(now) {
			rest = append(rest, th)
		} else {
			groups[th.Group.ID] = append(groups[th.Group.ID], th)
		}
	}
	return rest
}

// sortedGroups puts groups in the order of their names, which activity does not
// move, and each one's threads by newest. The first names its group.
func sortedGroups(groups map[string][]*state.ThreadSummary) [][]*state.ThreadSummary {
	out := make([][]*state.ThreadSummary, 0, len(groups))
	for _, list := range groups {
		slices.SortStableFunc(list, byNewest)
		out = append(out, list)
	}
	slices.SortFunc(out, func(x, y []*state.ThreadSummary) int {
		a, b := x[0].Group, y[0].Group
		return cmp.Or(strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)), strings.Compare(a.ID, b.ID))
	})
	return out
}

// mostUrgent is what a group's heading says of its threads. Called with every
// env locked.
func (a *App) mostUrgent(e *Env, threads []*state.ThreadSummary) threadShown {
	var out threadShown
	for _, th := range threads {
		out.addHidden(*th, th.IsUnread() && a.openRow != itemID("thread", e.ID(), th.ID))
	}
	return out
}

func (a *App) threadGroupHeader(r sideRow) {
	closed := live(a, func() bool { return slices.Contains(a.prefs.Sidebar.ClosedGroups, r.group) })
	count := live(a, func() string { return strconv.Itoa(a.sidebarData().groups[r.group].count) })
	status := ui.NewMemoFunc(live(a, func() threadShown { return a.sidebarData().groups[r.group].urgent }), sameThreadShown)
	row := headingRow("Group " + r.label).Expanded(func() bool { return !closed() }).
		Children(func() {
			ui.Icon(iconChevron).Style(iconSize(12), s.TextColor(s.Palette.TextMuted), s.Rotate(func() float32 { return chevronRotation(closed()) }))
			ui.Icon(iconFolder).Style(iconSize(16), s.TextColor(groupColor(r.color)))
			ui.Text(r.label).Style(textSmall, s.FontWeight(600), s.TextColor(groupColor(r.color)), s.SingleLine(true), s.MinWidth(0), s.Shrink(1))
			ui.Text(count).Style(textSmall, s.TextColor(pal.textFaint), s.NoShrink(true))
			ui.Spacer()
			ui.Dynamic(func() {
				th := status.Get()
				st := sidebarStatus(statusOf(th.ThreadSummary, th.unread, time.Now()))
				if st.word != "" {
					statusMark(st, never, textSmall, 1)
				}
			})
		}).
		OnClick(a.do(func() { a.toggleThreadGroup(r.group) }))
	contextMenu(row, func(m *menu) { a.groupHeadingMenu(m, r.env, r.groupID) })
}

func (a *App) toggleThreadGroup(key string) {
	p := &a.prefs.Sidebar
	if slices.Contains(p.ClosedGroups, key) {
		p.ClosedGroups = dropKeys(p.ClosedGroups, []string{key})
	} else {
		p.ClosedGroups = append(slices.Clone(p.ClosedGroups), key)
	}
	a.saveSidebar()
}

// groupMembers are the threads of a group on a server but for archived ones,
// which the server does not send unasked. Called with e locked.
func (e *Env) groupMembers(groupID string) []state.ThreadSummary {
	var out []state.ThreadSummary
	for _, t := range e.shell.Threads {
		if t.Group != nil && t.Group.ID == groupID {
			out = append(out, t)
		}
	}
	return out
}

// projectGroups are the groups that any thread of the given projects is in, by
// name. Called with e locked.
func (e *Env) projectGroups(projects []string) []state.ThreadGroup {
	var out []state.ThreadGroup
	for _, t := range e.shell.Threads {
		if t.Group == nil || !slices.Contains(projects, t.ProjectID) ||
			slices.ContainsFunc(out, func(g state.ThreadGroup) bool { return g.ID == t.Group.ID }) {
			continue
		}
		g, _ := e.groupNamed(t.Group.ID)
		out = append(out, g)
	}
	slices.SortFunc(out, func(x, y state.ThreadGroup) int {
		return cmp.Or(strings.Compare(strings.ToLower(x.Name), strings.ToLower(y.Name)), strings.Compare(x.ID, y.ID))
	})
	return out
}

// groupTargets are the threads of the sidebar items that can be put in a
// group, which takes one server that keeps groups.
type groupTargets struct {
	env     *Env
	threads []state.ThreadSummary
	groups  []state.ThreadGroup // of their projects
}

func (a *App) groupable(ids []string) (groupTargets, bool) {
	var out groupTargets
	var projects []string
	for _, id := range ids {
		e, th := a.threadAt(id)
		if e == nil || out.env != nil && e != out.env {
			return groupTargets{}, false
		}
		out.env = e
		out.threads = append(out.threads, th)
		projects = append(projects, th.ProjectID)
	}
	if out.env == nil {
		return groupTargets{}, false
	}
	e := out.env
	e.lock()
	defer e.unlock()
	out.groups = e.projectGroups(projects)
	return out, e.config.ThreadGroups
}

// findGroup opens the command box on the groups the threads of ids can go in.
func (a *App) findGroup(ids []string) {
	if len(ids) == 1 && !a.isPicked(ids[0]) {
		a.groupFind = ids // the command box offers the open thread's otherwise
	}
	a.commands.Query.Set("group")
	a.commands.Open.Set(true)
}

// pickedIDs are the selected rows, top to bottom.
func (a *App) pickedIDs() []string {
	return slices.DeleteFunc(a.threadOrder(), func(id string) bool { return !a.isPicked(id) })
}

// groupSubmenu adds the "Group" submenu for the threads of ids, and says
// whether there is one. A submenu has no search, so past the first groups the
// command box finds the rest.
func (a *App) groupSubmenu(m *menu, ids []string) bool {
	t, ok := a.groupable(ids)
	if !ok {
		return false
	}
	m.submenu(iconFolder, "Group", func(m *menu) {
		m.item(iconFolderAdd, "New group…").onClick(a.do(func() { a.openNewGroup(ids) }))
		m.separator()
		for _, g := range t.groups[:min(len(t.groups), choicesBare)] {
			in := !slices.ContainsFunc(t.threads, func(th state.ThreadSummary) bool { return th.Group == nil || th.Group.ID != g.ID })
			m.item(nil, g.Name).chosen(in).onClick(a.do(func() { a.joinGroup(ids, &g) }))
		}
		if len(t.groups) > choicesBare {
			m.item(iconSearch, "Find group…").onClick(a.do(func() { a.findGroup(ids) }))
		}
		if slices.ContainsFunc(t.threads, func(th state.ThreadSummary) bool { return th.Group != nil }) {
			m.separator()
			m.item(iconX, "Remove from group").onClick(a.do(func() { a.joinGroup(ids, nil) }))
		}
	})
	return true
}

func (a *App) paletteGroups(ids []string, of string, add func(id, title, detail, keywords string, run func()) *command.Item) {
	t, ok := a.groupable(ids)
	if !ok {
		return
	}
	const words = "group folder organize"
	add("group|new|"+of, "New group for "+of+"…", "", words, func() { a.openNewGroup(ids) })
	for _, g := range t.groups {
		if slices.ContainsFunc(t.threads, func(th state.ThreadSummary) bool { return th.Group == nil || th.Group.ID != g.ID }) {
			add("group|"+of+"|"+g.ID, "Move "+of+" to group: "+g.Name, "", words, func() { a.joinGroup(ids, &g) })
		}
	}
	if slices.ContainsFunc(t.threads, func(th state.ThreadSummary) bool { return th.Group != nil }) {
		add("group|remove|"+of, "Remove "+of+" from group", "", words, func() { a.joinGroup(ids, nil) })
	}
}

// joinGroup puts the threads of ids in a group, or takes them out of theirs.
func (a *App) joinGroup(ids []string, group *state.ThreadGroup) {
	t, ok := a.groupable(ids)
	if !ok {
		return
	}
	var threads []lotThread
	for _, th := range t.threads {
		same := th.Group == nil && group == nil || th.Group != nil && group != nil && th.Group.ID == group.ID
		if !same {
			threads = append(threads, lotThread{t.env, th})
		}
	}
	what := "grouped"
	if group == nil {
		what = "removed from the group"
	}
	a.clearPicks()
	a.setGroups(threads, what, func(state.ThreadSummary) *state.ThreadGroup { return group })
}

// setGroups writes each thread's group, going on past the ones the server
// refuses, such as one that changed group meanwhile, and then says how many
// those were.
func (a *App) setGroups(threads []lotThread, what string, group func(state.ThreadSummary) *state.ThreadGroup) {
	a.sidebarErr = ""
	if len(threads) == 0 {
		return
	}
	a.eachOf(threads, func(i int, done func(error)) {
		th := threads[i]
		cmd := map[string]any{"type": "thread.group.set", "commandId": session.NewID(), "threadId": th.ID,
			"group": group(th.ThreadSummary), "expectedGroup": th.Group}
		later(a, func(ctx context.Context) (json.RawMessage, error) {
			return th.env.backend.Dispatch(ctx, cmd)
		}, func(_ json.RawMessage, err error) { done(err) })
	}, func(_ []lotThread, failed []lotFailure) {
		if len(failed) == 0 {
			return
		}
		a.sidebarErr = fmt.Sprintf("%d of %s not %s.\n", len(failed), count(len(threads), "thread"), what) +
			lotFailureText("Not "+what, failed)
	})
}

// writeGroup gives every thread of a group the same new one, or none.
func (a *App) writeGroup(e *Env, groupID, what string, group *state.ThreadGroup) {
	a.sidebarErr = ""
	later(a, func(ctx context.Context) (archived []state.ThreadSummary, err error) {
		raw, err := e.backend.Call(ctx, "orchestration.getArchivedShellSnapshot", map[string]any{})
		if err != nil {
			return nil, err
		}
		var res struct {
			Threads []state.ThreadSummary `json:"threads"`
		}
		err = json.Unmarshal(raw, &res)
		return res.Threads, err
	}, func(archived []state.ThreadSummary, err error) {
		if err != nil {
			a.sidebarErr = "Group not " + what + ": " + friendly(err)
			return
		}
		e.lock()
		members := e.groupMembers(groupID)
		e.unlock()
		for _, th := range archived {
			if th.Group != nil && th.Group.ID == groupID && !slices.ContainsFunc(members, func(m state.ThreadSummary) bool { return m.ID == th.ID }) {
				members = append(members, th)
			}
		}
		threads := make([]lotThread, len(members))
		for i, th := range members {
			threads[i] = lotThread{e, th}
		}
		a.setGroups(threads, what, func(state.ThreadSummary) *state.ThreadGroup { return group })
	})
}

// groupNamed is the group as its heading names it, after its most recent thread.
func (e *Env) groupNamed(groupID string) (state.ThreadGroup, bool) {
	members := e.groupMembers(groupID)
	if len(members) == 0 {
		return state.ThreadGroup{}, false
	}
	newest := slices.MaxFunc(members, func(x, y state.ThreadSummary) int { return strings.Compare(x.UpdatedAt, y.UpdatedAt) })
	return *newest.Group, true
}

func (a *App) groupHeadingMenu(m *menu, e *Env, groupID string) {
	e.lock()
	g, ok := e.groupNamed(groupID)
	writable := e.config.ThreadGroups
	e.unlock()
	if !ok || !writable {
		return
	}
	m.item(iconPencil, "Rename group…").onClick(a.do(func() { a.openRenameGroup(e, g, false) }))
	// The eighteen colours are swatches in the dialog, too many for a menu.
	m.item(iconPalette, "Color…").onClick(a.do(func() { a.openRenameGroup(e, g, true) }))
	m.separator()
	m.item(iconX, "Ungroup all").onClick(a.do(func() { a.writeGroup(e, g.ID, "ungrouped", nil) }))
}

// groupForm asks for a group's name, of a new one or of one being renamed.
type groupForm struct {
	open *ui.Signal[bool]
	name *ui.Signal[string]
	ids  []string // of a new group's threads

	color   *ui.Signal[string] // of a group being renamed or recoloured
	recolor bool               // the dialog was opened for the colour

	env    *Env // of a group being renamed, else nil
	rename state.ThreadGroup
	err    string
}

func (a *App) openNewGroup(ids []string) {
	f := &a.grouping
	f.ids, f.env, f.err, f.recolor = slices.Clone(ids), nil, "", false
	f.name.Set("")
	f.open.Set(true)
}

func (a *App) openRenameGroup(e *Env, g state.ThreadGroup, recolor bool) {
	f := &a.grouping
	f.ids, f.env, f.rename, f.err, f.recolor = nil, e, g, "", recolor
	f.color.Set(g.Color())
	f.name.Set(g.Name)
	f.open.Set(true)
}

func (a *App) submitGroup() {
	f := &a.grouping
	name := strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, f.name.Peek()))
	switch {
	case name == "":
		f.err = "Enter a name."
		return
	case len(utf16.Encode([]rune(name))) > groupNameLimit:
		f.err = "Use a name of at most " + strconv.Itoa(groupNameLimit) + " characters."
		return
	}
	f.open.Set(false)
	if f.env != nil {
		next, what := f.rename, ""
		if color := f.color.Peek(); color != f.rename.Color() {
			next.Icon, what = state.ColoredGroupIcon(color), "recolored"
		}
		if name != f.rename.Name {
			next.Name, what = name, "renamed"
		}
		if what != "" {
			a.writeGroup(f.env, next.ID, what, &next)
		}
		return
	}
	t, ok := a.groupable(f.ids)
	if !ok {
		return
	}
	t.env.lock()
	var used []string
	for _, th := range t.env.shell.Threads {
		if th.Group != nil {
			used = append(used, th.Group.Color())
		}
	}
	t.env.unlock()
	color := newGroupColors[0]
	if i := slices.IndexFunc(newGroupColors, func(c string) bool { return !slices.Contains(used, c) }); i >= 0 {
		color = newGroupColors[i]
	}
	a.joinGroup(f.ids, &state.ThreadGroup{ID: session.NewID(), Name: name, Icon: state.ColoredGroupIcon(color)})
}

func (a *App) groupDialog() {
	f := &a.grouping
	title := func() string {
		if f.env != nil && f.recolor {
			return "Group color"
		}
		if f.env != nil {
			return "Rename group"
		}
		return "New group"
	}
	dialog(f.open, title, func() {
		ui.Column().Style(s.Gap(4)).Children(func() {
			name := textField(f.name).OnSubmit(a.do(a.submitGroup)).Label("Group name").Placeholder("Name").AutoFocus()
			fieldProblem(name, live(a, func() string { return f.err }))
		})
		ui.Show(live(a, func() bool { return f.env != nil }), func() { a.colorSwatches(groupColors, f.color, never) })
	}, func() {
		quietButton("Cancel").OnClick(func() { f.open.Set(false) })
		mainButton(live(a, func() string {
			if f.env != nil && f.recolor {
				return "Save"
			}
			if f.env != nil {
				return "Rename"
			}
			return "Create"
		})).OnClick(a.do(a.submitGroup))
	})
}
