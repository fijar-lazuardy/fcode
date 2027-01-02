package app

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/lokal/desktop/internal/state"
)

const longModel = `{"type":"snapshot","config":{"providers":[{"instanceId":"claude","driver":"claudeAgent","displayName":"Claude","enabled":true,"status":"ready",
	"models":[{"slug":"opus","name":"Claude Opus 5.6 with a long context","isDefault":true,"capabilities":{"optionDescriptors":[
		{"id":"effort","label":"Reasoning","type":"select","options":[{"id":"high","label":"Extra high","isDefault":true}]}]}}]}],"settings":{}}}`

func repoThread(t *testing.T) *harness {
	h := openThread(t, threadSnap{model: &state.ModelSelection{InstanceID: "claude", Model: "opus"}})
	h.b.opts.OnConfig(json.RawMessage(longModel))
	h.b.reply["vcs.refreshStatus"] = func(map[string]any) (any, error) {
		return json.RawMessage(`{"isRepo":true,"refName":"feature/a-long-branch-name-for-the-settlement-work","hasWorkingTreeChanges":true,"hasUpstream":true,"aheadCount":2,"sourceControlProvider":{"kind":"github"},
			"workingTree":{"insertions":21,"deletions":12,"files":[{"path":"internal/app/thread.go","insertions":21,"deletions":12}]}}`), nil
	}
	h.b.reply["pullRequests.list"] = func(map[string]any) (any, error) {
		return map[string]any{"entries": []any{map[string]any{"projectId": "p1", "number": 7, "title": longName, "state": "open"}}}, nil
	}
	h.b.reply["issues.list"] = func(map[string]any) (any, error) {
		return map[string]any{"trackers": []any{map[string]any{"tracker": "jira", "configured": true}},
			"entries": []any{map[string]any{"projectId": "p1", "key": "K-1", "displayKey": "K-1", "title": longName}}}, nil
	}
	h.a.loadGitStatus(h.a.env(h.a.envID), "/home/u/app")
	h.settle()
	return h
}

// openTab opens a tab of the panel from the bar, or from the thread menu where
// the bar has no room for its button.
func (h *harness) openTab(name string) {
	h.t.Helper()
	if !h.a.barTight() {
		h.click(name)
		return
	}
	h.openMenu("Thread actions")
	if err := h.chooseItem(name); err != nil {
		h.t.Fatal(err)
	}
}

// The window may be as narrow as 480, with the sidebar folded away.
func TestEverythingStaysInsideANarrowWindow(t *testing.T) {
	press := func(label string) func(*harness) { return func(h *harness) { h.click(label) } }
	sidebar := func(label string) func(*harness) {
		return func(h *harness) {
			h.openSidebar()
			h.click(label)
		}
	}
	preview := func(name string, data []byte) func(*harness) {
		return func(h *harness) {
			serveFiles(h, map[string][]byte{name: data})
			h.click("Show changes panel")
			h.click("Files")
			h.click(name)
			h.settle() // a notebook's plots, decoded once their rows show
		}
	}
	for _, tc := range []struct {
		name string
		open func(*harness)
	}{
		{"thread", func(*harness) {}},
		{"changes", press("Show changes panel")},
		{"files", func(h *harness) { h.click("Show changes panel"); h.click("Files") }},
		{"file-search", func(h *harness) {
			h.b.reply["projects.searchContents"] = found(true,
				line("internal/settlement/"+longFile+".go", 1042, "\t\treturn settle(ctx, ledger, \"a long line that goes on past the row\")", 9, 15),
				line("a/very/long/folder/name/that/does/not/fit/the/panel/main.go", 7, "settle()", 0, 6))
			h.click("Show changes panel")
			h.searchContents()
			h.typeInto("Search in files", "settle")
		}},
		{"file-image", preview("chart.png", plotPNG(900, 500))},
		{"file-markdown", preview("notes.md", []byte("# Settlement\n\nRuns **nightly**, see `settle.go`.\n\n| Step | Took |\n|---|---|\n| Lock | 2 s |\n| Post | 40 s |\n\n```go\nfunc settle() error { return nil }\n```\n\n- [x] Lock\n- [ ] Post\n"))},
		{"file-table", preview("data.csv", []byte("id,customer,note,amount,currency,settled\n"+strings.Repeat("1042,Acme Trading Company,\"Paid late, twice\",120.50,EUR,yes\n7,Bo,,3\n", 40)))},
		{"file-table-broken", preview("broken.csv", []byte("id,note\n1,\"never closed\n2,b\n"))},
		{"file-notebook", preview("plot.ipynb", sampleNotebook())},
		{"file-card", preview(longFile+".pdf", []byte("%PDF"))},
		{"file-card-broken", preview("broken.png", []byte("no image"))},
		{"attachments", func(h *harness) {
			for i := range 6 {
				h.a.attachments[envID+"/t1"] = append(h.a.attachments[envID+"/t1"], attachment{id: i + 1, name: fmt.Sprint(i, "-", longFile)})
			}
			h.settle()
		}},
		{"model", press("Model")},
		{"branch", press("Switch branch")},
		{"ring", press("Context window: not reported yet")},
		{"more", press("Thread actions")},
		{"prs", func(h *harness) { h.openTab("Pull requests") }},
		{"issues", func(h *harness) { h.openTab("Issues") }},
		{"pr", func(h *harness) {
			h.openTab("Pull requests")
			pp := h.a.getPRPanel(h.a.env(h.a.envID), "p1")
			pp.selected = &prListEntry{ProjectID: "p1", Number: 1}
			pp.detail = &prDetail{Number: 1, Title: longName, State: "open", HeadBranch: longFile, BaseBranch: "main", Body: longName,
				Checks: []prCheck{{Name: longFile, Status: "success", Required: true, URL: ptr("https://example.com")}}}
			h.settle()
		}},
		{"new-thread", func(h *harness) {
			h.openSidebar()
			h.click("New thread")
			// Narrow, the two choices are a dropdown.
			if _, ok := h.tt.Find("Run in: Project folder"); ok {
				h.choose("Run in: Project folder", "New worktree")
			} else {
				h.click("New worktree")
			}
		}},
		{"palette", sidebar("Search")},
		{"find", func(h *harness) {
			h.thread("t1", threadSnap{model: &state.ModelSelection{InstanceID: "claude", Model: "opus"}, items: []any{
				map[string]any{"id": "u1", "type": "user_message", "text": "Why does the settlement fail?"},
				map[string]any{"id": "m1", "type": "assistant_message", "text": "The **settle**ment job reads `settlement.go` first.\n\n- Settlement runs at night\n- It locks the ledger"},
			}})
			h.find("settlement")
			h.tt.Key(0, ui.KeyEnter)
			h.settle()
		}},
		{"find-nothing", func(h *harness) { h.find("nowhere") }},
		{"usage", sidebar("Usage")},
		{"remove-server", func(h *harness) { h.openSettingsPage("Servers"); h.click("Remove…") }},
		{"settings-appearance", func(h *harness) { h.openSettings() }},
		{"settings-notifications", func(h *harness) { h.openSettingsPage("Notifications"); h.click("Notify: Turn failed") }},
		{"settings-new-threads", func(h *harness) {
			h.b.opts.OnConfig(json.RawMessage(strings.Replace(longModel, `"settings":{}`, `"settings":{"defaultModelSelection":{"instanceId":"claude","model":"opus"}}`, 1)))
			h.openSettingsPage("New threads")
		}},
		{"settings-new-threads-model", func(h *harness) { h.openSettingsPage("New threads"); h.click("Default model: Automatic") }},
		{"settings-new-threads-permissions", func(h *harness) {
			h.b.opts.OnConfig(modeConfig(`"defaultRuntimeMode":"auto-accept-edits","defaultModelSelection":{"instanceId":"gone","model":"`+longFile+`"}`, acme))
			h.openSettingsPage("New threads")
			h.click("Default permissions: Edit files")
		}},
		{"settings-keybindings", func(h *harness) { h.openSettingsPage("Keyboard shortcuts") }},
		{"settings-issues", func(h *harness) {
			h.b.reply["issueTrackers.list"] = func(map[string]any) (any, error) {
				return json.RawMessage(`{"trackers":[{"tracker":"jira","displayName":"Jira","scopeNoun":"project","connected":true,"account":"someone@example.com","credential":{"label":"API token"},"scopes":[]},
					{"tracker":"linear","displayName":"Linear","scopeNoun":"team","connected":false,"credential":{"label":"API key","helpUrl":"https://x"},"scopes":[]}]}`), nil
			}
			h.openSettingsPage("Source control and issues")
		}},
		{"settings-servers", func(h *harness) { h.openSettingsPage("Servers") }},
		{"settings-devices", func(h *harness) {
			h.openSettingsPage("Paired devices")
			h.b.push(h.t, subscribeAuthAccessRPC, map[string]any{"version": 1, "revision": 1, "type": "snapshot", "payload": map[string]any{
				"pairingLinks": []any{}, "clientSessions": []any{device("s1", "This laptop", true, true), device("s2", longFile, false, false)},
			}})
			h.settle()
		}},
	} {
		for _, width := range []float32{1100, 480} {
			t.Run(tc.name, func(t *testing.T) {
				h := repoThread(t)
				h.resize(width, 760)
				tc.open(h)
				name := "narrow-" + tc.name
				if width == 1100 {
					name = "wide-" + tc.name
				}
				h.snapshot(name)
				h.withinWindow(width)
				if box, ok := h.tt.Find("Message"); ok {
					h.inOrder(box.X+box.W+4, "Add", "Model", "Send")
				}
			})
		}
	}
}

// In a narrow window the changes panel stands in for the chat, so its toggle
// has to bring the chat back, and more room has to show both.
func TestNarrowChangesPanelGivesWayAgain(t *testing.T) {
	h := repoThread(t)
	h.thread("t1", threadSnap{items: []any{map[string]any{"id": "m1", "type": "assistant_message", "text": "Hello there"}}})
	h.click("Show changes panel")
	h.resize(480, 760)
	if h.tt.HasText("Hello there") || !h.tt.HasText("Working tree") {
		t.Fatalf("the panel does not take the chat's place: %q", h.tt.Texts())
	}
	h.click("Comment on thread.go") // needs the composer, which stays
	if got := h.a.draftText(envID + "/t1"); got == "" {
		t.Error("no comment was started")
	}
	h.resize(1100, 760)
	if !h.tt.HasText("Hello there") || !h.tt.HasText("Working tree") {
		t.Errorf("a wide window does not show both: %q", h.tt.Texts())
	}
	h.resize(480, 760)
	h.click("Hide changes panel")
	if !h.tt.HasText("Hello there") || h.tt.HasText("Working tree") {
		t.Errorf("the chat did not come back: %q", h.tt.Texts())
	}
}
