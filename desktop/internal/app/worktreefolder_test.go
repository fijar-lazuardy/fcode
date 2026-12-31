package app

import (
	"testing"

	"github.com/fijar-lazuardy/lokal/desktop/internal/state"
)

// folders fails for a request about another folder than want, and returns the
// requests about it.
func (h *harness) folders(from int, want string) map[string]bool {
	h.t.Helper()
	seen := map[string]bool{}
	for _, s := range h.b.sent[from:] {
		cwd, ok := s.payload["cwd"].(string)
		if !ok {
			continue
		}
		if cwd != want {
			h.t.Errorf("%s asked about %q, want %q", s.tag, cwd, want)
		}
		seen[s.tag] = true
	}
	return seen
}

func worktreeThread(path *string) []state.ThreadSummary {
	return []state.ThreadSummary{{ID: "t1", ProjectID: "p1", Title: "Fix the bug", WorktreePath: path}}
}

func gitStatusOf(ref string) func(map[string]any) (any, error) {
	return func(map[string]any) (any, error) {
		return map[string]any{"isRepo": true, "refName": ref, "hasWorkingTreeChanges": true,
			"workingTree": map[string]any{"files": []any{map[string]any{"path": ref + ".go", "insertions": 1, "deletions": 0}}, "insertions": 1, "deletions": 0}}, nil
	}
}

// A commit made in the project's folder instead would take in someone else's work.
func TestAThreadsGitAndFilesAreThoseOfItsWorktree(t *testing.T) {
	h := newHarness(t, true, nil)
	h.b.reply["vcs.refreshStatus"] = gitStatusOf("fix")
	h.shell([]state.Project{project}, worktreeThread(ptr("/w/fix")), 1)
	h.click("Fix the bug")
	h.thread("t1", threadSnap{})
	h.shows("/w/fix")
	h.click("Show changes panel")
	h.click("Branch")
	h.click("Base branch")
	h.click("Files")
	h.click("Refresh")
	h.click("Git operations")
	h.click("Commit")
	h.click("Close")
	h.a.refs.composer.Focus()
	h.tt.Type("@main")
	h.stale = true // suggestions open as the user types, so a new view has none
	h.settle()
	seen := h.folders(0, "/w/fix")
	for _, tag := range []string{"vcs.refreshStatus", "review.getDiffPreview", "vcs.listRefs", "projects.listEntries", "git.runStackedAction", "projects.searchEntries"} {
		if !seen[tag] {
			t.Errorf("%s was not asked for: %v", tag, seen)
		}
	}
}

// The server makes the worktree after the thread, so its folder moves.
func TestThePanelFollowsAThreadIntoItsWorktree(t *testing.T) {
	h := newHarness(t, true, nil)
	h.b.reply["vcs.refreshStatus"] = gitStatusOf("main")
	h.shell([]state.Project{project}, worktreeThread(nil), 1)
	h.click("Fix the bug")
	h.thread("t1", threadSnap{})
	h.click("Show changes panel")
	h.shows("main.go")
	h.click("Git operations")
	h.tt.Click("Commit message")
	h.tt.Type("Keep this")
	h.settle()
	h.click("Close")

	before := len(h.b.sent)
	h.b.reply["vcs.refreshStatus"] = gitStatusOf("fix")
	h.shell([]state.Project{project}, worktreeThread(ptr("/w/fix")), 2)
	h.shows("fix.go")
	h.hides("main.go")
	h.folders(before, "/w/fix")
	h.click("Git operations")
	if got := h.a.getGitPanel(h.a.envs[0]).commitMsg.Peek(); got != "Keep this" {
		t.Errorf("the commit message became %q", got)
	}
}

// The panel is the open thread's, so another thread's menu opens that thread.
func TestChangesOfAnotherThreadOpenThatThread(t *testing.T) {
	h := newHarness(t, true, nil)
	h.b.reply["vcs.refreshStatus"] = gitStatusOf("main")
	h.shell([]state.Project{project}, append(worktreeThread(ptr("/w/fix")), state.ThreadSummary{ID: "t2", ProjectID: "p1", Title: "Other"}), 1)
	h.click("Other")
	h.menu("Fix the bug", "Show changes panel")
	h.at("t1")
	if !h.a.rightPanelOpen[h.a.gitPanelKey(h.a.envs[0])] || h.b.last("review.getDiffPreview")["cwd"] != "/w/fix" {
		t.Fatalf("asked about %v", h.b.last("review.getDiffPreview"))
	}
}
