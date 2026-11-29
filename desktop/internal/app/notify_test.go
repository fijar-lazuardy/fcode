package app

import (
	"slices"
	"testing"

	"github.com/fijar-lazuardy/fcode/desktop/internal/state"
)

func TestNotifications(t *testing.T) {
	h := newHarness(t, true, nil)
	run := "r1"
	request := &state.PendingRequest{ID: "q1", Kind: "approval"}
	thread := func(status string, runID *string, req *state.PendingRequest) state.ThreadSummary {
		return state.ThreadSummary{ID: "t1", ProjectID: "p1", Title: "Fix login", Status: status, ActiveRunID: runID, PendingRuntimeRequest: req}
	}
	other := state.ThreadSummary{ID: "t2", ProjectID: "p1", Title: "Docs", Status: "running", ActiveRunID: &run}

	// The first snapshot only says how things are, even with a request waiting.
	h.shell([]state.Project{project}, []state.ThreadSummary{thread("running", &run, request), other}, 1)
	if len(h.notes) != 0 || !slices.Equal(h.badges, []int{1}) {
		t.Fatalf("first snapshot: notes %q badges %v", h.notes, h.badges)
	}

	// One request answered and the next asked between two updates.
	h.shell([]state.Project{project}, []state.ThreadSummary{thread("running", &run, &state.PendingRequest{ID: "q2", Kind: "user_input"}), other}, 3)
	if !slices.Equal(h.notes, []string{"Fix login: The agent asked a question"}) || !slices.Equal(h.badges, []int{1}) {
		t.Fatalf("new request: notes %q badges %v", h.notes, h.badges)
	}

	h.shell([]state.Project{project}, []state.ThreadSummary{thread("completed", nil, nil), {ID: "t2", ProjectID: "p1", Title: "Docs", Status: "interrupted"}}, 4)
	if !slices.Equal(h.notes[1:], []string{"Fix login: Turn finished"}) || !slices.Equal(h.badges, []int{1, 0}) {
		t.Fatalf("finished (and an interrupted one): notes %q badges %v", h.notes, h.badges)
	}

	h.clicks[1]()
	h.settle()
	if h.a.page != pageThread || h.a.threadID != "t1" {
		t.Fatalf("click opened page %d thread %q", h.a.page, h.a.threadID)
	}

	h.focused = true
	h.shell([]state.Project{project}, []state.ThreadSummary{thread("running", &run, nil)}, 5)
	h.shell([]state.Project{project}, []state.ThreadSummary{thread("failed", nil, nil)}, 6)
	if len(h.notes) != 2 {
		t.Fatalf("focused window still notified: %q", h.notes)
	}
	h.focused = false
	h.shell([]state.Project{project}, []state.ThreadSummary{thread("running", &run, nil)}, 7)
	h.shell([]state.Project{project}, []state.ThreadSummary{thread("failed", nil, nil)}, 8)
	if h.notes[len(h.notes)-1] != "Fix login: Turn failed" {
		t.Fatalf("failed: notes %q", h.notes)
	}
}
