package app

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/lokal/desktop/internal/state"
)

func keysHarness(t *testing.T) *harness {
	h := newHarness(t, true, nil)
	h.shell([]state.Project{project}, []state.ThreadSummary{{ID: "t1", ProjectID: "p1", Title: "Fix the bug"}}, 1)
	h.openSettingsPage("Keyboard shortcuts")
	h.resize(1100, 1400) // clicks reach only what is in view
	return h
}

// record gives the command called title the keys, as the user does.
func (h *harness) record(title string, mods ui.Modifiers, key ui.Key) {
	h.t.Helper()
	was := h.stale
	h.stale = true // a new view does not record
	h.click(title)
	h.tt.Key(mods, key)
	h.stale = was
}

func (h *harness) wantKeys(title, want string) {
	h.t.Helper()
	if got := h.control(title).Value; got != want {
		h.t.Fatalf("%s has %q, want %q; texts %q", title, got, want, h.tt.Texts())
	}
}

func TestDefaultShortcutsAreUsableAndDistinct(t *testing.T) {
	seen, ids := map[ui.KeyShortcut]string{}, map[string]bool{}
	for _, c := range shortcutCommands {
		if ids[c.id] {
			t.Errorf("two commands saved as %q", c.id)
		}
		ids[c.id] = true
		if c.keys.IsZero() {
			continue
		}
		if why := whyNot(c.keys); why != "" {
			t.Errorf("%s: %s", c.title, why)
		}
		if other := seen[c.keys]; other != "" {
			t.Errorf("%s and %s have the same keys", c.title, other)
		}
		seen[c.keys] = c.title
		if k, err := parseKeys(accelerator(c.keys)); k != c.keys || err != nil {
			t.Errorf("%s is read back as %v, %v", c.title, k, err)
		}
	}
}

func TestAChangedShortcutWorksAtOnceAndAfterARestart(t *testing.T) {
	h := keysHarness(t)
	menus := 0
	h.a.OnShortcutsChanged(func() { menus++ })
	h.record("Command palette", ui.Cmd|ui.Shift, ui.KeyP)
	h.settle()
	want := ui.KeyShortcut{Mods: ui.Cmd | ui.Shift, Key: ui.KeyP}
	h.wantKeys("Command palette", want.String())
	if menus != 1 || h.a.Accelerator(CmdPalette) != want.Accelerator() {
		t.Fatalf("the menu bar was made %d times, with %q", menus, h.a.Accelerator(CmdPalette))
	}
	h.snapshot("keybindings")

	check := func(when string) {
		t.Helper()
		h.tt.Key(ui.Cmd, ui.KeyK)
		if h.a.commands.Open.Peek() {
			t.Fatalf("%s: the old keys still work", when)
		}
		h.tt.Key(ui.Cmd|ui.Shift, ui.KeyP)
		if !h.a.commands.Open.Peek() {
			t.Fatalf("%s: the new keys do nothing", when)
		}
		h.a.commands.Open.Set(false)
		h.settle()
	}
	check("at once")
	h.click("Back")
	if !strings.Contains(h.a.withKeys("Search", CmdPalette), want.String()) {
		t.Fatal("the tooltip has the old keys")
	}
	h.relaunch()
	check("after a restart")
}

func TestThePaletteShowsChangedKeys(t *testing.T) {
	h := keysHarness(t)
	h.record("New thread", ui.Cmd, ui.KeyJ)
	h.settle()
	entry := func(title string) paletteEntry {
		for _, e := range live(h.a, h.a.paletteEntries)() {
			if e.Title == title {
				return e
			}
		}
		t.Fatalf("no %q", title)
		return paletteEntry{}
	}
	if k := entry("New thread").Shortcut; k != (ui.KeyShortcut{Mods: ui.Cmd, Key: ui.KeyJ}) {
		t.Fatalf("New thread has %v", k)
	}
}

func TestKeysInUseAreRefused(t *testing.T) {
	h := keysHarness(t)
	h.stale = true // a new view does not record
	old := h.a.keys[CmdFind]
	for _, tc := range []struct {
		mods ui.Modifiers
		key  ui.Key
		why  string
	}{
		{ui.Cmd, ui.KeyN, "Used by “New thread”"},
		{ui.Cmd, ui.KeyC, "Used in text boxes"},
		{ui.Cmd, ui.KeyEnter, "Used in text boxes"},
		{ui.Alt, ui.KeyLeft, "Used in text boxes"},
		{ui.Cmd, ui.KeyQ, "Used by the window"},
		{ui.Cmd, ui.Key3, "Used to pick a model"},
	} {
		h.record("Find in thread", tc.mods, tc.key)
		h.shows(tc.why)
		if tc.key == ui.KeyN {
			h.snapshot("keybindings-conflict")
		}
		h.tt.Key(0, ui.KeyEscape)
		h.settle()
		if h.a.keys[CmdFind] != old {
			t.Fatalf("took %v", h.a.keys[CmdFind])
		}
	}
}

func TestClearAndResetAShortcut(t *testing.T) {
	h := keysHarness(t)
	h.record("New thread", 0, ui.KeyBackspace)
	h.settle()
	h.wantKeys("New thread", "")
	h.tt.Key(ui.Cmd, ui.KeyN)
	if h.a.page != pageSettings {
		t.Fatal("the removed shortcut still works")
	}
	h.record("Pin or unpin thread", ui.Cmd, ui.KeyN)
	h.settle()

	h.stale = true // a new view does not have the toast
	h.click("Reset: New thread")
	h.shows("is used by “Pin or unpin thread”")
	h.wantKeys("New thread", "")
	h.click("Reset: Pin or unpin thread")
	h.click("Reset: New thread")
	h.wantKeys("New thread", ui.ShortcutText(ui.Cmd, ui.KeyN))

	// A default that MyGo cannot name is shown, can be removed and comes back.
	h.shows(keysText(h.a.keys[CmdBack]))
	h.record("Go back", 0, ui.KeyBackspace)
	h.settle()
	h.record("Stop the running turn", ui.Alt, ui.KeyF5)
	h.settle()
	// The message about the shortcut in use lies over the page's top right.
	h.click("Close message")
	h.click("Reset all…")
	h.snapshot("keybindings-reset")
	h.click("Reset shortcuts")
	if raw, _ := os.ReadFile(h.prefs); strings.Contains(string(raw), "shortcuts") {
		t.Fatalf("still saved: %s", raw)
	}
	for _, c := range shortcutCommands {
		if h.a.keys[c.cmd] != c.keys {
			t.Errorf("%s has %v", c.title, h.a.keys[c.cmd])
		}
	}
	if h.usable("Reset all…") {
		t.Error("nothing is left to reset")
	}
}

func TestBadSavedShortcutsFallBack(t *testing.T) {
	h := newHarness(t, true, nil)
	if err := os.WriteFile(h.prefs, []byte(`{"version":1,"theme":"dark","shortcuts":{
		"newThread":"Ctrl+Nonsense","find":5,"stash":"","settings":"Super+Alt+S","stop":"Super+Alt+S","focusMessage":"CmdOrCtrl+C","searchFiles":"none","gone":"Ctrl+J"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	h.relaunch()
	if h.a.prefs.Theme != "dark" {
		t.Fatal("a bad shortcut lost the theme")
	}
	for _, c := range shortcutCommands {
		want := c.keys
		switch c.cmd {
		case CmdSettings:
			want = ui.KeyShortcut{Mods: ui.Super | ui.Alt, Key: ui.KeyS}
		case CmdSearchFiles:
			want = ui.KeyShortcut{}
		}
		if h.a.keys[c.cmd] != want {
			t.Errorf("%s has %v, want %v", c.title, h.a.keys[c.cmd], want)
		}
	}
	// A default gives way to the user's choice.
	keys := resolveShortcuts(map[string]string{"pinThread": "CmdOrCtrl+N"})
	if keys[CmdPinThread] != (ui.KeyShortcut{Mods: ui.Cmd, Key: ui.KeyN}) || !keys[CmdNewThread].IsZero() {
		t.Errorf("pin %v, new thread %v", keys[CmdPinThread], keys[CmdNewThread])
	}
}

func scriptRules(rules string) json.RawMessage {
	return json.RawMessage(`{"type":"keybindingsUpdated","payload":{"issues":[],"keybindings":[` + rules + `]}}`)
}

func scriptRule(id, key string, more string) string {
	return `{"command":"script.` + id + `.run","shortcut":{"key":"` + key + `","metaKey":false,"ctrlKey":false,"shiftKey":false,"altKey":true,"modKey":true}` + more + `}`
}

func TestAScriptsKeysRunIt(t *testing.T) {
	h := scriptsHarness(t, nil)
	h.config(scriptRules(scriptRule("test", "t", `,"whenAst":{"type":"not","node":{"type":"identifier","name":"terminalFocus"}}`)))
	h.tt.Key(ui.Cmd|ui.Alt, ui.KeyT)
	h.settle()
	if p := h.b.last("terminal.write"); p == nil || p["data"] != " go test ./...\r" {
		t.Fatalf("wrote %v", p)
	}
}

func TestAScriptsKeysGiveWay(t *testing.T) {
	for name, rules := range map[string]string{
		"only in a terminal":            scriptRule("test", "t", `,"whenAst":{"type":"identifier","name":"terminalFocus"}`),
		"a script of the repository":    scriptRule("dev", "t", ""),
		"another command of the server": strings.Replace(scriptRule("test", "t", ""), "script.test.run", "diff.toggle", 1),
	} {
		h := scriptsHarness(t, nil)
		h.config(scriptRules(rules))
		h.tt.Key(ui.Cmd|ui.Alt, ui.KeyT)
		h.settle()
		if got := h.terminalCalls(); len(got) > 0 {
			t.Errorf("%s: called %q", name, got)
		}
	}
	h := scriptsHarness(t, nil)
	h.a.setShortcut(shortcutCommands[0], ui.KeyShortcut{Mods: ui.Cmd | ui.Alt, Key: ui.KeyT})
	h.config(scriptRules(scriptRule("test", "t", "")))
	h.tt.Key(ui.Cmd|ui.Alt, ui.KeyT)
	if len(h.terminalCalls()) > 0 || !h.a.commands.Open.Peek() {
		t.Fatal("the user's own shortcut should win")
	}
}
