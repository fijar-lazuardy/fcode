package app

import (
	"encoding/json"
	"testing"

	"github.com/fijar-lazuardy/fcode/desktop/internal/state"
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

// The window may be as narrow as 480, with the sidebar beside the page.
func TestEverythingStaysInsideANarrowWindow(t *testing.T) {
	t.Skip("PORT")
}

// In a narrow window the changes panel stands in for the chat, so its toggle
// has to bring the chat back, and more room has to show both.
func TestNarrowChangesPanelGivesWayAgain(t *testing.T) {
	h := repoThread(t)
	h.thread("t1", threadSnap{items: []any{map[string]any{"id": "m1", "type": "assistant_message", "text": "Hello there"}}})
	h.click("Show changes panel")
	h.resize(480, 760)
	h.settle()
	if h.tt.HasText("Hello there") || !h.tt.HasText("Working tree") {
		t.Fatalf("the panel does not take the chat's place: %q", h.tt.Texts())
	}
	h.click("Comment on thread.go") // needs the composer, which stays
	if got := h.a.draftText(envID + "/t1"); got == "" {
		t.Error("no comment was started")
	}
	h.resize(1100, 760)
	h.settle()
	if !h.tt.HasText("Hello there") || !h.tt.HasText("Working tree") {
		t.Errorf("a wide window does not show both: %q", h.tt.Texts())
	}
	h.resize(480, 760)
	h.settle()
	h.click("Hide changes panel")
	if !h.tt.HasText("Hello there") || h.tt.HasText("Working tree") {
		t.Errorf("the chat did not come back: %q", h.tt.Texts())
	}
}
