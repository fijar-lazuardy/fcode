package state

import (
	"encoding/json"
	"testing"
)

func TestModelOptions(t *testing.T) {
	var m Model
	if err := json.Unmarshal([]byte(`{"slug":"opus","name":"Claude Opus 5.5","capabilities":{"optionDescriptors":[
		{"id":"thinking","label":"Thinking","type":"boolean"},
		{"id":"effort","label":"Reasoning","type":"select","options":[{"id":"low","label":"Low"},{"id":"medium","label":"Medium","isDefault":true},{"id":"high","label":"High"}]},
		{"id":"fastMode","label":"Fast","type":"boolean","currentValue":false}]}}`), &m); err != nil {
		t.Fatal(err)
	}
	if m.DisplayName() != "Opus 5.5" {
		t.Fatalf("name %q", m.DisplayName())
	}
	if d := m.Reasoning(); d == nil || d.ID != "effort" {
		t.Fatalf("reasoning %+v", d)
	}
	s := ModelSelection{InstanceID: "claude", Model: "opus"}
	if s.Effort(m) != "medium" || s.Fast(m) {
		t.Fatalf("defaults: effort %q fast %v", s.Effort(m), s.Fast(m))
	}
	s = s.WithOption("effort", "high").WithOption("fastMode", true).WithOption("effort", "low")
	if s.Effort(m) != "low" || !s.Fast(m) || string(s.Options) != `[{"id":"fastMode","value":true},{"id":"effort","value":"low"}]` {
		t.Fatalf("set: %s", s.Options)
	}
	legacy := ModelSelection{Options: json.RawMessage(`{"effort":"high","fastMode":true,"bad":3}`)}
	if legacy.Effort(m) != "high" || !legacy.Fast(m) || len(legacy.Selections()) != 2 {
		t.Fatalf("legacy: %+v", legacy.Selections())
	}
}
