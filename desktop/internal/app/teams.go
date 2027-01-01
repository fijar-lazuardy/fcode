package app

import (
	"bytes"
	"encoding/json"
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
	"advisor":        {"Advisor", "Gives the lead a second opinion. Can't change files."},
}

// readOnlyDrivers are the providers whose adapters refuse a read-only thread's
// writes. The others may ask or go ahead (rewrite/11-agent-teams.md).
var readOnlyDrivers = []string{"claudeAgent", "codex", "antigravity", "opencode"}

var errTeamGone = errors.New("this team was deleted.")

func newTeamForm(open string) teamForm {
	return teamForm{open: open, notes: map[string]bool{}}
}

// teamForm is the team that is open for editing.
type teamForm struct {
	open     string // environment id and team id
	removing bool
	notes    map[string]bool // roles whose instructions are shown
	focus    string          // the model picked, which takes the focus back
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
	card().Style(s.Overflow(s.Clip)).Children(func() {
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
			a.settings.team = newTeamForm(e.ID() + "/" + id)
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
		Style(s.Gap(8), s.Align(s.Center), s.Padding(16), s.Hover(s.Background(s.Palette.SurfaceHover))).
		Children(func() {
			ui.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
				ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
					ui.Text(name).Style(s.FontWeight(500), s.SingleLine(true), s.MinWidth(0), s.Shrink(1))
					ui.Show(live(a, func() bool { return e.config.DefaultTeam == id }), func() { ui.Badge("Default") })
				})
				ui.Text(summary).Style(fontSize(13), s.TextColor(s.Palette.TextMuted))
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
			a.settings.team = newTeamForm(key)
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

func (a *App) saveTeam(r setting, id string, change func(team map[string]any), done func(error)) {
	changed := false
	r.e.lock()
	patch := r.e.config.AgentTeamPatch(id, func(team map[string]any) {
		before, _ := json.Marshal(team)
		change(team)
		after, _ := json.Marshal(team)
		changed = !bytes.Equal(before, after)
	})
	r.e.unlock()
	if patch != nil && !changed {
		// Such as a model moved past an end, or one that is gone.
		if done != nil {
			done(nil)
		}
		return
	}
	if patch == nil {
		a.settings.failed[r.id()] = "Not saved: " + errTeamGone.Error()
		if done != nil {
			done(errTeamGone)
		}
		return
	}
	a.saveSetting(r, patch, done)
}

func (a *App) teamEditor(e *Env, id string) {
	divided(func() {
		name := a.teamSetting(e, id, "name", "Name")
		name.roomy = true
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
		a.teamSection(e, id, "lead", "Lead", "You talk to this one. It hands out the work and gives you the answer.", "")
	})
	ui.Show(live(a, func() bool { return e.config.AgentTeamFallbacks }), func() {
		divided(func() {
			ui.Text("Lokal starts with 1 and moves to the next model when one fails or reaches its limit.").
				Style(fontSize(13), s.TextColor(s.Palette.TextMuted), s.Padding(11, 16))
		})
	})
	for _, role := range state.TeamRoles {
		text := teamRoleText[role]
		unset := "The lead does this itself."
		if role == "advisor" {
			unset = "If not set, the lead decides alone."
		}
		divided(func() { a.teamSection(e, id, role, text.title, text.detail, unset) })
	}
	divided(func() { a.teamFlow(e, id) })
	divided(func() { a.teamPlanApproval(e, id) })
	divided(func() { a.teamMaxParallel(e, id) })
	divided(func() { a.teamReviewRounds(e, id) })
	divided(func() {
		r := setting{e: e, key: defaultTeamKey, title: "Use for new threads", roomy: true, detail: plain("In every project without a choice of its own. Threads you already have stay as they are.")}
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
	r.detail, r.roomy = plain(detail), true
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
	ui.Column().Style(s.Gap(8), s.Padding(16)).Children(func() {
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

func (a *App) teamInstructions(e *Env, id, role string) {
	r := a.teamSetting(e, id, role+".instructions", teamRoleText[role].title+" instructions")
	r.bare = true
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
		t, _ := c.AgentTeam(id)
		return t.Roles[role].Instructions
	})
}
