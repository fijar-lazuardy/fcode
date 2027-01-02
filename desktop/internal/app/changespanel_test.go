package app

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/lokal/desktop/internal/rpc"
	"github.com/fijar-lazuardy/lokal/desktop/internal/state"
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
	h.resize(900, winH)

	beforeInfo, ok := h.tt.AccessNamed("Message")
	if !ok {
		t.Fatalf("composer not found; texts %q", h.tt.Texts())
	}
	before := beforeInfo.Bounds
	if before.Y+before.H > winH {
		t.Fatalf("composer already off-screen without panel: %+v", before)
	}

	h.click("Show changes panel")
	h.settle()
	afterInfo, ok := h.tt.AccessNamed("Message")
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
	gp.source = "thread"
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
	gp.source = "thread"
	h.a.loadThreadDiff(h.a.env(h.a.envID), "t1")
	h.settle()
	if h.b.last("orchestration.getFullThreadDiff") != nil {
		t.Fatal("getFullThreadDiff called with no completed run")
	}
	if msg := gp.changesEmptyMessage(); !strings.Contains(msg, "No changes from this thread") {
		t.Fatalf("empty message %q", msg)
	}
}

// Branch source compares the chosen base branch's merge base with the working
// tree: the default base is the server's, so the request leaves it out, and a
// picked one goes as a full ref.
func TestBranchCompareUsesChosenBaseRef(t *testing.T) {
	h := openThread(t, threadSnap{})
	h.b.reply["review.getDiffPreview"] = func(p map[string]any) (any, error) {
		base, _ := p["baseRef"].(string)
		return map[string]any{"cwd": "/home/u/app", "generatedAt": "2026-12-13T00:00:00Z", "sources": []any{
			map[string]any{
				"id": "branch-range", "kind": "branch-range", "title": "Changes",
				"baseRef": cmp.Or(base, "origin/main"), "headRef": "feature",
				"diff":     "diff --git a/src/main.go b/src/main.go\n--- a/src/main.go\n+++ b/src/main.go\n@@ -1 +1 @@\n-old\n+new\n",
				"diffHash": "x", "truncated": false,
				"files": []any{map[string]any{"path": "src/main.go", "previousPath": nil, "additions": 1, "deletions": 1}},
			},
		}}, nil
	}
	gp := h.a.getGitPanel(h.a.env(h.a.envID))
	gp.source = "branch"
	env := h.a.env(h.a.envID)
	h.a.loadBranchDiff(env, "/home/u/app")
	h.settle()
	p := h.b.last("review.getDiffPreview")
	if _, sent := p["baseRef"]; sent || p["sourceKind"] != "branch-range" {
		t.Fatalf("diff preview payload %v", p)
	}
	if gp.baseRef != "" || gp.resolvedBaseRef != "origin/main" {
		t.Fatalf("base %q, resolved %q", gp.baseRef, gp.resolvedBaseRef)
	}
	h.a.chooseBase(env, gp, "/home/u/app", "refs/heads/develop")
	h.settle()
	if p = h.b.last("review.getDiffPreview"); p["baseRef"] != "refs/heads/develop" {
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
	branch := &gitPanel{source: "branch", baseRef: "refs/heads/develop"}
	if msg := branch.changesEmptyMessage(); !strings.Contains(msg, "develop") || !strings.Contains(msg, "merge base") || !strings.Contains(msg, "uncommitted") {
		t.Fatalf("branch message %q", msg)
	}
}

// Dragging the divider left must widen the panel (and right must narrow it),
// and the composer must follow the chat pane: it lives inside it, so its
// bounds move with the divider instead of staying put over the full width.
func TestPanelResizeMovesComposerAndDragsNaturally(t *testing.T) {
	h := openThread(t, threadSnap{})
	const winW, winH = 1200.0, 760.0
	h.resize(winW, winH)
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
		info, ok := h.tt.AccessNamed("Message")
		if !ok {
			t.Fatalf("composer not found; texts %q", h.tt.Texts())
		}
		return info.Bounds
	}

	before := findDivider()
	beforeMsg := msgBounds()
	w0 := h.a.rightPanelW.Peek()

	// Drag the divider 120 DIPs left: the panel (on the right) widens.
	h.tt.Press(ui.Point{X: before, Y: winH / 2}, 0)
	h.tt.MoveTo(ui.Point{X: before - 120, Y: winH / 2})
	h.settle()
	h.tt.Release(ui.Point{X: before - 120, Y: winH / 2})
	h.settle()

	afterLeft := findDivider()
	if afterLeft >= before-60 {
		t.Fatalf("drag left did not move divider left: before %v after %v", before, afterLeft)
	}
	if h.a.rightPanelW.Peek() <= w0+60 {
		t.Fatalf("drag left did not widen panel: width %v -> %v", w0, h.a.rightPanelW.Peek())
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
	h.tt.Press(ui.Point{X: afterLeft, Y: winH / 2}, 0)
	h.tt.MoveTo(ui.Point{X: afterLeft + 240, Y: winH / 2})
	h.settle()
	h.tt.Release(ui.Point{X: afterLeft + 240, Y: winH / 2})
	h.settle()
	afterRight := findDivider()
	if afterRight <= before {
		t.Fatalf("drag right did not move divider right past start: before %v after %v", before, afterRight)
	}
	if h.a.rightPanelW.Peek() >= w0 {
		t.Fatalf("drag right did not narrow panel below start: width %v -> %v", w0, h.a.rightPanelW.Peek())
	}
	h.snapshot("panel-resized")
}

// The panel's width is measured against the room beside the sidebar: it opens
// at its default, follows the pointer, resets, and keeps the chat usable
// whatever the window's shape or the width it remembers.
func TestPanelWidthIsMeasuredInTheThreadPane(t *testing.T) {
	h := openThread(t, threadSnap{})
	h.click("Show changes panel")
	win := h.resize
	divider := func() (x float32) {
		for _, info := range h.tt.AccessAll() {
			if info.Name == "Divider" { // bounded by its handle, wider than the line
				x = max(x, info.Bounds.X+(info.Bounds.W-1)/2)
			}
		}
		return x
	}
	check := func(what string, winW, want float32) {
		t.Helper()
		// Less the margin and border of the page's panel.
		if got := winW - divider() - 1 - 9; got < want-1 || got > want+1 {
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
	h.tt.Press(ui.Point{X: x, Y: 380}, 0)
	h.tt.MoveTo(ui.Point{X: x - 100, Y: 380})
	h.tt.Release(ui.Point{X: x - 100, Y: 380})
	h.settle()
	check("dragged", 1100, 520)
	win(900, 760)
	h.snapshot("wide-panel-900")
	check("dragged, less room", 900, 900-sidebarW-11-panelMinChatW)
	win(1100, 760)
	check("dragged, room again", 1100, 520)

	x = divider()
	h.tt.ClickCount(ui.Point{X: x, Y: 380}, 2)
	h.settle()
	check("reset", 1100, 420)

	for _, w := range []float32{-300, 0, 40, 5000} { // what the wrong measure could have left behind
		h.a.rightPanelW.Set(w)
		h.settle()
		check(fmt.Sprint("remembered ", w), 1100, min(max(w, panelMinW), 1100-sidebarW-11-panelMinChatW))
	}
}

// panelThread opens the changes panel on a workspace with a folder and a file.
func panelThread(t *testing.T) (*harness, *gitPanel) {
	h := openThread(t, threadSnap{})
	h.b.reply["projects.listEntries"] = func(p map[string]any) (any, error) {
		if p["directoryPath"] == "src" {
			return map[string]any{"truncated": true, "entries": []any{map[string]any{"path": "src/deep.go", "kind": "file"}}}, nil
		}
		return map[string]any{"entries": []any{map[string]any{"path": "src", "kind": "directory"}, map[string]any{"path": "main.go", "kind": "file"}}}, nil
	}
	h.b.reply["projects.readFile"] = func(p map[string]any) (any, error) {
		return map[string]any{"contents": "package " + strings.TrimSuffix(p["relativePath"].(string), ".go")}, nil
	}
	h.click("Show changes panel")
	return h, h.a.getGitPanel(h.a.env(h.a.envID))
}

// The tree loads a folder as it first opens, by click or key, and is as it was
// after looking at a file or another view.
func TestFileTreeOpensFoldersAndFiles(t *testing.T) {
	h, gp := panelThread(t)
	h.click("Files")
	if h.tt.HasText("deep.go") || !h.tt.HasText("main.go") {
		t.Fatalf("closed tree: %q", h.tt.Texts())
	}
	h.click("src")
	if !h.tt.HasText("deep.go") || !h.tt.HasText("list truncated") {
		t.Fatalf("open folder: %q", h.tt.Texts())
	}
	h.tt.Key(0, ui.KeyLeft)
	h.settle()
	if h.tt.HasText("deep.go") {
		t.Fatal("Left did not close the folder")
	}
	h.tt.Key(0, ui.KeyRight)
	h.tt.Key(0, ui.KeyDown)
	h.tt.Key(0, ui.KeyDown)
	h.tt.Key(0, ui.KeyEnter)
	h.settle()
	if gp.fileView.Path != "main.go" && gp.fileView.Path != "src/deep.go" {
		t.Fatalf("Enter opened %q", gp.fileView.Path)
	}
	h.snapshot("file-viewer")
	h.click("Back to tree")
	if !h.tt.HasText("deep.go") {
		t.Fatalf("the folder closed behind the file: %q", h.tt.Texts())
	}
	h.click("Refresh")
	if !h.tt.HasText("deep.go") {
		t.Fatalf("refresh lost the open folder: %q", h.tt.Texts())
	}
}

const twoFileDiff = "diff --git a/a.go b/a.go\n--- a/a.go\n+++ b/a.go\n@@ -1 +1 @@\n-old a\n+new a\n" +
	"diff --git a/b.go b/b.go\n--- a/b.go\n+++ b/b.go\n@@ -1 +1 @@\n-old b\n+new b\n"

// A diff is parsed once, not on every change of the app's state, and again as
// soon as it or the file chosen changes.
func TestSelectedDiffIsParsedOnce(t *testing.T) {
	gp := &gitPanel{source: "thread", selectedFile: "a.go", turnDiffText: twoFileDiff}
	first := gp.selectedDiff()
	if first == nil || first.Path() != "a.go" {
		t.Fatalf("selected %+v", first)
	}
	if gp.selectedDiff() != first {
		t.Fatal("the same diff was parsed again")
	}
	gp.selectedFile = "b.go"
	if fd := gp.selectedDiff(); fd == nil || fd.Path() != "b.go" {
		t.Fatalf("after another file: %+v", fd)
	}
	gp.turnDiffText = strings.ReplaceAll(twoFileDiff, "new b", "newer b")
	if fd := gp.selectedDiff(); fd == nil || !strings.Contains(fd.RawDiff(), "newer b") {
		t.Fatalf("after another diff: %+v", fd)
	}
}

// The chat opens the panel on a file of the thread's diff: the source it
// switches to must not count as the user's own pick, which drops the file.
func TestOpenDiffKeepsItsFileAndPickingASourceDropsIt(t *testing.T) {
	h, gp := panelThread(t)
	h.b.reply["orchestration.getFullThreadDiff"] = func(map[string]any) (any, error) {
		return map[string]any{"diff": twoFileDiff}, nil
	}
	h.thread("t1", threadSnap{runs: []state.Run{{ID: "r1", Ordinal: 1, Status: "completed"}}})
	shows := func(text string) bool {
		for _, info := range h.tt.AccessAll() {
			if info.Role == ui.RoleInsertion && strings.Contains(info.Name, text) {
				return true
			}
		}
		return false
	}
	h.a.openDiffFor(h.a.env(h.a.envID), "b.go")
	h.settle()
	if gp.selectedFile != "b.go" || !h.tt.HasText("Back to files") || !shows("new b") {
		t.Fatalf("selected %q; texts %q", gp.selectedFile, h.tt.Texts())
	}
	h.a.openDiffFor(h.a.env(h.a.envID), "a.go")
	h.settle()
	if !shows("new a") || shows("new b") {
		t.Fatalf("the viewer kept the last file: %q", h.tt.Texts())
	}
	h.filter("Changes of", "Branch")
	if gp.source != "branch" || gp.selectedFile != "" {
		t.Fatalf("source %q, selected %q", gp.source, gp.selectedFile)
	}
	if p := h.b.last("review.getDiffPreview"); p["sourceKind"] != "branch-range" {
		t.Fatalf("loaded %v", p)
	}
}

// The picker offers local and remote branches, sends the full ref of the one
// picked, and Default goes back to the server's own base.
func TestPickingABaseBranchComparesWithIt(t *testing.T) {
	h, gp := panelThread(t)
	h.b.reply["vcs.listRefs"] = branchRefs("main", "develop", "origin/develop")
	h.filter("Changes of", "Branch")
	h.click("Base branch")
	want := map[string]any{"cwd": "/home/u/app", "limit": 200.0, "includeMatchingRemoteRefs": true}
	if got := h.b.last("vcs.listRefs"); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("asked %v, want %v", got, want)
	}
	h.click("Compare with origin/develop (remote)")
	if p := h.b.last("review.getDiffPreview"); gp.baseRef != "refs/remotes/origin/develop" || p["baseRef"] != gp.baseRef {
		t.Fatalf("base %q, loaded %v", gp.baseRef, p)
	}
	h.shows("origin/develop")
	h.snapshot("changes-branch")

	h.click("Base branch")
	h.click("Compare with Default")
	if _, sent := h.b.last("review.getDiffPreview")["baseRef"]; sent || gp.baseRef != "" {
		t.Fatalf("base %q, loaded %v", gp.baseRef, h.b.last("review.getDiffPreview"))
	}
}

// Typing searches on the server, and Enter picks the first match.
func TestBasePickerSearches(t *testing.T) {
	h, gp := panelThread(t)
	h.b.reply["vcs.listRefs"] = branchRefs("main", "develop")
	h.filter("Changes of", "Branch")
	h.click("Base branch")
	h.b.reply["vcs.listRefs"] = branchRefs("origin/topic")
	h.tt.Type("  topic ")
	h.settle()
	if got := h.b.last("vcs.listRefs"); got["query"] != "topic" {
		t.Fatalf("asked %v", got)
	}
	h.tt.Key(0, ui.KeyEnter)
	h.settle()
	if gp.baseRef != "refs/remotes/origin/topic" || gp.bases.open.Peek() {
		t.Fatalf("base %q, open %v", gp.baseRef, gp.bases.open.Peek())
	}
	h.click("Base branch")
	h.tt.Key(0, ui.KeyEscape)
	h.settle()
	if gp.bases.open.Peek() {
		t.Fatal("Escape left the picker open")
	}
}

// Fetch reads the branches and the diff again, names what failed, and says so
// when the picked base is gone rather than switching to another.
func TestBasePickerFetches(t *testing.T) {
	h, gp := panelThread(t)
	h.b.reply["vcs.listRefs"] = branchRefs("main", "origin/gone")
	h.filter("Changes of", "Branch")
	h.click("Base branch")
	h.click("Compare with origin/gone (remote)")

	h.b.reply["vcs.fetchAll"] = func(map[string]any) (any, error) {
		return map[string]any{"fetchedRemotes": []string{"origin"}, "failedRemotes": []any{
			map[string]any{"remoteName": "fork", "detail": "could not reach the remote"},
		}}, nil
	}
	h.b.reply["vcs.listRefs"] = branchRefs("main", "origin/new")
	h.b.reply["review.getDiffPreview"] = func(map[string]any) (any, error) {
		return nil, errors.New("Could not find a common commit")
	}
	h.click("Base branch")
	before := len(h.b.sent)
	h.click("Fetch")
	h.shows("Could not fetch fork: could not reach the remote",
		"origin/gone no longer exists. Pick another base, or Default.", "origin/new")
	var refreshed, diffed bool
	for _, c := range h.b.sent[before:] {
		refreshed = refreshed || c.tag == "vcs.listRefs" && c.payload["refresh"] == true && c.payload["query"] == nil
		diffed = diffed || c.tag == "review.getDiffPreview"
	}
	if !refreshed || !diffed || gp.baseRef != "refs/remotes/origin/gone" {
		t.Fatalf("refreshed %v, diffed %v, base %q", refreshed, diffed, gp.baseRef)
	}
	h.snapshot("base-picker-fetch-failed")
	gp.selectedFile = "a.go" // its diff was open as the base went
	h.settle()
	h.hides("File not found in this diff")
}

// A fetch that did not run leaves the branches and the diff as they were.
func TestFailedFetchKeepsTheDiff(t *testing.T) {
	h, gp := panelThread(t)
	h.b.reply["vcs.listRefs"] = branchRefs("main")
	h.b.reply["review.getDiffPreview"] = func(map[string]any) (any, error) {
		return map[string]any{"sources": []any{map[string]any{"kind": "branch-range", "baseRef": "main", "diff": "x"}}}, nil
	}
	h.b.reply["vcs.fetchAll"] = func(map[string]any) (any, error) { return nil, errors.New("offline") }
	h.filter("Changes of", "Branch")
	h.click("Base branch")
	before := len(h.b.sent)
	h.click("Fetch")
	h.shows("Fetch failed: offline")
	if sent := h.b.sent[before:]; len(sent) != 1 || gp.branchDiffText != "x" {
		t.Fatalf("sent %v, diff %q", sent, gp.branchDiffText)
	}
}

func TestBasePickerRefusesALongSearchAndClosesOnRefresh(t *testing.T) {
	h, gp := panelThread(t)
	h.b.reply["vcs.listRefs"] = branchRefs("main")
	h.filter("Changes of", "Branch")
	h.click("Base branch")
	before := len(h.b.sent)
	h.tt.Type(strings.Repeat("x", fileSearchMax+1))
	h.settle()
	h.shows("Search for 256 characters at most.")
	if sent := h.b.sent[before:]; len(sent) != 0 {
		t.Fatalf("sent %v", sent)
	}
	h.a.refreshChanges(h.a.env(h.a.envID), "/home/u/app")
	h.settle()
	if gp.bases.open.Peek() {
		t.Fatal("left open with no branches")
	}
}

func TestBasePickerSaysWhenItCannotFetch(t *testing.T) {
	for _, tc := range []struct {
		want  string
		reply func(map[string]any) (any, error)
	}{
		{"Update the server to fetch from here.", func(map[string]any) (any, error) {
			return nil, &rpc.DefectError{Raw: json.RawMessage(`"Unknown request tag: vcs.fetchAll"`)}
		}},
		{"This repository has no remotes.", func(map[string]any) (any, error) {
			return map[string]any{"fetchedRemotes": []any{}, "failedRemotes": []any{}}, nil
		}},
		{"Fetch failed: no disk", func(map[string]any) (any, error) { return nil, errors.New("no disk") }},
	} {
		h, _ := panelThread(t)
		h.b.reply["vcs.listRefs"] = branchRefs("main")
		h.b.reply["vcs.fetchAll"] = tc.reply
		h.filter("Changes of", "Branch")
		h.click("Base branch")
		h.click("Fetch")
		h.shows(tc.want)
	}
}

// The reply may land after the popover closed, or the thread moved to another
// folder, whose panel it is not about.
func TestFetchReplyAfterThePanelMovedOn(t *testing.T) {
	h, gp := panelThread(t)
	h.b.reply["vcs.listRefs"] = branchRefs("main")
	h.filter("Changes of", "Branch")
	env := h.a.env(h.a.envID)
	h.a.fetchRemotes(env, gp, "/home/u/elsewhere")
	before := len(h.b.sent)
	h.settle()
	if len(h.b.sent) != before || gp.bases.fetching {
		t.Fatalf("asked %v", h.b.sent[before:])
	}
}

// A diff cut by the server is said to be, also where a file is missing from it.
func TestCutDiffSaysSo(t *testing.T) {
	h, gp := panelThread(t)
	h.b.reply["vcs.refreshStatus"] = func(map[string]any) (any, error) {
		return map[string]any{"isRepo": true, "workingTree": map[string]any{"files": []any{
			map[string]any{"path": "a.go"}, map[string]any{"path": "z.go"},
		}}}, nil
	}
	h.b.reply["review.getDiffPreview"] = func(map[string]any) (any, error) {
		return map[string]any{"sources": []any{map[string]any{"kind": "working-tree", "truncated": true,
			"diff": "diff --git a/a.go b/a.go\n--- a/a.go\n+++ b/a.go\n@@ -1 +1 @@\n-old\n+new\n\n\n[truncated]"}}}, nil
	}
	h.click("Refresh")
	h.shows(truncatedText)
	if strings.Contains(gp.diffText, "[truncated]") {
		t.Fatalf("diff %q", gp.diffText)
	}
	gp.selectedFile = "z.go"
	h.settle()
	h.shows("This file is left out: the diff is too large to show in full.")
}

// The filter narrows the list; the totals stay those of every change.
func TestFilteringTheChangedFiles(t *testing.T) {
	h, _ := panelThread(t)
	h.b.reply["vcs.refreshStatus"] = func(map[string]any) (any, error) {
		return map[string]any{"isRepo": true, "workingTree": map[string]any{"insertions": 3, "files": []any{
			map[string]any{"path": "docs/readme.md", "insertions": 1},
			map[string]any{"path": "src/app/main.go", "insertions": 1},
			map[string]any{"path": "src/map.go", "insertions": 1},
		}}}, nil
	}
	h.click("Refresh")
	h.typeInto("Filter changed files", "mgo")
	h.shows("main.go", "map.go", "3 files", "+3")
	h.hides("readme.md")
	h.snapshot("changes-filtered")
	h.typeInto("Filter changed files", "zzz")
	h.shows("No files match.", "3 files", "+3")
}

// The best matches come first; equal ones keep the order they came in.
func TestFuzzyFilter(t *testing.T) {
	var files []changedFile
	for _, p := range []string{"cmd/gopher/readme.md", "src/big_old.ts", "src/GitOps.ts", "a/go.mod", "b/go.mod"} {
		files = append(files, changedFile{Path: p})
	}
	for query, want := range map[string]string{
		"go":     "a/go.mod b/go.mod src/GitOps.ts cmd/gopher/readme.md src/big_old.ts",
		"GTP":    "src/GitOps.ts",
		"src ts": "src/big_old.ts src/GitOps.ts",
		"xyz":    "",
	} {
		var got []string
		for _, f := range fuzzyFilter(files, query) {
			got = append(got, f.Path)
		}
		if strings.Join(got, " ") != want {
			t.Errorf("%q: got %q, want %q", query, got, want)
		}
	}
}

// Another thread and back, or a file and back, leaves every part of the panel
// scrolled where it was. The parts scroll inside the panel, below its tabs.
func TestPanelKeepsItsPlace(t *testing.T) {
	h, gp := panelThread(t)
	h.stale = true // virtual lists scrolled; and the fresh view would take over the diff's state
	var entries, changed []any
	diff := "diff --git a/z.go b/z.go\n--- a/z.go\n+++ b/z.go\n@@ -0,0 +1,200 @@\n"
	for i := range 200 {
		entries = append(entries, map[string]any{"path": fmt.Sprintf("f%03d.go", i), "kind": "file"})
		changed = append(changed, map[string]any{"path": fmt.Sprintf("c%03d.go", i), "insertions": 1})
		diff += fmt.Sprintf("+line %d\n", i)
	}
	h.b.reply["projects.listEntries"] = func(map[string]any) (any, error) { return map[string]any{"entries": entries}, nil }
	h.b.reply["vcs.refreshStatus"] = func(map[string]any) (any, error) {
		return map[string]any{"isRepo": true, "workingTree": map[string]any{"files": changed}}, nil
	}
	h.b.reply["review.getDiffPreview"] = func(map[string]any) (any, error) {
		return map[string]any{"sources": []any{map[string]any{"diff": diff}}}, nil
	}
	h.shell([]state.Project{project}, []state.ThreadSummary{{ID: "t1", ProjectID: "p1", Title: "Fix the bug"}, {ID: "t2", ProjectID: "p1", Title: "Add login"}}, 2)
	h.click("Refresh")
	scrolled := func(what string, y func() float64) {
		t.Helper()
		h.tt.Wheel(ui.Point{X: 900, Y: 400}, 0, 600, true, 0)
		h.settle()
		at := y()
		if at < 500 {
			t.Fatalf("%s scrolled to %v", what, at)
		}
		h.click("Add login")
		h.click("Fix the bug")
		h.tt.Frame()
		if got := y(); got != at {
			t.Errorf("%s: at %v after another thread, was at %v", what, got, at)
		}
	}
	scrolled("files changed", func() float64 { return float64(gp.listScroll.Y()) })
	h.click("Files")
	scrolled("tree", func() float64 { return float64(gp.treeScroll.Y()) })
	tabs, _ := h.tt.Find("Files")
	if !h.blank(ui.Rect{X: tabs.X - 60, Y: tabs.Y + tabs.H + 5, W: 60, H: 3}) { // the padding above the rows
		t.Error("the tree is drawn over the tabs")
	}
	at := gp.treeScroll.Y()
	h.click("f030.go")
	h.click("Back to tree")
	h.tt.Frame()
	if got := gp.treeScroll.Y(); got != at {
		t.Errorf("tree: at %v after a file, was at %v", got, at)
	}
	h.click("Changes")
	gp.selectedFile = "z.go"
	h.settle()
	h.tt.Frame()
	scrolled("diff", func() float64 { return gp.diffViewer.ScrollY() })
}

// A folder opened with the keyboard has its files loaded, as one clicked, and
// what is in it starts further in.
func TestRightKeyLoadsTheFolderAndItsFilesAreIndented(t *testing.T) {
	h, gp := panelThread(t)
	h.click("Files")
	h.click("main.go")
	h.click("Back to tree")
	h.click("src")
	h.click("src") // focused and closed
	delete(gp.treeChildren, "src")
	h.tt.Key(0, ui.KeyRight)
	h.settle()
	inner, ok := h.tt.Find("deep.go")
	if !ok {
		t.Fatalf("Right opened an empty folder: %q", h.tt.Texts())
	}
	outer, _ := h.tt.Find("main.go")
	if inner.X < outer.X+10 {
		t.Errorf("deep.go at %v is not indented below main.go at %v", inner.X, outer.X)
	}
	h.snapshot("file-tree")
}

func TestOpenDiffLeavesTheFilesView(t *testing.T) {
	h, gp := panelThread(t)
	h.b.reply["orchestration.getFullThreadDiff"] = func(map[string]any) (any, error) {
		return map[string]any{"diff": twoFileDiff}, nil
	}
	h.thread("t1", threadSnap{runs: []state.Run{{ID: "r1", Ordinal: 1, Status: "completed"}}})
	h.click("Files")
	h.a.openDiffFor(h.a.env(h.a.envID), "b.go")
	h.settle()
	if gp.selectedFile != "b.go" || !h.tt.HasText("Back to files") {
		t.Fatalf("selected %q; texts %q", gp.selectedFile, h.tt.Texts())
	}
	h.click("Files")
	if !h.tt.HasText("main.go") {
		t.Fatalf("Files does not open again: %q", h.tt.Texts())
	}
}

func TestRefreshReloadsTheFileBeingViewed(t *testing.T) {
	h, gp := panelThread(t)
	h.click("Files")
	h.click("main.go")
	h.b.reply["projects.readFile"] = func(map[string]any) (any, error) {
		return map[string]any{"contents": "package changed"}, nil
	}
	h.click("Refresh")
	if gp.fileView.Path != "main.go" || gp.fileView.Contents != "package changed" || gp.fileEditorText != "package changed" {
		t.Fatalf("after refresh: %+v, editor %q", gp.fileView, gp.fileEditorText)
	}
}

// The base picked last wins, whichever reply lands last.
func TestPickingABaseBranchWhileADiffLoads(t *testing.T) {
	for _, newestFirst := range []bool{false, true} {
		h, gp := panelThread(t)
		h.b.reply["vcs.listRefs"] = refs("main", "develop")
		h.b.reply["review.getDiffPreview"] = func(p map[string]any) (any, error) {
			base := p["baseRef"]
			return map[string]any{"sources": []any{map[string]any{"kind": "branch-range", "baseRef": base,
				"files": []any{map[string]any{"path": fmt.Sprint("vs-", base)}}}}}, nil
		}
		h.filter("Changes of", "Branch")
		h.a.loadBranchDiff(h.a.env(h.a.envID), "/home/u/app") // its reply is on the way
		h.a.chooseBase(h.a.env(h.a.envID), gp, "/home/u/app", "refs/heads/develop")
		h.tt.Frame()
		h.deliver(newestFirst)
		if gp.baseRef != "refs/heads/develop" || gp.branchDiffLoading || !h.tt.HasText("vs-refs/heads/develop") {
			t.Errorf("newest first %v: base %q, loading %v, texts %q", newestFirst, gp.baseRef, gp.branchDiffLoading, h.tt.Texts())
		}
	}
}

// The file opened last is the one shown, whichever reply lands last.
func TestOpeningAFileWhileAnotherLoads(t *testing.T) {
	for _, newestFirst := range []bool{false, true} {
		h, gp := panelThread(t)
		h.b.reply["projects.readFile"] = func(p map[string]any) (any, error) {
			return map[string]any{"contents": fmt.Sprint("text of ", p["relativePath"])}, nil
		}
		h.click("Files")
		e := h.a.env(h.a.envID)
		h.a.loadFileViewer(e, "/home/u/app", "first.go") // its reply is on the way
		h.a.loadFileViewer(e, "/home/u/app", "second.go")
		h.deliver(newestFirst)
		if gp.fileView.Path != "second.go" || gp.fileView.Contents != "text of second.go" || gp.fileEditorText != "text of second.go" || gp.fileView.Loading {
			t.Errorf("newest first %v: %+v, editor %q", newestFirst, gp.fileView, gp.fileEditorText)
		}
	}
}
