package app

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
)

// deliver runs the queued background replies, the newest first if asked.
func (h *harness) deliver(newestFirst bool) {
	if newestFirst {
		slices.Reverse(h.w.pending)
	}
	h.settle()
}

func prEntry(n int) prListEntry {
	return prListEntry{ProjectID: "p1", Repository: "acme/app", Number: n, Title: fmt.Sprint("PR ", n)}
}

func issueEntry(scope string, n int) issueListEntry {
	return issueListEntry{ProjectID: "p1", Tracker: "jira", Scope: scope, Key: fmt.Sprint(scope, "-", n)}
}

// repliesByIdentity answers detail reads with what was asked for, so a test
// can tell whose reply is showing. Item 1's fail if firstFails.
func repliesByIdentity(h *harness, firstFails *bool) {
	pr := func(v func(n float64) any) func(map[string]any) (any, error) {
		return func(p map[string]any) (any, error) {
			n := p["number"].(float64)
			if n == 1 && *firstFails {
				return nil, errors.New("boom")
			}
			return v(n), nil
		}
	}
	h.b.reply["pullRequests.detail"] = pr(func(n float64) any {
		return map[string]any{"number": n, "title": fmt.Sprint("PR ", n)}
	})
	h.b.reply["pullRequests.activity"] = pr(func(n float64) any {
		return map[string]any{"comments": []any{map[string]any{"id": "c", "body": fmt.Sprint("on PR ", n)}}}
	})
	issue := func(v func(key string) any) func(map[string]any) (any, error) {
		return func(p map[string]any) (any, error) {
			key := p["key"].(string)
			if strings.HasSuffix(key, "-1") && *firstFails {
				return nil, errors.New("boom")
			}
			return v(key), nil
		}
	}
	h.b.reply["issues.detail"] = issue(func(key string) any {
		return map[string]any{"key": key, "title": key, "commentsCursor": "after " + key,
			"comments": []any{map[string]any{"id": "c1", "body": "new on " + key}}}
	})
	h.b.reply["issues.comments"] = issue(func(key string) any {
		return map[string]any{"comments": []any{map[string]any{"id": "c0", "body": "old on " + key}}}
	})
	h.b.reply["issues.candidates"] = func(p map[string]any) (any, error) {
		if p["scope"] == "ENG" && *firstFails {
			return nil, errors.New("boom")
		}
		return map[string]any{"labels": []any{map[string]any{"name": p["scope"]}}}, nil
	}
}

func eachOrder(t *testing.T, fn func(t *testing.T, h *harness, newestFirst bool, firstFails *bool)) {
	for _, newestFirst := range []bool{false, true} {
		for _, fails := range []bool{false, true} {
			t.Run(fmt.Sprintf("newest first %v, first fails %v", newestFirst, fails), func(t *testing.T) {
				h, firstFails := openThread(t, threadSnap{}), new(bool)
				repliesByIdentity(h, firstFails)
				*firstFails = fails
				fn(t, h, newestFirst, firstFails)
			})
		}
	}
}

// Opening another pull request before the first has loaded shows the second
// one's detail and conversation, whichever replies come last.
func TestPullRequestDetailIgnoresLateReplies(t *testing.T) {
	eachOrder(t, func(t *testing.T, h *harness, newestFirst bool, _ *bool) {
		e := h.a.env(h.a.envID)
		pp := h.a.getPRPanel(e, "p1")
		h.a.loadPRDetail(e, "p1", prEntry(1))
		pp.selected, pp.detail = nil, nil // Back
		h.a.loadPRDetail(e, "p1", prEntry(2))
		h.deliver(newestFirst)
		if pp.detail == nil || pp.detail.Number != 2 || pp.detailErr != "" || pp.detailLoading {
			t.Errorf("detail %+v, err %q, loading %v; want PR 2's", pp.detail, pp.detailErr, pp.detailLoading)
		}
		if pp.activity == nil || pp.activity.Comments[0].Body != "on PR 2" || pp.activityLoading {
			t.Errorf("activity %+v, loading %v; want PR 2's", pp.activity, pp.activityLoading)
		}
	})
}

func TestIssueDetailIgnoresLateReplies(t *testing.T) {
	eachOrder(t, func(t *testing.T, h *harness, newestFirst bool, _ *bool) {
		e := h.a.env(h.a.envID)
		ip := h.a.getIssuePanel(e, "p1")
		h.a.loadIssueDetail(e, "p1", issueEntry("ENG", 1))
		h.a.loadIssueDetail(e, "p1", issueEntry("OPS", 2))
		h.deliver(newestFirst)
		if ip.detail == nil || ip.detail.Key != "OPS-2" || ip.detailErr != "" || ip.detailLoading || ip.commentsCursor != "after OPS-2" {
			t.Errorf("detail %+v, err %q, loading %v, cursor %q; want OPS-2's", ip.detail, ip.detailErr, ip.detailLoading, ip.commentsCursor)
		}
	})
}

// Older comments and label candidates asked for on one issue never land on the
// next, nor keep it from loading its own.
func TestIssueCommentsAndCandidatesIgnoreLateReplies(t *testing.T) {
	eachOrder(t, func(t *testing.T, h *harness, newestFirst bool, firstFails *bool) {
		e := h.a.env(h.a.envID)
		ip := h.a.getIssuePanel(e, "p1")
		fails := *firstFails
		*firstFails = false
		h.a.loadIssueDetail(e, "p1", issueEntry("ENG", 1))
		h.settle()
		*firstFails = fails

		h.a.loadMoreComments(e, "p1")
		h.a.loadIssueCandidates(e, "p1")
		late := h.w.pending
		h.w.pending = nil
		h.a.loadIssueDetail(e, "p1", issueEntry("OPS", 2))
		h.settle()
		h.a.loadMoreComments(e, "p1")
		h.a.loadIssueCandidates(e, "p1")
		h.w.pending = append(late, h.w.pending...)
		h.deliver(newestFirst)

		var bodies []string
		for _, cm := range ip.detail.Comments {
			bodies = append(bodies, cm.Body)
		}
		if got := strings.Join(bodies, ", "); got != "new on OPS-2, old on OPS-2" || ip.commentsErr != "" || ip.commentsLoading || ip.commentsCursor != "" {
			t.Errorf("comments %q, err %q, loading %v, cursor %q", got, ip.commentsErr, ip.commentsLoading, ip.commentsCursor)
		}
		if ip.candidates == nil || ip.candidates.Labels[0].Name != "OPS" || ip.candidatesLoading || ip.writeErr != "" {
			t.Errorf("candidates %+v, loading %v, err %q; want OPS's", ip.candidates, ip.candidatesLoading, ip.writeErr)
		}
	})
}

// A comment that finishes sending after the user has opened something else
// leaves that one's draft and errors alone, and does not stop it loading.
func TestLateWriteRepliesLeaveTheOpenItemAlone(t *testing.T) {
	for _, fails := range []bool{false, true} {
		h := openThread(t, threadSnap{})
		repliesByIdentity(h, new(bool))
		write := func(map[string]any) (any, error) {
			if fails {
				return nil, errors.New("boom")
			}
			return map[string]any{}, nil
		}
		h.b.reply["pullRequests.comment"], h.b.reply["issues.comment"] = write, write
		e := h.a.env(h.a.envID)
		pp, ip := h.a.getPRPanel(e, "p1"), h.a.getIssuePanel(e, "p1")
		h.a.loadPRDetail(e, "p1", prEntry(1))
		h.a.loadIssueDetail(e, "p1", issueEntry("ENG", 1))
		h.settle()

		h.stale = true // a toast is the window's, not something the view draws
		h.a.addPRComment(e, "p1", "first")
		h.a.addIssueComment(e, "p1", "first")
		h.a.loadPRDetail(e, "p1", prEntry(2))
		h.a.loadIssueDetail(e, "p1", issueEntry("OPS", 2))
		pp.commentDraft.Set("second")
		ip.commentDraft.Set("second")
		h.settle()
		if pp.commentDraft.Peek() != "second" || pp.writeErr != "" || pp.writing || pp.detailLoading || pp.detail == nil || pp.detail.Number != 2 {
			t.Errorf("fails %v: PR draft %q, err %q, writing %v, loading %v, detail %+v", fails, pp.commentDraft.Peek(), pp.writeErr, pp.writing, pp.detailLoading, pp.detail)
		}
		if ip.commentDraft.Peek() != "second" || ip.writeErr != "" || ip.writing || ip.detailLoading || ip.detail == nil || ip.detail.Key != "OPS-2" {
			t.Errorf("fails %v: issue draft %q, err %q, writing %v, loading %v, detail %+v", fails, ip.commentDraft.Peek(), ip.writeErr, ip.writing, ip.detailLoading, ip.detail)
		}
	}
}

// Going back and opening the same item while its write is still being sent
// shows it as it is after the write.
func TestReopenedItemRefreshesAfterItsWrite(t *testing.T) {
	h := openThread(t, threadSnap{})
	repliesByIdentity(h, new(bool))
	e := h.a.env(h.a.envID)
	pp, ip := h.a.getPRPanel(e, "p1"), h.a.getIssuePanel(e, "p1")
	h.a.loadPRDetail(e, "p1", prEntry(1))
	h.a.loadIssueDetail(e, "p1", issueEntry("ENG", 1))
	h.settle()
	h.a.addPRComment(e, "p1", "first")
	h.a.addIssueComment(e, "p1", "first")
	h.a.loadPRDetail(e, "p1", prEntry(1))
	h.a.loadIssueDetail(e, "p1", issueEntry("ENG", 1))
	before := len(h.b.sent)
	h.settle()
	var tags []string
	for _, s := range h.b.sent[before:] {
		tags = append(tags, s.tag)
	}
	if got := strings.Join(tags, " "); got != "pullRequests.detail pullRequests.activity issues.detail" {
		t.Errorf("after the writes asked for %q", got)
	}
	if pp.detail == nil || pp.detailLoading || ip.detail == nil || ip.detailLoading {
		t.Errorf("PR %+v loading %v, issue %+v loading %v", pp.detail, pp.detailLoading, ip.detail, ip.detailLoading)
	}
}
