package state

import (
	"encoding/json"
	"testing"
)

// A new thread has to start on the model its project was set to, wherever the
// server keeps that choice, and never on one that was switched off or hidden.
func TestNewThreadModelFollowsTheProject(t *testing.T) {
	const own = `"defaultModelSelection":{"instanceId":"codex","model":"gpt"}`
	project := func(fields string) string { return `"projectSettingsOverrides":{"p1":{` + fields + `}}` }
	legacy := &ModelSelection{InstanceID: "codex", Model: "old"}
	for _, tc := range []struct {
		name, settings string
		legacy         *ModelSelection
		want           string
	}{
		{"server default", project(``), nil, "opus"},
		{"project setting", project(own), nil, "gpt"},
		{"another project's setting", `"projectSettingsOverrides":{"p2":{` + own + `}}`, nil, "opus"},
		{"older server keeps it on the project", project(``), legacy, "old"},
		{"setting over the project field", project(own), legacy, "gpt"},
		{"stale project field", `"projectSettingsFolded":true,` + project(``), legacy, "opus"},
		{"project wants no default", project(`"defaultModelSelection":null`), legacy, "haiku"},
		{"provider off for the project", project(own + `,"providerInstances":{"codex":{"enabled":false}}`), nil, "opus"},
		{"provider off", project(`"defaultModelSelection":{"instanceId":"off","model":"x"}`), nil, "opus"},
		{"provider on for the project only", project(`"defaultModelSelection":{"instanceId":"off","model":"x"},"providerInstances":{"off":{"enabled":true}}`), nil, "x"},
		{"hidden model", `"providerModelPreferences":{"codex":{"hiddenModels":["gpt"]}},` + project(own), nil, "opus"},
		{"custom models cannot be hidden", `"providerModelPreferences":{"codex":{"hiddenModels":["mine"]}},` + project(`"defaultModelSelection":{"instanceId":"codex","model":"mine"}`), nil, "mine"},
	} {
		var c Config
		if err := c.Apply(json.RawMessage(`{"type":"snapshot","config":{"providers":[
			{"instanceId":"claude","enabled":true,"status":"ready","models":[{"slug":"haiku","isDefault":true},{"slug":"opus"}]},
			{"instanceId":"codex","enabled":true,"status":"ready","models":[{"slug":"gpt"},{"slug":"old"},{"slug":"mine","isCustom":true}]},
			{"instanceId":"off","enabled":false,"status":"disabled","models":[{"slug":"x"}]}],
			"settings":{"defaultModelSelection":{"instanceId":"claude","model":"opus"},` + tc.settings + `}}}`)); err != nil {
			t.Fatal(err)
		}
		if got, ok := c.NewThreadModel(Project{ID: "p1", DefaultModelSelection: tc.legacy}); !ok || got.Model != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got.Model, tc.want)
		}
	}
}

// The server runs a provider that is on for one project and reports it as
// enabled to all, so only the settings say where it may be used.
func TestProvidersAreSwitchedPerProject(t *testing.T) {
	var c Config
	if err := c.Apply(json.RawMessage(`{"type":"snapshot","config":{"providers":[
		{"instanceId":"claude","enabled":true,"status":"ready","models":[{"slug":"opus"}]},
		{"instanceId":"codex","enabled":true,"status":"ready","models":[{"slug":"gpt"}]},
		{"instanceId":"pi","enabled":true,"status":"ready","models":[{"slug":"pi"}]}],
		"settings":{"defaultModelSelection":{"instanceId":"claude","model":"opus"},
			"providerInstances":{"codex":{"enabled":false},"pi":{"config":{"enabled":false}}},
			"projectSettingsOverrides":{"p1":{"providerInstances":{"claude":{"enabled":false},"codex":{"enabled":true}}}}}}}`)); err != nil {
		t.Fatal(err)
	}
	for project, want := range map[string]string{"": "claude ", "p1": "codex ", "p2": "claude "} {
		got := ""
		for _, p := range c.ProvidersFor(project) {
			if p.Enabled {
				got += p.InstanceID + " "
			}
		}
		if got != want {
			t.Errorf("project %q can use %q, want %q", project, got, want)
		}
	}
	if m, _ := c.NewThreadModel(Project{ID: "p1"}); m.Model != "gpt" {
		t.Errorf("a new thread starts on %q, which the project switched off", m.Model)
	}
}
