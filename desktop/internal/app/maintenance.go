package app

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/lokal/desktop/internal/session"
	"github.com/fijar-lazuardy/lokal/desktop/internal/state"
)

const (
	maintenancePage = "Maintenance"

	databaseStorageRPC = "server.getDatabaseStorage"
	cleanupReportRPC   = "server.getStorageCleanupReport"

	cleanupTimeout = 10 * time.Minute
	updateTimeout  = 30 * time.Minute // it first waits for running agents to finish
	stopGrace      = 1500 * time.Millisecond
	shownProcesses = 6
)

// upkeep is what the maintenance page knows of a server.
type upkeep struct {
	page *upkeepPage     // nil while the page is closed
	busy map[string]bool // work that goes on when the page closes: "cleanup", or "update/" and a provider
}

// upkeepPage lives as long as the page is open, so an answer that comes late
// lands in one nobody shows. Streams write database and report, with the
// environment locked; the rest is the main thread's.
type upkeepPage struct {
	subs     []subscription
	database *state.DatabaseStorage
	report   *state.CleanupReport

	loaded, loading bool
	host            *state.HostResources
	processes       state.ProcessList
	stopping        map[string]bool // processes asked to stop, until the list says whether they did
	stopped         map[string]bool // processes that went on after they were asked to stop, by processKey
	stopFailed      string

	failures      []state.ServerFailure
	failuresRead  bool
	readingErrors bool
	errorsProblem string

	cleanupFailed string
	updateFailed  map[string]string // by provider instance

	showReport, showProcesses, copying bool
}

// syncUpkeep has the servers' data follow whether the page is open.
func (a *App) syncUpkeep() {
	open := a.page == pageSettings && a.settings.page == maintenancePage
	for _, e := range a.envs {
		e.lock()
		if !open {
			e.closeUpkeep()
		} else if e.upkeep.page == nil {
			e.openUpkeep()
		}
		u := e.upkeep.page
		load := open && !u.loaded && !u.loading && e.conn.Kind == session.Ready
		e.unlock()
		if load {
			a.loadProcesses(e, u, nil)
		}
	}
}

// openUpkeep is called with e locked.
func (e *Env) openUpkeep() {
	u := &upkeepPage{stopping: map[string]bool{}, stopped: map[string]bool{}, updateFailed: map[string]string{}}
	e.upkeep.page = u
	none := func() any { return map[string]any{} }
	u.subs = []subscription{
		e.backend.Subscribe(databaseStorageRPC, none, func(v json.RawMessage) error { return follow(e, &u.database, v) }),
		e.backend.Subscribe(cleanupReportRPC, none, func(v json.RawMessage) error { return follow(e, &u.report, v) }),
	}
}

// follow takes a stream's next value, null while the server has none.
func follow[T any](e *Env, into **T, v json.RawMessage) error {
	var next *T
	if err := json.Unmarshal(v, &next); err != nil {
		return err
	}
	e.mu.Lock()
	*into = next
	e.mu.Unlock()
	e.redraw()
	return nil
}

// closeUpkeep is called with e locked.
func (e *Env) closeUpkeep() {
	if e.upkeep.page == nil {
		return
	}
	for _, sub := range e.upkeep.page.subs {
		sub.Close()
	}
	e.upkeep.page = nil
}

func (e *Env) setBusy(work string, on bool) {
	if e.upkeep.busy == nil {
		e.upkeep.busy = map[string]bool{}
	}
	e.upkeep.busy[work] = on
}

func processKey(p state.ServerProcess) string {
	return strconv.Itoa(p.PID) + "/" + strconv.FormatInt(p.StartTimeMs, 10)
}

func (a *App) loadProcesses(e *Env, u *upkeepPage, done func()) {
	u.loading = true
	type loaded struct {
		host      *state.HostResources
		processes state.ProcessList
	}
	later(a, func(ctx context.Context) (loaded, error) {
		var out loaded
		if raw, err := e.backend.Call(ctx, "server.getHostResources", map[string]any{}); err == nil {
			_ = json.Unmarshal(raw, &out.host) // the page does without
		}
		raw, err := e.backend.Call(ctx, "server.getProcessDiagnostics", map[string]any{})
		if err == nil {
			out.processes, err = state.Processes(raw)
		}
		return out, err
	}, func(out loaded, err error) {
		u.loaded, u.loading = true, false
		u.host, u.processes = out.host, out.processes
		if err != nil {
			u.processes.Problem = friendly(err)
		}
		if done != nil {
			done()
		}
	})
}

// loadErrors reads the server's trace. It is some 100 MB, so the page does
// this only when asked.
func (a *App) loadErrors(e *Env, u *upkeepPage, done func()) {
	u.readingErrors, u.errorsProblem = true, ""
	type read struct {
		failures []state.ServerFailure
		problem  string
	}
	later(a, func(ctx context.Context) (read, error) {
		raw, err := e.backend.Call(ctx, "server.getTraceDiagnostics", map[string]any{})
		if err != nil {
			return read{}, err
		}
		var out read
		out.failures, out.problem, err = state.ServerFailures(raw)
		return out, err
	}, func(out read, err error) {
		u.readingErrors, u.failuresRead = false, err == nil
		u.failures, u.errorsProblem = out.failures, out.problem
		if err != nil {
			u.errorsProblem = friendly(err)
		}
		if done != nil {
			done()
		}
	})
}

func (a *App) maintenanceSettings() {
	a.eachEnv(func(e *Env) {
		// A new page of data gets a new view, so what is below can hold on to it.
		ui.DynamicOn(live(a, func() *upkeepPage {
			if e.conn.Kind != session.Ready {
				return nil
			}
			return e.upkeep.page
		}), func(u *upkeepPage) {
			if u == nil {
				serverHeading(e, nil)
				settingsCard(func() {
					ui.Text(live(a, func() string { return connectionStatus(e.conn) + " · This shows once the server is connected." })).
						Style(textControl, s.TextColor(s.Palette.TextMuted), s.Padding(12, 0))
				})
				return
			}
			a.upkeepView(e, u)
		})
	})
}

// note is a small line below a row's title. It takes no room while empty.
func note(text func() string, color s.Color) {
	ui.Show(func() bool { return text() != "" }, func() {
		ui.Text(text).Style(textSmall, s.TextColor(color))
	})
}

// upkeepRow is a row of a card: text on the left, a control on the right.
func upkeepRow(text, control func()) {
	ui.Row().Style(s.Wrap(true), s.GapX(16), s.GapY(8), s.Padding(12, 0), s.Align(s.Center)).Children(func() {
		ui.Column().Style(s.Grow(1), s.Basis(150), s.MinWidth(0), s.Gap(4)).Children(text)
		if control != nil {
			ui.Row().Style(s.Wrap(true), s.Gap(8), s.Align(s.Center), s.Shrink(0)).Children(control)
		}
	})
}

func (a *App) upkeepView(e *Env, u *upkeepPage) {
	serverHeading(e, func() {
		normalButton("Copy report", withIcon(iconCopy)).Label("Copy report: " + e.Label()).Tooltip("Without commands, folders or anything that looks like a secret").
			Disabled(live(a, func() bool { return u.copying || u.readingErrors })).
			OnClick(a.do(func() { a.copyReport(e, u) }))
	})
	ui.Show(live(a, func() bool { return hostLine(e.config.ServerVersion, u.host) != "" }), func() {
		ui.Text(live(a, func() string { return hostLine(e.config.ServerVersion, u.host) })).
			Style(textSmall, s.TextColor(s.Palette.TextMuted), s.Margin(0, 0, 8, 0))
	})
	settingsCard(func() {
		upkeepRow(func() {
			ui.Text("Threads and history").Style(textBody)
			note(live(a, func() string {
				if u.database != nil && u.database.ReclaimableBytes >= 100<<20 {
					return byteSize(int64(u.database.ReclaimableBytes)) + " of this is empty and gets used again. Attachments and worktrees come on top."
				}
				return "The server's database. Attachments and worktrees come on top."
			}), s.Palette.TextMuted)
		}, func() {
			ui.Text(live(a, func() string {
				if u.database == nil {
					return "Not measured yet"
				}
				return byteSize(int64(u.database.DatabaseBytes))
			})).Style(textControl, s.TextColor(s.Palette.TextMuted))
		})
		divided(func() { a.cleanupView(e, u) })
	})

	sectionHeading("Provider programs", nil)
	settingsCard(func() {
		ids := live(a, func() []string {
			var out []string
			for _, p := range e.config.Providers {
				if p.Installed {
					out = append(out, p.InstanceID)
				}
			}
			return out
		})
		ui.Show(func() bool { return len(ids()) == 0 }, func() { upkeepRow(func() { ui.Text("None are installed.").Style(textBody) }, nil) })
		ui.For(ids, func(id string) string { return id }, func(id string) {
			dividedUnlessFirst(func() bool { all := ids(); return len(all) > 0 && all[0] == id }, func() { a.providerVersion(e, u, id) })
		})
	})

	sectionHeading("Running now", func() {
		quietButton("Refresh", withIcon(iconRefresh)).Label("Refresh: " + e.Label()).Disabled(live(a, func() bool { return u.loading })).OnClick(a.do(func() {
			u.stopFailed = ""
			a.loadProcesses(e, u, nil)
		}))
	})
	ui.Text(live(a, func() string {
		list := u.processes.Processes
		switch {
		case !u.loaded:
			return "Loading…"
		case len(list) == 0 && u.processes.Problem != "":
			return "This server cannot show what it runs"
		case len(list) == 0:
			return "No agents, scripts or other programs"
		}
		cpu, memory := 0.0, int64(0)
		for _, p := range list {
			cpu += p.CPUPercent
			memory += p.Memory
		}
		return fmt.Sprintf("%d program%s · %.0f%% CPU · %s", len(list), plural(len(list)), cpu, byteSize(memory))
	})).Style(textSmall, s.TextColor(s.Palette.TextMuted), s.Margin(0, 0, 8, 0))
	note(live(a, func() string { return u.processes.Problem }), s.Palette.TextMuted)
	note(live(a, func() string { return u.stopFailed }), s.Palette.Danger)
	ui.Show(live(a, func() bool { return len(u.processes.Processes) > 0 }), func() {
		settingsCard(func() { a.processesView(e, u) })
	})

	sectionHeading("Recent errors", nil)
	settingsCard(func() { a.errorsView(e, u) })
}

// dividedUnlessFirst is divided for the rows of a list.
func dividedUnlessFirst(first func() bool, row func()) {
	ui.Column().Style(s.BorderColor(s.Palette.Border), s.Dynamic(func() s.Attr {
		if first() {
			return s.BorderWidth(0)
		}
		return s.BorderWidth(1, 0, 0, 0)
	})).Children(row)
}

func hostLine(version string, h *state.HostResources) string {
	var parts []string
	if version != "" {
		parts = append(parts, "Version "+version)
	}
	if h != nil {
		if h.CPU != nil {
			parts = append(parts, fmt.Sprintf("CPU %.0f%% of %d core%s", *h.CPU*100, h.CPUCount, plural(h.CPUCount)))
		}
		parts = append(parts, byteSize(h.AvailableMemory)+" of "+byteSize(h.TotalMemory)+" memory free")
	}
	return strings.Join(parts, " · ")
}

// cleanupOn reports that some rule is on. Called with e locked.
func (e *Env) cleanupOn() bool {
	c := &e.config
	return c.CleanupRulesFor("").Any() || c.FileCleanup.BrowserFilesAfterDays != nil || c.FileCleanup.LogsAfterDays != nil ||
		slices.ContainsFunc(e.shell.Projects, func(p state.Project) bool { return c.CleanupRulesFor(p.ID).Any() })
}

func (a *App) cleanupView(e *Env, u *upkeepPage) {
	confirm := "cleanup|" + e.ID()
	on := live(a, e.cleanupOn)
	busy := live(a, func() bool { return e.upkeep.busy["cleanup"] })
	confirming := live(a, func() bool { return a.settings.confirmRemove == confirm && !e.upkeep.busy["cleanup"] })
	upkeepRow(func() {
		ui.Text("Cleanup")
		note(live(a, func() string {
			switch {
			case !e.cleanupOn():
				return "No cleanup rule is on, so worktrees stay. Turn one on under Worktrees."
			case u.report == nil:
				return "Runs by itself every hour. It has not run since the server started."
			}
			return "Runs by itself every hour. " + cleanupResult(u.report)
		}), s.Palette.TextMuted)
		note(live(a, func() string { return u.cleanupFailed }), s.Palette.Danger)
	}, func() {
		ui.Show(on, func() {
			ui.Show(live(a, func() bool { return u.report != nil && len(u.report.Entries) > 0 }), func() {
				deleteButton(live(a, func() string {
					if u.showReport {
						return "Hide details"
					}
					return "Details"
				})).OnClick(a.do(func() { u.showReport = !u.showReport }))
			})
			normalButton(live(a, func() string {
				if e.upkeep.busy["cleanup"] {
					return "Cleaning up…"
				}
				return "Clean up now…"
			})).Disabled(func() bool { return busy() || confirming() }).OnClick(a.do(func() { a.settings.confirmRemove = confirm }))
		}, func() {
			normalButton("Open Worktrees").OnClick(a.do(func() { a.showSettingsPage(worktreesPage) }))
		})
	})
	ui.Show(confirming, func() {
		ui.Column().Style(s.Gap(8), s.Padding(0, 16, 16, 16)).Children(func() {
			ui.Text("Clean up " + e.Label() + " now? This deletes for good, where the rules allow it:")
			ui.For(live(a, e.cleanupPlan), func(line string) string { return line }, func(line string) {
				ui.Row().Style(s.Gap(8), s.Align(s.Start)).Children(func() {
					ui.Text("•")
					ui.Text(line).Style(s.Grow(1), s.Basis(0), s.MinWidth(0))
				})
			})
			ui.Text("Commits and branches stay.")
			buttonRow(func() {
				quietButton("Not now").OnClick(a.do(func() { a.settings.confirmRemove = "" }))
				finalDeleteButton("Clean up").OnClick(a.do(func() { a.cleanUp(e) }))
			})
		})
	})
	ui.DynamicOn(live(a, func() *state.CleanupReport {
		if !u.showReport {
			return nil
		}
		return u.report
	}), func(r *state.CleanupReport) {
		if r == nil {
			return
		}
		ui.Column().Style(s.Gap(12), s.Padding(0, 16, 16, 16)).Children(func() {
			for _, entry := range r.Entries {
				cleanupEntry(entry)
			}
			if r.OmittedCount > 0 {
				ui.Text(fmt.Sprintf("And %d more.", r.OmittedCount)).Style(textSmall, s.TextColor(s.Palette.TextMuted))
			}
		})
	})
}

func cleanupResult(r *state.CleanupReport) string {
	out := "Last run"
	if ago := relTime(r.FinishedAt); ago != "" {
		out += " " + ago + " ago"
	}
	if r.Counts.Removed == 0 && r.Counts.Failed == 0 {
		return out + ": nothing to delete."
	}
	out += ": " + strconv.Itoa(r.Counts.Removed) + " deleted"
	if r.BytesFreed > 0 {
		out += ", " + byteSize(int64(r.BytesFreed)) + " freed"
	}
	if r.Counts.Failed > 0 {
		out += ", " + strconv.Itoa(r.Counts.Failed) + " failed"
	}
	return out + "."
}

func cleanupEntry(entry state.CleanupEntry) {
	name := map[string]string{"browser-artifacts": "Browser files", "logs": "Old logs"}[entry.Kind]
	if name == "" {
		name = firstNonEmpty(entry.ThreadTitle, entry.Path, "Worktrees")
	}
	outcome, color := "Kept", s.Palette.TextMuted
	switch entry.Outcome {
	case "removed":
		outcome = "Deleted"
	case "failed":
		outcome, color = "Failed", s.Palette.Danger
	}
	if entry.Bytes != nil {
		outcome += " · " + byteSize(int64(*entry.Bytes))
	}
	ui.Column().Style(s.Gap(4)).Children(func() {
		ui.Text(name).Style(s.SingleLine(true))
		ui.Text(outcome+" · "+entry.Reason).Style(textSmall, s.TextColor(color))
		if entry.Path != "" && entry.Path != name {
			ui.Text(entry.Path).Selectable().Style(s.Font(monoFont), textSmall, s.TextColor(s.Palette.TextMuted))
		}
	})
}

// cleanupPlan says what a cleanup deletes now. The server cannot list it
// ahead, so this tells the rules. Called with e locked.
func (e *Env) cleanupPlan() []string {
	c := &e.config
	var lines []string
	if rules := c.CleanupRulesFor(""); rules.Any() {
		lines = append(lines, "The worktree folder of a thread that "+rulesText(rules))
	}
	for _, p := range e.shell.Projects {
		if !c.HasOwnCleanup(p.ID) {
			continue
		}
		if rules := c.CleanupRulesFor(p.ID); rules.Any() {
			lines = append(lines, "In "+p.Title+", by its own rules, that of a thread that "+rulesText(rules))
		} else {
			lines = append(lines, "No worktrees of "+p.Title+", where cleanup is off.")
		}
	}
	files := func(what string, days *float64) {
		if days != nil {
			lines = append(lines, what+" older than "+daysLabel(*days)+".")
		}
	}
	files("Browser screenshots and recordings", c.FileCleanup.BrowserFilesAfterDays)
	files("Old server logs", c.FileCleanup.LogsAfterDays)
	return append(lines, "What Git still holds of the undo history of deleted threads.")
}

func rulesText(r state.CleanupRules) string {
	var when []string
	if r.OnDelete {
		when = append(when, "was deleted")
	}
	if r.OnMerge {
		when = append(when, "has its pull request merged")
	}
	if d := r.SettledAfter; d != nil {
		if *d == 0 {
			when = append(when, "is settled")
		} else {
			when = append(when, "has been settled for "+daysLabel(*d))
		}
	}
	if d := r.AfterDays; d != nil {
		when = append(when, "has been inactive for "+daysLabel(*d))
	}
	if r.Unchanged {
		when = append(when, "is settled or archived without new commits")
	}
	text := strings.Join(when, ", or ") + ". "
	switch r.KeepWhen {
	case "any-local-files":
		return text + "One with any file not in Git stays, not counting node_modules."
	case "tracked-changes":
		return text + "One with changed files stays, but new files not added to Git and files Git ignores, such as .env, are lost. So is the whole folder of a thread without a project."
	}
	return text + "One with changed or new files stays, but files Git ignores, such as .env, are lost."
}

func (a *App) cleanUp(e *Env) {
	a.settings.confirmRemove = ""
	e.setBusy("cleanup", true)
	if u := e.upkeep.page; u != nil {
		u.cleanupFailed = ""
	}
	laterWithin(a, cleanupTimeout, func(ctx context.Context) (*state.CleanupReport, error) {
		raw, err := e.backend.Call(ctx, "server.runStorageCleanup", map[string]any{})
		if err != nil {
			return nil, err
		}
		var r state.CleanupReport
		err = json.Unmarshal(raw, &r)
		return &r, err
	}, func(r *state.CleanupReport, err error) {
		e.setBusy("cleanup", false)
		u := e.upkeep.page
		switch {
		case err != nil && u != nil:
			u.cleanupFailed = "The cleanup did not finish: " + friendly(err)
		case err != nil:
			a.fail("The cleanup of " + e.Label() + " did not finish: " + friendly(err))
		case u != nil:
			e.lock()
			u.report = r
			e.unlock()
		}
	})
}

func (a *App) providerVersion(e *Env, u *upkeepPage, id string) {
	provider := func() state.Provider { p, _ := e.config.Provider(id); return p }
	text := func(fn func(p state.Provider) string) func() string {
		return live(a, func() string { return fn(provider()) })
	}
	work := "update/" + id
	updating := live(a, func() bool { return e.upkeep.busy[work] || provider().Updating() })
	upkeepRow(func() {
		ui.Text(text(state.Provider.Name))
		note(text(func(p state.Provider) string {
			version := firstNonEmpty(p.CLIVersion(), "Version not known")
			switch newer := p.Newer(); {
			case newer == "" && p.VersionAdvisory != nil && p.VersionAdvisory.Status == "current":
				return version + " · Up to date"
			case newer == "":
				return version
			case p.NewerUnfit():
				return version + " · " + newer + " does not work with this server yet"
			default:
				return version + " · " + newer + " is available"
			}
		}), s.Palette.TextMuted)
		command := text(func(p state.Provider) string {
			if v := p.VersionAdvisory; p.Newer() != "" && !p.NewerUnfit() && !v.CanUpdate {
				return v.UpdateCommand
			}
			return ""
		})
		ui.Show(func() bool { return command() != "" }, func() {
			ui.Text("To update, run this on the server:").Style(textSmall, s.TextColor(s.Palette.TextMuted))
			ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Padding(4, 4, 4, 8), s.Radius(4), s.Background(s.Palette.SurfaceHover)).Children(func() {
				ui.Text(command).Selectable().Style(textSmall, s.Font(monoFont), s.Grow(1), s.Basis(0), s.MinWidth(0))
				iconButton(iconCopy, "Copy update command").OnClick(func() { a.copyText(ui.Untrack(command)) })
			})
		})
		progress := func(problem bool) func() string {
			return text(func(p state.Provider) string {
				if p.UpdateState == nil || problem != slices.Contains([]string{"failed", "unchanged"}, p.UpdateState.Status) {
					return ""
				}
				return p.UpdateState.Message
			})
		}
		note(progress(false), s.Palette.TextMuted)
		note(progress(true), s.Palette.Danger)
		note(live(a, func() string { return u.updateFailed[id] }), s.Palette.Danger)
	}, func() {
		ui.Show(updating, func() { ui.Spinner() }, func() {
			ui.Show(live(a, func() bool {
				p := provider()
				return p.Newer() != "" && !p.NewerUnfit() && p.VersionAdvisory.CanUpdate
			}), func() {
				normalButton("Update").Label(text(func(p state.Provider) string { return "Update " + p.Name() })).
					Tooltip("Waits for this provider's running work to finish first").
					OnClick(a.do(func() { a.updateProvider(e, id) }))
			})
		})
	})
}

func (a *App) updateProvider(e *Env, id string) {
	e.lock()
	p, _ := e.config.Provider(id)
	e.unlock()
	work := "update/" + id
	e.setBusy(work, true)
	if u := e.upkeep.page; u != nil {
		delete(u.updateFailed, id)
	}
	// How it goes and ends comes with the provider's own state.
	laterWithin(a, updateTimeout, func(ctx context.Context) (json.RawMessage, error) {
		return e.backend.Call(ctx, "server.updateProvider", map[string]any{"provider": p.Driver, "instanceId": id})
	}, func(_ json.RawMessage, err error) {
		e.setBusy(work, false)
		if err == nil {
			return
		}
		if u := e.upkeep.page; u != nil {
			u.updateFailed[id] = friendly(err)
		} else {
			a.fail(p.Name() + " on " + e.Label() + ": " + friendly(err))
		}
	})
}

func (a *App) processesView(e *Env, u *upkeepPage) {
	shown := live(a, func() []string {
		var keys []string
		for i, p := range u.processes.Processes {
			if i < shownProcesses || u.showProcesses {
				keys = append(keys, processKey(p))
			}
		}
		return keys
	})
	ui.For(shown, func(key string) string { return key }, func(key string) {
		dividedUnlessFirst(func() bool { all := shown(); return len(all) > 0 && all[0] == key }, func() { a.processRow(e, u, key) })
	})
	ui.Show(live(a, func() bool { return len(u.processes.Processes) > shownProcesses }), func() {
		divided(func() {
			ui.Row().Style(s.Padding(8, 0)).Children(func() {
				normalButton(live(a, func() string {
					if u.showProcesses {
						return "Show fewer"
					}
					return fmt.Sprintf("Show all %d", len(u.processes.Processes))
				})).OnClick(a.do(func() { u.showProcesses = !u.showProcesses }))
			})
		})
	})
}

func (a *App) processRow(e *Env, u *upkeepPage, key string) {
	process := func() state.ServerProcess {
		i := slices.IndexFunc(u.processes.Processes, func(p state.ServerProcess) bool { return processKey(p) == key })
		if i < 0 {
			return state.ServerProcess{}
		}
		return u.processes.Processes[i]
	}
	confirm := "process|" + e.ID() + "|" + key
	name := live(a, func() string { return process().Name() })
	confirming := live(a, func() bool { return a.settings.confirmRemove == confirm })
	asked := live(a, func() bool { return u.stopped[key] })
	// Off meanwhile, or a question to ask it would turn into one to force it.
	stopping := live(a, func() bool { return u.stopping[key] })
	upkeepRow(func() {
		ui.Text(name).Style(s.SingleLine(true))
		note(live(a, func() string {
			p := process()
			line := fmt.Sprintf("%.0f%% CPU · %s · running for %s", p.CPUPercent, byteSize(p.Memory), p.Elapsed)
			if u.stopped[key] {
				line += " · still running after it was asked to stop"
			}
			return line
		}), s.Palette.TextMuted)
	}, func() {
		deleteButton(func() string {
			if asked() {
				return "Force stop…"
			}
			return "Stop…"
		}).Label(func() string { return "Stop: " + name() }).Disabled(func() bool { return confirming() || stopping() }).
			OnClick(a.do(func() { a.settings.confirmRemove = confirm }))
	})
	ui.Show(confirming, func() {
		ui.Column().Style(s.Gap(8), s.Padding(0, 0, 12, 0)).Children(func() {
			ui.Text(func() string {
				if asked() {
					return "Force " + name() + " to stop? It ends at once and cannot save anything."
				}
				return "Ask " + name() + " to stop? What it is doing now is lost, and a thread that uses it stops too."
			})
			ui.Text(live(a, func() string {
				p := process()
				return fmt.Sprintf("Process %d: %s", p.PID, cut(p.Command, 300))
			})).Selectable().Style(s.Font(monoFont), textSmall, s.TextColor(s.Palette.TextMuted))
			buttonRow(func() {
				quietButton("Leave it").OnClick(a.do(func() { a.settings.confirmRemove = "" }))
				normalButton(func() string {
					if asked() {
						return "Force it to stop"
					}
					return "Stop it"
				}).OnClick(a.do(func() { a.stopProcess(e, u, process()) }))
			})
		})
	})
}

func cut(text string, limit int) string {
	if r := []rune(text); len(r) > limit {
		return string(r[:limit]) + "…"
	}
	return text
}

func (a *App) stopProcess(e *Env, u *upkeepPage, p state.ServerProcess) {
	a.settings.confirmRemove, u.stopFailed = "", ""
	key, signal := processKey(p), "SIGINT"
	if u.stopped[key] {
		signal = "SIGKILL"
	}
	u.stopping[key] = true
	later(a, func(ctx context.Context) (string, error) {
		raw, err := e.backend.Call(ctx, "server.signalProcess", map[string]any{"pid": p.PID, "startTimeMs": p.StartTimeMs, "signal": signal})
		if err != nil {
			return "", err
		}
		return state.SignalProblem(raw)
	}, func(problem string, err error) {
		if err != nil {
			problem = friendly(err)
		}
		if problem != "" {
			delete(u.stopping, key)
			u.stopFailed = p.Name() + " was not stopped: " + problem
			a.loadProcesses(e, u, nil)
			return
		}
		u.loading = true
		a.opts.after(stopGrace, func() {
			a.post(func() {
				a.loadProcesses(e, u, func() {
					delete(u.stopping, key)
					u.stopped[key] = true
				})
			})
		})
	})
}

func (a *App) errorsView(e *Env, u *upkeepPage) {
	upkeepRow(func() {
		ui.Text(live(a, func() string {
			switch {
			case u.readingErrors:
				return "Reading the server's log…"
			case u.errorsProblem != "":
				return "The server's log could not be read"
			case !u.failuresRead:
				return "Not read yet"
			case len(u.failures) == 0:
				return "No errors in the server's log"
			}
			return "The latest from the server's log"
		}))
		note(live(a, func() string {
			if u.errorsProblem == "" && !u.failuresRead && !u.readingErrors {
				return "Reading the server's log keeps it busy for a moment."
			}
			return u.errorsProblem
		}), s.Palette.TextMuted)
	}, func() {
		normalButton(live(a, func() string {
			if u.failuresRead {
				return "Read again"
			}
			return "Show errors"
		})).Disabled(live(a, func() bool { return u.readingErrors })).OnClick(a.do(func() { a.loadErrors(e, u, nil) }))
	})
	ui.For(live(a, func() []state.ServerFailure { return u.failures }), func(f state.ServerFailure) string { return f.Text }, func(f state.ServerFailure) {
		divided(func() {
			ui.Column().Style(s.Gap(4), s.Padding(8, 16)).Children(func() {
				ui.Text(cut(f.Text, 400)).Selectable()
				ui.Text(live(a, func() string { return failureTimes(f) })).Style(textSmall, s.TextColor(s.Palette.TextMuted))
			})
		})
	})
}

func failureTimes(f state.ServerFailure) string {
	ago := relTime(f.Last) + " ago"
	if f.Count > 1 {
		return fmt.Sprintf("%d times, last %s", f.Count, ago)
	}
	return ago
}
