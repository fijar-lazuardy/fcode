package app

import (
	"encoding/json"
	"errors"
	"maps"
	"regexp"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/lokal/desktop/internal/session"
	"github.com/fijar-lazuardy/lokal/desktop/internal/state"
)

const (
	mcpPage    = "MCP servers"
	skillsPage = "Skills"

	mcpKey      = "mcpServers"
	skillsKey   = "disabledSkills"
	needsUpdate = "Update this server to use this."

	// skillsSearchFrom is how many skills get a field to find one.
	skillsSearchFrom = 9
)

// mcpServerName is McpServerName of packages/contracts/src/agentTools.ts.
var mcpServerName = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,47}$`)

// mcpForm is the MCP server being added or edited.
type mcpForm struct {
	env, editing    string // editing is empty for a new server
	name            *ui.Signal[string]
	kind            *ui.Signal[int] // 0 a command, 1 a URL
	command, url    *ui.Signal[string]
	args            []*mcpArg
	variables       []*mcpVariable // of a command
	headers         []*mcpVariable // of a URL
	enabled         bool
	rows            int // numbers the rows added, which keys them
	err             string
	sending, closed bool
}

type mcpArg struct {
	id   int
	text *ui.Signal[string]
}

type mcpVariable struct {
	id          int
	name, value *ui.Signal[string]
	secret      *ui.Signal[bool]
	saved       bool // the server keeps a value it does not send
	storedAs    json.RawMessage
}

func (f *mcpForm) addArg(text string) {
	f.rows++
	f.args = append(f.args, &mcpArg{id: f.rows, text: ui.NewSignal(text)})
}

func (f *mcpForm) newVariable(v state.MCPVariable) *mcpVariable {
	f.rows++
	return &mcpVariable{id: f.rows, name: ui.NewSignal(v.Name), value: ui.NewSignal(v.Value), secret: ui.NewSignal(v.Sensitive), saved: v.ValueRedacted, storedAs: v.StoredAs}
}

func newMCPForm(env, name string, server state.MCPServer) *mcpForm {
	t := server.Transport
	f := &mcpForm{env: env, editing: name, enabled: server.Enabled, name: ui.NewSignal(name), kind: ui.NewSignal(0), command: ui.NewSignal(t.Command), url: ui.NewSignal(t.URL)}
	if name == "" {
		f.enabled = true
	}
	if t.Type == state.MCPHTTP {
		f.kind.Set(1)
	}
	for _, arg := range t.Args {
		f.addArg(arg)
	}
	for _, v := range t.Env {
		f.variables = append(f.variables, f.newVariable(v))
	}
	for _, v := range t.Headers {
		f.headers = append(f.headers, f.newVariable(v))
	}
	return f
}

// variableList reads the rows as the server takes them. A saved secret left
// empty stays, unless it went with its server, which is gone then.
func variableList(rows []*mcpVariable, what string, gone bool) ([]state.MCPVariable, error) {
	var out []state.MCPVariable
	seen := map[string]bool{}
	for _, r := range rows {
		name, value, secret := strings.TrimSpace(r.name.Peek()), r.value.Peek(), r.secret.Peek()
		if name == "" {
			if value == "" {
				continue
			}
			return nil, errors.New("Name every " + what + ".")
		}
		if seen[name] {
			return nil, errors.New(name + " is there twice.")
		}
		seen[name] = true
		v := state.MCPVariable{Name: name, Value: value, Sensitive: secret, StoredAs: r.storedAs}
		if r.saved && value == "" {
			if gone {
				return nil, errors.New("Enter the value of " + name + " again. It was deleted with the server.")
			}
			if !secret {
				return nil, errors.New("Enter a value to store " + name + " as plain text.")
			}
			v.ValueRedacted = true
		}
		out = append(out, v)
	}
	return out, nil
}

// server is the form as a server, and the name it goes by. taken are the
// names in use.
func (f *mcpForm) server(taken map[string]state.MCPServer) (string, state.MCPServer, error) {
	server := state.MCPServer{Enabled: f.enabled}
	name := f.editing
	_, there := taken[name]
	gone := name != "" && !there
	if name == "" {
		name = strings.TrimSpace(f.name.Peek())
		if _, used := taken[name]; used {
			return "", server, errors.New("There is a server called " + name + " already.")
		}
		if !mcpServerName.MatchString(name) || name == "t3-code" || name == "t3-code-direct" {
			return "", server, errors.New("A name is up to 48 small letters, digits, - and _, starting with a letter. t3-code is taken.")
		}
	}
	var err error
	t := &server.Transport
	if f.kind.Peek() == 1 {
		t.Type, t.URL = state.MCPHTTP, strings.TrimSpace(f.url.Peek())
		lower := strings.ToLower(t.URL)
		if !strings.HasPrefix(lower, "http://") && !strings.HasPrefix(lower, "https://") || strings.ContainsAny(t.URL, " \t") {
			return "", server, errors.New("Enter a URL that starts with http:// or https://.")
		}
		t.Headers, err = variableList(f.headers, "header", gone)
		return name, server, err
	}
	t.Type, t.Command = state.MCPStdio, strings.TrimSpace(f.command.Peek())
	if t.Command == "" {
		return "", server, errors.New("Enter the command that starts the server.")
	}
	for _, arg := range f.args {
		if text := arg.text.Peek(); text != "" {
			t.Args = append(t.Args, text)
		}
	}
	t.Env, err = variableList(f.variables, "variable", gone)
	return name, server, err
}

func (a *App) saveMCPForm(e *Env, f *mcpForm) {
	if f.sending || e.saving[mcpKey] {
		return
	}
	e.lock()
	name, server, err := f.server(e.config.MCPServers)
	e.unlock()
	if err != nil {
		f.err = err.Error()
		return
	}
	f.err, f.sending = "", true
	a.changeSettings(e, mcpKey, state.MCPPatch(name, &server), func(err error) {
		f.sending = false
		switch {
		case err != nil:
			f.err = "Not saved: " + friendly(err)
		case a.settings.mcp == f:
			a.settings.mcp = nil
		}
	})
}

// toolsPage is a settings page about agents' tools, one part per server. A
// server too old for them says so.
func (a *App) toolsPage(view func(e *Env)) {
	muted := s.TextColor(s.Palette.TextMuted)
	a.eachEnv(func(e *Env) {
		ready := live(a, func() bool { return e.conn.Kind == session.Ready && e.config.SettingsSeq > 0 })
		ui.Show(ready, func() {
			ui.Show(live(a, func() bool { return e.config.AgentTools }), func() { view(e) }, func() {
				serverHeading(e, nil)
				settingsCard(func() {
					ui.Text(needsUpdate).Style(textControl, muted, s.Padding(12, 0))
				})
			})
		}, func() {
			serverHeading(e, nil)
			settingsCard(func() {
				ui.Text(live(a, func() string {
					return connectionStatus(e.conn) + " · These settings are on the server. They show once it is connected."
				})).Style(textControl, muted, s.Padding(12, 0))
			})
		})
	})
}

func (a *App) mcpSettings() {
	a.toolsPage(a.mcpServers)
	a.mcpFormDialog()
}

func (a *App) mcpServers(e *Env) {
	r := setting{e: e, key: mcpKey, title: "MCP servers"}
	off := a.settingOff(r)
	locked := live(a, func() bool { return r.locked() })
	names := live(a, func() []string { return slices.Sorted(maps.Keys(e.config.MCPServers)) })

	serverHeading(e, func() {
		ui.Show(func() bool { return !locked() }, func() {
			normalButton("Add server", withIcon(iconPlus)).Label("Add server to " + e.Label()).Disabled(off).OnClick(a.do(func() {
				a.settings.mcp, a.settings.confirmRemove = newMCPForm(e.ID(), "", state.MCPServer{}), ""
			}))
		})
	})
	a.settingNotes(r)
	ui.Show(func() bool { return len(names()) > 0 }, func() {
		settingsCard(func() {
			ui.For(names, func(name string) string { return name }, func(name string) {
				first := func() bool { all := names(); return len(all) > 0 && all[0] == name }
				dividedUnlessFirst(first, func() {
					a.mcpRow(e, name, off, locked)
				})
			})
		})
	}, func() {
		settingsCard(func() {
			ui.Text("None yet.").Style(textControl, s.TextColor(s.Palette.TextMuted), s.Padding(12, 0))
		})
	})
}

func (a *App) mcpFormDialog() {
	c := ui.Current()
	open := ui.NewSignal(false)
	active := live(a, func() *mcpForm { return a.settings.mcp })
	ui.Watch(func() bool { return active() != nil }, func(now, _ bool) { open.Set(now) })
	ui.Watch(open.Get, func(now, was bool) {
		if was && !now && a.settings.mcp != nil {
			a.settings.mcp = nil
			c.Post(a.changed)
		}
	})
	title := live(a, func() string {
		f := a.settings.mcp
		if f == nil {
			return "MCP server"
		}
		if f.editing != "" {
			return "Edit " + f.editing
		}
		if e := a.env(f.env); e != nil {
			return "Add an MCP server to " + e.Label()
		}
		return "Add an MCP server"
	})
	dialog(open, title, func() {
		ui.DynamicOn(active, func(f *mcpForm) {
			if f == nil {
				return
			}
			e := a.env(f.env)
			if e == nil {
				return
			}
			off := a.settingOff(setting{e: e, key: mcpKey, title: "MCP servers"})
			a.mcpFormFields(e, f, off)
		})
	}, func() {
		f := a.settings.mcp
		if f == nil {
			return
		}
		e := a.env(f.env)
		if e == nil {
			return
		}
		off := a.settingOff(setting{e: e, key: mcpKey, title: "MCP servers"})
		quietButton("Cancel").OnClick(a.do(func() { a.settings.mcp = nil }))
		mainButton("Save server").Disabled(off).OnClick(a.do(func() { a.saveMCPForm(e, f) }))
	})
}

func (a *App) mcpRow(e *Env, name string, off, locked func() bool) {
	get := func() state.MCPServer { return e.config.MCPServers[name] }
	summary := live(a, func() string {
		t := get().Transport
		if t.Type == state.MCPHTTP {
			return "URL · " + t.Target()
		}
		return "Command · " + t.Target()
	})
	ui.Row().Style(s.Wrap(true), s.GapX(16), s.GapY(8), s.Padding(12, 0), s.Align(s.Center)).Children(func() {
		ui.Column().Style(s.Grow(1), s.Basis(160), s.MinWidth(0), s.Gap(4)).Children(func() {
			ui.Text(name).Style(textBody, s.SingleLine(true))
			ui.Text(summary).Style(textSmall, s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
		})
		ui.Row().Style(s.Gap(8), s.Align(s.Center), s.NoShrink(true)).Children(func() {
			iconButton(iconPencil, "Edit "+name).Disabled(off).OnClick(a.do(func() {
				e.lock()
				server := e.config.MCPServers[name]
				e.unlock()
				a.settings.mcp, a.settings.confirmRemove = newMCPForm(e.ID(), name, server), ""
			}))
			ui.Show(func() bool { return !locked() }, func() {
				iconButton(iconX, "Remove "+name+"…").Disabled(off).OnClick(a.do(func() {
					a.askDelete("Remove "+name+"?", "Remove "+name+"? Its saved secrets are deleted too.", "Remove "+name+" for good", off, func() {
						a.saveSetting(setting{e: e, key: mcpKey, title: name}, state.MCPPatch(name, nil), nil)
					}).closeWhen(func() bool {
						if a.unpaired(e) {
							return true
						}
						_, ok := e.config.MCPServers[name]
						return !ok
					})
				}))
			})
			on := ui.NewSignal(false)
			enabled := live(a, func() bool { return get().Enabled })
			ui.Watch(enabled, func(now, _ bool) { on.Set(now) })
			toggle(on).Label("Use " + name).Disabled(off).OnChange(a.do(func() {
				e.lock()
				server := get()
				e.unlock()
				server.Enabled = on.Peek()
				r := setting{e: e, key: mcpKey, title: name}
				a.saveSetting(r, state.MCPPatch(name, &server), func(error) {
					e.lock()
					defer e.unlock()
					on.Set(get().Enabled)
				})
			}))
		})
	})
}

func (a *App) mcpFormFields(e *Env, f *mcpForm, off func() bool) {
	save := a.do(func() { a.saveMCPForm(e, f) })
	failed := live(a, func() string { return f.err })
	busy := func() bool { return off() }
	label := func(text string) {
		ui.Text(text).Style(textBody, semibold)
	}
	ui.Column().Style(s.Gap(12)).Children(func() {
		if f.editing == "" {
			ui.Column().Style(s.Gap(4)).Children(func() {
				label("Name")
				textField(f.name).Placeholder("github").OnSubmit(save).Label("Server name").Disabled(busy)
			})
		} else {
			gone := live(a, func() bool { _, there := e.config.MCPServers[f.editing]; return !there })
			ui.Show(gone, func() {
				ui.Text("This server was removed while you edited it. Saving adds it again.").Style(textSmall, s.TextColor(s.Palette.Warning))
			})
		}
		ui.Column().Style(s.Gap(4)).Children(func() {
			label("Runs as")
			ui.Row().Children(func() { joined("Reached by", f.kind, "Command", "URL") })
		})
		ui.DynamicOn(f.kind.Get, func(kind int) {
			if kind == 1 {
				ui.Column().Style(s.Gap(4)).Children(func() {
					label("URL")
					textField(f.url).Placeholder("https://example.com/mcp").OnSubmit(save).Label("Server URL").Disabled(busy)
				})
				ui.Column().Style(s.Gap(8)).Children(func() {
					label("Headers")
					a.mcpVariables(f, &f.headers, "Header", "Authorization", busy, save)
				})
				return
			}
			ui.Column().Style(s.Gap(4)).Children(func() {
				label("Command")
				textField(f.command).Placeholder("npx").OnSubmit(save).Label("Command to run").Disabled(busy)
			})
			ui.Column().Style(s.Gap(8)).Children(func() {
				label("Arguments, one in each field")
				a.mcpArgs(f, busy, save)
			})
			ui.Column().Style(s.Gap(8)).Children(func() {
				label("Environment variables")
				a.mcpVariables(f, &f.variables, "Variable", "API_TOKEN", busy, save)
			})
		})
		ui.Show(func() bool { return failed() != "" }, func() {
			ui.Text(failed).Role(ui.RoleAlert).Style(textSmall, s.TextColor(s.Palette.Danger))
		})
	})
}

func (a *App) mcpArgs(f *mcpForm, off func() bool, save func()) {
	ui.For(live(a, func() []*mcpArg { return slices.Clone(f.args) }), func(r *mcpArg) int { return r.id }, func(r *mcpArg) {
		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			textField(r.text).OnSubmit(save).Label("Argument").Disabled(off).Style(s.Grow(1), s.Basis(0), s.MinWidth(0))
			iconButton(iconX, "Remove argument").OnClick(a.do(func() {
				f.args = slices.DeleteFunc(f.args, func(o *mcpArg) bool { return o == r })
			}))
		})
	})
	ui.Row().Children(func() {
		normalButton("Add argument").Disabled(off).OnClick(a.do(func() { f.addArg("") }))
	})
}

func (a *App) mcpVariables(f *mcpForm, rows *[]*mcpVariable, what, example string, off func() bool, save func()) {
	lower := strings.ToLower(what)
	ui.For(live(a, func() []*mcpVariable { return slices.Clone(*rows) }), func(r *mcpVariable) int { return r.id }, func(r *mcpVariable) {
		ui.Row().Style(s.Wrap(true), s.Gap(8), s.GapY(8), s.Align(s.Center)).Children(func() {
			// A saved secret is found by its name, so that stays.
			if r.saved {
				ui.Text(r.name.Peek()).Style(s.Grow(1), s.Basis(130), s.MinWidth(0), s.SingleLine(true))
			} else {
				textField(r.name).Placeholder(example).OnSubmit(save).Label(what+" name").Disabled(off).Style(s.Grow(1), s.Basis(130), s.MinWidth(0))
			}
			ui.DynamicOn(r.secret.Get, func(secret bool) {
				placeholder := "Value"
				if r.saved && secret {
					placeholder = "Saved. Blank keeps it"
				}
				textField(r.value).Password(secret).Placeholder(placeholder).OnSubmit(save).Label(what+" value").Disabled(off).
					Style(s.Grow(2), s.Basis(160), s.MinWidth(0))
			})
			ui.Row().Style(s.Gap(8), s.Align(s.Center), s.NoShrink(true)).Children(func() {
				labelledToggle(r.secret, "Secret").Disabled(off)
				iconButton(iconX, "Remove "+lower).OnClick(a.do(func() {
					*rows = slices.DeleteFunc(*rows, func(o *mcpVariable) bool { return o == r })
				}))
			})
		})
	})
	ui.Row().Children(func() {
		normalButton("Add " + lower).Disabled(off).OnClick(a.do(func() {
			*rows = append(*rows, f.newVariable(state.MCPVariable{Sensitive: true}))
		}))
	})
}

// listedSkill is a skill by the name agents call it with, which is what is
// switched off.
type listedSkill struct {
	name, about string
	providers   []string // who has it
	hides       bool     // one of them can keep it from its agents
}

func listedSkills(c *state.Config) []listedSkill {
	found := map[string]*listedSkill{}
	get := func(name string) *listedSkill {
		if found[name] == nil {
			found[name] = &listedSkill{name: name}
		}
		return found[name]
	}
	for _, p := range c.Providers {
		for _, sk := range p.Skills {
			l := get(sk.Name)
			l.about = firstNonEmpty(l.about, sk.ShortDescription, sk.Description)
			if who := driverName(p.Driver); !slices.Contains(l.providers, who) {
				l.providers = append(l.providers, who)
			}
			l.hides = l.hides || state.HidesSkills(p.Driver)
		}
	}
	for _, name := range c.DisabledSkills {
		for listed := range found {
			if strings.EqualFold(listed, name) {
				name = listed
			}
		}
		get(name).hides = true // so that it can be brought back
	}
	var out []listedSkill
	for _, name := range slices.Sorted(maps.Keys(found)) {
		out = append(out, *found[name])
	}
	return out
}

func (a *App) skillSettings() {
	a.toolsPage(a.skillList)
}

func (a *App) skillList(e *Env) {
	r := setting{e: e, key: skillsKey, title: "Skills"}
	off := a.settingOff(r)
	all := live(a, func() []listedSkill { return listedSkills(&e.config) })
	query := a.settings.skillQuery
	shown := func() []string {
		q := strings.TrimSpace(query.Get())
		var names []string
		for _, sk := range all() {
			if containsFold(sk.name, q) {
				names = append(names, sk.name)
			}
		}
		return names
	}
	serverHeading(e, nil)
	a.settingNotes(r)
	ui.Show(func() bool { return len(all()) >= skillsSearchFrom }, func() {
		ui.Column().Style(s.Margin(0, 0, 8, 0)).Children(func() {
			searchField(query).Placeholder("Find a skill").Label("Find a skill on " + e.Label())
		})
	})
	ui.Show(func() bool { return len(shown()) > 0 }, func() {
		settingsCard(func() {
			ui.For(shown, func(name string) string { return name }, func(name string) {
				get := func() listedSkill {
					if i := slices.IndexFunc(all(), func(l listedSkill) bool { return l.name == name }); i >= 0 {
						return all()[i]
					}
					return listedSkill{name: name}
				}
				who := func() string {
					sk := get()
					switch {
					case len(sk.providers) == 0:
						return "No provider has it now"
					case !sk.hides:
						return strings.Join(sk.providers, ", ") + " · can't be switched off"
					}
					return strings.Join(sk.providers, ", ")
				}
				dividedUnlessFirst(func() bool { names := shown(); return len(names) > 0 && names[0] == name }, func() {
					ui.Row().Style(s.Gap(12), s.Padding(12, 0), s.Align(s.Center)).Children(func() {
						ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(4)).Children(func() {
							ui.Text(name).Style(textBody, s.SingleLine(true))
							ui.Show(func() bool { return get().about != "" }, func() {
								ui.Text(func() string { return get().about }).Style(textSmall, s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
							})
							ui.Text(who).Style(textSmall, s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
						})
						on := ui.NewSignal(true)
						visible := live(a, func() bool { return !e.config.SkillDisabled(name) })
						ui.Watch(visible, func(now, _ bool) { on.Set(now) })
						toggle(on).Label("Use skill " + name).Disabled(func() bool { return off() || !get().hides }).OnChange(a.do(func() {
							e.lock()
							patch := e.config.DisabledSkillsPatch(name, !on.Peek())
							e.unlock()
							a.saveSetting(setting{e: e, key: skillsKey, title: name}, patch, func(error) {
								e.lock()
								defer e.unlock()
								on.Set(!e.config.SkillDisabled(name))
							})
						}))
					})
				})
			})
		})
	}, func() {
		settingsCard(func() {
			ui.Text(func() string {
				if len(all()) == 0 {
					return "Its providers report no skills."
				}
				return "No skill has that name."
			}).Style(textControl, s.TextColor(s.Palette.TextMuted), s.Padding(12, 0))
		})
	})
}

// projectTools switches the server's MCP servers on or off for one project.
func (a *App) projectTools(e *Env, id string, off func() bool) {
	pg := a.projectPage
	names := live(a, func() []string {
		if !e.config.AgentTools {
			return nil
		}
		return e.config.ProjectMCPNames(id)
	})
	ui.Show(func() bool { return len(names()) > 0 }, func() {
		sectionHeading("MCP servers", nil)
		settingsCard(func() {
			ui.For(names, func(name string) string { return name }, func(name string) {
				first := func() bool { all := names(); return len(all) > 0 && all[0] == name }
				dividedUnlessFirst(first, func() { a.projectMCPRow(e, id, name, off) })
			})
		})
		text := live(a, func() string { return pg.toolsErr })
		ui.Show(func() bool { return text() != "" }, func() {
			ui.Text(text).Role(ui.RoleAlert).Style(textSmall, s.TextColor(s.Palette.Danger), s.Margin(8, 0, 0, 0))
		})
	})
}

func (a *App) projectMCPRow(e *Env, id, name string, off func() bool) {
	pg := a.projectPage
	locked := live(a, func() bool { return e.config.Policy.Locks(mcpKey) })
	disabled := func() bool { return off() || locked() }
	// A server only this project has can't follow the server.
	shared := ui.Untrack(live(a, func() bool { _, ok := e.config.MCPServers[name]; return ok }))
	labels := []string{sameAsServerLabel, "On", "Off"}
	if !shared {
		labels = labels[1:]
	}
	first := 3 - len(labels)
	choiceIdx := live(a, func() int {
		switch own := e.config.ProjectMCP(id, name); {
		case own == nil:
			return 0
		case own.Enabled:
			return 1
		}
		return 2
	})
	open := pg.cleanupMenus["mcp/"+name]
	if open == nil {
		open = ui.NewSignal(false)
		pg.cleanupMenus["mcp/"+name] = open
	}
	detail := live(a, func() string {
		if e.config.ProjectMCP(id, name) != nil {
			return "Only for this project."
		}
		if e.config.MCPServers[name].Enabled {
			return "Same as the server: on."
		}
		return "Same as the server: off."
	})
	shown := func() string {
		idx := max(0, choiceIdx()-first)
		if idx >= len(labels) {
			return labels[0]
		}
		return labels[idx]
	}
	ui.Row().Style(s.Wrap(true), s.GapX(16), s.GapY(8), s.Padding(12, 0), s.Align(s.Center)).Children(func() {
		ui.Column().Style(s.Grow(1), s.Basis(140), s.MinWidth(0), s.Gap(4)).Children(func() {
			ui.Text(name).Style(textBody, s.SingleLine(true))
			ui.Text(detail).Style(textSmall, s.TextColor(s.Palette.TextMuted))
			a.projectLockNote(e, mcpKey)
		})
		b := projectDropdownTrigger(func() string { return "Project MCP server: " + name + ": " + shown() }, open, disabled, func() {
			ui.Text(shown).Style(textControl, s.SingleLine(true), s.MinWidth(0), s.Shrink(1))
		})
		choicePanel(b, open, projectDropdownWidth, ui.Placement{Align: s.End, Offset: 6}, "", func() []choice {
			var out []choice
			for i, label := range labels {
				want := i + first
				out = append(out, choice{
					key:    "mcp-override-" + label,
					label:  label,
					chosen: func() bool { return choiceIdx() == want },
					pick: a.do(func() {
						open.Set(false)
						if want == ui.Untrack(choiceIdx) {
							return
						}
						var enabled *bool
						if want > 0 {
							on := want == 1
							enabled = &on
						}
						e.lock()
						patch := e.config.ProjectMCPPatch(id, name, enabled)
						e.unlock()
						a.updateProjectSetting(e, id, patch, &pg.toolsErr, nil)
					}),
				})
			}
			return out
		})
	})
}
