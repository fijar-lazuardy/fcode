package app

import (
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/fcode/desktop/internal/auth"
	"github.com/fijar-lazuardy/fcode/desktop/internal/rpc"
	"github.com/fijar-lazuardy/fcode/desktop/internal/session"
	"github.com/fijar-lazuardy/fcode/desktop/internal/state"
)

func pickHarness(t *testing.T) (*harness, *fakeBackend) {
	t.Helper()
	h := newHarness(t, true, nil)
	box := h.b
	h.shell([]state.Project{project}, []state.ThreadSummary{
		{
			ID: "t1", ProjectID: "p1", Title: "Alpha", Status: "completed", UpdatedAt: "2026-12-04T10:00:00.000Z",
			LatestRunCompletedAt: ptr("2026-12-04T09:59:00.000Z"), LastVisitedAt: ptr("2026-12-01T10:00:00.000Z"),
		},
		{
			ID: "t2", ProjectID: "p1", Title: "Beta", Status: "completed", UpdatedAt: "2026-12-03T10:00:00.000Z",
			LatestRunCompletedAt: ptr("2026-12-03T09:59:00.000Z"), LastVisitedAt: ptr("2026-12-01T10:00:00.000Z"),
		},
	}, 1)

	h.b = &fakeBackend{reply: map[string]func(map[string]any) (any, error){}}
	h.a.addEnv(auth.Credential{EnvironmentID: "env-2", Label: "laptop", HTTPBase: "http://laptop:3773"})
	h.b.opts.OnState(session.State{Kind: session.Ready})
	h.shell([]state.Project{{ID: "p1", Title: "Site"}}, []state.ThreadSummary{
		{
			ID: "s1", ProjectID: "p1", Title: "Gamma", Status: "completed", UpdatedAt: "2026-12-04T11:00:00.000Z",
			LatestRunCompletedAt: ptr("2026-12-04T10:59:00.000Z"), LastVisitedAt: ptr("2026-12-04T11:00:00.000Z"),
		},
		{
			ID: "s2", ProjectID: "p1", Title: "Delta", Status: "completed", UpdatedAt: "2026-12-03T11:00:00.000Z",
			LatestRunCompletedAt: ptr("2026-12-03T10:59:00.000Z"), LastVisitedAt: ptr("2026-12-03T11:00:00.000Z"),
		},
	}, 1)
	laptop := h.b
	h.b = box
	return h, laptop
}

func clickWith(h *harness, mods ui.Modifiers, label string) {
	h.t.Helper()
	h.tt.HoldModifiers(mods)
	err := h.tt.Click(label)
	h.tt.HoldModifiers(0)
	if err != nil {
		h.t.Fatalf("click %q with mods %v: %v", label, mods, err)
	}
	h.settle()
}

func wantPicks(t *testing.T, h *harness, want ...string) {
	t.Helper()
	got := slices.Clone(h.a.picks.ids)
	slices.Sort(got)
	w := slices.Clone(want)
	slices.Sort(w)
	if !slices.Equal(got, w) {
		t.Fatalf("picks %v, want %v", h.a.picks.ids, want)
	}
}

func pickAction(h *harness, path ...string) {
	h.t.Helper()
	if err := h.tt.Click("Actions"); err != nil {
		h.t.Fatalf("open Actions menu: %v", err)
	}
	h.settle()
	if err := h.tt.ChooseMenuItem(path...); err != nil {
		h.t.Fatalf("choose %v: %v; menu %q", path, err, h.tt.Menu())
	}
	h.settle()
}

func TestMultiSelectToggleRangeClearAndPrune(t *testing.T) {
	h, laptop := pickHarness(t)
	h.wantOrder("thread|env-1|t1", "thread|env-1|t2", "thread|env-2|s1", "thread|env-2|s2")

	// Cmd-click toggles rows without opening them.
	clickWith(h, ui.Cmd, "Alpha")
	clickWith(h, ui.Cmd, "Gamma")
	wantPicks(t, h, "thread|env-1|t1", "thread|env-2|s1")
	h.shows("2 selected")
	if h.a.page == pageThread {
		t.Fatal("Cmd-click opened a thread instead of selecting it")
	}

	// Snapshot the bulk-selection action bar at normal and narrow sizes.
	h.snapshot("sidebar-picks")
	h.resize(480, 360)
	h.snapshot("sidebar-picks-narrow")
	h.resize(1100, 760)

	// Toggle off one row.
	clickWith(h, ui.Cmd, "Alpha")
	wantPicks(t, h, "thread|env-2|s1")
	h.shows("1 selected")

	// Escape clears selection.
	h.tt.Key(0, ui.KeyEscape)
	h.settle()
	wantPicks(t, h)
	h.hides("1 selected")

	// Shift-click builds a range from the open thread, and shortens it when moved closer.
	h.click("Alpha")
	clickWith(h, ui.Shift, "Delta")
	wantPicks(t, h, "thread|env-1|t1", "thread|env-1|t2", "thread|env-2|s1", "thread|env-2|s2")
	clickWith(h, ui.Shift, "Beta")
	wantPicks(t, h, "thread|env-1|t1", "thread|env-1|t2")

	// Clear button clears selection.
	h.click("Clear selection")
	wantPicks(t, h)

	// Shift-range plus pruning when another client deletes a selected thread.
	clickWith(h, ui.Cmd, "Beta")
	clickWith(h, ui.Shift, "Delta")
	wantPicks(t, h, "thread|env-1|t2", "thread|env-2|s1", "thread|env-2|s2")
	laptop.push(t, state.SubscribeShellRPC, map[string]any{"kind": "thread.removed", "sequence": 2, "threadId": "s1"})
	h.settle()
	wantPicks(t, h, "thread|env-1|t2", "thread|env-2|s2")

	// Switching filter clears selection.
	chooseFilter(h, "Unread")
	wantPicks(t, h)
}

func TestBulkActionsSpanMultipleServers(t *testing.T) {
	h, laptop := pickHarness(t)
	h.stale = true // Undo toasts differ from a fresh view

	// Bulk Mark as Read only targets the unread threads and sends opened: false with each UpdatedAt.
	clickWith(h, ui.Cmd, "Alpha")
	clickWith(h, ui.Cmd, "Beta")
	clickWith(h, ui.Cmd, "Gamma")
	pickAction(h, "Mark 2 Threads as Read")
	visit := h.b.lastOfType("thread.visit")
	if visit == nil || visit["opened"] != false || visit["visitedAt"] != "2026-12-03T10:00:00.000Z" {
		t.Fatalf("unexpected visit command: %v", visit)
	}
	if laptop.lastOfType("thread.visit") != nil {
		t.Fatalf("already-read thread on laptop received visit: %v", laptop.lastOfType("thread.visit"))
	}

	// Bulk Pin across two servers keeps top-to-bottom order via decreasing orderKey.
	clickWith(h, ui.Cmd, "Alpha")
	clickWith(h, ui.Cmd, "Gamma")
	pickAction(h, "Pin 2 Threads")
	boxPin := h.b.lastOfType("thread.pin")
	lapPin := laptop.lastOfType("thread.pin")
	if boxPin == nil || lapPin == nil {
		t.Fatalf("expected pin on both servers: box=%v laptop=%v", boxPin, lapPin)
	}
	bk, _ := boxPin["orderKey"].(string)
	lk, _ := lapPin["orderKey"].(string)
	if bk == "" || lk == "" || bk >= lk {
		t.Fatalf("expected box pin (%q) before laptop pin (%q) to preserve order", bk, lk)
	}

	// Bulk Delete asks for confirmation with both titles.
	clickWith(h, ui.Cmd, "Beta")
	clickWith(h, ui.Cmd, "Delta")
	pickAction(h, "Delete 2 Threads…")
	h.shows("Delete 2 threads?", "Delete “Beta” and “Delta”? This can't be undone.")
	h.click("Delete")
	if h.b.lastOfType("thread.delete")["threadId"] != "t2" || laptop.lastOfType("thread.delete")["threadId"] != "s2" {
		t.Fatalf("delete not dispatched to both servers: box=%v laptop=%v", h.b.lastOfType("thread.delete"), laptop.lastOfType("thread.delete"))
	}
}

func TestLotFailureTextGroupsReasonsAndKeepsFailedRowsSelected(t *testing.T) {
	h, laptop := pickHarness(t)
	h.stale = true

	// Test lotFailureText grouping and truncation ("N more").
	msg := lotFailureText("Not archived", []lotFailure{
		{lotThread: lotThread{ThreadSummary: state.ThreadSummary{Title: "One"}}, why: "Busy."},
		{lotThread: lotThread{ThreadSummary: state.ThreadSummary{Title: "Two"}}, why: "Busy."},
		{lotThread: lotThread{ThreadSummary: state.ThreadSummary{Title: "Three"}}, why: "Busy."},
		{lotThread: lotThread{ThreadSummary: state.ThreadSummary{Title: "Four"}}, why: "Busy."},
		{lotThread: lotThread{ThreadSummary: state.ThreadSummary{Title: "Five"}}, why: "Offline."},
	})
	want := "Not archived: “One”, “Two”, “Three” and 1 more. Busy.\nNot archived: “Five”. Offline."
	if msg != want {
		t.Fatalf("lotFailureText:\ngot:  %q\nwant: %q", msg, want)
	}

	// Archive Alpha (succeeds) and Gamma (fails): Gamma stays selected and error shows.
	laptop.reply["dispatch"] = func(map[string]any) (any, error) {
		return nil, &rpc.FailError{Tag: "OrchestrationError", Message: "Busy."}
	}
	clickWith(h, ui.Cmd, "Alpha")
	clickWith(h, ui.Cmd, "Gamma")
	pickAction(h, "Archive 2 Threads")
	h.shows("Not archived: “Gamma”. Busy.")
	h.shows("Archived “Alpha”")
	wantPicks(t, h, "thread|env-2|s1")
	h.shows("1 selected")
}

func TestBulkUndoToastReversesAllServersAndDropsOnLaterAction(t *testing.T) {
	h, laptop := pickHarness(t)
	h.stale = true

	clickWith(h, ui.Cmd, "Alpha")
	clickWith(h, ui.Cmd, "Gamma")
	pickAction(h, "Archive 2 Threads")
	h.shows("Archived 2 threads")
	h.shows("Undo")

	// Undo sends thread.unarchive to both servers.
	beforeBox, beforeLap := len(h.commands()), len(laptop.sent)
	h.click("Undo")
	if got := h.commands()[beforeBox:]; !slices.Equal(got, []string{"thread.unarchive"}) {
		t.Fatalf("box undo sent %v", got)
	}
	if len(laptop.sent) <= beforeLap || laptop.lastOfType("thread.unarchive") == nil {
		t.Fatalf("laptop did not receive thread.unarchive: %v", laptop.sent[beforeLap:])
	}
	h.hides("Undo")

	// A later action on one thread from the lot dismisses the lot undo toast.
	clickWith(h, ui.Cmd, "Alpha")
	clickWith(h, ui.Cmd, "Gamma")
	pickAction(h, "Archive 2 Threads")
	h.shows("Archived 2 threads")
	h.menu("Alpha", "Pin")
	h.hides("Undo")

	// A failed bulk undo reports the failure in the sidebar.
	clickWith(h, ui.Cmd, "Beta")
	clickWith(h, ui.Cmd, "Delta")
	pickAction(h, "Settle 2 Threads")
	h.shows("Settled 2 threads")
	laptop.reply["dispatch"] = func(map[string]any) (any, error) {
		return nil, &rpc.FailError{Tag: "OrchestrationError", Message: "Server read-only."}
	}
	h.click("Undo")
	if !strings.Contains(h.a.sidebarErr, "Not undone: “Delta”. Server read-only.") {
		t.Fatalf("sidebarErr %q", h.a.sidebarErr)
	}
}
