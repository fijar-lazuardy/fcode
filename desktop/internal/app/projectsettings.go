package app

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/fcode/desktop/internal/session"
	"github.com/fijar-lazuardy/fcode/desktop/internal/state"
)

// Keys of the server's settings and what confirm asks about besides a script.
const (
	projectScriptsKey = "defaultProjectScripts"

	confirmServerScripts = "server-scripts"
	confirmProject       = "project"
	confirmScript        = "script/"
)

// projectSettings is the page about one project. A new one is made for each
// project opened; answers on their way hold on to the one they are for.
type projectSettings struct {
	env, id   string
	title     *ui.Signal[string]
	busy      bool        // a change is on its way; one at a time, as each builds on the last
	form      *scriptForm // the script being edited or added
	confirm   string      // what waits for a second click
	nameErr   string
	scriptErr string
	removeErr string
}

type scriptForm struct {
	id                             string // empty for a new script
	name, command                  *ui.Signal[string]
	create, wait, settle, stopping *ui.Signal[bool]
	err                            string
}

func newScriptForm(sc state.Script) *scriptForm {
	return &scriptForm{
		id: sc.ID, name: ui.NewSignal(sc.Name), command: ui.NewSignal(sc.Command),
		create: ui.NewSignal(sc.OnCreate), wait: ui.NewSignal(sc.WaitForIt()),
		settle: ui.NewSignal(sc.OnSettle), stopping: ui.NewSignal(sc.StopOnSettle),
	}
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
		a.projectPage = &projectSettings{env: e.ID(), id: id, title: ui.NewSignal(p.Title)}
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

func (a *App) projectMenu(m *ui.Menu, e *Env, id string) {
	m.Item("New Thread").OnClick(a.do(func() { a.choose(itemID("new", e.ID(), id)) }))
	m.Item("Project Settings…").OnClick(a.do(func() { a.openProjectSettings(e, id) }))
	m.Separator()
	a.projectOrderMenu(m, projectKey(e, id))
}

// projectFailed shows why a change was not made: on the page if it is still
// there, through show, else as a toast.
func (a *App) projectFailed(pg *projectSettings, show *string, msg string) {
	if a.page == pageProject && a.projectPage == pg {
		*show = msg
	} else {
		a.toast = msg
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
		a.toast = "Removed " + p.Title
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
	pg.busy, pg.scriptErr = true, ""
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

func (a *App) saveScript(e *Env, id string) {
	pg := a.projectPage
	f := pg.form
	if f == nil || pg.busy {
		return
	}
	name, command := strings.TrimSpace(f.name.Peek()), strings.TrimSpace(f.command.Peek())
	if name == "" || command == "" {
		f.err = "Enter a name and a command."
		return
	}
	e.lock()
	p, _ := e.project(id)
	list := e.config.ScriptsFor(p)
	i := slices.IndexFunc(list, func(sc state.Script) bool { return sc.ID == f.id })
	var sc state.Script
	switch {
	case i >= 0:
		sc = list[i] // with the fields this form does not show
	case f.id == "":
		sc.ID = e.config.NewScriptID(name, e.shell.Projects)
	}
	e.unlock()
	if sc.ID == "" {
		f.err = "This script was removed on another device. To keep it, add it as a new one."
		return
	}
	f.err = ""
	if wait := f.create.Peek() && f.wait.Peek(); wait != sc.WaitForIt() {
		sc.Async = nil
		if wait {
			sc.Async = new(bool)
		}
	}
	sc.Name, sc.Command, sc.OnCreate, sc.OnSettle, sc.StopOnSettle = name, command, f.create.Peek(), f.settle.Peek(), f.stopping.Peek()
	a.changeScripts(e, id, func(list []state.Script) []state.Script { return state.SaveScript(list, sc) }, func() { pg.form = nil })
}

// moveScript moves a script up (-1) or down (1).
func (a *App) moveScript(e *Env, id, scriptID string, by int) {
	a.changeScripts(e, id, func(list []state.Script) []state.Script {
		i := slices.IndexFunc(list, func(sc state.Script) bool { return sc.ID == scriptID })
		if j := i + by; i >= 0 && j >= 0 && j < len(list) {
			list[i], list[j] = list[j], list[i]
		}
		return list
	}, nil)
}

func (a *App) projectView(e *Env, id string) {
	pg := a.projectPage
	project := live(a, func() state.Project { p, _ := e.project(id); return p })
	muted := s.TextColor(s.Palette.TextMuted)
	off := live(a, func() bool { return pg.busy || e.conn.Kind != session.Ready })
	failure := func(msg *string) {
		text := live(a, func() string { return *msg })
		ui.Show(func() bool { return text() != "" }, func() {
			ui.Text(text).Role(ui.RoleAlert).Style(s.TextColor(s.Palette.Danger))
		})
	}
	a.settingsColumn(func() {
		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			iconButton(iconArrowLeft, "Back").OnClick(a.do(a.closeProjectSettings))
			ui.Text("Project settings").Style(s.FontSize(20), s.FontWeight(600), s.Grow(1), s.Basis(0), s.MinWidth(0))
			ui.Show(live(a, func() bool { return pg.busy }), func() { ui.Spinner() })
		})
		ui.Text(live(a, func() string { p, _ := e.project(id); return a.onServer(e, p.WorkspaceRoot) })).Selectable().Style(muted, s.Margin(0, 0, 8, 0))

		sectionLabel("Name")
		card().Style(s.Gap(8), s.Padding(12, 16)).Children(func() {
			rename := a.do(func() { a.renameProject(e, id) })
			ui.Row().Style(s.Wrap(true), s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.TextInput(pg.title).OnSubmit(rename).Label("Project name").Style(s.Grow(1), s.Basis(120), s.MinWidth(0))
				ui.Button("Rename").Disabled(func() bool {
					t := strings.TrimSpace(pg.title.Get())
					return off() || t == "" || t == project().Title
				}).OnClick(rename)
			})
			failure(&pg.nameErr)
		})
		ui.Watch(func() string { return project().Title }, func(now, was string) {
			if pg.title.Peek() == was {
				pg.title.Set(now) // renamed elsewhere
			}
		})

		sectionLabel("Scripts").Style(s.Margin(12, 0, 0, 0))
		failure(&pg.scriptErr)
		ui.Show(live(a, func() bool { return e.config.SettingsSeq > 0 }), func() { a.projectScripts(e, id, off) }, func() {
			ui.Text("They show once the server is connected.").Style(muted)
		})

		sectionLabel("Remove project").Style(s.Margin(12, 0, 0, 0))
		card().Style(s.Gap(10), s.Padding(12, 16)).Children(func() {
			failure(&pg.removeErr)
			ui.Show(live(a, func() bool { return pg.confirm == confirmProject }), func() {
				ui.Text(live(a, func() string {
					return "Remove “" + project().Title + "” from " + e.Label() + "? This can't be undone."
				})).Style(s.FontWeight(600))
				ui.Text("Deleted: all its threads, also archived ones, with their messages and attachments. Agents at work in them stop. Its scripts and other settings go too.")
				ui.Text(live(a, func() string {
					if e.config.DeletesWorktrees(id) {
						return "Kept: the folder " + project().WorkspaceRoot + " and everything in it. The threads' own worktrees are cleared away, as this server is set to do for deleted threads."
					}
					return "Kept: the folder " + project().WorkspaceRoot + " and everything in it, and the threads' own worktrees."
				}))
				ui.Text("Scheduled tasks of this project stay listed, but can no longer run. Delete them under Settings.")
				ui.Row().Style(s.Wrap(true), s.Gap(8)).Children(func() {
					dangerButton("Remove project").Disabled(off).OnClick(a.do(func() { a.removeProject(e, id) }))
					ui.Button("Keep it").OnClick(a.do(func() { pg.confirm = "" }))
				})
			}, func() {
				ui.Row().Style(s.Wrap(true), s.Gap(8), s.Align(s.Center)).Children(func() {
					ui.Text("Deletes the project's threads. The files in its folder stay.").Style(muted, s.Grow(1), s.Basis(160), s.MinWidth(0))
					ui.Button("Remove project…").Disabled(off).OnClick(a.do(func() { pg.confirm = confirmProject }))
				})
			})
		})
	})
}

func (a *App) projectScripts(e *Env, id string, off func() bool) {
	pg := a.projectPage
	muted := s.TextColor(s.Palette.TextMuted)
	small := s.FontSize(12)
	scripts := live(a, func() []state.Script { p, _ := e.project(id); return slices.Clone(e.config.ScriptsFor(p)) })
	own := live(a, func() bool { p, _ := e.project(id); return e.config.OwnScripts(p) })
	locked := live(a, func() bool { return e.config.Policy.Locks(projectScriptsKey) })
	adding := live(a, func() bool { return pg.form != nil && pg.form.id == "" })

	ui.Text(live(a, func() string {
		p, _ := e.project(id)
		switch {
		case e.config.Policy.Locks(projectScriptsKey):
			return e.config.Policy.Organization + " manages the scripts on this server, so they can't be changed here."
		case e.config.OwnScripts(p):
			return "Commands to run in a thread's folder. These belong to this project alone."
		}
		return "Commands to run in a thread's folder. This project uses the server's scripts. Once you change them here, it has its own copy, and the server's stay as they are."
	})).Style(muted)
	card().Children(func() {
		ui.Show(func() bool { return len(scripts()) == 0 && !adding() }, func() {
			ui.Text("No scripts.").Style(muted, s.Padding(12, 16))
		})
		ids := func() []string {
			var out []string
			for _, sc := range scripts() {
				out = append(out, sc.ID)
			}
			return out
		}
		ui.For(ids, func(id string) string { return id }, func(scriptID string) {
			line := ui.Column().Style(s.Padding(10, 16), s.Dynamic(func() s.Attr {
				if all := ids(); len(all) > 0 && all[0] != scriptID {
					return s.Of(s.BorderWidth(1, 0, 0, 0), s.BorderColor(s.Palette.Border))
				}
				return s.Attr{}
			}))
			line.Children(func() {
				ui.Show(live(a, func() bool { return pg.form != nil && pg.form.id == scriptID }), func() { a.scriptEditor(e, id, off) }, func() {
					a.scriptRow(e, id, scriptID, scripts, off, locked)
				})
			})
		})
		ui.Show(adding, func() {
			form := ui.Column().Style(s.Padding(12, 16), s.Dynamic(func() s.Attr {
				if len(scripts()) > 0 {
					return s.Of(s.BorderWidth(1, 0, 0, 0), s.BorderColor(s.Palette.Border))
				}
				return s.Attr{}
			}))
			form.Children(func() { a.scriptEditor(e, id, off) })
		})
	})
	ui.Show(live(a, func() bool { return pg.confirm == confirmServerScripts }), func() {
		card().Style(s.Gap(10), s.Padding(12, 16)).Children(func() {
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
			}))
			ui.Row().Style(s.Wrap(true), s.Gap(8)).Children(func() {
				ui.PrimaryButton("Use server scripts").Disabled(off).OnClick(a.do(func() {
					a.changeScripts(e, id, func([]state.Script) []state.Script { return nil }, nil)
				}))
				ui.Button("Keep them").OnClick(a.do(func() { pg.confirm = "" }))
			})
		})
	}, func() {
		ui.Show(func() bool { return !locked() }, func() {
			editing := live(a, func() bool { return pg.form != nil })
			ui.Row().Style(s.Wrap(true), s.Gap(8)).Children(func() {
				ui.Button("Add script").Disabled(func() bool { return off() || editing() }).
					OnClick(a.do(func() { pg.form, pg.confirm = newScriptForm(state.Script{}), "" }))
				ui.Show(own, func() {
					ui.Button("Use server scripts…").Disabled(func() bool { return off() || editing() }).
						OnClick(a.do(func() { pg.confirm = confirmServerScripts }))
				})
			})
		})
	})
	ui.Text("Scripts that come with the repository, in its t3.json, are changed in that file.").Style(muted, small)
}

func (a *App) scriptRow(e *Env, id, scriptID string, scripts func() []state.Script, off, locked func() bool) {
	pg := a.projectPage
	muted := s.TextColor(s.Palette.TextMuted)
	script := func() state.Script {
		for _, sc := range scripts() {
			if sc.ID == scriptID {
				return sc
			}
		}
		return state.Script{}
	}
	name := func() string { return script().Name }
	fixed := func() bool { return off() || pg.form != nil }
	ui.Column().Style(s.Gap(8)).Children(func() {
		ui.Row().Style(s.Gap(4), s.Align(s.Center)).Children(func() {
			ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(2)).Children(func() {
				ui.Text(name).Style(s.SingleLine(true))
				ui.Text(func() string { return strings.ReplaceAll(script().Command, "\n", " ↵ ") }).
					Style(s.Font("monospace"), s.FontSize(11), muted, s.SingleLine(true))
				when := func() string { return scriptOccasions(script()) }
				ui.Show(func() bool { return when() != "" }, func() { ui.Text(when).Style(s.FontSize(12), muted) })
			})
			ui.Show(func() bool { return !locked() }, func() {
				blocked := live(a, fixed)
				iconButton(iconPencil, func() string { return "Edit " + name() }).Disabled(blocked).
					OnClick(a.do(func() { pg.form, pg.confirm = newScriptForm(ui.Untrack(script)), "" }))
				iconButton(iconMore, func() string { return "More for " + name() }).Disabled(blocked).Menu(func(m *ui.Menu) {
					list := ui.Untrack(scripts)
					i := slices.IndexFunc(list, func(sc state.Script) bool { return sc.ID == scriptID })
					m.Item("Move Up").Disabled(i <= 0).OnClick(a.do(func() { a.moveScript(e, id, scriptID, -1) }))
					m.Item("Move Down").Disabled(i == len(list)-1).OnClick(a.do(func() { a.moveScript(e, id, scriptID, 1) }))
					m.Separator()
					m.Item("Remove…").Danger().OnClick(a.do(func() { pg.confirm = confirmScript + scriptID }))
				})
			})
		})
		ui.Show(live(a, func() bool { return pg.confirm == confirmScript+scriptID }), func() {
			ui.Text(func() string { return "Remove “" + name() + "” from this project?" })
			ui.Row().Style(s.Wrap(true), s.Gap(8)).Children(func() {
				dangerButton("Remove script").Disabled(off).OnClick(a.do(func() {
					a.changeScripts(e, id, func(list []state.Script) []state.Script {
						return slices.DeleteFunc(list, func(sc state.Script) bool { return sc.ID == scriptID })
					}, nil)
				}))
				ui.Button("Keep it").OnClick(a.do(func() { pg.confirm = "" }))
			})
		})
	})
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

func (a *App) scriptEditor(e *Env, id string, off func() bool) {
	pg := a.projectPage
	f := pg.form
	busy := live(a, func() bool { return pg.busy })
	muted := s.TextColor(s.Palette.TextMuted)
	save := a.do(func() { a.saveScript(e, id) })
	toggle := func(on *ui.Signal[bool], title, detail string) {
		ui.Row().Style(s.Gap(12), s.Align(s.Center)).Children(func() {
			ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(2)).Children(func() {
				ui.Text(title)
				ui.Text(detail).Style(s.FontSize(12), muted)
			})
			ui.Switch(on, "").Label(title).Disabled(busy)
		})
	}
	ui.Column().Style(s.Gap(10)).Children(func() {
		ui.TextInput(f.name).Placeholder("Name, such as Test").OnSubmit(save).Label("Script name").AutoFocus().Disabled(busy)
		ui.TextArea(f.command).Lines(1, 6).Placeholder("Command, such as npm test").Label("Command").Disabled(busy).Style(s.Font("monospace"), s.FontSize(12))
		toggle(f.create, "Run when a worktree is created", "For setup. Only one script of a project can do this.")
		ui.Show(f.create.Get, func() {
			toggle(f.wait, "Wait for it", "The agent starts once the script is done.")
		})
		toggle(f.settle, "Run when a thread settles", "In the thread's own worktree. Only one script of a project can do this.")
		toggle(f.stopping, "Stop when its thread settles", "For one that keeps running, such as a dev server.")
		failure := live(a, func() string { return f.err })
		ui.Show(func() bool { return failure() != "" }, func() {
			ui.Text(failure).Role(ui.RoleAlert).Style(s.TextColor(s.Palette.Danger))
		})
		ui.Row().Style(s.Wrap(true), s.Gap(8), s.Justify(s.End)).Children(func() {
			ui.Button("Cancel").Disabled(busy).OnClick(a.do(func() { pg.form = nil }))
			ui.PrimaryButton("Save script").Disabled(off).OnClick(save)
		})
	})
}
