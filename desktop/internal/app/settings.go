package app

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/fcode/desktop/internal/session"
)

var themes = []string{"system", "light", "dark"}

const prefsVersion = 1

type prefs struct {
	Version int    `json:"version"`
	Theme   string `json:"theme"`

	// Future settings (F2 scaffolding): keep zero values compatible.
	// Notifications, appearance, keybindings will add fields here without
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
	if p.Version == 0 {
		p.Version = prefsVersion
	}
	return p
}

func savePrefs(path string, p prefs) error {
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
	return os.WriteFile(path, data, 0o600)
}

type settingsForm struct {
	page          string // title of the page shown
	returnTo      string // sidebar item id that was open before
	confirmRemove string // environment id waiting for a second click
	revoking      map[string]bool
	err           string
}

func (a *App) openSettings() {
	if a.page == pageSettings {
		return
	}
	a.leavePage()
	a.settings = settingsForm{page: settingsGroups[0].pages[0].title, returnTo: a.selected, revoking: map[string]bool{}}
	a.page, a.selected = pageSettings, ""
	for _, e := range a.envs {
		e.watchAccess()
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
	a.pair = pairForm{host: host}
	a.page, a.selected = pagePair, ""
}

func (a *App) setTheme(theme string) {
	a.prefs.Theme = theme
	if a.opts.SetTheme != nil {
		a.opts.SetTheme(theme)
	}
	p := a.prefs
	later(a, func(context.Context) (struct{}, error) {
		return struct{}{}, savePrefs(a.opts.PrefsPath, p)
	}, func(_ struct{}, err error) {
		if err != nil {
			a.settings.err = "The theme applies now but was not saved: " + err.Error()
		}
	})
}

type settingsPage struct {
	title string
	icon  *ui.SVG
	view  func(a *App, c *ui.Context)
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
		{"Keybindings", iconKeyboard, (*App).keybindingSettings},
	}},
	{"Code", []settingsPage{
		{"Source control & issues", iconGitBranch, (*App).issueTrackerSettings},
	}},
	{"Connections", []settingsPage{
		{"Servers", iconServer, (*App).serverSettings},
		{"Paired devices", iconShieldCheck, (*App).deviceSettings},
	}},
}

// settingsNav stands in for the sidebar while settings are open.
func (a *App) settingsNav(c *ui.Context) {
	ui.Column(c).Fill().Background(pal(c).sidebar).Children(func() {
		ui.Scroll(c).Grow(1).Children(func() {
			ui.Column(c).Gap(2).Padding(10, 8).Children(func() {
				if ghostRow(c, iconArrowLeft, "Back", false).Clicked() {
					a.closeSettings()
				}
				for _, g := range settingsGroups {
					gap := ui.Column(c).Padding(12, 0, 0, 0)
					if g.heading != "" {
						gap.Children(func() { sectionLabel(c, g.heading).FontSize(12).Padding(0, 10, 4, 10) })
					}
					for _, p := range g.pages {
						if ghostRow(c, p.icon, p.title, a.settings.page == p.title).Clicked() {
							a.settings.page, a.settings.err, a.settings.confirmRemove = p.title, "", ""
						}
					}
				}
			})
		})
	})
}

func (a *App) settingsView(c *ui.Context) {
	t := c.Theme()
	winW, _ := c.Size()
	pad := float32(24)
	if winW-a.sidebarWidth < 480 {
		pad = 12
	}
	for _, g := range settingsGroups {
		for _, p := range g.pages {
			if p.title != a.settings.page {
				continue
			}
			ui.Scroll(c.Key("settings|" + p.title)).Grow(1).Children(func() {
				ui.Row(c).Justify(ui.Center).Padding(32, pad).Children(func() {
					ui.Column(c).Grow(1).MinWidth(0).MaxWidth(640).Gap(10).Children(func() {
						ui.Text(c, p.title).FontSize(20).FontWeight(600).Margin(0, 0, 8, 0)
						if a.settings.err != "" {
							ui.Text(c, a.settings.err).Wrap().TextColor(t.Danger)
						}
						p.view(a, c)
					})
				})
			})
		}
	}
}

func (a *App) appearanceSettings(c *ui.Context) {
	t := c.Theme()
	card(c).Padding(12, 16).Children(func() {
		ui.Row(c).Wrap().Gap(12).AlignItems(ui.Center).Children(func() {
			ui.Column(c).Grow(1).Basis(120).Gap(2).Children(func() {
				ui.Text(c, "Theme")
				ui.Text(c, "Follow the system, or always use one.").FontSize(12).TextColor(t.TextMuted)
			})
			theme := slices.Index(themes, a.prefs.Theme)
			if segmented(c, &theme, "System", "Light", "Dark").Label("Theme").Changed() {
				a.setTheme(themes[theme])
			}
		})
	})
}

func (a *App) serverSettings(c *ui.Context) {
	ui.Row(c).Wrap().Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Text(c, "The machines that run your agents.").Wrap().Grow(1).Basis(120).TextColor(c.Theme().TextMuted)
		if ui.Button(c, "Pair a server").Clicked() {
			a.openPair("")
		}
	})
	for _, e := range slices.Clone(a.envs) {
		a.envSettings(c, e)
	}
}

func (a *App) keybindingSettings(c *ui.Context) {
	t := c.Theme()
	card(c).Children(func() {
		for i, s := range shortcutHelp() {
			row := ui.Row(c).Wrap().GapX(12).GapY(4).Padding(10, 16).AlignItems(ui.Center)
			if i > 0 {
				row.BorderWidth(1, 0, 0, 0).BorderColor(t.Border)
			}
			row.Children(func() {
				ui.Text(c, s[1]).Grow(1).Basis(80)
				keycap(c, s[0])
			})
		}
	})
}

// keycap shows a key combination as T3's <kbd>.
func keycap(c *ui.Context, keys string) {
	t := c.Theme()
	ui.Text(c, keys).Font("monospace").FontSize(11.5).TextColor(t.TextMuted).
		Padding(2, 6).Radius(5).Background(t.SurfaceHover).Border(1, t.Border)
}

func (a *App) envSettings(c *ui.Context, e *Env) {
	t := c.Theme()
	e.mu.Lock()
	conn := e.conn
	e.mu.Unlock()

	card(c.Key(e.ID())).Gap(10).Padding(14, 16).Children(func() {
		ui.Row(c).Wrap().Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Column(c).Grow(1).Basis(120).Gap(2).Children(func() {
				ui.Text(c, e.Label()).Bold()
				ui.Text(c, strings.TrimSuffix(e.cred.HTTPBase, "/")+" · "+connectionStatus(conn)).FontSize(12).TextColor(t.TextMuted)
			})
			if a.settings.confirmRemove == e.ID() {
				return
			}
			if ui.Button(c, "Pair again").Clicked() {
				a.openPair(strings.TrimSuffix(e.cred.HTTPBase, "/"))
			}
			if ui.Button(c, "Remove").Clicked() {
				a.settings.confirmRemove = e.ID()
			}
		})
		if a.settings.confirmRemove == e.ID() {
			ui.Text(c, "Forget "+e.Label()+" on this computer? Its projects and threads stay on the server. "+
				"The server keeps listing this device until another client revokes it.").Wrap()
			ui.Row(c).Wrap().Gap(8).Children(func() {
				if ui.PrimaryButton(c, "Remove "+e.Label()).Clicked() {
					a.removeEnv(e.ID())
				}
				if ui.Button(c, "Keep it").Clicked() {
					a.settings.confirmRemove = ""
				}
			})
		}
	})
}

func (a *App) deviceSettings(c *ui.Context) {
	ui.Text(c, "Devices that can control each server. Revoke one to sign it out.").Wrap().TextColor(c.Theme().TextMuted)
	for _, e := range a.envs {
		a.envDevices(c, e)
	}
}

func (a *App) envDevices(c *ui.Context, e *Env) {
	t := c.Theme()
	e.mu.Lock()
	conn := e.conn
	loaded := e.access.loaded
	clients := slices.Clone(e.access.clients)
	e.mu.Unlock()
	slices.SortStableFunc(clients, func(x, y deviceSession) int {
		switch {
		case x.Current != y.Current:
			return boolOrder(x.Current)
		case x.Connected != y.Connected:
			return boolOrder(x.Connected)
		}
		return strings.Compare(y.LastConnectedAt, x.LastConnectedAt)
	})

	card(c.Key(e.ID())).Gap(10).Padding(14, 16).Children(func() {
		ui.Text(c, e.Label()).Bold()
		if !loaded {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Spinner(c)
				ui.Text(c, "Loading…").TextColor(t.TextMuted)
			})
			return
		}
		for _, d := range clients {
			ui.Row(c.Key(d.SessionID)).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Column(c).Grow(1).Gap(2).Children(func() {
					ui.Text(c, d.name()).SingleLine()
					ui.Text(c, d.details()).FontSize(12).TextColor(t.TextMuted).SingleLine()
				})
				if d.Current {
					ui.Badge(c, "This device")
					return
				}
				busy := a.settings.revoking[d.SessionID]
				if ui.Button(c, "Revoke").Disabled(busy || conn.Kind != session.Ready).Clicked() {
					a.revoke(e, d.SessionID)
				}
				if busy {
					ui.Spinner(c)
				}
			})
		}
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
		parts = append(parts, "Last seen "+at.Local().Format("Jan 2, 15:04"))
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

func (s *accessState) remove(sessionID string) {
	s.clients = slices.DeleteFunc(s.clients, func(d deviceSession) bool { return d.SessionID == sessionID })
}

const subscribeAuthAccessRPC = "subscribeAuthAccess"

// watchAccess follows the server's paired devices while settings are open.
// Each stream starts with a snapshot, so a reconnect replaces the list.
func (e *Env) watchAccess() {
	e.mu.Lock()
	defer e.mu.Unlock()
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
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.access.sub != nil {
		e.access.sub.Close()
	}
	e.access = accessState{}
}
