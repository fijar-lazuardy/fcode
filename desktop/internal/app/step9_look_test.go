package app

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/lokal/desktop/internal/rpc"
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

	snapPair := func(name string, width, height float32, setup func(h *harness)) {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t, false, nil)
			h.resize(width, height)
			setup(h)
			h.snapshot(name)
		})
	}
	snapPair("step9-pair", 960, 700, func(h *harness) {})
	snapPair("step9-pair-problem", 960, 700, func(h *harness) {
		h.a.pair.host.Set("box:3773")
		h.a.pair.code.Set("ABCD1234EFGH")
		h.a.pair.err = "This app and the server speak different protocol versions.\nUpdate both to the newest version, then connect again."
		h.settle()
	})
	snapPair("step9-pair-dracula", 960, 700, func(h *harness) {
		h.a.setPalette("dracula")
		h.settle()
	})
	snapPair("step9-pair-480", 480, 760, func(h *harness) {
		h.a.setTextSize(len(textSizes) - 1)
		h.settle()
		h.withinWindow(480)
	})

	snap("step9-add-project", 1000, 720, func(h *harness) {
		h.b.reply["filesystem.browse"] = func(p map[string]any) (any, error) {
			return map[string]any{"parentPath": "/home/u/code", "entries": []any{
				map[string]any{"name": "api"},
				map[string]any{"name": "lokal"},
				map[string]any{"name": "notes"},
				map[string]any{"name": "playground"},
				map[string]any{"name": "website"},
			}}, nil
		}
		h.click("Add project")
		h.a.project.path.Set("~/code/")
		h.a.browse()
		h.settle()
	})
	snap("step9-add-project-dracula", 1000, 720, func(h *harness) {
		h.a.setPalette("dracula")
		h.b.reply["filesystem.browse"] = func(p map[string]any) (any, error) {
			return map[string]any{"parentPath": "/home/u/code", "entries": []any{
				map[string]any{"name": "api"},
				map[string]any{"name": "lokal"},
				map[string]any{"name": "notes"},
				map[string]any{"name": "playground"},
				map[string]any{"name": "website"},
			}}, nil
		}
		h.click("Add project")
		h.a.project.path.Set("~/code/")
		h.a.browse()
		h.settle()
	})
	snap("step9-add-project-typing", 1000, 720, func(h *harness) {
		h.b.reply["filesystem.browse"] = func(p map[string]any) (any, error) {
			return map[string]any{"parentPath": "/home/u", "entries": []any{
				map[string]any{"name": "code"},
				map[string]any{"name": "configs"},
			}}, nil
		}
		h.click("Add project")
		h.tt.Type("co")
		h.settle()
	})
	snap("step9-add-project-existing", 1000, 720, func(h *harness) {
		h.b.reply["filesystem.browse"] = func(p map[string]any) (any, error) {
			return map[string]any{"parentPath": "/home/u/app", "entries": []any{
				map[string]any{"name": "assets"},
				map[string]any{"name": "docs"},
				map[string]any{"name": "src"},
			}}, nil
		}
		h.click("Add project")
		h.a.project.path.Set("~/app/")
		h.a.browse()
		h.settle()
	})
	snap("step9-add-project-missing", 1000, 720, func(h *harness) {
		h.b.reply["filesystem.browse"] = func(p map[string]any) (any, error) {
			return nil, &rpc.FailError{Tag: "FilesystemBrowseError", Message: "missing", Raw: json.RawMessage(`{"_tag":"FilesystemBrowseError","pathMissing":true}`)}
		}
		h.click("Add project")
		h.a.project.path.Set("~/code/my-ap/")
		h.a.browse()
		h.settle()
	})
	snap("step9-add-project-480", 480, 760, func(h *harness) {
		h.a.setTextSize(len(textSizes) - 1)
		h.b.reply["filesystem.browse"] = func(p map[string]any) (any, error) {
			return map[string]any{"parentPath": "/home/u/code", "entries": []any{
				map[string]any{"name": "lokal"},
			}}, nil
		}
		h.openSidebar()
		h.click("Add project")
		h.settle()
		h.withinWindow(480)
	})

	snapProject := func(name string, width, height float32, setup func(h *harness)) {
		t.Run(name, func(t *testing.T) {
			h := fullProjectHarness(t, ownScripts+`,"defaultModelSelection":{"instanceId":"claude","model":"opus"},"defaultRuntimeMode":"full-access"`, "", "")
			h.resize(width, height)
			setup(h)
			h.snapshot(name)
		})
	}
	snapProject("step9-project-settings", 1000, 1280, func(h *harness) {})
	snapProject("step9-project-settings-dracula", 1000, 1280, func(h *harness) {
		h.a.setPalette("dracula")
		h.settle()
	})
	snapProject("step9-project-settings-480", 480, 1280, func(h *harness) {
		h.a.setTextSize(len(textSizes) - 1)
		h.settle()
		h.withinWindow(480)
	})
	snapProject("step9-edit-script", 1000, 820, func(h *harness) {
		h.click("Edit Dev")
		h.settle()
	})
	snapProject("step9-edit-script-480", 480, 820, func(h *harness) {
		h.a.setTextSize(len(textSizes) - 1)
		h.click("Edit Dev")
		h.settle()
		h.withinWindow(480)
	})
	snapProject("step9-remove-project", 1000, 1400, func(h *harness) {
		h.click("Remove…")
		h.settle()
	})
	snapProject("step9-remove-project-480", 480, 1600, func(h *harness) {
		h.a.setTextSize(len(textSizes) - 1)
		h.click("Remove…")
		h.settle()
		h.withinWindow(480)
	})

	snapUsage := func(name string, width, height float32, setup func(h *harness)) {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t, true, nil)
			h.b.opts.OnConfig(usageConfig(
				limitsProvider("claude", "claudeAgent", "Claude", "a@b.c", claudeLimits("2026-12-22T01:00:00Z", 4)),
				limitsProvider("agy", "antigravity", "Antigravity", "", map[string]any{"checkedAt": "2026-12-22T01:00:00Z", "windows": []any{
					usageWindow("gemini-5h", "session", "Gemini · 5 hours", 4, 185*time.Minute, 300),
					usageWindow("gemini-weekly", "weekly", "Gemini · weekly", 14, 132*time.Hour, 10080),
				}}),
			))
			h.b.reply["server.getUsageSummary"] = spendingReply
			h.resize(width, height)
			setup(h)
			h.snapshot(name)
		})
	}
	snapUsage("step9-usage-limits", 1000, 760, func(h *harness) {
		h.click("Usage")
		h.settle()
	})
	snapUsage("step9-usage-limits-dracula", 1000, 760, func(h *harness) {
		h.a.setPalette("dracula")
		h.click("Usage")
		h.settle()
	})
	snapUsage("step9-usage-limits-480", 480, 1000, func(h *harness) {
		h.a.setTextSize(len(textSizes) - 1)
		h.openSidebar()
		h.click("Usage")
		h.settle()
		h.withinWindow(480)
	})
	snapUsage("step9-usage-cost", 1000, 1280, func(h *harness) {
		h.click("Usage")
		h.click("Cost")
		h.settle()
	})
	snapUsage("step9-usage-cost-dracula", 1000, 1280, func(h *harness) {
		h.a.setPalette("dracula")
		h.click("Usage")
		h.click("Cost")
		h.settle()
	})
	snapUsage("step9-usage-cost-480", 480, 1400, func(h *harness) {
		h.a.setTextSize(len(textSizes) - 1)
		h.openSidebar()
		h.click("Usage")
		h.click("Cost")
		h.settle()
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
