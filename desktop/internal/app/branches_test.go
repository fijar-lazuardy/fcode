package app

import (
	"testing"

	"github.com/fijar-lazuardy/lokal/desktop/internal/rpc"
	"github.com/fijar-lazuardy/lokal/desktop/internal/state"
)

func branchHarness(t *testing.T, others ...state.ThreadSummary) *harness {
	h := newHarness(t, true, nil)
	h.b.reply["vcs.refreshStatus"] = gitStatusOf("main")
	h.b.reply["vcs.listRefs"] = func(map[string]any) (any, error) {
		return map[string]any{"isRepo": true, "nextCursor": nil, "refs": []any{
			map[string]any{"name": "main", "current": true, "worktreePath": project.WorkspaceRoot},
			map[string]any{"name": "feature", "worktreePath": nil},
			map[string]any{"name": "busy", "worktreePath": "/w/busy"},
			map[string]any{"name": "origin/old", "isRemote": true, "worktreePath": nil},
		}}, nil
	}
	h.b.reply["vcs.switchRef"] = func(p map[string]any) (any, error) { return map[string]any{"refName": p["refName"]}, nil }
	h.b.reply["vcs.createRef"] = h.b.reply["vcs.switchRef"]
	h.shell([]state.Project{project}, append(worktreeThread(nil), others...), 1)
	h.click("Fix the bug")
	h.thread("t1", threadSnap{})
	h.click("Switch branch")
	return h
}

func (h *harness) usable(label string) bool {
	h.t.Helper()
	info, ok := h.tt.AccessNamed(label)
	if !ok {
		h.t.Fatalf("no %q in %q", label, h.tt.Texts())
	}
	return !info.Disabled
}

func TestSwitchBranch(t *testing.T) {
	h := branchHarness(t)
	h.shows("Uncommitted changes come along.", "In another worktree", "Remote")
	h.snapshot("branch-picker")
	if h.usable("busy") {
		t.Error("offers a branch another worktree has, which Git refuses")
	}
	h.b.reply["vcs.refreshStatus"] = gitStatusOf("feature")
	h.stale = true // the toast is the window's own state, which a new view lacks
	h.click("feature")
	if p := h.b.last("vcs.switchRef"); p["refName"] != "feature" || p["cwd"] != project.WorkspaceRoot {
		t.Fatalf("switched with %v", p)
	}
	if cmd := h.b.lastOfType("thread.metadata.update"); cmd["branch"] != "feature" || cmd["threadId"] != "t1" {
		t.Fatalf("the thread was told %v", cmd)
	}
	h.hides("Find a branch")
	h.shows("Switched to feature")
}

func TestARefusedSwitchChangesNothing(t *testing.T) {
	h := branchHarness(t)
	h.b.reply["vcs.switchRef"] = func(map[string]any) (any, error) {
		return nil, &rpc.FailError{Tag: "GitCommandError", Message: "Your local changes to a.go would be overwritten by checkout."}
	}
	h.click("feature")
	h.shows("Not switched: Your local changes to a.go would be overwritten", "main")
	if h.b.lastOfType("thread.metadata.update") != nil {
		t.Fatal("the thread was told of a switch that did not happen")
	}
}

func TestCreateABranch(t *testing.T) {
	h := branchHarness(t)
	h.tt.Type("my new idea")
	h.settle()
	h.hides("feature")
	h.stale = true // as above, for the toast
	h.click("Create “my-new-idea”")
	if p := h.b.last("vcs.createRef"); p["refName"] != "my-new-idea" || p["switchRef"] != true {
		t.Fatalf("created with %v", p)
	}
	h.shows("Switched to my-new-idea")
}

// Another thread's agent in the same folder would find its files changed.
func TestNoSwitchUnderAWorkingAgent(t *testing.T) {
	run := "r1"
	h := branchHarness(t, state.ThreadSummary{ID: "t2", ProjectID: "p1", Title: "Busy one", ActiveRunID: &run})
	h.shows("An agent is working in this folder.")
	if h.usable("feature") {
		t.Fatal("offers to switch")
	}
	// One in its own worktree is not in the way.
	h = branchHarness(t, state.ThreadSummary{ID: "t2", ProjectID: "p1", Title: "Busy one", ActiveRunID: &run, WorktreePath: ptr("/w/busy")})
	h.hides("An agent is working in this folder.")
	if !h.usable("feature") {
		t.Fatal("does not offer to switch")
	}
}
