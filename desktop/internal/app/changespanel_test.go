package app

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/fcode/desktop/internal/state"
)

// The changes panel opens on the thread page beside the chat, and closes again
// from the header toggle, the Thread menu item and the shortcut, so the
// thread page stays usable either way.
func TestChangesPanelToggle(t *testing.T) {
	h := openThread(t, threadSnap{})
	key := h.a.gitPanelKey(h.a.env(h.a.envID))
	if h.a.rightPanelOpen[key] {
		t.Fatal("panel starts open")
	}

	h.click("Show changes panel")
	if !h.a.rightPanelOpen[key] {
		t.Fatal("header toggle did not open the panel")
	}
	if !h.tt.HasText("Changes") || !h.tt.HasText("Files") {
		t.Fatalf("panel not rendered: %q", h.tt.Texts())
	}

	h.click("Hide changes panel")
	if h.a.rightPanelOpen[key] {
		t.Fatal("header toggle did not close the panel")
	}

	h.tt.Key(ui.Cmd|ui.Shift, ui.KeyD)
	h.settle()
	if !h.a.rightPanelOpen[key] {
		t.Fatal("shortcut did not open the panel")
	}
	h.a.run(CmdToggleChangesPanel)
	if h.a.rightPanelOpen[key] {
		t.Fatal("menu command did not close the panel")
	}
}

// The panel is per thread: opening it on one thread and switching to another
// leaves the other thread's panel closed.
func TestChangesPanelIsPerThread(t *testing.T) {
	h := openThread(t, threadSnap{})
	h.click("Show changes panel")
	key := h.a.gitPanelKey(h.a.env(h.a.envID))

	h.b.push(h.t, state.SubscribeShellRPC, map[string]any{
		"kind": "snapshot",
		"snapshot": map[string]any{
			"snapshotSequence": 2,
			"projects":         []any{project, state.Project{ID: "p2", Title: "Web", WorkspaceRoot: "/home/u/web"}},
			"threads": []any{
				state.ThreadSummary{ID: "t1", ProjectID: "p1", Title: "Fix the bug"},
				state.ThreadSummary{ID: "t2", ProjectID: "p2", Title: "Add login"},
			},
		},
	})
	h.settle()
	h.click("Add login")
	if h.a.rightPanelOpen[h.a.gitPanelKey(h.a.env(h.a.envID))] {
		t.Fatal("panel open on a thread it was never opened for")
	}

	h.click("Fix the bug")
	if !h.a.rightPanelOpen[key] {
		t.Fatal("panel did not come back with its thread")
	}
}
