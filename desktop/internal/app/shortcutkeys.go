package app

import (
	"errors"
	"maps"
	"runtime"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/command"
)

// shortcutCommand is a command whose keys the user can change.
type shortcutCommand struct {
	cmd   Command
	id    string // in the settings file
	title string
	keys  ui.KeyShortcut // by default; zero for none
}

var shortcutCommands = []shortcutCommand{
	{CmdPalette, "commandPalette", "Command palette", ui.KeyShortcut{Mods: ui.Cmd, Key: ui.KeyK}},
	{CmdNewThread, "newThread", "New thread", ui.KeyShortcut{Mods: ui.Cmd, Key: ui.KeyN}},
	{CmdSettings, "settings", "Settings", ui.KeyShortcut{Mods: ui.Cmd, Key: ui.KeyComma}},
	// Ctrl on every platform, as browsers switch tabs; Alt+arrows belong to the text box.
	{CmdNextThread, "nextThread", "Next thread", ui.KeyShortcut{Mods: ui.Ctrl, Key: ui.KeyTab}},
	{CmdPrevThread, "previousThread", "Previous thread", ui.KeyShortcut{Mods: ui.Ctrl | ui.Shift, Key: ui.KeyTab}},
	{CmdNextWaiting, "nextNeedsYou", "Next thread that needs you", ui.KeyShortcut{Mods: ui.Cmd | ui.Shift, Key: ui.KeyJ}},
	{CmdBack, "back", "Go back", ui.KeyShortcut{Mods: ui.Cmd, Key: ui.KeyBracketLeft}},
	{CmdForward, "forward", "Go forward", ui.KeyShortcut{Mods: ui.Cmd, Key: ui.KeyBracketRight}},
	{CmdFocusComposer, "focusMessage", "Go to the message box", ui.KeyShortcut{Mods: ui.Cmd, Key: ui.KeyL}},
	{CmdStash, "stash", "Stash the message, or bring one back", ui.KeyShortcut{Mods: ui.Cmd, Key: ui.KeyS}},
	{CmdStop, "stop", "Stop the running turn", ui.KeyShortcut{Mods: ui.Cmd, Key: ui.KeyPeriod}},
	{CmdFind, "find", "Find in thread", ui.KeyShortcut{Mods: ui.Cmd, Key: ui.KeyF}},
	{CmdSearchFiles, "searchFiles", "Search in files", ui.KeyShortcut{Mods: ui.Cmd | ui.Shift, Key: ui.KeyF}},
	{CmdToggleChangesPanel, "changesPanel", "Show or hide changes", ui.KeyShortcut{Mods: ui.Cmd | ui.Shift, Key: ui.KeyD}},
	{CmdZoomIn, "zoomIn", "Zoom in", ui.KeyShortcut{Mods: ui.Cmd, Key: ui.KeyEqual}},
	{CmdZoomOut, "zoomOut", "Zoom out", ui.KeyShortcut{Mods: ui.Cmd, Key: ui.KeyMinus}},
	{CmdZoomReset, "zoomReset", "Actual size", ui.KeyShortcut{Mods: ui.Cmd, Key: ui.Key0}},
	{CmdRenameThread, "renameThread", "Rename thread", ui.KeyShortcut{}},
	{CmdPinThread, "pinThread", "Pin or unpin thread", ui.KeyShortcut{}},
	{CmdArchiveThread, "archiveThread", "Archive or unarchive thread", ui.KeyShortcut{}},
	{CmdSelectThreads, "selectThreads", "Select threads", ui.KeyShortcut{}},
	{CmdCopyReference, "copyLink", "Copy link to thread", ui.KeyShortcut{}},
}

// plusKeys also zoom in while that has its default: + takes Shift on many keyboards.
var plusKeys = ui.KeyShortcut{Mods: ui.Cmd | ui.Shift, Key: ui.KeyEqual}

func (a *App) zoomKeysAreOurs() bool {
	return a.keys[CmdZoomIn] == ui.KeyShortcut{Mods: ui.Cmd, Key: ui.KeyEqual}
}

// noKeys is the saved value of a command the user took the keys from. An
// empty one counts as damage, which is how a value of a wrong type reads.
const noKeys = "none"

// resolveShortcuts gives each command its saved keys, or its default when what
// is saved cannot be used. No two get the same: a saved one goes first.
func resolveShortcuts(saved map[string]string) map[Command]ui.KeyShortcut {
	keys, taken := map[Command]ui.KeyShortcut{}, map[ui.KeyShortcut]bool{{}: false}
	give := func(cmd Command, k ui.KeyShortcut) {
		keys[cmd], taken[k] = k, !k.IsZero()
	}
	for _, c := range shortcutCommands {
		if v := saved[c.id]; v == noKeys {
			give(c.cmd, ui.KeyShortcut{})
		} else if k, err := parseKeys(v); err == nil && !taken[k] && whyNot(k) == "" {
			give(c.cmd, k)
		}
	}
	for _, c := range shortcutCommands {
		if _, done := keys[c.cmd]; done {
			continue
		}
		if taken[c.keys] {
			give(c.cmd, ui.KeyShortcut{})
		} else {
			give(c.cmd, c.keys)
		}
	}
	return keys
}

// whyNot says why no command can have k: a text box or the window needs it.
func whyNot(k ui.KeyShortcut) string {
	const text, window = "Used in text boxes", "Used by the window"
	mac := runtime.GOOS == "darwin"
	bare := k.Mods &^ ui.Shift
	function := k.Key >= ui.KeyF1 && k.Key <= ui.KeyF12
	if bare == 0 && !function {
		return "Needs " + strings.TrimSuffix(shortcutPrefix(), "+") + " or Alt"
	}
	switch k.Key {
	case ui.KeyEnter, ui.KeyEscape, ui.KeySpace, ui.KeyBackspace, ui.KeyDelete, ui.KeyInsert,
		ui.KeyLeft, ui.KeyRight, ui.KeyUp, ui.KeyDown, ui.KeyHome, ui.KeyEnd:
		return text
	case ui.KeyTab:
		if bare != ui.Ctrl {
			return window
		}
	case ui.KeyZ:
		if bare == ui.Cmd {
			return text
		}
	case ui.KeyA, ui.KeyC, ui.KeyV, ui.KeyX, ui.KeyY:
		if k.Mods == ui.Cmd {
			return text
		}
	case ui.KeyQ, ui.KeyW, ui.KeyM:
		if k.Mods == ui.Cmd {
			return window
		}
	case ui.KeyH:
		if mac && k.Mods&^ui.Alt == ui.Cmd {
			return window
		}
	case ui.KeyF4:
		if k.Mods == ui.Alt {
			return window
		}
	case ui.KeyF10:
		if k.Mods == 0 {
			return window
		}
	}
	if k == plusKeys {
		return "Used to zoom in"
	}
	if k.Mods == ui.Cmd && k.Key >= ui.Key1 && k.Key <= ui.Key9 {
		return "Used to pick a model"
	}
	if mac && !function {
		if bare == ui.Alt {
			return "Types a character"
		}
		if bare == ui.Ctrl && slices.Contains([]ui.Key{ui.KeyA, ui.KeyB, ui.KeyD, ui.KeyE, ui.KeyF, ui.KeyH, ui.KeyK, ui.KeyN, ui.KeyP}, k.Key) {
			return text
		}
	}
	return ""
}

// unnamedKeys are those of our defaults that MyGo has no name for.
var unnamedKeys = map[ui.Key]string{ui.KeyBracketLeft: "[", ui.KeyBracketRight: "]"}

func parseKeys(v string) (ui.KeyShortcut, error) {
	for key, sign := range unnamedKeys {
		if mods, ok := strings.CutSuffix(v, sign); ok {
			k, err := ui.ParseKeyShortcut(mods + "A")
			k.Key = key
			return k, err
		}
	}
	return ui.ParseKeyShortcut(v)
}

func writeKeys(k ui.KeyShortcut, write func(ui.KeyShortcut) string) string {
	sign, unnamed := unnamedKeys[k.Key]
	if !unnamed {
		return write(k)
	}
	k.Key = ui.KeyA
	return strings.TrimSuffix(write(k), "A") + sign
}

// keysText writes k as a menu shows it.
func keysText(k ui.KeyShortcut) string { return writeKeys(k, ui.KeyShortcut.String) }

func accelerator(k ui.KeyShortcut) string { return writeKeys(k, ui.KeyShortcut.Accelerator) }

// Accelerator is what the menu bar shows for cmd, "" for nothing.
func (a *App) Accelerator(cmd Command) string { return accelerator(a.keys[cmd]) }

// OnShortcutsChanged has fn make the menu bar anew after the user changed a
// shortcut.
func (a *App) OnShortcutsChanged(fn func()) { a.rebuildMenu = fn }

func (a *App) withKeys(label string, cmd Command) string {
	if k := a.keys[cmd]; !k.IsZero() {
		label += " (" + keysText(k) + ")"
	}
	return label
}

// showKeys puts k on a row of the command palette.
func (a *App) showKeys(item *command.Item, k ui.KeyShortcut) {
	item.Shortcut = k
	if k.String() == "" && !k.IsZero() {
		item.Shortcut, item.Detail = ui.KeyShortcut{}, keysText(k)
	}
}

func (a *App) setShortcut(c shortcutCommand, k ui.KeyShortcut) {
	saved := maps.Clone(a.prefs.Shortcuts)
	if saved == nil {
		saved = map[string]string{}
	}
	switch {
	case k == c.keys:
		delete(saved, c.id)
	case k.IsZero():
		saved[c.id] = noKeys
	default:
		saved[c.id] = accelerator(k)
	}
	a.saveShortcuts(saved)
}

func (a *App) saveShortcuts(saved map[string]string) {
	a.prefs.Shortcuts, a.keys = saved, resolveShortcuts(saved)
	a.savePrefs("The change")
	if a.rebuildMenu != nil {
		a.win.Update(a.rebuildMenu) // later: the key that was recorded is still being handled
	}
}

// keyOwner is the title of the command besides cmd that has k, "" for none.
func (a *App) keyOwner(k ui.KeyShortcut, cmd Command) string {
	for _, c := range shortcutCommands {
		if !k.IsZero() && c.cmd != cmd && a.keys[c.cmd] == k {
			return c.title
		}
	}
	return ""
}

func (a *App) resetShortcut(c shortcutCommand) {
	if owner := a.keyOwner(c.keys, c.cmd); owner != "" {
		a.toast = keysText(c.keys) + " is used by “" + owner + "”. Change that one first."
		return
	}
	a.setShortcut(c, c.keys)
}

// boundKey is a key of the window and the command or script it runs.
type boundKey struct {
	keys   ui.KeyShortcut
	cmd    Command
	script string // id
}

// boundKeys is called with every env locked.
func (a *App) boundKeys() []boundKey {
	var out []boundKey
	for _, c := range shortcutCommands {
		if k := a.keys[c.cmd]; !k.IsZero() {
			out = append(out, boundKey{keys: k, cmd: c.cmd})
		}
	}
	if e := a.env(a.envID); e != nil {
		keys := a.scriptKeys(e)
		for _, id := range slices.Sorted(maps.Keys(keys)) {
			out = append(out, boundKey{keys: keys[id], script: id})
		}
	}
	return out
}

// scriptKeys are the keys other clients gave the scripts of the open thread's
// project, by script id, less those that do something else here. Called with e
// locked.
func (a *App) scriptKeys(e *Env) map[string]ui.KeyShortcut {
	th, ok := e.summary(a.threadID)
	if a.page != pageThread || !ok || len(e.config.ScriptKeys) == 0 {
		return nil
	}
	mine := map[string]bool{} // not the scripts a repository suggests, which could pick such an id
	for _, p := range e.shell.Projects {
		if p.ID == th.ProjectID {
			for _, sc := range e.config.ScriptsFor(p) {
				mine[sc.ID] = true
			}
		}
	}
	out, taken := map[string]ui.KeyShortcut{}, map[ui.KeyShortcut]bool{}
	for _, r := range slices.Backward(e.config.ScriptKeys) { // the last rule wins
		if !mine[r.Script] || !out[r.Script].IsZero() {
			continue
		}
		k, err := parseKeys(r.Key)
		for _, m := range []struct {
			on  bool
			mod ui.Modifiers
		}{{r.Mod, ui.Cmd}, {r.Meta, ui.Super}, {r.Ctrl, ui.Ctrl}, {r.Shift, ui.Shift}, {r.Alt, ui.Alt}} {
			if m.on {
				k.Mods |= m.mod
			}
		}
		if err == nil && !taken[k] && whyNot(k) == "" && a.keyOwner(k, -1) == "" {
			out[r.Script], taken[k] = k, true
		}
	}
	return out
}

func (a *App) runScriptByKey(id string) {
	e := a.env(a.envID)
	if e == nil {
		return
	}
	e.lock()
	list, ready := a.scripts(e), a.canRun(e)
	e.unlock()
	for _, sc := range list { // the project's own come first
		if ready && sc.ID == id {
			a.runScript(e, sc)
			return
		}
	}
}

const resetShortcuts = "shortcuts" // settingsForm.confirmRemove while asking

func (a *App) keybindingSettings() {
	confirming := live(a, func() bool { return a.settings.confirmRemove == resetShortcuts })
	changed := live(a, func() bool {
		return slices.ContainsFunc(shortcutCommands, func(c shortcutCommand) bool { return a.keys[c.cmd] != c.keys })
	})
	ui.Row().Style(s.Wrap(true), s.Gap(8), s.Align(s.Center)).Children(func() {
		ui.Text("Click a shortcut, then press the new keys. Backspace removes it and Escape keeps it as it was. Changes apply to this computer only.").
			Style(s.Grow(1), s.Basis(160), s.TextColor(s.Palette.TextMuted))
		ui.Button("Reset all").Disabled(func() bool { return !changed() || confirming() }).OnClick(a.do(func() { a.settings.confirmRemove = resetShortcuts }))
	})
	ui.Show(confirming, func() {
		card().Style(s.Gap(10), s.Padding(14, 16)).Children(func() {
			ui.Text("Go back to the default shortcuts for every command?")
			ui.Row().Style(s.Wrap(true), s.Gap(8)).Children(func() {
				ui.PrimaryButton("Reset shortcuts").OnClick(a.do(func() { a.settings.confirmRemove = ""; a.saveShortcuts(nil) }))
				ui.Button("Keep mine").OnClick(a.do(func() { a.settings.confirmRemove = "" }))
			})
		})
	})
	card().Children(func() {
		for i, c := range shortcutCommands {
			shortcutRow(i, func() { a.shortcutField(c) })
		}
	})
	sectionLabel("Fixed").Style(s.Margin(12, 0, 0, 0))
	card().Children(func() {
		for i, r := range [][2]string{
			{"In a thread: send, and start a new thread", keysText(ui.KeyShortcut{Mods: ui.Cmd | ui.Alt, Key: ui.KeyEnter})},
			{"In a new thread: start it in the background", keysText(ui.KeyShortcut{Mods: ui.Cmd, Key: ui.KeyEnter})},
			{"In the list of models: pick one", shortcutPrefix() + "1 – 9"},
		} {
			shortcutRow(i, func() {
				ui.Text(r[0]).Style(s.Grow(1), s.Basis(110))
				keycap(r[1])
			})
		}
	})
	ui.Text("A project's script also runs with the shortcut another client gave it, unless that is one of the above.").
		Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
}

func shortcutRow(i int, children func()) {
	row := ui.Row().Style(s.Wrap(true), s.GapX(12), s.GapY(6), s.Padding(8, 16), s.Align(s.Center))
	if i > 0 {
		row.Style(s.BorderWidth(1, 0, 0, 0), s.BorderColor(s.Palette.Border))
	}
	row.Children(children)
}

func (a *App) shortcutField(c shortcutCommand) {
	now := live(a, func() ui.KeyShortcut { return a.keys[c.cmd] })
	ui.Row().Style(s.Grow(1), s.Basis(110), s.MinHeight(28), s.Gap(6), s.Align(s.Center)).Children(func() {
		ui.Text(c.title).Style(s.Grow(1), s.Basis(0))
		ui.Show(func() bool { return now() != c.keys }, func() {
			iconButton(iconRefresh, "Reset: "+c.title).OnClick(a.do(func() { a.resetShortcut(c) }))
		})
	})
	size := ui.Current().Size()
	value := ui.NewSignal(a.keys[c.cmd])
	ui.Watch(now, func(k, _ ui.KeyShortcut) { value.Set(k) })
	ui.Row().Style(s.Position(s.Relative)).Children(func() {
		field := ui.ShortcutRecorder(value).Label(c.title).Placeholder("None").Validate(func(k ui.KeyShortcut) error {
			why := whyNot(k)
			if owner := a.keyOwner(k, c.cmd); owner != "" {
				why = "Used by “" + owner + "”"
			}
			if why != "" {
				return errors.New(why)
			}
			return nil
		})
		field.Style(s.Dynamic(func() s.Attr {
			room := size.Get().Width - a.sidebarWidth.Get() - 60 // beside the page's and the row's padding
			if field.Recording() {
				return s.Width(max(140, min(320, room))) // for why keys are refused
			}
			return s.Width(max(140, min(200, room)))
		})).OnChange(a.do(func() { a.setShortcut(c, value.Peek()) }))
		// The field shows nothing for keys MyGo has no name for.
		ui.Show(func() bool { return !field.Recording() && unnamedKeys[value.Get().Key] != "" }, func() {
			ui.Row().Style(s.Position(s.Absolute), s.Top(0), s.Bottom(0), s.Left(26), s.Right(26), s.Align(s.Center), s.Justify(s.Center)).
				OnClick(field.Record).
				Children(func() { ui.Text(func() string { return keysText(value.Get()) }) })
		})
	})
}
