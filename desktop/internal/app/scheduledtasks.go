package app

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/fcode/desktop/internal/session"
	"github.com/fijar-lazuardy/fcode/desktop/internal/state"
)

const (
	scheduledTasksPage         = "Scheduled tasks"
	subscribeScheduledTasksRPC = "scheduledTasks.subscribe"
)

// tasksState is a server's scheduled tasks while their page is open.
type tasksState struct {
	loaded   bool
	tasks    []state.ScheduledTask
	timeZone string // the server's
	sub      subscription
}

func (s *tasksState) task(id string) state.ScheduledTask {
	for _, t := range s.tasks {
		if t.ID == id {
			return t
		}
	}
	return state.ScheduledTask{}
}

// replace updates a task that is still listed.
func (s *tasksState) replace(t state.ScheduledTask) {
	if i := slices.IndexFunc(s.tasks, func(old state.ScheduledTask) bool { return old.ID == t.ID }); i >= 0 {
		s.tasks[i] = t
	}
}

// order lists the task ids for reading: those that will run, soonest first,
// then the rest by title.
func (s *tasksState) order() []string {
	tasks := slices.Clone(s.tasks)
	due := func(t state.ScheduledTask) bool { return t.Enabled && t.NextRunAt != "" }
	slices.SortStableFunc(tasks, func(x, y state.ScheduledTask) int {
		switch {
		case due(x) != due(y):
			return boolOrder(due(x))
		case due(x) && x.NextRunAt != y.NextRunAt:
			return strings.Compare(x.NextRunAt, y.NextRunAt)
		}
		return strings.Compare(strings.ToLower(x.Title), strings.ToLower(y.Title))
	})
	ids := make([]string, len(tasks))
	for i, t := range tasks {
		ids[i] = t.ID
	}
	return ids
}

// watchTasks follows the server's tasks. Every value is the whole list.
func (e *Env) watchTasks() {
	e.lock()
	defer e.unlock()
	if e.tasks.sub != nil {
		return
	}
	e.tasks.sub = e.backend.Subscribe(subscribeScheduledTasksRPC,
		func() any { return map[string]any{} },
		func(v json.RawMessage) error {
			tasks, zone, err := state.ScheduledTasks(v)
			if err != nil {
				return err
			}
			e.mu.Lock()
			e.tasks.tasks, e.tasks.timeZone, e.tasks.loaded = tasks, zone, true
			e.mu.Unlock()
			e.redraw()
			return nil
		})
}

func (e *Env) unwatchTasks() {
	e.lock()
	defer e.unlock()
	if e.tasks.sub != nil {
		e.tasks.sub.Close()
	}
	e.tasks = tasksState{}
}

func (a *App) scheduledTaskSettings() {
	ui.Text("Prompts each server runs by itself. To add or change one, ask an agent in a thread, such as “every weekday at 9, summarize new issues”.").
		Style(style.TextColor(style.Palette.TextMuted))
	a.eachEnv(a.envTasks)
}

func (a *App) envTasks(e *Env) {
	card().Children(func() {
		ui.Text(e.Label()).Style(style.FontWeight(style.Bold), style.Padding(14, 16))
		muted := func(text func() string) {
			ui.Text(text).Style(style.TextColor(style.Palette.TextMuted), style.Padding(0, 16, 14, 16))
		}
		ui.Show(live(a, func() bool { return e.tasks.loaded }), func() {
			ids := live(a, e.tasks.order)
			ui.Show(func() bool { return len(ids()) == 0 }, func() { muted(func() string { return "No scheduled tasks." }) })
			ui.For(ids, func(id string) string { return id }, func(id string) { a.taskRow(e, id) })
		}, func() {
			muted(live(a, func() string {
				if e.conn.Kind == session.Ready {
					return "Loading…"
				}
				return connectionStatus(e.conn) + " · Tasks show once the server is connected."
			}))
		})
	})
}

func (a *App) taskRow(e *Env, id string) {
	key := e.ID() + "/" + id
	task := func() state.ScheduledTask { return e.tasks.task(id) }
	text := func(fn func(t state.ScheduledTask) string) func() string {
		return live(a, func() string { return fn(task()) })
	}
	small := func(value func() string, color style.Color) {
		ui.Show(func() bool { return value() != "" }, func() {
			ui.Text(value).Style(style.FontSize(12), style.TextColor(color))
		})
	}
	off := live(a, func() bool { return a.settings.taskBusy[key] || e.conn.Kind != session.Ready })
	confirming := live(a, func() bool { return a.settings.confirmRemove == key })
	title := text(func(t state.ScheduledTask) string { return t.Title })

	ui.Column().Style(style.Gap(8), style.Padding(12, 16), style.BorderWidth(1, 0, 0, 0), style.BorderColor(style.Palette.Border)).Children(func() {
		ui.Row().Style(style.Gap(12), style.Align(style.Start)).Children(func() {
			ui.Column().Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.Gap(2)).Children(func() {
				ui.Text(title)
				ui.Text(text(func(t state.ScheduledTask) string { return firstLine(t.Prompt) })).
					Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.SingleLine(true))
				small(text(func(t state.ScheduledTask) string {
					return t.Schedule.Label(e.tasks.timeZone, time.Now()) + " · " + e.projectTitle(t.ProjectID)
				}), style.Palette.TextMuted)
				small(text(taskRuns), style.Palette.TextMuted)
				small(text(func(t state.ScheduledTask) string {
					if t.LastRunStatus != "failed" {
						return ""
					}
					return firstNonEmpty(t.LastRunError, "The last run failed.")
				}), style.Palette.Danger)
				small(text(func(t state.ScheduledTask) string { return t.BlockedByPolicy }), style.Palette.Warning)
			})
			a.taskSwitch(e, id, off, title)
		})
		ui.Show(confirming, func() {
			ui.Text(func() string { return "Delete “" + title() + "”? Threads it started stay." })
			ui.Row().Style(style.Wrap(true), style.Gap(8)).Children(func() {
				ui.PrimaryButton("Delete task").Disabled(off).OnClick(a.do(func() {
					a.settings.confirmRemove = ""
					a.taskCommand(e, id, "scheduledTasks.delete", nil, "deleted", nil)
				}))
				ui.Button("Keep it").OnClick(a.do(func() { a.settings.confirmRemove = "" }))
			})
		}, func() {
			ui.Row().Style(style.Wrap(true), style.Gap(8)).Children(func() {
				// Webhook tasks run only when their URL is requested.
				ui.Show(live(a, func() bool { return task().Schedule.Type != "webhook" }), func() {
					running := live(a, func() bool { return task().LastRunStatus == "running" })
					ui.Button("Run now").Label(func() string { return "Run now: " + title() }).
						Disabled(func() bool { return off() || running() }).
						OnClick(a.do(func() {
							name := title()
							a.taskCommand(e, id, "scheduledTasks.runNow", nil, "run", func(ok bool) {
								if !ok {
									return
								}
								e.lock()
								defer e.unlock()
								// A run that could not start is a reply too, not an error.
								if e.tasks.task(id).LastRunStatus == "failed" {
									a.toast = "Could not start: " + name
									return
								}
								a.toast = "Started: " + name
							})
						}))
				})
				thread := live(a, func() string {
					if _, ok := e.summary(task().ThreadID); ok {
						return task().ThreadID
					}
					return ""
				})
				ui.Show(func() bool { return thread() != "" }, func() {
					ui.Button("Open thread").OnClick(a.do(func() { a.choose(itemID("thread", e.ID(), thread())) }))
				})
				ui.Button("Delete…").Disabled(off).OnClick(a.do(func() { a.settings.confirmRemove = key }))
			})
		})
	})
}

// taskSwitch pauses and resumes a task. It ends up at what the server has, so
// it goes back when a change fails.
func (a *App) taskSwitch(e *Env, id string, off func() bool, title func() string) {
	enabled := live(a, func() bool { return e.tasks.task(id).Enabled })
	on := ui.NewSignal(false)
	ui.Watch(enabled, func(now, _ bool) { on.Set(now) })
	ui.Switch(on, "").Label(func() string { return "Enabled: " + title() }).Disabled(off).OnChange(a.do(func() {
		what := "paused"
		if on.Peek() {
			what = "resumed"
		}
		a.taskCommand(e, id, "scheduledTasks.setEnabled", map[string]any{"enabled": on.Peek()}, what, func(bool) {
			e.lock()
			defer e.unlock()
			on.Set(e.tasks.task(id).Enabled)
		})
	}))
}

// taskRuns says when a task runs next and how its last run went; a failure
// has a line of its own.
func taskRuns(t state.ScheduledTask) string {
	var parts []string
	at := func(iso string) string {
		tm, err := time.Parse(time.RFC3339, iso)
		if err != nil {
			return ""
		}
		return tm.Local().Format("Jan 2, 15:04")
	}
	next := at(t.NextRunAt)
	switch {
	case !t.Enabled && t.Schedule.Type == "once" && t.LastRunAt != "": // it is done
	case !t.Enabled:
		parts = append(parts, "Paused")
	case next != "":
		parts = append(parts, "Next run "+next)
	}
	switch last := at(t.LastRunAt); {
	case t.LastRunStatus == "running":
		parts = append(parts, "Running now")
	case last != "":
		parts = append(parts, "Last run "+last)
	default:
		parts = append(parts, "Never run")
	}
	return strings.Join(parts, " · ")
}

// taskCommand runs a command on a task and shows the task as the server
// answers it, which can be before its stream does.
func (a *App) taskCommand(e *Env, id, tag string, extra map[string]any, what string, done func(ok bool)) {
	key := e.ID() + "/" + id
	e.lock()
	title := e.tasks.task(id).Title
	e.unlock()
	a.settings.taskBusy[key], a.settings.err = true, ""
	payload := map[string]any{"id": id}
	for k, v := range extra {
		payload[k] = v
	}
	later(a, func(ctx context.Context) (json.RawMessage, error) {
		return e.backend.Call(ctx, tag, payload)
	}, func(raw json.RawMessage, err error) {
		delete(a.settings.taskBusy, key)
		if err == nil {
			var res struct {
				Task state.ScheduledTask `json:"task"`
			}
			if json.Unmarshal(raw, &res) == nil {
				e.lock()
				e.tasks.replace(res.Task)
				e.unlock()
			}
		}
		if done != nil {
			done(err == nil)
		}
		switch {
		case err == nil:
		case a.page == pageSettings && a.settings.page == scheduledTasksPage:
			a.settings.err = "“" + title + "” was not " + what + ": " + friendly(err)
		default:
			a.toast = "“" + title + "” was not " + what + ": " + friendly(err)
		}
	})
}

// projectTitle names a project of the server. Called with e locked.
func (e *Env) projectTitle(id string) string {
	for _, p := range e.shell.Projects {
		if p.ID == id {
			return p.Title
		}
	}
	return "Unknown project"
}
