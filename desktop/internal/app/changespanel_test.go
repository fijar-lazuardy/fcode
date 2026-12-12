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
	if !h.tt.HasText("Changes") || !h.tt.HasText("Working tree") {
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

// A chat file_change row shows its path and counts and offers "Open diff";
// the diff text itself stays out of the chat, because the panel renders it.
// A failed edit keeps its raw diff inline, because there is nothing to open.
func TestChatFileChangeRowOpensThePanel(t *testing.T) {
	h := openThread(t, threadSnap{items: []any{map[string]any{
		"id": "f1", "type": "file_change", "threadId": "t1", "status": "completed",
		"fileName": "src/main.go", "additions": 12, "deletions": 3,
		"changes": []any{
			map[string]any{"operation": "update", "path": "src/main.go"},
		},
	}}})

	if !h.tt.HasText("Edited files") {
		t.Fatalf("no file change row: %q", h.tt.Texts())
	}
	if !h.tt.HasText("Open diff") {
		t.Fatalf("no Open diff button: %q", h.tt.Texts())
	}
	if h.tt.HasText("diff --git") {
		t.Fatalf("diff text leaked into the chat: %q", h.tt.Texts())
	}

	h.click("Open diff")
	if !h.a.rightPanelOpen[h.a.gitPanelKey(h.a.env(h.a.envID))] {
		t.Fatal("Open diff did not open the panel")
	}
	cp := h.a.getGitPanel(h.a.env(h.a.envID))
	if cp.source != "thread" {
		t.Fatalf("panel source %q, want the thread diff", cp.source)
	}
	if cp.selectedFile != "src/main.go" {
		t.Fatalf("panel selected %q", cp.selectedFile)
	}
}

func TestFailedEditKeepsItsDiffInline(t *testing.T) {
	h := openThread(t, threadSnap{items: []any{map[string]any{
		"id": "f2", "type": "file_change", "threadId": "t1", "status": "failed",
		"fileName": "src/main.go", "additions": 1, "deletions": 1,
		"diffStr": "diff --git a/src/main.go b/src/main.go\n--- a/src/main.go\n+++ b/src/main.go\n@@ -1 +1 @@\n-old\n+new\n",
	}}})
	if h.tt.HasText("Open diff") {
		t.Fatalf("failed edit got an Open diff button: %q", h.tt.Texts())
	}
	if !h.tt.HasText("diff --git") {
		t.Fatalf("failed edit lost its diff: %q", h.tt.Texts())
	}
}

// A checkpoint row shows its file count and offers "Open diff", without the
// old inline turn diff.
func TestCheckpointRowOpensThePanel(t *testing.T) {
	h := openThread(t, threadSnap{items: []any{map[string]any{
		"id": "c1", "type": "checkpoint", "threadId": "t1",
		"checkpointId": "cp1", "scopeId": "sc1",
		"files": []any{
			map[string]any{"path": "src/main.go", "kind": "modified", "additions": 4, "deletions": 1},
			map[string]any{"path": "src/go.mod", "kind": "added", "additions": 1, "deletions": 0},
		},
	}}})
	if !h.tt.HasText("Checkpoint") || !h.tt.HasText("Open diff") {
		t.Fatalf("no checkpoint row: %q", h.tt.Texts())
	}
	if h.tt.HasText("diff --git") {
		t.Fatalf("diff text leaked into the chat: %q", h.tt.Texts())
	}
	h.click("Open diff")
	cp := h.a.getGitPanel(h.a.env(h.a.envID))
	if !h.a.rightPanelOpen[h.a.gitPanelKey(h.a.env(h.a.envID))] || cp.source != "thread" {
		t.Fatalf("checkpoint Open diff: open=%v source=%q", h.a.rightPanelOpen[h.a.gitPanelKey(h.a.env(h.a.envID))], cp.source)
	}
}
