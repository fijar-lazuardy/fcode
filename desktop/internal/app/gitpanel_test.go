package app

import (
	"encoding/json"
	"testing"

	"github.com/fijar-lazuardy/fcode/desktop/internal/rpc"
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
	if !gp.open.Peek() {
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
	if gp.open.Peek() {
		t.Fatal("git popover did not close from its close button")
	}
}

// A status that arrives while the user writes the commit message must update
// the card around the text, not take the text or its focus.
func TestGitPanelKeepsTheMessageWhileStatusChanges(t *testing.T) {
	h := repoThread(t)
	gp := h.a.getGitPanel(h.a.env(h.a.envID))
	h.click("Git operations")
	h.click("Commit message")
	h.tt.Type("fix the ")
	h.settle()

	h.b.reply["vcs.refreshStatus"] = func(map[string]any) (any, error) {
		return json.RawMessage(`{"isRepo":true,"refName":"other","hasWorkingTreeChanges":false,"hasUpstream":true,"behindCount":3,
			"pr":{"number":12,"url":"https://x"},"workingTree":{"files":[]}}`), nil
	}
	h.a.loadGitStatus(h.a.env(h.a.envID), "/home/u/app")
	h.settle()
	for _, want := range []string{"other", "Working tree clean", "3 behind of remote", "PR #12"} {
		if !h.tt.HasText(want) {
			t.Errorf("no %q after the new status: %q", want, h.tt.Texts())
		}
	}
	h.tt.Type("crash")
	h.settle()
	if got := gp.commitMsg.Peek(); got != "fix the crash" {
		t.Fatalf("message %q", got)
	}

	// The server refuses the push: the message stays for another try.
	h.b.reply["git.runStackedAction"] = func(map[string]any) (any, error) {
		return nil, &rpc.FailError{Tag: "GitError", Message: "rejected by the remote"}
	}
	h.click("Push")
	if got := h.b.last("git.runStackedAction"); got["action"] != "push" || got["commitMessage"] != "fix the crash" || got["threadId"] != "t1" {
		t.Fatalf("payload %v", got)
	}
	if !h.tt.HasText("rejected by the remote") || gp.commitMsg.Peek() != "fix the crash" {
		t.Fatalf("message %q, texts %q", gp.commitMsg.Peek(), h.tt.Texts())
	}
}

// A commit takes the message, so the next one starts empty.
func TestGitPanelClearsTheMessageItCommitted(t *testing.T) {
	h := repoThread(t)
	gp := h.a.getGitPanel(h.a.env(h.a.envID))
	h.click("Git operations")
	h.click("Commit message")
	h.tt.Type("fix the crash")
	h.settle()
	h.b.reply["git.runStackedAction"] = func(map[string]any) (any, error) {
		return json.RawMessage(`{"commit":{"status":"created"},"toast":{"title":"Committed","description":"abc123"}}`), nil
	}
	h.click("Commit")
	if got := h.b.last("git.runStackedAction"); got["action"] != "commit" || got["commitMessage"] != "fix the crash" {
		t.Fatalf("payload %v", got)
	}
	if !h.tt.HasText("Committed — abc123") || gp.commitMsg.Peek() != "" {
		t.Fatalf("message %q, texts %q", gp.commitMsg.Peek(), h.tt.Texts())
	}
}

// Picking a model saves it as the source control writer and closes only the
// picker: the git card stays for the commit it was picked for.
func TestGitPanelPicksTheTextModel(t *testing.T) {
	h := repoThread(t)
	gp := h.a.getGitPanel(h.a.env(h.a.envID))
	h.click("Git operations")
	if !h.tt.HasText("Not set") {
		t.Fatalf("texts %q", h.tt.Texts())
	}
	h.click("Change model")
	h.snapshot("git-panel-models")
	h.click("Claude Opus 5.6 with a long context")
	patch, _ := h.b.last("server.updateSettings")["patch"].(map[string]any)
	sel, _ := patch["sourceControlWriterModelSelection"].(map[string]any)
	if sel["instanceId"] != "claude" || sel["model"] != "opus" {
		t.Fatalf("saved %v", patch)
	}
	if gp.textGenModelOpen.Peek() || !gp.open.Peek() || !h.tt.HasText("Claude — Claude Opus 5.6 with a long context") {
		t.Fatalf("picker open %v, card open %v, texts %q", gp.textGenModelOpen.Peek(), gp.open.Peek(), h.tt.Texts())
	}
}
