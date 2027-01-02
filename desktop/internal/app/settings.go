package app

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/syntax"

	"github.com/fijar-lazuardy/lokal/desktop/internal/session"
	"github.com/fijar-lazuardy/lokal/desktop/internal/state"
)

var themes = []string{"system", "light", "dark"}

const prefsVersion = 1

type prefs struct {
	Version int    `json:"version"`
	Theme   string `json:"theme"`
	Palette string `json:"palette,omitempty"`
	// CodePalette is the id of the palette of colorPalettes that colors code.
	CodePalette string `json:"codePalette,omitempty"`

	// Muted lists the events that do not notify, rather than those that do,
	// so that a file without it keeps them all on.
	Muted []noticeKind `json:"mutedNotifications,omitempty"`

	// SideChats are the item ids of side chats opened here that may still be
	// unused, so that the next start deletes those a quit left behind.
	SideChats []string `json:"openedSideChats,omitempty"`
	Zoom      int      `json:"zoom,omitempty"`  // percent
	Clock     string   `json:"clock,omitempty"` // one of clocks
	// TextSize and ThreadSize are ids of textSizes and threadSizes.
	TextSize   string `json:"textSize,omitempty"`
	ThreadSize string `json:"threadSize,omitempty"`
	// SidebarWidth is what the user dragged the sidebar to; 0 follows the window.
	SidebarWidth  float32      `json:"sidebarWidth,omitempty"`
	SidebarHidden bool         `json:"sidebarHidden,omitempty"`
	NoWrap        bool         `json:"noWrap,omitempty"`
	FoldWork      bool         `json:"foldWork,omitempty"`
	Sidebar       sidebarPrefs `json:"sidebar,omitzero"`

	// Shortcuts are the keys the user gave commands, by shortcutCommand.id:
	// an accelerator, or noKeys. The others have their defaults.
	Shortcuts map[string]string `json:"shortcuts,omitempty"`

	// Future settings (F2 scaffolding): keep zero values compatible.
	// Appearance will add fields here without
	// breaking older files. Each section owns its fields and migration.
}

func loadPrefs(path string) prefs {
	var p prefs
	if path != "" {
		if data, err := os.ReadFile(path); err == nil {
			_ = json.Unmarshal(data, &p)
		}
	}
	if !slices.Contains(themes, p.Theme) {
		p.Theme = "system"
	}
	p.Palette = normalizePaletteID(p.Palette)
	p.CodePalette = normalizePaletteID(p.CodePalette)
	if !slices.Contains(clocks, p.Clock) {
		p.Clock = ""
	}
	p.TextSize = textSizes[sizeIndex(textSizes, p.TextSize)].id
	p.ThreadSize = threadSizes[sizeIndex(threadSizes, p.ThreadSize)].id
	p.SidebarWidth = max(p.SidebarWidth, 0)
	if p.Version == 0 {
		p.Version = prefsVersion
	}
	return p
}

func writePrefs(path string, p prefs) error {
	if path == "" {
		return nil
	}
	if p.Version == 0 {
		p.Version = prefsVersion
	}
	data, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return replaceFile(path, bytes.NewReader(data))
}

type settingsForm struct {
	page          string // title of the page shown
	returnTo      string // sidebar item id that was open before
	confirmRemove string // environment id, or scheduled task key, waiting for a second click
	revoking      map[string]bool
	taskBusy      map[string]bool             // scheduled task keys with a command on its way
	menus         map[string]*ui.Signal[bool] // open menus of the New threads page, by environment id and setting
	modelQuery    *ui.Signal[string]
	failed        map[string]string        // why a server setting was not saved, by settingID
	drafts        map[string]*settingDraft // text of server settings being written, by settingID
	snooze        *snoozePresetForm        // the preset being edited or added
	mcp           *mcpForm                 // the MCP server being edited or added
	skillQuery    *ui.Signal[string]
	serverScripts map[string]*serverScriptState // default script editor state, by environment id
	providers     providersForm
	team          teamForm
	teamDrag      *ui.Signal[teamDrag]
	err           string
}

func (a *App) openSettings() {
	if a.page == pageSettings {
		return
	}
	a.leavePage()
	a.settings = settingsForm{teamDrag: ui.NewSignal(teamDrag{}), page: settingsGroups[0].pages[0].title, returnTo: a.selected, revoking: map[string]bool{}, taskBusy: map[string]bool{}, menus: map[string]*ui.Signal[bool]{}, modelQuery: ui.NewSignal(""), skillQuery: ui.NewSignal(""), failed: map[string]string{}, drafts: map[string]*settingDraft{}, serverScripts: map[string]*serverScriptState{}}
	a.page, a.selected = pageSettings, ""
	for _, e := range a.envs {
		e.watchAccess()
	}
}

func (a *App) showSettingsPage(title string) {
	a.settings.page, a.settings.err, a.settings.confirmRemove = title, "", ""
	a.closeSidebar()
	a.closeQuestions()
	a.settings.team = teamForm{}
	clear(a.settings.failed)
	for _, e := range a.envs {
		if title == scheduledTasksPage {
			e.watchTasks()
		} else {
			e.unwatchTasks()
		}
	}
}

// closeSettings goes back to the thread settings were opened over.
func (a *App) closeSettings() {
	if a.settings.returnTo == "" {
		a.leavePage()
		a.page = pageNone
		return
	}
	a.choose(a.settings.returnTo)
	a.shellChanged(a.envID, nil) // closes a thread deleted in the meantime
}

func (a *App) openPair(host string) {
	a.leavePage()
	a.pair.clear()
	a.pair.host.Set(host)
	a.page, a.selected = pagePair, ""
}

func (a *App) setTheme(theme string) {
	a.prefs.Theme = theme
	if a.opts.SetTheme != nil {
		a.opts.SetTheme(theme)
	}
	a.savePrefs("The theme")
}

func (a *App) setPalette(id string) {
	id = normalizePaletteID(id)
	a.prefs.Palette = id
	a.palette.Set(id)
	activePalette.Set(id)
	a.rethemeDiagrams(paletteByID(id))
	a.savePrefs("The color palette")
}

func (a *App) setCodePalette(id string) {
	id = normalizePaletteID(id)
	a.prefs.CodePalette = id
	activeCodePalette.Set(id)
	a.savePrefs("The code colors")
}

// savePrefs writes the settings after what was changed. It does so on the main
// thread: the file is tiny, and writes in the background could land out of
// order or be cut off by quitting.
func (a *App) savePrefs(what string) {
	a.settings.err = ""
	if err := writePrefs(a.opts.PrefsPath, a.prefs); err != nil {
		a.settings.err = what + " applies now but was not saved: " + err.Error()
	}
}

type settingsPage struct {
	title    string
	line     string
	keywords string
	icon     *ui.SVG
	controls func(a *App)
	view     func(a *App)
}

type settingsGroup struct {
	heading string // empty sets the group apart by space alone
	pages   []settingsPage
}

// settingsGroups follows T3's order and headings
// (SettingsSidebarNav.tsx), with only the pages this client can fill.
var settingsGroups = []settingsGroup{
	{"", []settingsPage{
		{"Appearance", "How Lokal looks on this computer.", "", iconPalette, nil, (*App).appearanceSettings},
		{"Notifications", "Lokal tells you about these while its window is in the background.", "", iconBell, nil, (*App).notificationSettings},
		{newThreadsPage, "What new threads start with. You can still choose something else for a single thread.", "", iconNewThread, nil, (*App).newThreadSettings},
		{threadsPage, "How threads behave, for all your devices.", "", iconMessage, nil, (*App).threadSettings},
		{providersPage, "The agents each server can run. They use the programs and accounts on that server.", "", iconSparkles, nil, (*App).providerSettings},
		{teamsPage, "A team is a lead, which you talk to, and the models it hands work to.", "", iconUsers, nil, (*App).teamSettings},
		{mcpPage, "Extra tools for agents, from MCP servers you name. New sessions get the ones switched on. Pi and Muse do not use them.", "", iconWrench, nil, (*App).mcpSettings},
		{skillsPage, "A skill switched off is kept from new sessions of Claude, Codex and OpenCode. Other providers keep all of theirs.", "", iconZap, nil, (*App).skillSettings},
		{shortcutsPage, "Click a shortcut, then press the new keys. Backspace removes it and Escape keeps it as it was. Changes apply to this computer only.", "keybindings keys", iconKeyboard, (*App).shortcutHeaderControls, (*App).keybindingSettings},
	}},
	{"Code", []settingsPage{
		{scheduledTasksPage, "Prompts each server runs by itself. To add or change one, ask an agent in a thread, such as \"every weekday at 9, summarize new issues\".", "", iconClock, nil, (*App).scheduledTaskSettings},
		{worktreesPage, "A worktree is a separate copy of the code for one thread. Each server makes them when threads need one.", "", iconFolder, nil, (*App).worktreeSettings},
		{issueTrackerPage, "Connect an issue tracker to start threads from its issues.", "source control & issues jira linear", iconGitBranch, nil, (*App).issueTrackerSettings},
	}},
	{"Connections", []settingsPage{
		{"Servers", "The machines that run your agents.", "", iconServer, (*App).serverHeaderControls, (*App).serverSettings},
		{"Paired devices", "Devices that can control each server. Revoke one to sign it out.", "", iconShieldCheck, nil, (*App).deviceSettings},
		{maintenancePage, "What each server stores and runs, and what went wrong on it lately.", "", iconWrench, nil, (*App).maintenanceSettings},
	}},
	{"", []settingsPage{
		{"About", "Lokal is an unofficial fork of T3 Code. It is not affiliated with, endorsed by, or maintained by T3 Tools, Inc.", "", iconInfo, nil, (*App).aboutSettings},
	}},
}

// settingsNav stands in for the sidebar while settings are open.
func (a *App) settingsNav() {
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Background(pal.sidebar)).Children(func() {
		a.sidebarHead()
		ui.ScrollView().Style(style.Grow(1)).Children(func() {
			ui.Column().Style(style.Gap(listGap), style.Padding(8, 8)).Children(func() {
				sidebarRow(iconArrowLeft, "Back", never).OnClick(a.do(a.closeSettings))
				for i, g := range settingsGroups {
					gap := ui.Column().Style(style.Padding(12, 0, 0, 0))
					if g.heading != "" {
						gap.Children(func() { sectionLabel(g.heading).Style(textSmall, style.Padding(0, 8, 4, 8)) })
					}
					if i == len(settingsGroups)-1 {
						sidebarRow(iconGauge, "Usage", never).OnClick(a.do(a.openUsage))
					}
					for _, p := range g.pages {
						sidebarRow(p.icon, p.title, live(a, func() bool { return a.settings.page == p.title })).OnClick(a.do(func() { a.showSettingsPage(p.title) }))
					}
				}
			})
		})
	})
}

func (a *App) settingsView() {
	failure := live(a, func() string { return a.settings.err })
	ui.DynamicOn(live(a, func() string { return a.settings.page }), func(title string) {
		for _, g := range settingsGroups {
			for _, p := range g.pages {
				if p.title != title {
					continue
				}
				a.pageColumn(settingsWidth, func() {
					var controls func()
					if p.controls != nil {
						controls = func() { p.controls(a) }
					}
					pageHeader(p.title, p.line, controls)
					ui.Show(func() bool { return failure() != "" }, func() {
						ui.Text(failure).Style(textSmall, style.TextColor(style.Palette.Danger), style.Margin(12, 0, 0, 0))
					})
					p.view(a)
				})
			}
		}
	})
}

// settingsColumn is the scrolling body of a page of settings.
func (a *App) settingsColumn(children func()) {
	a.pageColumn(settingsWidth, children)
}

func (a *App) paletteColumns() int {
	pad := float32(24)
	if a.mainWidth() < 480 {
		pad = 12
	}
	inner := min(settingsWidth, a.mainWidth()-2*pad) - 34
	scale := textScale.Get()
	switch {
	case inner < 340*scale:
		return 1
	case inner < 520*scale:
		return 2
	}
	return 3
}

func (a *App) appearanceSettings() {
	theme := ui.NewSignal(slices.Index(themes, a.prefs.Theme))
	ui.Watch(live(a, func() int { return slices.Index(themes, a.prefs.Theme) }), func(now, _ int) {
		if now >= 0 {
			theme.Set(now)
		}
	})
	sectionHeading("Colors", nil)
	settingsCard(func() {
		settingRow("Theme", func() string { return "Follow the system, or always use one." }, func() {
			joined("Theme", theme, "System", "Light", "Dark").
				OnChange(a.do(func() { a.setTheme(themes[theme.Peek()]) }))
		})
		divided(func() {
			ui.Column().Style(style.Gap(12), style.Padding(12, 0)).Children(func() {
				ui.Column().Style(style.Gap(4)).Children(func() {
					ui.Text("Color palette").Style(textBody)
					ui.Text("Colors and contrast for this window.").Style(textSmall, style.TextColor(style.Palette.TextMuted))
				})
				a.paletteGrid(func(p colorPalette) {
					a.paletteOption(p, p.label, func() bool { return a.prefs.Palette == p.id },
						func() { paletteSwatch(p) }, func() { a.setPalette(p.id) })
				})
			})
		})
		divided(func() {
			ui.Column().Style(style.Gap(12), style.Padding(12, 0)).Children(func() {
				ui.Column().Style(style.Gap(4)).Children(func() {
					ui.Text("Code colors").Style(textBody)
					ui.Text("Syntax colors in replies, drafts, files and changes.").Style(textSmall, style.TextColor(style.Palette.TextMuted))
				})
				a.paletteGrid(func(p colorPalette) {
					a.paletteOption(p, "Code colors: "+p.label, func() bool { return a.prefs.CodePalette == p.id },
						func() { codeSwatch(p) }, func() { a.setCodePalette(p.id) })
				})
			})
		})
	})
	a.displaySettings()
}

func (a *App) paletteGrid(tile func(colorPalette)) {
	ui.DynamicOn(a.paletteColumns, func(cols int) {
		ui.Column().Style(style.Gap(8)).Children(func() {
			for i := 0; i < len(colorPalettes); i += cols {
				ui.Row().Style(style.Gap(8)).Children(func() {
					for j := range cols {
						if i+j < len(colorPalettes) {
							tile(colorPalettes[i+j])
						} else {
							ui.Box().Style(style.Grow(1), style.Basis(0))
						}
					}
				})
			}
		})
	})
}

// paletteOption is a choice of one of colorPalettes: label names it to a screen
// reader, which hears no difference in the words shown.
func (a *App) paletteOption(p colorPalette, label string, chosen func() bool, swatch, choose func()) {
	selected := live(a, chosen)
	choiceTile(label, selected, func() {
		swatch()
		ui.Text(p.label).Style(textControl, style.SingleLine(true), style.MinWidth(0), style.Shrink(1))
	}).Style(style.Grow(1), style.Basis(0)).OnClick(a.do(choose))
}

// paletteSwatch previews a palette as three vertical colour bars.
func paletteSwatch(p colorPalette) {
	ld := func(pick func(colorScheme) style.Color) style.Color {
		return style.LightDark(pick(p.light), pick(p.dark))
	}
	bars := []func(colorScheme) style.Color{
		func(s colorScheme) style.Color { return s.surfacePressed },
		func(s colorScheme) style.Color { return s.accent },
		func(s colorScheme) style.Color { return s.success },
	}
	ui.Row().Style(style.Gap(2), style.NoShrink(true)).Children(func() {
		for _, pick := range bars {
			ui.Box().Style(style.Width(6), style.Height(16), style.Radius(2), style.Background(ld(pick)))
		}
	})
}

// codeSwatch previews a code palette as three vertical colour bars of its syntax colours.
func codeSwatch(p colorPalette) {
	c := ui.Current()
	color := func(kind syntax.TokenKind) func() style.Color {
		return func() style.Color { return codeThemes[codeLook{p.id, c.Theme().Dark}].markdown.Tokens[kind].Color }
	}
	kinds := []syntax.TokenKind{syntax.TokenKeyword, syntax.TokenString, syntax.TokenFunction}
	ui.Row().Style(style.Gap(2), style.NoShrink(true)).Children(func() {
		for _, kind := range kinds {
			ui.Box().Style(style.Width(6), style.Height(16), style.Radius(2), style.Background(color(kind)))
		}
	})
}

func (a *App) serverHeaderControls() {
	mainButton("Pair a server", withIcon(iconPlus)).OnClick(a.do(func() { a.openPair("") }))
}

func (a *App) serverSettings() {
	sectionHeading("Paired servers", nil)
	settingsCard(func() {
		envs := live(a, func() []*Env { return slices.Clone(a.envs) })
		ui.For(envs, func(e *Env) *Env { return e }, func(e *Env) {
			dividedUnlessFirst(func() bool { all := envs(); return len(all) > 0 && all[0] == e }, func() {
				a.envSettings(e)
			})
		})
	})
}

// eachEnv makes a part of the page for every paired server.
func (a *App) eachEnv(view func(e *Env)) {
	ui.For(live(a, func() []*Env { return slices.Clone(a.envs) }), func(e *Env) *Env { return e }, view)
}

// keycap shows a key combination as T3's <kbd>.
func keycap(keys string) {
	ui.Text(keys).Style(style.Font(monoFont), textSmall, style.TextColor(style.Palette.TextMuted), style.Padding(4, 8), style.Radius(4),
		style.Background(style.Palette.SurfaceHover), style.BorderWidth(1), style.BorderColor(style.Palette.Border))
}

func (a *App) envSettings(e *Env) {
	address := strings.TrimSuffix(e.cred.HTTPBase, "/")
	ui.Row().Style(style.Wrap(true), style.GapX(16), style.GapY(8), style.Padding(12, 0), style.Align(style.Center)).Children(func() {
		ui.Column().Style(style.Grow(1), style.Basis(140), style.MinWidth(0), style.Gap(4)).Children(func() {
			ui.Text(e.Label()).Style(textBody, semibold)
			ui.Row().Style(style.Gap(8), style.Align(style.Center), style.Wrap(true)).Children(func() {
				dotColor := live(a, func() style.Color {
					switch e.conn.Kind {
					case session.Ready:
						return style.Palette.Success
					case session.Offline, session.AuthRequired, session.VersionMismatch:
						return style.Palette.Danger
					}
					return style.Palette.Warning
				})
				ui.Box().Style(style.Width(8), style.Height(8), style.Radius(999), style.NoShrink(true), style.Background(dotColor))
				ui.Text(live(a, func() string { return connectionStatus(e.conn) })).Style(textSmall, style.TextColor(style.Palette.TextMuted))
				ui.Text(address).Style(textSmall, style.TextColor(pal.textFaint), style.MinWidth(0), style.Shrink(1))
			})
		})
		ui.Row().Style(style.Gap(8), style.Align(style.Center), style.Shrink(0)).Children(func() {
			normalButton("Pair again").OnClick(a.do(func() { a.openPair(address) }))
			deleteButton("Remove…").OnClick(a.do(func() {
				a.askDelete("Remove "+e.Label()+"?",
					"Forget "+e.Label()+" on this computer? Its projects and threads stay on the server. The server keeps listing this device until another client revokes it.",
					"Remove "+e.Label(), nil, func() { a.removeEnv(e.ID()) }).closeWhen(func() bool { return a.unpaired(e) })
			}))
		})
	})
}

func (a *App) deviceSettings() {
	a.eachEnv(a.envDevices)
}

func (a *App) envDevices(e *Env) {
	serverHeading(e, nil)
	settingsCard(func() {
		ui.Show(live(a, func() bool { return e.access.loaded }), func() {
			ids := live(a, e.access.order)
			ui.For(ids, func(id string) string { return id }, func(id string) {
				dividedUnlessFirst(func() bool { all := ids(); return len(all) > 0 && all[0] == id }, func() {
					a.deviceRow(e, id)
				})
			})
		}, func() {
			ui.Row().Style(style.Gap(8), style.Padding(12, 0), style.Align(style.Center)).Children(func() {
				ui.Spinner()
				ui.Text("Loading…").Style(textControl, style.TextColor(style.Palette.TextMuted))
			})
		})
	})
}

func (a *App) deviceRow(e *Env, id string) {
	busy := live(a, func() bool { return a.settings.revoking[id] })
	ui.Row().Style(style.Wrap(true), style.GapX(16), style.GapY(8), style.Padding(12, 0), style.Align(style.Center)).Children(func() {
		ui.Column().Style(style.Grow(1), style.Basis(140), style.MinWidth(0), style.Gap(4)).Children(func() {
			ui.Text(live(a, func() string { return e.access.device(id).name() })).Style(textBody, style.SingleLine(true))
			ui.Text(live(a, func() string { return e.access.device(id).details() })).
				Style(textSmall, style.TextColor(style.Palette.TextMuted), style.SingleLine(true))
		})
		ui.Show(live(a, func() bool { return e.access.device(id).Current }), func() {
			ui.Text("This device").Style(textSmall, style.TextColor(style.Palette.TextMuted), style.NoWrap(true))
		}, func() {
			off := live(a, func() bool { return a.settings.revoking[id] || e.conn.Kind != session.Ready })
			ui.Row().Style(style.Gap(8), style.Align(style.Center), style.Shrink(0)).Children(func() {
				deleteButton("Revoke…").Disabled(off).OnClick(a.do(func() {
					e.lock()
					name := e.access.device(id).name()
					e.unlock()
					a.askDelete("Revoke device?", "Revoke “"+name+"”? It is signed out of "+e.Label()+" and can no longer control it.", "Revoke", off, func() { a.revoke(e, id) }).closeWhen(func() bool {
						return a.unpaired(e) || e.access.loaded && e.access.device(id).SessionID == ""
					})
				}))
				ui.Show(busy, func() { ui.Spinner() })
			})
		})
	})
}

func boolOrder(first bool) int {
	if first {
		return -1
	}
	return 1
}

func connectionStatus(s session.State) string {
	switch s.Kind {
	case session.Ready:
		return "Connected"
	case session.Offline:
		return "Offline"
	case session.AuthRequired:
		return "Needs pairing again"
	case session.VersionMismatch:
		return "Version mismatch"
	}
	return "Connecting…"
}

func (a *App) revoke(e *Env, sessionID string) {
	a.settings.revoking[sessionID] = true
	a.settings.err = ""
	cred := e.cred
	later(a, func(ctx context.Context) (struct{}, error) {
		return struct{}{}, a.opts.revoke(ctx, cred, sessionID)
	}, func(_ struct{}, err error) {
		// On success the row goes when the server's stream drops it.
		if err != nil {
			delete(a.settings.revoking, sessionID)
			a.settings.err = "Not revoked: " + friendly(err)
		}
	})
}

func (a *App) removeEnv(id string) {
	later(a, func(context.Context) (struct{}, error) {
		return struct{}{}, a.opts.Store.Remove(id)
	}, func(_ struct{}, err error) {
		a.settings.confirmRemove = ""
		if err != nil {
			a.settings.err = "Not removed: " + err.Error()
			return
		}
		i := slices.IndexFunc(a.envs, func(e *Env) bool { return e.ID() == id })
		if i < 0 {
			return
		}
		a.envs[i].stop()
		a.envs = slices.Delete(a.envs, i, i+1)
		a.forgetDrafts(func(key string) bool { return strings.HasPrefix(key, id+"/") })
		a.shellChanged(id, nil)
		if parts := strings.SplitN(a.settings.returnTo, "|", 3); len(parts) == 3 && parts[1] == id {
			a.settings.returnTo = ""
		}
		if a.envID == id {
			a.envID, a.threadID, a.projectID = "", "", ""
		}
		if len(a.envs) == 0 {
			a.openPair("")
		}
	})
}

// deviceSession is one client session in the server's auth access stream.
type deviceSession struct {
	SessionID string `json:"sessionId"`
	Client    struct {
		Label      string `json:"label"`
		DeviceType string `json:"deviceType"`
		OS         string `json:"os"`
		Browser    string `json:"browser"`
	} `json:"client"`
	LastConnectedAt string `json:"lastConnectedAt"`
	Connected       bool   `json:"connected"`
	Current         bool   `json:"current"`
}

func (d deviceSession) name() string {
	if d.Client.Label != "" {
		return d.Client.Label
	}
	if d.Client.DeviceType != "" && d.Client.DeviceType != "unknown" {
		return strings.ToUpper(d.Client.DeviceType[:1]) + d.Client.DeviceType[1:]
	}
	return "Unnamed device"
}

func (d deviceSession) details() string {
	var parts []string
	for _, s := range []string{d.Client.OS, d.Client.Browser} {
		if s != "" {
			parts = append(parts, s)
		}
	}
	switch at, err := time.Parse(time.RFC3339, d.LastConnectedAt); {
	case d.Connected:
		parts = append(parts, "Connected now")
	case err == nil:
		parts = append(parts, "Last seen "+state.DateClock(at.Local()))
	default:
		parts = append(parts, "Never connected")
	}
	return strings.Join(parts, " · ")
}

// accessState is the client-session part of subscribeAuthAccess; pairing
// links and Connect devices are not shown here.
type accessState struct {
	loaded  bool
	clients []deviceSession
	sub     subscription
}

func (s *accessState) apply(raw json.RawMessage) error {
	var ev struct {
		Type    string          `json:"type"`
		Payload json.RawMessage `json:"payload"`
	}
	if err := json.Unmarshal(raw, &ev); err != nil {
		return err
	}
	switch ev.Type {
	case "snapshot":
		var snap struct {
			ClientSessions []deviceSession `json:"clientSessions"`
		}
		if err := json.Unmarshal(ev.Payload, &snap); err != nil {
			return err
		}
		s.clients, s.loaded = snap.ClientSessions, true
	case "clientUpserted":
		var d deviceSession
		if err := json.Unmarshal(ev.Payload, &d); err != nil {
			return err
		}
		s.remove(d.SessionID)
		s.clients = append(s.clients, d)
	case "clientRemoved":
		var d deviceSession
		if err := json.Unmarshal(ev.Payload, &d); err != nil {
			return err
		}
		s.remove(d.SessionID)
	}
	return nil
}

// order lists the session ids for reading: this device, then the connected
// ones, then by when they were last seen.
func (s *accessState) order() []string {
	clients := slices.Clone(s.clients)
	slices.SortStableFunc(clients, func(x, y deviceSession) int {
		switch {
		case x.Current != y.Current:
			return boolOrder(x.Current)
		case x.Connected != y.Connected:
			return boolOrder(x.Connected)
		}
		return strings.Compare(y.LastConnectedAt, x.LastConnectedAt)
	})
	ids := make([]string, len(clients))
	for i, d := range clients {
		ids[i] = d.SessionID
	}
	return ids
}

// device is a session of the list, zero once it is gone.
func (s *accessState) device(id string) deviceSession {
	for _, d := range s.clients {
		if d.SessionID == id {
			return d
		}
	}
	return deviceSession{}
}

func (s *accessState) remove(sessionID string) {
	s.clients = slices.DeleteFunc(s.clients, func(d deviceSession) bool { return d.SessionID == sessionID })
}

const subscribeAuthAccessRPC = "subscribeAuthAccess"

// watchAccess follows the server's paired devices while settings are open.
// Each stream starts with a snapshot, so a reconnect replaces the list.
func (e *Env) watchAccess() {
	e.lock()
	defer e.unlock()
	if e.access.sub != nil {
		return
	}
	e.access.sub = e.backend.Subscribe(subscribeAuthAccessRPC,
		func() any { return map[string]any{} },
		func(v json.RawMessage) error {
			e.mu.Lock()
			err := e.access.apply(v)
			e.mu.Unlock()
			e.redraw()
			return err
		})
}

func (e *Env) unwatchAccess() {
	e.lock()
	defer e.unlock()
	if e.access.sub != nil {
		e.access.sub.Close()
	}
	e.access = accessState{}
}
