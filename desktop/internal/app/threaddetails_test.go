package app

import (
	"testing"

	"github.com/fijar-lazuardy/fcode/desktop/internal/rpc"
	"github.com/fijar-lazuardy/fcode/desktop/internal/state"
)

func detailsHarness(t *testing.T) *harness {
	h := newHarness(t, true, nil)
	h.config(claudeIs(limits(`{"id":"five_hour","kind":"session","label":"Session","usedPercent":40,"resetsAt":"2999-01-01T00:00:00Z"},
		{"id":"seven_day_opus","kind":"weekly","label":"Weekly · Opus","usedPercent":95,"resetsAt":"2999-01-01T00:00:00Z"}`)))
	pr := state.LinkedPR{Host: "github.com", Repository: "o/r", Number: 7, URL: "https://github.com/o/r/pull/7", Source: "manual"}
	h.shell([]state.Project{project}, []state.ThreadSummary{
		{ID: "t1", ProjectID: "p1", Title: "Fix the bug", Branch: ptr("fix"), CreatedAt: "2026-12-24T10:00:00Z", PullRequests: []state.LinkedPR{pr},
			Issues:  []state.LinkedIssue{{Tracker: "linear", Host: "linear.app", Scope: "ENG", Key: "ENG-1", URL: "https://linear.app/i/ENG-1", DisplayKey: "ENG-1", Title: "It breaks"}},
			Lineage: state.Lineage{ParentThreadID: "t0", RelationshipToParent: "fork"}},
		{ID: "t0", ProjectID: "p1", Title: "Where it began"},
		{ID: "t2", ProjectID: "p1", Title: "A question aside", Lineage: state.Lineage{ParentThreadID: "t1", SideChat: true}},
		{ID: "t4", ProjectID: "p1", Title: "Another way", Lineage: state.Lineage{ParentThreadID: "t1", RelationshipToParent: "fork"}},
		{ID: "t3", ProjectID: "p1", Title: "A helper", Lineage: state.Lineage{ParentThreadID: "t1", RelationshipToParent: "subagent"}},
	}, 1)
	h.click("Fix the bug")
	h.thread("t1", threadSnap{model: onClaude, extra: map[string]any{"providerTurns": []any{
		map[string]any{"id": "pt", "status": "completed", "providerThreadId": "x", "tokenUsage": map[string]any{"usedTokens": 45600, "maxTokens": 200000, "updatedAt": "2026-12-24T10:00:00Z"}},
	}}})
	h.click("Thread details")
	return h
}

func TestThreadDetails(t *testing.T) {
	h := detailsHarness(t)
	h.shows("46k of 200k", "Session", "60% left", "fix", project.WorkspaceRoot, "#7", "ENG-1 It breaks", "Where it began", "Forked from", "Another way", "Fork")
	h.hides("Weekly · Opus") // Haiku does not spend it
	if n := len(h.a.relatedThreads(h.a.envs[0])); n != 2 {
		t.Errorf("%d related threads: lists again what is above the message box", n)
	}
	h.snapshot("thread-details")
	h.click("Open ENG-1")
	h.click("Open #7")
	if got := h.tt.OpenedURLs(); len(got) != 2 || got[1] != "https://github.com/o/r/pull/7" {
		t.Fatalf("opened %q", got)
	}
	h.click("Open Another way")
	h.at("t4")
	h.hides("Related threads")
}

func TestLinkAndUnlink(t *testing.T) {
	h := detailsHarness(t)
	h.click("Pull request address")
	h.tt.Type("https://example.com/hello")
	h.settle()
	h.click("Link")
	h.shows("That is not the address of a pull request.")
	h.a.details.link.Set("https://github.com/o/r/pull/12/files?w=1")
	h.settle()
	h.click("Link")
	cmd := h.b.lastOfType("thread.pull-request.link")
	if cmd["host"] != "github.com" || cmd["repository"] != "o/r" || cmd["number"] != 12.0 || cmd["source"] != "manual" || cmd["threadId"] != "t1" {
		t.Fatalf("linked %v", cmd)
	}
	if h.a.details.link.Peek() != "" {
		t.Fatal("the address stays")
	}
	h.click("Unlink ENG-1 It breaks")
	if cmd := h.b.lastOfType("thread.issue.unlink"); cmd["key"] != "ENG-1" || cmd["scope"] != "ENG" {
		t.Fatalf("unlinked %v", cmd)
	}
	h.b.reply["dispatch"] = func(map[string]any) (any, error) {
		return nil, &rpc.FailError{Tag: "OrchestrationError", Message: "It is gone."}
	}
	h.click("Unlink #7")
	h.shows("It is gone.")
}

func TestPullRequestAddresses(t *testing.T) {
	for address, want := range map[string]string{
		"https://github.com/o/r/pull/12":                      "o/r",
		" http://git.box:3000/team/app/pulls/3 ":              "team/app",
		"https://gitlab.com/group/sub/app/-/merge_requests/9": "group/sub/app",
		"https://github.com/o/r/issues/12":                    "",
		"https://github.com/pull/12":                          "",
		"o/r#12":                                              "",
	} {
		if pr, ok := pullRequestAt(address); pr.Repository != want || ok != (want != "") {
			t.Errorf("%q: %+v", address, pr)
		}
	}
}
