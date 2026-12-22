package app

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/fijar-lazuardy/fcode/desktop/internal/state"
)

// The thread header's buttons are the only way to the pull requests, issues,
// changes and thread actions with the mouse, so none may leave the window, nor
// may what is beside the title take all its room.
func TestThreadHeaderFitsItsPane(t *testing.T) {
	const longBranch = "feature/disbursement-for-merchants-with-several-settlement-accounts-and-a-long-tail"
	for _, tc := range []struct {
		name          string
		width         int
		title, branch string
		root          string
		minTitle      float32
		folder        bool
	}{
		{"wide", 1100, "Fix the bug", "main", "/home/u/app", 100, true},
		{"wide-long", 1100, "T " + longName, longBranch, "/srv/code/" + longBranch + "/" + longBranch, 80, true},
		{"medium-long", 760, "T " + longName, longBranch, "/srv/code/" + longBranch, 80, true},
		{"narrow", 480, "Fix the bug", "main", "/home/u/app", 25, false},
		{"narrow-long", 480, "T " + longName, longBranch, "/srv/code/" + longBranch, 25, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t, true, nil)
			h.b.reply["vcs.refreshStatus"] = func(map[string]any) (any, error) {
				return json.RawMessage(fmt.Sprintf(`{"isRepo":true,"refName":%q,"hasWorkingTreeChanges":true,"hasUpstream":true,"aheadCount":12,"workingTree":{"files":[]}}`, tc.branch)), nil
			}
			h.shell([]state.Project{{ID: "p1", Title: "App", WorkspaceRoot: tc.root}},
				[]state.ThreadSummary{{ID: "t1", ProjectID: "p1", Title: "Row", Status: "running"}}, 1)
			h.click("Row")
			h.b.push(t, state.SubscribeThreadRPC, map[string]any{"kind": "snapshot", "snapshotSequence": 1, "projection": map[string]any{
				"thread": map[string]any{"id": "t1", "title": tc.title}, "runs": []any{}, "attempts": []any{},
				"runtimeRequests": []any{}, "turnItems": []any{}, "visibleTurnItems": []any{},
			}})
			h.a.loadGitStatus(h.a.env(h.a.envID), tc.root)
			h.settle()
			h.tt.SetSize(tc.width, 760)
			h.settle()
			h.snapshot("header-" + tc.name)

			h.inOrder(float32(tc.width), tc.title, "Git operations", "Pull requests", "Issues", "Show changes panel", "Thread actions")
			if r, _ := h.tt.Find(tc.title); r.W < tc.minTitle {
				t.Errorf("the title has %v left, want at least %v", r.W, tc.minTitle)
			}
			if got := h.tt.HasText(shortenPath(tc.root)); got != tc.folder {
				t.Errorf("folder label shown %v, want %v", got, tc.folder)
			}
			for _, button := range []string{"Git operations", "Pull requests", "Issues", "Show changes panel", "Thread actions"} {
				if r, _ := h.tt.Find(button); r.W < 22 {
					t.Errorf("%q is squeezed to %v", button, r.W)
				}
			}
		})
	}
}
