package app

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/lokal/desktop/internal/state"
)

const providersPage = "Providers"

// providersForm is what is open on the Providers page.
type providersForm struct {
	open        string // the provider whose details show, as providerKey
	models      bool   // its models show too
	query       *ui.Signal[string]
	confirm     string // what of the open one, or of the switch pressed, waits for a second click, as confirmKey
	add         *providerForm
	signIn      *providerSignIn
	envForm     *envVarForm
	modelForm   *customModelForm
	acpBrowser  *acpRegistryBrowser
	acpPrepBusy bool
	acpPrepMsg  string
	acpPrepErr  string
	secretDraft map[string]*ui.Signal[string]
}

type providerForm struct {
	e            *Env
	driver, name *ui.Signal[string]
	err          string
}

// What confirm asks about.
const (
	confirmOff     = "off "
	confirmRemove  = "remove "
	confirmSignOut = "sign out "
)

func providerKey(e *Env, id string) string { return e.ID() + "/" + id }

// providerDriver is what this client knows of a kind of provider: its name as
// in packages/client-runtime/src/providerClients.ts, and which settings of its
// config are offered. A driver missing here only gets a name and a switch.
type providerDriver struct {
	name    string
	command string // the program it runs when no path is set; empty offers no path
	home    string // its usual home folder; empty offers none
	homeEnv string
	login   string // arguments of the program that sign in
}

var providerDrivers = map[string]providerDriver{
	"codex":       {"Codex", "codex", "~/.codex", "CODEX_HOME", "login"},
	"claudeAgent": {"Claude", "claude", "~/.claude", "CLAUDE_CONFIG_DIR", "auth login"},
	"cursor":      {name: "Cursor"},
	"grok":        {name: "Grok", command: "grok", login: "login"},
	"fx":          {name: "fx", command: "fx", login: "login"},
	"opencode":    {name: "OpenCode", command: "opencode"},
	"antigravity": {name: "Antigravity", command: "Automatic"},
	"kiro":        {name: "Kiro", command: "kiro-cli", login: "login"},
	"muse":        {name: "Muse Code", command: "muse", login: "login"},
	"pi":          {name: "Pi", command: "pi"},
	"acpRegistry": {name: "ACP agent"},
}

func driverName(driver string) string { return firstNonEmpty(providerDrivers[driver].name, driver) }

func instanceName(i state.Instance) string {
	return firstNonEmpty(i.DisplayName, i.Status.DisplayName, driverName(i.Driver))
}

var plainPath = regexp.MustCompile(`^[\w./~+-]+$`)

func shellQuote(path string) string {
	if plainPath.MatchString(path) {
		return path
	}
	quote := func(t string) string { return "'" + strings.ReplaceAll(t, "'", `'\''`) + "'" }
	if rest, ok := strings.CutPrefix(path, "~/"); ok {
		return "~/" + quote(rest)
	}
	return quote(path)
}

// managedCodex reports a Codex whose program and folder the server looks after.
func managedCodex(i state.Instance) bool {
	return i.Driver == "codex" && i.Setting("setupMode") == "managed"
}

// loginCommand signs the provider in where the server runs, "" when there is
// no command for that.
func loginCommand(i state.Instance) string {
	d := providerDrivers[i.Driver]
	if d.login == "" || managedCodex(i) {
		return ""
	}
	command := shellQuote(firstNonEmpty(i.Setting("binaryPath"), d.command)) + " " + d.login
	// Codex keeps the sign-in of an account in its shadow home, if it has one.
	if home := firstNonEmpty(i.Setting("shadowHomePath"), i.Setting("homePath")); home != "" && d.homeEnv != "" {
		command = d.homeEnv + "=" + shellQuote(home) + " " + command
	}
	return command
}

func checkingInstance(i state.Instance) bool { return i.Checking() || uncheckedProvider(i.Status) }

// instanceProblem is what keeps the provider from working, none when it is off
// or the server has yet to look at it.
func instanceProblem(i state.Instance) pageNotice {
	if !i.Enabled || checkingInstance(i) {
		return pageNotice{}
	}
	return providerProblem(i.Status)
}

func instanceStatus(i state.Instance) string {
	word := "Ready"
	p := i.Status
	if n := instanceProblem(i); n.title != "" {
		word = strings.TrimPrefix(strings.TrimPrefix(n.title, p.Name()), " is")
		word = strings.TrimSpace(word)
		word = strings.ToUpper(word[:1]) + word[1:]
	} else if !i.Enabled {
		word = "Turned off"
	} else if checkingInstance(i) {
		return "Checking…"
	} else if p.Auth.Status == "authenticated" {
		word = "Signed in"
	}
	if v := p.CLIVersion(); v != "" && p.Installed {
		if v[0] >= '0' && v[0] <= '9' {
			v = "v" + v
		}
		word += " · " + v
	}
	return word
}

// workingWith counts the threads shown as running on the provider. Called with e locked.
func (e *Env) workingWith(id string) int {
	n := 0
	for _, t := range e.shell.Threads {
		if isRunning(t) && t.ProviderInstanceID == id {
			n++
		}
	}
	return n
}

func threadsWorking(n int) string {
	if n == 1 {
		return "1 thread is working with it now"
	}
	return fmt.Sprintf("%d threads are working with it now", n)
}

// providerSetting is a part of a provider. The server takes a provider whole,
// so its parts share a key up to the dot and are saved one after the other.
func (a *App) providerSetting(e *Env, id, field, title string) setting {
	return setting{e: e, key: "providerInstances/" + id + "." + field, within: "providerInstances." + id, title: title}
}

// changeInstance sends a change of one provider (ProviderInstanceMutation in
// packages/contracts/src/providerInstance.ts).
func (a *App) changeInstance(e *Env, id string, mutation map[string]any, done func(error)) {
	mutation["instanceId"] = id
	a.updateSettings(e, "providerInstances/"+id, map[string]any{"patch": map[string]any{}, "providerInstanceMutation": mutation}, done)
}

func (a *App) editInstance(e *Env, id string, fields, config map[string]any, done func(error)) {
	e.lock()
	instance, err := e.config.InstanceWith(id, fields, config)
	e.unlock()
	if err != nil {
		done(err)
		return
	}
	a.changeInstance(e, id, map[string]any{"operation": "upsert", "instance": instance}, done)
}

func (a *App) enableInstance(e *Env, id string, on bool, done func(error)) {
	r := a.providerSetting(e, id, "enabled", instanceName(a.instance(e, id)))
	r.send = func(_ map[string]any, done func(error)) {
		var config map[string]any
		if on {
			config = map[string]any{"enabled": nil} // an older switch, which would keep it off
		}
		a.editInstance(e, id, map[string]any{"enabled": on}, config, done)
	}
	a.saveSetting(r, nil, done)
}

// instance is for handlers; bindings read e.config themselves.
func (a *App) instance(e *Env, id string) state.Instance {
	e.lock()
	defer e.unlock()
	return e.config.Instance(id)
}

func (a *App) refreshProviders(e *Env) {
	const key = "refresh providers"
	if e.saving[key] {
		return
	}
	e.saving[key], a.settings.err = true, ""
	later(a, func(ctx context.Context) (struct{}, error) {
		// The results come on the config stream.
		_, err := e.backend.Call(ctx, "server.refreshProviders", map[string]any{"refreshModels": true, "reloadSecrets": true, "omitProviders": true})
		return struct{}{}, err
	}, func(_ struct{}, err error) {
		delete(e.saving, key)
		if err == nil {
			return
		}
		failed := "The providers of " + e.Label() + " were not checked: " + friendly(err)
		if a.page == pageSettings && a.settings.page == providersPage {
			a.settings.err = failed
		} else {
			a.fail(failed)
		}
	})
}

func (a *App) providerSettings() {
	a.eachServer(func(e *Env) {
		checking := live(a, func() bool { return e.saving["refresh providers"] })
		form := live(a, func() *providerForm {
			if f := a.settings.providers.add; f != nil && f.e == e {
				return f
			}
			return nil
		})
		add := setting{e: e, key: "providerInstances", title: "Add provider"}
		off := a.settingOff(add)
		acpBrowser := live(a, func() *acpRegistryBrowser {
			if b := a.settings.providers.acpBrowser; b != nil && b.e == e {
				return b
			}
			return nil
		})
		allowsACP := live(a, func() bool { return e.config.Policy.AllowsDriver("acpRegistry") })
		serverHeading(e, func() {
			ui.Show(checking, func() { ui.Spinner() })
			quietButton("Check again", withIcon(iconRefresh)).Label("Check the providers of " + e.Label() + " again").Disabled(checking).
				OnClick(a.do(func() { a.refreshProviders(e) }))
			ui.Show(allowsACP, func() {
				normalButton("Browse ACP registry").Label("Browse ACP registry on " + e.Label()).
					Disabled(func() bool { return off() || acpBrowser() != nil }).
					OnClick(a.do(func() { a.openAcpBrowser(e) }))
			})
			normalButton("Add provider", withIcon(iconPlus)).Label("Add provider to " + e.Label()).
				Disabled(func() bool { return off() || form() != nil }).
				OnClick(a.do(func() { a.openProviderForm(e) }))
		})
		settingsCard(func() {
			ids := live(a, func() []string { return e.config.InstanceIDs() })
			ui.For(ids, func(id string) string { return id }, func(id string) {
				first := func() bool { all := ids(); return len(all) > 0 && all[0] == id }
				dividedUnlessFirst(first, func() { a.providerRow(e, id) })
			})
		})
		a.settingNotes(add)
		ui.DynamicOn(acpBrowser, func(b *acpRegistryBrowser) {
			if b != nil {
				a.acpRegistryBrowserView(b, off)
			}
		})
	})
	a.providerAddDialog()
}

func (a *App) providerAddDialog() {
	c := ui.Current()
	open := ui.NewSignal(false)
	active := live(a, func() *providerForm { return a.settings.providers.add })
	ui.Watch(func() bool { return active() != nil }, func(now, _ bool) { open.Set(now) })
	ui.Watch(open.Get, func(now, was bool) {
		if was && !now && a.settings.providers.add != nil {
			a.settings.providers.add = nil
			c.Post(a.changed)
		}
	})
	title := live(a, func() string {
		if f := a.settings.providers.add; f != nil {
			return "Add a provider to " + f.e.Label()
		}
		return "Add provider"
	})
	dialog(open, title, func() {
		ui.DynamicOn(active, func(f *providerForm) {
			if f == nil {
				return
			}
			off := a.settingOff(setting{e: f.e, key: "providerInstances", title: "Add provider"})
			a.providerAddFields(f, off)
		})
	}, func() {
		f := a.settings.providers.add
		if f == nil {
			return
		}
		off := a.settingOff(setting{e: f.e, key: "providerInstances", title: "Add provider"})
		busy := func() bool {
			return off() || live(a, func() bool {
				for key := range f.e.saving {
					if strings.HasPrefix(key, "providerInstances/") {
						return true
					}
				}
				return false
			})()
		}
		quietButton("Cancel").OnClick(a.do(func() { a.settings.providers.add = nil }))
		mainButton("Add").Disabled(busy).OnClick(a.do(func() { a.addProvider(f) }))
	})
}

func (a *App) openProviderForm(e *Env) {
	e.lock()
	drivers := e.config.AddableDrivers()
	e.unlock()
	if len(drivers) == 0 {
		a.settings.err = e.Label() + " has no providers to add."
		return
	}
	a.settings.providers.add = &providerForm{e: e, driver: ui.NewSignal(drivers[0]), name: ui.NewSignal("")}
}

func (a *App) addProvider(f *providerForm) {
	e, driver, name := f.e, f.driver.Peek(), strings.TrimSpace(f.name.Peek())
	e.lock()
	id := e.config.NewInstanceID(driver, name)
	e.unlock()
	if name == "" {
		name = strings.TrimSpace(driverName(driver) + " " + strings.TrimPrefix(strings.TrimPrefix(id, driver), "_"))
	}
	instance := map[string]any{"driver": driver, "enabled": true, "displayName": name}
	if driver == "codex" {
		instance["config"] = map[string]any{"setupMode": "existing"}
	}
	f.err = ""
	a.changeInstance(e, id, map[string]any{"operation": "create", "instance": instance}, func(err error) {
		here := a.page == pageSettings && a.settings.providers.add == f
		switch {
		case err == nil && here:
			a.settings.providers.add = nil
			a.openProvider(providerKey(e, id))
		case err != nil && here:
			f.err = "Not added: " + friendly(err)
		case err != nil:
			a.fail(name + " was not added to " + e.Label() + ": " + friendly(err))
		}
	})
}

func (a *App) providerAddFields(f *providerForm, off func() bool) {
	busy := func() bool {
		return off() || live(a, func() bool {
			for key := range f.e.saving {
				if strings.HasPrefix(key, "providerInstances/") {
					return true
				}
			}
			return false
		})()
	}
	add := a.do(func() { a.addProvider(f) })
	ui.Column().Style(s.Gap(12)).Children(func() {
		ui.Column().Style(s.Gap(4)).Children(func() {
			ui.Text("Provider").Style(textBody, semibold)
			selectBox(f.driver, live(a, func() []string { return f.e.config.AddableDrivers() }), driverName).Label("Kind of provider").Disabled(busy)
		})
		ui.Column().Style(s.Gap(4)).Children(func() {
			ui.Text("Name").Style(textBody, semibold)
			textField(f.name).Placeholder("Name, such as Work").OnSubmit(add).Label("Name of the new provider").Disabled(busy)
		})
		ui.Text("Its program has to be on the server already. For a second account of Codex or Claude, give it a home folder of its own next, then sign in.").
			Style(textSmall, s.TextColor(s.Palette.TextMuted))
		failed := live(a, func() string { return f.err })
		ui.Show(func() bool { return failed() != "" }, func() {
			ui.Text(failed).Role(ui.RoleAlert).Style(textSmall, s.TextColor(s.Palette.Danger))
		})
	})
}

func (a *App) openProvider(key string) {
	p := &a.settings.providers
	p.open, p.models, p.confirm, p.query = key, false, "", ui.NewSignal("")
	p.envForm, p.modelForm = nil, nil
	p.acpPrepBusy, p.acpPrepMsg, p.acpPrepErr = false, "", ""
}

func (a *App) providerRow(e *Env, id string) {
	key := providerKey(e, id)
	get := func() state.Instance { return e.config.Instance(id) }
	text := func(fn func(i state.Instance) string) func() string {
		return live(a, func() string { return fn(get()) })
	}
	driver := ui.Untrack(text(func(i state.Instance) string { return i.Driver }))
	name, status := text(instanceName), text(instanceStatus)
	open := live(a, func() bool { return a.settings.providers.open == key })
	r := a.providerSetting(e, id, "enabled", "")

	ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Padding(8, 0)).Children(func() {
		listRow(func() string { return name() + ", " + status() }).Expanded(open).
			Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Padding(4, 8, 4, 0)).
			Children(func() {
				ui.Icon(iconChevron).Style(iconSize(12), s.NoShrink(true), s.TextColor(s.Palette.TextMuted),
					s.Rotate(func() float32 { return arrowAngle(open()) }))
				ui.Row().Style(s.Width(20), s.NoShrink(true), s.Justify(s.Center)).Children(func() { providerIcon(driver, driverName(driver), 16) })
				ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(4)).Children(func() {
					ui.Text(name).Style(textBody, s.SingleLine(true))
					ui.Row().Style(s.Gap(4), s.Align(s.Center)).Children(func() {
						dotColor := live(a, func() s.Color {
							i := get()
							if n := instanceProblem(i); n.title != "" {
								if n.blocking {
									return s.Palette.Danger
								}
								return s.Palette.Warning
							}
							if !i.Enabled || checkingInstance(i) {
								return pal.textFaint()
							}
							if i.Status.Auth.Status == "authenticated" {
								return s.Palette.Success
							}
							return pal.textFaint()
						})
						ui.Box().Style(s.Width(8), s.Height(8), s.Radius(999), s.NoShrink(true), s.Background(dotColor))
						ui.Text(status).Style(textSmall, s.SingleLine(true), s.TextColor(s.Palette.TextMuted))
					})
				})
			}).
			OnClick(a.do(func() {
				if open() {
					a.openProvider("")
				} else {
					a.openProvider(key)
				}
			}))
		// A provider the policy forbids can still be turned off.
		forbidden := live(a, func() bool { i := get(); return !i.Enabled && !e.config.Policy.AllowsDriver(i.Driver) })
		off := a.settingOff(r)
		enabled := live(a, func() bool { return get().Enabled })
		a.followSwitch(enabled, func() string { return "Use " + name() }, func() bool { return off() || forbidden() }, func(on bool, back func()) {
			a.settings.providers.confirm = ""
			if !on && ui.Untrack(live(a, func() int { return e.workingWith(id) })) > 0 {
				a.settings.providers.confirm = confirmOff + key
				back()
				return
			}
			a.enableInstance(e, id, on, func(error) { back() })
		})
	})
	a.settingNotes(r)
	a.providerConfirm(confirmOff+key, live(a, func() string {
		i, n := get(), e.workingWith(id)
		if n == 0 {
			return "Turn off " + instanceName(i) + "?"
		}
		return "Turn off " + instanceName(i) + "? " + threadsWorking(n) + ", which this stops. Threads that use it go on only once it is on again, or with another model."
	}), "Turn off", "Keep it on", a.settingOff(r), func() { a.enableInstance(e, id, false, nil) })
	ui.Show(open, func() {
		ui.Column().Style(s.Gap(4), s.Padding(4, 0, 12, 0)).Children(func() { a.providerDetails(e, id, driver) })
	})
}

// followSwitch is a switch that shows value. change hears it was pressed; back
// puts it at the value again, as when the change failed.
func (a *App) followSwitch(value func() bool, label func() string, off func() bool, change func(on bool, back func())) {
	on := ui.NewSignal(false)
	ui.Watch(value, func(now, _ bool) { on.Set(now) })
	toggle(on).Label(label).Disabled(off).OnChange(a.do(func() {
		change(on.Peek(), func() { on.Set(ui.Untrack(value)) })
	}))
}

// providerConfirm asks before something that stops work or cannot be undone.
func (a *App) providerConfirm(key string, question func() string, yes, no string, off func() bool, do func()) {
	ui.Show(live(a, func() bool { return a.settings.providers.confirm == key }), func() {
		ui.Column().Style(s.Gap(8), s.Padding(4, 0, 12, 0)).Children(func() {
			ui.Text(question).Role(ui.RoleAlert)
			buttonRow(func() {
				quietButton(no).OnClick(a.do(func() { a.settings.providers.confirm = "" }))
				// Turning off and signing out can be undone, so they are not red.
				confirm := normalButton[string]
				if yes == "Remove" || yes == "Reset" {
					confirm = finalDeleteButton[string]
				}
				confirm(yes).Disabled(off).OnClick(a.do(func() {
					a.settings.providers.confirm = ""
					do()
				}))
			})
		})
	})
}

func (a *App) providerDetails(e *Env, id, driver string) {
	key := providerKey(e, id)
	get := func() state.Instance { return e.config.Instance(id) }
	muted := s.Of(textSmall, s.TextColor(s.Palette.TextMuted))
	note := func(value func() string, look s.Attr) {
		ui.Show(func() bool { return value() != "" }, func() { ui.Text(value).Selectable().Style(look) })
	}

	ui.Column().Style(s.Gap(8)).Children(func() {
		note(live(a, func() string { return strings.ReplaceAll(instanceProblem(get()).detail, "`", "") }), s.Attr{})
		note(live(a, func() string {
			i := get()
			if !e.config.Policy.AllowsDriver(i.Driver) {
				return e.config.Policy.Organization + " does not allow " + driverName(i.Driver) + " on this server."
			}
			return ""
		}), muted)
		note(live(a, func() string {
			i := get()
			if auth := i.Status.Auth; i.Enabled && auth.Status == "authenticated" {
				return strings.Join(slices.DeleteFunc([]string{auth.Email, auth.Label}, func(t string) bool { return t == "" }), " · ")
			}
			return ""
		}), muted)
		command := live(a, func() string {
			if i := get(); instanceProblem(i).title != "" && i.Status.Installed && i.Status.Auth.Status == "unauthenticated" && !i.Status.Setup.CanAuthenticate {
				return loginCommand(i)
			}
			return ""
		})
		ui.Show(func() bool { return command() != "" }, func() {
			ui.Text("To sign in, run this on " + e.Label() + ", then check again:").Style(muted)
			ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Padding(4, 4, 4, 8), s.Radius(8), s.Background(s.Palette.SurfaceHover)).Children(func() {
				ui.Text(command).Selectable().Style(s.Font(monoFont), textSmall, s.Grow(1), s.Basis(0), s.MinWidth(0))
				iconButton(iconFile, "Copy command").OnClick(func() { a.copyText(ui.Untrack(command)) })
			})
		})
		guide := live(a, func() string {
			if i := get(); instanceProblem(i).title != "" && webURL(i.Status.Setup.DocumentationURL) {
				return i.Status.Setup.DocumentationURL
			}
			return ""
		})
		ui.Show(func() bool { return guide() != "" }, func() {
			ui.Row().Children(func() {
				normalButton("Setup guide").OnClick(func() { ui.Current().OpenURL(ui.Untrack(guide)) })
			})
		})
		a.providerSignInView(e, id)
	})

	stops := func(detail string) func() string {
		return live(a, func() string {
			if n := e.workingWith(id); n > 0 {
				return detail + " " + threadsWorking(n) + ". A change stops that."
			}
			return detail
		})
	}
	field := func(r setting, placeholder string, value func(i state.Instance) string, save func(text any, done func(error))) {
		r.send = func(patch map[string]any, done func(error)) {
			text := patch[r.key]
			if text == "" {
				text = nil
			}
			save(text, done)
		}
		a.settingText(r, placeholder, 1, func(c *state.Config) string { return value(c.Instance(id)) })
	}
	field(a.providerSetting(e, id, "displayName", "Name"), driverName(driver),
		func(i state.Instance) string { return i.DisplayName },
		func(text any, done func(error)) {
			a.editInstance(e, id, map[string]any{"displayName": text}, nil, done)
		})
	config := func(name, title, detail, placeholder string) {
		if placeholder == "" {
			return
		}
		r := a.providerSetting(e, id, name, title)
		r.detail = stops(detail)
		r.fixed = func(p *state.ManagedPolicy) bool { return p.LocksInstance(driver, "config."+name) }
		field(r, placeholder, func(i state.Instance) string { return i.Setting(name) },
			func(text any, done func(error)) { a.editInstance(e, id, nil, map[string]any{name: text}, done) })
	}
	d := providerDrivers[driver]
	ui.Show(live(a, func() bool { return !managedCodex(get()) }), func() {
		config("binaryPath", "Program", "Its path on the server. Empty for the usual one.", d.command)
		config("homePath", "Home folder", "Where it keeps its settings and account on the server. Empty for the usual one.", d.home)
	})
	a.providerDriverOptions(e, id, driver, stops)
	ui.Column().Style(s.Gap(12), s.Padding(4, 0)).Children(func() {
		a.providerEnvVars(e, id, driver)
		a.providerModels(e, id, driver)
		a.providerRemove(e, id, key)
	})
}

func (a *App) providerRemove(e *Env, id, key string) {
	r := a.providerSetting(e, id, "", "")
	off := a.settingOff(r)
	get := func() state.Instance { return e.config.Instance(id) }
	reset := ui.Untrack(live(a, func() bool { return get().ComesBack() }))
	action, yes := "Remove…", "Remove"
	if reset {
		action, yes = "Reset…", "Reset"
	}
	ui.Show(live(a, func() bool { return get().Configured }), func() {
		ui.Row().Children(func() {
			opener := normalButton[string]
			if !reset {
				opener = deleteButton[string]
			}
			opener(action).Label(live(a, func() string { return strings.TrimSuffix(action, "…") + " " + instanceName(get()) })).Disabled(off).
				OnClick(a.do(func() {
					e.lock()
					i := get()
					text := "Remove " + instanceName(i) + "? Its settings here, with any keys saved for it, are deleted. Its threads stay, but go on only with another model."
					if reset {
						text = "Put " + instanceName(i) + " back as the server ships it? Its name, paths and other settings, with any keys saved for it, are deleted."
					}
					if n := e.workingWith(id); n > 0 {
						text += " " + threadsWorking(n) + ", which this stops."
					}
					e.unlock()
					title := "Remove " + instanceName(i) + "?"
					if reset {
						title = "Reset " + instanceName(i) + "?"
					}
					a.askDelete(title, text, yes, off, func() {
						name := instanceName(a.instance(e, id))
						a.changeInstance(e, id, map[string]any{"operation": "remove"}, func(err error) {
							here := a.page == pageSettings && a.settings.page == providersPage
							switch {
							case err == nil && here:
								if a.settings.providers.open == key {
									a.openProvider("")
								}
							case err != nil:
								failed := name + " was not changed: " + friendly(err)
								if here {
									a.settings.failed[r.id()] = failed
								} else {
									a.fail(failed)
								}
							}
						})
					}).closeWhen(func() bool { return a.unpaired(e) || !e.config.Instance(id).Configured })
				}))
		})
		a.settingNotes(setting{e: e, key: r.key})
	})
}

// mostModels bounds the rows of a provider that offers hundreds of models.
const mostModels = 40

type providerModel struct {
	slug, name          string
	custom, first, last bool
}

func (a *App) providerModels(e *Env, id, driver string) {
	r := setting{e: e, key: "providerModels/" + id, within: "providerModelPreferences." + id, title: "Models"}
	off := a.settingOff(r)
	cmOff := a.settingOff(a.customModelSetting(e, id, driver))
	all := live(a, func() []state.Model { return e.config.ModelsInOrder(e.config.Instance(id).Status) })
	pending := live(a, func() []state.CustomModel {
		inst := e.config.Instance(id)
		var out []state.CustomModel
		for _, cm := range inst.CustomModels {
			if !slices.ContainsFunc(inst.Status.Models, func(m state.Model) bool { return m.Slug == cm.Slug }) {
				out = append(out, cm)
			}
		}
		return out
	})
	summary := live(a, func() string {
		models := e.config.Instance(id).Status.Models
		extra := len(pending())
		total := len(models) + extra
		hidden := 0
		for _, m := range models {
			if e.config.ModelHidden(id, m) {
				hidden++
			}
		}
		if hidden == 0 {
			return fmt.Sprintf("Models · %d", total)
		}
		return fmt.Sprintf("Models · %d of %d shown", total-hidden, total)
	})
	open := live(a, func() bool { return a.settings.providers.models })
	listRow(summary).Expanded(open).
		Style(s.Padding(4, 8)).
		Children(func() {
			ui.Text(summary).Style(s.Grow(1))
			ui.Icon(iconChevron).Style(iconSize(12), s.TextColor(s.Palette.TextMuted), s.Rotate(func() float32 { return arrowAngle(open()) }))
		}).
		OnClick(a.do(func() { a.settings.providers.models = !a.settings.providers.models }))
	a.settingNotes(r)
	ui.Show(open, func() {
		query := a.settings.providers.query
		search := func() string { return strings.ToLower(strings.TrimSpace(query.Get())) }
		matches := func() []providerModel {
			var out []providerModel
			inst := e.config.Instance(id)
			models, find := all(), search()
			for i, m := range models {
				if name := firstNonEmpty(m.Name, m.Slug); strings.Contains(strings.ToLower(name+" "+m.Slug), find) {
					out = append(out, providerModel{m.Slug, name, m.IsCustom || inst.HasCustomModel(m.Slug), i == 0, i == len(models)-1})
				}
			}
			return out
		}
		ui.Text("Hidden models are left out of the model pickers on all your devices. The order is the one they show in.").
			Style(textSmall, s.TextColor(s.Palette.TextMuted))
		ui.Show(func() bool { return len(all()) > 8 }, func() {
			findField(query).Placeholder("Search models").Label("Search models")
		})
		ui.Column().Children(func() {
			ui.For(func() []providerModel { m := matches(); return m[:min(len(m), mostModels)] },
				func(m providerModel) string { return m.slug },
				func(m providerModel) {
					ui.Row().Style(s.Gap(4), s.Align(s.Center), tall(32)).Children(func() {
						ui.Text(m.name).Style(s.SingleLine(true), s.Grow(1), s.Basis(0), s.MinWidth(0))
						ui.Show(func() bool { return search() == "" }, func() {
							move := func(icon *ui.SVG, label string, end bool, by int) {
								iconButton(icon, label).Disabled(func() bool { return off() || end }).OnClick(a.do(func() { a.moveModel(r, id, m.slug, by) }))
							}
							move(iconChevronUp, "Move "+m.name+" up", m.first, -1)
							move(iconChevron, "Move "+m.name+" down", m.last, 1)
						})
						if m.custom {
							ui.Text("Custom").Style(textSmall, s.TextColor(s.Palette.TextMuted))
							iconButton(iconX, "Remove "+m.name).Disabled(cmOff).OnClick(a.do(func() { a.removeCustomModel(e, id, driver, m.slug) }))
							return
						}
						shown := live(a, func() bool { return !e.config.ModelHidden(id, state.Model{Slug: m.slug}) })
						a.followSwitch(shown, func() string { return "Show " + m.name }, off, func(on bool, back func()) {
							change := map[string]any{"provider": id, "model": m.slug, "hidden": !on}
							a.saveSetting(r, map[string]any{"setModelsHidden": []any{change}}, func(error) { back() })
						})
					})
				})
			ui.For(pending, func(cm state.CustomModel) string { return cm.Slug }, func(cm state.CustomModel) {
				name := firstNonEmpty(cm.Name, cm.Slug)
				ui.Show(func() bool { return strings.Contains(strings.ToLower(name+" "+cm.Slug), search()) }, func() {
					ui.Row().Style(s.Gap(4), s.Align(s.Center), tall(32)).Children(func() {
						ui.Text(name).Style(s.SingleLine(true), s.Grow(1), s.Basis(0), s.MinWidth(0))
						ui.Text("Custom").Style(textSmall, s.TextColor(s.Palette.TextMuted))
						iconButton(iconX, "Remove "+name).Disabled(cmOff).OnClick(a.do(func() { a.removeCustomModel(e, id, driver, cm.Slug) }))
					})
				})
			})
		})
		more := func() int { return len(matches()) - mostModels }
		ui.Show(func() bool { return more() > 0 }, func() {
			ui.Text(func() string { return fmt.Sprintf("%d more. Search to find them.", more()) }).Style(textSmall, s.TextColor(s.Palette.TextMuted))
		})
		a.providerCustomModelEditor(e, id, driver)
	})
}

func (a *App) moveModel(r setting, id, slug string, by int) {
	r.e.lock()
	models := r.e.config.ModelsInOrder(r.e.config.Instance(id).Status)
	r.e.unlock()
	order := make([]string, len(models))
	for i, m := range models {
		order[i] = m.Slug
	}
	from := slices.Index(order, slug)
	if to := from + by; from >= 0 && to >= 0 && to < len(order) {
		order[from], order[to] = order[to], order[from]
		a.saveSetting(r, map[string]any{"setProviderModelOrder": map[string]any{"provider": id, "modelOrder": order}}, nil)
	}
}
