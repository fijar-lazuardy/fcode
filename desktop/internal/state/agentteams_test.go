package state

import (
	"encoding/json"
	"reflect"
	"strconv"
	"testing"
)

func model(name string) ModelSelection { return ModelSelection{InstanceID: "claude", Model: name} }

func names(team map[string]any) []string {
	raw, _ := json.Marshal(team)
	var t AgentTeam
	_ = json.Unmarshal(raw, &t)
	var out []string
	for _, m := range t.Roles["review"].Models() {
		out = append(out, m.Model)
	}
	return out
}

// The server replaces a team whole, so an edit keeps what this client does not
// know, and one backup it cannot read does not lose the team.
func TestTeamRoleModels(t *testing.T) {
	team := object(json.RawMessage(`{"name":"T","roles":{"review":{"instructions":"Look","fromNewerServer":1,
		"modelSelection":{"instanceId":"claude","model":"haiku","later":true},
		"fallbacks":[{"instanceId":"claude"},7,{"instanceId":"claude","model":"sonnet","later":2},{"instanceId":"claude","model":"haiku"}]}}}`))
	want := func(got []string, expected ...string) {
		t.Helper()
		if !reflect.DeepEqual(got, expected) {
			t.Fatalf("models %v, want %v", got, expected)
		}
	}
	want(names(team), "haiku", "sonnet")

	SetTeamModelAt(team, "review", 2, model("opus"))
	SetTeamModelAt(team, "review", 3, model("sonnet")) // already there
	want(names(team), "haiku", "sonnet", "opus")
	MoveTeamModel(team, "review", 1, 0)
	want(names(team), "sonnet", "haiku", "opus")
	member := team["roles"].(map[string]any)["review"].(map[string]any)
	if member["modelSelection"].(map[string]any)["later"] != json.Number("2") ||
		member["fromNewerServer"] != json.Number("1") || member["instructions"] != "Look" {
		t.Fatalf("lost %v", member)
	}

	opus := model("opus") // a backup taken as first choice changes places with it
	SetTeamMember(team, "review", &opus)
	want(names(team), "opus", "haiku", "sonnet")
	RemoveTeamModel(team, "review", 0)
	RemoveTeamModel(team, "review", 1)
	want(names(team), "haiku")
	if raw, _ := json.Marshal(member["fallbacks"]); string(raw) != "[]" {
		t.Fatalf("the server keeps left-out backups; sent %s", raw)
	}
	RemoveTeamModel(team, "review", 0)
	if len(team["roles"].(map[string]any)) != 0 {
		t.Fatalf("left %v", team["roles"])
	}

	SetTeamModelAt(team, "review", 0, model("first"))
	for i := 1; i <= MaxTeamBackups+2; i++ {
		SetTeamModelAt(team, "review", TeamModelCount(team, "review"), model("m"+strconv.Itoa(i)))
	}
	if n := TeamModelCount(team, "review"); n != MaxTeamBackups+1 {
		t.Fatalf("%d models", n)
	}
}

// Each model keeps what is stored about it when two change places, and an
// option is set on the model asked for, wherever it is by then.
func TestTeamModelSwapAndOptions(t *testing.T) {
	team := object(json.RawMessage(`{"lead":{"instanceId":"claude","model":"opus","later":1},
		"roles":{"review":{"modelSelection":{"instanceId":"claude","model":"haiku","later":"h","options":[{"id":"effort","value":"low"}]},
		"fallbacks":[{"instanceId":"claude","model":"sonnet","later":"s","options":[{"id":"fastMode","value":true}]},{"instanceId":"claude","model":"opus","later":"o"}]}}}`))
	stored := func() string {
		raw, _ := json.Marshal(team["roles"].(map[string]any)["review"])
		return string(raw)
	}
	SetTeamModelAt(team, "review", 0, model("sonnet"))
	const swapped = `{"fallbacks":[{"instanceId":"claude","later":"h","model":"haiku","options":[{"id":"effort","value":"low"}]},{"instanceId":"claude","later":"o","model":"opus"}],"modelSelection":{"instanceId":"claude","later":"s","model":"sonnet","options":[{"id":"fastMode","value":true}]}}`
	if stored() != swapped {
		t.Fatalf("got %s", stored())
	}
	SetTeamModelAt(team, "review", 0, model("sonnet")) // the model it already has
	if stored() != swapped {
		t.Fatalf("got %s", stored())
	}
	if i := TeamModelIndex(team, "review", model("haiku")); i != 1 {
		t.Fatalf("haiku at %d", i)
	}
	if i := TeamModelIndex(team, "review", model("gone")); i != -1 {
		t.Fatalf("gone at %d", i)
	}
	SetTeamModelOption(team, "review", model("haiku"), "effort", "high")
	SetTeamModelOption(team, "review", model("gone"), "effort", "high")
	SetTeamModelOption(team, "lead", model("opus"), "fastMode", true)
	SetTeamModelOption(team, "lead", model("sonnet"), "fastMode", false) // no longer the lead
	raw, _ := json.Marshal(team["lead"])
	if string(raw) != `{"instanceId":"claude","later":1,"model":"opus","options":[{"id":"fastMode","value":true}]}` {
		t.Fatalf("lead %s", raw)
	}
	raw, _ = json.Marshal(team["roles"].(map[string]any)["review"].(map[string]any)["fallbacks"].([]any)[0])
	if string(raw) != `{"instanceId":"claude","later":"h","model":"haiku","options":[{"id":"effort","value":"high"}]}` {
		t.Fatalf("backup %s", raw)
	}
}
