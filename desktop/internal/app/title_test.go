package app

import (
	"testing"

	"github.com/fijar-lazuardy/fcode/desktop/internal/state"
)

func TestTitleFollowsNavigation(t *testing.T) {
	h := newHarness(t, true, nil)
	if got := h.titles[len(h.titles)-1]; got != "fcode" {
		t.Fatalf("start title %q", got)
	}
	h.shell([]state.Project{project}, []state.ThreadSummary{{ID: "t1", ProjectID: "p1", Title: "Fix login"}}, 1)
	h.click("Fix login")
	if got := h.titles[len(h.titles)-1]; got != "Fix login — fcode" {
		t.Fatalf("thread title %q", got)
	}
	h.click("Settings")
	if got := h.titles[len(h.titles)-1]; got != "Settings — fcode" {
		t.Fatalf("settings title %q", got)
	}
	h.click("Back")
	h.click("New thread")
	if got := h.titles[len(h.titles)-1]; got != "New thread in App — fcode" {
		t.Fatalf("new-thread title %q", got)
	}
	h.click("Add project")
	if got := h.titles[len(h.titles)-1]; got != "Add project — fcode" {
		t.Fatalf("add-project title %q", got)
	}
}

func TestTitleStatusMatchesTheSidebarPills(t *testing.T) {
	h := newHarness(t, true, nil)
	run := "r1"
	h.shell([]state.Project{project}, []state.ThreadSummary{
		{ID: "t1", ProjectID: "p1", Title: "Fix login", ActiveRunID: &run},
	}, 1)
	h.click("Fix login")
	if got := h.titles[len(h.titles)-1]; got != "Fix login (running) — fcode" {
		t.Fatalf("active run: %q", got)
	}
	// A pending request arrives while the run is still active: it wins, as in
	// the sidebar.
	h.shell([]state.Project{project}, []state.ThreadSummary{
		{ID: "t1", ProjectID: "p1", Title: "Fix login", ActiveRunID: &run, PendingRuntimeRequest: &state.PendingRequest{ID: "q1", Kind: "approval"}},
	}, 2)
	if got := h.titles[len(h.titles)-1]; got != "Fix login (needs you) — fcode" {
		t.Fatalf("pending request: %q", got)
	}
	h.shell([]state.Project{project}, []state.ThreadSummary{
		{ID: "t1", ProjectID: "p1", Title: "Fix login"},
	}, 3)
	if got := h.titles[len(h.titles)-1]; got != "Fix login — fcode" {
		t.Fatalf("finished: %q", got)
	}
}

func TestTitleUsesTheRenamedSnapshot(t *testing.T) {
	h := newHarness(t, true, nil)
	h.shell([]state.Project{project}, []state.ThreadSummary{{ID: "t1", ProjectID: "p1", Title: "Untitled task"}}, 1)
	h.click("Untitled task")
	// The thread stream regenerates the title server-side and only invalidates.
	h.thread("t1", threadSnap{})
	if got := h.titles[len(h.titles)-1]; got != "Fix the bug — fcode" {
		t.Fatalf("renamed snapshot: %q", got)
	}
}

func TestTitleOnlyChangesWhenTheTitleDoes(t *testing.T) {
	h := newHarness(t, true, nil)
	h.shell([]state.Project{project}, []state.ThreadSummary{{ID: "t1", ProjectID: "p1", Title: "Fix login"}}, 1)
	h.click("Fix login")
	h.settle()
	before := len(h.titles)
	h.tt.Frame()
	h.tt.Frame()
	h.tt.Frame()
	if len(h.titles) != before {
		t.Fatalf("redrew frames changed the title %d -> %d times", before, len(h.titles))
	}
}

func TestTitleFallsBackToUntitledOrPlain(t *testing.T) {
	h := newHarness(t, true, nil)
	h.shell([]state.Project{project}, []state.ThreadSummary{{ID: "t1", ProjectID: "p1"}}, 1)
	h.click("Untitled")
	if got := h.titles[len(h.titles)-1]; got != "Untitled — fcode" {
		t.Fatalf("empty summary title: %q", got)
	}
	// Selected but not in the shell (e.g. mid-reconnect): plain fcode, not
	// Untitled, so a reconnect does not flash a wrong name.
	h.a.threadID = "gone"
	h.a.page = pageThread
	h.settle()
	if got := h.titles[len(h.titles)-1]; got != "fcode" {
		t.Fatalf("unknown thread: %q", got)
	}
}
