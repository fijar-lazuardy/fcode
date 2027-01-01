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

	opus := model("opus") // a backup taken as first choice moves there
	SetTeamMember(team, "review", &opus)
	want(names(team), "opus", "haiku")
	RemoveTeamModel(team, "review", 0)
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
