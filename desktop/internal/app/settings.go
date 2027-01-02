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
	SidebarWidth float32      `json:"sidebarWidth,omitempty"`
	NoWrap       bool         `json:"noWrap,omitempty"`
	FoldWork     bool         `json:"foldWork,omitempty"`
	Sidebar      sidebarPrefs `json:"sidebar,omitzero"`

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
	title string
	icon  *ui.SVG
	view  func(a *App)
}

type settingsGroup struct {
	heading string // empty sets the group apart by space alone
	pages   []settingsPage
}

// settingsGroups follows T3's order and headings
// (SettingsSidebarNav.tsx), with only the pages this client can fill.
var settingsGroups = []settingsGroup{
	{"", []settingsPage{
		{"Appearance", iconPalette, (*App).appearanceSettings},
		{"Notifications", iconBell, (*App).notificationSettings},
		{newThreadsPage, iconNewThread, (*App).newThreadSettings},
		{threadsPage, iconMessage, (*App).threadSettings},
		{providersPage, iconSparkles, (*App).providerSettings},
		{teamsPage, iconUsers, (*App).teamSettings},
		{mcpPage, iconWrench, (*App).mcpSettings},
		{skillsPage, iconZap, (*App).skillSettings},
		{"Keybindings", iconKeyboard, (*App).keybindingSettings},
	}},
	{"Code", []settingsPage{
		{scheduledTasksPage, iconClock, (*App).scheduledTaskSettings},
		{worktreesPage, iconFolder, (*App).worktreeSettings},
		{issueTrackerPage, iconGitBranch, (*App).issueTrackerSettings},
	}},
	{"Connections", []settingsPage{
		{"Servers", iconServer, (*App).serverSettings},
		{"Paired devices", iconShieldCheck, (*App).deviceSettings},
		{maintenancePage, iconWrench, (*App).maintenanceSettings},
	}},
	{"", []settingsPage{
		{"About", iconInfo, (*App).aboutSettings},
	}},
}

// settingsNav stands in for the sidebar while settings are open.
func (a *App) settingsNav() {
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Background(pal.sidebar)).Children(func() {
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
				a.settingsColumn(func() {
					ui.Text(p.title).Style(textPage, style.Margin(0, 0, 8, 0))
					ui.Show(func() bool { return failure() != "" }, func() {
						ui.Text(failure).Style(style.TextColor(style.Palette.Danger))
					})
					p.view(a)
				})
			}
		}
	})
}

// settingsColumn is the scrolling body of a page of settings.
func (a *App) settingsColumn(children func()) {
	ui.ScrollView().Style(style.Grow(1)).Children(func() {
		ui.Row().Style(style.Justify(style.Center), style.Dynamic(func() style.Attr {
			if a.mainWidth() < 480 {
				return style.Padding(40, 12, 24, 12)
			}
			return style.Padding(40, 24, 24, 24)
		})).Children(func() {
			ui.Column().Style(style.Grow(1), style.MinWidth(0), style.MaxWidth(640), style.Gap(12)).Children(children)
		})
	})
}

func (a *App) appearanceSettings() {
	theme := ui.NewSignal(slices.Index(themes, a.prefs.Theme))
	ui.Watch(live(a, func() int { return slices.Index(themes, a.prefs.Theme) }), func(now, _ int) {
		if now >= 0 {
			theme.Set(now)
		}
	})
	card().Children(func() {
		settingRow("Theme", func() string { return "Follow the system, or always use one." }, func() {
			joined("Theme", theme, "System", "Light", "Dark").
				OnChange(a.do(func() { a.setTheme(themes[theme.Peek()]) }))
		})
		divided(func() {
			ui.Column().Style(style.Gap(12), style.Padding(12, 16)).Children(func() {
				ui.Column().Style(style.Gap(4)).Children(func() {
					ui.Text("Color palette")
					ui.Text("Colors and contrast for this window.").Style(textSmall, style.TextColor(style.Palette.TextMuted))
				})
				ui.Row().Style(style.Wrap(true), style.Gap(8)).Children(func() {
					for _, p := range colorPalettes {
						a.paletteOption(p, p.label, func() bool { return a.prefs.Palette == p.id },
							func() { paletteSwatch(p) }, func() { a.setPalette(p.id) })
					}
				})
			})
		})
		divided(func() {
			ui.Column().Style(style.Gap(12), style.Padding(12, 16)).Children(func() {
				ui.Column().Style(style.Gap(4)).Children(func() {
					ui.Text("Code colors")
					ui.Text("Syntax colors in replies, drafts, files and diffs.").Style(textSmall, style.TextColor(style.Palette.TextMuted))
				})
				ui.Row().Style(style.Wrap(true), style.Gap(8)).Children(func() {
					for _, p := range colorPalettes {
						a.paletteOption(p, "Code colors: "+p.label, func() bool { return a.prefs.CodePalette == p.id },
							func() { codeSwatch(p) }, func() { a.setCodePalette(p.id) })
					}
				})
			})
		})
	})
	a.displaySettings()
}

// paletteOption is a choice of one of colorPalettes: label names it to a screen
// reader, which hears no difference in the words shown.
func (a *App) paletteOption(p colorPalette, label string, chosen func() bool, swatch, choose func()) {
	selected := live(a, chosen)
	ui.ButtonBase().Label(label).AccessSelected(selected).
		Style(style.Padding(4, 8), style.Radius(8), style.Gap(8), style.Align(style.Center), style.BorderWidth(1),
			style.Dynamic(func() style.Attr {
				if selected() {
					return style.Of(style.Background(style.Palette.Accent.Alpha(0.12)), style.BorderColor(style.Palette.Accent))
				}
				return style.Of(style.Background(style.Palette.Surface), style.BorderColor(style.Palette.Border), style.Hover(style.Background(style.Palette.SurfaceHover)))
			})).
		Children(func() {
			swatch()
			ui.Text(p.label).Style(textControl, style.SingleLine(true), style.Dynamic(func() style.Attr {
				if selected() {
					return style.FontWeight(600)
				}
				return style.Attr{}
			}))
			ui.Show(selected, func() {
				ui.Icon(iconCheck).Style(iconSize(16), style.TextColor(style.Palette.Accent))
			})
		}).
		OnClick(a.do(choose))
}

// paletteSwatch previews a palette's sidebar, canvas, border, text and accent
// colors in the current light or dark appearance.
func paletteSwatch(p colorPalette) {
	ld := func(pick func(colorScheme) style.Color) style.Color {
		return style.LightDark(pick(p.light), pick(p.dark))
	}
	ui.Row().Style(style.Width(30), style.Height(20), style.Radius(5), style.Overflow(style.Clip),
		style.BorderWidth(1), style.BorderColor(ld(func(s colorScheme) style.Color { return s.border }))).
		Children(func() {
			ui.Box().Style(style.Width(9), style.Height(style.Fill),
				style.Background(ld(func(s colorScheme) style.Color { return s.sidebar })))
			ui.Column().Style(style.Grow(1), style.Height(style.Fill), style.Padding(4), style.Gap(3), style.Justify(style.Center),
				style.Background(ld(func(s colorScheme) style.Color { return s.background }))).
				Children(func() {
					ui.Box().Style(style.Width(11), style.Height(3), style.Radius(2),
						style.Background(ld(func(s colorScheme) style.Color { return s.accent })))
					ui.Box().Style(style.Width(8), style.Height(2), style.Radius(1),
						style.Background(ld(func(s colorScheme) style.Color { return s.text })))
				})
		})
}

// codeSwatch previews a code palette as a few short lines of its colors, on the
// window's background.
func codeSwatch(p colorPalette) {
	c := ui.Current()
	color := func(kind syntax.TokenKind) func() style.Color {
		return func() style.Color { return codeThemes[codeLook{p.id, c.Theme().Dark}].markdown.Tokens[kind].Color }
	}
	ui.Column().Style(style.Width(30), style.Height(20), style.Radius(5), style.Padding(4), style.Gap(2), style.Justify(style.Center),
		style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Background(style.Palette.Background)).
		Children(func() {
			for _, line := range [][]syntax.TokenKind{
				{syntax.TokenKeyword, syntax.TokenFunction},
				{syntax.TokenString, syntax.TokenNumber},
				{syntax.TokenComment, syntax.TokenType},
			} {
				ui.Row().Style(style.Gap(2)).Children(func() {
					for i, kind := range line {
						ui.Box().Style(style.Width(11-4*float32(i)), style.Height(2), style.Radius(1), style.Background(color(kind)))
					}
				})
			}
		})
}

func (a *App) serverSettings() {
	ui.Row().Style(style.Wrap(true), style.Gap(8), style.Align(style.Center)).Children(func() {
		ui.Text("The machines that run your agents.").Style(style.Grow(1), style.Basis(120), style.TextColor(style.Palette.TextMuted))
		normalButton("Pair a server").OnClick(a.do(func() { a.openPair("") }))
	})
	a.eachEnv(a.envSettings)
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
	confirming := live(a, func() bool { return a.settings.confirmRemove == e.ID() })
	card().Style(style.Gap(12), style.Padding(16, 16)).Children(func() {
		ui.Row().Style(style.Wrap(true), style.Gap(8), style.Align(style.Center)).Children(func() {
			ui.Column().Style(style.Grow(1), style.Basis(120), style.Gap(4)).Children(func() {
				ui.Text(e.Label()).Style(semibold)
				ui.Text(live(a, func() string { return address + " · " + connectionStatus(e.conn) })).
					Style(textSmall, style.TextColor(style.Palette.TextMuted))
			})
			ui.Show(func() bool { return !confirming() }, func() {
				normalButton("Pair again").OnClick(a.do(func() { a.openPair(address) }))
				deleteButton("Remove…").OnClick(a.do(func() { a.settings.confirmRemove = e.ID() }))
			})
		})
		ui.Show(confirming, func() {
			ui.Text("Forget " + e.Label() + " on this computer? Its projects and threads stay on the server. " +
				"The server keeps listing this device until another client revokes it.")
			buttonRow(func() {
				quietButton("Keep it").OnClick(a.do(func() { a.settings.confirmRemove = "" }))
				finalDeleteButton("Remove " + e.Label()).OnClick(a.do(func() { a.removeEnv(e.ID()) }))
			})
		})
	})
}

func (a *App) deviceSettings() {
	ui.Text("Devices that can control each server. Revoke one to sign it out.").Style(style.TextColor(style.Palette.TextMuted))
	a.eachEnv(a.envDevices)
}

func (a *App) envDevices(e *Env) {
	card().Style(style.Gap(12), style.Padding(16, 16)).Children(func() {
		ui.Text(e.Label()).Style(semibold)
		ui.Show(live(a, func() bool { return e.access.loaded }), func() {
			ui.For(live(a, e.access.order), func(id string) string { return id }, func(id string) { a.deviceRow(e, id) })
		}, func() {
			ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
				ui.Spinner()
				ui.Text("Loading…").Style(style.TextColor(style.Palette.TextMuted))
			})
		})
	})
}

func (a *App) deviceRow(e *Env, id string) {
	busy := live(a, func() bool { return a.settings.revoking[id] })
	ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
		ui.Column().Style(style.Grow(1), style.Gap(4)).Children(func() {
			ui.Text(live(a, func() string { return e.access.device(id).name() })).Style(style.SingleLine(true))
			ui.Text(live(a, func() string { return e.access.device(id).details() })).
				Style(textSmall, style.TextColor(style.Palette.TextMuted), style.SingleLine(true))
		})
		ui.Show(live(a, func() bool { return e.access.device(id).Current }), func() {
			ui.Badge("This device")
		}, func() {
			off := live(a, func() bool { return a.settings.revoking[id] || e.conn.Kind != session.Ready })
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
