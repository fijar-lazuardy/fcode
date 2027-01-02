package app

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/lokal/desktop/internal/session"
	"github.com/fijar-lazuardy/lokal/desktop/internal/state"
)

// The sidebar splits a project's threads into a Working group, the open threads,
// and a collapsed Settled group, and each row shows its branch and linked PR.
func TestSidebarGroupsAndRowMetadata(t *testing.T) {
	h := newHarness(t, true, nil)
	h.b.opts.OnConfig(json.RawMessage(twoModels))
	run := "r1"
	h.shell([]state.Project{project}, []state.ThreadSummary{
		{ID: "t1", ProjectID: "p1", Title: "Build feature", Status: "running", ActiveRunID: &run,
			ProviderInstanceID: "claude", Branch: ptr("feat/x"),
			BranchPullRequest: &state.LinkedPR{Repository: "acme/app", Number: 123, URL: "https://x/123"}},
		{ID: "t2", ProjectID: "p1", Title: "Read docs", ProviderInstanceID: "codex", Branch: ptr("main")},
		{ID: "t3", ProjectID: "p1", Title: "Old task", SettledAt: ptr("2026-11-28T10:00:00Z")},
	}, 1)

	for _, want := range []string{"Working", "Build feature", "feat/x", "#123", "Read docs", "main", "Settled"} {
		if !h.tt.HasText(want) {
			t.Fatalf("sidebar missing %q; texts %q", want, h.tt.Texts())
		}
	}

	// Settled is collapsed by default; its thread is hidden until expanded.
	if h.tt.HasText("Old task") {
		t.Fatal("settled thread shown while the Settled group is collapsed")
	}
	h.click("Settled")
	if !h.tt.HasText("Old task") {
		t.Fatalf("expanding Settled did not reveal the thread: %q", h.tt.Texts())
	}
	h.snapshot("sidebar-groups")

	// And it collapses again.
	h.click("Settled")
	if h.tt.HasText("Old task") {
		t.Fatal("Settled group did not collapse again")
	}
}

// At the default width a long branch gives way to the pull request number and
// the time, and a long title gives way to the pin and the status mark: those are
// what the user scans the sidebar for, so they stay whole and inside the row.
func TestSidebarRowsFitTheirWidth(t *testing.T) {
	h := newHarness(t, true, nil)
	h.b.opts.OnConfig(json.RawMessage(twoModels))
	const long = "Revive the disbursement flow for merchants with several settlement accounts"
	run, pinned := "r1", ptr("2026-11-28T10:00:00Z")
	ago := func(d int) string {
		return time.Now().Add(-time.Duration(d)*24*time.Hour - time.Hour).UTC().Format(time.RFC3339)
	}
	pr := func(n int) *state.LinkedPR { return &state.LinkedPR{Repository: "acme/app", Number: n} }
	h.shell([]state.Project{project}, []state.ThreadSummary{
		{ID: "t1", ProjectID: "p1", Title: "A " + long, UpdatedAt: ago(11), PinnedAt: pinned, SnoozedUntil: ptr("2999-01-01T00:00:00Z"), ActiveRunID: &run,
			Branch: ptr("improvement/revive-disbursement-flow"), BranchPullRequest: pr(3928)},
		{ID: "t2", ProjectID: "p1", Title: "B " + long, UpdatedAt: ago(12), PendingRuntimeRequest: &state.PendingRequest{},
			Branch: ptr("feature/kiosbank-disbursement"), BranchPullRequest: pr(3884)},
		{ID: "t3", ProjectID: "p1", Title: "C " + long, UpdatedAt: ago(13),
			Branch: ptr("feature/a-branch-without-a-pull-request")},
		{ID: "t4", ProjectID: "p1", Title: "D " + long, UpdatedAt: ago(14), BranchPullRequest: pr(3777)},
		{ID: "t5", ProjectID: "p1", Title: strings.Repeat("unbroken", 8), UpdatedAt: ago(15)},
		{ID: "t6", ProjectID: "p1", Title: "Short", UpdatedAt: ago(16), Branch: ptr("main"), BranchPullRequest: pr(12)},
		{ID: "t7", ProjectID: "p1", Title: "Tiny", UpdatedAt: ago(17),
			Branch: ptr("improvement/short-title-long-branch"), BranchPullRequest: pr(3929)},
	}, 1)
	h.snapshot("sidebar-long-rows")
	// The title's line ends in the age, at the row's edge.
	edge := h.a.sidebarWidth.Peek() - 16 // the list's and the row's padding
	for _, age := range []string{"11d", "12d", "13d", "14d", "15d", "16d", "17d"} {
		r, ok := h.tt.Find(age)
		if !ok || r.W == 0 || r.X+r.W != edge {
			t.Errorf("%q is at %+v, want it to end at %v", age, r, edge)
		}
	}
	// Each list is the line below a title, left to right.
	for _, line := range [][]string{
		{"Running", "improvement/revive-disbursement-flow", "#3928"},
		{"Needs you", "feature/kiosbank-disbursement", "#3884"},
		{"feature/a-branch-without-a-pull-request"},
		{"#3777"},
		{"main", "#12"},
		{"improvement/short-title-long-branch", "#3929"},
	} {
		h.inOrder(edge, line...)
	}
}

// A snooze ends by the clock, with no news from the server.
func TestSnoozedMarkGoesWhenTheTimePasses(t *testing.T) {
	h := newHarness(t, true, nil)
	until := time.Now().Add(300 * time.Millisecond)
	h.shell([]state.Project{project}, []state.ThreadSummary{{ID: "t1", ProjectID: "p1", Title: "Later", SnoozedUntil: ptr(until.UTC().Format(time.RFC3339Nano))}}, 1)
	if !h.tt.HasText("Snoozed") {
		t.Fatalf("not marked: %q", h.tt.Texts())
	}
	time.Sleep(time.Until(until) + 10*time.Millisecond)
	h.tt.Advance(31 * time.Second) // the view's own tick
	if h.tt.HasText("Snoozed") {
		t.Fatal("still marked snoozed")
	}
}

// The banner counts down only while it shows.
func TestOfflineCountdownStopsWithTheBanner(t *testing.T) {
	h := newHarness(t, true, nil)
	h.shell([]state.Project{project}, []state.ThreadSummary{{ID: "t1", ProjectID: "p1", Title: "Fix the bug"}}, 1)
	h.click("Fix the bug")
	h.b.opts.OnState(session.State{Kind: session.Offline, RetryAt: time.Now().Add(time.Minute)})
	h.settle()
	rev := h.a.rev.Peek()
	for range 3 {
		h.tt.Advance(1100 * time.Millisecond)
	}
	if h.a.rev.Peek() < rev+3 {
		t.Fatal("the countdown stands still")
	}
	h.b.opts.OnState(session.State{Kind: session.Ready})
	h.settle()
	rev = h.a.rev.Peek()
	for range 3 {
		h.tt.Advance(1100 * time.Millisecond)
	}
	if got := h.a.rev.Peek(); got != rev {
		t.Fatalf("%d updates after the banner went", got-rev)
	}
}

// What the keyboard is on survives the changes around it.
func TestSidebarKeepsTheFocus(t *testing.T) {
	h := newHarness(t, true, nil)
	archived := ptr("2026-11-27T10:00:00Z")
	run := "r1"
	threads := []state.ThreadSummary{
		{ID: "t1", ProjectID: "p1", Title: "One", UpdatedAt: "2026-11-28T10:00:00Z"},
		{ID: "t2", ProjectID: "p1", Title: "Two", UpdatedAt: "2026-11-27T10:00:00Z"},
		{ID: "t3", ProjectID: "p1", Title: "Shelved", ArchivedAt: archived},
	}
	h.shell([]state.Project{project}, threads, 1)

	h.menu("Two", "Rename")
	h.tt.Type(" and more")
	threads[1].ActiveRunID, threads[1].UpdatedAt = &run, "2026-11-29T10:00:00Z" // moves to Working, above One
	h.shell([]state.Project{project}, threads, 2)
	if !h.tt.Focused("Thread title") || h.a.rename.title.Peek() != "Two and more" {
		t.Fatalf("the rename lost the focus or its text: %q", h.a.rename.title.Peek())
	}
	h.tt.Key(0, ui.KeyEscape)
	h.settle()
	if h.a.rename.id != "" {
		t.Fatal("Escape did not end the rename")
	}

	// "Show archived" is in the filter menu, by keyboard too.
	for range 40 {
		if h.tt.Focused("Filter threads") {
			break
		}
		h.tt.Key(0, ui.KeyTab)
	}
	h.tt.Key(0, ui.KeySpace)
	h.settle()
	if err := h.chooseItem("Show archived"); err != nil {
		t.Fatal(err)
	}
	if !h.tt.HasText("Shelved") || !h.tt.Focused("Filter threads") {
		t.Fatalf("archived %v, filter focused %v: %q", h.a.showArchived, h.tt.Focused("Filter threads"), h.tt.Texts())
	}
}

func TestPickingAThreadDoesNotMoveTheRowsBelow(t *testing.T) {
	h := newHarness(t, true, nil)
	h.shell([]state.Project{project}, []state.ThreadSummary{{ID: "t1", ProjectID: "p1", Title: "Fix the bug"}, {ID: "t2", ProjectID: "p1", Title: "Other"}}, 1)
	places := func() (first, second ui.Rect) {
		first, _ = h.tt.Find("Fix the bug")
		second, _ = h.tt.Find("Other")
		return first, second
	}
	first, second := places()
	name := "Fix the bug"
	if second.Y < first.Y {
		name = "Other"
	}
	h.click(name)
	if f, s := places(); f != first || s != second {
		t.Fatalf("rows went from %v and %v to %v and %v", first, second, f, s)
	}
	h.snapshot("sidebar-picked")
}
