package app

import (
	"encoding/json"
	"maps"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/lokal/desktop/internal/rpc"
	"github.com/fijar-lazuardy/lokal/desktop/internal/state"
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

// The branch popup floats over the chat: opening it must not move the chat
// text or the composer down.
func TestBranchPopupFloatsOverChatWithoutDisplacingIt(t *testing.T) {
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

	h.click("Switch branch")
	if !gp.branches.open.Peek() {
		t.Fatal("branch popup did not open")
	}
	if !h.tt.HasText("This branch is not pushed yet.") {
		t.Fatalf("branch popup contents missing; texts %q", h.tt.Texts())
	}
	x1, my1, w1, h1, ok := msgBounds()
	if !ok {
		t.Fatal("composer gone with branch popup open")
	}
	if y1 := chatY(); y1 != y0 {
		t.Fatalf("chat text pushed by branch popup: y %v -> %v", y0, y1)
	}
	if x1 != x0 || my1 != my0 || w1 != w0 || h1 != h0 {
		t.Fatalf("composer moved by branch popup: (%v,%v,%v,%v) -> (%v,%v,%v,%v)", x0, my0, w0, h0, x1, my1, w1, h1)
	}

	h.keys(0, ui.KeyEscape)
	if gp.branches.open.Peek() {
		t.Fatal("branch popup did not close on Escape")
	}
}

// commitStatus is a repository with a remote, changed by extra.
func commitStatus(extra map[string]any) func(map[string]any) (any, error) {
	return func(map[string]any) (any, error) {
		out := map[string]any{"isRepo": true, "refName": "improve/circuit-breaker", "hasUpstream": true, "hasPrimaryRemote": true,
			"sourceControlProvider": map[string]any{"kind": "github"},
			"workingTree":           map[string]any{"files": []any{}}}
		maps.Copy(out, extra)
		return out, nil
	}
}

var dirtyTree = map[string]any{"hasWorkingTreeChanges": true, "workingTree": map[string]any{"insertions": 84, "deletions": 12, "files": []any{
	map[string]any{"path": "internal/app/theme.go", "insertions": 46, "deletions": 4},
	map[string]any{"path": "internal/app/settings.go", "insertions": 31, "deletions": 8},
	map[string]any{"path": "internal/app/palette_test.go", "insertions": 7, "deletions": 0}}}}

func merged(base map[string]any, more map[string]any) map[string]any {
	out := maps.Clone(base)
	maps.Copy(out, more)
	return out
}

// commitThread is a thread with the changes panel open on a repository.
func commitThread(t *testing.T, status map[string]any) *harness {
	t.Helper()
	h := openThread(t, threadSnap{model: &state.ModelSelection{InstanceID: "claude", Model: "opus"}})
	h.b.opts.OnConfig(json.RawMessage(longModel))
	h.b.reply["vcs.refreshStatus"] = commitStatus(status)
	h.a.loadGitStatus(h.a.env(envID), project.WorkspaceRoot)
	h.settle()
	h.click("Show changes panel")
	return h
}

// status is a new read of the folder.
func (h *harness) status(status map[string]any) {
	h.t.Helper()
	h.b.reply["vcs.refreshStatus"] = commitStatus(status)
	h.a.loadGitStatus(h.a.env(envID), project.WorkspaceRoot)
	h.settle()
}

// control is the button or field named, if it shows.
func (h *harness) widget(name string) (ui.AccessInfo, bool) {
	for _, a := range h.tt.AccessAll() {
		// Not its text, which has the same name.
		if a.Name == name && a.Role != ui.RoleText && a.Role != ui.RoleMenuItemCheckBox {
			return a, true
		}
	}
	return ui.AccessInfo{}, false
}

// commitMenu is the items of the arrow menu, and which can run and is checked.
func (h *harness) commitMenu() (all, on []string, checked string) {
	h.t.Helper()
	h.click("More commit actions")
	for _, a := range h.tt.AccessAll() {
		switch a.Role {
		case ui.RoleMenuItem, ui.RoleMenuItemCheckBox, ui.RoleMenuItemRadio:
			all = append(all, a.Name)
			if !a.Disabled {
				on = append(on, a.Name)
			}
			if a.Checked {
				checked += a.Name
			}
		}
	}
	h.keys(0, ui.KeyEscape)
	h.settle()
	return all, on, checked
}

const (
	itemCommitPush = "Commit & push"
	itemCommit     = "Commit"
	itemCommitPR   = "Commit, push & create PR"
	itemPush       = "Push"
	itemPR         = "Create PR"
)

func TestCommitAreaStates(t *testing.T) {
	noRemote := map[string]any{"hasUpstream": false, "hasPrimaryRemote": false}
	for _, tc := range []struct {
		name   string
		status map[string]any
		button string // "" for no area
		off    bool
		field  bool
		on     []string // what the menu can run
	}{
		{"changes", dirtyTree, itemCommitPush, false, true, []string{itemCommitPush, itemCommit, itemCommitPR}},
		{"changes and commits", merged(dirtyTree, map[string]any{"aheadCount": 2}), itemCommitPush, false, true,
			[]string{itemCommitPush, itemCommit, itemCommitPR, itemPush, itemPR}},
		{"not pushed yet", merged(dirtyTree, map[string]any{"hasUpstream": false}), itemCommitPush, false, true, []string{itemCommitPush, itemCommit, itemCommitPR}},
		{"no remote", merged(dirtyTree, noRemote), itemCommit, false, true, []string{itemCommit}},
		{"behind", merged(dirtyTree, map[string]any{"behindCount": 1, "aheadCount": 1}), itemCommit, false, true, []string{itemCommit}},
		{"detached", merged(dirtyTree, map[string]any{"refName": nil, "hasUpstream": false}), itemCommit, false, true, []string{itemCommit}},
		{"no provider", merged(dirtyTree, map[string]any{"sourceControlProvider": nil, "aheadCount": 1}), itemCommitPush, false, true,
			[]string{itemCommitPush, itemCommit, itemPush}},
		{"open PR", merged(dirtyTree, map[string]any{"aheadCount": 1, "pr": map[string]any{"number": 3, "url": "https://x", "state": "open"}}), itemCommitPush, false, true,
			[]string{itemCommitPush, itemCommit, itemPush}},
		{"merged PR", merged(dirtyTree, map[string]any{"pr": map[string]any{"number": 3, "url": "https://x", "state": "merged"}}), itemCommitPush, false, true,
			[]string{itemCommitPush, itemCommit, itemCommitPR}},
		{"to push", map[string]any{"aheadCount": 2}, itemPush, false, false, []string{itemPush, itemPR}},
		{"to publish", map[string]any{"aheadCount": 2, "hasUpstream": false}, itemPush, false, false, []string{itemPush, itemPR}},
		{"diverged", map[string]any{"aheadCount": 2, "behindCount": 1}, itemPush, true, false, nil},
		{"clean", nil, "", false, false, nil},
		{"clean, pushed, ahead of the default branch", map[string]any{"aheadOfDefaultCount": 3}, "", false, false, nil},
		{"nowhere to push", merged(noRemote, map[string]any{"aheadCount": 2}), "", false, false, nil},
		{"no repository", map[string]any{"isRepo": false}, "", false, false, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := commitThread(t, tc.status)
			_, shown := h.widget("More commit actions")
			if shown != (tc.button != "") {
				t.Fatalf("the area shows: %v; texts %q", shown, h.tt.Texts())
			}
			_, field := h.widget("Commit message")
			_, model := h.widget("Change model")
			if field != tc.field || model != tc.field {
				t.Errorf("field %v, model %v", field, model)
			}
			if tc.button == "" {
				return
			}
			button, ok := h.widget(tc.button)
			if !ok || button.Disabled != tc.off {
				t.Fatalf("%q: found %v, disabled %v; texts %q", tc.button, ok, button.Disabled, h.tt.Texts())
			}
			all, on, checked := h.commitMenu()
			if want := []string{itemCommitPush, itemCommit, itemCommitPR, itemPush, itemPR}; !slices.Equal(all, want) {
				t.Errorf("menu %q", all)
			}
			if !slices.Equal(on, tc.on) {
				t.Errorf("can run %q, want %q", on, tc.on)
			}
			if checked != tc.button {
				t.Errorf("checked %q", checked)
			}
		})
	}
}

// An open pull request the thread already knows of counts too.
func TestCommitMenuKnowsTheThreadsPullRequest(t *testing.T) {
	h := commitThread(t, merged(dirtyTree, nil))
	h.shell([]state.Project{project}, []state.ThreadSummary{{ID: "t1", ProjectID: "p1", Title: "Fix the bug",
		BranchPullRequest: &state.LinkedPR{Number: 3, URL: "https://x"}}}, 2)
	if _, on, _ := h.commitMenu(); slices.Contains(on, itemCommitPR) {
		t.Errorf("can run %q", on)
	}
}

func TestCommitMenuItemsRunTheirAction(t *testing.T) {
	for item, action := range map[string]string{
		itemCommitPush: "commit_push", itemCommit: "commit", itemCommitPR: "commit_push_pr", itemPush: "push", itemPR: "create_pr",
	} {
		h := commitThread(t, merged(dirtyTree, map[string]any{"aheadCount": 1}))
		h.click("More commit actions")
		h.tt.ClickAt(h.item(func(a ui.AccessInfo) bool { return a.Role == ui.RoleMenuItemCheckBox && a.Name == item }))
		h.settle()
		if got := h.b.last("git.runStackedAction"); got["action"] != action || got["threadId"] != "t1" || got["cwd"] != project.WorkspaceRoot {
			t.Errorf("%s sent %v", item, got)
		}
	}
}

func TestCommitAreaOnlyForTheWorkingTree(t *testing.T) {
	h := commitThread(t, dirtyTree)
	for _, source := range []string{"This thread", "Branch"} {
		h.filter("Changes of", source)
		if _, ok := h.widget("More commit actions"); ok {
			t.Errorf("the commit area shows for %s", source)
		}
	}
	h.filter("Changes of", "Working tree")
	if _, ok := h.widget("More commit actions"); !ok {
		t.Error("the commit area did not come back")
	}
}

// A failure says why above the message, which stays for another try, also as a
// new status arrives while the user writes.
func TestCommitFailureKeepsTheMessage(t *testing.T) {
	h := commitThread(t, dirtyTree)
	gp := h.a.getGitPanel(h.a.env(envID))
	h.click("Commit message")
	h.tt.Type("fix the ")
	h.settle()
	h.status(merged(dirtyTree, map[string]any{"behindCount": 1}))
	h.tt.Type("crash")
	h.settle()
	h.b.reply["git.runStackedAction"] = func(map[string]any) (any, error) {
		return nil, &rpc.FailError{Tag: "GitError", Message: "rejected by the remote"}
	}
	h.click("Commit")
	if got := h.b.last("git.runStackedAction"); got["commitMessage"] != "fix the crash" {
		t.Fatalf("payload %v", got)
	}
	why, ok := h.tt.Find("rejected by the remote")
	field, _ := h.widget("Commit message")
	if !ok || why.Y >= field.Bounds.Y || gp.commitMsg.Peek() != "fix the crash" {
		t.Fatalf("message %q, error at %v, field at %v; texts %q", gp.commitMsg.Peek(), why, field.Bounds, h.tt.Texts())
	}
	// The next action takes the error away.
	h.b.reply["git.runStackedAction"] = func(map[string]any) (any, error) {
		return json.RawMessage(`{"commit":{"status":"created"},"toast":{"title":"Committed"}}`), nil
	}
	h.click("Commit")
	h.hides("rejected by the remote")
}

// A result stays until the tree changes again, a created pull request opens
// from it, and the committed message is gone.
func TestCommitResult(t *testing.T) {
	h := commitThread(t, dirtyTree)
	gp := h.a.getGitPanel(h.a.env(envID))
	gp.commitMsg.Set("fix the crash")
	h.settle()
	h.b.reply["git.runStackedAction"] = func(map[string]any) (any, error) {
		h.b.reply["vcs.refreshStatus"] = commitStatus(nil)
		return json.RawMessage(`{"commit":{"status":"created"},"pr":{"status":"created","url":"https://example.com/pr/4"},"toast":{"title":"Created PR","description":"#4"}}`), nil
	}
	h.click("Commit & push")
	h.shows("Created PR — #4", "Open PR")
	if gp.commitMsg.Peek() != "" {
		t.Errorf("message %q", gp.commitMsg.Peek())
	}
	if _, ok := h.widget("More commit actions"); ok {
		t.Error("a clean, pushed tree still has a button")
	}
	if b, ok := h.widget("Open pull request"); !ok || b.Disabled {
		t.Errorf("the pull request cannot be opened")
	}
	h.status(nil)
	h.shows("Created PR — #4")
	h.status(dirtyTree)
	h.hides("Created PR — #4", "Open PR")
}

func TestCommitRunsOnce(t *testing.T) {
	h := commitThread(t, dirtyTree)
	if err := h.tt.Click("Commit & push"); err != nil {
		t.Fatal(err)
	}
	h.tt.Frame()
	busy, ok := h.widget("Committing…")
	more, _ := h.widget("More commit actions")
	if !ok || !busy.Disabled || !more.Disabled {
		t.Fatalf("while running: %v %v %v; texts %q", ok, busy.Disabled, more.Disabled, h.tt.Texts())
	}
	_ = h.tt.Click("Committing…")
	h.a.runGitAction(h.a.env(envID), project.WorkspaceRoot, "commit")
	h.settle()
	if n := h.calls("git.runStackedAction"); n != 1 {
		t.Fatalf("ran %d times", n)
	}
}

func TestCommitModelShowsWithoutAClick(t *testing.T) {
	h := openThread(t, threadSnap{})
	h.b.opts.OnConfig(json.RawMessage(longModel))
	h.b.reply["vcs.refreshStatus"] = commitStatus(dirtyTree)
	h.b.reply["server.getSettings"] = func(map[string]any) (any, error) {
		return json.RawMessage(`{"sourceControlWriterModelSelection":{"instanceId":"claude","model":"opus"}}`), nil
	}
	h.a.loadGitStatus(h.a.env(envID), project.WorkspaceRoot)
	h.settle()
	h.click("Show changes panel")
	h.shows("Claude Opus 5.6 with a long context")
}

// Picking a model saves it as the source control writer and closes only the
// picker: the commit area stays for the commit it was picked for.
func TestGitPanelPicksTheTextModel(t *testing.T) {
	h := commitThread(t, dirtyTree)
	gp := h.a.getGitPanel(h.a.env(envID))
	h.shows("Not set")
	h.click("Change model")
	h.snapshot("git-panel-models")
	h.withinWindow(h.width)
	h.click("Claude Opus 5.6 with a long context")
	patch, _ := h.b.last("server.updateSettings")["patch"].(map[string]any)
	sel, _ := patch["sourceControlWriterModelSelection"].(map[string]any)
	if sel["instanceId"] != "claude" || sel["model"] != "opus" {
		t.Fatalf("saved %v", patch)
	}
	if gp.textGenModelOpen.Peek() || !h.a.rightPanelOpen[h.a.gitPanelKey(h.a.env(envID))] || !h.tt.HasText("Claude Opus 5.6 with a long context") {
		t.Fatalf("picker open %v, texts %q", gp.textGenModelOpen.Peek(), h.tt.Texts())
	}

	h.b.reply["server.updateSettings"] = func(map[string]any) (any, error) {
		return nil, &rpc.FailError{Tag: "SettingsError", Message: "the disk is full"}
	}
	h.click("Change model")
	h.tt.ClickAt(h.item(func(a ui.AccessInfo) bool {
		return a.Role == ui.RoleButton && a.Name == "Claude Opus 5.6 with a long context"
	}))
	h.settle()
	h.shows("Model not saved: the disk is full")
}

func TestCommitMessageGrowsToFourLines(t *testing.T) {
	h := commitThread(t, dirtyTree)
	gp := h.a.getGitPanel(h.a.env(envID))
	height := func(text string) float32 {
		gp.commitMsg.Set(text)
		h.settle()
		field, ok := h.widget("Commit message")
		if !ok {
			t.Fatal("no field")
		}
		return field.Bounds.H
	}
	if got := height(""); got != 32 {
		t.Errorf("empty, it is %v high", got)
	}
	two, four, six := height("a\nb"), height("a\nb\nc\nd"), height("a\nb\nc\nd\ne\nf")
	if two <= 32 || four <= two || six != four {
		t.Errorf("2, 4 and 6 lines are %v, %v and %v high", two, four, six)
	}
}

func TestCommitAreaFitsAShortWindow(t *testing.T) {
	h := commitThread(t, dirtyTree)
	h.resize(700, 360)
	button, ok := h.widget("Commit & push")
	if !ok || button.Bounds.Y+button.Bounds.H > 360 {
		t.Fatalf("the button is at %v", button.Bounds)
	}
	h.shows("theme.go")
}

// A list that could not be read again says so, as the files shown are older.
func TestChangesSayWhenTheStatusReadFails(t *testing.T) {
	h := commitThread(t, dirtyTree)
	h.b.reply["vcs.refreshStatus"] = func(map[string]any) (any, error) {
		return nil, &rpc.FailError{Tag: "GitError", Message: "git is locked"}
	}
	h.a.loadGitStatus(h.a.env(envID), project.WorkspaceRoot)
	h.settle()
	h.shows("git is locked", "theme.go")
}

// The pictures are for looking at.
func TestCommitSnapshots(t *testing.T) {
	h := openThread(t, threadSnap{model: &state.ModelSelection{InstanceID: "claude", Model: "opus"}, items: []any{
		state.TurnItem{ID: "i1", Type: "user_message", Text: "Use the same palettes as the app itself"},
		reply("m1", 2, "Let me look at how the app's own palettes and their picker work.\n\nThe picker now offers the same nine choices. Three files changed, ready for you to review.", false),
	}})
	h.b.opts.OnConfig(json.RawMessage(longModel))
	h.b.reply["server.getSettings"] = func(map[string]any) (any, error) {
		return json.RawMessage(`{"sourceControlWriterModelSelection":{"instanceId":"claude","model":"opus"}}`), nil
	}
	h.b.reply["vcs.refreshStatus"] = commitStatus(dirtyTree)
	h.a.loadGitStatus(h.a.env(envID), project.WorkspaceRoot)
	h.settle()
	h.resize(1250, 700)
	h.click("Show changes panel")
	h.look("commit-changes")
	h.look("panel-changes")
	h.click("More commit actions")
	h.look("commit-menu")
	h.keys(0, ui.KeyEscape)
	h.settle()
	h.b.reply["git.runStackedAction"] = func(map[string]any) (any, error) {
		return nil, &rpc.FailError{Tag: "GitError", Message: "Push failed: the remote rejected improve/circuit-breaker because it has commits you do not have yet. Pull them first, then push again."}
	}
	h.click("Commit & push")
	h.look("commit-error")
	h.a.getGitPanel(h.a.env(envID)).actionErr = ""
	h.status(map[string]any{"aheadCount": 2})
	h.look("commit-push")
}
