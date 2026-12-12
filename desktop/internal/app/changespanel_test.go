package app

import (
	"encoding/json"
	"fmt"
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

// The tree sorts folders first, then by name, so src/ never sorts below README.md.
func TestTreeSortFoldersFirst(t *testing.T) {
	h := newHarness(t, true, nil)
	e := h.a.envs[0]
	h.b.reply["projects.listEntries"] = func(map[string]any) (any, error) {
		return json.RawMessage(`{"entries":[
			{"path":"src","kind":"directory"},
			{"path":"node_modules","kind":"directory","ignored":true},
			{"path":"README.md","kind":"file"},
			{"path":"go.mod","kind":"file"},
			{"path":"docs","kind":"directory"}
		],"truncated":false}`), nil
	}

	h.a.loadFileBrowser(e, "/repo", "")
	h.settle()
	files := h.a.getGitPanel(e).fileBrowserFiles
	if len(files) != 5 {
		t.Fatalf("got %d entries, want 5", len(files))
	}
	// folders first: docs, node_modules, src, then files: README.md, go.mod
	// (case-sensitive: uppercase 'R' sorts before lowercase 'g')
	if files[0].Name() != "docs" || files[1].Name() != "node_modules" || files[2].Name() != "src" {
		t.Fatalf("folders not sorted first: %v", []string{files[0].Name(), files[1].Name(), files[2].Name()})
	}
	if files[3].Name() != "README.md" || files[4].Name() != "go.mod" {
		t.Fatalf("files not sorted: %v", []string{files[3].Name(), files[4].Name()})
	}
}

// Opening a folder twice issues one request, and a failed load can be retried.
func TestTreeLoadsOnceAndRetries(t *testing.T) {
	h := newHarness(t, true, nil)
	e := h.a.envs[0]
	callCount := 0
	failFirst := true
	h.b.reply["projects.listEntries"] = func(map[string]any) (any, error) {
		callCount++
		if failFirst && callCount == 1 {
			return nil, fmt.Errorf("connection refused")
		}
		return json.RawMessage(`{"entries":[{"path":"lib","kind":"directory"},{"path":"main.go","kind":"file"}],"truncated":false}`), nil
	}

	// First load fails.
	h.a.loadTreeFolder(e, "/repo", "")
	h.settle()
	if callCount != 1 {
		t.Fatalf("first load: %d calls, want 1", callCount)
	}
	gp := h.a.getGitPanel(e)
	if gp.treeErr[""] == "" {
		t.Fatal("expected error on first load")
	}
	if gp.treeChildren[""] != nil {
		t.Fatal("got children on error, want nil")
	}

	// Retry succeeds.
	failFirst = false
	h.a.loadTreeFolder(e, "/repo", "")
	h.settle()
	if callCount != 2 {
		t.Fatalf("retry: %d calls, want 2", callCount)
	}
	if gp.treeErr[""] != "" {
		t.Fatalf("error after retry: %q", gp.treeErr[""])
	}
	if len(gp.treeChildren[""]) != 2 {
		t.Fatalf("got %d children after retry, want 2", len(gp.treeChildren[""]))
	}

	// Opening again does not reload (already loaded).
	h.a.loadTreeFolder(e, "/repo", "")
	h.settle()
	if callCount != 2 {
		t.Fatalf("second load: %d calls, want still 2", callCount)
	}
}

// Per-thread state: switching threads and back keeps the selected file and
// open folders.
func TestTreeStateSurvivesThreadSwitch(t *testing.T) {
	h := openThread(t, threadSnap{})
	key := h.a.gitPanelKey(h.a.env(h.a.envID))

	h.b.reply["projects.listEntries"] = func(map[string]any) (any, error) {
		return json.RawMessage(`{"entries":[
			{"path":"src","kind":"directory"},
			{"path":"README.md","kind":"file"}
		],"truncated":false}`), nil
	}
	h.b.reply["vcs.refreshStatus"] = func(map[string]any) (any, error) {
		return json.RawMessage(`{"isRepo":true,"refName":"main","hasWorkingTreeChanges":false,"workingTree":{"files":[],"insertions":0,"deletions":0}}`), nil
	}

	// Open panel on t1, select a file, switch to t2.
	h.click("Show changes panel")
	h.settle()
	if !h.a.rightPanelOpen[key] {
		t.Fatal("panel did not open")
	}

	gp := h.a.getGitPanel(h.a.env(h.a.envID))
	gp.selectedFile = "README.md"
	gp.source = "working"
	h.settle()

	// Switch to t2 (panel closes per-thread).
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

	// Switch back to t1.
	h.click("Fix the bug")
	gp = h.a.getGitPanel(h.a.env(h.a.envID))
	if gp.selectedFile != "README.md" {
		t.Fatalf("selected file lost on thread switch: %q", gp.selectedFile)
	}
	if !h.a.rightPanelOpen[key] {
		t.Fatal("panel did not reopen with its thread")
	}
}
