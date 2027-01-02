package app

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/fijar-lazuardy/lokal/desktop/internal/state"
)

func (h *harness) launched() jsonMap {
	h.t.Helper()
	h.launchModes()
	return h.b.last("orchestration.launchThread")
}

func model(instance, slug string) jsonMap { return jsonMap{"instanceId": instance, "model": slug} }

func TestNewThreadStartsWithTheLeadOfItsTeam(t *testing.T) {
	const teams = `"defaultModelSelection":{"instanceId":"codex","model":"gpt"},"agentTeams":{"m":{` + mixedTeam + `},"solo":{"name":"Solo","lead":{"instanceId":"claude","model":"haiku"},"roles":{}}}`
	for _, tc := range []struct {
		name, settings string
		clicks         []string
		team           any
		model          jsonMap
	}{
		{"the server's default", `,"defaultAgentTeamId":"m"`, nil, "m", model("claude", "sonnet")},
		{"the project's own", `,"defaultAgentTeamId":"m","projectSettingsOverrides":{"p1":{"defaultAgentTeamId":"solo"}}`, nil, "solo", model("claude", "haiku")},
		{"none for the project", `,"defaultAgentTeamId":"m","projectSettingsOverrides":{"p1":{"defaultAgentTeamId":null}}`, nil, nil, model("codex", "gpt")},
		{"a default that is gone", `,"defaultAgentTeamId":"gone"`, nil, nil, model("codex", "gpt")},
		{"picked", ``, []string{"Add", "Team", "Solo"}, "solo", model("claude", "haiku")},
		{"none picked", `,"defaultAgentTeamId":"m"`, []string{"Add", "Team", "No team"}, nil, model("codex", "gpt")},
		{"another lead for this thread", `,"defaultAgentTeamId":"m"`, []string{"Model", "GPT-6", "Model"}, "m", model("codex", "gpt")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := openNewThread(t, withSettings(twoModels, teams+tc.settings))
			for _, label := range tc.clicks {
				h.click(label)
			}
			sent := h.launched()
			got := sent["modelSelection"].(jsonMap)
			if sent["agentTeamId"] != tc.team || got["instanceId"] != tc.model["instanceId"] || got["model"] != tc.model["model"] {
				t.Fatalf("launched team %v on %v", sent["agentTeamId"], got)
			}
			if len(h.a.teams) != 0 {
				t.Fatal("the pick would carry over to the next new thread")
			}
		})
	}
}

func TestNoTeamButtonWithoutTeams(t *testing.T) {
	for _, settings := range []string{`"agentTeams":{}`, `"defaultAutoPull":true`} {
		h := openNewThread(t, withSettings(twoModels, settings))
		h.openMenu("Add")
		for _, it := range h.drawnMenu() {
			if it == "Team" {
				t.Errorf("%s: offers teams", settings)
			}
		}
		h.closeMenu()
	}
	h := openNewThread(t, withSettings(twoModels, `"defaultAutoPull":true`))
	if _, sent := h.launched()["agentTeamId"]; sent {
		t.Fatal("a server without teams was sent one")
	}
}

func openTeamThread(t *testing.T, team any, lineage state.Lineage) *harness {
	h := newHarness(t, true, nil)
	h.b.opts.OnConfig(withSettings(twoModels, teamsNow))
	h.shell([]state.Project{project}, []state.ThreadSummary{{ID: "t1", ProjectID: "p1", Title: "Fix the bug", Lineage: lineage}}, 1)
	h.a.choose(itemID("thread", envID, "t1"))
	h.settle()
	h.thread("t1", threadSnap{extra: map[string]any{"thread": map[string]any{
		"id": "t1", "title": "Fix the bug", "runtimeMode": "full-access", "interactionMode": "default",
		"modelSelection": model("codex", "gpt"), "agentTeamId": team,
	}}})
	return h
}

func TestChoosingATeamMovesTheThreadToItsLead(t *testing.T) {
	h := openTeamThread(t, nil, state.Lineage{})
	h.plus("Team")
	h.snapshot("team-menu")
	h.click("Mixed")
	if got := strings.Join(h.commands(), " "); got != "thread.metadata.update thread.model-selection.set" {
		t.Fatalf("commands %q", got)
	}
	var sent []jsonMap
	for _, s := range h.b.sent {
		if s.tag == "dispatch" && s.payload["type"] != "thread.visit" {
			sent = append(sent, s.payload)
		}
	}
	raw, _ := json.Marshal(sent[1]["modelSelection"])
	if sent[0]["agentTeamId"] != "m" || !strings.Contains(string(raw), `"sonnet"`) {
		t.Fatalf("sent %v", sent)
	}
}

func TestLeavingATeamKeepsTheModel(t *testing.T) {
	h := openTeamThread(t, "m", state.Lineage{})
	h.plus("Team")
	h.click("No team")
	h.wantCommand(jsonMap{"type": "thread.metadata.update", "agentTeamId": nil})
	if got := h.commands(); len(got) != 1 {
		t.Fatalf("commands %v", got)
	}
}

// A worker does its task; only the thread the user talks to leads.
func TestAWorkerIsOfferedNoTeam(t *testing.T) {
	h := openTeamThread(t, nil, state.Lineage{ParentThreadID: "t0", RelationshipToParent: "subagent"})
	h.openMenu("Add")
	for _, it := range h.drawnMenu() {
		if it == "Team" {
			t.Fatal("offers a team")
		}
	}
	h.closeMenu()
}

func TestTeamButtonFitsANarrowWindow(t *testing.T) {
	h := openTeamThread(t, "m", state.Lineage{})
	h.snapshot("team-composer")
	h.resize(480, 760)
	h.settle()
	h.snapshot("team-composer-narrow")
	for _, label := range []string{"Mixed", "Permissions: Full access", "GPT-6"} {
		r, ok := h.tt.Find(label)
		if !ok || r.X+r.W > 480 {
			t.Errorf("%q at %+v of 480", label, r)
		}
	}
}
