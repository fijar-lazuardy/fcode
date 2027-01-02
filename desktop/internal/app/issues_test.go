package app

import (
	"encoding/json"
	"errors"
	"slices"
	"testing"
)

// The issue browser lists a project's issues from the server's issue service
// (open by default), renders each entry, and opens one into a detail view with
// its body, comments and activity. Reads only; writing comes later.
func TestIssueBrowserListsAndOpensDetail(t *testing.T) {
	h := openThread(t, threadSnap{})
	e := h.a.env(h.a.envID)

	h.b.reply["issues.list"] = func(map[string]any) (any, error) {
		return json.RawMessage(`{
			"viewers":{},
			"trackers":[{"tracker":"jira","host":"acme.atlassian.net","projectCount":1,"capabilities":null,"configured":true,"detail":null}],
			"entries":[{
				"tracker":"jira","host":"acme.atlassian.net","scope":"ENG","key":"ENG-7","displayKey":"ENG-7",
				"title":"Login button misaligned","url":"https://acme.atlassian.net/browse/ENG-7",
				"author":{"login":"a1","name":"Ada"},
				"state":{"category":"open","name":"In Progress"},
				"createdAt":"2026-12-01T00:00:00.000Z","updatedAt":"2026-12-02T00:00:00.000Z","closedAt":null,
				"assignees":[{"login":"a2","name":"Linus"}],
				"labels":[{"name":"ui","color":"ff8800"}],
				"commentCount":2,"projectId":"p1","projectTitle":"App"
			}],
			"errors":[],"nextCursors":{}
		}`), nil
	}
	h.b.reply["issues.detail"] = func(map[string]any) (any, error) {
		return json.RawMessage(`{
			"tracker":"jira","host":"acme.atlassian.net","scope":"ENG","key":"ENG-7","displayKey":"ENG-7",
			"title":"Login button misaligned","url":"https://acme.atlassian.net/browse/ENG-7",
			"author":{"login":"a1","name":"Ada","avatarUrl":null},
			"state":{"category":"open","name":"In Progress"},
			"createdAt":"2026-12-01T00:00:00.000Z","updatedAt":"2026-12-02T00:00:00.000Z","closedAt":null,
			"assignees":[{"login":"a2","name":"Linus","avatarUrl":null}],
			"labels":[{"name":"ui","color":"ff8800"}],
			"projectId":"p1","projectTitle":"App","writable":true,
			"capabilities":{"create":true,"edit":true,"comment":true,"labels":true,"assignees":true,"reactions":false,"templates":false,"linkedPullRequests":false,"events":true,"search":true},
			"viewerPermissions":{"setState":true,"comment":true,"edit":true,"labels":true,"assignees":true},
			"states":[{"category":"open","name":"In Progress"},{"category":"closed","name":"Done","closeReason":"done"}],
			"viewer":"a1","body":"The button is off by a few pixels.",
			"comments":[{"id":"c1","author":{"login":"a2","name":"Linus","avatarUrl":null},"body":"Looking into it.","createdAt":"2026-12-02T00:00:00.000Z","url":null}],
			"commentsCursor":null,
			"events":[{"id":"ev1","kind":"state-changed","actor":{"login":"a1","name":"Ada","avatarUrl":null},"createdAt":"2026-12-02T00:00:00.000Z","detail":"In Progress"}],
			"linkedPullRequests":[]
		}`), nil
	}

	h.click("Issues")
	h.settle()

	ip := h.a.getIssuePanel(e, "p1")
	if !h.panelOn(panelIssues) {
		t.Fatal("issue popover did not open")
	}
	if got := h.b.last("issues.list"); got == nil || got["state"] != "open" || got["projectId"] != "p1" || got["involvement"] != "all" {
		t.Fatalf("list payload %v", got)
	}
	if !h.tt.HasText("Login button misaligned") || !h.tt.HasText("ENG-7") {
		t.Fatalf("list did not render the issue: %q", h.tt.Texts())
	}
	h.snapshot("issue-list")

	h.click("Login button misaligned")
	h.settle()

	if got := h.b.last("issues.detail"); got == nil || got["tracker"] != "jira" || got["scope"] != "ENG" || got["key"] != "ENG-7" || got["host"] != "acme.atlassian.net" {
		t.Fatalf("detail payload %v", got)
	}
	if ip.detail == nil {
		t.Fatalf("detail not loaded: err %q", ip.detailErr)
	}
	if !h.tt.HasText("Description") || !h.tt.HasText("The button is off by a few pixels.") {
		t.Fatalf("detail missing body: %q", h.tt.Texts())
	}
	if !h.tt.HasText("Assigned to") || !h.tt.HasText("Linus") {
		t.Fatalf("detail missing assignees: %q", h.tt.Texts())
	}
	if !h.tt.HasText("Comments (1)") || !h.tt.HasText("Looking into it.") {
		t.Fatalf("detail missing comments: %q", h.tt.Texts())
	}
	if !h.tt.HasText("Ada changed status to In Progress") {
		t.Fatalf("detail missing activity: %q", h.tt.Texts())
	}
	h.snapshot("issue-detail")

	h.click("Back to list")
	h.settle()
	if ip.selected != nil {
		t.Fatal("Back did not return to the list")
	}
}

// Switching the involvement filter re-queries the server for that involvement.
func TestIssueInvolvementFilterRequeries(t *testing.T) {
	h := openThread(t, threadSnap{})
	e := h.a.env(h.a.envID)
	h.b.reply["issues.list"] = func(map[string]any) (any, error) {
		return json.RawMessage(`{"viewers":{},"trackers":[],"entries":[],"errors":[],"nextCursors":{}}`), nil
	}

	h.click("Issues")
	h.settle()

	ip := h.a.getIssuePanel(e, "p1")
	ip.involvementIdx.Set(1) // "assigned"
	ip.entries = nil
	h.a.loadIssueList(e, "p1")
	h.settle()
	if got := h.b.last("issues.list"); got == nil || got["involvement"] != "assigned" {
		t.Fatalf("filter did not requery assigned: %v", got)
	}
}

// Commenting and changing state on the open issue send the issue's ref plus the
// new content, then re-read the issue so the change shows.
func TestIssueCommentAndSetState(t *testing.T) {
	h := openThread(t, threadSnap{})
	e := h.a.env(h.a.envID)
	ip := h.a.getIssuePanel(e, "p1")
	ip.selected = &issueListEntry{
		Tracker: "jira", Host: "acme.atlassian.net", Scope: "ENG", Key: "ENG-7",
		DisplayKey: "ENG-7", Title: "Login button misaligned", ProjectID: "p1",
	}
	h.b.reply["issues.comment"] = func(map[string]any) (any, error) { return json.RawMessage(`{}`), nil }
	h.b.reply["issues.setState"] = func(map[string]any) (any, error) { return json.RawMessage(`{}`), nil }
	h.b.reply["issues.detail"] = func(map[string]any) (any, error) {
		return json.RawMessage(`{"tracker":"jira","host":"acme.atlassian.net","scope":"ENG","key":"ENG-7","displayKey":"ENG-7","title":"x","url":"","author":null,"state":{"category":"open","name":"In Progress"},"assignees":[],"labels":[],"projectId":"p1","projectTitle":"App","writable":true,"capabilities":{"create":true,"edit":true,"comment":true,"labels":true,"assignees":true,"reactions":false,"templates":false,"linkedPullRequests":false,"events":true,"search":true},"viewerPermissions":{"setState":true,"comment":true,"edit":true,"labels":true,"assignees":true},"states":[{"category":"open","name":"In Progress"},{"category":"closed","name":"Done","closeReason":"done"}],"viewer":"a1","body":"","comments":[],"commentsCursor":null,"events":[],"linkedPullRequests":[]}`), nil
	}

	ip.commentDraft.Set("Looks good, shipping.")
	h.a.addIssueComment(e, "p1", "Looks good, shipping.")
	h.settle()
	got := h.b.last("issues.comment")
	if got == nil || got["tracker"] != "jira" || got["key"] != "ENG-7" || got["body"] != "Looks good, shipping." {
		t.Fatalf("comment payload %v", got)
	}
	if got := ip.commentDraft.Peek(); got != "" {
		t.Fatalf("comment draft should clear after posting, got %q", got)
	}
	if h.b.last("issues.detail") == nil {
		t.Fatal("comment should refresh the issue detail")
	}

	h.a.setIssueState(e, "p1", "Done")
	h.settle()
	if got := h.b.last("issues.setState"); got == nil || got["key"] != "ENG-7" || got["state"] != "Done" {
		t.Fatalf("setState payload %v", got)
	}
}

// Editing fields sends only the changed fields via issues.update; the candidate
// reader populates the scope's labels and assignable people.
func TestIssueEditFieldsAndCandidates(t *testing.T) {
	h := openThread(t, threadSnap{})
	e := h.a.env(h.a.envID)
	ip := h.a.getIssuePanel(e, "p1")
	ip.selected = &issueListEntry{
		Tracker: "jira", Host: "acme.atlassian.net", Scope: "ENG", Key: "ENG-7",
		DisplayKey: "ENG-7", ProjectID: "p1",
	}
	h.b.reply["issues.update"] = func(map[string]any) (any, error) { return json.RawMessage(`{}`), nil }
	h.b.reply["issues.detail"] = func(map[string]any) (any, error) {
		return json.RawMessage(`{"tracker":"jira","host":"acme.atlassian.net","scope":"ENG","key":"ENG-7","displayKey":"ENG-7","title":"x","url":"","author":null,"state":{"category":"open","name":"Open"},"assignees":[],"labels":[],"projectId":"p1","projectTitle":"App","writable":true,"capabilities":{"create":true,"edit":true,"comment":true,"labels":true,"assignees":true,"reactions":false,"templates":false,"linkedPullRequests":false,"events":true,"search":true},"viewerPermissions":{"setState":true,"comment":true,"edit":true,"labels":true,"assignees":true},"states":[],"viewer":"a1","body":"","comments":[],"commentsCursor":null,"events":[],"linkedPullRequests":[]}`), nil
	}
	h.b.reply["issues.candidates"] = func(map[string]any) (any, error) {
		return json.RawMessage(`{"labels":[{"name":"ui","color":"ff8800","description":null},{"name":"bug","color":null,"description":null}],"assignees":[{"login":"a2","name":"Linus","avatarUrl":null,"id":"acc-2"}],"truncated":false}`), nil
	}

	// Title + body edit.
	h.a.updateIssue(e, "p1", map[string]any{"title": "Renamed", "body": "New body."}, nil)
	h.settle()
	if got := h.b.last("issues.update"); got == nil || got["key"] != "ENG-7" || got["title"] != "Renamed" || got["body"] != "New body." {
		t.Fatalf("update payload %v", got)
	}

	// Candidates populate the pickers.
	h.a.loadIssueCandidates(e, "p1")
	h.settle()
	if got := h.b.last("issues.candidates"); got == nil || got["tracker"] != "jira" || got["scope"] != "ENG" {
		t.Fatalf("candidates payload %v", got)
	}
	if ip.candidates == nil || len(ip.candidates.Labels) != 2 || len(ip.candidates.Assignees) != 1 {
		t.Fatalf("candidates not stored: %+v", ip.candidates)
	}
	if ip.candidates.Assignees[0].ID != "acc-2" {
		t.Fatalf("assignee id not parsed: %+v", ip.candidates.Assignees[0])
	}

	// Labels write the whole set.
	h.a.updateIssue(e, "p1", map[string]any{"labels": []string{"bug", "ui"}}, nil)
	h.settle()
	got := h.b.last("issues.update")
	labels, ok := got["labels"].([]any)
	if !ok || len(labels) != 2 || labels[0] != "bug" || labels[1] != "ui" {
		t.Fatalf("labels payload %v", got["labels"])
	}

	// Assignees write the candidate id.
	h.a.updateIssue(e, "p1", map[string]any{"assignees": []string{"acc-2"}}, nil)
	h.settle()
	got = h.b.last("issues.update")
	assignees, ok := got["assignees"].([]any)
	if !ok || len(assignees) != 1 || assignees[0] != "acc-2" {
		t.Fatalf("assignees payload %v", got["assignees"])
	}
}

// Creating an issue sends the chosen scope with the title and body, then reloads
// the list and closes the composer.
func TestIssueCreate(t *testing.T) {
	h := openThread(t, threadSnap{})
	e := h.a.env(h.a.envID)
	ip := h.a.getIssuePanel(e, "p1")
	ip.scopes = []issueScopeRef{{ProjectID: "p1", Tracker: "jira", Host: "acme.atlassian.net", Scope: "ENG"}}
	ip.composing = true
	ip.createScope = "ENG"
	h.b.reply["issues.create"] = func(map[string]any) (any, error) {
		return json.RawMessage(`{"key":"ENG-8","displayKey":"ENG-8","url":"https://acme.atlassian.net/browse/ENG-8"}`), nil
	}
	h.b.reply["issues.list"] = func(map[string]any) (any, error) {
		return json.RawMessage(`{"viewers":{},"trackers":[],"entries":[],"errors":[],"nextCursors":{}}`), nil
	}

	scope, _ := ip.scopeByKey("ENG")
	h.a.createIssue(e, "p1", scope, "New bug", "It is broken.")
	h.settle()
	got := h.b.last("issues.create")
	if got == nil || got["tracker"] != "jira" || got["scope"] != "ENG" || got["title"] != "New bug" || got["body"] != "It is broken." {
		t.Fatalf("create payload %v", got)
	}
	if ip.composing {
		t.Fatal("composer should close after a successful create")
	}
	if h.b.last("issues.list") == nil {
		t.Fatal("create should reload the list")
	}
}

// Connecting a tracker sends the packed credential; binding a project sends the
// chosen scope; unbinding sends a null binding.
func TestIssueTrackerConnectAndBind(t *testing.T) {
	h := openThread(t, threadSnap{})
	e := h.a.env(h.a.envID)
	h.b.reply["issueTrackers.list"] = func(map[string]any) (any, error) {
		return json.RawMessage(`{
			"trackers":[{"tracker":"jira","displayName":"Jira","host":"atlassian.net","scopeNoun":"project",
				"credential":{"label":"API token","helpUrl":"https://id.atlassian.com"},
				"connected":true,"account":"Ada","detail":null,
				"scopes":[{"key":"ENG","name":"Engineering"}]}],
			"bindings":{}
		}`), nil
	}
	h.b.reply["issueTrackers.connect"] = func(map[string]any) (any, error) {
		return json.RawMessage(`{}`), nil
	}
	h.b.reply["issueTrackers.bindProject"] = func(map[string]any) (any, error) {
		return json.RawMessage(`{}`), nil
	}

	h.a.loadIssueTrackers(e)
	h.settle()
	if got := h.b.last("issueTrackers.list"); got == nil {
		t.Fatal("tracker list was not requested")
	}

	h.a.connectTracker(e, "jira", "acme.atlassian.net | me@acme.co | tok123")
	h.settle()
	if got := h.b.last("issueTrackers.connect"); got == nil || got["tracker"] != "jira" || got["token"] != "acme.atlassian.net | me@acme.co | tok123" {
		t.Fatalf("connect payload %v", got)
	}

	h.a.bindProject(e, "p1", "jira", "ENG")
	h.settle()
	got := h.b.last("issueTrackers.bindProject")
	if got == nil || got["projectId"] != "p1" {
		t.Fatalf("bind payload %v", got)
	}
	binding, ok := got["binding"].(map[string]any)
	if !ok || binding["tracker"] != "jira" || binding["scope"] != "ENG" {
		t.Fatalf("bind binding %v", got["binding"])
	}

	h.a.bindProject(e, "p1", "jira", "")
	h.settle()
	if got := h.b.last("issueTrackers.bindProject"); got == nil || got["binding"] != nil {
		t.Fatalf("unbind should send a null binding: %v", got)
	}
}

// A detail with a comments cursor offers "Load older comments", and clicking it
// pages issues.comments, appending the older page and retiring the control.
func TestIssueCommentsPagination(t *testing.T) {
	h := openThread(t, threadSnap{})
	e := h.a.env(h.a.envID)

	h.b.reply["issues.list"] = func(map[string]any) (any, error) {
		return json.RawMessage(`{
			"viewers":{},
			"trackers":[{"tracker":"jira","host":"acme.atlassian.net","projectCount":1,"capabilities":null,"configured":true,"detail":null}],
			"entries":[{
				"tracker":"jira","host":"acme.atlassian.net","scope":"ENG","key":"ENG-7","displayKey":"ENG-7",
				"title":"Login button misaligned","url":"https://acme.atlassian.net/browse/ENG-7",
				"author":{"login":"a1","name":"Ada"},
				"state":{"category":"open","name":"In Progress"},
				"createdAt":"2026-12-01T00:00:00.000Z","updatedAt":"2026-12-02T00:00:00.000Z","closedAt":null,
				"assignees":[],"labels":[],
				"commentCount":2,"projectId":"p1","projectTitle":"App"
			}],
			"errors":[],"nextCursors":{}
		}`), nil
	}
	h.b.reply["issues.detail"] = func(map[string]any) (any, error) {
		return json.RawMessage(`{
			"tracker":"jira","host":"acme.atlassian.net","scope":"ENG","key":"ENG-7","displayKey":"ENG-7",
			"title":"Login button misaligned","url":"https://acme.atlassian.net/browse/ENG-7",
			"author":{"login":"a1","name":"Ada","avatarUrl":null},
			"state":{"category":"open","name":"In Progress"},
			"createdAt":"2026-12-01T00:00:00.000Z","updatedAt":"2026-12-02T00:00:00.000Z","closedAt":null,
			"assignees":[],"labels":[],
			"projectId":"p1","projectTitle":"App","writable":false,
			"capabilities":{"create":false,"edit":false,"comment":false,"labels":false,"assignees":false,"reactions":false,"templates":false,"linkedPullRequests":false,"events":false,"search":false},
			"viewerPermissions":{"setState":false,"comment":false,"edit":false,"labels":false,"assignees":false},
			"states":[],
			"viewer":null,"body":"The button is off by a few pixels.",
			"comments":[{"id":"c2","author":{"login":"a2","name":"Linus","avatarUrl":null},"body":"Newest remark.","createdAt":"2026-12-03T00:00:00.000Z","url":null}],
			"commentsCursor":"cur1",
			"events":[],
			"linkedPullRequests":[]
		}`), nil
	}
	h.b.reply["issues.comments"] = func(map[string]any) (any, error) {
		return json.RawMessage(`{
			"comments":[{"id":"c1","author":{"login":"a1","name":"Ada","avatarUrl":null},"body":"Older remark.","createdAt":"2026-12-02T00:00:00.000Z","url":null}],
			"nextCursor":null
		}`), nil
	}

	h.click("Issues")
	h.settle()
	h.click("Login button misaligned")
	h.settle()

	ip := h.a.getIssuePanel(e, "p1")
	if ip.detail == nil {
		t.Fatalf("detail not loaded: %q", ip.detailErr)
	}
	if ip.commentsCursor != "cur1" {
		t.Fatalf("cursor not seeded from detail: %q", ip.commentsCursor)
	}
	if !h.tt.HasText("Newest remark.") || !h.tt.HasText("Load older comments") {
		t.Fatalf("missing first page or load control: %q", h.tt.Texts())
	}
	h.snapshot("issue-detail-paged")

	h.click("Load older comments")
	h.settle()

	if got := h.b.last("issues.comments"); got == nil || got["cursor"] != "cur1" || got["key"] != "ENG-7" {
		t.Fatalf("comments page payload %v", got)
	}
	if ip.commentsCursor != "" {
		t.Fatalf("cursor should clear once whole: %q", ip.commentsCursor)
	}
	if !h.tt.HasText("Older remark.") || !h.tt.HasText("Comments (2)") {
		t.Fatalf("older page not appended: %q", h.tt.Texts())
	}
	if h.tt.HasText("Load older comments") {
		t.Fatalf("load control should retire once whole: %q", h.tt.Texts())
	}
}

// issuesByFilter answers issues.list with one entry titled after the filter.
func issuesByFilter(h *harness) {
	h.b.reply["issues.list"] = func(p map[string]any) (any, error) {
		return map[string]any{
			"trackers": []any{map[string]any{"tracker": "jira", "configured": true}},
			"entries": []any{map[string]any{
				"tracker": "jira", "key": "ENG-1", "projectId": "p1", "title": p["state"].(string) + " and " + p["involvement"].(string),
			}},
		}, nil
	}
}

// The list always shows what the filters say, even when they change while an
// earlier list is still loading and whichever reply comes back first.
func TestIssueListFollowsLatestFilter(t *testing.T) {
	for _, tc := range []struct {
		name   string
		clicks []string
		want   string
	}{
		{"state", []string{"Closed"}, "closed and all"},
		{"involvement", []string{"Assigned"}, "open and assigned"},
		{"both", []string{"Closed", "Authored"}, "closed and authored"},
		{"there and back", []string{"Closed", "Open"}, "open and all"},
	} {
		for _, lateFirst := range []bool{false, true} {
			for _, firstFails := range []bool{false, true} {
				h := openThread(t, threadSnap{})
				issuesByFilter(h)
				answer := h.b.reply["issues.list"]
				calls := 0
				h.b.reply["issues.list"] = func(p map[string]any) (any, error) {
					if calls++; calls == 1 && firstFails {
						return nil, errors.New("boom")
					}
					return answer(p)
				}
				if err := h.tt.Click("Issues"); err != nil { // not h.click, which delivers the replies
					t.Fatalf("%v; texts %q", err, h.tt.Texts())
				}
				h.tt.Frame()
				for _, l := range tc.clicks {
					name := "Involvement"
					if l == "Open" || l == "Closed" {
						name = "State"
					}
					h.pick(name, l)
				}
				if lateFirst {
					slices.Reverse(h.w.pending)
				}
				h.settle()
				ip := h.a.getIssuePanel(h.a.env(h.a.envID), "p1")
				if !h.tt.HasText(tc.want) || ip.loading || ip.err != "" {
					t.Errorf("%s, newest reply first %v, first load fails %v: want %q, loading %v, err %q; texts %q",
						tc.name, lateFirst, firstFails, tc.want, ip.loading, ip.err, h.tt.Texts())
				}
			}
		}
	}
}

// Refresh waits for the same list already loading, but a list asked for before
// an issue was created cannot show it, so creating one always asks again.
func TestIssueListLoadsAgainOnlyWhenNeeded(t *testing.T) {
	h := openThread(t, threadSnap{})
	issuesByFilter(h)
	count := func() (n int) {
		for _, s := range h.b.sent {
			if s.tag == "issues.list" {
				n++
			}
		}
		return n
	}
	for _, l := range []string{"Issues", "Refresh"} {
		if err := h.tt.Click(l); err != nil {
			t.Fatal(err)
		}
	}
	if n := count(); n != 1 {
		t.Fatalf("%d list requests while one is loading, want 1", n)
	}
	h.settle()
	h.click("Refresh")
	if n := count(); n != 2 {
		t.Fatalf("%d list requests after Refresh, want 2", n)
	}

	e := h.a.env(h.a.envID)
	h.a.getIssuePanel(e, "p1").entries = nil
	h.a.createIssue(e, "p1", issueScopeRef{ProjectID: "p1", Tracker: "jira", Scope: "ENG"}, "x", "")
	h.a.loadIssueList(e, "p1")
	h.settle()
	if n := count(); n != 4 {
		t.Fatalf("%d list requests after creating an issue while one was loading, want 4", n)
	}
}

// An issue refreshes under the user, after a write or while its thread runs, so
// that must not take the focus, what is typed or an open picker away.
func TestIssueRefreshKeepsWhatTheUserIsDoing(t *testing.T) {
	h := openThread(t, threadSnap{})
	h.b.reply["issues.detail"] = func(map[string]any) (any, error) { return json.RawMessage(issueWritableDetail), nil }
	h.b.reply["issues.candidates"] = func(map[string]any) (any, error) {
		return json.RawMessage(`{"labels":[{"name":"ui"},{"name":"bug"}]}`), nil
	}
	e := h.a.env(h.a.envID)
	ip := h.a.getIssuePanel(e, "p1")
	h.showPanel(panelIssues)
	h.a.loadIssueDetail(e, "p1", issueListEntry{ProjectID: "p1", Tracker: "jira", Scope: "ENG", Key: "ENG-7"})
	h.settle()

	h.click("Write a comment…")
	h.tt.Type("half ")
	h.a.refreshIssueDetail(e, "p1")
	h.settle()
	h.tt.Type("done")
	h.settle()
	if got := ip.commentDraft.Peek(); got != "half done" {
		t.Errorf("comment %q", got)
	}

	h.click("Edit labels")
	h.click("bug")
	h.a.refreshIssueDetail(e, "p1")
	h.settle()
	h.click("Apply")
	if got := h.b.last("issues.update"); got == nil || len(got["labels"].([]any)) != 1 || got["labels"].([]any)[0] != "bug" {
		t.Errorf("update %v", got)
	}
}

// A refresh that fails keeps the open issue and says why; an issue that did not
// open shows once a later load works.
func TestFailedIssueRefreshKeepsTheIssue(t *testing.T) {
	h, fails := openThread(t, threadSnap{}), new(bool)
	repliesByIdentity(h, fails)
	e := h.a.env(h.a.envID)
	h.showPanel(panelIssues)
	h.a.loadIssueDetail(e, "p1", issueEntry("ENG", 1))
	h.settle()

	*fails = true
	h.a.refreshIssueDetail(e, "p1")
	h.settle()
	if !h.tt.HasText("new on ENG-1") || !h.tt.HasText("boom") {
		t.Fatalf("after a failed refresh: %q", h.tt.Texts())
	}

	h.a.loadIssueDetail(e, "p1", issueEntry("ENG", 1))
	h.settle()
	if h.tt.HasText("new on ENG-1") || !h.tt.HasText("boom") {
		t.Fatalf("after a failed open: %q", h.tt.Texts())
	}
	*fails = false
	h.a.refreshIssueDetail(e, "p1")
	h.settle()
	if !h.tt.HasText("new on ENG-1") || h.tt.HasText("boom") {
		t.Fatalf("after a refresh that worked: %q", h.tt.Texts())
	}
}

func TestIssueStateWithoutNameOrCategory(t *testing.T) {
	h := openThread(t, threadSnap{})
	h.b.reply["issues.detail"] = func(map[string]any) (any, error) {
		return map[string]any{"key": "ENG-1", "title": "x", "state": map[string]any{}}, nil
	}
	e := h.a.env(h.a.envID)
	h.showPanel(panelIssues)
	h.a.loadIssueDetail(e, "p1", issueEntry("ENG", 1))
	h.settle()
	if !h.tt.HasText("Unknown") {
		t.Fatalf("texts %q", h.tt.Texts())
	}
}
