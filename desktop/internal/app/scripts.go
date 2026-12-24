package app

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/fcode/desktop/internal/session"
	"github.com/fijar-lazuardy/fcode/desktop/internal/state"
)

const (
	subscribeTerminalsRPC = "subscribeTerminalMetadata"
	observeTerminalRPC    = "terminal.observe"

	outputView = 2 // of the changes panel

	// A terminal of this app is one script's, so that running it again takes
	// the place of the last run.
	scriptTerminal = "script-"

	scriptCols, scriptRows = 120, 40

	// How long a script counts as running before anything says that it does.
	scriptNoticed = 5 * time.Second
)

// runsState is what runs in the terminals of an environment while one of its
// threads is open. Guarded by Env.mu.
type runsState struct {
	terminals state.Terminals
	sub       subscription
	output    runOutput
}

// runOutput is the terminal shown in the Output view.
type runOutput struct {
	thread, id string
	loaded     bool
	err        string
	screen     state.Screen
	sub        subscription
}

// fileScripts are the scripts the open thread's repository suggests.
type fileScripts struct {
	place string // env, thread and folder they were read for
	list  []state.Script
}

// workFolder is where a thread's agent works, and its project's own folder.
// Called with e locked.
func (e *Env) workFolder(threadID string) (cwd, root string) {
	th, ok := e.summary(threadID)
	if !ok {
		return "", ""
	}
	for _, p := range e.shell.Projects {
		if p.ID == th.ProjectID {
			root = p.WorkspaceRoot
		}
	}
	if th.WorktreePath != nil && *th.WorktreePath != "" {
		return *th.WorktreePath, root
	}
	return root, root
}

// scripts lists what can be run in the open thread: the project's scripts,
// then those of its t3.json under names of their own. Called with e locked.
func (a *App) scripts(e *Env) []state.Script {
	th, ok := e.summary(a.threadID)
	if a.page != pageThread || !ok {
		return nil
	}
	var out []state.Script
	for _, p := range e.shell.Projects {
		if p.ID == th.ProjectID {
			out = slices.Clone(e.config.ScriptsFor(p))
		}
	}
	for _, f := range a.fileScripts.list {
		if !slices.ContainsFunc(out, func(o state.Script) bool { return strings.EqualFold(o.Name, f.Name) }) {
			out = append(out, f)
		}
	}
	return out
}

func scriptTerminalID(sc state.Script) string {
	name := strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			return r
		}
		return '-'
	}, strings.ToLower(firstNonEmpty(sc.ID, sc.Name)))
	return scriptTerminal + name[:min(len(name), 100)]
}

func terminalKey(e *Env, t state.Terminal) string { return e.ID() + "/" + t.ThreadID + "/" + t.ID }

// running reports a terminal with a command under way. The server can take half
// a minute to see that one started or ended, so the shell's own word goes first
// where its output is at hand. Called with e locked.
func (a *App) running(e *Env, t state.Terminal) bool {
	key := terminalKey(e, t)
	if a.scriptsStarting[key] || time.Since(a.scriptsStarted[key]) < scriptNoticed {
		return true
	}
	if o := &e.runs.output; t.Status == "running" && o.thread == t.ThreadID && o.id == t.ID {
		switch o.screen.Shell() {
		case state.ShellPrompt:
			return false
		case state.ShellBusy:
			return true
		}
	}
	return t.Running()
}

// syncRuns follows the terminals of the open thread's environment, and the
// output of the one in view.
func (a *App) syncRuns() {
	for _, e := range a.envs {
		e.lock()
		here := a.page == pageThread && a.envID == e.ID()
		if here && e.runs.sub == nil {
			e.watchTerminals()
		} else if !here && e.runs.sub != nil {
			e.runs.sub.Close()
			e.closeOutput()
			e.runs = runsState{}
		}
		if here {
			for _, t := range e.runs.terminals {
				o := &e.runs.output
				if t.Busy || o.thread == t.ThreadID && o.id == t.ID && o.screen.Shell() == state.ShellBusy {
					delete(a.scriptsStarted, terminalKey(e, t))
				}
			}
			a.syncOutput(e)
		}
		e.unlock()
	}
	a.readFileScripts()
}

// watchTerminals starts the stream. Called with e locked.
func (e *Env) watchTerminals() {
	e.runs.sub = e.backend.Subscribe(subscribeTerminalsRPC, func() any { return map[string]any{} }, func(v json.RawMessage) error {
		e.mu.Lock()
		err := e.runs.terminals.Apply(v)
		e.mu.Unlock()
		e.redraw()
		return err
	})
}

// shownTerminal is the terminal the open thread's Output view is on: the one
// picked, else the one last used. Called with e locked.
func (a *App) shownTerminal(e *Env) (state.Terminal, bool) {
	list := e.runs.terminals.Of(a.threadID)
	if len(list) == 0 {
		return state.Terminal{}, false
	}
	picked := a.getGitPanel(e).terminal
	if i := slices.IndexFunc(list, func(t state.Terminal) bool { return t.ID == picked }); i >= 0 {
		return list[i], true
	}
	return slices.MaxFunc(list, func(x, y state.Terminal) int { return strings.Compare(x.UpdatedAt, y.UpdatedAt) }), true
}

// syncOutput streams the terminal in view, and only that. Called with e locked.
func (a *App) syncOutput(e *Env) {
	t, ok := state.Terminal{}, false
	if a.rightPanelOpen[a.gitPanelKey(e)] && a.getGitPanel(e).view == outputView {
		t, ok = a.shownTerminal(e)
	}
	o := &e.runs.output
	if ok && o.sub != nil && o.thread == t.ThreadID && o.id == t.ID {
		return
	}
	e.closeOutput()
	if !ok {
		return
	}
	*o = runOutput{thread: t.ThreadID, id: t.ID}
	input := map[string]any{"threadId": t.ThreadID, "terminalId": t.ID}
	var sub subscription
	sub = e.backend.Subscribe(observeTerminalRPC, func() any { return input }, func(v json.RawMessage) error {
		e.mu.Lock()
		var err error
		if o.thread == t.ThreadID && o.id == t.ID { // not one that was left
			err = o.apply(v)
		}
		e.mu.Unlock()
		e.redraw()
		return err
	})
	o.sub = sub
}

func (e *Env) closeOutput() {
	if e.runs.output.sub != nil {
		e.runs.output.sub.Close()
	}
	e.runs.output = runOutput{}
}

// apply follows TerminalAttachStreamEvent in packages/contracts/src/terminal.ts.
func (o *runOutput) apply(raw json.RawMessage) error {
	var ev struct {
		Type     string `json:"type"`
		Data     string `json:"data"`
		Message  string `json:"message"`
		Snapshot struct {
			History string `json:"history"`
			Error   string `json:"error"`
			Cols    int    `json:"cols"`
			Rows    int    `json:"rows"`
		} `json:"snapshot"`
	}
	if err := json.Unmarshal(raw, &ev); err != nil {
		return err
	}
	switch ev.Type {
	case "snapshot", "started", "restarted":
		o.loaded, o.err = true, ev.Snapshot.Error
		o.screen.Reset(ev.Snapshot.Cols, ev.Snapshot.Rows)
		o.screen.Write(ev.Snapshot.History)
	case "output":
		o.screen.Write(ev.Data)
	case "cleared":
		o.screen.Clear()
	case "error":
		o.err = ev.Message
	}
	return nil
}

// readFileScripts reads the t3.json of the open thread's folder once per visit.
func (a *App) readFileScripts() {
	e := a.env(a.envID)
	if e == nil || a.page != pageThread {
		a.fileScripts = fileScripts{}
		return
	}
	e.lock()
	cwd, _ := e.workFolder(a.threadID)
	ready := e.conn.Kind == session.Ready
	e.unlock()
	place := e.ID() + "/" + a.threadID + "/" + cwd
	if cwd == "" || !ready || a.fileScripts.place == place {
		return
	}
	a.fileScripts = fileScripts{place: place}
	later(a, func(ctx context.Context) ([]state.Script, error) {
		raw, err := e.backend.Call(ctx, "projects.readFile", map[string]any{"cwd": cwd, "relativePath": "t3.json"})
		if err != nil {
			return nil, err
		}
		var res struct {
			Contents string `json:"contents"`
		}
		err = json.Unmarshal(raw, &res)
		return state.FileScripts(res.Contents), err
	}, func(list []state.Script, err error) {
		if err == nil && a.fileScripts.place == place { // most repositories have none
			a.fileScripts.list = list
		}
	})
}

// showOutput opens the Output view, on a terminal unless id is empty.
func (a *App) showOutput(e *Env, id string) {
	gp := a.getGitPanel(e)
	a.rightPanelOpen[a.gitPanelKey(e)] = true
	gp.view = outputView
	gp.viewIdx.Set(outputView)
	if id != "" {
		gp.terminal = id
	}
}

// runScript runs a script in the thread's folder and shows its output. One that
// is running is only shown.
func (a *App) runScript(e *Env, sc state.Script) {
	threadID, id := a.threadID, scriptTerminalID(sc)
	key := e.ID() + "/" + threadID + "/" + id
	e.lock()
	cwd, root := e.workFolder(threadID)
	i := slices.IndexFunc(e.runs.terminals, func(t state.Terminal) bool { return t.ThreadID == threadID && t.ID == id })
	known := i >= 0
	running := known && a.running(e, e.runs.terminals[i])
	e.unlock()
	a.showOutput(e, id)
	if running || cwd == "" || a.scriptsStarting[key] {
		return
	}
	a.scriptsStarting[key] = true
	env := map[string]any{"T3CODE_PROJECT_ROOT": root}
	open := map[string]any{"threadId": threadID, "terminalId": id, "cwd": cwd, "cols": scriptCols, "rows": scriptRows, "stopOnSettle": sc.StopOnSettle, "env": env}
	if cwd != root {
		open["worktreePath"], env["T3CODE_WORKTREE_PATH"] = cwd, cwd
	}
	at := map[string]any{"threadId": threadID, "terminalId": id}
	later(a, func(ctx context.Context) (json.RawMessage, error) {
		if known { // or the last run's output would lead this one's
			if _, err := e.backend.Call(ctx, "terminal.clear", at); err != nil {
				return nil, err
			}
		}
		if raw, err := e.backend.Call(ctx, "terminal.open", open); err != nil {
			return raw, err
		}
		// The space keeps it out of the shell's history, as other clients do.
		return e.backend.Call(ctx, "terminal.write", map[string]any{"threadId": threadID, "terminalId": id, "data": " " + sc.Command + "\r"})
	}, func(_ json.RawMessage, err error) {
		delete(a.scriptsStarting, key)
		if err != nil {
			a.toast = "Could not run " + sc.Name + ": " + friendly(err)
			return
		}
		a.scriptsStarted[key] = time.Now()
		a.opts.after(scriptNoticed, func() { a.post(func() {}) }) // one too quick to notice is over
	})
}

// terminalCall sends a command to a terminal of the open thread.
func (a *App) terminalCall(e *Env, tag, id, failed string, extra map[string]any) {
	payload := map[string]any{"threadId": a.threadID, "terminalId": id}
	for k, v := range extra {
		payload[k] = v
	}
	later(a, func(ctx context.Context) (json.RawMessage, error) {
		return e.backend.Call(ctx, tag, payload)
	}, func(_ json.RawMessage, err error) {
		if err != nil {
			a.toast = failed + friendly(err)
		}
	})
}

// canRun reports a thread whose scripts can be run now. Called with e locked.
func (a *App) canRun(e *Env) bool {
	cwd, _ := e.workFolder(a.threadID)
	return a.page == pageThread && cwd != "" && e.conn.Kind == session.Ready
}

// scriptMenu is the header's button that runs the project's scripts.
func (a *App) scriptMenu(e *Env) {
	busy := live(a, func() bool {
		return slices.ContainsFunc(e.runs.terminals.Of(a.threadID), func(t state.Terminal) bool { return a.running(e, t) })
	})
	label := func() string {
		if busy() {
			return "Run a script (one is running)"
		}
		return "Run a script"
	}
	toggleIconButton(iconPlay, label, busy).Disabled(live(a, func() bool { return !a.canRun(e) })).Menu(func(m *ui.Menu) {
		e.lock()
		list, terminals, keys := a.scripts(e), e.runs.terminals.Of(a.threadID), a.scriptKeys(e)
		th, _ := e.summary(a.threadID)
		projectID := th.ProjectID
		e.unlock()
		for _, sc := range list {
			title := "Run " + sc.Name
			if slices.ContainsFunc(terminals, func(t state.Terminal) bool { return t.ID == scriptTerminalID(sc) && a.running(e, t) }) {
				title = "Show " + sc.Name + " (running)"
			}
			item := m.Item(title).OnClick(a.do(func() { a.runScript(e, sc) }))
			if k := keys[sc.ID]; !k.IsZero() {
				item.Shortcut(k.Mods, k.Key)
			}
		}
		if len(list) == 0 {
			m.Item("No Scripts in This Project").Disabled(true)
		}
		m.Separator()
		m.Item("Show Output").OnClick(a.do(func() { a.showOutput(e, "") }))
		if projectID != "" {
			m.Item("Edit Scripts…").OnClick(a.do(func() { a.openProjectSettings(e, projectID) }))
		}
	})
}

// outputTab is a terminal as the Output view lists it.
type outputTab struct {
	id, title string
	running   bool
}

// terminalTitle names a terminal: its script, or what the server calls it.
func (a *App) terminalTitle(t state.Terminal, scripts []state.Script) string {
	for _, sc := range scripts {
		if scriptTerminalID(sc) == t.ID {
			return sc.Name
		}
	}
	if name, ok := strings.CutPrefix(t.ID, scriptTerminal); ok {
		return name
	}
	return firstNonEmpty(t.Label, t.ID)
}

// outputPane shows what the thread's terminals print. It takes no typing.
func (a *App) outputPane(e *Env) {
	gp := a.getGitPanel(e)
	muted := s.TextColor(s.Palette.TextMuted)
	tabs := live(a, func() []outputTab {
		scripts := a.scripts(e)
		var out []outputTab
		for _, t := range e.runs.terminals.Of(a.threadID) {
			out = append(out, outputTab{t.ID, a.terminalTitle(t, scripts), a.running(e, t)})
		}
		slices.SortStableFunc(out, func(x, y outputTab) int { return strings.Compare(strings.ToLower(x.title), strings.ToLower(y.title)) })
		return out
	})
	shown := live(a, func() state.Terminal { t, _ := a.shownTerminal(e); t.ExitCode = nil; return t })
	ui.Show(func() bool { return len(tabs()) > 0 }, func() {
		ui.Row().Style(s.Gap(4), s.Padding(8, 12, 4, 12), s.Wrap(true)).Children(func() {
			ui.For(tabs, func(t outputTab) string { return t.id }, func(t outputTab) {
				on := func() bool { return shown().ID == t.id }
				ui.ButtonBase().Label(t.title).Style(s.Padding(3, 8), s.Radius(6), s.Gap(6), s.Align(s.Center), lit(on, s.Palette.SurfacePressed, s.Palette.SurfacePressed)).
					Children(func() {
						ui.Text(t.title).Style(s.FontSize(12), s.SingleLine(true), s.MaxWidth(180))
						if t.running {
							ui.Text("running").Style(s.FontSize(11), s.TextColor(s.Palette.Accent))
						}
					}).
					OnClick(a.do(func() { gp.terminal = t.id }))
			})
		})
		ui.DynamicOn(func() [2]string { t := shown(); return [2]string{t.ThreadID, t.ID} }, func(at [2]string) { a.terminalOutput(e, at[1]) })
	}, func() {
		ui.Column().Style(s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Gap(6), s.Padding(24)).Children(func() {
			ui.Icon(iconPlay).Style(s.FontSize(22), s.TextColor(pal.subtle))
			ui.Text("Nothing has run in this thread yet.").Style(muted)
			ui.Text("Run a script with the button at the top. To add one, choose Edit Scripts there.").Style(muted, s.FontSize(12), s.TextAlign(s.Center))
		})
	})
}

func (a *App) terminalOutput(e *Env, id string) {
	mine := strings.HasPrefix(id, scriptTerminal)
	script := live(a, func() state.Script {
		for _, sc := range a.scripts(e) {
			if scriptTerminalID(sc) == id {
				return sc
			}
		}
		return state.Script{}
	})
	running := live(a, func() bool { t, ok := a.shownTerminal(e); return ok && a.running(e, t) })
	off := live(a, func() bool { return !a.canRun(e) })
	ui.Show(func() bool { return mine }, func() {
		ui.Row().Style(s.Gap(8), s.Padding(4, 12, 8, 12), s.Align(s.Center)).Children(func() {
			ui.Text(func() string { return script().Command }).Selectable().Style(s.Font("monospace"), s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.Grow(1), s.Basis(0), s.MinWidth(0))
			ui.Show(running, func() {
				ui.Button("Stop").Disabled(off).OnClick(a.do(func() {
					a.terminalCall(e, "terminal.write", id, "Not stopped: ", map[string]any{"data": "\x03"}) // Ctrl+C
				}))
			}, func() {
				ui.Show(func() bool { return script().Command != "" }, func() {
					ui.Button("Run again").Disabled(off).OnClick(a.do(func() { a.runScript(e, ui.Untrack(script)) }))
				})
				ui.Button("Close").Disabled(off).OnClick(a.do(func() {
					a.terminalCall(e, "terminal.close", id, "Not closed: ", map[string]any{"deleteHistory": true})
				}))
			})
		})
	})
	problem := live(a, func() string { return e.runs.output.err })
	ui.Show(func() bool { return problem() != "" }, func() {
		ui.Text(problem).Selectable().Style(s.TextColor(s.Palette.Danger), s.Padding(4, 12))
	})
	// The screen makes new lines on a change, so these stay as they are.
	lines := live(a, func() []state.Line {
		if o := &e.runs.output; o.id == id {
			return o.screen.Lines()
		}
		return nil
	})
	list := ui.List(lines, func(l state.Line) int { return l.N }, func(l state.Line, _ ui.ListRow) {
		a.outputLine(l.Text).Selectable().Style(s.Font("monospace"), s.FontSize(11), s.Padding(0, 12))
	}).EstimatedRowHeight(15).FollowEnd().Label("Output")
	list.Style(s.Grow(1), s.MinHeight(0), s.Padding(4, 0, 10, 0))
}
