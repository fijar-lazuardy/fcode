package app

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/lokal/desktop/internal/state"
)

const toolsCapable = `,"environment":{"serverVersion":"1","platform":{"os":"linux"},"capabilities":{"agentTools":true,"worktreesDirectory":true}}`

const mcpSettingsNow = settingsNow + `,"worktreesDirectory":"","disabledSkills":["gone"],"mcpServers":{
	"github":{"enabled":true,"transport":{"type":"stdio","command":"npx","args":["-y","@modelcontextprotocol/server-github","--a-rather-long-argument-that-has-to-be-cut-off-somewhere"],"env":[{"name":"GITHUB_TOKEN","value":"","sensitive":true,"valueRedacted":true},{"name":"MODE","value":"read","sensitive":false}]}},
	"docs":{"enabled":false,"transport":{"type":"http","url":"https://example.com/mcp","headers":[{"name":"Authorization","value":"","sensitive":true,"valueRedacted":true}]}}}`

// writeField replaces what the field called name has.
func (h *harness) writeField(name, text string) {
	h.t.Helper()
	b := h.control(name).Bounds
	h.tt.ClickAt(ui.Point{X: b.X + b.W/2, Y: b.Y + b.H/2})
	h.key(ui.Cmd, ui.KeyA)
	h.tt.Type(text)
	h.settle()
}

func transportOf(env ...any) jsonMap {
	return jsonMap{"type": "stdio", "command": "npx", "args": []any{"-y", "@modelcontextprotocol/server-github", "--a-rather-long-argument-that-has-to-be-cut-off-somewhere"}, "env": env}
}

var (
	savedToken = jsonMap{"name": "GITHUB_TOKEN", "value": "", "sensitive": true, "valueRedacted": true}
	modeRead   = jsonMap{"name": "MODE", "value": "read", "sensitive": false}
)

func TestMCPServersAreListedSwitchedAndRemoved(t *testing.T) {
	h := serverSettings(t, mcpPage, mcpSettingsNow, toolsCapable)
	h.shows("github", "docs", "URL · https://example.com/mcp")
	h.snapshot("settings-mcp")
	h.replySettings(mcpSettingsNow)
	h.click("Use github")
	// A saved secret goes back as saved, never as an empty one.
	want := []any{jsonMap{"mcpServers": jsonMap{"github": jsonMap{"enabled": false, "transport": transportOf(savedToken, modeRead)}}}}
	h.wantPatches(want...)

	h.click("Remove docs…")
	h.shows("Its saved secrets are deleted too.")
	h.click("Cancel")
	h.wantPatches(want...)
	h.click("Remove docs…")
	h.click("Remove docs for good")
	h.wantPatches(append(want, jsonMap{"mcpServers": jsonMap{"docs": nil}})...)
}

func TestMCPServerIsEdited(t *testing.T) {
	h := serverSettings(t, mcpPage, mcpSettingsNow, toolsCapable)
	h.click("Edit github")
	h.shows("GITHUB_TOKEN")
	h.snapshot("settings-mcp-edit")
	h.refuseSettings("disk full")
	h.click("Save server")
	h.shows("Not saved: disk full")
	// The form stays with what was written.
	h.replySettings(mcpSettingsNow)
	h.click("Save server")
	want := jsonMap{"mcpServers": jsonMap{"github": jsonMap{"enabled": true, "transport": transportOf(savedToken, modeRead)}}}
	h.wantPatches(want, want)
	if h.tt.HasText("Save server") {
		t.Fatal("the form stays after it was saved")
	}

	h.click("Edit github")
	h.click("Remove variable") // the first, which drops the secret
	h.click("Save server")
	h.wantPatches(want, want, jsonMap{"mcpServers": jsonMap{"github": jsonMap{"enabled": true, "transport": transportOf(modeRead)}}})
}

func TestMCPServerIsAdded(t *testing.T) {
	h := serverSettings(t, mcpPage, mcpSettingsNow, toolsCapable)
	h.replySettings(mcpSettingsNow)
	h.click("Add server to box")
	h.writeField("Server name", "github")
	h.click("Save server")
	h.shows("There is a server called github already.")
	h.writeField("Server name", "t3-code")
	h.click("Save server")
	h.shows("t3-code is taken.")
	h.writeField("Server name", "linear")
	h.click("Save server")
	h.shows("Enter the command that starts the server.")
	h.writeField("Command to run", "uvx")
	h.click("Add argument")
	h.writeField("Argument", "linear-mcp")
	h.click("Add variable")
	h.writeField("Variable name", "LINEAR_KEY")
	h.writeField("Variable value", "lin_123")
	h.snapshot("settings-mcp-add")
	h.click("Save server")
	h.wantPatches(jsonMap{"mcpServers": jsonMap{"linear": jsonMap{"enabled": true, "transport": jsonMap{
		"type": "stdio", "command": "uvx", "args": []any{"linear-mcp"},
		"env": []any{jsonMap{"name": "LINEAR_KEY", "value": "lin_123", "sensitive": true}},
	}}}})
}

func TestMCPServerByURL(t *testing.T) {
	h := serverSettings(t, mcpPage, mcpSettingsNow, toolsCapable)
	h.replySettings(mcpSettingsNow)
	h.click("Add server to box")
	h.writeField("Server name", "wiki")
	h.clickSegment("Reached by", "URL")
	h.writeField("Server URL", "example.org")
	h.click("Save server")
	h.shows("Enter a URL that starts with http:// or https://.")
	h.writeField("Server URL", "https://example.org/mcp")
	h.click("Save server")
	h.wantPatches(jsonMap{"mcpServers": jsonMap{"wiki": jsonMap{"enabled": true, "transport": jsonMap{"type": "http", "url": "https://example.org/mcp"}}}})
}

func TestToolPagesAskOldServersToUpdate(t *testing.T) {
	h := serverSettings(t, mcpPage, settingsNow, "")
	h.shows(needsUpdate)
	if h.tt.HasText("Add server") {
		t.Fatal("servers can be added to a server without them")
	}
	h.click(skillsPage)
	h.shows(needsUpdate)
	h.click(worktreesPage)
	h.shows(needsUpdate)
}

const skillProviders = `,"providers":[
	{"instanceId":"claude","driver":"claudeAgent","enabled":true,"status":"ready","models":[],"skills":[{"name":"commit","description":"Write the commit","enabled":true},{"name":"a-skill-with-a-very-long-name-that-has-no-end-in-sight-at-all-whatsoever","description":"A long description that goes on and on, far past the width of the card it is in, to be cut off.","enabled":true}]},
	{"instanceId":"codex","driver":"codex","enabled":true,"status":"ready","models":[],"skills":[{"name":"commit","enabled":true}]},
	{"instanceId":"pi","driver":"pi","enabled":true,"status":"ready","models":[],"skills":[{"name":"mine","enabled":true}]}]`

func skillsHarness(t *testing.T) *harness {
	config := `{"type":"snapshot","config":{"settings":{` + mcpSettingsNow + `}` + skillProviders + toolsCapable + `}}`
	h := openThreadDefaults(t, []byte(config))
	h.resize(900, 1200)
	h.click(skillsPage)
	return h
}

func TestSkillsAreHiddenAndShown(t *testing.T) {
	h := skillsHarness(t)
	h.shows("commit", "Claude, Codex", "Pi · can't be switched off", "No provider has it now")
	h.snapshot("settings-skills")
	if !h.control("Use skill mine").Disabled {
		t.Fatal("a skill that stays can be switched off")
	}
	h.replySettings(replaced(mcpSettingsNow, `["gone"]`, `["commit","gone"]`))
	h.click("Use skill commit")
	h.wantPatches(jsonMap{"disabledSkills": []any{"commit", "gone"}})
	if h.checked("Use skill commit") {
		t.Fatal("on after it was switched off")
	}
	h.replySettings(mcpSettingsNow)
	h.click("Use skill commit")
	h.wantPatches(jsonMap{"disabledSkills": []any{"commit", "gone"}}, jsonMap{"disabledSkills": []any{"gone"}})
}

func TestWorktreeFolder(t *testing.T) {
	h := serverSettings(t, worktreesPage, mcpSettingsNow, toolsCapable)
	h.writeField("Make worktrees in", "trees")
	h.click("Save: Make worktrees in")
	h.shows("Enter a full path, or one that starts with ~.")
	h.wantPatches()
	h.replySettings(replaced(mcpSettingsNow, `"worktreesDirectory":""`, `"worktreesDirectory":"~/trees"`))
	h.writeField("Make worktrees in", "~/trees")
	h.click("Save: Make worktrees in")
	h.wantPatches(jsonMap{"worktreesDirectory": "~/trees"})
	h.snapshot("settings-worktrees-folder")
	h.replySettings(mcpSettingsNow)
	h.writeField("Make worktrees in", " ")
	h.click("Save: Make worktrees in")
	h.wantPatches(jsonMap{"worktreesDirectory": "~/trees"}, jsonMap{"worktreesDirectory": ""})
}

func TestToolPagesFitANarrowWindow(t *testing.T) {
	h := serverSettings(t, mcpPage, mcpSettingsNow, toolsCapable)
	h.click("Edit github")
	h.resize(520, 1200)
	h.snapshot("settings-mcp-narrow")
	h.withinWindow(520)
	if !strings.Contains(h.control("Save server").Name, "Save") {
		t.Fatal("no save button")
	}
}

const projectMCPSettings = `"projectSettingsFolded":true,"mcpServers":{"github":{"enabled":true,"transport":{"type":"stdio","command":"npx"}}},
	"projectSettingsOverrides":{"p1":{"unknownKey":"keep","mcpServers":{"mine":{"enabled":true,"transport":{"type":"http","url":"https://example.com/mcp"}}}}}`

func TestProjectSwitchesMCPServers(t *testing.T) {
	h := projectHarness(t, projectMCPSettings, toolsCapable)
	h.shows("Same as the server: on.", "Only for this project.")
	var all map[string]any
	_ = json.Unmarshal([]byte(`{`+projectMCPSettings+`}`), &all)
	h.b.reply["server.updateSettings"] = func(p map[string]any) (any, error) {
		for id, entry := range asMap(asMap(p["patch"])["projectSettingsOverrides"]) {
			asMap(all["projectSettingsOverrides"])[id] = entry
			all["projectSettingsOverrides"] = map[string]any{id: entry}
		}
		return all, nil
	}
	h.snapshot("project-settings-mcp")
	h.choose("Project MCP server: github: Same as server", "Off")
	h.choose("Project MCP server: mine: On", "Off")
	h.shows("Only for this project.")
	h.choose("Project MCP server: github: Off", "Same as server")
	own := jsonMap{"enabled": true, "transport": jsonMap{"type": "http", "url": "https://example.com/mcp"}}
	var got []any
	for _, p := range h.patches() {
		got = append(got, asMap(asMap(asMap(p)["projectSettingsOverrides"])["p1"]))
	}
	off := jsonMap{"enabled": false, "transport": own["transport"]}
	want := []any{
		jsonMap{"unknownKey": "keep", "mcpServers": jsonMap{"github": jsonMap{"enabled": false}, "mine": own}},
		jsonMap{"unknownKey": "keep", "mcpServers": jsonMap{"github": jsonMap{"enabled": false}, "mine": off}},
		jsonMap{"unknownKey": "keep", "mcpServers": jsonMap{"mine": off}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("sent %v\nwant %v", got, want)
	}
}

func TestSwitchedOffSkillsAreNotOffered(t *testing.T) {
	h := catalogThread(t)
	h.settingsUpdated(`"disabledSkills":["code-review"]`)
	h.click("Message")
	h.tt.Type("$code")
	h.settle()
	if h.tt.HasText("$code-review") {
		t.Fatal("a switched-off skill is offered")
	}
}

func TestAnEditOutlivesItsServer(t *testing.T) {
	h := serverSettings(t, mcpPage, mcpSettingsNow, toolsCapable)
	h.click("Edit github")
	h.writeField("Command to run", "bunx")
	config := string(withSettings(twoModels, settingsNow+`,"mcpServers":{}`))
	h.b.opts.OnConfig(json.RawMessage(config[:len(config)-2] + toolsCapable + "}}"))
	h.settle()
	h.shows("This server was removed while you edited it.")
	h.replySettings(mcpSettingsNow)
	h.click("Save server")
	h.shows("Enter the value of GITHUB_TOKEN again.")
	h.click("Remove variable")
	h.click("Save server")
	transport := transportOf(modeRead)
	transport["command"] = "bunx"
	h.wantPatches(jsonMap{"mcpServers": jsonMap{"github": jsonMap{"enabled": true, "transport": transport}}})
}

func TestSkillNamesMatchWithoutCase(t *testing.T) {
	c := state.Config{DisabledSkills: []string{"Deploy"}, Providers: []state.Provider{{Driver: "codex", Skills: []state.Skill{{Name: "deploy"}}}}}
	if !c.SkillHidden("p1", "deploy") {
		t.Error("shown")
	}
	if got := listedSkills(&c); len(got) != 1 || got[0].name != "deploy" {
		t.Errorf("listed %+v", got)
	}
	if got := c.DisabledSkillsPatch("deploy", false)["disabledSkills"]; !reflect.DeepEqual(got, []string{}) {
		t.Errorf("patch %v", got)
	}
}

func TestMCPFormEscapeDismissesAndReopens(t *testing.T) {
	h := serverSettings(t, mcpPage, mcpSettingsNow, toolsCapable)
	h.click("Add server to box")
	h.shows("Save server")
	h.tt.Key(0, ui.KeyEscape)
	h.tt.Frame()
	h.flush()
	if h.a.settings.mcp != nil {
		t.Fatal("MCP form stayed set after Escape")
	}
	if h.tt.HasText("Save server") {
		t.Fatal("MCP dialog stayed open after Escape")
	}
	h.click("Add server to box")
	h.shows("Save server")
	if h.a.settings.mcp == nil {
		t.Fatal("MCP dialog did not reopen on second click")
	}
}
