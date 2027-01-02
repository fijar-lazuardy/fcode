package app

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/lokal/desktop/internal/state"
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

// teamChip shows the active team as a removable chip above the text input.
func (a *App) teamChip(e *Env, name func() string) {
	ui.Row().Style(high(28), s.Padding(0, 4, 0, 8), s.Gap(4), s.Radius(8), s.Align(s.Center), s.MaxWidth(220), s.Background(s.Palette.SurfaceHover)).Children(func() {
		ui.Icon(iconUsers).Style(iconSize(16), s.TextColor(s.Palette.TextMuted))
		ui.Text(name).Style(textControl, s.SingleLine(true), s.MinWidth(0), s.Shrink(1))
		iconButton(iconX, func() string { return "Remove team " + name() }).Disabled(live(a, func() bool { return !a.modesOffered(e) })).
			OnClick(a.do(func() { a.setTeam(e, "") }))
	})
}

func (a *App) teamPopover(e *Env, anchor ui.Element) {
	current := live(a, func() string { t, ok := a.currentTeam(e, a.loaded(e)); return teamID(t, ok) })
	framedPopover(anchor, a.teamMenu, 320, s.Padding(4), ui.Placement{Offset: 6}, func() {
		ui.Column().Style(s.Gap(listGap)).Children(func() {
			ui.ScrollView().Style(s.MaxHeight(320)).Children(func() {
				ui.Column().Style(s.Gap(listGap)).Children(func() {
					a.teamRows(e, func(id string) bool { return current() == id }, func(id string) {
						a.teamMenu.Set(false)
						a.setTeam(e, id)
					})
				})
			})
			ui.Column().Style(s.Margin(4, 0, 0, 0), s.Padding(4, 0, 0, 0), s.BorderColor(s.Palette.Border), s.BorderWidth(1, 0, 0, 0)).Children(func() {
				ui.Text("Choosing a team switches this thread to its lead model.").Style(textSmall, s.TextColor(s.Palette.TextMuted), s.Padding(8, 8))
				textRow("Edit teams…").Key("edit-teams").OnClick(a.do(func() {
					a.teamMenu.Set(false)
					a.openSettings()
					a.showSettingsPage(teamsPage)
				}))
			})
		})
	})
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
		listRow(ui.Untrack(name), func() bool { return chosen(id) }).Key("team-" + id).Children(func() {
			ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0)).Children(func() {
				ui.Text(name).Style(s.SingleLine(true))
				ui.Text(detail).Style(textSmall, s.TextColor(s.Palette.TextMuted))
			})
			ui.Show(func() bool { return chosen(id) }, func() { ui.Icon(iconCheck).Style(iconSize(16)) })
		}).OnClick(a.do(func() { pick(id) }))
	}
	count := live(a, func() int { return len(e.config.AgentTeams()) + 1 })
	query := searchWhenMany(count, nil)
	ui.Show(func() bool { return query.Get() == "" }, func() { row("", plain("No team"), plain("One model does everything.")) })
	ui.For(live(a, func() []string {
		var ids []string
		for _, t := range e.config.AgentTeams() {
			if matches(query.Get(), t.Name) {
				ids = append(ids, t.ID)
			}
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
	serverTeam := live(a, func() string {
		if t, ok := e.config.AgentTeam(e.config.ProjectTeam("")); ok {
			return t.Name
		}
		return "no team"
	})
	triggerLabel := func() string {
		if !own() {
			return sameAsServerLabel
		}
		return name()
	}
	open := pg.teamOpen
	ui.Row().Style(s.Wrap(true), s.GapX(16), s.GapY(8), s.Padding(12, 0), s.Align(s.Center)).Children(func() {
		ui.Column().Style(s.Grow(1), s.Basis(140), s.MinWidth(0), s.Gap(4)).Children(func() {
			ui.Text("Team").Style(textBody)
			ui.Text(live(a, func() string {
				if e.config.HasOwn(id, defaultTeamKey) {
					return "Only for this project."
				}
				return "Same as the server: " + serverTeam() + "."
			})).Style(textSmall, s.TextColor(s.Palette.TextMuted))
			a.projectLockNote(e, defaultTeamKey)
		})
		b := chooserButton(func() string { return "Default team: " + triggerLabel() }, open.Get).Disabled(disabled).
			Style(s.Width(scaled(projectDropdownWidth)), s.MaxWidth(s.Percent(100)), s.Shrink(1)).
			Children(func() {
				ui.Show(own, func() {
					ui.Icon(iconUsers).Style(iconSize(16), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
				})
				ui.Text(triggerLabel).Style(textControl, s.SingleLine(true), s.MinWidth(0), s.Shrink(1))
				ui.Spacer()
				dropdownArrow()
			}).
			OnClick(a.do(func() { open.Set(!open.Peek()) }))
		framedPopover(b, open, 320, s.Of(s.Padding(4), s.Gap(listGap)), ui.Placement{Align: s.End, Offset: 6}, func() {
			ui.ScrollView().Style(s.MaxHeight(320)).Children(func() {
				ui.Column().Style(s.Gap(listGap)).Children(func() {
					listRow("Same as server", func() bool { return !own() }).Key("team-same-as-server").
						Style(tall(32), s.Padding(0, 8)).
						Children(func() {
							ui.Icon(iconServer).Style(iconSize(16), s.TextColor(s.Palette.TextMuted))
							ui.Text("Same as server").Style(textControl, s.Grow(1), s.MinWidth(0), s.SingleLine(true))
							checkMark(func() bool { return !own() })
						}).OnClick(a.do(func() {
						open.Set(false)
						if ui.Untrack(own) {
							e.lock()
							patch := e.config.ProjectReset(id, defaultTeamKey)
							e.unlock()
							a.updateProjectSetting(e, id, patch, &pg.defaultsErr, nil)
						}
					}))
					a.teamRows(e, func(team string) bool { return own() && current() == team }, func(team string) {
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
		})
	})
}
