package app

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/fcode/desktop/internal/rpc"
	"github.com/fijar-lazuardy/fcode/desktop/internal/session"
	"github.com/fijar-lazuardy/fcode/desktop/internal/state"
)

const lowSonnet = `"defaultModelSelection":{"instanceId":"claude","model":"sonnet","options":[{"id":"effort","value":"low"}]}`

func openThreadDefaults(t *testing.T, config json.RawMessage) *harness {
	h := newHarness(t, true, nil)
	h.b.opts.OnConfig(config)
	h.shell([]state.Project{project}, nil, 1)
	h.openSettingsPage("New threads")
	return h
}

func withSettings(config, settings string) json.RawMessage {
	return json.RawMessage(strings.Replace(config, `"settings":{}`, `"settings":{`+settings+`}`, 1))
}

func (h *harness) settingsUpdated(settings string) {
	h.b.opts.OnConfig(json.RawMessage(`{"type":"settingsUpdated","payload":{"settings":{` + settings + `}}}`))
	h.settle()
}

// patches are the settings changes sent, oldest first.
func (h *harness) patches() []any {
	var out []any
	for _, s := range h.b.sent {
		if s.tag == "server.updateSettings" {
			out = append(out, s.payload["patch"])
		}
	}
	return out
}

func (h *harness) wantPatches(want ...any) {
	h.t.Helper()
	if got := h.patches(); !reflect.DeepEqual(got, want) {
		h.t.Fatalf("sent %v\nwant %v", got, want)
	}
}

func (h *harness) wantControl(name string) {
	h.t.Helper()
	if info, ok := h.tt.AccessNamed(name); !ok || info.Disabled {
		h.t.Fatalf("no usable %q; texts %q", name, h.tt.Texts())
	}
}

// Other settings must not go along: they could undo another client's change.
func TestDefaultsAreSentAloneAndShownOnceTheServerHasThem(t *testing.T) {
	h := openThreadDefaults(t, json.RawMessage(twoModels))
	h.click("Default model: Automatic")
	h.click("GPT-6")
	model := map[string]any{"defaultModelSelection": map[string]any{"instanceId": "codex", "model": "gpt"}}
	h.wantPatches(model)
	h.wantControl("Default model: Automatic")
	h.settingsUpdated(`"defaultModelSelection":{"instanceId":"codex","model":"gpt"}`)
	h.wantControl("Default model: GPT-6")

	h.click("Default permissions: Full access")
	h.click("Supervised")
	mode := map[string]any{"defaultRuntimeMode": "approval-required"}
	h.wantPatches(model, mode)
	h.wantControl("Default permissions: Full access")
	h.settingsUpdated(`"defaultModelSelection":{"instanceId":"codex","model":"gpt"},"defaultRuntimeMode":"approval-required"`)
	h.wantControl("Default permissions: Supervised")

	h.click("Default model: GPT-6")
	h.click("Automatic")
	h.wantPatches(model, mode, map[string]any{"defaultModelSelection": nil})
}

func TestNewThreadStartsWithTheDefaultsJustSet(t *testing.T) {
	h := openThreadDefaults(t, json.RawMessage(twoModels))
	h.settingsUpdated(lowSonnet + `,"defaultRuntimeMode":"auto"`)
	h.wantControl("Default model: Sonnet")
	h.click("Back")
	h.click("New thread")
	if got := h.launchModes(); got[0] != "auto" {
		t.Fatalf("launched %v", got)
	}
	sel, _ := h.b.last("orchestration.launchThread")["modelSelection"].(map[string]any)
	if sel["model"] != "sonnet" || !reflect.DeepEqual(sel["options"], []any{map[string]any{"id": "effort", "value": "low"}}) {
		t.Fatalf("launched with %v", sel)
	}
}

func TestFailedDefaultKeepsTheOldValueAndSaysWhy(t *testing.T) {
	h := openThreadDefaults(t, json.RawMessage(twoModels))
	h.b.reply["server.updateSettings"] = func(map[string]any) (any, error) {
		return nil, &rpc.FailError{Tag: "ServerSettingsError", Message: "defaultRuntimeMode is managed by Acme and cannot be changed."}
	}
	h.click("Default permissions: Full access")
	h.click("Supervised")
	const failed = "Default permissions for box not changed: defaultRuntimeMode is managed by Acme and cannot be changed."
	if !h.tt.HasText(failed) {
		t.Fatalf("texts %q", h.tt.Texts())
	}
	h.wantControl("Default permissions: Full access")
	h.b.reply["server.updateSettings"] = nil
	h.click("Default permissions: Full access")
	h.click("Supervised")
	if len(h.patches()) != 2 || h.tt.HasText(failed) {
		t.Fatalf("sent %v, texts %q", h.patches(), h.tt.Texts())
	}
}

// Requests are handled on their own, so a second pick sent alongside the first
// could be overtaken by it. Leaving the page must not open that way either.
func TestASettingWaitsForItsLastPick(t *testing.T) {
	h := openThreadDefaults(t, json.RawMessage(twoModels))
	h.press("Default permissions: Full access")
	h.press("Supervised")
	h.press("Back")
	h.press("Settings")
	h.press("New threads")
	if info, ok := h.tt.AccessNamed("Default permissions: Full access"); !ok || !info.Disabled {
		t.Fatalf("a second pick is possible: %+v", info)
	}
	h.press("Default model: Automatic") // a setting of its own
	h.press("GPT-6")
	if len(h.patches()) != 2 {
		t.Fatalf("sent %v", h.patches())
	}
	h.settle()
	h.wantControl("Default permissions: Full access")
}

func TestPickingTheSameModelKeepsItsReasoning(t *testing.T) {
	h := openThreadDefaults(t, withSettings(twoModels, lowSonnet))
	if !h.tt.HasText("Claude · Reasoning: Low") {
		t.Fatalf("texts %q", h.tt.Texts())
	}
	h.click("Default model: Sonnet")
	h.click("Claude Sonnet")
	h.wantPatches()
	h.click("Default model: Sonnet")
	h.click("Claude Haiku")
	h.wantPatches(map[string]any{"defaultModelSelection": map[string]any{"instanceId": "claude", "model": "haiku"}})
}

func TestDefaultModelSearch(t *testing.T) {
	h := openThreadDefaults(t, json.RawMessage(twoModels))
	h.click("Default model: Automatic")
	h.tt.Type("gpt")
	h.settle()
	if !h.tt.HasText("GPT-6") || h.tt.HasText("Claude Haiku") {
		t.Fatalf("texts %q", h.tt.Texts())
	}
	h.tt.Key(0, ui.KeyEscape)
	h.settle()
	h.click("Default model: Automatic")
	if !h.tt.HasText("Claude Haiku") {
		t.Fatalf("the last search is still on: %q", h.tt.Texts())
	}
}

// The server lowers a default above the ceiling without an error, so a pick
// of one would seem to do nothing.
func TestPolicyCapsTheDefaultPermissions(t *testing.T) {
	h := openThreadDefaults(t, modeConfig(`"defaultRuntimeMode":"approval-required"`, acme))
	h.click("Default permissions: Supervised")
	if !h.tt.HasText("Acme limits threads to Auto-accept edits.") {
		t.Fatalf("texts %q", h.tt.Texts())
	}
	_ = h.tt.Click("Full access")
	h.settle()
	h.wantPatches()
	h.click("Auto-accept edits")
	h.wantPatches(map[string]any{"defaultRuntimeMode": "auto-accept-edits"})
}

func TestUnavailableDefaultModelIsStillShown(t *testing.T) {
	for name, tc := range map[string]struct{ config, shown string }{
		"model gone":    {strings.Replace(twoModels, `"slug":"sonnet"`, `"slug":"sonnet-2"`, 1), "sonnet"},
		"provider gone": {strings.Replace(twoModels, `"instanceId":"claude"`, `"instanceId":"other"`, 1), "sonnet"},
		"provider off":  {strings.Replace(twoModels, `"enabled":true`, `"enabled":false`, 1), "Sonnet"},
	} {
		t.Run(name, func(t *testing.T) {
			h := openThreadDefaults(t, withSettings(tc.config, lowSonnet))
			h.wantControl("Default model: " + tc.shown)
			if !h.tt.HasText("Unavailable now") {
				t.Fatalf("texts %q", h.tt.Texts())
			}
		})
	}
}

func TestDefaultsOfADisconnectedServerAreNotOffered(t *testing.T) {
	h := openThreadDefaults(t, json.RawMessage(twoModels))
	h.b.opts.OnState(session.State{Kind: session.Offline})
	h.settle()
	h.snapshot("settings-new-threads-offline")
	if _, ok := h.tt.AccessNamed("Default model: Automatic"); ok || !h.tt.HasText("Offline · These settings are on the server.") {
		t.Fatalf("texts %q", h.tt.Texts())
	}
}

func TestPaletteOpensThreadDefaults(t *testing.T) {
	h := newHarness(t, true, nil)
	h.b.opts.OnConfig(json.RawMessage(twoModels))
	h.shell([]state.Project{project}, nil, 1)
	h.click("Search")
	h.tt.Type("Settings: New threads")
	h.settle()
	h.tt.Key(0, ui.KeyEnter)
	h.settle()
	h.wantControl("Default model: Automatic")
}
