package app

import (
	"encoding/json"
	"testing"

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
	t.Skip("PORT")
}
