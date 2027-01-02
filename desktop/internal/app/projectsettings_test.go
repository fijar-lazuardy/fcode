package app

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/lokal/desktop/internal/rpc"
	"github.com/fijar-lazuardy/lokal/desktop/internal/state"
)

const (
	devScript  = `{"id":"dev","name":"Dev","command":"npm run dev","icon":"debug","runOnWorktreeCreate":false,"previewUrl":"http://localhost:5173","autoOpenPreview":true,"new":{"field":1}}`
	prepScript = `{"id":"prep","name":"Prepare","command":"npm ci","icon":"build","runOnWorktreeCreate":true,"async":false}`

	ownScripts = `"projectSettingsFolded":true,"projectSettingsOverrides":{"p1":{"defaultRuntimeMode":"auto","defaultProjectScripts":[` + devScript + `,` + prepScript + `]}}`
	sharedOnly = `"projectSettingsFolded":true,"defaultProjectScripts":[` + devScript + `]`
)

// projectHarness opens the settings of the project App. The server answers a
// change of its scripts as the real one does, with the settings it leads to.
func projectHarness(t *testing.T, settings, more string) *harness {
	h := newHarness(t, true, nil)
	h.config(json.RawMessage(`{"type":"snapshot","config":{"providers":[],"settings":{` + settings + `}` + more + `}}`))
	h.shell([]state.Project{project, {ID: "p2", Title: "Website", WorkspaceRoot: "/home/u/site"}},
		[]state.ThreadSummary{{ID: "t1", ProjectID: "p1", Title: "Fix the bug"}}, 1)
	var all map[string]any
	_ = json.Unmarshal([]byte(`{`+settings+`}`), &all)
	h.b.reply["server.updateSettings"] = func(p map[string]any) (any, error) {
		projects := map[string]any{}
		for id, list := range asMap(asMap(p["patch"])["projectScriptOverrides"]) {
			if list != nil {
				projects[id] = map[string]any{"defaultProjectScripts": list}
			}
		}
		all["projectSettingsFolded"], all["projectSettingsOverrides"] = true, projects
		return all, nil
	}
	h.resize(1100, 1400)
	h.menu("App", "Project settings…")
	return h
}

// savedScripts is the list last sent for the project, nil for the server's.
func (h *harness) savedScripts() []any {
	h.t.Helper()
	patch := asMap(h.b.last("server.updateSettings")["patch"])
	byProject := asMap(patch["projectScriptOverrides"])
	list, ok := byProject["p1"]
	if len(patch) != 1 || len(byProject) != 1 || !ok {
		h.t.Fatalf("sent %v", patch)
	}
	out, _ := list.([]any)
	return out
}

func (h *harness) more(script string, item string) {
	h.t.Helper()
	h.press("More for " + script)
	h.settle()
	if err := h.chooseItem(item); err != nil {
		h.t.Fatal(err)
	}
}

func scriptNamed(t *testing.T, list []any, name string) map[string]any {
	t.Helper()
	for _, sc := range list {
		if m := asMap(sc); m["name"] == name {
			return m
		}
	}
	t.Fatalf("no %q in %v", name, list)
	return nil
}

func decoded(raw string) map[string]any { return asMap(json.RawMessage(raw)) }

func TestEditingAScriptKeepsWhatTheFormDoesNotShow(t *testing.T) {
	h := projectHarness(t, ownScripts, "")
	h.snapshot("project-settings")
	h.click("Edit Dev")
	h.a.projectPage.form.command.Set("npm run dev -- --host")
	h.snapshot("project-settings-edit")
	h.click("Save script")
	list := h.savedScripts()
	want := decoded(devScript)
	want["command"] = "npm run dev -- --host"
	if got := scriptNamed(t, list, "Dev"); !reflect.DeepEqual(got, want) {
		t.Fatalf("saved %v\nwant %v", got, want)
	}
	if got := scriptNamed(t, list, "Prepare"); !reflect.DeepEqual(got, decoded(prepScript)) {
		t.Fatalf("the other script became %v", got)
	}
	h.shows("npm run dev -- --host")
	h.hides("Save script")
	if h.b.last("terminal.open") != nil {
		t.Fatal("saving ran something")
	}
}

// The server runs the first script marked for an occasion and no other.
func TestOnlyOneScriptRunsOnWorktreeCreation(t *testing.T) {
	h := projectHarness(t, ownScripts, "")
	h.click("Add script")
	h.click("Script name")
	h.tt.Type("Dev") // an id already taken
	h.click("Save script")
	h.shows("Enter a name and a command.")
	h.click("Command")
	h.tt.Type("make")
	h.choose("Start it: Only when I press it", "When a worktree is created (wait for it)")
	h.click("Save script")
	list := h.savedScripts()
	if len(list) != 3 {
		t.Fatalf("saved %v", list)
	}
	want := map[string]any{"id": "dev-2", "name": "Dev", "command": "make", "icon": "play", "runOnWorktreeCreate": true, "async": false}
	if got := asMap(list[2]); !reflect.DeepEqual(got, want) {
		t.Fatalf("added %v\nwant %v", got, want)
	}
	if scriptNamed(t, list, "Prepare")["runOnWorktreeCreate"] != false {
		t.Fatalf("two scripts run on creation: %v", list)
	}
}

// Each change must build on the one before, though the settings stream has not
// brought that one yet.
func TestChangesInARowAddUp(t *testing.T) {
	h := projectHarness(t, ownScripts, "")
	h.more("Prepare", "Move up")
	if got := h.savedScripts(); asMap(got[0])["id"] != "prep" || asMap(got[1])["id"] != "dev" {
		t.Fatalf("order %v", got)
	}
	h.more("Dev", "Remove…")
	h.click("Remove script")
	if got := h.savedScripts(); len(got) != 1 || asMap(got[0])["id"] != "prep" {
		t.Fatalf("left %v", got)
	}
	h.more("Prepare", "Remove…")
	h.click("Remove script")
	if got := h.savedScripts(); got == nil || len(got) != 0 {
		t.Fatalf("removing the last script sent %v, which brings the server's back", got)
	}
	h.shows("No scripts.", "These belong to this project alone")
}

func TestInheritedScriptsAreCopiedAndGivenBack(t *testing.T) {
	h := projectHarness(t, sharedOnly, "")
	h.shows("This project uses the server's scripts.", "npm run dev")
	h.hides("Use server scripts…")
	h.click("Edit Dev")
	h.a.projectPage.form.name.Set("Serve")
	h.click("Save script")
	if got := h.savedScripts(); len(got) != 1 || asMap(got[0])["id"] != "dev" {
		t.Fatalf("saved %v", got)
	}
	h.shows("Serve", "These belong to this project alone")
	h.click("Use server scripts…")
	h.shows("Those are now: Dev.")
	h.click("Use server scripts")
	if got := h.savedScripts(); got != nil {
		t.Fatalf("sent %v", got)
	}
	h.shows("This project uses the server's scripts.")
	h.hides("Serve")
}

func TestAFailedSaveKeepsTheForm(t *testing.T) {
	h := projectHarness(t, ownScripts, "")
	h.b.reply["server.updateSettings"] = func(map[string]any) (any, error) {
		return nil, &rpc.FailError{Tag: "ServerSettingsError", Message: "disk is full"}
	}
	h.click("Edit Dev")
	h.a.projectPage.form.command.Set("make dev")
	h.click("Save script")
	h.shows("disk is full", "Save script")

	// Looking something up in a thread does not lose it either.
	h.a.choose(itemID("thread", envID, "t1"))
	h.thread("t1", threadSnap{})
	h.menu("App", "Project settings…")
	if f := h.a.projectPage.form; f == nil || f.command.Peek() != "make dev" {
		t.Fatal("the script being edited is gone")
	}
}

func TestLockedScriptsCannotBeChanged(t *testing.T) {
	h := projectHarness(t, ownScripts, `,"managedPolicy":{"organization":"Acme","lockedSettings":["defaultProjectScripts"]}`)
	h.shows("Acme manages the scripts on this server", "Dev", "Project name")
	h.hides("Add script", "Use server scripts…")
	if _, ok := h.tt.AccessNamed("Edit Dev"); ok {
		t.Fatal("a locked script can be edited")
	}
	h.click("Project name")
	h.tt.Type(" 2")
	h.settle()
	h.shows("Rename")
}

func TestRenameProject(t *testing.T) {
	h := projectHarness(t, ownScripts, "")
	h.click("Project name")
	h.tt.Key(ui.Cmd, ui.KeyA)
	h.tt.Type(" Shop ")
	h.tt.Key(0, ui.KeyEnter)
	h.settle()
	m := h.b.last("projects.mutate")
	if m["type"] != "project.update" || m["projectId"] != "p1" || m["title"] != "Shop" || m["commandId"] == "" || len(m) != 4 {
		t.Fatalf("sent %v", m)
	}
}

func TestRemoveProjectSaysWhatStays(t *testing.T) {
	for _, tc := range []struct{ name, settings, worktrees string }{
		{"kept", ownScripts, "and the threads' own worktrees."},
		{"cleared", ownScripts + `,"storageCleanup":{"worktreeOnDelete":true}`, "worktrees are cleared away"},
		{"kept by the project", strings.Replace(ownScripts, `{"p1":{`, `{"p1":{"worktreeCleanup":{"mode":"off"},`, 1) + `,"storageCleanup":{"worktreeOnDelete":true}`, "and the threads' own worktrees."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := projectHarness(t, tc.settings, "")
			h.a.draft(envID + "/t1").Set("unsent")
			h.resize(1100, 1300)
			h.click("Remove…")
			h.shows("/home/u/app", tc.worktrees)
			if h.b.last("projects.mutate") != nil {
				t.Fatal("removed without asking")
			}
			h.snapshot("project-remove")
			h.stale = true // a new view does not have the toast
			h.click("Remove project")
			if m := h.b.last("projects.mutate"); m["type"] != "project.delete" || m["projectId"] != "p1" || m["force"] != true {
				t.Fatalf("sent %v", m)
			}
			if h.a.page != pageNone || h.a.draftText(envID+"/t1") != "" {
				t.Fatalf("page %d, draft %q", h.a.page, h.a.draftText(envID+"/t1"))
			}
		})
	}
}

func TestPageClosesWithItsProject(t *testing.T) {
	h := projectHarness(t, ownScripts, "")
	h.shell([]state.Project{{ID: "p2", Title: "Website"}}, nil, 2)
	if h.a.page != pageNone {
		t.Fatalf("page %d", h.a.page)
	}
}

func TestProjectSettingsFromElsewhere(t *testing.T) {
	h := projectHarness(t, ownScripts, "")
	h.click("Fix the bug")
	h.thread("t1", threadSnap{})
	h.search("project settings website")
	h.shows("/home/u/site")
	h.click("Back")
	h.at("t1")
	h.runMenu("Edit scripts…")
	h.shows("/home/u/app")
}

func TestProjectSettingsFitASmallWindow(t *testing.T) {
	h := projectHarness(t, strings.Replace(ownScripts, "npm ci", strings.Repeat("npm ci && ", 9)+longFile, 1), "")
	h.resize(480, 360)
	h.snapshot("project-settings-small")
	h.withinWindow(480)
	h.resize(480, 2000)
	h.click("Edit Dev")
	h.snapshot("project-settings-small-edit")
	h.withinWindow(480)
	h.click("Cancel")
	h.click("Remove…")
	h.snapshot("project-settings-small-remove")
	h.withinWindow(480)
}

func (h *harness) clickSegment(group, label string) {
	h.t.Helper()
	gb := h.control(group).Bounds
	for _, info := range h.tt.AccessAll() {
		if info.Name != label {
			continue
		}
		b := info.Bounds
		if b.X >= gb.X && b.Y >= gb.Y && b.X+b.W <= gb.X+gb.W+1 && b.Y+b.H <= gb.Y+gb.H+1 {
			h.tt.ClickAt(ui.Point{X: b.X + b.W/2, Y: b.Y + b.H/2})
			h.settle()
			return
		}
	}
	h.t.Fatalf("no segment %q in %q", label, group)
}

func TestProjectProviderOverrides(t *testing.T) {
	const settings = `"projectSettingsFolded":true,"projectSettingsOverrides":{"p1":{"unknownKey":"keep","providerInstances":{"other":{"enabled":false}}}}`
	h := fullProjectHarness(t, settings, "", "")
	h.shows("Providers", "Same as the server: on.")

	// Override Claude off for this project while preserving unknown sibling keys and other instances.
	h.choose("Project provider: Claude: Same as server", "Off")
	patch := asMap(h.b.last("server.updateSettings")["patch"])
	p1 := asMap(asMap(patch["projectSettingsOverrides"])["p1"])
	if p1["unknownKey"] != "keep" {
		t.Fatalf("lost sibling key: %v", patch)
	}
	want := map[string]any{
		"claude": map[string]any{"enabled": false},
		"other":  map[string]any{"enabled": false},
	}
	if !reflect.DeepEqual(asMap(p1["providerInstances"]), want) {
		t.Fatalf("providerInstances = %v, want %v", p1["providerInstances"], want)
	}
	h.shows("Only for this project.")

	// Override Claude on for this project.
	h.choose("Project provider: Claude: Off", "On")
	patch = asMap(h.b.last("server.updateSettings")["patch"])
	p1 = asMap(asMap(patch["projectSettingsOverrides"])["p1"])
	want["claude"] = map[string]any{"enabled": true}
	if !reflect.DeepEqual(asMap(p1["providerInstances"]), want) {
		t.Fatalf("providerInstances = %v, want %v", p1["providerInstances"], want)
	}
	h.shows("Only for this project.")

	// Reset Claude to Same as server; other stays.
	h.choose("Project provider: Claude: On", "Same as server")
	patch = asMap(h.b.last("server.updateSettings")["patch"])
	p1 = asMap(asMap(patch["projectSettingsOverrides"])["p1"])
	want = map[string]any{"other": map[string]any{"enabled": false}}
	if !reflect.DeepEqual(asMap(p1["providerInstances"]), want) {
		t.Fatalf("providerInstances = %v, want %v", p1["providerInstances"], want)
	}
	h.shows("Same as the server: on.")

	// When the last provider override is cleared, providerInstances is omitted entirely.
	var c state.Config
	_ = c.Apply(json.RawMessage(`{"type":"snapshot","config":{"providers":[],"settings":{"projectSettingsOverrides":{"p1":{"unknownKey":"keep","providerInstances":{"claude":{"enabled":false}}}}}}}`))
	reset := c.ProjectProviderPatch("p1", "claude", nil)
	rp1 := asMap(asMap(reset["projectSettingsOverrides"])["p1"])
	if _, present := rp1["providerInstances"]; present || rp1["unknownKey"] != "keep" {
		t.Fatalf("clearing last provider override should omit providerInstances: %v", reset)
	}

	// Managed policy locking providerInstances disables the dropdown control.
	hl := fullProjectHarness(t, settings, "", `,"managedPolicy":{"organization":"Acme","lockedSettings":["providerInstances"]}`)
	if !hl.control("Project provider: Claude: Same as server").Disabled {
		t.Fatal("locked providerInstances control should be disabled")
	}
}

func TestScriptFormEscapeDismissesAndReopens(t *testing.T) {
	h := projectHarness(t, ownScripts, "")
	h.click("Add script")
	h.shows("Save script")
	if h.a.projectPage.form == nil {
		t.Fatal("script form should be set while the dialog is open")
	}
	h.tt.Key(0, ui.KeyEscape)
	h.tt.Frame()
	h.flush()
	if h.a.projectPage.form != nil {
		t.Fatal("script form stayed set after Escape")
	}
	if h.control("Add script").Disabled {
		t.Fatal("Add script stayed disabled after Escape")
	}
	if h.tt.HasText("Save script") {
		t.Fatal("script dialog stayed open after Escape")
	}
	h.click("Add script")
	h.shows("Save script")
	if h.a.projectPage.form == nil {
		t.Fatal("script dialog did not reopen on second click")
	}
}
