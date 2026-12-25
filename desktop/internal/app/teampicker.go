package app

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/fcode/desktop/internal/state"
)

// currentTeam is the team the open thread leads, or the one a new thread will.
// ok is false for none. Called with e.mu held.
func (a *App) currentTeam(e *Env, th *state.Thread) (team state.AgentTeam, ok bool) {
	if a.page == pageNewThread {
		if pick, picked := a.teams[a.draftKey(e)]; picked {
			return e.config.AgentTeam(pick)
		}
		return e.config.AgentTeam(e.config.ProjectTeam(a.projectID))
	}
	if th == nil || !th.HasSnapshot {
		return team, false
	}
	return e.config.AgentTeam(th.Info.AgentTeamID)
}

// offersTeams reports a thread that can lead a team: there is one to choose,
// and the thread does not work for another. Called with e.mu held.
func (a *App) offersTeams(e *Env) bool {
	if len(e.config.AgentTeams()) == 0 {
		return false
	}
	if a.page == pageNewThread {
		return true
	}
	for _, t := range e.shell.Threads {
		if t.ID == a.threadID {
			return t.IsListed()
		}
	}
	return false
}

// setTeam has the thread lead a team, or none for "". It also moves the thread
// to that team's lead model, which the user can still change afterwards.
func (a *App) setTeam(e *Env, id string) {
	key := a.draftKey(e)
	if a.page == pageNewThread {
		a.teams[key] = id
		if id != "" {
			delete(a.models, key) // or the lead would not be the team's
		}
		return
	}
	e.lock()
	th := a.loaded(e)
	now, _ := a.currentTeam(e, th)
	team, ok := e.config.AgentTeam(id)
	model, _ := a.currentModel(e, th)
	e.unlock()
	if th == nil || now.ID == id && ok || id == "" && th.Info.AgentTeamID == "" {
		return
	}
	var value any
	if id != "" {
		value = id
	}
	a.changeMode(e, a.threadID, "thread.metadata.update", "agentTeamId", value, "Team not changed: ")
	if ok && !model.Same(team.Lead) {
		a.setModel(e, team.Lead)
	}
}

// teamButton shows the thread's team and opens the menu that changes it.
func (a *App) teamButton(e *Env) {
	name := live(a, func() string {
		if t, ok := a.currentTeam(e, a.loaded(e)); ok {
			return t.Name
		}
		return ""
	})
	ui.Show(live(a, func() bool { return a.offersTeams(e) }), func() {
		label := func() string {
			if name() == "" {
				return "Team: none"
			}
			return "Team: " + name()
		}
		fg := s.TextColor(s.Palette.TextMuted)
		b := ui.ButtonBase().Label(label).Tooltip(label).
			Disabled(live(a, func() bool { return !a.modesOffered(e) })).
			Style(s.Padding(5, 8), s.Radius(8), s.Gap(6), s.Align(s.Center), s.MinWidth(0), s.MaxWidth(180), lit(a.teamMenu.Get, s.Palette.SurfacePressed, s.Palette.SurfacePressed)).
			Children(func() {
				ui.Icon(iconUsers).Style(s.FontSize(15), fg)
				ui.Show(func() bool { return name() != "" }, func() {
					ui.Text(name).Style(fg, s.SingleLine(true), s.MinWidth(0), s.Shrink(1))
				})
			}).
			OnClick(a.do(func() { a.teamMenu.Set(!a.teamMenu.Peek()) }))
		a.teamPopover(e, b)
	})
}

func (a *App) teamPopover(e *Env, anchor ui.Element) {
	current := live(a, func() string { t, ok := a.currentTeam(e, a.loaded(e)); return teamID(t, ok) })
	width := fitWindow(320)
	ui.PopoverBase(anchor, a.teamMenu, func(panel ui.Element) {
		panel.Style(panelLook, s.Width(width))
		ui.Column().Style(s.Padding(8), s.Gap(2)).Children(func() {
			ui.ScrollView().Style(s.MaxHeight(320)).Children(func() {
				ui.Column().Style(s.Gap(2)).Children(func() {
					a.teamRows(e, func(id string) bool { return current() == id }, func(id string) {
						a.teamMenu.Set(false)
						a.setTeam(e, id)
					})
				})
			})
			ui.Column().Style(s.Margin(4, 0, 0, 0), s.Padding(4, 0, 0, 0), s.BorderColor(s.Palette.Border), s.BorderWidth(1, 0, 0, 0)).Children(func() {
				ui.Text("Choosing a team switches this thread to its lead model.").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.Padding(6, 8))
				textMenuRow("edit-teams", "Edit teams…").OnClick(a.do(func() {
					a.teamMenu.Set(false)
					a.openSettings()
					a.showSettingsPage(teamsPage)
				}))
			})
		})
	}, ui.Placement{Offset: 6})
}

func teamID(t state.AgentTeam, ok bool) string {
	if !ok {
		return ""
	}
	return t.ID
}

// teamRows lists no team, then the server's.
func (a *App) teamRows(e *Env, chosen func(id string) bool, pick func(id string)) {
	row := func(id string, name, detail func() string) {
		menuRow("team-"+id, ui.Untrack(name)).Children(func() {
			ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0)).Children(func() {
				ui.Text(name).Style(s.SingleLine(true))
				ui.Text(detail).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
			})
			ui.Show(func() bool { return chosen(id) }, func() { ui.Icon(iconCheck).Style(s.FontSize(14)) })
		}).OnClick(a.do(func() { pick(id) }))
	}
	row("", plain("No team"), plain("One model does everything."))
	ui.For(live(a, func() []string {
		var ids []string
		for _, t := range e.config.AgentTeams() {
			ids = append(ids, t.ID)
		}
		return ids
	}), func(id string) string { return id }, func(id string) {
		team := func() state.AgentTeam { t, _ := e.config.AgentTeam(id); return t }
		row(id, live(a, func() string { return team().Name }), live(a, func() string { return teamSummary(&e.config, team()) }))
	})
}

// projectTeamRow is the team new threads of a project lead.
func (a *App) projectTeamRow(e *Env, id string, off func() bool) {
	pg := a.projectPage
	own := live(a, func() bool { return e.config.HasOwn(id, defaultTeamKey) })
	locked := live(a, func() bool { return e.config.Policy.Locks(defaultTeamKey) })
	disabled := func() bool { return off() || locked() }
	current := live(a, func() string { t, ok := e.config.AgentTeam(e.config.ProjectTeam(id)); return teamID(t, ok) })
	name := live(a, func() string {
		if t, ok := e.config.AgentTeam(e.config.ProjectTeam(id)); ok {
			return t.Name
		}
		return "No team"
	})
	open := pg.teamOpen
	ui.Row().Style(s.Wrap(true), s.Gap(12), s.GapY(6), s.Padding(12, 16), s.Align(s.Center)).Children(func() {
		ui.Column().Style(s.Grow(1), s.Basis(140), s.MinWidth(0), s.Gap(2)).Children(func() {
			ui.Text("Team")
			ui.Text(live(a, func() string {
				prefix := "Following server"
				if e.config.HasOwn(id, defaultTeamKey) {
					prefix = "Custom for this project"
				}
				if t, ok := e.config.AgentTeam(e.config.ProjectTeam(id)); ok {
					return prefix + " · " + teamSummary(&e.config, t)
				}
				return prefix
			})).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
			a.projectLockNote(e, defaultTeamKey)
		})
		ui.Row().Style(s.Wrap(true), s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Show(func() bool { return own() && !locked() }, func() {
				ui.Button("Follow server").Label("Follow server: Team").Disabled(disabled).OnClick(a.do(func() {
					e.lock()
					patch := e.config.ProjectReset(id, defaultTeamKey)
					e.unlock()
					a.updateProjectSetting(e, id, patch, &pg.defaultsErr, nil)
				}))
			})
			b := ui.ButtonBase().Label(func() string { return "Default team: " + name() }).Disabled(disabled).
				Style(s.Padding(6, 10), s.Radius(8), s.Gap(6), s.Align(s.Center), s.MinWidth(0), s.MaxWidth(280), s.Shrink(1),
					s.BorderWidth(1), s.BorderColor(s.Palette.Border), lit(open.Get, s.Palette.SurfacePressed, s.Palette.SurfaceHover)).
				Children(func() {
					ui.Icon(iconUsers).Style(s.FontSize(15), s.TextColor(s.Palette.TextMuted))
					ui.Text(name).Style(s.SingleLine(true), s.MinWidth(0), s.Shrink(1))
					ui.Icon(iconChevron).Style(s.FontSize(14), s.TextColor(s.Palette.TextMuted))
				}).
				OnClick(a.do(func() { open.Set(!open.Peek()) }))
			width := fitWindow(320)
			ui.PopoverBase(b, open, func(panel ui.Element) {
				panel.Style(panelLook, s.Width(width))
				ui.ScrollView().Style(s.MaxHeight(320)).Children(func() {
					ui.Column().Style(s.Gap(2), s.Padding(8)).Children(func() {
						a.teamRows(e, func(team string) bool { return current() == team }, func(team string) {
							open.Set(false)
							if ui.Untrack(own) && ui.Untrack(current) == team {
								return
							}
							var value any
							if team != "" {
								value = team
							}
							e.lock()
							patch := e.config.ProjectPatch(id, defaultTeamKey, value)
							e.unlock()
							a.updateProjectSetting(e, id, patch, &pg.defaultsErr, nil)
						})
					})
				})
			}, ui.Placement{Align: s.End, Offset: 6})
		})
	})
}
