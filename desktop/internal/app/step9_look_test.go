package app

import (
	"encoding/json"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/lokal/desktop/internal/state"
)

// TestPageHeadersFit checks every Settings page at 480 wide and largest text
// (1.35x) so no header, control, or card content overflows horizontally.
func TestPageHeadersFit(t *testing.T) {
	for _, g := range settingsGroups {
		for _, p := range g.pages {
			t.Run(p.title, func(t *testing.T) {
				h := repoThread(t)
				h.b.opts.OnConfig(json.RawMessage(providersNow))
				h.b.reply["issueTrackers.list"] = func(map[string]any) (any, error) {
					return json.RawMessage(`{"trackers":[{"tracker":"jira","displayName":"Jira","scopeNoun":"project","connected":true,"account":"someone@example.com","credential":{"label":"API token"},"scopes":[{"key":"ENG","name":"Engineering"}]},{"tracker":"linear","displayName":"Linear","scopeNoun":"team","connected":false,"credential":{"label":"API key","helpUrl":"https://example.com"},"scopes":[]}]}`), nil
				}
				h.a.setTextSize(len(textSizes) - 1)
				h.resize(480, 760)
				h.a.openSettings()
				h.a.showSettingsPage(p.title)
				h.settle()
				if p.title == "Paired devices" {
					h.b.push(t, subscribeAuthAccessRPC, map[string]any{
						"version": 1, "revision": 1, "type": "snapshot",
						"payload": map[string]any{
							"pairingLinks":   []any{},
							"clientSessions": []any{device("s1", "laptop", true, true), device("s2", "old-phone", false, false)},
						},
					})
					h.settle()
				}
				h.withinWindow(480)
				titleBox, ok := h.tt.Find(p.title)
				if !ok {
					t.Fatalf("missing title %q", p.title)
				}
				if titleBox.X+titleBox.W > 480.5 {
					t.Errorf("title %q overflows 480px: %+v", p.title, titleBox)
				}
			})
		}
	}
}

func TestStep9Snapshots(t *testing.T) {
	snap := func(name string, width, height float32, setup func(h *harness)) {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t, true, nil)
			h.b.opts.OnConfig(json.RawMessage(providersNow))
			h.shell([]state.Project{project}, []state.ThreadSummary{{ID: "t1", ProjectID: "p1", Title: "Fix the bug"}}, 1)
			h.resize(width, height)
			setup(h)
			h.snapshot(name)
		})
	}

	snap("step9-settings-appearance", 1000, 960, func(h *harness) {
		h.openSettingsPage("Appearance")
	})
	snap("step9-settings-appearance-dracula", 1000, 960, func(h *harness) {
		h.a.setPalette("dracula")
		h.openSettingsPage("Appearance")
	})
	snap("step9-settings-devices", 1000, 720, func(h *harness) {
		h.openSettingsPage("Paired devices")
		h.b.push(t, subscribeAuthAccessRPC, map[string]any{
			"version": 1, "revision": 1, "type": "snapshot",
			"payload": map[string]any{
				"pairingLinks":   []any{},
				"clientSessions": []any{device("s1", "laptop", true, true), device("s2", "old-phone", false, false)},
			},
		})
		h.settle()
	})
	snap("step9-settings-providers", 1000, 720, func(h *harness) {
		h.openSettingsPage("Providers")
	})
	snap("step9-settings-shortcuts", 1000, 1200, func(h *harness) {
		h.openSettingsPage("Keyboard shortcuts")
		h.stale = true // local recording state changes without bumping app rev
		h.click("Command palette")
		h.settle()
	})
	snap("step9-settings-480", 480, 900, func(h *harness) {
		h.a.setTextSize(len(textSizes) - 1)
		h.openSettingsPage("Appearance")
		h.withinWindow(480)
	})

	// Sanity check that pressing Escape exits shortcut recording cleanly.
	t.Run("shortcut-record-escape", func(t *testing.T) {
		h := keysHarness(t)
		h.stale = true // local recording state changes without bumping app rev
		h.click("Command palette")
		if !h.tt.HasText("Press the new keys") {
			t.Fatalf("expected recording prompt, got %q", h.tt.Texts())
		}
		h.keys(0, ui.KeyEscape)
		if h.tt.HasText("Press the new keys") {
			t.Fatal("recording prompt stayed after Escape")
		}
	})
}
