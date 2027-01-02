package app

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/lokal/desktop/internal/auth"
	"github.com/fijar-lazuardy/lokal/desktop/internal/session"
	"github.com/fijar-lazuardy/lokal/desktop/internal/state"
)

func filterHarness(t *testing.T) (*harness, *fakeBackend) {
	t.Helper()
	h := newHarness(t, true, nil)
	box := h.b
	run1, run2 := "r1", "r2"
	h.shell([]state.Project{project}, []state.ThreadSummary{
		{
			ID: "t-wait", ProjectID: "p1", Title: "Needs approval", UpdatedAt: "2026-12-04T10:00:00.000Z",
			ActiveRunID: &run1, PendingRuntimeRequest: &state.PendingRequest{ID: "req-1", Kind: "approval"},
		},
		{
			ID: "t-run", ProjectID: "p1", Title: "Working away", UpdatedAt: "2026-12-03T10:00:00.000Z",
			ActiveRunID: &run2,
		},
		{
			ID: "t-unread", ProjectID: "p1", Title: "Unread reply", Status: "completed", UpdatedAt: "2026-12-02T10:00:00.000Z",
			LatestRunCompletedAt: ptr("2026-12-02T09:59:00.000Z"), LastVisitedAt: ptr("2026-12-01T10:00:00.000Z"),
		},
		{
			ID: "t-archived", ProjectID: "p1", Title: "Archived PR", UpdatedAt: "2026-12-05T10:00:00.000Z",
			ArchivedAt:        ptr("2026-12-05T10:00:00.000Z"),
			BranchPullRequest: &state.LinkedPR{Repository: "acme/app", Number: 9},
		},
		{
			ID: "t-child", ProjectID: "p1", Title: "Child running", UpdatedAt: "2026-12-05T10:00:00.000Z",
			ActiveRunID: ptr("r3"), Lineage: state.Lineage{ParentThreadID: "t-run", RelationshipToParent: "subagent"},
		},
	}, 1)

	h.b = &fakeBackend{reply: map[string]func(map[string]any) (any, error){}}
	h.a.addEnv(auth.Credential{EnvironmentID: "env-2", Label: "laptop", HTTPBase: "http://laptop:3773"})
	h.b.opts.OnState(session.State{Kind: session.Ready})
	h.shell([]state.Project{{ID: "p1", Title: "Site"}}, []state.ThreadSummary{
		{
			ID: "s-pr", ProjectID: "p1", Title: "Open PR fix", UpdatedAt: "2026-12-04T12:00:00.000Z",
			BranchPullRequest: &state.LinkedPR{Repository: "acme/site", Number: 42},
		},
		{
			ID: "s-plain", ProjectID: "p1", Title: "Plain chat", UpdatedAt: "2026-12-01T10:00:00.000Z",
		},
	}, 1)
	laptop := h.b
	h.b = box
	return h, laptop
}

func chooseFilter(h *harness, label string) {
	h.t.Helper()
	h.openMenu("Filter threads")
	if err := h.chooseItem(label); err != nil {
		h.t.Fatalf("choose filter %q: %v", label, err)
	}
}

func TestSidebarFiltersMatchAcrossServersAndHideArchivedAndChildren(t *testing.T) {
	h, _ := filterHarness(t)

	for _, tc := range []struct {
		filter string
		want   []string
	}{
		{"Needs you", []string{"thread|env-1|t-wait"}},
		{"Running", []string{"thread|env-1|t-run"}}, // excludes t-wait (needs you) and t-child
		{"Unread", []string{"thread|env-1|t-unread"}},
		{"Has a pull request", []string{"thread|env-2|s-pr"}}, // excludes t-archived
	} {
		t.Run(tc.filter, func(t *testing.T) {
			chooseFilter(h, tc.filter)
			h.wantOrder(tc.want...)
			h.shows("Clear filter: " + tc.filter)
			h.openMenu("Filter threads")
			if _, ok := h.menuEntry("Show archived", false); ok {
				t.Fatal("archived toggle shown while filtered")
			}
			h.closeMenu()
		})
	}

	chooseFilter(h, "Needs you")
	// The row's tooltip says its project and server.
	if !slices.ContainsFunc(h.tt.AccessAll(), func(a ui.AccessInfo) bool { return a.Description == "App · box" }) {
		t.Fatalf("no row names its project: %q", h.tt.Texts())
	}
	h.snapshot("sidebar-filter")
	h.resize(480, 360)
	h.snapshot("sidebar-filter-narrow")
}

func TestUnreadFilterAlsoCoversFailedRuns(t *testing.T) {
	h := newHarness(t, true, nil)
	seen := unreadFailed(state.ThreadSummary{ID: "t-seen", ProjectID: "p1", Title: "Broke before", UpdatedAt: "2026-12-01T10:00:00.000Z"})
	seen.LastVisitedAt = ptr("2026-12-02T10:00:00Z")
	h.shell([]state.Project{project}, []state.ThreadSummary{
		unreadFailed(state.ThreadSummary{ID: "t-failed", ProjectID: "p1", Title: "Broke", UpdatedAt: "2026-12-02T10:00:00.000Z"}),
		seen,
	}, 1)
	chooseFilter(h, "Unread")
	h.wantOrder("thread|env-1|t-failed")
}

func TestEmptyFilterShowsItsOwnMessage(t *testing.T) {
	for _, tc := range []struct {
		filter string
		none   string
	}{
		{"Needs you", "No thread needs you."},
		{"Running", "No thread is running."},
		{"Unread", "No thread is unread."},
		{"Has a pull request", "No thread has a pull request."},
	} {
		t.Run(tc.filter, func(t *testing.T) {
			h := newHarness(t, true, nil)
			h.shell([]state.Project{project}, []state.ThreadSummary{
				{ID: "t1", ProjectID: "p1", Title: "Quiet", UpdatedAt: "2026-12-01T10:00:00.000Z"},
			}, 1)
			chooseFilter(h, tc.filter)
			h.wantOrder()
			h.shows(tc.none)
		})
	}
}

func TestOpenThreadStaysVisibleAfterReadingItInUnreadFilter(t *testing.T) {
	h, _ := filterHarness(t)
	chooseFilter(h, "Unread")
	h.wantOrder("thread|env-1|t-unread")

	h.click("Unread reply")
	read := state.ThreadSummary{
		ID: "t-unread", ProjectID: "p1", Title: "Unread reply", Status: "completed",
		UpdatedAt:            "2026-12-02T10:00:00.000Z",
		LatestRunCompletedAt: ptr("2026-12-02T09:59:00.000Z"),
		LastVisitedAt:        ptr("2026-12-02T10:00:00.000Z"),
	}
	h.b.push(t, state.SubscribeShellRPC, map[string]any{"kind": "thread.updated", "sequence": 2, "location": "active", "thread": read})
	h.settle()
	h.wantOrder("thread|env-1|t-unread")

	// Switching to another thread drops the previously kept one.
	h.a.choose("thread|env-2|s-plain")
	h.settle()
	h.wantOrder()
	h.shows("No thread is unread.")

	// Clearing and re-applying Unread does not bring a read open thread back.
	h.a.choose("thread|env-1|t-unread")
	h.click("Clear filter: Unread")
	chooseFilter(h, "Unread")
	h.wantOrder()
	h.shows("No thread is unread.")
}

func TestFilterCanBeClearedFromBarMenuAndPalette(t *testing.T) {
	h, _ := filterHarness(t)

	// Bar button
	chooseFilter(h, "Running")
	h.wantOrder("thread|env-1|t-run")
	h.click("Clear filter: Running")
	if h.a.filter != nil || h.tt.HasText("Clear filter: Running") {
		t.Fatal("filter bar did not clear filter")
	}
	if len(h.a.threadOrder()) != 5 {
		t.Fatalf("expected all 5 listed threads after clearing, got %v", h.a.threadOrder())
	}

	// Filter menu "All threads"
	chooseFilter(h, "Unread")
	h.wantOrder("thread|env-1|t-unread")
	chooseFilter(h, "All threads")
	if h.a.filter != nil || len(h.a.threadOrder()) != 5 {
		t.Fatalf("menu did not clear filter: %v", h.a.filter)
	}

	// Command palette "Show all threads"
	h.tt.Key(ui.Cmd, ui.KeyK)
	h.settle()
	h.tt.Type("filter threads: needs you")
	h.tt.Key(0, ui.KeyEnter)
	h.settle()
	h.wantOrder("thread|env-1|t-wait")

	h.tt.Key(ui.Cmd, ui.KeyK)
	h.settle()
	h.tt.Type("show all threads")
	h.tt.Key(0, ui.KeyEnter)
	h.settle()
	if h.a.filter != nil || len(h.a.threadOrder()) != 5 {
		t.Fatalf("palette did not clear filter: %v", h.a.filter)
	}
}

func TestNextWaitingCyclesAcrossServersAndExplainsWhenDone(t *testing.T) {
	h, laptop := filterHarness(t)
	laptop.push(t, state.SubscribeShellRPC, map[string]any{
		"kind": "thread.updated", "sequence": 2, "location": "active",
		"thread": state.ThreadSummary{
			ID: "s-wait", ProjectID: "p1", Title: "Laptop waits", UpdatedAt: "2026-12-03T12:00:00.000Z",
			PendingRuntimeRequest: &state.PendingRequest{ID: "req-2", Kind: "user_input"},
		},
	})
	h.settle()

	h.a.RunCommand(CmdNextWaiting)
	h.settle()
	first := h.a.openRow
	h.a.RunCommand(CmdNextWaiting)
	h.settle()
	if h.a.openRow == first {
		t.Fatalf("did not advance past %s", first)
	}
	h.a.RunCommand(CmdNextWaiting)
	h.settle()
	if h.a.openRow != first {
		t.Fatalf("did not wrap back to %s, got %s", first, h.a.openRow)
	}

	// Only one waiting thread left while it is open.
	laptop.push(t, state.SubscribeShellRPC, map[string]any{
		"kind": "thread.updated", "sequence": 3, "location": "active",
		"thread": state.ThreadSummary{ID: "s-wait", ProjectID: "p1", Title: "Laptop waits", UpdatedAt: "2026-12-03T12:00:00.000Z"},
	})
	h.settle()
	if !slices.Equal(h.a.waiting(), []string{"thread|env-1|t-wait"}) {
		t.Fatalf("waiting %v", h.a.waiting())
	}
	h.a.choose("thread|env-1|t-wait")
	h.settle()
	h.stale = true // toast differs from a fresh view
	h.a.RunCommand(CmdNextWaiting)
	h.settle()
	h.shows("No other thread needs you.")
}
