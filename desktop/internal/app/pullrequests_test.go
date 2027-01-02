package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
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
	if !h.panelOn(panelPRs) {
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
	h.click("Back to list")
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
	pp.stateIdx.Set(3) // "merged"
	pp.entries = nil
	h.a.loadPRList(e, "p1")
	h.settle()
	if got := h.b.last("pullRequests.list"); got == nil || got["state"] != "merged" {
		t.Fatalf("filter did not requery merged: %v", got)
	}
}

// A fully-writable detail renders the conversation, comment box, review
// composer and the actions the viewer may run. The activity call feeds the
// conversation alongside the detail.
const prWritableDetail = `{
	"provider":"github",
	"capabilities":{"comment":true,"actions":["merge","close"],"mergeMethods":["squash","merge"],
		"review":{"inlineComment":true,"reply":true,"resolve":true,"verdicts":["approve","request-changes","comment"]}},
	"viewerPermissions":{"actions":["merge","close"],"comment":true,"verdicts":["approve","request-changes","comment"]},
	"projectId":"p1","projectTitle":"App","workspaceRoot":"/home/u/app","repository":"acme/app",
	"number":42,"title":"Add dark mode","body":"Adds a dark theme.","url":"https://github.com/acme/app/pull/42",
	"author":{"login":"ada","name":"Ada","avatarUrl":null},"state":"open","isDraft":false,
	"mergeability":"mergeable","additions":120,"deletions":12,"changedFiles":4,
	"headBranch":"feat/dark","baseBranch":"main","headSha":"abc1234",
	"createdAt":"2026-12-01T00:00:00.000Z","updatedAt":"2026-12-02T00:00:00.000Z","mergedAt":null,"closedAt":null,
	"reviewers":[{"login":"linus","name":"Linus","avatarUrl":null}],"labels":[],"checks":[],
	"mergeCapabilities":{"merge":true,"squash":true,"rebase":false}
}`

func TestPullRequestDetailWriteControls(t *testing.T) {
	h := openThread(t, threadSnap{})
	e := h.a.env(h.a.envID)

	h.b.reply["pullRequests.list"] = func(map[string]any) (any, error) {
		return json.RawMessage(`{"viewers":{},"providers":[{"host":"github.com","kind":"github","configured":true,"projectCount":1,"detail":null,"searchesOnHost":true}],
			"entries":[{"provider":"github","host":"github.com","projectId":"p1","repository":"acme/app","number":42,"title":"Add dark mode",
			"url":"https://github.com/acme/app/pull/42","author":{"login":"ada","name":"Ada"},"headBranch":"feat/dark","baseBranch":"main",
			"state":"open","isDraft":false,"additions":120,"deletions":12,"labels":[],"createdAt":"2026-12-01T00:00:00.000Z",
			"updatedAt":"2026-12-02T00:00:00.000Z","viewerReviewRequested":false,"reviewDecision":"review-required","checksState":"passing"}],
			"errors":[],"truncated":false,"nextCursors":{}}`), nil
	}
	h.b.reply["pullRequests.detail"] = func(map[string]any) (any, error) { return json.RawMessage(prWritableDetail), nil }
	h.b.reply["pullRequests.activity"] = func(map[string]any) (any, error) {
		return json.RawMessage(`{"commentCount":2,"commentsTruncated":false,"reviewThreads":[],"commits":[{"oid":"abc1234","messageHeadline":"Add theme","committedDate":"2026-12-01T00:00:00.000Z"}],
			"comments":[
				{"id":"c1","kind":"issue-comment","author":{"login":"ada","name":"Ada","avatarUrl":null},"body":"Thanks for the review!","createdAt":"2026-12-02T00:00:00.000Z","url":null,"path":null,"reviewState":null},
				{"id":"c2","kind":"review","author":{"login":"linus","name":"Linus","avatarUrl":null},"body":"LGTM","createdAt":"2026-12-02T01:00:00.000Z","url":null,"path":null,"reviewState":"approved"}
			]}`), nil
	}

	h.click("Pull requests")
	h.settle()
	h.click("Add dark mode")
	h.settle()

	pp := h.a.getPRPanel(e, "p1")
	if pp.activity == nil || len(pp.activity.Comments) != 2 {
		t.Fatalf("activity not loaded: %+v", pp.activity)
	}
	if got := h.b.last("pullRequests.activity"); got == nil || got["number"] != float64(42) {
		t.Fatalf("activity payload %v", got)
	}
	for _, want := range []string{"Conversation (2)", "Thanks for the review!", "LGTM", "approved", "Add a comment", "Comment", "Review", "Add a review", "Merge…", "Close"} {
		if !h.tt.HasText(want) {
			t.Fatalf("detail missing %q; texts %q", want, h.tt.Texts())
		}
	}
	h.snapshot("pr-detail-writable")

	// Opening the review composer reveals the offered verdicts.
	pp.reviewOpen = true
	h.settle()
	for _, want := range []string{"Approve", "Request changes"} {
		if !h.tt.HasText(want) {
			t.Fatalf("review composer missing %q; texts %q", want, h.tt.Texts())
		}
	}
}

// Comment, review and action writes send the PR's identity, the viewer's input
// and (for review/merge) the expected head SHA, then refresh the detail.
func TestPullRequestCommentReviewAndActions(t *testing.T) {
	h := openThread(t, threadSnap{})
	e := h.a.env(h.a.envID)
	pp := h.a.getPRPanel(e, "p1")
	pp.selected = &prListEntry{Host: "github.com", ProjectID: "p1", Repository: "acme/app", Number: 42}
	pp.detail = &prDetail{State: "open", HeadSha: "abc1234"}

	h.b.reply["pullRequests.comment"] = func(map[string]any) (any, error) { return json.RawMessage(`{}`), nil }
	h.b.reply["pullRequests.submitReview"] = func(map[string]any) (any, error) { return json.RawMessage(`{}`), nil }
	h.b.reply["pullRequests.runAction"] = func(map[string]any) (any, error) { return json.RawMessage(`{}`), nil }
	h.b.reply["pullRequests.detail"] = func(map[string]any) (any, error) { return json.RawMessage(prWritableDetail), nil }
	h.b.reply["pullRequests.activity"] = func(map[string]any) (any, error) {
		return json.RawMessage(`{"commentCount":0,"commentsTruncated":false,"reviewThreads":[],"commits":[],"comments":[]}`), nil
	}

	pp.commentDraft.Set("Nice work.")
	h.a.addPRComment(e, "p1", "Nice work.")
	h.settle()
	if got := h.b.last("pullRequests.comment"); got == nil || got["repository"] != "acme/app" || got["number"] != float64(42) || got["body"] != "Nice work." {
		t.Fatalf("comment payload %v", got)
	}
	if pp.commentDraft.Peek() != "" {
		t.Fatalf("comment draft should clear, got %q", pp.commentDraft.Peek())
	}
	if h.b.last("pullRequests.detail") == nil {
		t.Fatal("comment should refresh the detail")
	}

	h.a.submitPRReview(e, "p1", "approve", "LGTM")
	h.settle()
	got := h.b.last("pullRequests.submitReview")
	if got == nil || got["verdict"] != "approve" || got["body"] != "LGTM" || got["expectedHeadSha"] != "abc1234" {
		t.Fatalf("submitReview payload %v", got)
	}
	if cs, ok := got["comments"].([]any); !ok || len(cs) != 0 {
		t.Fatalf("submitReview comments should be empty: %v", got["comments"])
	}

	h.a.runPRAction(e, "p1", "merge", "squash")
	h.settle()
	if got := h.b.last("pullRequests.runAction"); got == nil || got["action"] != "merge" || got["mergeMethod"] != "squash" || got["expectedHeadSha"] != "abc1234" {
		t.Fatalf("merge payload %v", got)
	}

	h.a.runPRAction(e, "p1", "close", "")
	h.settle()
	got = h.b.last("pullRequests.runAction")
	if got == nil || got["action"] != "close" {
		t.Fatalf("close payload %v", got)
	}
	if _, has := got["mergeMethod"]; has {
		t.Fatalf("close should not send a merge method: %v", got)
	}
}

// listByFilter answers pullRequests.list with one entry titled after the state
// and author asked for, and filterOptions with one author, Ada.
func listByFilter(h *harness) {
	h.b.reply["pullRequests.list"] = func(p map[string]any) (any, error) {
		author := "anyone"
		if f, ok := p["filters"].(map[string]any); ok {
			author = f["author"].(string)
		}
		return map[string]any{"entries": []any{map[string]any{
			"projectId": "p1", "repository": "acme/app", "number": 1, "title": p["state"].(string) + " by " + author,
		}}}, nil
	}
	h.b.reply["pullRequests.filterOptions"] = func(map[string]any) (any, error) {
		return map[string]any{"authors": []any{map[string]any{"login": "ada", "name": "Ada"}}}, nil
	}
}

// Picking an author asks the server for that author's pull requests, and going
// back to Anyone drops the filter.
func TestPullRequestAuthorFilterSelectsAndClears(t *testing.T) {
	h := openThread(t, threadSnap{})
	listByFilter(h)
	h.click("Pull requests")
	for _, step := range []struct{ button, choice, want string }{
		{"Anyone", "Ada", "open by ada"},
		{"Ada", "Mine", "open by @me"},
		{"Mine", "Anyone", "open by anyone"},
	} {
		h.click(step.button)
		h.click(step.choice)
		if !h.tt.HasText(step.want) || !h.tt.HasText(step.choice) {
			t.Fatalf("after picking %s want %q in %q", step.choice, step.want, h.tt.Texts())
		}
	}
	if got := h.b.last("pullRequests.list"); got["filters"] != nil {
		t.Fatalf("Anyone still filters: %v", got)
	}
}

// The list always shows what the filter says, even when it changes while an
// earlier list is still loading and whichever reply comes back first.
func TestPullRequestListFollowsLatestFilter(t *testing.T) {
	click := func(h *harness, labels ...string) {
		t.Helper()
		for _, l := range labels {
			if l == "Merged" || l == "Open" {
				h.pick("State", l) // not h.filter, which delivers the replies
				continue
			}
			if err := h.tt.Click(l); err != nil { // not h.click, likewise
				t.Fatalf("click %q: %v; texts %q", l, err, h.tt.Texts())
			}
		}
	}
	for _, tc := range []struct {
		name   string
		clicks []string
		want   string
	}{
		{"author", []string{"Anyone", "Mine"}, "open by @me"},
		{"state", []string{"Merged"}, "merged by anyone"},
		{"there and back", []string{"Merged", "Open"}, "open by anyone"},
	} {
		for _, lateFirst := range []bool{false, true} {
			for _, firstFails := range []bool{false, true} {
				h := openThread(t, threadSnap{})
				listByFilter(h)
				answer := h.b.reply["pullRequests.list"]
				calls := 0
				h.b.reply["pullRequests.list"] = func(p map[string]any) (any, error) {
					if calls++; calls == 1 && firstFails {
						return nil, errors.New("boom")
					}
					return answer(p)
				}
				click(h, "Pull requests")
				click(h, tc.clicks...)
				if lateFirst {
					slices.Reverse(h.w.pending)
				}
				h.settle()
				pp := h.a.getPRPanel(h.a.env(h.a.envID), "p1")
				if !h.tt.HasText(tc.want) || pp.loading || pp.err != "" {
					t.Errorf("%s, newest reply first %v, first load fails %v: want %q, loading %v, err %q; texts %q",
						tc.name, lateFirst, firstFails, tc.want, pp.loading, pp.err, h.tt.Texts())
				}
			}
		}
	}
}

// Reopening the panel or pressing Refresh while the same list is loading waits
// for it instead of asking twice.
func TestPullRequestListDoesNotLoadTwice(t *testing.T) {
	h := openThread(t, threadSnap{})
	listByFilter(h)
	if err := h.tt.Click("Pull requests"); err != nil {
		t.Fatal(err)
	}
	if err := h.tt.Click("Refresh"); err != nil {
		t.Fatal(err)
	}
	count := func() (n int) {
		for _, s := range h.b.sent {
			if s.tag == "pullRequests.list" {
				n++
			}
		}
		return n
	}
	if n := count(); n != 1 {
		t.Fatalf("%d list requests while one is loading, want 1", n)
	}
	h.settle()
	h.click("Refresh")
	if n := count(); n != 2 {
		t.Fatalf("%d list requests after Refresh, want 2", n)
	}
}

// Going back from a pull request shows the list where it was left, and another
// filter's list from its top.
func TestPullRequestListKeepsItsPlace(t *testing.T) {
	h := openThread(t, threadSnap{})
	h.stale = true // a second view would take the list's scroll state over
	h.b.reply["pullRequests.list"] = func(map[string]any) (any, error) {
		var entries []any
		for i := range 60 {
			entries = append(entries, map[string]any{"projectId": "p1", "repository": "acme/app", "number": i, "title": fmt.Sprint("Change ", i)})
		}
		return map[string]any{"entries": entries}, nil
	}
	h.b.reply["pullRequests.detail"] = func(map[string]any) (any, error) { return json.RawMessage(prWritableDetail), nil }
	h.click("Pull requests")
	row, ok := h.tt.Find("Change 3")
	if !ok {
		t.Fatalf("no row; texts %q", h.tt.Texts())
	}
	h.tt.Scroll(ui.Point{X: row.X + 20, Y: row.Y + 5}, 0, 800)
	h.settle()
	left, ok := h.tt.Find("Change 25")
	if !ok {
		t.Fatalf("did not scroll; texts %q", h.tt.Texts())
	}
	h.click("Change 25")
	h.click("Back to list")
	if back, ok := h.tt.Find("Change 25"); !ok || back != left {
		t.Errorf("Change 25 is at %+v after Back, was at %+v", back, left)
	}
	h.filter("State", "Merged")
	if top, ok := h.tt.Find("Change 0"); !ok || top.Y != row.Y-3*(row.H+2) {
		t.Errorf("another filter starts at %+v, texts %q", top, h.tt.Texts())
	}
}

// A refresh, as after the user's own comment, shows what changed and leaves a
// review being written alone.
func TestPullRequestRefreshKeepsTheReviewBeingWritten(t *testing.T) {
	h := openThread(t, threadSnap{})
	listByFilter(h)
	detail := prWritableDetail
	h.b.reply["pullRequests.detail"] = func(map[string]any) (any, error) { return json.RawMessage(detail), nil }
	h.click("Pull requests")
	h.click("open by anyone")
	h.click("Add a review")
	h.click("Leave a review comment (optional)…")
	h.tt.Type("Looks ")
	h.settle()

	detail = strings.NewReplacer("Add dark mode", "Add night mode", `"checks":[]`,
		`"checks":[{"name":"build","status":"failure"},{"name":"build","status":"success"},{"name":"lint","placeholder":true}]`).Replace(detail)
	e := h.a.env(h.a.envID)
	h.a.refreshPRDetail(e, "p1")
	h.settle()
	h.tt.Type("good")
	h.settle()
	if got := h.a.getPRPanel(e, "p1").reviewBody.Peek(); got != "Looks good" {
		t.Errorf("the review reads %q", got)
	}
	builds := 0
	for _, text := range h.tt.Texts() {
		if text == "build" {
			builds++
		}
	}
	if builds != 2 || h.tt.HasText("lint") || !h.tt.HasText("#42") || !h.tt.HasText("Add night mode") {
		t.Errorf("want both build checks and the new title in %q", h.tt.Texts())
	}
}
