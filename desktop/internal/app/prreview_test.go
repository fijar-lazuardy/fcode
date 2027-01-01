package app

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/lokal/desktop/internal/rpc"
	"github.com/fijar-lazuardy/lokal/desktop/internal/state"
)

const prReviewDetailJSON = `{
	"provider":"github","viewer":"ada",
	"capabilities":{"diff":true,"labels":true,"reviewers":{"request":true,"listCandidates":true},
		"comment":true,"actions":["merge","close"],"mergeMethods":["squash","merge"],
		"review":{"inlineComment":true,"reply":true,"resolve":true,"verdicts":["approve","request-changes","comment"]}},
	"viewerPermissions":{"actions":["merge","close"],"comment":true,"resolve":true,"requestReviewers":true,"labels":true,
		"verdicts":["approve","request-changes","comment"]},
	"projectId":"p1","projectTitle":"App","workspaceRoot":"/home/u/app","repository":"acme/app",
	"number":42,"title":"Add dark mode","body":"Adds a dark theme.","url":"https://github.com/acme/app/pull/42",
	"author":{"login":"ada","name":"Ada","avatarUrl":null},"state":"open","isDraft":false,
	"mergeability":"mergeable","additions":12,"deletions":4,"changedFiles":2,
	"headBranch":"feat/dark","baseBranch":"main","headSha":"sha-1",
	"createdAt":"2026-12-01T00:00:00.000Z","updatedAt":"2026-12-02T00:00:00.000Z","mergedAt":null,"closedAt":null,
	"reviewers":[{"login":"linus","name":"Linus","avatarUrl":null}],
	"labels":[{"name":"ui","color":"ff8800","description":null}],
	"checks":[{"name":"build","status":"failure","description":"palette test failed","url":"https://ci.example/1","required":true}],
	"mergeCapabilities":{"merge":true,"squash":true,"rebase":false}
}`

const prReviewPatchPage1 = `diff --git a/theme.go b/ui/theme.go
rename from theme.go
rename to ui/theme.go
index 1111111..2222222 100644
--- a/theme.go
+++ b/ui/theme.go
@@ -1,4 +1,5 @@
 package ui
-var dark = false
+var dark = true
+var contrast = "high"
 func apply() {
 	use(dark)
`

const prReviewPatchPage2 = `diff --git a/new.go b/new.go
new file mode 100644
index 0000000..3333333
--- /dev/null
+++ b/new.go
@@ -0,0 +1,2 @@
+package ui
+var ready = true
`

const prReviewActivityJSON = `{
	"commentCount":5,"commentsTruncated":false,"reviewThreadsTruncated":true,
	"commits":[{"oid":"sha-1","messageHeadline":"Add theme","committedDate":"2026-12-01T00:00:00.000Z"}],
	"comments":[
		{"id":"c-issue","kind":"issue-comment","author":{"login":"ada","name":"Ada","avatarUrl":null},"body":"Ready for another look.","createdAt":"2026-12-02T00:00:00.000Z","url":null,"path":null,"reviewState":null},
		{"id":"tc-1","kind":"review-comment","author":{"login":"linus","name":"Linus","avatarUrl":null},"body":"Prefer a named constant here.","createdAt":"2026-12-02T00:01:00.000Z","url":null,"path":"ui/theme.go","reviewState":null}
	],
	"reviewThreads":[
		{"id":"t-open","path":"ui/theme.go","line":3,"side":"right","isResolved":false,"isOutdated":false,"nextCommentsCursor":"cur-2",
			"comments":[{"id":"tc-1","author":{"login":"linus","name":"Linus","avatarUrl":null},"body":"Prefer a named constant here."}]},
		{"id":"t-outdated","path":"old.go","line":9,"side":"left","isResolved":false,"isOutdated":true,"canResolve":false,
			"comments":[{"id":"tc-2","author":{"login":"grace","name":"Grace","avatarUrl":null},"body":"Old line should go."}]},
		{"id":"t-resolved","path":"done.go","line":2,"side":"right","isResolved":true,"isOutdated":false,
			"comments":[{"id":"tc-3","author":{"login":"ada","name":"Ada","avatarUrl":null},"body":"Fixed in latest push."}]}
	],
	"overviewThreads":[
		{"id":"t-overview","path":null,"line":null,"side":"right","isResolved":false,"isOutdated":false,
			"comments":[{"id":"tc-4","author":{"login":"linus","name":"Linus","avatarUrl":null},"body":"Looks good overall."}]}
	]
}`

func openPRReview(t *testing.T, diffFn func(*http.Request, map[string]any) (int, string)) (*harness, *Env, *prPanel) {
	t.Helper()
	h := openThread(t, threadSnap{})
	e := h.a.env(h.a.envID)
	h.a.opts.HTTP = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		var in map[string]any
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &in)
		code, body := http.StatusOK, `{"patch":"","truncated":false,"nextCursor":null}`
		if diffFn != nil {
			code, body = diffFn(r, in)
		}
		return &http.Response{
			StatusCode: code,
			Status:     http.StatusText(code),
			Header:     http.Header{"Content-Type": {"application/json"}},
			Body:       io.NopCloser(strings.NewReader(body)),
		}, nil
	})}
	h.b.reply["pullRequests.list"] = func(map[string]any) (any, error) {
		return json.RawMessage(`{"viewers":{},"providers":[{"host":"github.com","kind":"github","configured":true,"projectCount":1,"detail":null,"searchesOnHost":true}],
			"entries":[{"provider":"github","host":"github.com","projectId":"p1","repository":"acme/app","number":42,"title":"Add dark mode",
			"url":"https://github.com/acme/app/pull/42","author":{"login":"ada","name":"Ada"},"headBranch":"feat/dark","baseBranch":"main",
			"state":"open","isDraft":false,"additions":12,"deletions":4,"labels":[],"createdAt":"2026-12-01T00:00:00.000Z",
			"updatedAt":"2026-12-02T00:00:00.000Z","viewerReviewRequested":false,"reviewDecision":"review-required","checksState":"failing"}],
			"errors":[],"truncated":false,"nextCursors":{}}`), nil
	}
	h.b.reply["pullRequests.detail"] = func(map[string]any) (any, error) { return json.RawMessage(prReviewDetailJSON), nil }
	h.b.reply["pullRequests.activity"] = func(map[string]any) (any, error) { return json.RawMessage(prReviewActivityJSON), nil }
	h.click("Pull requests")
	h.click("Add dark mode")
	return h, e, h.a.getPRPanel(e, "p1")
}

func TestPullRequestChangesTabAndDiffPagination(t *testing.T) {
	var calls []map[string]any
	var paths, auths []string
	h, _, pp := openPRReview(t, func(r *http.Request, in map[string]any) (int, string) {
		calls = append(calls, in)
		paths = append(paths, r.URL.Path)
		auths = append(auths, r.Header.Get("Authorization"))
		if in["cursor"] == "c1" {
			b, _ := json.Marshal(map[string]any{"patch": prReviewPatchPage2, "truncated": false, "nextCursor": nil})
			return http.StatusOK, string(b)
		}
		b, _ := json.Marshal(map[string]any{
			"patch":            prReviewPatchPage1,
			"truncated":        false,
			"nextCursor":       "c1",
			"omittedFileStats": []map[string]any{{"path": "big.bin", "additions": 0, "deletions": 0}},
		})
		return http.StatusOK, string(b)
	})

	h.filter("Show", "Changes")
	if len(calls) != 1 || paths[0] != "/api/pull-requests/diff" || auths[0] != "Bearer "+h.a.env(h.a.envID).cred.AccessToken {
		t.Fatalf("diff request mismatch: paths=%v auths=%v calls=%v", paths, auths, calls)
	}
	if calls[0]["projectId"] != "p1" || calls[0]["repository"] != "acme/app" || calls[0]["number"] != float64(42) || calls[0]["host"] != "github.com" {
		t.Fatalf("diff ref mismatch: %v", calls[0])
	}
	for _, want := range []string{"ui/theme.go", "Too large to show here: big.bin", "Show more files"} {
		if !h.tt.HasText(want) {
			t.Fatalf("changes list missing %q; texts %q", want, h.tt.Texts())
		}
	}

	h.click("Show more files")
	if len(calls) != 2 || calls[1]["cursor"] != "c1" {
		t.Fatalf("second diff request mismatch: %v", calls)
	}
	if !h.tt.HasText("new.go") || h.tt.HasText("Show more files") {
		t.Fatalf("after paging, want new.go and no more button; texts %q", h.tt.Texts())
	}

	h.click("ui/theme.go")
	for _, want := range []string{"Click a line's number to comment on it.", "Prefer a named constant here."} {
		if !h.tt.HasText(want) {
			t.Fatalf("file diff missing %q; texts %q", want, h.tt.Texts())
		}
	}
	if pp.diff.file != "ui/theme.go" {
		t.Fatalf("diff.file = %q", pp.diff.file)
	}
	h.snapshot("pr-diff-comments")

	h.click("Back to files")
	if pp.diff.file != "" || !h.tt.HasText("new.go") {
		t.Fatalf("back did not return to file list; file=%q texts %q", pp.diff.file, h.tt.Texts())
	}
}

func TestPullRequestLineCommentsAndSubmitReview(t *testing.T) {
	h, e, pp := openPRReview(t, func(*http.Request, map[string]any) (int, string) {
		b, _ := json.Marshal(map[string]any{"patch": prReviewPatchPage1, "truncated": false, "nextCursor": nil})
		return http.StatusOK, string(b)
	})
	h.b.reply["pullRequests.submitReview"] = func(map[string]any) (any, error) { return json.RawMessage(`{}`), nil }

	h.filter("Show", "Changes")
	h.click("ui/theme.go")
	f := pp.diff.files[0]

	// Add added, deleted, and left-side context drafts; adding a duplicate is ignored.
	h.stale = true                              // DiffView keeps mounted annotations in their added order; a fresh view builds them top-down
	h.a.commentOnLine(pp, f, f.new[2], "right") // +var contrast = "high" (old=0, new=3)
	h.a.commentOnLine(pp, f, f.new[2], "right") // duplicate
	h.a.commentOnLine(pp, f, f.old[1], "left")  // -var dark = false (old=2, new=0)
	h.a.commentOnLine(pp, f, f.old[0], "left")  //  package ui (old=1, new=1)
	h.a.commentOnLine(pp, f, f.new[4], "right") //  \tuse(dark) — will be removed
	if len(pp.draft.lines) != 4 {
		t.Fatalf("draft count = %d, want 4", len(pp.draft.lines))
	}
	pp.draft.lines[0].text.Set("Pick a clearer name.")
	pp.draft.lines[1].text.Set("Keep false as default?")
	pp.draft.lines[2].text.Set("Move doc comment here.")
	pp.draft.lines[3].text.Set("Scratch comment.")
	h.settle()
	if !h.tt.HasText("4 comments not sent yet") {
		t.Fatalf("missing draft bar; texts %q", h.tt.Texts())
	}
	h.snapshot("pr-diff-draft")

	// Drop the fourth draft before finishing.
	pp.draft.drop(pp.draft.lines[3].id)
	h.settle()
	if !h.tt.HasText("3 comments not sent yet") {
		t.Fatalf("drop did not update count; texts %q", h.tt.Texts())
	}

	// Simulate head commit advancing so the stale-line warning appears.
	pp.detail.HeadSha = "sha-2"
	h.click("Finish review…")
	if !h.tt.HasText("There are new commits since you wrote some of these. Check that each is still on the right line.") {
		t.Fatalf("missing stale SHA warning; texts %q", h.tt.Texts())
	}

	// Submitting Request changes with line comments and empty body is allowed on GitHub.
	h.tt.Scroll(ui.Point{X: 620, Y: 400}, 0, 400) // the buttons end the scrolling form
	h.settle()
	h.click("Request changes")
	got := h.b.last("pullRequests.submitReview")
	if got == nil || got["verdict"] != "request-changes" || got["body"] != "" || got["expectedHeadSha"] != "sha-2" {
		t.Fatalf("submitReview payload mismatch: %v", got)
	}
	comments, ok := got["comments"].([]any)
	if !ok || len(comments) != 3 {
		t.Fatalf("submitReview comments mismatch: %#v", got["comments"])
	}
	wantPos := []map[string]any{
		{"kind": "added", "newLine": float64(3)},
		{"kind": "deleted", "oldLine": float64(2)},
		{"kind": "context", "oldLine": float64(1), "newLine": float64(1), "side": "left"},
	}
	wantBody := []string{"Pick a clearer name.", "Keep false as default?", "Move doc comment here."}
	for i, raw := range comments {
		cm := raw.(map[string]any)
		if cm["path"] != "ui/theme.go" || cm["oldPath"] != "theme.go" || cm["body"] != wantBody[i] {
			t.Fatalf("comment %d mismatch: %#v", i, cm)
		}
		gotPos, _ := json.Marshal(cm["position"])
		expPos, _ := json.Marshal(wantPos[i])
		if !bytes.Equal(gotPos, expPos) {
			t.Fatalf("comment %d position = %s, want %s", i, gotPos, expPos)
		}
	}
	if len(pp.draft.lines) != 0 || pp.reviewOpen {
		t.Fatalf("review drafts did not clear: lines=%d open=%v", len(pp.draft.lines), pp.reviewOpen)
	}

	// Forgejo requires a review summary for request-changes even when line comments exist.
	forgejo := &prDetail{Provider: "forgejo"}
	if forgejo.reviewSays("request-changes", "", 1) {
		t.Fatal("forgejo should reject request-changes without a summary")
	}
	if !forgejo.reviewSays("comment", "", 1) {
		t.Fatal("forgejo should allow comment review with line comments")
	}
	_ = e
}

func TestPullRequestLineCommentDraftRemoveButton(t *testing.T) {
	h, _, pp := openPRReview(t, func(*http.Request, map[string]any) (int, string) {
		b, _ := json.Marshal(map[string]any{"patch": prReviewPatchPage1, "truncated": false, "nextCursor": nil})
		return http.StatusOK, string(b)
	})
	h.filter("Show", "Changes")
	h.click("ui/theme.go")
	f := pp.diff.files[0]
	h.a.commentOnLine(pp, f, f.new[2], "right")
	pp.draft.lines[0].text.Set("Drop me")
	h.settle()
	h.click("Remove this comment")
	if len(pp.draft.lines) != 0 || h.tt.HasText("1 comment not sent yet") {
		t.Fatalf("remove button did not drop draft: len=%d texts=%q", len(pp.draft.lines), h.tt.Texts())
	}
}

func TestPullRequestReviewThreadsReplyResolveAndLoadMore(t *testing.T) {
	h, _, pp := openPRReview(t, func(*http.Request, map[string]any) (int, string) {
		b, _ := json.Marshal(map[string]any{"patch": prReviewPatchPage2, "truncated": false, "nextCursor": nil})
		return http.StatusOK, string(b)
	})
	h.b.reply["pullRequests.threadComments"] = func(map[string]any) (any, error) {
		return json.RawMessage(`{"comments":[{"id":"tc-more","author":{"login":"grace","name":"Grace","avatarUrl":null},"body":"Second reply loaded."}],"nextCursor":null}`), nil
	}
	h.b.reply["pullRequests.replyToThread"] = func(map[string]any) (any, error) { return json.RawMessage(`{}`), nil }
	h.b.reply["pullRequests.setThreadResolution"] = func(map[string]any) (any, error) { return json.RawMessage(`{}`), nil }

	// tc-1 belongs to a review thread so Conversation only counts c-issue.
	for _, want := range []string{"Conversation (1)", "Review threads (3 open)", "Outdated", "Resolved", "On the pull request", "Some comments are left out. Open the pull request in your browser to see them all."} {
		if !h.tt.HasText(want) {
			t.Fatalf("threads view missing %q; texts %q", want, h.tt.Texts())
		}
	}
	if h.tt.HasText("Fixed in latest push.") {
		t.Fatal("resolved thread should start collapsed")
	}
	// Resolve button count: open + overview (2), not t-outdated (canResolve: false) or collapsed resolved.
	resolves := 0
	for _, txt := range h.tt.Texts() {
		if txt == "Resolve" {
			resolves++
		}
	}
	if resolves != 2 {
		t.Fatalf("got %d Resolve buttons, want 2; texts %q", resolves, h.tt.Texts())
	}

	// Scroll down to the open review thread.
	if desc, ok := h.tt.Find("Description"); ok {
		h.stale = true // a fresh view is not scrolled
		h.tt.Scroll(ui.Point{X: desc.X + 10, Y: desc.Y + 5}, 0, 220)
		h.settle()
	}

	// Load more replies.
	h.click("Show more replies")
	if got := h.b.last("pullRequests.threadComments"); got == nil || got["threadId"] != "t-open" || got["cursor"] != "cur-2" {
		t.Fatalf("threadComments payload mismatch: %v", got)
	}
	if !h.tt.HasText("Second reply loaded.") || h.tt.HasText("Show more replies") {
		t.Fatalf("more replies did not render; texts %q", h.tt.Texts())
	}

	// Reply to the open thread and capture snapshot with the reply box open.
	h.click("Reply")
	pp.draft.reply("t-open").Set("Done, extracted themeDark.")
	h.settle()
	h.snapshot("pr-threads")
	h.click("Send reply")
	if got := h.b.last("pullRequests.replyToThread"); got == nil || got["threadId"] != "t-open" || got["body"] != "Done, extracted themeDark." {
		t.Fatalf("reply payload mismatch: %v", got)
	}
	if pp.replying != "" || pp.draft.reply("t-open").Peek() != "" {
		t.Fatalf("reply did not reset: replying=%q draft=%q", pp.replying, pp.draft.reply("t-open").Peek())
	}

	// Resolve the open thread.
	h.click("Resolve")
	if got := h.b.last("pullRequests.setThreadResolution"); got == nil || got["threadId"] != "t-open" || got["resolved"] != true {
		t.Fatalf("resolve payload mismatch: %v", got)
	}

	// Scroll further down to expand and reopen the resolved thread.
	if r, ok := h.tt.Find("Outdated"); ok {
		h.tt.Scroll(ui.Point{X: r.X + 10, Y: r.Y + 5}, 0, 260)
		h.settle()
	}
	h.click("Show or hide the resolved thread")
	if !h.tt.HasText("Fixed in latest push.") || !h.tt.HasText("Reopen") {
		t.Fatalf("expanding resolved thread failed; texts %q", h.tt.Texts())
	}
	h.click("Reopen")
	if got := h.b.last("pullRequests.setThreadResolution"); got == nil || got["threadId"] != "t-resolved" || got["resolved"] != false {
		t.Fatalf("reopen payload mismatch: %v", got)
	}

	// Jumping from overview to a file missing from the loaded patch reports it.
	h.a.showInPRDiff(h.a.env(h.a.envID), "p1", pp.thread("t-open"))
	h.settle()
	if pp.tab.Peek() != 1 || pp.diff.file != "ui/theme.go" {
		t.Fatalf("showInPRDiff did not switch tab/file: tab=%d file=%q", pp.tab.Peek(), pp.diff.file)
	}
	if !h.tt.HasText("This file is not among the changes loaded so far.") {
		t.Fatalf("missing absent-file notice; texts %q", h.tt.Texts())
	}
}

func TestPullRequestPickersFilterPermissionsAndTruncated(t *testing.T) {
	h, _, pp := openPRReview(t, nil)
	h.b.reply["pullRequests.labelCandidates"] = func(map[string]any) (any, error) {
		return json.RawMessage(`{"candidates":[
			{"name":"ui","color":"ff8800","description":"UI work","isApplied":true},
			{"name":"bug","color":"d73a4a","description":"Bug fix","isApplied":false}
		],"truncated":true}`), nil
	}
	h.b.reply["pullRequests.setLabels"] = func(map[string]any) (any, error) { return json.RawMessage(`{}`), nil }
	h.b.reply["pullRequests.reviewerCandidates"] = func(map[string]any) (any, error) {
		return json.RawMessage(`{"candidates":[
			{"id":"MDQ6VXNlcjE=","login":"linus","name":"Linus Torvalds","avatarUrl":null,"kind":"user","isRequested":true},
			{"id":"MDQ6VXNlcjI=","login":"torvalds-bot","name":"Review Bot","avatarUrl":null,"kind":"user","isRequested":false}
		],"truncated":false}`), nil
	}
	h.b.reply["pullRequests.requestReviewers"] = func(map[string]any) (any, error) { return json.RawMessage(`{}`), nil }

	// Labels picker: truncated notice, filter, empty filter state, toggle.
	h.click("Edit labels")
	if h.b.last("pullRequests.labelCandidates") == nil {
		t.Fatal("labelCandidates not requested")
	}
	if !h.tt.HasText("bug") || !h.tt.HasText("There are more than are listed here.") {
		t.Fatalf("label picker missing items or truncated notice; texts %q", h.tt.Texts())
	}
	h.snapshot("pr-label-picker")
	pp.labels.query.Set("zzz")
	h.settle()
	if !h.tt.HasText("Nothing found.") {
		t.Fatalf("empty filter did not show Nothing found.; texts %q", h.tt.Texts())
	}
	pp.labels.query.Set("bug")
	h.settle()
	h.click("bug")
	if got := h.b.last("pullRequests.setLabels"); got == nil || got["applied"] != true {
		t.Fatalf("setLabels payload mismatch: %v", got)
	}
	labels, _ := h.b.last("pullRequests.setLabels")["labels"].([]any)
	if len(labels) != 1 || labels[0] != "bug" {
		t.Fatalf("setLabels labels mismatch: %v", labels)
	}
	pp.labels.open.Set(false)
	h.settle()

	// Reviewers picker: filter by login when name and opaque ID do not contain it.
	h.click("Edit reviewers")
	if h.b.last("pullRequests.reviewerCandidates") == nil {
		t.Fatal("reviewerCandidates not requested")
	}
	h.snapshot("pr-reviewer-picker")
	pp.reviewers.query.Set("torvalds-bot")
	h.settle()
	if !h.tt.HasText("Review Bot") || h.tt.HasText("Linus Torvalds") {
		t.Fatalf("reviewer login filter failed; texts %q", h.tt.Texts())
	}
	h.click("Review Bot")
	got := h.b.last("pullRequests.requestReviewers")
	if got == nil || got["requested"] != true {
		t.Fatalf("requestReviewers payload mismatch: %v", got)
	}
	gotRevs, _ := json.Marshal(got["reviewers"])
	if string(gotRevs) != `[{"id":"MDQ6VXNlcjI=","kind":"user"}]` {
		t.Fatalf("requestReviewers reviewers = %s", gotRevs)
	}
	pp.reviewers.open.Set(false)
	h.settle()

	// Permission gating hides edit pencils while still showing applied values.
	noLabels := false
	pp.detail.ViewerPerms.Labels = &noLabels
	pp.detail.ViewerPerms.RequestReviewers = false
	h.settle()
	if h.tt.HasText("Edit labels") || h.tt.HasText("Edit reviewers") {
		t.Fatalf("pencils stayed visible without permissions; texts %q", h.tt.Texts())
	}
	if !h.tt.HasText("ui") || !h.tt.HasText("Linus") {
		t.Fatalf("existing labels/reviewers should remain visible; texts %q", h.tt.Texts())
	}
	for _, acc := range h.tt.AccessAll() {
		if acc.Name == "Edit labels" || acc.Name == "Edit reviewers" {
			t.Fatalf("forbidden edit control remained accessible: %+v", acc)
		}
	}
}

func TestPullRequestFixInThread(t *testing.T) {
	h, e, pp := openPRReview(t, nil)
	h.stale = true // Fix menus keep their open state locally, and read-only shows a toast

	// Single failing check prompt into the current thread.
	h.click("Fix build")
	h.click("In this thread")
	curKey := h.a.draftKey(e)
	curDraft := h.a.draftText(curKey)
	for _, want := range []string{"pull request #42: Add dark mode", "Fix the failing check `build`.", "palette test failed", "ci_logs", "https://ci.example/1"} {
		if !strings.Contains(curDraft, want) {
			t.Fatalf("current draft missing %q: %q", want, curDraft)
		}
	}
	if !h.panelOn(panelPRs) {
		t.Fatal("the panel beside the chat should stay after drafting a fix")
	}

	// Re-drafting the same check does not duplicate the quoted block.
	h.showPanel(panelPRs)
	h.settle()
	h.click("Fix build")
	h.click("In this thread")
	if strings.Count(h.a.draftText(curKey), "Fix the failing check `build`.") != 1 {
		t.Fatalf("draft duplicated check prompt: %q", h.a.draftText(curKey))
	}

	// Fix all open threads in a new thread excludes resolved threads.
	h.showPanel(panelPRs)
	h.settle()
	h.click("Fix all open threads")
	h.click("In a new thread")
	newDraft := h.a.draftText(e.ID() + "/new/p1")
	for _, want := range []string{"pull request #42: Add dark mode", "Prefer a named constant here.", "Old line should go.", "Looks good overall."} {
		if !strings.Contains(newDraft, want) {
			t.Fatalf("new-thread draft missing %q: %q", want, newDraft)
		}
	}
	if strings.Contains(newDraft, "Fixed in latest push.") {
		t.Fatalf("resolved thread leaked into Fix all draft: %q", newDraft)
	}

	// Quoting strips HTML comments and control characters.
	if got := quoted("keep <!-- hidden -->\x07this\nline"); got != "> keep this\n> line" {
		t.Fatalf("quoted = %q", got)
	}

	// Read-only native subagent thread refuses drafting into the current thread.
	h.shell([]state.Project{project}, []state.ThreadSummary{{
		ID: "t-ro", ProjectID: "p1", Title: "Subagent", CreationSource: "provider",
		Lineage: state.Lineage{RelationshipToParent: "subagent"},
	}}, 2)
	h.a.page, h.a.threadID = pageThread, "t-ro"
	h.showPanel(panelPRs)
	h.settle()
	h.a.draftPRFix(e, pp, "p1", []string{"Fix something"}, false)
	if h.a.toast != readOnlyText {
		t.Fatalf("read-only toast = %q, want %q", h.a.toast, readOnlyText)
	}
}

func TestPullRequestErrorStatesAndLostReplyRecovery(t *testing.T) {
	h, e, pp := openPRReview(t, func(*http.Request, map[string]any) (int, string) {
		return http.StatusBadGateway, `{"detail":"Host timed out"}`
	})

	// Diff HTTP error shows the server detail.
	h.filter("Show", "Changes")
	if !h.tt.HasText("The changes could not be loaded: Host timed out") {
		t.Fatalf("missing diff error; texts %q", h.tt.Texts())
	}

	// Picker load error shows in popover.
	h.filter("Show", "Overview")
	h.b.reply["pullRequests.labelCandidates"] = func(map[string]any) (any, error) {
		return nil, errors.New("rate limited")
	}
	h.click("Edit labels")
	if !h.tt.HasText("rate limited") {
		t.Fatalf("missing picker error; texts %q", h.tt.Texts())
	}
	pp.labels.open.Set(false)
	h.settle()

	// Thread comment pagination error restores cursor for retry.
	h.b.reply["pullRequests.threadComments"] = func(map[string]any) (any, error) {
		return nil, errors.New("network down")
	}
	if desc, ok := h.tt.Find("Description"); ok {
		h.stale = true // a fresh view is not scrolled
		h.tt.Scroll(ui.Point{X: desc.X + 10, Y: desc.Y + 5}, 0, 400)
		h.settle()
	}
	h.click("Show more replies")
	if !h.tt.HasText("The replies could not be loaded: network down") || pp.thread("t-open").Next != "cur-2" {
		t.Fatalf("threadComments failure handling broke: err=%q next=%q", pp.writeErr, pp.thread("t-open").Next)
	}

	// Lost answer where activity already contains the comment counts as success.
	h.b.reply["pullRequests.comment"] = func(map[string]any) (any, error) {
		return nil, errors.New("connection reset")
	}
	h.b.reply["pullRequests.activity"] = func(map[string]any) (any, error) {
		return json.RawMessage(`{"commentCount":1,"commentsTruncated":false,"reviewThreads":[],"commits":[],"comments":[
			{"id":"c-lost","kind":"issue-comment","author":{"login":"ada","name":"Ada","avatarUrl":null},"body":"Arrived anyway","createdAt":"2026-12-02T00:00:00.000Z","url":null,"path":null,"reviewState":null}
		]}`), nil
	}
	pp.commentDraft.Set("Arrived anyway")
	h.a.addPRComment(e, "p1", "Arrived anyway")
	h.settle()
	if pp.commentDraft.Peek() != "" || pp.writeErr != "" {
		t.Fatalf("lost-reply recovery failed: draft=%q err=%q", pp.commentDraft.Peek(), pp.writeErr)
	}

	// Refused RPC error does not add the "may have arrived" warning.
	h.b.reply["pullRequests.comment"] = func(map[string]any) (any, error) {
		return nil, &rpc.FailError{Tag: "PullRequestOperationError", Message: "Forbidden"}
	}
	pp.commentDraft.Set("Denied comment")
	h.a.addPRComment(e, "p1", "Denied comment")
	h.settle()
	if !strings.Contains(pp.writeErr, "Not posted:") || strings.Contains(pp.writeErr, "may have arrived") {
		t.Fatalf("unexpected refused error: %q", pp.writeErr)
	}
}

func TestPullRequestNarrowLayout(t *testing.T) {
	h, _, pp := openPRReview(t, func(*http.Request, map[string]any) (int, string) {
		b, _ := json.Marshal(map[string]any{"patch": prReviewPatchPage1, "truncated": false, "nextCursor": nil})
		return http.StatusOK, string(b)
	})
	h.resize(480, 360)
	h.filter("Show", "Changes")
	h.click("ui/theme.go")
	if pp.diff.file != "ui/theme.go" || !h.tt.HasText("Prefer a named constant here.") {
		h.snapshot("pr-narrow")
		t.Fatalf("narrow diff failed; file=%q texts %q", pp.diff.file, h.tt.Texts())
	}
	h.snapshot("pr-narrow")
}
