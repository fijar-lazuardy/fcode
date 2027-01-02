package app

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/lokal/desktop/internal/session"
	"github.com/fijar-lazuardy/lokal/desktop/internal/state"
)

// Keys of the server's settings and what confirm asks about besides a script.
const (
	confirmServerScripts = "server-scripts"
	confirmScript        = "script/"
)

// projectSettings is the page about one project. A new one is made for each
// project opened; answers on their way hold on to the one they are for.
type projectSettings struct {
	env, id      string
	title        *ui.Signal[string]
	modelOpen    *ui.Signal[bool]
	modelQuery   *ui.Signal[string]
	modeOpen     *ui.Signal[bool]
	teamOpen     *ui.Signal[bool]
	cleanupMenus map[string]*ui.Signal[bool]
	removeOpen   *ui.Signal[bool]
	busy         bool        // a change is on its way; one at a time, as each builds on the last
	form         *scriptForm // the script being edited or added
	confirm      string      // what waits for a second click
	nameErr      string
	defaultsErr  string
	cleanupErr   string
	providersErr string
	scriptErr    string
	scriptNote   string
	removeErr    string
	toolsErr     string
	icon         *iconPicker
}

type scriptForm struct {
	id                             string // empty for a new script
	name, command                  *ui.Signal[string]
	previewURL                     *ui.Signal[string]
	opensPreview                   *ui.Signal[bool]
	icon                           *ui.Signal[string]
	shortcut                       *ui.Signal[ui.KeyShortcut]
	initialKey                     ui.KeyShortcut
	initialRule                    *state.ScriptKey
	create, wait, settle, stopping *ui.Signal[bool]
	iconOpen, startOpen            *ui.Signal[bool]
	err                            string
}

func (e *Env) project(id string) (state.Project, bool) {
	if i := slices.IndexFunc(e.shell.Projects, func(p state.Project) bool { return p.ID == id }); i >= 0 {
		return e.shell.Projects[i], true
	}
	return state.Project{}, false
}

func (a *App) openProjectSettings(e *Env, id string) {
	e.lock()
	p, ok := e.project(id)
	e.unlock()
	if !ok || a.page == pageProject && a.envID == e.ID() && a.projectID == id {
		return
	}
	a.leavePage()
	// Coming back to a script half written goes on with it.
	if old := a.projectPage; old != nil && old.form != nil && old.env == e.ID() && old.id == id {
		old.title.Set(p.Title)
		old.confirm = ""
	} else {
		a.projectPage = &projectSettings{
			env: e.ID(), id: id, title: ui.NewSignal(p.Title),
			modelOpen: ui.NewSignal(false), modelQuery: ui.NewSignal(""), modeOpen: ui.NewSignal(false), teamOpen: ui.NewSignal(false),
			cleanupMenus: map[string]*ui.Signal[bool]{},
			removeOpen:   ui.NewSignal(false),
			icon:         newIconPicker(p),
		}
	}
	a.page, a.envID, a.threadID, a.projectID, a.selected = pageProject, e.ID(), "", id, ""
}

func (a *App) closeProjectSettings() {
	if live(a, func() int { return a.historyStep(-1) })() >= 0 {
		a.goHistory(-1)
		return
	}
	a.leavePage()
	a.page = pageNone
}

// leaveGoneProject closes the page of a project that was removed.
func (a *App) leaveGoneProject() {
	if a.page != pageProject {
		return
	}
	if e := a.env(a.envID); e != nil {
		e.lock()
		_, ok := e.project(a.projectID)
		gone := e.shell.HasSnapshot && !ok
		e.unlock()
		if gone {
			a.page = pageNone
		}
	}
}

func (a *App) projectMenu(m *menu, e *Env, id string) {
	m.item(iconNewThread, "New thread").onClick(a.do(func() { a.choose(itemID("new", e.ID(), id)) }))
	m.item(iconSettings, "Project settings…").onClick(a.do(func() { a.openProjectSettings(e, id) }))
	m.separator()
	a.projectOrderMenu(m, projectKey(e, id))
}

// projectFailed shows why a change was not made: on the page if it is still
// there, through show, else as a toast.
func (a *App) projectFailed(pg *projectSettings, show *string, msg string) {
	if a.page == pageProject && a.projectPage == pg {
		*show = msg
	} else {
		a.fail(msg)
	}
}

// mutateProject sends a change of the project itself (ProjectMutation in
// packages/contracts/src/project.ts).
func (a *App) mutateProject(e *Env, id, typ string, extra map[string]any, done func(error)) {
	pg := a.projectPage
	pg.busy = true
	payload := map[string]any{"type": typ, "commandId": session.NewID(), "projectId": id}
	for k, v := range extra {
		payload[k] = v
	}
	later(a, func(ctx context.Context) (json.RawMessage, error) {
		return e.backend.Call(ctx, "projects.mutate", payload)
	}, func(_ json.RawMessage, err error) {
		pg.busy = false
		done(err)
	})
}

func (a *App) renameProject(e *Env, id string) {
	pg := a.projectPage
	title := strings.TrimSpace(pg.title.Peek())
	e.lock()
	p, _ := e.project(id)
	e.unlock()
	if pg.busy || title == "" || title == p.Title {
		return
	}
	pg.nameErr = ""
	pg.title.Set(title)
	a.mutateProject(e, id, "project.update", map[string]any{"title": title}, func(err error) {
		if err != nil {
			a.projectFailed(pg, &pg.nameErr, "Not renamed: "+friendly(err))
		}
	})
}

func (a *App) removeProject(e *Env, id string) {
	pg := a.projectPage
	if pg.busy {
		return
	}
	pg.confirm, pg.removeErr = "", ""
	e.lock()
	p, _ := e.project(id)
	drafts := map[string]bool{e.ID() + "/new/" + id: true}
	for _, t := range e.shell.Threads {
		if t.ProjectID == id {
			drafts[e.ID()+"/"+t.ID] = true
		}
	}
	e.unlock()
	a.mutateProject(e, id, "project.delete", map[string]any{"force": true}, func(err error) {
		if err != nil {
			a.projectFailed(pg, &pg.removeErr, p.Title+" was not removed: "+friendly(err))
			return
		}
		a.forgetDrafts(func(key string) bool { return drafts[key] })
		if a.page == pageProject && a.projectPage == pg {
			a.page = pageNone
		}
		a.say("Removed " + p.Title)
	})
}

// changeScripts saves what edit makes of the project's scripts as they are
// now, so that a change made elsewhere meanwhile stays. A nil list gives the
// project the server's scripts again.
func (a *App) changeScripts(e *Env, id string, edit func(list []state.Script) []state.Script, done func()) {
	pg := a.projectPage
	if pg.busy {
		return
	}
	e.lock()
	p, ok := e.project(id)
	list, seq := edit(slices.Clone(e.config.ScriptsFor(p))), e.config.SettingsSeq
	e.unlock()
	if !ok || seq == 0 {
		return
	}
	pg.busy, pg.scriptErr, pg.scriptNote = true, "", ""
	patch := state.ScriptsPatch(id, list)
	later(a, func(ctx context.Context) (json.RawMessage, error) {
		return e.backend.Call(ctx, "server.updateSettings", map[string]any{"patch": patch})
	}, func(raw json.RawMessage, err error) {
		pg.busy = false
		if err != nil {
			show := &pg.scriptErr
			if pg.form != nil {
				show = &pg.form.err
			}
			a.projectFailed(pg, show, "Scripts of "+p.Title+" not saved: "+friendly(err))
			return
		}
		// The stream may bring this only later, and the next change builds on it.
		e.lock()
		e.config.ApplySettings(raw, seq)
		e.unlock()
		pg.confirm = ""
		if done != nil {
			done()
		}
	})
}

func (a *App) projectView(e *Env, id string) {
	pg := a.projectPage
	project := live(a, func() state.Project { p, _ := e.project(id); return p })
	muted := s.TextColor(s.Palette.TextMuted)
	off := live(a, func() bool { return pg.busy || e.conn.Kind != session.Ready })
	failure := func(msg *string) {
		text := live(a, func() string { return *msg })
		ui.Show(func() bool { return text() != "" }, func() {
			ui.Text(text).Role(ui.RoleAlert).Style(textSmall, s.TextColor(s.Palette.Danger), s.Margin(8, 0, 0, 0))
		})
	}
	a.pageColumn(settingsWidth, func() {
		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			iconButton(iconArrowLeft, "Back").OnClick(a.do(a.closeProjectSettings))
			ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(4)).Children(func() {
				ui.Text(func() string { return project().Title }).Style(textPage, s.SingleLine(true))
				ui.Text(live(a, func() string { p, _ := e.project(id); return a.onServer(e, p.WorkspaceRoot) })).
					Selectable().Style(s.Font(monoFont), textSmall, muted, s.SingleLine(true))
			})
			ui.Show(live(a, func() bool { return pg.busy }), func() { ui.Spinner() })
		})

		sectionHeading("Project", nil)
		settingsCard(func() {
			rename := a.do(func() { a.renameProject(e, id) })
			settingRow("Name", nil, func() {
				ui.Row().Style(s.Wrap(true), s.Gap(8), s.Align(s.Center), s.MaxWidth(s.Percent(100))).Children(func() {
					textField(pg.title).OnSubmit(rename).Label("Project name").
						Style(s.Width(scaled(settingsDropdownWidth)), s.MaxWidth(s.Percent(100)), s.Shrink(1)).
						Invalid(live(a, func() bool { return pg.nameErr != "" }))
					ui.Show(func() bool {
						t := strings.TrimSpace(pg.title.Get())
						return t != "" && t != project().Title
					}, func() {
						normalButton("Rename").Disabled(off).OnClick(rename)
					})
				})
			})
			failure(&pg.nameErr)
			divided(func() { a.projectIconRow(e, id, off) })
		})
		ui.Watch(func() string { return project().Title }, func(now, was string) {
			if pg.title.Peek() == was {
				pg.title.Set(now) // renamed elsewhere
			}
		})

		ui.Show(live(a, func() bool { return e.config.SettingsSeq > 0 }), func() {
			a.projectScripts(e, id, off)
			a.projectOverridesSection(e, id, off)
			a.projectTools(e, id, off)
		}, func() {
			sectionHeading("Scripts", nil)
			settingsCard(func() {
				ui.Text("They show once the server is connected.").Style(textControl, muted, s.Padding(12, 0))
			})
			failure(&pg.scriptErr)
		})

		sectionHeading("Remove", nil)
		settingsCard(func() {
			settingRow("Remove this project", plain("Deletes its threads. The files in its folder stay."), func() {
				deleteButton("Remove…").Disabled(off).OnClick(a.do(func() { a.askRemoveProject(e, id, off) }))
			})
		})
		failure(&pg.removeErr)
	})
	a.removeProjectDialog(e, id, off)
	h := a.projectScriptHost(e, id)
	a.scriptFormDialog(h, off)
}

// askRemoveProject opens the confirmation dialog saying what goes and what stays.
func (a *App) askRemoveProject(_ *Env, _ string, _ func() bool) {
	if a.projectPage != nil {
		a.projectPage.removeOpen.Set(true)
	}
}

func (a *App) removeProjectDialog(e *Env, id string, off func() bool) {
	pg := a.projectPage
	open := pg.removeOpen
	title := live(a, func() string {
		p, _ := e.project(id)
		return "Remove " + p.Title + " from " + e.Label() + "?"
	})
	kept := live(a, func() string {
		p, _ := e.project(id)
		if e.config.DeletesWorktrees(id) {
			return "Kept: the folder " + p.WorkspaceRoot + " and everything in it. The threads' own worktrees are cleared away, as this server is set to do for deleted threads."
		}
		return "Kept: the folder " + p.WorkspaceRoot + " and the threads' own worktrees."
	})
	muted := s.TextColor(s.Palette.TextMuted)
	infoRow := func(icon *ui.SVG, text func() string) {
		ui.Row().Style(s.Gap(12), s.Align(s.Start)).Children(func() {
			ui.Column().Style(s.AlignSelf(s.Start), s.NoShrink(true)).Children(func() {
				ui.Icon(icon).Style(iconSize(16), muted)
			})
			ui.Text(text).Style(textBody, muted, s.Grow(1), s.Basis(0), s.MinWidth(0))
		})
	}
	dialog(open, title, func() {
		ui.Text("This cannot be undone.").Style(textBody, semibold)
		ui.Column().Style(s.Gap(12)).Children(func() {
			infoRow(iconTrash, plain("Deleted: all its threads, messages, attachments, scripts and settings."))
			infoRow(iconClock, plain("Stopped: agents at work in it, and its scheduled tasks."))
			infoRow(iconFolder, kept)
		})
	}, func() {
		quietButton("Cancel").AutoFocus().OnClick(func() { open.Set(false) })
		finalDeleteButton("Remove project").Disabled(off).OnClick(a.do(func() {
			open.Set(false)
			a.removeProject(e, id)
		}))
	})
}

func (a *App) projectScripts(e *Env, id string, off func() bool) {
	pg := a.projectPage
	h := a.projectScriptHost(e, id)
	muted := s.TextColor(s.Palette.TextMuted)
	own := live(a, func() bool { p, _ := e.project(id); return e.config.OwnScripts(p) })
	locked := h.locked
	editing := live(a, func() bool { return pg.form != nil })

	sectionHeading("Scripts", func() {
		ui.Show(func() bool { return !locked() }, func() {
			normalButton("Import from t3.json").Disabled(func() bool { return off() || editing() }).
				OnClick(a.do(func() { h.importFile() }))
			normalButton("Add script", withIcon(iconPlus)).Disabled(func() bool { return off() || editing() }).
				OnClick(a.do(func() {
					e.lock()
					form := newScriptFormFor(&e.config, state.Script{})
					e.unlock()
					pg.form, pg.confirm, pg.scriptNote = form, "", ""
				}))
		})
	})
	ui.Text(live(a, func() string {
		p, _ := e.project(id)
		switch {
		case e.config.Policy.Locks(projectScriptsKey):
			return e.config.Policy.Organization + " manages the scripts on this server, so they can't be changed here."
		case e.config.OwnScripts(p):
			return "Commands you can start from the top bar of a thread. These belong to this project alone."
		}
		return "Commands you can start from the top bar of a thread. This project uses the server's scripts. Once you change them here, it has its own copy, and the server's stay as they are."
	})).Style(textSmall, muted, s.Margin(0, 0, 8, 0))
	failure := live(a, func() string { return pg.scriptErr })
	ui.Show(func() bool { return failure() != "" }, func() {
		ui.Text(failure).Role(ui.RoleAlert).Style(textSmall, s.TextColor(s.Palette.Danger), s.Margin(0, 0, 8, 0))
	})
	note := live(a, func() string { return pg.scriptNote })
	ui.Show(func() bool { return note() != "" }, func() {
		ui.Text(note).Style(textSmall, muted, s.Margin(0, 0, 8, 0))
	})
	a.scriptListCard(h, off)
	ui.Show(live(a, func() bool { return pg.confirm == confirmServerScripts }), func() {
		card().Style(s.Margin(8, 0, 0, 0), s.Gap(12), s.Padding(12, 16)).Children(func() {
			ui.Text(live(a, func() string {
				var names []string
				for _, sc := range e.config.ServerScripts() {
					names = append(names, sc.Name)
				}
				has := "The server has none now."
				if len(names) > 0 {
					has = "Those are now: " + strings.Join(names, ", ") + "."
				}
				return "Delete this project's own scripts and use the server's? " + has
			})).Style(textControl)
			buttonRow(func() {
				quietButton("Keep them").OnClick(a.do(func() { pg.confirm = "" }))
				finalDeleteButton("Use server scripts").Disabled(off).OnClick(a.do(func() {
					a.changeScripts(e, id, func([]state.Script) []state.Script { return nil }, nil)
				}))
			})
		})
	}, func() {
		ui.Show(func() bool { return !locked() && own() }, func() {
			ui.Row().Style(s.Margin(8, 0, 0, 0)).Children(func() {
				normalButton("Use server scripts…").Disabled(func() bool { return off() || editing() }).
					OnClick(a.do(func() { pg.confirm = confirmServerScripts }))
			})
		})
	})
	footNote("Import from t3.json copies its scripts into this project; edit t3.json to change the repository's own.")
}

// scriptOccasions says when the server runs or stops a script by itself.
func scriptOccasions(sc state.Script) string {
	var out []string
	if sc.OnCreate {
		when := "Runs when a worktree is created"
		if sc.WaitForIt() {
			when += ", before the agent starts"
		}
		out = append(out, when)
	}
	if sc.OnSettle {
		out = append(out, "Runs when a thread settles")
	}
	if sc.StopOnSettle {
		out = append(out, "Stops when its thread settles")
	}
	return strings.Join(out, " · ")
}
