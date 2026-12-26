package app

import (
	"encoding/json"
	"errors"
	"maps"
	"reflect"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/fcode/desktop/internal/rpc"
	"github.com/fijar-lazuardy/fcode/desktop/internal/state"
)

const overrideModels = `[{"instanceId":"claude","driver":"claudeAgent","displayName":"Claude","enabled":true,"status":"ready","models":[{"slug":"opus","name":"Opus","isDefault":true},{"slug":"haiku","name":"Haiku"}]},
	{"instanceId":"codex","driver":"codex","displayName":"Codex","enabled":true,"status":"ready","models":[{"slug":"gpt","name":"GPT-6","isDefault":true}]}]`

func fullProjectHarness(t *testing.T, settings, keybindings, more string) *harness {
	t.Helper()
	h := newHarness(t, true, nil)
	if keybindings == "" {
		keybindings = "[]"
	}
	h.config(json.RawMessage(`{"type":"snapshot","config":{"providers":` + overrideModels + `,"keybindings":` + keybindings + `,"settings":{` + settings + `}` + more + `}}`))
	h.shell([]state.Project{project, {ID: "p2", Title: "Website", WorkspaceRoot: "/home/u/site"}},
		[]state.ThreadSummary{{ID: "t1", ProjectID: "p1", Title: "Fix the bug"}}, 1)

	var all map[string]any
	_ = json.Unmarshal([]byte(`{`+settings+`}`), &all)
	h.b.reply["server.updateSettings"] = func(p map[string]any) (any, error) {
		patch := asMap(p["patch"])
		if list, ok := patch["defaultProjectScripts"]; ok {
			all["defaultProjectScripts"] = list
		}
		if byProject, ok := patch["projectSettingsOverrides"]; ok {
			projects := asMap(all["projectSettingsOverrides"])
			if projects == nil {
				projects = map[string]any{}
			}
			for id, raw := range asMap(byProject) {
				if raw == nil {
					delete(projects, id)
				} else {
					projects[id] = raw
				}
			}
			all["projectSettingsOverrides"] = projects
		}
		if byProject, ok := patch["projectScriptOverrides"]; ok {
			projects := asMap(all["projectSettingsOverrides"])
			if projects == nil {
				projects = map[string]any{}
			}
			for id, list := range asMap(byProject) {
				entry := asMap(projects[id])
				if entry == nil {
					entry = map[string]any{}
				}
				if list == nil {
					delete(entry, "defaultProjectScripts")
				} else {
					entry["defaultProjectScripts"] = list
				}
				if len(entry) == 0 {
					delete(projects, id)
				} else {
					projects[id] = entry
				}
			}
			all["projectSettingsFolded"], all["projectSettingsOverrides"] = true, projects
		}
		return all, nil
	}
	h.resize(900, 1500)
	h.menu("App", "Project Settings…")
	return h
}

func TestProjectDefaultsOverrideAndFollowServer(t *testing.T) {
	const base = `"projectSettingsFolded":true,"defaultModelSelection":{"instanceId":"claude","model":"opus"},"defaultRuntimeMode":"full-access","projectSettingsOverrides":{"p1":{"unknownKey":"keep"}}`
	h := fullProjectHarness(t, base, "", "")
	h.shows("Following server · Claude", "Following server · Run commands and edits without asking.")
	if _, ok := h.tt.AccessNamed("Follow server: Default model"); ok {
		t.Fatal("reset button shown while already following server")
	}

	h.click("Default model: Opus")
	h.click("GPT-6")
	patch := asMap(h.b.last("server.updateSettings")["patch"])
	p1 := asMap(asMap(patch["projectSettingsOverrides"])["p1"])
	if p1["unknownKey"] != "keep" || !reflect.DeepEqual(asMap(p1["defaultModelSelection"]), map[string]any{"instanceId": "codex", "model": "gpt"}) {
		t.Fatalf("model override patch = %v", patch)
	}
	h.shows("Custom for this project · Codex")
	h.wantControl("Default model: GPT-6")

	h.click("Default model: GPT-6")
	h.click("Automatic")
	patch = asMap(h.b.last("server.updateSettings")["patch"])
	p1 = asMap(asMap(patch["projectSettingsOverrides"])["p1"])
	if val, present := p1["defaultModelSelection"]; !present || val != nil {
		t.Fatalf("picking Automatic should store explicit null, got %v (present=%v)", val, present)
	}
	h.shows("Custom for this project · The first available provider's own default.")

	h.click("Follow server: Default model")
	patch = asMap(h.b.last("server.updateSettings")["patch"])
	p1 = asMap(asMap(patch["projectSettingsOverrides"])["p1"])
	if _, present := p1["defaultModelSelection"]; present || p1["unknownKey"] != "keep" {
		t.Fatalf("resetting model should omit key and keep siblings: %v", patch)
	}
	h.shows("Following server · Claude")

	h.click("Default permissions: Full access")
	h.click("Supervised")
	patch = asMap(h.b.last("server.updateSettings")["patch"])
	p1 = asMap(asMap(patch["projectSettingsOverrides"])["p1"])
	if p1["defaultRuntimeMode"] != "approval-required" {
		t.Fatalf("runtime mode patch = %v", patch)
	}
	h.shows("Custom for this project")

	h.click("Follow server: Permissions")
	patch = asMap(h.b.last("server.updateSettings")["patch"])
	p1 = asMap(asMap(patch["projectSettingsOverrides"])["p1"])
	if _, present := p1["defaultRuntimeMode"]; present {
		t.Fatalf("resetting mode should omit key: %v", patch)
	}
}

func TestProjectDefaultResetRemovesEmptyOverrideEntry(t *testing.T) {
	const base = `"projectSettingsFolded":true,"defaultRuntimeMode":"full-access","projectSettingsOverrides":{"p1":{"defaultRuntimeMode":"auto"}}`
	h := fullProjectHarness(t, base, "", "")
	h.click("Follow server: Permissions")
	patch := asMap(h.b.last("server.updateSettings")["patch"])
	byProject := asMap(patch["projectSettingsOverrides"])
	if val, ok := byProject["p1"]; !ok || val != nil {
		t.Fatalf("resetting last override should send null for p1, got %v (present=%v)", val, ok)
	}
}

func TestProjectDefaultsRespectManagedPolicy(t *testing.T) {
	const base = `"projectSettingsFolded":true,"defaultModelSelection":{"instanceId":"claude","model":"opus"},"projectSettingsOverrides":{"p1":{"defaultModelSelection":{"instanceId":"codex","model":"gpt"},"defaultRuntimeMode":"auto"}}`
	h := fullProjectHarness(t, base, "", `,"managedPolicy":{"organization":"Acme","lockedSettings":["defaultModelSelection","worktreeCleanup"]}`)
	h.shows("Set by Acme. You can't change it here.")
	if info := h.control("Default model: GPT-6"); !info.Disabled {
		t.Fatal("locked default model can be changed")
	}
	if _, ok := h.tt.AccessNamed("Follow server: Default model"); ok {
		t.Fatal("locked default model shows reset button")
	}
	if info := h.control("Off"); !info.Disabled {
		t.Fatal("locked worktree cleanup can be changed")
	}
}

func TestProjectWorktreeCleanupPoliciesAndRules(t *testing.T) {
	const base = `"projectSettingsFolded":true,"storageCleanup":{"worktreeKeepWhen":"any-local-files","worktreeAfterDays":14,"worktreeSettledAfterDays":null,"worktreeOnMerge":true,"worktreeOnDelete":false,"worktreeUnchanged":false},"projectSettingsOverrides":{}`
	h := fullProjectHarness(t, base, "", "")
	h.shows("Following server · deletes worktrees of a thread that")

	h.click("Off")
	p1 := asMap(asMap(asMap(h.b.last("server.updateSettings")["patch"])["projectSettingsOverrides"])["p1"])
	if !reflect.DeepEqual(p1["worktreeCleanup"], map[string]any{"mode": "off"}) {
		t.Fatalf("off patch = %v", p1)
	}
	h.shows("Worktrees of this project are never deleted automatically.")

	h.click("Custom")
	p1 = asMap(asMap(asMap(h.b.last("server.updateSettings")["patch"])["projectSettingsOverrides"])["p1"])
	wc := asMap(p1["worktreeCleanup"])
	rules := asMap(wc["rules"])
	if wc["mode"] != "custom" || rules["worktreeKeepWhen"] != "any-local-files" || rules["worktreeAfterDays"] != float64(14) || rules["worktreeOnMerge"] != true {
		t.Fatalf("custom patch should start from server rules: %v", wc)
	}

	h.click("Never delete one with: Any file not in Git")
	h.click("Changed files only")
	p1 = asMap(asMap(asMap(h.b.last("server.updateSettings")["patch"])["projectSettingsOverrides"])["p1"])
	if asMap(asMap(p1["worktreeCleanup"])["rules"])["worktreeKeepWhen"] != "tracked-changes" {
		t.Fatalf("keepWhen patch = %v", p1)
	}

	h.click("Project: When the thread is deleted")
	p1 = asMap(asMap(asMap(h.b.last("server.updateSettings")["patch"])["projectSettingsOverrides"])["p1"])
	if asMap(asMap(p1["worktreeCleanup"])["rules"])["worktreeOnDelete"] != true {
		t.Fatalf("onDelete patch = %v", p1)
	}

	h.click("After the thread is settled: Never")
	h.click("Right away")
	p1 = asMap(asMap(asMap(h.b.last("server.updateSettings")["patch"])["projectSettingsOverrides"])["p1"])
	if asMap(asMap(p1["worktreeCleanup"])["rules"])["worktreeSettledAfterDays"] != float64(0) {
		t.Fatalf("settledAfterDays patch = %v", p1)
	}

	h.snapshot("project-overrides")
	h.resize(480, 360)
	h.snapshot("project-overrides-small")
	h.withinWindow(480)
	h.resize(900, 1500)

	h.click("Follow server")
	byProject := asMap(asMap(h.b.last("server.updateSettings")["patch"])["projectSettingsOverrides"])
	if val, ok := byProject["p1"]; !ok || val != nil {
		t.Fatalf("resetting cleanup should remove empty p1 override, got %v (present=%v)", val, ok)
	}
}

func TestScriptFormIconPreviewAndShortcut(t *testing.T) {
	const keys = `[
		{"command":"script.dev.run","shortcut":{"key":"t","metaKey":false,"ctrlKey":false,"shiftKey":false,"altKey":true,"modKey":true}},
		{"command":"script.dev.run","shortcut":{"key":"r","metaKey":false,"ctrlKey":false,"shiftKey":true,"altKey":false,"modKey":true},"whenAst":{"type":"identifier","name":"terminalFocus"}}
	]`
	h := fullProjectHarness(t, ownScripts, keys, "")
	h.b.reply["server.upsertKeybinding"] = func(p map[string]any) (any, error) {
		return map[string]any{"issues": []any{}, "keybindings": []any{
			map[string]any{"command": "script.dev.run", "shortcut": map[string]any{"key": "y", "metaKey": false, "ctrlKey": false, "shiftKey": true, "altKey": false, "modKey": true}},
			map[string]any{"command": "script.dev.run", "shortcut": map[string]any{"key": "r", "metaKey": false, "ctrlKey": false, "shiftKey": true, "altKey": false, "modKey": true}, "whenAst": map[string]any{"type": "identifier", "name": "terminalFocus"}},
		}}, nil
	}
	h.b.reply["server.removeKeybinding"] = func(p map[string]any) (any, error) {
		return map[string]any{"issues": []any{}, "keybindings": []any{
			map[string]any{"command": "script.dev.run", "shortcut": map[string]any{"key": "y", "metaKey": false, "ctrlKey": false, "shiftKey": true, "altKey": false, "modKey": true}},
		}}, nil
	}

	h.shows("1 conditional shortcut not used here.")
	h.click("Edit Dev")
	h.shows("Inactive here · when terminalFocus")
	h.click("Icon: Test")
	h.a.projectPage.form.previewURL.Set("http://localhost:4173")
	h.a.projectPage.form.opensPreview.Set(true)
	h.a.projectPage.form.shortcut.Set(ui.KeyShortcut{Mods: ui.Cmd | ui.Shift, Key: ui.KeyY})
	h.settle()
	h.snapshot("script-form-full")
	h.resize(480, 900)
	h.snapshot("script-form-small")
	h.withinWindow(480)
	h.resize(900, 1500)

	h.click("Save script")
	list := h.savedScripts()
	dev := scriptNamed(t, list, "Dev")
	if dev["icon"] != "test" || dev["previewUrl"] != "http://localhost:4173" || dev["autoOpenPreview"] != true {
		t.Fatalf("saved dev script = %v", dev)
	}
	upsert := h.b.last("server.upsertKeybinding")
	if upsert["key"] != "mod+shift+y" || upsert["command"] != "script.dev.run" {
		t.Fatalf("upsert payload = %v", upsert)
	}
	replace := asMap(upsert["replace"])
	if replace["key"] != "mod+alt+t" || replace["command"] != "script.dev.run" {
		t.Fatalf("upsert replace = %v", replace)
	}

	h.click("Edit Dev")
	h.click("Remove shortcut " + keysText(ui.KeyShortcut{Mods: ui.Cmd | ui.Shift, Key: ui.KeyR}))
	rem := h.b.last("server.removeKeybinding")
	if rem["key"] != "mod+shift+r" || rem["command"] != "script.dev.run" || rem["when"] != "terminalFocus" {
		t.Fatalf("remove inactive rule payload = %v", rem)
	}
	h.hides("Inactive here · when terminalFocus")
}

func TestScriptOnlyShortcutEditSkipsSettingsUpdate(t *testing.T) {
	h := fullProjectHarness(t, ownScripts, "", "")
	h.b.reply["server.upsertKeybinding"] = func(p map[string]any) (any, error) {
		return map[string]any{"issues": []any{}, "keybindings": []any{
			map[string]any{"command": "script.dev.run", "shortcut": map[string]any{"key": "u", "metaKey": false, "ctrlKey": false, "shiftKey": true, "altKey": false, "modKey": true}},
		}}, nil
	}
	h.click("Edit Dev")
	h.a.projectPage.form.shortcut.Set(ui.KeyShortcut{Mods: ui.Cmd | ui.Shift, Key: ui.KeyU})
	h.click("Save script")
	if h.b.last("server.updateSettings") != nil {
		t.Fatal("shortcut-only edit unexpectedly sent server.updateSettings")
	}
	upsert := h.b.last("server.upsertKeybinding")
	if upsert["key"] != "mod+shift+u" || upsert["command"] != "script.dev.run" || upsert["replace"] != nil {
		t.Fatalf("upsert = %v", upsert)
	}
}

func TestNewScriptKeyFailureKeepsAssignedID(t *testing.T) {
	h := fullProjectHarness(t, sharedOnly, "", "")
	h.b.reply["server.upsertKeybinding"] = func(map[string]any) (any, error) {
		return nil, &rpc.FailError{Tag: "KeybindingsConfigParseError", Message: "config read-only"}
	}
	h.click("Add script")
	h.a.projectPage.form.name.Set("Check")
	h.a.projectPage.form.command.Set("go vet ./...")
	h.a.projectPage.form.shortcut.Set(ui.KeyShortcut{Mods: ui.Cmd | ui.Shift, Key: ui.KeyG})
	h.click("Save script")
	h.shows("Script saved, but shortcut not saved: config read-only")
	if h.a.projectPage.form == nil || h.a.projectPage.form.id != "check" {
		t.Fatalf("form after partial failure = %+v", h.a.projectPage.form)
	}
}

func TestClearingPreviewURLTurnsOffAutoOpen(t *testing.T) {
	h := fullProjectHarness(t, ownScripts, "", "")
	h.click("Edit Dev")
	h.a.projectPage.form.previewURL.Set("")
	h.click("Save script")
	dev := scriptNamed(t, h.savedScripts(), "Dev")
	if _, has := dev["previewUrl"]; has || dev["autoOpenPreview"] != false {
		t.Fatalf("clearing previewUrl left %v", dev)
	}
}

func TestImportScriptsFromT3JSONEdgeCases(t *testing.T) {
	h := fullProjectHarness(t, ownScripts, "", "")

	h.b.reply["projects.readFile"] = func(p map[string]any) (any, error) {
		if p["cwd"] != "/home/u/app" || p["relativePath"] != "t3.json" || p["allowMissing"] != true {
			t.Fatalf("readFile payload = %v", p)
		}
		return map[string]any{"relativePath": "t3.json", "contents": "", "byteLength": 0, "truncated": false, "exists": false}, nil
	}
	h.click("Import from t3.json")
	h.shows("No t3.json found in this project.")
	if h.b.last("server.updateSettings") != nil {
		t.Fatal("missing file updated settings")
	}

	h.b.reply["projects.readFile"] = func(map[string]any) (any, error) {
		return nil, errors.New("ENOENT: no such file")
	}
	h.click("Import from t3.json")
	h.shows("No t3.json found in this project.")

	h.b.reply["projects.readFile"] = func(map[string]any) (any, error) {
		return map[string]any{"relativePath": "t3.json", "contents": "", "byteLength": 999999, "truncated": true}, nil
	}
	h.click("Import from t3.json")
	h.shows("t3.json is too large to import.")

	h.b.reply["projects.readFile"] = func(map[string]any) (any, error) {
		return map[string]any{"relativePath": "t3.json", "contents": "{not json", "byteLength": 9, "truncated": false}, nil
	}
	h.click("Import from t3.json")
	h.shows("Could not parse t3.json.")

	h.b.reply["projects.readFile"] = func(map[string]any) (any, error) {
		return map[string]any{"relativePath": "t3.json", "contents": `{"scripts":[]}`, "byteLength": 14, "truncated": false}, nil
	}
	h.click("Import from t3.json")
	h.shows("No scripts found in t3.json.")

	h.b.reply["projects.readFile"] = func(map[string]any) (any, error) {
		return map[string]any{"relativePath": "t3.json", "contents": `{
			// project scripts
			"scripts": [
				{"name": "dev", "command": "echo dup"},
				{"name": "Build!", "command": " go build ", "icon": "build", "runOnWorktreeCreate": true, "previewUrl": " http://localhost:3000 ", "autoOpenPreview": true,},
				{"name": "Build?", "command": "go test", "icon": "nope",},
			],
		}`, "byteLength": 200, "truncated": false}, nil
	}
	h.click("Import from t3.json")
	h.shows("Imported 2 scripts from t3.json (1 already present).")
	list := h.savedScripts()
	if len(list) != 4 {
		t.Fatalf("saved scripts = %v", list)
	}
	b1, b2 := scriptNamed(t, list, "Build!"), scriptNamed(t, list, "Build?")
	if b1["id"] == b2["id"] {
		t.Fatalf("colliding imported ids: %v vs %v", b1, b2)
	}
	if b1["icon"] != "build" || b1["command"] != "go build" || b1["previewUrl"] != "http://localhost:3000" || b1["autoOpenPreview"] != true {
		t.Fatalf("Build! = %v", b1)
	}
	if b1["runOnWorktreeCreate"] != false || scriptNamed(t, list, "Prepare")["runOnWorktreeCreate"] != true {
		t.Fatalf("importing stole existing runOnWorktreeCreate: %v", list)
	}
	if b2["icon"] != "play" {
		t.Fatalf("unknown imported icon = %v", b2)
	}

	h.b.sent = nil
	h.click("Import from t3.json")
	h.shows("All scripts from t3.json are already in this project.")
	if h.b.last("server.updateSettings") != nil {
		t.Fatal("duplicate re-import sent server.updateSettings")
	}
}

func TestServerDefaultScriptsInThreadSettings(t *testing.T) {
	h, laptop := twoServers(t)
	h.b.opts.OnConfig(withSettings(twoModels, settingsNow+`,"defaultProjectScripts":[`+devScript+`]`))
	laptop.opts.OnConfig(withSettings(twoModels, settingsNow+`,"defaultProjectScripts":[]`))
	h.b.reply["server.updateSettings"] = func(p map[string]any) (any, error) {
		var m map[string]any
		_ = json.Unmarshal([]byte(`{`+settingsNow+`}`), &m)
		maps.Copy(m, asMap(p["patch"]))
		return m, nil
	}
	laptop.reply["server.updateSettings"] = h.b.reply["server.updateSettings"]
	h.settle()
	h.resize(900, 2100)
	h.openSettingsPage("Threads")
	h.shows("Default project scripts", "Dev")
	h.snapshot("settings-default-scripts")

	h.click("Add default script")
	var ss *serverScriptState
	for _, v := range h.a.settings.serverScripts {
		if v.form != nil {
			ss = v
			break
		}
	}
	if ss == nil || ss.form == nil {
		t.Fatal("default script form did not open")
	}
	ss.form.name.Set("Lint")
	ss.form.command.Set("npm run lint")
	ss.form.icon.Set("lint")
	h.click("Save script")
	patch := asMap(h.b.last("server.updateSettings")["patch"])
	list, _ := patch["defaultProjectScripts"].([]any)
	if len(list) != 2 {
		t.Fatalf("box defaultProjectScripts patch = %v", patch)
	}
	lint := scriptNamed(t, list, "Lint")
	if lint["icon"] != "lint" || lint["command"] != "npm run lint" {
		t.Fatalf("saved server default script = %v", lint)
	}
	if laptop.last("server.updateSettings") != nil {
		t.Fatal("change went to the wrong server")
	}
	h.resize(480, 360)
	h.snapshot("settings-default-scripts-small")
	h.withinWindow(480)
}

func TestLockedServerDefaultScriptsCannotBeChanged(t *testing.T) {
	h := serverSettings(t, "Threads", settingsNow+`,"defaultProjectScripts":[`+devScript+`]`, `,"managedPolicy":{"organization":"Acme","lockedSettings":["defaultProjectScripts"]}`)
	h.shows("Acme manages the scripts on this server, so they can't be changed here.")
	if h.tt.HasText("Add default script") {
		t.Fatal("locked default scripts can be added")
	}
	if _, ok := h.tt.AccessNamed("Edit Dev"); ok {
		t.Fatal("locked default script can be edited")
	}
}

func TestProjectSettingsErrorShowsOnOfflineSaveFailure(t *testing.T) {
	h := fullProjectHarness(t, `,"defaultModelSelection":{"instanceId":"claude","model":"opus"}`[1:], "", "")
	h.b.reply["server.updateSettings"] = func(map[string]any) (any, error) {
		return nil, errors.New("boom")
	}
	h.click("Default model: Opus")
	h.click("GPT-6")
	h.shows("Not saved: boom")
	if strings.Contains(strings.Join(h.tt.Texts(), " "), "Custom for this project") {
		t.Fatal("failed override showed as applied")
	}
}

func TestProjectChoosesItsTeam(t *testing.T) {
	h := fullProjectHarness(t, `"projectSettingsFolded":true,"projectSettingsOverrides":{"p1":{"unknownKey":"keep"}},`+strings.Replace(teamsNow, "null", `"m"`, 1), "", "")
	h.wantControl("Default team: Mixed")
	if _, ok := h.tt.AccessNamed("Follow server: Team"); ok {
		t.Fatal("reset button shown while already following server")
	}
	h.click("Default team: Mixed")
	h.click("No team")
	patch := asMap(h.b.last("server.updateSettings")["patch"])
	p1 := asMap(asMap(patch["projectSettingsOverrides"])["p1"])
	if value, own := p1["defaultAgentTeamId"]; !own || value != nil || p1["unknownKey"] != "keep" {
		t.Fatalf("opting out must be stored as null beside the rest, got %v", p1)
	}
	h.wantControl("Default team: No team")
	h.snapshot("project-team")

	h.click("Follow server: Team")
	patch = asMap(h.b.last("server.updateSettings")["patch"])
	if _, own := asMap(asMap(patch["projectSettingsOverrides"])["p1"])["defaultAgentTeamId"]; own {
		t.Fatalf("still its own: %v", patch)
	}
	h.wantControl("Default team: Mixed")
}
