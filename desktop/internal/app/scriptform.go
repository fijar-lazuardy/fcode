package app

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/lokal/desktop/internal/session"
	"github.com/fijar-lazuardy/lokal/desktop/internal/state"
)

const projectScriptsKey = "defaultProjectScripts"

// scriptHost connects the shared script list and editor to either a project's
// scripts or a server's default scripts.
type scriptHost struct {
	e          *Env
	projectID  string // empty for server default scripts
	scripts    func() []state.Script
	locked     func() bool
	busy       *bool
	form       **scriptForm
	confirm    *string
	err        *string
	note       *string
	stillHere  func() bool
	save       func(edit func([]state.Script) []state.Script, done func())
	importFile func() // nil for server default scripts
}

type serverScriptState struct {
	busy    bool
	form    *scriptForm
	confirm string
	err     string
}

func (a *App) serverScriptStateFor(e *Env) *serverScriptState {
	ss := a.settings.serverScripts[e.ID()]
	if ss == nil {
		ss = &serverScriptState{}
		a.settings.serverScripts[e.ID()] = ss
	}
	return ss
}

func (a *App) projectScriptHost(e *Env, id string) *scriptHost {
	pg := a.projectPage
	return &scriptHost{
		e:         e,
		projectID: id,
		scripts:   live(a, func() []state.Script { p, _ := e.project(id); return slices.Clone(e.config.ScriptsFor(p)) }),
		locked:    live(a, func() bool { return e.config.Policy.Locks(projectScriptsKey) }),
		busy:      &pg.busy,
		form:      &pg.form,
		confirm:   &pg.confirm,
		err:       &pg.scriptErr,
		note:      &pg.scriptNote,
		stillHere: func() bool { return a.page == pageProject && a.projectPage == pg },
		save:      func(edit func([]state.Script) []state.Script, done func()) { a.changeScripts(e, id, edit, done) },
		importFile: func() {
			a.importProjectScripts(e, id)
		},
	}
}

func (a *App) serverScriptHost(e *Env, ss *serverScriptState) *scriptHost {
	return &scriptHost{
		e:       e,
		scripts: live(a, func() []state.Script { return slices.Clone(e.config.ServerScripts()) }),
		locked:  live(a, func() bool { return e.config.Policy.Locks(projectScriptsKey) }),
		busy:    &ss.busy,
		form:    &ss.form,
		confirm: &ss.confirm,
		err:     &ss.err,
		stillHere: func() bool {
			return a.page == pageSettings && a.settings.page == threadsPage && a.settings.serverScripts[e.ID()] == ss
		},
		save: func(edit func([]state.Script) []state.Script, done func()) {
			a.changeServerScripts(e, ss, edit, done)
		},
	}
}

func (a *App) changeServerScripts(e *Env, ss *serverScriptState, edit func([]state.Script) []state.Script, done func()) {
	if ss.busy {
		return
	}
	e.lock()
	list, seq := edit(slices.Clone(e.config.ServerScripts())), e.config.SettingsSeq
	e.unlock()
	if seq == 0 {
		return
	}
	ss.busy, ss.err = true, ""
	patch := state.ServerScriptsPatch(list)
	later(a, func(ctx context.Context) (json.RawMessage, error) {
		return e.backend.Call(ctx, "server.updateSettings", map[string]any{"patch": patch})
	}, func(raw json.RawMessage, err error) {
		ss.busy = false
		if err != nil {
			show := &ss.err
			if ss.form != nil {
				show = &ss.form.err
			}
			msg := "Default scripts for " + e.Label() + " not saved: " + friendly(err)
			if a.page == pageSettings && a.settings.page == threadsPage && a.settings.serverScripts[e.ID()] == ss {
				*show = msg
			} else {
				a.fail(msg)
			}
			return
		}
		e.lock()
		e.config.ApplySettings(raw, seq)
		e.unlock()
		ss.confirm = ""
		if done != nil {
			done()
		}
	})
}

func scriptIconSVG(name string) *ui.SVG {
	switch name {
	case "test":
		return iconListTodo
	case "lint":
		return iconShieldCheck
	case "configure":
		return iconSettings
	case "build":
		return iconWrench
	case "debug":
		return iconCode
	}
	return iconPlay
}

func scriptIconLabel(name string) string {
	if name == "" {
		return "Play"
	}
	return strings.ToUpper(name[:1]) + name[1:]
}

func shortcutFromScriptKey(r state.ScriptKey) (ui.KeyShortcut, bool) {
	key := r.Key
	switch key {
	case " ":
		key = "space"
	case "esc":
		key = "escape"
	default:
		key = strings.TrimPrefix(key, "arrow")
	}
	k, err := parseKeys(key)
	if err != nil {
		return ui.KeyShortcut{}, false
	}
	for _, m := range []struct {
		on  bool
		mod ui.Modifiers
	}{{r.Mod, ui.Cmd}, {r.Meta, ui.Super}, {r.Ctrl, ui.Ctrl}, {r.Shift, ui.Shift}, {r.Alt, ui.Alt}} {
		if m.on {
			k.Mods |= m.mod
		}
	}
	return k, !k.IsZero()
}

func scriptKeyFromShortcut(scriptID string, k ui.KeyShortcut) (state.ScriptKey, bool) {
	if k.IsZero() {
		return state.ScriptKey{}, false
	}
	name := strings.ToLower(writeKeys(ui.KeyShortcut{Key: k.Key}, ui.KeyShortcut.Accelerator))
	switch name {
	case "left", "right", "up", "down":
		name = "arrow" + name
	}
	if name == "" {
		return state.ScriptKey{}, false
	}
	sk := state.ScriptKey{Script: scriptID, Key: name}
	mods := k.Mods
	if mods&ui.Cmd != 0 {
		sk.Mod = true
		mods &^= ui.Cmd
	}
	sk.Meta = mods&ui.Super != 0
	sk.Ctrl = mods&ui.Ctrl != 0
	sk.Alt = mods&ui.Alt != 0
	sk.Shift = mods&ui.Shift != 0
	return sk, true
}

func scriptKeyLabel(r state.ScriptKey) string {
	if k, ok := shortcutFromScriptKey(r); ok {
		return keysText(k)
	}
	key, _ := r.Rule()["key"].(string)
	return key
}

// activeScriptRule returns the last rule for scriptID that holds here.
func activeScriptRule(c *state.Config, scriptID string) *state.ScriptKey {
	if scriptID == "" {
		return nil
	}
	for _, r := range slices.Backward(c.ScriptRules(scriptID)) {
		if !r.Off {
			cp := r
			return &cp
		}
	}
	return nil
}

func inactiveScriptRules(c *state.Config, scriptID string) []state.ScriptKey {
	if scriptID == "" {
		return nil
	}
	var out []state.ScriptKey
	for _, r := range c.ScriptRules(scriptID) {
		if r.Off {
			out = append(out, r)
		}
	}
	return out
}

func newScriptFormFor(c *state.Config, sc state.Script) *scriptForm {
	f := &scriptForm{
		id:           sc.ID,
		name:         ui.NewSignal(sc.Name),
		command:      ui.NewSignal(sc.Command),
		create:       ui.NewSignal(sc.OnCreate),
		wait:         ui.NewSignal(sc.WaitForIt()),
		settle:       ui.NewSignal(sc.OnSettle),
		stopping:     ui.NewSignal(sc.StopOnSettle),
		previewURL:   ui.NewSignal(sc.PreviewURL),
		opensPreview: ui.NewSignal(sc.OpensPreview),
		icon:         ui.NewSignal(sc.Icon()),
		shortcut:     ui.NewSignal(ui.KeyShortcut{}),
		iconOpen:     ui.NewSignal(false),
		startOpen:    ui.NewSignal(false),
	}
	if active := activeScriptRule(c, sc.ID); active != nil {
		f.initialRule = active
		if k, ok := shortcutFromScriptKey(*active); ok {
			f.initialKey = k
			f.shortcut.Set(k)
		}
	}
	return f
}

func scriptJSON(sc state.Script) string {
	b, _ := json.Marshal(sc)
	return string(b)
}

func (a *App) scriptShortcutConflict(h *scriptHost, scriptID string, k ui.KeyShortcut) string {
	if why := whyNot(k); why != "" {
		return why
	}
	if owner := a.keyOwner(k, -1); owner != "" {
		return "Used by “" + owner + "”"
	}
	h.e.lock()
	defer h.e.unlock()
	var list []state.Script
	if h.projectID != "" {
		p, _ := h.e.project(h.projectID)
		list = h.e.config.ScriptsFor(p)
	} else {
		list = h.e.config.ServerScripts()
	}
	for _, sc := range list {
		if sc.ID == scriptID {
			continue
		}
		if r := activeScriptRule(&h.e.config, sc.ID); r != nil {
			if other, ok := shortcutFromScriptKey(*r); ok && other == k {
				return "Used by “" + sc.Name + "”"
			}
		}
	}
	return ""
}

func (a *App) saveScriptForHost(h *scriptHost) {
	f := *h.form
	if f == nil || *h.busy {
		return
	}
	name, command := strings.TrimSpace(f.name.Peek()), strings.TrimSpace(f.command.Peek())
	if name == "" || command == "" {
		f.err = "Enter a name and a command."
		return
	}
	h.e.lock()
	var list []state.Script
	if h.projectID != "" {
		p, _ := h.e.project(h.projectID)
		list = h.e.config.ScriptsFor(p)
	} else {
		list = h.e.config.ServerScripts()
	}
	i := slices.IndexFunc(list, func(sc state.Script) bool { return sc.ID == f.id })
	var prev, sc state.Script
	switch {
	case i >= 0:
		prev, sc = list[i], list[i] // keeps fields this form does not show
	case f.id == "":
		sc.ID = h.e.config.NewScriptID(name, h.e.shell.Projects)
	}
	h.e.unlock()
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
	previewURL := strings.TrimSpace(f.previewURL.Peek())
	opensPreview := previewURL != "" && f.opensPreview.Peek()
	sc.Name, sc.Command = name, command
	sc.OnCreate, sc.OnSettle, sc.StopOnSettle = f.create.Peek(), f.settle.Peek(), f.stopping.Peek()
	sc.PreviewURL, sc.OpensPreview = previewURL, opensPreview
	sc.SetIcon(f.icon.Peek())

	scriptChanged := i < 0 || scriptJSON(prev) != scriptJSON(sc)
	newKey := f.shortcut.Peek()
	keyChanged := newKey != f.initialKey
	if !scriptChanged && !keyChanged {
		*h.form = nil
		return
	}
	saveKey := func(savedBefore bool) {
		if !keyChanged {
			*h.form = nil
			return
		}
		// Keep the assigned ID if saving the key fails so retrying does not duplicate the script.
		f.id = sc.ID
		a.saveScriptKey(h, f, sc.ID, newKey, savedBefore)
	}
	if !scriptChanged {
		saveKey(false)
		return
	}
	h.save(func(list []state.Script) []state.Script { return state.SaveScript(list, sc) }, func() { saveKey(true) })
}

func (a *App) saveScriptKey(h *scriptHost, f *scriptForm, scriptID string, k ui.KeyShortcut, scriptSaved bool) {
	if *h.busy {
		return
	}
	var method string
	var payload map[string]any
	if k.IsZero() {
		if f.initialRule == nil {
			*h.form = nil
			return
		}
		method, payload = "server.removeKeybinding", f.initialRule.Rule()
	} else {
		sk, ok := scriptKeyFromShortcut(scriptID, k)
		if !ok {
			f.err = "This shortcut can't be saved for the server."
			return
		}
		method, payload = "server.upsertKeybinding", sk.Rule()
		if f.initialRule != nil {
			payload["replace"] = f.initialRule.Rule()
		}
	}
	*h.busy = true
	later(a, func(ctx context.Context) (json.RawMessage, error) {
		return h.e.backend.Call(ctx, method, payload)
	}, func(raw json.RawMessage, err error) {
		*h.busy = false
		if err != nil {
			prefix := "Shortcut not saved: "
			if scriptSaved {
				prefix = "Script saved, but shortcut not saved: "
			}
			msg := prefix + friendly(err)
			if h.stillHere() && *h.form == f {
				f.err = msg
			} else {
				a.fail(msg)
			}
			return
		}
		h.e.lock()
		h.e.config.ApplyScriptKeys(raw)
		h.e.unlock()
		if issue := keybindingIssue(raw); issue != "" {
			a.fail(issue)
		}
		if *h.form == f {
			*h.form = nil
		}
	})
}

func (a *App) removeScriptRule(h *scriptHost, rule state.ScriptKey) {
	if *h.busy {
		return
	}
	*h.busy = true
	if f := *h.form; f != nil {
		f.err = ""
	}
	later(a, func(ctx context.Context) (json.RawMessage, error) {
		return h.e.backend.Call(ctx, "server.removeKeybinding", rule.Rule())
	}, func(raw json.RawMessage, err error) {
		*h.busy = false
		if err != nil {
			msg := "Shortcut not removed: " + friendly(err)
			if f := *h.form; h.stillHere() && f != nil {
				f.err = msg
			} else if h.stillHere() {
				*h.err = msg
			} else {
				a.fail(msg)
			}
			return
		}
		h.e.lock()
		h.e.config.ApplyScriptKeys(raw)
		h.e.unlock()
		if f := *h.form; f != nil && f.initialRule != nil && sameScriptRule(*f.initialRule, rule) {
			f.initialRule, f.initialKey = nil, ui.KeyShortcut{}
			f.shortcut.Set(ui.KeyShortcut{})
		}
	})
}

func sameScriptRule(a, b state.ScriptKey) bool {
	return a.Script == b.Script && a.Key == b.Key && a.Meta == b.Meta && a.Ctrl == b.Ctrl &&
		a.Shift == b.Shift && a.Alt == b.Alt && a.Mod == b.Mod && a.When == b.When
}

func keybindingIssue(raw json.RawMessage) string {
	var res struct {
		Issues []struct {
			Message string `json:"message"`
		} `json:"issues"`
	}
	if json.Unmarshal(raw, &res) == nil && len(res.Issues) > 0 {
		return res.Issues[0].Message
	}
	return ""
}

func (a *App) importProjectScripts(e *Env, id string) {
	pg := a.projectPage
	if pg.busy {
		return
	}
	e.lock()
	p, ok := e.project(id)
	ready := e.conn.Kind == session.Ready
	e.unlock()
	if !ok || !ready || p.WorkspaceRoot == "" {
		return
	}
	pg.busy, pg.scriptErr, pg.scriptNote, pg.confirm = true, "", "", ""
	later(a, func(ctx context.Context) (json.RawMessage, error) {
		return e.backend.Call(ctx, "projects.readFile", map[string]any{
			"cwd": p.WorkspaceRoot, "relativePath": "t3.json", "allowMissing": true,
		})
	}, func(raw json.RawMessage, err error) {
		pg.busy = false
		if err != nil {
			if isMissingFile(err) {
				a.projectFailed(pg, &pg.scriptErr, "No t3.json found in this project.")
			} else {
				a.projectFailed(pg, &pg.scriptErr, "Could not read t3.json: "+friendly(err))
			}
			return
		}
		var res struct {
			Contents  string `json:"contents"`
			Truncated bool   `json:"truncated"`
			Exists    *bool  `json:"exists"`
		}
		if json.Unmarshal(raw, &res) != nil {
			a.projectFailed(pg, &pg.scriptErr, "Could not read t3.json.")
			return
		}
		if res.Exists != nil && !*res.Exists {
			a.projectFailed(pg, &pg.scriptErr, "No t3.json found in this project.")
			return
		}
		if res.Truncated {
			a.projectFailed(pg, &pg.scriptErr, "t3.json is too large to import.")
			return
		}
		found := state.FileScripts(res.Contents)
		if len(found) == 0 {
			if !validProjectJSON(res.Contents) {
				a.projectFailed(pg, &pg.scriptErr, "Could not parse t3.json.")
			} else {
				a.projectFailed(pg, &pg.scriptNote, "No scripts found in t3.json.")
			}
			return
		}
		e.lock()
		curProject, _ := e.project(id)
		existing := e.config.ScriptsFor(curProject)
		var added []state.Script
		skipped := 0
		hasCreate := slices.ContainsFunc(existing, func(sc state.Script) bool { return sc.OnCreate })
		hasSettle := slices.ContainsFunc(existing, func(sc state.Script) bool { return sc.OnSettle })
		takenProjects := append(slices.Clone(e.shell.Projects), state.Project{})
		for _, raw := range found {
			name := strings.TrimSpace(raw.Name)
			dup := slices.ContainsFunc(existing, func(o state.Script) bool { return strings.EqualFold(o.Name, name) }) ||
				slices.ContainsFunc(added, func(o state.Script) bool { return strings.EqualFold(o.Name, name) })
			if dup {
				skipped++
				continue
			}
			takenProjects[len(takenProjects)-1].Scripts = added
			imp := raw.Imported(e.config.NewScriptID(name, takenProjects))
			if imp.OnCreate {
				if hasCreate {
					imp.OnCreate, imp.Async = false, nil
				} else {
					hasCreate = true
				}
			}
			if imp.OnSettle {
				if hasSettle {
					imp.OnSettle = false
				} else {
					hasSettle = true
				}
			}
			added = append(added, imp)
		}
		e.unlock()
		if len(added) == 0 {
			a.projectFailed(pg, &pg.scriptNote, "All scripts from t3.json are already in this project.")
			return
		}
		a.changeScripts(e, id, func(list []state.Script) []state.Script {
			for _, sc := range added {
				list = state.SaveScript(list, sc)
			}
			return list
		}, func() {
			msg := fmt.Sprintf("Imported %d script from t3.json.", len(added))
			if len(added) != 1 {
				msg = fmt.Sprintf("Imported %d scripts from t3.json.", len(added))
			}
			if skipped > 0 {
				msg = strings.TrimSuffix(msg, ".") + fmt.Sprintf(" (%d already present).", skipped)
			}
			pg.scriptNote = msg
		})
	})
}

func isMissingFile(err error) bool {
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "enoent") || strings.Contains(msg, "no such file") || strings.Contains(msg, "not found")
}

// validProjectJSON accepts JSONC comments and trailing commas, matching state.FileScripts.
func validProjectJSON(contents string) bool {
	var v map[string]any
	if json.Unmarshal([]byte(contents), &v) == nil {
		return true
	}
	var lines []string
	for _, line := range strings.Split(contents, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "//") {
			continue
		}
		lines = append(lines, line)
	}
	clean := strings.Join(lines, "\n")
	clean = strings.ReplaceAll(clean, ",\n]", "\n]")
	clean = strings.ReplaceAll(clean, ",\n}", "\n}")
	clean = strings.ReplaceAll(clean, ",]", "]")
	clean = strings.ReplaceAll(clean, ",}", "}")
	return json.Unmarshal([]byte(clean), &v) == nil
}

func (a *App) scriptListCard(h *scriptHost, off func() bool) {
	scripts := h.scripts
	settingsCard(func() {
		ui.Show(func() bool { return len(scripts()) == 0 }, func() {
			ui.Text("No scripts.").Style(textBody, s.TextColor(s.Palette.TextMuted), s.Padding(12, 0))
		})
		ids := func() []string {
			var out []string
			for _, sc := range scripts() {
				out = append(out, sc.ID)
			}
			return out
		}
		ui.For(ids, func(id string) string { return id }, func(scriptID string) {
			first := func() bool { all := ids(); return len(all) > 0 && all[0] == scriptID }
			dividedUnlessFirst(first, func() {
				ui.Column().Style(s.Padding(12, 0)).Children(func() {
					a.scriptRowFor(h, scriptID, off)
				})
			})
		})
	})
}

func (a *App) scriptRowFor(h *scriptHost, scriptID string, off func() bool) {
	muted := s.TextColor(s.Palette.TextMuted)
	scripts := h.scripts
	locked := h.locked
	script := func() state.Script {
		for _, sc := range scripts() {
			if sc.ID == scriptID {
				return sc
			}
		}
		return state.Script{}
	}
	name := func() string { return script().Name }
	fixed := func() bool { return off() || *h.form != nil }
	activeKey := live(a, func() string {
		if r := activeScriptRule(&h.e.config, scriptID); r != nil {
			return scriptKeyLabel(*r)
		}
		return ""
	})
	inactiveCount := live(a, func() int { return len(inactiveScriptRules(&h.e.config, scriptID)) })
	ui.Column().Style(s.Gap(8)).Children(func() {
		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Icon(func() *ui.SVG { return scriptIconSVG(script().Icon()) }).Style(iconSize(16), muted, s.Shrink(0))
			ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(4)).Children(func() {
				ui.Row().Style(s.Wrap(true), s.GapX(8), s.GapY(4), s.Align(s.Center)).Children(func() {
					ui.Text(name).Style(s.SingleLine(true), s.MinWidth(0), s.Shrink(1))
					ui.DynamicOn(activeKey, func(k string) {
						if k != "" {
							keycap(k)
						}
					})
				})
				ui.Text(func() string { return strings.ReplaceAll(script().Command, "\n", " ↵ ") }).
					Style(s.Font(monoFont), textSmall, muted, s.SingleLine(true))
				preview := func() string {
					sc := script()
					if sc.PreviewURL == "" {
						return ""
					}
					if sc.OpensPreview {
						return "Preview: " + sc.PreviewURL + " (opens automatically)"
					}
					return "Preview: " + sc.PreviewURL
				}
				ui.Show(func() bool { return preview() != "" }, func() {
					ui.Text(preview).Style(textSmall, muted, s.SingleLine(true))
				})
				when := func() string { return scriptOccasions(script()) }
				ui.Show(func() bool { return when() != "" }, func() { ui.Text(when).Style(textSmall, muted) })
				ui.Show(func() bool { return inactiveCount() > 0 }, func() {
					ui.Text(func() string {
						if inactiveCount() == 1 {
							return "1 conditional shortcut not used here."
						}
						return fmt.Sprintf("%d conditional shortcuts not used here.", inactiveCount())
					}).Style(textSmall, muted)
				})
			})
			ui.Show(func() bool { return !locked() }, func() {
				blocked := live(a, fixed)
				iconButton(iconPencil, func() string { return "Edit " + name() }).Disabled(blocked).
					OnClick(a.do(func() {
						sc := ui.Untrack(script)
						h.e.lock()
						form := newScriptFormFor(&h.e.config, sc)
						h.e.unlock()
						*h.form, *h.confirm = form, ""
					}))
				open := ui.NewSignal(false)
				more := toggleIconButton(iconMore, func() string { return "More for " + name() }, open.Get).Disabled(blocked)
				menuButton(more, s.End, open, func(m *menu) {
					list := ui.Untrack(scripts)
					i := slices.IndexFunc(list, func(sc state.Script) bool { return sc.ID == scriptID })
					m.item(iconArrowUp, "Move up").disabled(i <= 0).onClick(a.do(func() { a.moveScriptForHost(h, scriptID, -1) }))
					m.item(iconArrowDown, "Move down").disabled(i == len(list)-1).onClick(a.do(func() { a.moveScriptForHost(h, scriptID, 1) }))
					m.separator()
					m.item(iconTrash, "Remove…").danger().onClick(a.do(func() { *h.confirm = confirmScript + scriptID }))
				})
			})
		})
		ui.Show(live(a, func() bool { return *h.confirm == confirmScript+scriptID }), func() {
			place := "this project"
			if h.projectID == "" {
				place = "the server defaults"
			}
			ui.Text(func() string { return "Remove “" + name() + "” from " + place + "?" })
			buttonRow(func() {
				quietButton("Keep it").OnClick(a.do(func() { *h.confirm = "" }))
				finalDeleteButton("Remove script").Disabled(off).OnClick(a.do(func() {
					h.save(func(list []state.Script) []state.Script {
						return slices.DeleteFunc(list, func(sc state.Script) bool { return sc.ID == scriptID })
					}, nil)
				}))
			})
		})
	})
}

func (a *App) moveScriptForHost(h *scriptHost, scriptID string, by int) {
	h.save(func(list []state.Script) []state.Script {
		i := slices.IndexFunc(list, func(sc state.Script) bool { return sc.ID == scriptID })
		if j := i + by; i >= 0 && j >= 0 && j < len(list) {
			list[i], list[j] = list[j], list[i]
		}
		return list
	}, nil)
}

var scriptStartModes = []struct {
	label        string
	create, wait bool
}{
	{"Only when I press it", false, false},
	{"When a worktree is created", true, false},
	{"When a worktree is created (wait for it)", true, true},
}

func (a *App) scriptFormDialog(h *scriptHost, off func() bool) {
	c := ui.Current()
	open := ui.NewSignal(false)
	active := live(a, func() *scriptForm { return *h.form })
	ui.Watch(func() bool { return active() != nil }, func(now, _ bool) {
		if open.Peek() != now {
			open.Set(now)
		}
	})
	ui.Watch(open.Get, func(now, was bool) {
		if was && !now && *h.form != nil {
			if *h.busy {
				open.Set(true)
				return
			}
			*h.form = nil
			c.Post(a.changed)
		}
	})
	title := live(a, func() string {
		if f := *h.form; f != nil && f.id != "" {
			return "Edit script"
		}
		return "Add script"
	})
	busy := live(a, func() bool { return *h.busy })
	save := a.do(func() { a.saveScriptForHost(h) })
	muted := s.TextColor(s.Palette.TextMuted)
	dialog(open, title, func() {
		ui.DynamicOn(active, func(f *scriptForm) {
			if f == nil {
				return
			}
			a.scriptFormFields(h, f, busy, off, save, muted)
		})
	}, func() {
		quietButton("Cancel").Disabled(busy).OnClick(a.do(func() { *h.form = nil }))
		mainButton("Save script", busyWhile(busy)).Disabled(off).OnClick(save)
	})
}

func (a *App) scriptFormFields(h *scriptHost, f *scriptForm, busy, off func() bool, save func(), muted s.Attr) {
	switchRow := func(on *ui.Signal[bool], title, detail string) {
		ui.Row().Style(s.Gap(12), s.Align(s.Center)).Children(func() {
			ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(4)).Children(func() {
				ui.Text(title).Style(textBody, semibold)
				if detail != "" {
					ui.Text(detail).Style(textSmall, muted)
				}
			})
			toggle(on).Label(title).Disabled(busy)
		})
	}
	inactive := live(a, func() []state.ScriptKey { return inactiveScriptRules(&h.e.config, f.id) })
	iconOpen := f.iconOpen
	startOpen := f.startOpen
	startIdx := func() int {
		if !f.create.Get() {
			return 0
		}
		if f.wait.Get() {
			return 2
		}
		return 1
	}

	ui.Column().Style(s.Gap(16)).Children(func() {
		ui.Column().Style(s.Gap(4)).Children(func() {
			ui.Text("Name").Style(textBody, semibold)
			textField(f.name).Placeholder("Dev").OnSubmit(save).Label("Script name").AutoFocus().Disabled(busy)
		})
		ui.Column().Style(s.Gap(4)).Children(func() {
			ui.Text("Command").Style(textBody, semibold)
			areaField(f.command).Lines(1, 6).Placeholder("npm run dev").Label("Command").Disabled(busy).Style(s.Font(monoFont), textControl)
		})
		ui.Row().Style(s.Wrap(true), s.GapX(12), s.GapY(12)).Children(func() {
			ui.Column().Style(s.Grow(1), s.Basis(120), s.MinWidth(0), s.Gap(4)).Children(func() {
				ui.Text("Icon").Style(textBody, semibold)
				btn := chooserButton(func() string { return "Icon: " + scriptIconLabel(f.icon.Get()) }, iconOpen.Get).Disabled(busy).
					Style(s.Width(s.Fill), tall(32)).
					Children(func() {
						ui.Icon(func() *ui.SVG { return scriptIconSVG(f.icon.Get()) }).Style(iconSize(16), muted, s.NoShrink(true))
						ui.Text(func() string { return scriptIconLabel(f.icon.Get()) }).Style(textControl, s.SingleLine(true), s.Grow(1), s.MinWidth(0))
						dropdownArrow()
					}).
					OnClick(a.do(func() { iconOpen.Set(!iconOpen.Peek()) }))
				choicePanel(btn, iconOpen, 180, ui.Placement{Align: s.Start, Offset: 6}, "", func() []choice {
					var out []choice
					for _, icon := range state.ScriptIcons() {
						out = append(out, choice{
							key:    "script-icon-" + icon,
							label:  scriptIconLabel(icon),
							icon:   func() { ui.Icon(scriptIconSVG(icon)).Style(iconSize(16), muted, s.NoShrink(true)) },
							chosen: func() bool { return f.icon.Get() == icon },
							pick: a.do(func() {
								iconOpen.Set(false)
								f.icon.Set(icon)
							}),
						})
					}
					return out
				})
			})
			ui.Column().Style(s.Grow(2), s.Basis(180), s.MinWidth(0), s.Gap(4)).Children(func() {
				ui.Text("Page to open").Style(textBody, semibold)
				textField(f.previewURL).Placeholder("http://localhost:5173").Label("Preview URL").Disabled(busy)
			})
		})
		ui.Show(func() bool { return strings.TrimSpace(f.previewURL.Get()) != "" || f.opensPreview.Get() }, func() {
			switchRow(f.opensPreview, "Open preview when started", "Used by desktop builds with an embedded preview.")
		})
		ui.Column().Style(s.Gap(4)).Children(func() {
			ui.Text("Start it").Style(textBody, semibold)
			btn := chooserButton(func() string { return "Start it: " + scriptStartModes[startIdx()].label }, startOpen.Get).Disabled(busy).
				Style(s.Width(s.Fill), tall(32)).
				Children(func() {
					ui.Text(func() string { return scriptStartModes[startIdx()].label }).Style(textControl, s.SingleLine(true), s.Grow(1), s.MinWidth(0))
					dropdownArrow()
				}).
				OnClick(a.do(func() { startOpen.Set(!startOpen.Peek()) }))
			choicePanel(btn, startOpen, 280, ui.Placement{Align: s.Start, Offset: 6}, "", func() []choice {
				var out []choice
				for i, mode := range scriptStartModes {
					out = append(out, choice{
						key:    fmt.Sprintf("start-%d", i),
						label:  mode.label,
						chosen: func() bool { return startIdx() == i },
						pick: a.do(func() {
							startOpen.Set(false)
							f.create.Set(mode.create)
							f.wait.Set(mode.wait)
						}),
					})
				}
				return out
			})
		})
		switchRow(f.stopping, "Stop when the thread settles", "For things that keep running, such as a dev server.")
		switchRow(f.settle, "Run when a thread settles", "In the thread's own worktree. Only one script of a project can do this.")

		ui.Column().Style(s.Gap(8)).Children(func() {
			ui.Row().Style(s.Wrap(true), s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Column().Style(s.Grow(1), s.Basis(120), s.MinWidth(0), s.Gap(4)).Children(func() {
					ui.Text("Shortcut").Style(textBody, semibold)
					if f.initialRule != nil && f.initialKey.IsZero() {
						ui.Text("Current rule: "+scriptKeyLabel(*f.initialRule)+". Record a new shortcut to replace it.").Style(textSmall, muted)
					} else if f.initialRule != nil && f.initialRule.When != "" {
						ui.Text("Applies when "+f.initialRule.When+". Recording replaces it without a condition.").Style(textSmall, muted)
					}
				})
				ui.Row().Style(s.Gap(4), s.Align(s.Center)).Children(func() {
					shortcutKey(f.shortcut, "Script shortcut", func(k ui.KeyShortcut) error {
						if why := a.scriptShortcutConflict(h, f.id, k); why != "" {
							return fmt.Errorf("%s", why)
						}
						return nil
					}, nil)
				})
			})
			ui.Show(func() bool { return len(inactive()) > 0 }, func() {
				ui.Column().Style(s.Gap(4)).Children(func() {
					ui.For(inactive, func(r state.ScriptKey) string {
						return scriptKeyLabel(r) + "|" + r.When
					}, func(r state.ScriptKey) {
						ui.Row().Style(s.Wrap(true), s.Gap(8), s.Align(s.Center), s.Padding(4, 8), s.Radius(8),
							s.BorderWidth(1), s.BorderColor(s.Palette.Border)).Children(func() {
							keycap(scriptKeyLabel(r))
							ui.Text("Inactive here · when "+r.When).Style(textSmall, muted, s.Grow(1), s.Basis(120), s.MinWidth(0))
							normalButton("Remove").Label("Remove shortcut " + scriptKeyLabel(r)).Disabled(off).
								OnClick(a.do(func() { a.removeScriptRule(h, r) }))
						})
					})
				})
			})
		})

		failure := live(a, func() string { return f.err })
		ui.Show(func() bool { return failure() != "" }, func() {
			ui.Text(failure).Role(ui.RoleAlert).Style(textSmall, s.TextColor(s.Palette.Danger))
		})
	})
}

func (a *App) serverScriptsSection(e *Env) {
	ss := a.serverScriptStateFor(e)
	h := a.serverScriptHost(e, ss)
	muted := s.TextColor(s.Palette.TextMuted)
	off := live(a, func() bool {
		return ss.busy || e.config.Policy.Locks(projectScriptsKey) || e.conn.Kind != session.Ready
	})

	sectionHeading("Default project scripts", func() {
		ui.Show(func() bool { return !h.locked() }, func() {
			editing := live(a, func() bool { return ss.form != nil })
			normalButton("Add default script", withIcon(iconPlus)).Disabled(func() bool { return off() || editing() }).
				OnClick(a.do(func() {
					e.lock()
					form := newScriptFormFor(&e.config, state.Script{})
					e.unlock()
					ss.form, ss.confirm = form, ""
				}))
		})
	})
	ui.Text(live(a, func() string {
		if e.config.Policy.Locks(projectScriptsKey) {
			return e.config.Policy.Organization + " manages the scripts on this server, so they can't be changed here."
		}
		return "Shared by projects that don't have their own scripts. Changing a project's scripts gives that project its own copy."
	})).Style(textSmall, muted, s.Margin(0, 0, 8, 0))
	failure := live(a, func() string { return ss.err })
	ui.Show(func() bool { return failure() != "" }, func() {
		ui.Text(failure).Role(ui.RoleAlert).Style(textSmall, s.TextColor(s.Palette.Danger))
	})
	a.scriptListCard(h, off)
	a.scriptFormDialog(h, off)
}
