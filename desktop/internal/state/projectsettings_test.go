package state

import (
	"encoding/json"
	"reflect"
	"slices"
	"testing"
)

func mustConfig(t *testing.T, raw string) Config {
	t.Helper()
	var c Config
	if err := c.Apply(json.RawMessage(raw)); err != nil {
		t.Fatalf("apply config: %v", err)
	}
	return c
}

func asJSONMap(t *testing.T, v any) map[string]any {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	return m
}

func TestProjectSettingsOverridesAndResets(t *testing.T) {
	c := mustConfig(t, `{"type":"snapshot","config":{"providers":[],"settings":{
		"defaultModelSelection":{"instanceId":"claude","model":"opus"},
		"defaultRuntimeMode":"full-access",
		"projectSettingsOverrides":{
			"p1":{"defaultRuntimeMode":"auto","providerInstances":{"claude":{"enabled":true}},"unknownFlag":42},
			"p2":{"defaultModelSelection":null}
		}
	}}}`)

	if c.HasOwn("p1", "defaultModelSelection") {
		t.Fatal("p1 unexpectedly owns defaultModelSelection")
	}
	if got := c.ProjectModel("p1"); got == nil || got.Model != "opus" {
		t.Fatalf("p1 inherited model = %+v, want opus", got)
	}
	if !c.HasOwn("p2", "defaultModelSelection") || c.ProjectModel("p2") != nil {
		t.Fatalf("p2 explicit null model = %+v (own=%v)", c.ProjectModel("p2"), c.HasOwn("p2", "defaultModelSelection"))
	}

	patch := asJSONMap(t, c.ProjectPatch("p1", "defaultModelSelection", ModelSelection{InstanceID: "codex", Model: "gpt"}))
	entry := patch["projectSettingsOverrides"].(map[string]any)["p1"].(map[string]any)
	if entry["defaultRuntimeMode"] != "auto" || entry["unknownFlag"] != float64(42) || entry["providerInstances"] == nil {
		t.Fatalf("ProjectPatch dropped sibling fields: %v", entry)
	}
	if got := entry["defaultModelSelection"].(map[string]any); got["instanceId"] != "codex" || got["model"] != "gpt" {
		t.Fatalf("ProjectPatch model = %v", got)
	}

	reset := asJSONMap(t, c.ProjectReset("p2", "defaultModelSelection"))
	if val, ok := reset["projectSettingsOverrides"].(map[string]any)["p2"]; !ok || val != nil {
		t.Fatalf("ProjectReset leaving empty entry should send null, got %v (present=%v)", val, ok)
	}

	resetOne := asJSONMap(t, c.ProjectReset("p1", "defaultRuntimeMode"))
	kept := resetOne["projectSettingsOverrides"].(map[string]any)["p1"].(map[string]any)
	if _, stillThere := kept["defaultRuntimeMode"]; stillThere || kept["unknownFlag"] != float64(42) {
		t.Fatalf("ProjectReset(p1, defaultRuntimeMode) = %v", kept)
	}
}

func TestProjectCleanupPoliciesAndRules(t *testing.T) {
	c := mustConfig(t, `{"type":"snapshot","config":{"providers":[],"settings":{
		"storageCleanup":{"worktreeKeepWhen":"any-local-files","worktreeAfterDays":14,"worktreeSettledAfterDays":null,"worktreeOnMerge":true,"worktreeOnDelete":false,"worktreeUnchanged":false},
		"projectSettingsOverrides":{
			"p1":{"worktreeCleanup":{"mode":"off"}},
			"p2":{"worktreeCleanup":{"mode":"custom","rules":{"worktreeKeepWhen":"tracked-changes","worktreeAfterDays":7,"worktreeSettledAfterDays":1,"worktreeOnMerge":false,"worktreeOnDelete":true,"worktreeUnchanged":false,"extraRule":"keep"}}}
		}
	}}}`)

	if got := c.ProjectCleanup("p3"); got != "" {
		t.Fatalf("p3 cleanup mode = %q, want empty", got)
	}
	if got := c.ProjectCleanup("p1"); got != "off" {
		t.Fatalf("p1 cleanup mode = %q, want off", got)
	}
	if got := c.ProjectCleanup("p2"); got != "custom" {
		t.Fatalf("p2 cleanup mode = %q, want custom", got)
	}

	offPatch := asJSONMap(t, c.ProjectCleanupPatch("p3", "off"))
	p3Off := offPatch["projectSettingsOverrides"].(map[string]any)["p3"].(map[string]any)["worktreeCleanup"].(map[string]any)
	if p3Off["mode"] != "off" || len(p3Off) != 1 {
		t.Fatalf("off patch = %v", p3Off)
	}

	customPatch := asJSONMap(t, c.ProjectCleanupPatch("p3", "custom"))
	p3Rules := customPatch["projectSettingsOverrides"].(map[string]any)["p3"].(map[string]any)["worktreeCleanup"].(map[string]any)["rules"].(map[string]any)
	if p3Rules["worktreeKeepWhen"] != "any-local-files" || p3Rules["worktreeAfterDays"] != float64(14) || p3Rules["worktreeOnMerge"] != true {
		t.Fatalf("custom patch should seed from server rules, got %v", p3Rules)
	}

	rulePatch := asJSONMap(t, c.ProjectCleanupRulePatch("p2", "worktreeUnchanged", true))
	p2Rules := rulePatch["projectSettingsOverrides"].(map[string]any)["p2"].(map[string]any)["worktreeCleanup"].(map[string]any)["rules"].(map[string]any)
	if p2Rules["worktreeUnchanged"] != true || p2Rules["worktreeKeepWhen"] != "tracked-changes" || p2Rules["extraRule"] != "keep" {
		t.Fatalf("rule patch = %v", p2Rules)
	}
}

func TestScriptIconAndImported(t *testing.T) {
	wantIcons := []string{"play", "test", "lint", "configure", "build", "debug"}
	if !reflect.DeepEqual(ScriptIcons(), wantIcons) {
		t.Fatalf("ScriptIcons() = %v, want %v", ScriptIcons(), wantIcons)
	}

	var sc Script
	if err := json.Unmarshal([]byte(`{"id":"dev","name":" Dev ","command":" npm run dev ","icon":"bogus","previewUrl":" http://localhost:5173 ","autoOpenPreview":true,"runOnWorktreeCreate":true,"async":false,"unknown":123}`), &sc); err != nil {
		t.Fatal(err)
	}
	if sc.Icon() != "play" {
		t.Fatalf("unknown icon defaulted to %q", sc.Icon())
	}
	sc.SetIcon("lint")
	if sc.Icon() != "lint" {
		t.Fatalf("SetIcon(lint) -> %q", sc.Icon())
	}
	raw := asJSONMap(t, sc)
	if raw["icon"] != "lint" || raw["unknown"] != float64(123) || raw["autoOpenPreview"] != true {
		t.Fatalf("marshaled script = %v", raw)
	}
	sc.SetIcon("invalid")
	if sc.Icon() != "play" {
		t.Fatalf("invalid SetIcon -> %q", sc.Icon())
	}

	imp := sc.Imported("dev-2")
	imp.SetIcon("test")
	impRaw := asJSONMap(t, imp)
	if imp.ID != "dev-2" || imp.Name != "Dev" || imp.Command != "npm run dev" || imp.PreviewURL != "http://localhost:5173" {
		t.Fatalf("imported script = %+v", imp)
	}
	if _, leaked := impRaw["unknown"]; leaked {
		t.Fatalf("Imported kept unknown field: %v", impRaw)
	}

	var validIcon Script
	_ = json.Unmarshal([]byte(`{"name":"Test","command":"go test","icon":"debug"}`), &validIcon)
	if got := validIcon.Imported("test"); got.Icon() != "debug" {
		t.Fatalf("Imported dropped valid icon: %q", got.Icon())
	}

	sc.PreviewURL, sc.OpensPreview = "", false
	cleared := asJSONMap(t, sc)
	if _, has := cleared["previewUrl"]; has {
		t.Fatalf("empty previewUrl should be omitted: %v", cleared)
	}
	if cleared["autoOpenPreview"] != false {
		t.Fatalf("previously sent autoOpenPreview should serialize false: %v", cleared)
	}
}

func TestScriptKeysRulesAndApply(t *testing.T) {
	c := mustConfig(t, `{"type":"snapshot","config":{"providers":[],"settings":{},"keybindings":[
		{"command":"script.dev.run","shortcut":{"key":" ","metaKey":false,"ctrlKey":false,"shiftKey":false,"altKey":false,"modKey":true}},
		{"command":"script.dev.run","shortcut":{"key":"r","metaKey":false,"ctrlKey":false,"shiftKey":true,"altKey":false,"modKey":true},"whenAst":{"type":"identifier","name":"terminalFocus"}},
		{"command":"script.other.run","shortcut":{"key":"o","metaKey":false,"ctrlKey":false,"shiftKey":false,"altKey":true,"modKey":true}}
	]}}`)

	rules := c.ScriptRules("dev")
	if len(rules) != 2 {
		t.Fatalf("ScriptRules(dev) = %+v", rules)
	}
	if rules[0].Off || rules[0].When != "" {
		t.Fatalf("unconditional rule = %+v", rules[0])
	}
	if got := rules[0].Rule(); got["key"] != "mod+space" || got["command"] != "script.dev.run" {
		t.Fatalf("space rule = %v", got)
	}
	if !rules[1].Off || rules[1].When != "terminalFocus" {
		t.Fatalf("when-guarded rule = %+v", rules[1])
	}
	if got := rules[1].Rule(); got["key"] != "mod+shift+r" || got["when"] != "terminalFocus" {
		t.Fatalf("guarded rule = %v", got)
	}

	c.ApplyScriptKeys(json.RawMessage(`{"keybindings":[
		{"command":"script.dev.run","shortcut":{"key":"t","metaKey":false,"ctrlKey":false,"shiftKey":true,"altKey":false,"modKey":true},"whenAst":{"type":"identifier","name":"isDesktop"}}
	],"issues":[]}`))
	after := c.ScriptRules("dev")
	if len(after) != 1 || after[0].Off || after[0].Key != "t" || after[0].When != "isDesktop" {
		t.Fatalf("after ApplyScriptKeys = %+v", after)
	}
	if len(c.ScriptRules("other")) != 0 {
		t.Fatal("stale rule for other script kept after ApplyScriptKeys")
	}
}

func TestServerScriptsPatch(t *testing.T) {
	c := mustConfig(t, `{"type":"snapshot","config":{"providers":[],"settings":{
		"defaultProjectScripts":[{"id":"dev","name":"Dev","command":"npm run dev","icon":"debug","runOnWorktreeCreate":false}]
	}}}`)
	got := c.ServerScripts()
	if len(got) != 1 || got[0].ID != "dev" || got[0].Icon() != "debug" {
		t.Fatalf("ServerScripts() = %+v", got)
	}
	next := slices.Clone(got)
	next = append(next, Script{ID: "test", Name: "Test", Command: "go test"})
	patch := asJSONMap(t, ServerScriptsPatch(next))
	list := patch["defaultProjectScripts"].([]any)
	if len(list) != 2 || list[1].(map[string]any)["icon"] != "play" {
		t.Fatalf("ServerScriptsPatch = %v", patch)
	}
}
