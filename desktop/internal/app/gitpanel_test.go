package app

import (
	"encoding/json"
	"testing"
)

// The tree must call the server's real listing method with a workspace-relative
// directory: the method the old Browse tab used does not exist, so Browse only
// ever showed "Unknown request tag".
func TestBrowseListsWorkspaceEntries(t *testing.T) {
	h := newHarness(t, true, nil)
	e := h.a.envs[0]
	h.b.reply["projects.listEntries"] = func(map[string]any) (any, error) {
		return json.RawMessage(`{"entries":[
			{"path":"src","kind":"directory"},
			{"path":"node_modules","kind":"directory","ignored":true},
			{"path":"README.md","kind":"file"}
		],"truncated":false}`), nil
	}

	h.a.loadTreeFolder(e, "/repo", "")
	h.settle()
	if got := h.b.last("projects.listEntries"); got == nil || got["cwd"] != "/repo" || got["directoryPath"] != "" {
		t.Fatalf("listEntries payload %v", got)
	}
	gp := h.a.getGitPanel(e)
	if gp.treeErr[""] != "" {
		t.Fatalf("tree error %q", gp.treeErr[""])
	}
	files := gp.treeChildren[""]
	// After sorting: node_modules (dir, ignored), src (dir), README.md (file)
	if len(files) != 3 || !files[0].IsDir() || files[2].IsDir() || files[2].Name() != "README.md" {
		t.Fatalf("entries %+v", files)
	}
	if !files[0].Ignored || files[1].Ignored {
		t.Fatalf("ignored flags lost: %+v", files)
	}

	// Opening a folder lists it by its workspace-relative path.
	h.a.loadTreeFolder(e, "/repo", "src/lib")
	h.settle()
	if got := h.b.last("projects.listEntries"); got["directoryPath"] != "src/lib" {
		t.Fatalf("nested payload %v", got)
	}
}

// Open on server launches the server's own editor at the file's absolute path;
// with no editor on the server nothing is sent, rather than a request it rejects.
func TestOpenOnServerUsesTheServersEditor(t *testing.T) {
	h := newHarness(t, true, nil)
	e := h.a.envs[0]

	h.a.openOnServer(e, "/repo", "src/main.go")
	h.settle()
	if got := h.b.last("shell.openInEditor"); got != nil {
		t.Fatalf("sent with no server editor: %v", got)
	}

	h.b.opts.OnConfig(json.RawMessage(`{"type":"snapshot","config":{"providers":[],"settings":{},"availableEditors":["file-manager","zed"]}}`))
	h.a.openOnServer(e, "/repo", "src/main.go")
	h.settle()
	got := h.b.last("shell.openInEditor")
	if got == nil || got["cwd"] != "/repo/src/main.go" || got["editor"] != "zed" || got["projectRoot"] != "/repo" {
		t.Fatalf("openInEditor payload %v", got)
	}
}

// The git operations card floats over the chat as a popover anchored to the
// branch badge: opening it must not move the chat text or the composer down.
func TestGitPanelFloatsOverChatWithoutDisplacingIt(t *testing.T) {
	h := openThread(t, threadSnap{items: []any{map[string]any{
		"id": "m1", "type": "assistant_message", "threadId": "t1", "status": "completed",
		"text": "hello from the assistant",
	}}})
	env := h.a.env(h.a.envID)
	h.b.reply["vcs.refreshStatus"] = func(map[string]any) (any, error) {
		return json.RawMessage(`{"isRepo":true,"refName":"feat/qwen4","hasWorkingTreeChanges":true,"hasUpstream":false,"workingTree":{"files":[{"path":"src/main.go","insertions":2,"deletions":1}],"insertions":2,"deletions":1}}`), nil
	}
	h.a.loadGitStatus(env, "/home/u/app")
	h.settle()
	gp := h.a.getGitPanel(env)
	if !gp.isRepo || gp.refName != "feat/qwen4" {
		t.Fatalf("git status not loaded: %+v", gp)
	}
	chatY := func() float32 {
		for _, info := range h.tt.AccessAll() {
			if info.Name == "hello from the assistant" {
				return info.Bounds.Y
			}
		}
		return -1
	}
	msgBounds := func() (x, y, w, hh float32, ok bool) {
		info, ok := h.tt.AccessNamed("Message")
		return info.Bounds.X, info.Bounds.Y, info.Bounds.W, info.Bounds.H, ok
	}
	y0 := chatY()
	x0, my0, w0, h0, ok := msgBounds()
	if !ok || y0 < 0 {
		t.Fatalf("chat or composer not found; texts %q", h.tt.Texts())
	}
	h.snapshot("git-panel-before")

	h.click("Git operations")
	h.settle()
	if !gp.open {
		t.Fatal("git popover did not open")
	}
	if !h.tt.HasText("1 changed file") {
		t.Fatalf("git popover contents missing; texts %q", h.tt.Texts())
	}
	x1, my1, w1, h1, ok := msgBounds()
	if !ok {
		t.Fatal("composer gone with git popover open")
	}
	if y1 := chatY(); y1 != y0 {
		t.Fatalf("chat text pushed by git popover: y %v -> %v", y0, y1)
	}
	if x1 != x0 || my1 != my0 || w1 != w0 || h1 != h0 {
		t.Fatalf("composer moved by git popover: (%v,%v,%v,%v) -> (%v,%v,%v,%v)", x0, my0, w0, h0, x1, my1, w1, h1)
	}
	h.snapshot("git-panel-open")

	h.click("Close")
	if gp.open {
		t.Fatal("git popover did not close from its close button")
	}
}
