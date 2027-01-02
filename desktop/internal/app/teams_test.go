package app

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/fijar-lazuardy/lokal/desktop/internal/state"
)

const (
	mixedTeam = `"name":"Mixed","lead":{"instanceId":"claude","model":"sonnet"},"flow":"fixed","fromNewerServer":{"n":1},
		"roles":{"research":{"modelSelection":{"instanceId":"claude","model":"haiku"}},
		"review":{"modelSelection":{"instanceId":"claude","model":"sonnet","options":[{"id":"effort","value":"low"}]},"instructions":"Be strict."}}`
	teamsNow = `"agentTeams":{"m":{` + mixedTeam + `}},"defaultAgentTeamId":null`
)

func openTeams(t *testing.T, settings string) *harness {
	h := openThreadDefaults(t, withSettings(twoModels, settings))
	h.resize(900, 1500)
	h.click("Teams")
	return h
}

// team is mixedTeam as sent to the server, after change.
func team(change func(team jsonMap)) jsonMap {
	var m jsonMap
	if err := json.Unmarshal([]byte("{"+mixedTeam+"}"), &m); err != nil {
		panic(err)
	}
	change(m)
	return jsonMap{"agentTeams": jsonMap{"m": m}}
}

const mixedRow = "Mixed, Sonnet leads Haiku, Sonnet"

// The server replaces a team whole, so each change takes along the rest of it,
// also what this client does not know.
func TestTeamChangesKeepTheRestOfTheTeam(t *testing.T) {
	h := openTeams(t, teamsNow)
	h.replySettings(teamsNow)
	h.click(mixedRow)
	h.shows("The lead does this itself.", "If not set, the lead decides alone.")
	h.snapshot("teams")

	h.click("Implementation: Not set")
	h.click("GPT-6")
	want := []any{team(func(m jsonMap) {
		m["roles"].(jsonMap)["implementation"] = jsonMap{"modelSelection": jsonMap{"instanceId": "codex", "model": "gpt"}}
	})}
	h.wantPatches(want...)

	h.click("Review reasoning: Low")
	h.click("High")
	want = append(want, team(func(m jsonMap) {
		m["roles"].(jsonMap)["review"].(jsonMap)["modelSelection"].(jsonMap)["options"] = []any{jsonMap{"id": "effort", "value": "high"}}
	}))
	h.wantPatches(want...)

	h.click("Review: Sonnet")
	h.click("Claude Haiku")
	want = append(want, team(func(m jsonMap) {
		m["roles"].(jsonMap)["review"].(jsonMap)["modelSelection"] = jsonMap{"instanceId": "claude", "model": "haiku"}
	}))
	h.wantPatches(want...)

	h.click("Research: Haiku")
	h.click("Not set")
	want = append(want, team(func(m jsonMap) { delete(m["roles"].(jsonMap), "research") }))
	h.wantPatches(want...)

	h.click("Advisor: Not set")
	h.click("GPT-6")
	want = append(want, team(func(m jsonMap) {
		m["roles"].(jsonMap)["advisor"] = jsonMap{"modelSelection": jsonMap{"instanceId": "codex", "model": "gpt"}}
	}))
	h.wantPatches(want...)

	h.click("Use for new threads")
	want = append(want, jsonMap{"defaultAgentTeamId": "m"})
	h.wantPatches(want...)
}

func TestTeamInstructionsAndName(t *testing.T) {
	h := openTeams(t, teamsNow)
	h.replySettings(teamsNow)
	h.click(mixedRow)
	h.click("Instructions: Review")
	h.writeIn("Review instructions", " Cite lines.")
	h.click("Save: Review instructions")
	want := []any{team(func(m jsonMap) { m["roles"].(jsonMap)["review"].(jsonMap)["instructions"] = "Be strict. Cite lines." })}
	h.wantPatches(want...)

	h.writeIn("Name", strings.Repeat("x", maxTeamName))
	h.click("Save: Name")
	h.shows("Not saved: a name has at most 80 characters.")
	h.wantPatches(want...)
}

func TestAddDuplicateAndDeleteATeam(t *testing.T) {
	h := openTeams(t, `"agentTeams":{},"defaultAgentTeamId":null`)
	h.shows("No teams. Threads use one model for everything.")
	h.click("Add team")
	added := h.patches()[0].(jsonMap)["agentTeams"].(jsonMap)
	if len(added) != 1 {
		t.Fatalf("added %v", added)
	}
	for _, v := range added {
		if m := v.(jsonMap); m["name"] != "New team" || m["lead"].(jsonMap)["model"] != "haiku" {
			t.Fatalf("added %v", m)
		}
	}

	h = openTeams(t, strings.Replace(teamsNow, "null", `"m"`, 1))
	h.shows("Default")
	h.click(mixedRow)
	h.click("Duplicate")
	for id, v := range h.patches()[0].(jsonMap)["agentTeams"].(jsonMap) {
		if m := v.(jsonMap); id == "m" || m["name"] != "Mixed copy" || m["flow"] != "fixed" {
			t.Fatalf("copied %s: %v", id, m)
		}
	}

	h = openTeams(t, strings.Replace(teamsNow, "null", `"m"`, 1))
	h.replySettings(`"agentTeams":{},"defaultAgentTeamId":null`)
	h.click(mixedRow)
	h.click("Delete…")
	h.shows("Delete team?")
	if n := len(h.patches()); n != 0 {
		t.Fatalf("deleted without asking: %d patches", n)
	}
	h.click("Delete team")
	h.wantPatches(jsonMap{"agentTeams": jsonMap{"m": nil}, "defaultAgentTeamId": nil})
	h.shows("No teams. Threads use one model for everything.")
}

func TestTeamsSayWhatWillNotWork(t *testing.T) {
	config := strings.Replace(twoModels, `"instanceId":"codex","driver":"codex","displayName":"Codex"`, `"instanceId":"codex","driver":"grok","displayName":"Grok"`, 1)
	h := openThreadDefaults(t, withSettings(config, `"agentTeams":{"m":{"name":"Odd","lead":{"instanceId":"gone","model":"old"},
		"roles":{"review":{"modelSelection":{"instanceId":"codex","model":"gpt"}},"implementation":{"modelSelection":{"instanceId":"codex","model":"gpt"}}}}}`))
	h.resize(420, 1500)
	h.openSidebar()
	h.click("Teams")
	h.click("Odd, old leads GPT-6")
	warning := "This provider may still change files. Read-only work isn't enforced for it."
	h.shows(warning)
	n := 0
	for _, text := range h.tt.Texts() {
		if text == warning {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("%d warnings; only the reviewer must not write", n)
	}
	h.snapshot("teams-narrow")
}

func TestTeamsNeedAServerThatKnowsThem(t *testing.T) {
	h := openTeams(t, `"defaultAutoPull":true`)
	h.shows("This server doesn't know teams yet. Update it to use them.")
	if h.tt.HasText("Add team") {
		t.Fatal("offers to add one")
	}
	var c state.Config
	if c.HasAgentTeams() || len(c.AgentTeams()) != 0 {
		t.Fatal("teams before the settings")
	}
}

func TestTeamPlanApprovalAndWorkers(t *testing.T) {
	h := openTeams(t, teamsNow)
	h.replySettings(teamsNow)
	h.click(mixedRow)
	if !h.checked("Ask me before changing files") {
		t.Fatal("a team asks unless it says otherwise")
	}
	h.shows("The lead shows you its plan first. Research and review can start before that.", "Only one of them may change files at a time.")
	h.click("Ask me before changing files")
	want := []any{team(func(m jsonMap) { m["planApproval"] = false })}
	h.wantPatches(want...)

	h.click("Workers at once: 4")
	h.click("2")
	want = append(want, team(func(m jsonMap) { m["maxParallel"] = 2.0 }))
	h.wantPatches(want...)

	h = openTeams(t, strings.Replace(teamsNow, `"flow":"fixed"`, `"flow":"fixed","planApproval":false,"maxParallel":12`, 1))
	h.click(mixedRow)
	h.wantControl("Workers at once: 12")
	if h.checked("Ask me before changing files") {
		t.Fatal("the switch is on")
	}
}

func TestTeamFlowAndFixRounds(t *testing.T) {
	h := openTeams(t, teamsNow)
	h.replySettings(teamsNow)
	h.click(mixedRow)
	h.wantControl("Flow: Fixed")
	h.wantControl("Fix rounds after a failed review: 2") // the server's default
	h.click("Flow: Fixed")
	h.shows("The lead chooses the steps", "It follows them in order")
	h.snapshot("teams-flow")
	h.click("Auto")
	want := []any{team(func(m jsonMap) { m["flow"] = "auto" })}
	h.wantPatches(want...)

	h.click("Fix rounds after a failed review: 2")
	h.click("0")
	want = append(want, team(func(m jsonMap) { m["maxReviewRounds"] = 0.0 }))
	h.wantPatches(want...)

	// Neither flow nor rounds as stored before they were shown, and the order
	// of the team's steps is its own.
	old := strings.Replace(teamsNow, `"flow":"fixed"`, `"steps":["review","research"]`, 1)
	h = openTeams(t, old)
	h.replySettings(old)
	h.click(mixedRow)
	h.wantControl("Flow: Auto")
	h.click("Flow: Auto")
	h.click("Fixed")
	sent := h.patches()[0].(map[string]any)["agentTeams"].(map[string]any)["m"].(map[string]any)
	if got := fmt.Sprint(sent["steps"]); got != "[review research]" || sent["flow"] != "fixed" {
		t.Fatalf("sent %v", sent)
	}

	h = openTeams(t, strings.Replace(teamsNow, `"flow":"fixed"`, `"flow":"fixed","maxReviewRounds":9`, 1))
	h.click(mixedRow)
	h.wantControl("Fix rounds after a failed review: 9")
}

func TestTeamBackups(t *testing.T) {
	config := strings.Replace(twoModels, `"config":{`, `"config":{"environment":{"capabilities":{"agentTeamFallbacks":true}},`, 1)
	teams := `"agentTeams":{"m":{"name":"Mixed","lead":{"instanceId":"claude","model":"sonnet"},
		"roles":{"review":{"modelSelection":{"instanceId":"claude","model":"sonnet"},"fallbacks":[{"instanceId":"claude","model":"haiku"}]}}}}`
	h := openThreadDefaults(t, withSettings(config, teams))
	h.resize(900, 1800)
	h.click("Teams")
	h.click("Mixed, Sonnet leads Sonnet · 1 backup")
	h.shows("Lokal starts with 1 and moves to the next model when one fails or reaches its limit.")
	h.snapshot("teams-backups")
	review := func(first string, backups ...any) jsonMap {
		model := func(name string) jsonMap { return jsonMap{"instanceId": "claude", "model": name} }
		list := []any{}
		for _, b := range backups {
			list = append(list, model(b.(string)))
		}
		return jsonMap{"agentTeams": jsonMap{"m": jsonMap{"name": "Mixed", "lead": model("sonnet"),
			"roles": jsonMap{"review": jsonMap{"modelSelection": model(first), "fallbacks": list}}}}}
	}
	h.replySettings(teams)
	h.click("More: Review backup 1")
	h.click("Move up: Review backup 1")
	want := []any{review("haiku", "sonnet")}
	h.wantPatches(want...)
	h.click("More: Review")
	h.click("Remove: Review")
	want = append(want, review("haiku"))
	h.wantPatches(want...)

	h.click("Review: Add backup")
	h.click("GPT-6")
	added := h.patches()[2].(jsonMap)["agentTeams"].(jsonMap)["m"].(jsonMap)["roles"].(jsonMap)["review"].(jsonMap)["fallbacks"].([]any)
	if len(added) != 2 || added[1].(jsonMap)["model"] != "gpt" {
		t.Fatalf("sent %v", added)
	}

	// A server without backups shows the first choice alone.
	h = openThreadDefaults(t, withSettings(twoModels, teams))
	h.resize(900, 1800)
	h.click("Teams")
	h.click("Mixed, Sonnet leads Sonnet · 1 backup")
	for _, info := range h.tt.AccessAll() {
		if strings.Contains(info.Name, "backup 1") || strings.Contains(info.Name, "Add backup") || strings.Contains(info.Name, "place ") || strings.HasPrefix(info.Name, "More:") {
			t.Fatalf("offers an order: %q", info.Name)
		}
	}
}
