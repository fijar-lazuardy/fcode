package app

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/command"

	"github.com/fijar-lazuardy/lokal/desktop/internal/session"
	"github.com/fijar-lazuardy/lokal/desktop/internal/state"
)

// recentThreads is how many threads lead the palette before anything is typed.
const recentThreads = 6

// paletteEntry is a row of the command palette and what choosing it does.
type paletteEntry struct {
	command.Item
	icon    *ui.SVG
	group   string // "commands", "recent", or "" ("more")
	snippet string // line 2 for message matches
	right   string // right-aligned muted label (project, age, etc.)
	isMsg   bool
	run     func()
}

func newCommandPalette() *commandBox {
	return &commandBox{
		Open:        ui.NewSignal(false),
		Query:       ui.NewSignal(""),
		Label:       "Command palette",
		Placeholder: "Search threads, projects and commands",
		EmptyText:   "Nothing matches.",
		at:          ui.NewSignal(-1).OwnedWrite(),
	}
}

func (a *App) commandPalette() {
	a.watchMessageSearch()
	ui.Watch(a.commands.Open.Get, func(open, _ bool) {
		if !open {
			a.groupFind = nil
		}
	})
	commandDialog(a.commands, live(a, a.paletteEntries), func(id string) {
		entries := live(a, a.paletteEntries)()
		if i := slices.IndexFunc(entries, func(e paletteEntry) bool { return e.ID == id }); i >= 0 {
			a.do(entries[i].run)()
		}
	})
}

type paletteCache struct {
	valid    bool
	envs     []envShellKey
	selected string
	threads  []paletteEntry
	projects []paletteEntry
	settings []paletteEntry
}

func (a *App) paletteData() *paletteCache {
	c := &a.paletteCache
	if c.valid && c.selected == a.selected && len(c.envs) == len(a.envs) {
		match := true
		for i, e := range a.envs {
			if c.envs[i] != (envShellKey{env: e, shellRev: e.shell.Rev, projects: len(e.shell.Projects)}) {
				match = false
				break
			}
		}
		if match {
			return c
		}
	}
	envs := make([]envShellKey, len(a.envs))
	for i, e := range a.envs {
		envs[i] = envShellKey{env: e, shellRev: e.shell.Rev, projects: len(e.shell.Projects)}
	}
	threads, projects := a.buildPaletteThreads()
	*c = paletteCache{
		valid:    true,
		envs:     envs,
		selected: a.selected,
		threads:  threads,
		projects: projects,
		settings: a.buildPaletteProjectSettings(),
	}
	return c
}

// paletteEntries lists the command box entries: the board's core commands,
// recent threads besides the open one, all remaining commands, a new thread per
// project, older/archived threads, project settings, and message matches.
// Called with every env locked.
func (a *App) paletteEntries() []paletteEntry {
	d := a.paletteData()
	recentN := min(recentThreads, len(d.threads))
	recent := make([]paletteEntry, recentN)
	for i := range recentN {
		recent[i] = d.threads[i]
		recent[i].group = "recent"
	}
	cmds := a.paletteCommands()
	var core, rest []paletteEntry
	for _, e := range cmds {
		if e.group == "commands" {
			core = append(core, e)
		} else {
			rest = append(rest, e)
		}
	}
	return slices.Concat(core, recent, rest, d.projects, d.threads[recentN:], d.settings, a.paletteMessages())
}

func (a *App) buildPaletteProjectSettings() []paletteEntry {
	var out []paletteEntry
	for _, e := range a.envs {
		projects := e.sortedProjects()
		for _, p := range projects {
			out = append(out, paletteEntry{
				Item: command.Item{
					ID: itemID("project", e.ID(), p.ID), Title: "Project settings: " + p.Title, Detail: a.onServer(e, p.WorkspaceRoot), Keywords: "rename edit scripts remove delete",
				},
				icon: iconFolder,
				run:  func() { a.openProjectSettings(e, p.ID) },
			})
		}
	}
	return out
}

func (a *App) paletteThreads() (threads, projects []paletteEntry) {
	d := a.paletteData()
	return d.threads, d.projects
}

func (a *App) buildPaletteThreads() (threads, projects []paletteEntry) {
	type row struct {
		e       *Env
		th      *state.ThreadSummary
		project string
	}
	var rows []row
	for _, e := range a.envs {
		list := e.sortedProjects()
		titles := map[string]string{}
		for _, p := range list {
			titles[p.ID] = p.Title
			id := itemID("new", e.ID(), p.ID)
			projects = append(projects, paletteEntry{
				Item: command.Item{
					ID: id, Title: "New thread in " + p.Title, Detail: a.onServer(e, p.WorkspaceRoot), Keywords: "project",
				},
				icon: iconFolderAdd,
				run:  func() { a.choose(id) },
			})
		}
		for i := range e.shell.Threads {
			th := &e.shell.Threads[i]
			if itemID("thread", e.ID(), th.ID) != a.selected && inPalette(*th) {
				rows = append(rows, row{e, th, titles[th.ProjectID]})
			}
		}
	}
	slices.SortStableFunc(rows, func(x, y row) int {
		if x.th.IsArchived() != y.th.IsArchived() {
			return boolOrder(y.th.IsArchived())
		}
		return strings.Compare(y.th.UpdatedAt, x.th.UpdatedAt)
	})
	for _, r := range rows {
		id := itemID("thread", r.e.ID(), r.th.ID)
		detail, keywords := []string{}, []string{r.project}
		if r.project != "" {
			detail = append(detail, r.project)
		}
		if r.th.Branch != nil && *r.th.Branch != "" {
			detail, keywords = append(detail, *r.th.Branch), append(keywords, *r.th.Branch)
		}
		if pr, ok := r.th.LinkedPullRequest(); ok {
			number := fmt.Sprintf("#%d", pr.Number)
			detail, keywords = append(detail, number), append(keywords, number)
		}
		if st := statusOf(*r.th, r.th.IsUnread(), time.Now()); st.word != "" {
			detail = append(detail, st.word)
		}
		threads = append(threads, paletteEntry{
			Item: command.Item{
				ID: id, Title: threadTitle(*r.th), Detail: a.onServer(r.e, strings.Join(detail, " · ")), Keywords: strings.Join(keywords, " "),
			},
			icon:  iconMessage,
			right: a.onServer(r.e, r.project),
			run:   func() { a.choose(id) },
		})
	}
	return threads, projects
}

// inPalette leaves out child threads, which are reached from their parent,
// except to answer them.
func inPalette(th state.ThreadSummary) bool { return th.IsListed() || th.PendingRuntimeRequest != nil }

// onServer adds the server's name to a detail when there are several.
func (a *App) onServer(e *Env, detail string) string {
	if len(a.envs) < 2 {
		return detail
	}
	if detail == "" {
		return e.Label()
	}
	return detail + " · " + e.Label()
}

func paletteIcon(id string) *ui.SVG {
	switch {
	case strings.HasPrefix(id, "settings|"), id == fmt.Sprintf("cmd|%d", CmdSettings):
		return iconSettings
	case id == "add-project":
		return iconFolderAdd
	case id == "usage":
		return iconGauge
	case strings.HasPrefix(id, "theme|"), strings.HasPrefix(id, "palette|"), strings.HasPrefix(id, "code|"):
		return iconPalette
	case strings.HasPrefix(id, "text-"), id == fmt.Sprintf("cmd|%d", CmdZoomIn), id == fmt.Sprintf("cmd|%d", CmdZoomOut), id == fmt.Sprintf("cmd|%d", CmdZoomReset):
		return iconEye
	case strings.HasPrefix(id, "sort|"), strings.HasPrefix(id, "filter"):
		return iconFilter
	case id == "archived":
		return iconArchive
	case strings.HasPrefix(id, "script|"):
		return iconPlay
	case id == "side-chat":
		return iconMessageCircle
	case id == "send-new-thread":
		return iconNewThread
	case id == "details":
		return iconInfo
	case strings.HasPrefix(id, "snooze"), id == "unsnooze":
		return iconClock
	case strings.HasPrefix(id, "group|"):
		return iconFolder
	case strings.HasPrefix(id, "picks|"):
		if icon, ok := lotIcons[strings.TrimPrefix(id, "picks|")]; ok {
			return icon
		}
		return iconCheck
	case strings.HasPrefix(id, "page|"):
		return iconEye
	case strings.HasPrefix(id, "page-stop|"):
		return iconX
	case id == fmt.Sprintf("cmd|%d", CmdNewThread):
		return iconNewThread
	case id == fmt.Sprintf("cmd|%d", CmdFind), id == fmt.Sprintf("cmd|%d", CmdSearchFiles):
		return iconSearch
	case id == fmt.Sprintf("cmd|%d", CmdFindFile):
		return iconFile
	case id == fmt.Sprintf("cmd|%d", CmdToggleChangesPanel):
		return iconPanelRight
	case id == fmt.Sprintf("cmd|%d", CmdToggleSidebar):
		return iconPanelLeft
	case id == fmt.Sprintf("cmd|%d", CmdCopyReference):
		return iconCopy
	case id == fmt.Sprintf("cmd|%d", CmdStop):
		return iconStop
	case id == fmt.Sprintf("cmd|%d", CmdStash):
		return iconArchive
	case id == fmt.Sprintf("cmd|%d", CmdBack):
		return iconArrowLeft
	case id == fmt.Sprintf("cmd|%d", CmdForward):
		return iconArrowRight
	case id == fmt.Sprintf("cmd|%d", CmdNextWaiting):
		return iconBell
	case id == fmt.Sprintf("cmd|%d", CmdRenameThread):
		return iconPencil
	case id == fmt.Sprintf("cmd|%d", CmdPinThread):
		return iconPin
	case id == fmt.Sprintf("cmd|%d", CmdArchiveThread):
		return iconArchive
	case id == fmt.Sprintf("cmd|%d", CmdSelectThreads):
		return iconCheck
	}
	return iconChevron
}

func (a *App) canSendDraft(e *Env) (key string, ok bool) {
	key = a.draftKey(e)
	ready := e.conn.Kind == session.Ready
	sending := a.isSending(key)
	draft := a.draft(key).Peek()
	typed := strings.TrimSpace(draft) != ""
	quoted := len(a.quotes[key]) > 0
	commented := hasWritten(a.comments[key])
	attached := len(a.attachments[key]) > 0
	over := a.overLimit(key, draft)
	return key, ready && !sending && (typed || quoted || commented || attached) && over == ""
}

func (a *App) sendAwayFrom(e *Env) {
	e.lock()
	key, ok := a.canSendDraft(e)
	if !ok {
		e.unlock()
		return
	}
	th := a.loaded(e)
	active := th != nil && th.ActiveRun() != nil
	text := strings.TrimSpace(a.draft(key).Peek())
	a.draft(key).Set("")
	e.unlock()
	a.send(e, text, active, true)
}

func (a *App) paletteCommands() []paletteEntry {
	var out []paletteEntry
	add := func(id, title, detail, keywords string, run func()) *command.Item {
		out = append(out, paletteEntry{
			Item: command.Item{ID: id, Title: title, Detail: detail, Keywords: keywords},
			icon: paletteIcon(id),
			run:  run,
		})
		return &out[len(out)-1].Item
	}
	cmd := func(c Command, title, keywords string) *command.Item {
		item := add(fmt.Sprintf("cmd|%d", c), title, "", keywords, func() { a.run(c) })
		a.showKeys(item, a.keys[c])
		return item
	}
	coreID := map[string]bool{
		fmt.Sprintf("cmd|%d", CmdNewThread):          true,
		fmt.Sprintf("cmd|%d", CmdFind):               true,
		fmt.Sprintf("cmd|%d", CmdFindFile):           true,
		fmt.Sprintf("cmd|%d", CmdSearchFiles):        true,
		fmt.Sprintf("cmd|%d", CmdToggleChangesPanel): true,
		"details":                               true,
		fmt.Sprintf("cmd|%d", CmdCopyReference): true,
	}

	a.palettePicks(add)
	if a.groupFind != nil {
		a.paletteGroups(a.groupFind, "this thread", add)
	}
	cmd(CmdNewThread, "New thread", "create chat")
	if ids := a.waiting(); len(dropKeys(ids, []string{a.openRow})) > 0 {
		cmd(CmdNextWaiting, "Next thread that needs you", "attention waiting approval question")
	}
	if a.page == pageThread {
		if e := a.env(a.envID); e != nil {
			if th, ok := e.summary(a.threadID); ok {
				a.paletteThreadCommands(e, th, cmd, add)
			}
		}
	}
	a.paletteDevPages(add)
	if _, ok := a.composing(); ok {
		cmd(CmdStash, "Stash message", "draft save aside")
	}
	if a.historyStep(-1) >= 0 {
		cmd(CmdBack, "Back", "previous history")
	}
	if a.historyStep(1) >= 0 {
		cmd(CmdForward, "Forward", "next history")
	}
	add("add-project", "Add project", "", "folder workspace", a.openAddProject)
	add("usage", "Usage", "", "cost tokens limits spending project thread", func() {
		if a.page != pageUsage {
			a.openUsage()
		}
	})
	cmd(CmdToggleSidebar, "Show or hide sidebar", "collapse")
	cmd(CmdSettings, "Settings", "preferences")
	for _, g := range settingsGroups {
		for _, p := range g.pages {
			keywords := "preferences"
			if p.keywords != "" {
				keywords += " " + p.keywords
			}
			add("settings|"+p.title, "Settings: "+p.title, "", keywords, func() {
				a.openSettings()
				a.showSettingsPage(p.title)
			})
		}
	}
	for _, t := range themes {
		detail := ""
		if t == a.prefs.Theme {
			detail = "In use"
		}
		add("theme|"+t, "Theme: "+strings.ToUpper(t[:1])+t[1:], detail, "appearance mode", func() { a.setTheme(t) })
	}
	for _, p := range colorPalettes {
		detail := ""
		if p.id == a.prefs.Palette {
			detail = "In use"
		}
		add("palette|"+p.id, "Palette: "+p.label, detail, "color palette theme appearance contrast", func() { a.setPalette(p.id) })
	}
	for _, p := range colorPalettes {
		detail := ""
		if p.id == a.prefs.CodePalette {
			detail = "In use"
		}
		add("code|"+p.id, "Code colors: "+p.label, detail, "syntax highlighting theme appearance", func() { a.setCodePalette(p.id) })
	}
	a.paletteZoom(cmd)
	const textWords = "font size scale"
	add("text-larger", "Larger text", "", textWords+" bigger", func() { a.setTextSize(a.textStep.Peek() + 1) })
	add("text-smaller", "Smaller text", "", textWords, func() { a.setTextSize(a.textStep.Peek() - 1) })
	add("text-default", "Default text size", "", textWords+" reset", func() { a.setTextSize(defaultSizeStep) })
	for _, by := range projectSorts {
		detail := ""
		if by.id == a.prefs.Sidebar.Sort {
			detail = "In use"
		}
		add("sort|"+by.id, "Sort projects: "+strings.ToLower(by.label), detail, "sidebar order", func() { a.sortProjects(by.id) })
	}
	a.paletteFilters(add)
	if a.page != pageSettings {
		cmd(CmdSelectThreads, "Select threads", "several multiple bulk sidebar")
	}
	if a.hasArchived() {
		title := "Show archived threads"
		if a.showArchived {
			title = "Hide archived threads"
		}
		add("archived", title, "In the sidebar", "", func() {
			a.showArchived = !a.showArchived
			a.showSidebar()
		})
	}
	for i := range out {
		if coreID[out[i].ID] {
			out[i].group = "commands"
		}
	}
	return out
}

// paletteThreadCommands adds what can be done to the open thread.
func (a *App) paletteThreadCommands(e *Env, th state.ThreadSummary, cmd func(c Command, title, keywords string) *command.Item, add func(id, title, detail, keywords string, run func()) *command.Item) {
	if entry := e.threads[th.ID]; entry != nil && entry.data.ActiveRun() != nil {
		cmd(CmdStop, "Stop the running turn", "cancel interrupt")
	}
	cmd(CmdFind, "Find in thread", "search text messages")
	cmd(CmdFindFile, "Find file", "open go to name path fuzzy")
	cmd(CmdSearchFiles, "Search in files", "find text contents code project")
	cmd(CmdToggleChangesPanel, "Show or hide changes", "diff files panel")
	add("details", "Thread details", "", "context usage limits pull requests issues related", func() { a.details.open.Set(true) })
	label, _ := threadReference(e, th)
	cmd(CmdCopyReference, label, "reference url share")
	if _, canSend := a.canSendDraft(e); canSend {
		add("send-new-thread", awayLabel(true), "", "background submit new chat", func() { a.sendAwayFrom(e) })
	}
	if a.canRun(e) {
		keys := a.scriptKeys(e)
		for _, sc := range a.scripts(e) {
			item := add("script|"+scriptTerminalID(sc), "Run "+sc.Name, sc.Command, "script command", func() { a.runScript(e, sc) })
			a.showKeys(item, keys[sc.ID])
		}
	}
	if a.canSideChat(e, th) {
		add("side-chat", "Start side chat", "Ask without adding to this thread", "btw aside question fork", func() { a.startSideChat(e, th.ID, state.Citation{}) })
	}
	if !th.IsListed() {
		return // what follows arranges the sidebar
	}
	// A title is edited in its sidebar row, which an archived thread may not have.
	if slices.ContainsFunc(a.sidebarRows(), func(r sideRow) bool { return r.key == a.selected }) {
		cmd(CmdRenameThread, "Rename thread", "title")
	}
	pin, archive := "Pin thread", "Archive thread"
	if th.IsPinned() {
		pin = "Unpin thread"
	}
	if th.IsArchived() {
		archive = "Unarchive thread"
	}
	cmd(CmdPinThread, pin, "")
	cmd(CmdArchiveThread, archive, "")
	if a.groupFind == nil {
		a.paletteGroups([]string{itemID("thread", e.ID(), th.ID)}, "this thread", add)
	}
	if th.IsSnoozed(time.Now()) {
		add("unsnooze", "Unsnooze thread", "", "wake", func() {
			a.threadAction(e, "thread.unsnooze", th.ID, map[string]any{"reason": "user"})
		})
		return
	}
	for _, c := range e.config.SnoozeChoices(time.Now()) {
		add("snooze|"+c.Preset.Kind+c.Preset.Day+c.Preset.Time+strconv.Itoa(c.Preset.Minutes), "Snooze: "+c.Label, c.When, "later hide", func() { a.snoozeAs(e, th.ID, c) })
	}
	add("snooze", "Snooze: pick a time…", "", "later hide until", func() { a.openSnooze(itemID("thread", e.ID(), th.ID)) })
}
