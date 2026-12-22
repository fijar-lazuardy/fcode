package app

import (
	"encoding/json"
	"fmt"
	"strings"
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

// Opening a file in the Files view shows it highlighted in its language,
// with the file's rows visible: the tree keeps a per-extension icon, and
// the viewer is the read-only code editor rather than plain text lines.
func TestFileViewerUsesTheCodeEditor(t *testing.T) {
	h := openThread(t, threadSnap{})
	e := h.a.envs[0]
	h.b.reply["projects.listEntries"] = func(map[string]any) (any, error) {
		return json.RawMessage(`{"entries":[{"path":"src","kind":"directory"},{"path":"main.go","kind":"file"}],"truncated":false}`), nil
	}
	h.b.reply["projects.readFile"] = func(map[string]any) (any, error) {
		return json.RawMessage(`{"contents":"package main\n\nfunc main() {}","truncated":false}`), nil
	}
	gp := h.a.getGitPanel(e)
	a := h.a
	if a.fileEditorState(gp) == nil {
		t.Fatal("no editor state")
	}
	h.a.loadTreeFolder(e, "/repo", "")
	h.settle()
	a.loadFileViewer(e, "/repo", "src/main.go")
	h.settle()
	if gp.fileView.Path != "src/main.go" {
		t.Fatalf("file view path %q", gp.fileView.Path)
	}
	st := a.fileEditorState(gp)
	if st.Buffer == nil || st.Buffer.String() == "" {
		t.Fatal("editor buffer not loaded")
	}
	if st.Buffer.Language() == nil {
		t.Fatal("no language detected for main.go")
	}
}

// A selected file's diff renders through the diff viewer and keeps the
// file's raw section for SetPatch.
func TestSelectedDiffCarriesRawSection(t *testing.T) {
	diff := "diff --git a/src/main.go b/src/main.go\n--- a/src/main.go\n+++ b/src/main.go\n@@ -1,2 +1,3 @@\n package main\n-old\n+new\n+more\n"
	files := parseUnifiedDiff(diff)
	if len(files) != 1 || files[0].RawDiff() == "" {
		t.Fatalf("raw section lost: %+v", files)
	}
	if !strings.Contains(files[0].RawDiff(), "diff --git") {
		t.Fatalf("raw section %q", files[0].RawDiff())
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

	h.a.loadTreeFolder(e, "/repo", "")
	h.settle()
	files := h.a.getGitPanel(e).treeChildren[""]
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
	h.b.reply["projects.readFile"] = func(map[string]any) (any, error) {
		return json.RawMessage(`{"contents":"package main\n\nfunc main() { println(\"hi\") }","truncated":false}`), nil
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

// Opening the changes panel must not push the composer off the bottom of
// the window: the panel owns the chat's height, the composer stays below it.
func TestComposerStaysVisibleWithPanelOpen(t *testing.T) {
	h := openThread(t, threadSnap{items: []any{map[string]any{
		"id": "m1", "type": "assistant_message", "threadId": "t1", "status": "completed",
		"text": "hello from the assistant",
	}}})
	const winH = 760.0
	// A short window, as on a small laptop: the panel must still leave the
	// composer on screen.
	h.tt.SetSize(900, int(winH))
	h.settle()

	beforeInfo, ok := h.tt.Access("Message")
	if !ok {
		t.Fatalf("composer not found; texts %q", h.tt.Texts())
	}
	before := beforeInfo.Bounds
	if before.Y+before.H > winH {
		t.Fatalf("composer already off-screen without panel: %+v", before)
	}

	h.click("Show changes panel")
	h.settle()
	afterInfo, ok := h.tt.Access("Message")
	if !ok {
		t.Fatalf("composer gone with panel open; texts %q", h.tt.Texts())
	}
	after := afterInfo.Bounds
	if after.Y < 0 || after.Y+after.H > winH {
		t.Fatalf("composer pushed off-screen by panel: before %+v after %+v", before, after)
	}
	h.snapshot("panel-open-composer")
}

// The full-thread diff must end at the newest completed run's ordinal: the
// server rejects any toTurnCount past its last checkpointed turn, so the old
// hard-coded 999999 always failed and the panel showed "No changes".
func TestThreadDiffUsesNewestCompletedRunOrdinal(t *testing.T) {
	h := openThread(t, threadSnap{runs: []state.Run{
		{ID: "r1", Ordinal: 1, Status: "completed"},
		{ID: "r2", Ordinal: 3, Status: "completed"},
		{ID: "r3", Ordinal: 4, Status: "running"},
	}})
	h.b.reply["orchestration.getFullThreadDiff"] = func(map[string]any) (any, error) {
		return map[string]any{
			"threadId": "t1", "fromTurnCount": 0, "toTurnCount": 3,
			"diff": "diff --git a/src/main.go b/src/main.go\n--- a/src/main.go\n+++ b/src/main.go\n@@ -1 +1 @@\n-old\n+new\n",
		}, nil
	}
	gp := h.a.getGitPanel(h.a.env(h.a.envID))
	gp.source, gp.sourceIdx = "thread", 1
	h.a.loadThreadDiff(h.a.env(h.a.envID), "t1")
	h.settle()
	p := h.b.last("orchestration.getFullThreadDiff")
	if p == nil {
		t.Fatal("getFullThreadDiff never called")
	}
	if got := p["toTurnCount"]; got != float64(3) {
		t.Fatalf("toTurnCount = %v, want 3 (newest completed run)", got)
	}
	if len(gp.threadDiffFiles) != 1 || gp.threadDiffFiles[0].Path != "src/main.go" {
		t.Fatalf("thread diff files = %+v", gp.threadDiffFiles)
	}
	if gp.turnDiffErr != "" {
		t.Fatalf("turn diff error %q", gp.turnDiffErr)
	}
}

// With no completed run there is no checkpointed turn to end at: the loader
// must not call the RPC at all, and the empty state must say so.
func TestThreadDiffWithoutCompletedRunSkipsRPC(t *testing.T) {
	h := openThread(t, threadSnap{runs: []state.Run{{ID: "r1", Ordinal: 1, Status: "running"}}})
	gp := h.a.getGitPanel(h.a.env(h.a.envID))
	gp.source, gp.sourceIdx = "thread", 1
	h.a.loadThreadDiff(h.a.env(h.a.envID), "t1")
	h.settle()
	if h.b.last("orchestration.getFullThreadDiff") != nil {
		t.Fatal("getFullThreadDiff called with no completed run")
	}
	if msg := gp.changesEmptyMessage(); !strings.Contains(msg, "No changes from this thread") {
		t.Fatalf("empty message %q", msg)
	}
}

// Branch source compares committed changes against the chosen base branch:
// the picker loads local branches defaulting to the repository default, and
// the preview goes out as sourceKind branch-range with that baseRef.
func TestBranchCompareUsesChosenBaseRef(t *testing.T) {
	h := openThread(t, threadSnap{})
	h.b.reply["vcs.listRefs"] = refs("main", "feature", "develop")
	h.b.reply["review.getDiffPreview"] = func(map[string]any) (any, error) {
		return map[string]any{"cwd": "/home/u/app", "generatedAt": "2026-12-13T00:00:00Z", "sources": []any{
			map[string]any{
				"id": "branch-range", "kind": "branch-range", "title": "Changes vs develop",
				"baseRef": "develop", "headRef": "feature",
				"diff":     "diff --git a/src/main.go b/src/main.go\n--- a/src/main.go\n+++ b/src/main.go\n@@ -1 +1 @@\n-old\n+new\n",
				"diffHash": "x", "truncated": false,
				"files": []any{map[string]any{"path": "src/main.go", "previousPath": nil, "additions": 1, "deletions": 1}},
			},
		}}, nil
	}
	gp := h.a.getGitPanel(h.a.env(h.a.envID))
	gp.source, gp.sourceIdx = "branch", 2
	env := h.a.env(h.a.envID)
	h.a.loadBranchRefs(env, "/home/u/app")
	h.settle()
	if gp.baseRef != "main" {
		t.Fatalf("baseRef = %q, want repository default main", gp.baseRef)
	}
	if len(gp.branchRefs) != 3 {
		t.Fatalf("branchRefs = %v", gp.branchRefs)
	}
	// Pick develop, as the Select would.
	gp.baseRef = "develop"
	h.a.loadBranchDiff(env, "/home/u/app")
	h.settle()
	p := h.b.last("review.getDiffPreview")
	if p == nil || p["sourceKind"] != "branch-range" || p["baseRef"] != "develop" {
		t.Fatalf("diff preview payload %v", p)
	}
	if len(gp.branchDiffFiles) != 1 || gp.branchDiffFiles[0].Path != "src/main.go" {
		t.Fatalf("branch diff files = %+v", gp.branchDiffFiles)
	}
	if gp.selectedDiff() != nil {
		t.Fatal("selectedDiff without a selection")
	}
	gp.selectedFile = "src/main.go"
	fd := gp.selectedDiff()
	if fd == nil || fd.Path() != "src/main.go" || fd.RawDiff() == "" {
		t.Fatalf("branch selected diff %+v", fd)
	}
}

// Each empty scope names its comparison instead of the shared bare
// "No changes": working tree vs HEAD, this thread's checkpoints, branch vs
// its merge-base. Errors surface here too, not as a silent empty list.
func TestChangesEmptyMessageNamesTheComparison(t *testing.T) {
	working := &gitPanel{source: "working"}
	if msg := working.changesEmptyMessage(); !strings.Contains(msg, "HEAD") {
		t.Fatalf("working message %q", msg)
	}
	thread := &gitPanel{source: "thread", turnDiffErr: "turn range unavailable"}
	if msg := thread.changesEmptyMessage(); msg != "turn range unavailable" {
		t.Fatalf("thread error message %q", msg)
	}
	branch := &gitPanel{source: "branch", baseRef: "develop"}
	if msg := branch.changesEmptyMessage(); !strings.Contains(msg, "develop") || !strings.Contains(msg, "merge-base") {
		t.Fatalf("branch message %q", msg)
	}
}

// Dragging the divider left must widen the panel (and right must narrow it),
// and the composer must follow the chat pane: it lives inside it, so its
// bounds move with the divider instead of staying put over the full width.
func TestPanelResizeMovesComposerAndDragsNaturally(t *testing.T) {
	h := openThread(t, threadSnap{})
	const winW, winH = 1200.0, 760.0
	h.tt.SetSize(int(winW), int(winH))
	h.settle()
	h.click("Show changes panel")
	h.settle()

	findDivider := func() (x float32) {
		// The sidebar split's divider is the leftmost one; the panel's is
		// the rightmost divider in the window.
		best := float32(-1)
		for _, info := range h.tt.AccessAll() {
			if info.Name == "Divider" && info.Bounds.X > best {
				best = info.Bounds.X
			}
		}
		if best < 0 {
			t.Fatalf("no divider found; access %v", h.tt.AccessAll())
		}
		return best
	}
	msgBounds := func() (b ui.Rect) {
		info, ok := h.tt.Access("Message")
		if !ok {
			t.Fatalf("composer not found; texts %q", h.tt.Texts())
		}
		return info.Bounds
	}

	before := findDivider()
	beforeMsg := msgBounds()
	w0 := h.a.rightPanelW

	// Drag the divider 120 DIPs left: the panel (on the right) widens.
	h.tt.Press(before, winH/2)
	h.tt.Move(before-120, winH/2)
	h.settle()
	h.tt.Release(before-120, winH/2)
	h.settle()

	afterLeft := findDivider()
	if afterLeft >= before-60 {
		t.Fatalf("drag left did not move divider left: before %v after %v", before, afterLeft)
	}
	if h.a.rightPanelW <= w0+60 {
		t.Fatalf("drag left did not widen panel: width %v -> %v", w0, h.a.rightPanelW)
	}
	msgAfterLeft := msgBounds()
	// The composer is centered in the pane at up to 780 wide: narrowing the
	// pane either keeps its left edge and shrinks its width, or moves it
	// left. Either way its right edge must follow the divider.
	if msgAfterLeft.X+msgAfterLeft.W >= beforeMsg.X+beforeMsg.W {
		t.Fatalf("composer did not follow chat pane on drag left: before %+v after %+v", beforeMsg, msgAfterLeft)
	}
	if msgAfterLeft.X+msgAfterLeft.W > afterLeft+1 {
		t.Fatalf("composer spills past divider after drag left: msg %+v divider %v", msgAfterLeft, afterLeft)
	}

	// Drag back right past the start: the panel narrows again.
	h.tt.Press(afterLeft, winH/2)
	h.tt.Move(afterLeft+240, winH/2)
	h.settle()
	h.tt.Release(afterLeft+240, winH/2)
	h.settle()
	afterRight := findDivider()
	if afterRight <= before {
		t.Fatalf("drag right did not move divider right past start: before %v after %v", before, afterRight)
	}
	if h.a.rightPanelW >= w0 {
		t.Fatalf("drag right did not narrow panel below start: width %v -> %v", w0, h.a.rightPanelW)
	}
	h.snapshot("panel-resized")
}

// The panel's width is measured against the room beside the sidebar: it opens
// at its default, follows the pointer, resets, and keeps the chat usable
// whatever the window's shape or the width it remembers.
func TestPanelWidthIsMeasuredInTheThreadPane(t *testing.T) {
	h := openThread(t, threadSnap{})
	h.click("Show changes panel")
	win := func(w, height int) {
		h.tt.SetSize(w, height)
		h.settle()
	}
	divider := func() (x float32) {
		for _, info := range h.tt.AccessAll() {
			if info.Name == "Divider" {
				x = max(x, info.Bounds.X)
			}
		}
		return x
	}
	check := func(what string, winW, want float32) {
		t.Helper()
		if got := winW - divider() - 1; got < want-1 || got > want+1 {
			t.Errorf("%s: the panel is %v wide, want %v", what, got, want)
		}
	}
	h.snapshot("wide-panel-default")
	check("default", 1100, 420)
	win(1100, 480)
	check("low window", 1100, 420)
	win(1600, 1000)
	check("large window", 1600, 420)

	win(1100, 760)
	x := divider()
	h.tt.Press(x, 380)
	h.tt.Move(x-100, 380)
	h.tt.Release(x-100, 380)
	h.settle()
	check("dragged", 1100, 520)
	win(900, 760)
	h.snapshot("wide-panel-900")
	check("dragged, less room", 900, 900-260-2-panelMinChatW)
	win(1100, 760)
	check("dragged, room again", 1100, 520)

	x = divider()
	h.tt.ClickAt(x, 380)
	h.tt.ClickAt(x, 380)
	h.settle()
	check("reset", 1100, 420)

	for _, w := range []float32{-300, 0, 40, 5000} { // what the wrong measure could have left behind
		h.a.rightPanelW = w
		h.settle()
		check(fmt.Sprint("remembered ", w), 1100, min(max(w, panelMinW), 1100-260-2-panelMinChatW))
	}
}
