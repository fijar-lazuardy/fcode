package app

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/lokal/desktop/internal/session"
	"github.com/fijar-lazuardy/lokal/desktop/internal/state"
)

const (
	teamsPage      = "Teams"
	agentTeamsKey  = "agentTeams"
	defaultTeamKey = "defaultAgentTeamId"
	maxTeamName    = 80
)

var teamRoleText = map[string]struct{ title, detail string }{
	"research":       {"Research", "Finds files and facts. Can't change files."},
	"plan":           {"Planning", "Works out the steps and risks. Can't change files."},
	"implementation": {"Implementation", "Makes the changes."},
	"review":         {"Review", "Checks the changes. Can't change files."},
	"advisor":        {"Advisor", "Gives the lead a second opinion on hard decisions. Can't change files."},
}

// readOnlyDrivers are the providers whose adapters refuse a read-only thread's
// writes. The others may ask or go ahead (rewrite/11-agent-teams.md).
var readOnlyDrivers = []string{"claudeAgent", "codex", "antigravity", "opencode"}

var errTeamGone = errors.New("this team was deleted.")

// teamForm is the team that is open for editing.
type teamForm struct {
	open     string // environment id and team id
	removing bool
	notes    map[string]bool // roles whose instructions are shown
}

func (a *App) teamSettings() {
	ui.Text("A team is a lead, which you talk to, and the models it hands work to.").Style(s.TextColor(s.Palette.TextMuted))
	a.eachServer(func(e *Env) {
		ui.Show(live(a, func() bool { return e.config.HasAgentTeams() }), func() { a.envTeams(e) }, func() {
			ui.Text("This server doesn't know teams yet. Update it to use them.").Style(s.TextColor(s.Palette.TextMuted))
		})
	})
}

func (a *App) envTeams(e *Env) {
	r := setting{e: e, key: agentTeamsKey, title: "Teams"}
	off := a.settingOff(r)
	ids := live(a, func() []string {
		var out []string
		for _, t := range e.config.AgentTeams() {
			out = append(out, t.ID)
		}
		return out
	})
	card().Children(func() {
		ui.Show(func() bool { return len(ids()) == 0 }, func() {
			ui.Text("No teams. Threads use one model for everything.").Style(s.TextColor(s.Palette.TextMuted), s.Padding(12, 16))
		})
		ui.For(ids, func(id string) string { return id }, func(id string) {
			ui.Column().Style(s.BorderColor(s.Palette.Border), s.Dynamic(func() s.Attr {
				if all := ids(); len(all) > 0 && all[0] == id {
					return s.Attr{}
				}
				return s.BorderWidth(1, 0, 0, 0)
			})).Children(func() { a.teamItem(e, id) })
		})
	})
	a.settingNotes(r)
	ui.Show(live(a, func() bool { return !r.locked() }), func() {
		none := live(a, func() bool { _, ok := e.config.NewThreadModel(state.Project{}); return !ok })
		ui.Row().Style(s.Wrap(true), s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Button("Add team").Disabled(func() bool { return off() || none() }).OnClick(a.do(func() { a.addTeam(e, "") }))
			ui.Show(none, func() {
				ui.Text("Sign in to a provider first.").Style(fontSize(12), s.TextColor(s.Palette.TextMuted))
			})
		})
	})
}

// addTeam makes a team, as a copy of another one if that is named, and opens it.
func (a *App) addTeam(e *Env, copyOf string) {
	id := session.NewID()
	e.lock()
	var patch map[string]any
	if copyOf != "" {
		e.config.AgentTeamPatch(copyOf, func(team map[string]any) {
			name := []rune(fmt.Sprint(team["name"]))
			const suffix = " copy"
			team["name"] = string(name[:min(len(name), maxTeamName-len(suffix))]) + suffix
			patch = state.NewAgentTeamPatch(id, team)
		})
	} else if lead, ok := e.config.NewThreadModel(state.Project{}); ok {
		patch = state.NewAgentTeamPatch(id, map[string]any{"name": "New team", "lead": lead, "roles": map[string]any{}})
	}
	e.unlock()
	if patch == nil {
		return
	}
	a.saveSetting(setting{e: e, key: agentTeamsKey, title: "Teams"}, patch, func(err error) {
		if err == nil {
			a.settings.team = teamForm{open: e.ID() + "/" + id, notes: map[string]bool{}}
		}
	})
}

func (a *App) teamItem(e *Env, id string) {
	key := e.ID() + "/" + id
	team := func() state.AgentTeam { t, _ := e.config.AgentTeam(id); return t }
	name := live(a, func() string { return team().Name })
	open := live(a, func() bool { return a.settings.team.open == key })
	summary := live(a, func() string { return teamSummary(&e.config, team()) })
	ui.ButtonBase().Label(func() string { return name() + ", " + summary() }).
		Style(s.Gap(8), s.Align(s.Center), s.Padding(12, 16), s.Hover(s.Background(s.Palette.SurfaceHover))).
		Children(func() {
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
				ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
					ui.Text(name).Style(s.FontWeight(s.Bold), s.SingleLine(true), s.MinWidth(0), s.Shrink(1))
					ui.Show(live(a, func() bool { return e.config.DefaultTeam == id }), func() { ui.Badge("Default") })
				})
				ui.Text(summary).Style(fontSize(12), s.TextColor(s.Palette.TextMuted))
			})
			ui.Icon(func() *ui.SVG {
				if open() {
					return iconChevronUp
				}
				return iconChevron
			}).Style(fontSize(14), s.TextColor(s.Palette.TextMuted))
		}).
		OnClick(a.do(func() {
			if a.settings.team.open == key {
				a.settings.team = teamForm{}
				return
			}
			a.settings.team = teamForm{open: key, notes: map[string]bool{}}
		}))
	ui.Show(open, func() { a.teamEditor(e, id) })
}

// teamSummary names the lead and who it works with, each model once.
func teamSummary(c *state.Config, t state.AgentTeam) string {
	model := func(sel state.ModelSelection) string { _, m, _ := c.Model(sel); return m.DisplayName() }
	var others []string
	backups := 0
	for _, role := range state.TeamRoles {
		if m, ok := t.Roles[role]; ok {
			if n := model(m.Model); !slices.Contains(others, n) {
				others = append(others, n)
			}
			backups += len(m.Fallbacks)
		}
	}
	summary := model(t.Lead) + " leads " + strings.Join(others, ", ")
	if len(others) == 0 {
		summary = model(t.Lead) + " leads, with no one to hand work to"
	}
	switch backups {
	case 0:
		return summary
	case 1:
		return summary + " · 1 backup"
	}
	return fmt.Sprintf("%s · %d backups", summary, backups)
}

// teamSetting is a part of a team. Its change is made to the team as the
// server has it when the change is sent.
func (a *App) teamSetting(e *Env, id, part, title string) setting {
	return setting{e: e, key: agentTeamsKey + "." + id + "." + part, title: title}
}

func (a *App) saveTeam(r setting, id string, change func(team map[string]any)) {
	r.e.lock()
	patch := r.e.config.AgentTeamPatch(id, change)
	r.e.unlock()
	if patch == nil {
		a.settings.failed[r.id()] = "Not saved: " + errTeamGone.Error()
		return
	}
	a.saveSetting(r, patch, nil)
}

func (a *App) teamEditor(e *Env, id string) {
	divided(func() {
		name := a.teamSetting(e, id, "name", "Name")
		name.send = func(patch map[string]any, done func(error)) {
			text, _ := patch[name.key].(string)
			switch {
			case text == "":
				done(errors.New("a team needs a name."))
				return
			case len([]rune(text)) > maxTeamName:
				done(fmt.Errorf("a name has at most %d characters.", maxTeamName))
				return
			}
			e.lock()
			change := e.config.AgentTeamPatch(id, func(team map[string]any) { team["name"] = text })
			e.unlock()
			if change == nil {
				done(errTeamGone)
				return
			}
			a.changeSettings(e, name.key, change, done)
		}
		a.settingText(name, "Name of the team", 1, func(c *state.Config) string { t, _ := c.AgentTeam(id); return t.Name })
	})
	divided(func() {
		a.teamModelRow(e, id, "lead", "Lead", "You talk to this one. It hands out the work and gives you the answer.", "",
			func(c *state.Config) *state.ModelSelection { t, _ := c.AgentTeam(id); return &t.Lead },
			func(team map[string]any, sel *state.ModelSelection) {
				if sel != nil {
					team["lead"] = *sel
				}
			}, nil)
	})
	ui.Show(live(a, func() bool { return e.config.AgentTeamFallbacks }), func() {
		divided(func() {
			ui.Text("Lokal moves to the next model when one fails or reaches its limit.").
				Style(fontSize(12), s.TextColor(s.Palette.TextMuted), s.Padding(8, 16))
		})
	})
	for _, role := range state.TeamRoles {
		text := teamRoleText[role]
		unset := "The lead does this itself."
		if role == "advisor" {
			unset = "The lead decides alone."
		}
		member := func(c *state.Config) *state.TeamMember {
			t, _ := c.AgentTeam(id)
			if m, ok := t.Roles[role]; ok {
				return &m
			}
			return nil
		}
		divided(func() {
			a.teamModelRow(e, id, role, text.title, text.detail, unset,
				func(c *state.Config) *state.ModelSelection {
					if m := member(c); m != nil {
						return &m.Model
					}
					return nil
				},
				func(team map[string]any, sel *state.ModelSelection) { state.SetTeamMember(team, role, sel) },
				func() { a.teamInstructions(e, id, role, member) })
		})
	}
	divided(func() { a.teamFlow(e, id) })
	divided(func() { a.teamPlanApproval(e, id) })
	divided(func() { a.teamMaxParallel(e, id) })
	divided(func() { a.teamReviewRounds(e, id) })
	divided(func() {
		r := setting{e: e, key: defaultTeamKey, title: "Use for new threads", detail: plain("In every project without a choice of its own. Threads you already have stay as they are.")}
		a.settingSwitch(r, func(c *state.Config) bool { return c.DefaultTeam == id }, func(on bool) map[string]any {
			if on {
				return map[string]any{defaultTeamKey: id}
			}
			return map[string]any{defaultTeamKey: nil}
		})
	})
	divided(func() { a.teamActions(e, id) })
}

// teamValue is a setting of one value of a team, sent as the whole team.
func (a *App) teamValue(e *Env, id, part, title, detail string) setting {
	r := a.teamSetting(e, id, part, title)
	r.detail = plain(detail)
	r.send = func(patch map[string]any, done func(error)) {
		e.lock()
		change := e.config.AgentTeamPatch(id, func(team map[string]any) { team[part] = patch[r.key] })
		e.unlock()
		if change == nil {
			done(errTeamGone)
			return
		}
		a.changeSettings(e, r.key, change, done)
	}
	return r
}

func (a *App) teamPlanApproval(e *Env, id string) {
	r := a.teamValue(e, id, "planApproval", "Ask me before changing files",
		"The lead shows you its plan first. Research and review can start before that.")
	a.settingSwitch(r, func(c *state.Config) bool { t, _ := c.AgentTeam(id); return t.PlanApproval },
		func(on bool) map[string]any { return map[string]any{r.key: on} })
}

func (a *App) teamMaxParallel(e *Env, id string) {
	r := a.teamValue(e, id, "maxParallel", "Workers at once", "Only one of them may change files at a time.")
	var options []settingOption
	for n := 1; n <= 8; n++ {
		options = append(options, settingOption{value: strconv.Itoa(n), label: strconv.Itoa(n)})
	}
	a.settingChoice(r, options, func(c *state.Config) string { t, _ := c.AgentTeam(id); return strconv.Itoa(t.MaxParallel) },
		func(v string) map[string]any { n, _ := strconv.Atoi(v); return map[string]any{r.key: n} })
}

func (a *App) teamFlow(e *Env, id string) {
	r := a.teamValue(e, id, "flow", "Flow", "How the lead goes through research, planning, implementation and review.")
	options := []settingOption{
		{value: "auto", label: "Auto", detail: "The lead chooses the steps"},
		{value: "fixed", label: "Fixed", detail: "It follows them in order"},
	}
	a.settingChoice(r, options, func(c *state.Config) string { t, _ := c.AgentTeam(id); return t.Flow },
		func(v string) map[string]any { return map[string]any{r.key: v} })
}

func (a *App) teamReviewRounds(e *Env, id string) {
	r := a.teamValue(e, id, "maxReviewRounds", "Fix rounds after a failed review", "How often the lead may try to fix things before it has to ask you.")
	var options []settingOption
	for n := 0; n <= 5; n++ {
		options = append(options, settingOption{value: strconv.Itoa(n), label: strconv.Itoa(n)})
	}
	a.settingChoice(r, options, func(c *state.Config) string { t, _ := c.AgentTeam(id); return strconv.Itoa(t.MaxReviewRounds) },
		func(v string) map[string]any { n, _ := strconv.Atoi(v); return map[string]any{r.key: n} })
}

func (a *App) teamActions(e *Env, id string) {
	r := setting{e: e, key: agentTeamsKey, title: "Teams"}
	blocked := a.settingOff(r)
	removing := live(a, func() bool { return a.settings.team.removing })
	ui.Column().Style(s.Gap(8), s.Padding(12, 16)).Children(func() {
		ui.Show(removing, func() {
			ui.Text("Delete this team? Threads that use it go on with their own model.")
			ui.Row().Style(s.Wrap(true), s.Gap(8)).Children(func() {
				dangerButton("Delete team").Disabled(blocked).OnClick(a.do(func() {
					e.lock()
					patch := e.config.RemoveAgentTeamPatch(id)
					e.unlock()
					a.saveSetting(r, patch, func(err error) {
						if err == nil && a.settings.team.open == e.ID()+"/"+id {
							a.settings.team = teamForm{}
						}
					})
				}))
				ui.Button("Keep it").OnClick(a.do(func() { a.settings.team.removing = false }))
			})
		}, func() {
			ui.Row().Style(s.Wrap(true), s.Gap(8)).Children(func() {
				ui.Button("Duplicate").Disabled(blocked).OnClick(a.do(func() { a.addTeam(e, id) }))
				ui.Button("Delete…").Disabled(blocked).OnClick(a.do(func() { a.settings.team.removing = true }))
			})
		})
	})
}

// teamModelRow picks the model for a part of a team, and that model's own
// options. none says what no model means, and is empty if there must be one.
func (a *App) teamModelRow(e *Env, id, part, title, does, none string,
	selected func(c *state.Config) *state.ModelSelection, set func(team map[string]any, sel *state.ModelSelection), more func()) {
	r := a.teamSetting(e, id, part, title)
	off := a.settingOff(r)
	m := modelSetting{
		key: r.key, label: title, off: off, selected: selected,
		offers:    func(state.Provider) bool { return true },
		automatic: none, automaticName: "Not set",
		gone:        ", so this work would fail",
		noAutomatic: func() bool { return len(teamRoleModels(&e.config, id, part)) > 1 },
		save: func(value any) {
			a.saveTeam(r, id, func(team map[string]any) {
				if sel, ok := value.(state.ModelSelection); ok {
					set(team, &sel)
				} else {
					set(team, nil)
				}
			})
		},
	}
	shown := a.shownModel(e, m)
	count := live(a, func() int { return len(teamRoleModels(&e.config, id, part)) })
	ui.Column().Style(s.Gap(8), s.Padding(12, 16)).Children(func() {
		defaultRow(title, func() string {
			switch d := shown().detail; {
			case count() > 1:
				return does + "\nFirst choice · " + d
			case !shown().usable || shown().instance == "":
				return does + "\n" + d
			}
			return does
		}, func() s.Color {
			if shown().usable {
				return s.Palette.TextMuted
			}
			return s.Palette.Warning
		}, func() { a.modelSettingButton(e, m, shown) })
		readOnlyWarning(part, shown)
		ui.Show(func() bool { return shown().instance != "" }, func() {
			ui.Row().Style(s.Wrap(true), s.Gap(8), s.Align(s.Center)).Children(func() {
				a.teamModelOptions(e, r.key, title, off, selected, func(sel state.ModelSelection) {
					a.saveTeam(r, id, func(team map[string]any) { set(team, &sel) })
				})
				ui.Show(func() bool { return count() > 1 }, func() {
					a.teamModelOrder(r, id, part, title, 0, off, count)
				})
				if more != nil {
					notes := live(a, func() bool { return a.settings.team.notes[part] })
					ui.Button(func() string {
						if notes() {
							return "Hide instructions"
						}
						return "Instructions"
					}).Label(func() string {
						if notes() {
							return "Hide instructions: " + title
						}
						return "Instructions: " + title
					}).OnClick(a.do(func() { a.settings.team.notes[part] = !a.settings.team.notes[part] }))
				}
			})
			if more != nil {
				ui.Show(live(a, func() bool { return a.settings.team.notes[part] }), more)
			}
		})
		if part != "lead" {
			a.teamBackups(e, id, part, title, r, off, count)
		}
		a.settingNotes(r)
	})
}

// teamRoleModels is a role's order of models. It is empty for the lead, for a
// role nobody has, and on a server without backups.
func teamRoleModels(c *state.Config, id, role string) []state.ModelSelection {
	if !c.AgentTeamFallbacks {
		return nil
	}
	t, _ := c.AgentTeam(id)
	if m, ok := t.Roles[role]; ok {
		return m.Models()
	}
	return nil
}

func readOnlyWarning(part string, shown func() shownModel) {
	if part == "lead" || part == "implementation" {
		return
	}
	ui.Show(func() bool { return shown().driver != "" && !slices.Contains(readOnlyDrivers, shown().driver) }, func() {
		ui.Text("This provider may still change files. Read-only work isn't enforced for it.").
			Style(fontSize(12), s.TextColor(s.Palette.Warning))
	})
}

// teamBackups are the models a role moves on to, and the way to add one.
func (a *App) teamBackups(e *Env, id, role, title string, r setting, off func() bool, count func() int) {
	// taken says whether the role has the model anywhere but at except.
	taken := func(except int) func(instance, model string) bool {
		return func(instance, model string) bool {
			for i, sel := range teamRoleModels(&e.config, id, role) {
				if i != except && sel.InstanceID == instance && sel.Model == model {
					return true
				}
			}
			return false
		}
	}
	ui.For(live(a, func() []int {
		var out []int
		for i := 1; i < len(teamRoleModels(&e.config, id, role)); i++ {
			out = append(out, i)
		}
		return out
	}), func(i int) string { return strconv.Itoa(i) }, func(i int) {
		name := title + " backup " + strconv.Itoa(i)
		selected := func(c *state.Config) *state.ModelSelection {
			if models := teamRoleModels(c, id, role); i < len(models) {
				return &models[i]
			}
			return nil
		}
		save := func(sel state.ModelSelection) {
			a.saveTeam(r, id, func(team map[string]any) { state.SetTeamModelAt(team, role, i, sel) })
		}
		m := modelSetting{
			key: r.key + "." + strconv.Itoa(i), label: name, off: off, selected: selected,
			offers: func(state.Provider) bool { return true },
			hidden: taken(i),
			gone:   ", so this work would fail",
			save: func(value any) {
				if sel, ok := value.(state.ModelSelection); ok {
					save(sel)
				}
			},
		}
		shown := a.shownModel(e, m)
		defaultRow("Backup", func() string { return shown().detail }, func() s.Color {
			if shown().usable {
				return s.Palette.TextMuted
			}
			return s.Palette.Warning
		}, func() { a.modelSettingButton(e, m, shown) })
		readOnlyWarning(role, shown)
		ui.Row().Style(s.Wrap(true), s.Gap(8), s.Align(s.Center)).Children(func() {
			a.teamModelOptions(e, m.key, name, off, selected, save)
			a.teamModelOrder(r, id, role, name, i, off, count)
		})
	})
	ui.Show(func() bool { return count() > 0 && count() <= state.MaxTeamBackups }, func() {
		add := modelSetting{
			key: r.key + ".add", label: title, off: off,
			selected:      func(*state.Config) *state.ModelSelection { return nil },
			offers:        func(state.Provider) bool { return true },
			automaticName: "Add backup",
			hidden:        taken(-1),
			save: func(value any) {
				if sel, ok := value.(state.ModelSelection); ok {
					a.saveTeam(r, id, func(team map[string]any) {
						state.SetTeamModelAt(team, role, state.TeamModelCount(team, role), sel)
					})
				}
			},
		}
		ui.Row().Children(func() { a.modelSettingButton(e, add, a.shownModel(e, add)) })
	})
}

// teamModelOrder moves the model at a place of a role's order, or takes it off.
func (a *App) teamModelOrder(r setting, id, role, name string, at int, off func() bool, count func() int) {
	button := func(text string, unable func() bool, change func(team map[string]any)) {
		ui.Button(text).Label(text + ": " + name).
			Disabled(func() bool { return off() || unable != nil && unable() }).
			OnClick(a.do(func() { a.saveTeam(r, id, change) }))
	}
	button("Move up", func() bool { return at == 0 }, func(team map[string]any) { state.MoveTeamModel(team, role, at, at-1) })
	button("Move down", func() bool { return at >= count()-1 }, func(team map[string]any) { state.MoveTeamModel(team, role, at, at+1) })
	button("Remove", nil, func(team map[string]any) { state.RemoveTeamModel(team, role, at) })
}

// teamModelOptions are the options of the chosen model, such as its reasoning.
func (a *App) teamModelOptions(e *Env, key, title string, off func() bool, selected func(c *state.Config) *state.ModelSelection, save func(sel state.ModelSelection)) {
	type option struct {
		id, label string
		toggle    bool
	}
	// The model may change while its options are drawn.
	model := func() (state.ModelSelection, state.Model) {
		sel := selected(&e.config)
		if sel == nil {
			return state.ModelSelection{}, state.Model{}
		}
		_, m, _ := e.config.Model(*sel)
		return *sel, m
	}
	describe := func(id string) (state.OptionDescriptor, state.ModelSelection) {
		sel, m := model()
		for _, d := range m.Options() {
			if d.ID == id {
				return d, sel
			}
		}
		return state.OptionDescriptor{}, sel
	}
	ui.For(live(a, func() []option {
		_, m := model()
		var out []option
		for _, d := range m.Options() {
			out = append(out, option{d.ID, d.Label, d.Type == "boolean"})
		}
		return out
	}), func(o option) string { return o.id + "/" + o.label }, func(o option) {
		choices := live(a, func() []state.OptionChoice {
			d, _ := describe(o.id)
			if o.toggle {
				return []state.OptionChoice{{ID: "true", Label: "On"}, {ID: "false", Label: "Off"}}
			}
			return slices.Clone(d.Options)
		})
		chosen := live(a, func() string {
			d, sel := describe(o.id)
			if o.toggle {
				if on, ok := sel.Option(o.id).(bool); ok {
					return fmt.Sprint(on)
				}
				return fmt.Sprint(d.BoolDefault())
			}
			value, _ := sel.Option(o.id).(string)
			return firstNonEmpty(value, d.Default())
		})
		value := func() string {
			for _, c := range choices() {
				if c.ID == chosen() {
					return c.Label
				}
			}
			return chosen()
		}
		menu := key + "." + o.id
		open := a.settingsMenu(e, menu)
		b := a.defaultButton(e, menu, open, off, func() string { return title + " " + strings.ToLower(o.label) + ": " + value() }, func() {
			ui.Text(func() string { return o.label + ": " + value() }).Style(s.SingleLine(true), s.MinWidth(0), s.Shrink(1))
		})
		fit := fitWindow(200)
		ui.PopoverBase(b, open, func(panel ui.Element) {
			panel.Style(panelLook, s.Width(fit))
			ui.ScrollView().Style(s.MaxHeight(320)).Children(func() {
				ui.Column().Style(s.Gap(2), s.Padding(8)).Children(func() {
					ui.For(choices, func(c state.OptionChoice) string { return c.ID }, func(c state.OptionChoice) {
						menuRow(menu+"-"+c.ID, c.Label).Children(func() {
							ui.Text(c.Label).Style(s.Grow(1))
							ui.Show(func() bool { return chosen() == c.ID }, func() { ui.Icon(iconCheck).Style(fontSize(14)) })
						}).OnClick(a.do(func() {
							open.Set(false)
							if ui.Untrack(chosen) == c.ID {
								return
							}
							var to any = c.ID
							if o.toggle {
								to = c.ID == "true"
							}
							e.lock()
							sel := selected(&e.config)
							e.unlock()
							if sel != nil {
								save(sel.WithOption(o.id, to))
							}
						}))
					})
				})
			})
		}, ui.Placement{Align: s.Start, Offset: 6})
	})
}

func (a *App) teamInstructions(e *Env, id, role string, member func(c *state.Config) *state.TeamMember) {
	r := a.teamSetting(e, id, role+".instructions", teamRoleText[role].title+" instructions")
	r.detail = plain("Added to everything it is asked to do.")
	r.send = func(patch map[string]any, done func(error)) {
		text, _ := patch[r.key].(string)
		e.lock()
		change := e.config.AgentTeamPatch(id, func(team map[string]any) { state.SetTeamInstructions(team, role, text) })
		e.unlock()
		if change == nil {
			done(errTeamGone)
			return
		}
		a.changeSettings(e, r.key, change, done)
	}
	a.settingText(r, "For example: list file paths with line numbers.", 3, func(c *state.Config) string {
		if m := member(c); m != nil {
			return m.Instructions
		}
		return ""
	})
}
