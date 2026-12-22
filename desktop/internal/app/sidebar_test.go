package app

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/fijar-lazuardy/fcode/desktop/internal/state"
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
		{ID: "t1", ProjectID: "p1", Title: "A " + long, UpdatedAt: ago(11), PinnedAt: pinned, ActiveRunID: &run,
			Branch: ptr("improvement/revive-disbursement-flow"), BranchPullRequest: pr(3928)},
		{ID: "t2", ProjectID: "p1", Title: "B " + long, UpdatedAt: ago(12), PendingRuntimeRequest: &state.PendingRequest{},
			Branch: ptr("feature/kiosbank-disbursement"), BranchPullRequest: pr(3884)},
		{ID: "t3", ProjectID: "p1", Title: "C " + long, UpdatedAt: ago(13), PinnedAt: pinned,
			Branch: ptr("feature/a-branch-without-a-pull-request")},
		{ID: "t4", ProjectID: "p1", Title: "D " + long, UpdatedAt: ago(14), BranchPullRequest: pr(3777)},
		{ID: "t5", ProjectID: "p1", Title: strings.Repeat("unbroken", 8), UpdatedAt: ago(15)},
		{ID: "t6", ProjectID: "p1", Title: "Short", UpdatedAt: ago(16), Branch: ptr("main"), BranchPullRequest: pr(12)},
		{ID: "t7", ProjectID: "p1", Title: "Tiny", UpdatedAt: ago(17),
			Branch: ptr("improvement/short-title-long-branch"), BranchPullRequest: pr(3929)},
	}, 1)
	h.snapshot("sidebar-long-rows")
	// Each list is one line of a row, left to right.
	for _, line := range [][]string{
		{"Pinned", "running"},
		{"improvement/revive-disbursement-flow", "#3928", "11d"},
		{"needs you"},
		{"feature/kiosbank-disbursement", "#3884", "12d"},
		{"feature/a-branch-without-a-pull-request", "13d"},
		{"#3777", "14d"},
		{"15d"},
		{"main", "#12", "16d"},
		{"improvement/short-title-long-branch", "#3929", "17d"},
	} {
		var end float32
		for _, text := range line {
			r, ok := h.tt.Find(text)
			if !ok || r.W == 0 {
				t.Errorf("%q is not shown: %+v", text, r)
			}
			if r.X < end {
				t.Errorf("%q starts at %v, over what ends at %v", text, r.X, end)
			}
			end = r.X + r.W
		}
		if want := h.a.sidebarWidth - 18; end != want { // the list's and the row's padding
			t.Errorf("%q ends at %v, want the row's edge at %v", line[len(line)-1], end, want)
		}
	}
}
