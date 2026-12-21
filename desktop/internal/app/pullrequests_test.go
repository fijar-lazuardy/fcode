package app

import (
	"encoding/json"
	"testing"
)

// The PR browser must list a project's pull requests from the server's
// source-control provider (so the open-by-default filter asks for "open"),
// render each entry, and open one into a detail view that names its reviewers
// and checks. These are read-only reads; linking happens server-side on PR
// creation.
func TestPullRequestBrowserListsAndOpensDetail(t *testing.T) {
	h := openThread(t, threadSnap{})
	e := h.a.env(h.a.envID)

	h.b.reply["pullRequests.list"] = func(map[string]any) (any, error) {
		return json.RawMessage(`{
			"viewers":{},
			"providers":[{"host":"github.com","kind":"github","configured":true,"projectCount":1,"detail":null,"searchesOnHost":true}],
			"entries":[{
				"provider":"github","host":"github.com","projectId":"p1","repository":"acme/app",
				"number":42,"title":"Add dark mode","url":"https://github.com/acme/app/pull/42",
				"author":{"login":"ada","name":"Ada"},"headBranch":"feat/dark","baseBranch":"main",
				"state":"open","isDraft":false,"additions":120,"deletions":12,"labels":[],
				"createdAt":"2026-12-01T00:00:00.000Z","updatedAt":"2026-12-02T00:00:00.000Z",
				"viewerReviewRequested":false,"reviewDecision":"review-required","checksState":"passing"
			}],
			"errors":[],"truncated":false,"nextCursors":{}
		}`), nil
	}
	h.b.reply["pullRequests.detail"] = func(map[string]any) (any, error) {
		return json.RawMessage(`{
			"provider":"github","capabilities":{},"viewerPermissions":{},
			"projectId":"p1","projectTitle":"App","workspaceRoot":"/home/u/app","repository":"acme/app",
			"number":42,"title":"Add dark mode","body":"Adds a dark theme.","url":"https://github.com/acme/app/pull/42",
			"author":{"login":"ada","name":"Ada","avatarUrl":null},"state":"open","isDraft":false,
			"mergeability":"mergeable","additions":120,"deletions":12,"changedFiles":4,
			"headBranch":"feat/dark","baseBranch":"main",
			"createdAt":"2026-12-01T00:00:00.000Z","updatedAt":"2026-12-02T00:00:00.000Z",
			"mergedAt":null,"closedAt":null,
			"reviewers":[{"login":"linus","name":"Linus","avatarUrl":null}],
			"labels":[{"name":"ui","color":"ff8800","description":null}],
			"checks":[{"name":"build","status":"success","description":null,"url":null}],
			"mergeCapabilities":{}
		}`), nil
	}

	h.click("Pull requests")
	h.settle()

	pp := h.a.getPRPanel(e, "p1")
	if !pp.open {
		t.Fatal("PR popover did not open")
	}
	if got := h.b.last("pullRequests.list"); got == nil || got["state"] != "open" || got["projectId"] != "p1" {
		t.Fatalf("list payload %v", got)
	}
	if !h.tt.HasText("Add dark mode") || !h.tt.HasText("#42") {
		t.Fatalf("list did not render the PR: %q", h.tt.Texts())
	}
	h.snapshot("pr-list")

	h.click("Add dark mode")
	h.settle()

	if got := h.b.last("pullRequests.detail"); got == nil || got["repository"] != "acme/app" || got["number"] != float64(42) || got["host"] != "github.com" {
		t.Fatalf("detail payload %v", got)
	}
	if pp.detail == nil {
		t.Fatalf("detail not loaded: err %q", pp.detailErr)
	}
	if !h.tt.HasText("Reviewers") || !h.tt.HasText("Linus") {
		t.Fatalf("detail missing reviewers: %q", h.tt.Texts())
	}
	if !h.tt.HasText("Checks") || !h.tt.HasText("build") {
		t.Fatalf("detail missing checks: %q", h.tt.Texts())
	}
	if !h.tt.HasText("feat/dark → main") {
		t.Fatalf("detail missing branches: %q", h.tt.Texts())
	}
	h.snapshot("pr-detail")

	// Back returns to the list without re-fetching.
	h.click("Back")
	h.settle()
	if pp.selected != nil {
		t.Fatal("Back did not return to the list")
	}
}

// Switching the state filter re-queries the server for that state.
func TestPullRequestFilterRequeries(t *testing.T) {
	h := openThread(t, threadSnap{})
	e := h.a.env(h.a.envID)
	h.b.reply["pullRequests.list"] = func(map[string]any) (any, error) {
		return json.RawMessage(`{"viewers":{},"providers":[],"entries":[],"errors":[],"truncated":false,"nextCursors":{}}`), nil
	}

	h.click("Pull requests")
	h.settle()

	pp := h.a.getPRPanel(e, "p1")
	pp.stateIdx = 3 // "merged"
	pp.entries = nil
	pp.loadState = ""
	h.a.loadPRList(e, "p1")
	h.settle()
	if got := h.b.last("pullRequests.list"); got == nil || got["state"] != "merged" {
		t.Fatalf("filter did not requery merged: %v", got)
	}
}
