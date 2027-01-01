package app

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/fijar-lazuardy/lokal/desktop/internal/state"
)

const newsLabel = "New since your last visit"

func newsThread(replies int) threadSnap {
	items := []any{map[string]any{"id": "u1", "type": "user_message", "text": "Go", "status": "completed", "completedAt": "2026-12-24T09:00:00.000Z"}}
	for i := range replies {
		items = append(items, map[string]any{"id": fmt.Sprint("a", i), "type": "assistant_message", "status": "completed",
			"text": fmt.Sprintf("Reply %d.", i), "completedAt": fmt.Sprintf("2026-12-24T10:%02d:00.000Z", i)})
	}
	return threadSnap{items: items}
}

func openNews(t *testing.T, lastVisited string, replies int) *harness {
	h := newHarness(t, true, nil)
	h.shell([]state.Project{project}, []state.ThreadSummary{
		{ID: "t1", ProjectID: "p1", Title: "Long one", Status: "completed", UpdatedAt: "2026-12-24T10:59:00.000Z",
			LatestRunCompletedAt: ptr("2026-12-24T10:59:00.000Z"), LastVisitedAt: &lastVisited},
	}, 1)
	h.click("Long one")
	h.thread("t1", newsThread(replies))
	return h
}

func TestNewsLineGoesAboveTheFirstUnseenReply(t *testing.T) {
	h := openNews(t, "2026-12-24T10:01:30.000Z", 5)
	h.shows(newsLabel)
	all := strings.Join(h.tt.Texts(), "|")
	if at := strings.Index(all, newsLabel); at < strings.Index(all, "Reply 1.") || at > strings.Index(all, "Reply 2.") {
		t.Fatalf("in the wrong place: %q", all)
	}
	h.hides("Go to what's new")
	h.snapshot("news-line")

	// The server's word that it was seen leaves the line for this visit.
	h.shell([]state.Project{project}, []state.ThreadSummary{{ID: "t1", ProjectID: "p1", Title: "Long one", Status: "completed",
		LatestRunCompletedAt: ptr("2026-12-24T10:59:00.000Z"), LastVisitedAt: ptr("2026-12-24T11:00:00.000Z")}}, 2)
	h.shows(newsLabel)
	h.click("Usage")
	h.click("Long one")
	h.hides(newsLabel)
}

func TestNewsOutOfViewIsOneClickAway(t *testing.T) {
	h := openNews(t, "2026-12-24T10:01:30.000Z", 59)
	h.hides(newsLabel)
	h.stale = true // a new view starts at the end
	h.click("Go to what's new")
	h.tt.Advance(time.Second)
	h.settle()
	h.shows(newsLabel, "Reply 2.")
	h.hides("Go to what's new")
	h.shows("Jump to latest")
}

// Rows just above the view are made too; the line in one is still out of sight.
func TestNewsJustAboveTheViewIsOffered(t *testing.T) {
	h := openNews(t, "2026-12-24T10:01:30.000Z", 22)
	h.shows("Go to what's new")
	h.stale = true // a new view starts at the end
	h.click("Go to what's new")
	h.tt.Advance(time.Second)
	h.settle()
	h.hides("Go to what's new")
}

func TestSeenThreadHasNoNews(t *testing.T) {
	openNews(t, "2026-12-24T11:00:00.000Z", 5).hides(newsLabel)
}

func limits(windows string) string { return isReady + `,"usageLimits":{"windows":[` + windows + `]}` }

func TestLimitBanner(t *testing.T) {
	h := openThread(t, threadSnap{model: onClaude})
	h.config(claudeIs(limits(`{"id":"seven_day","kind":"weekly","label":"Weekly","usedPercent":89,"resetsAt":"2999-01-01T00:00:00Z"}`)))
	h.hides("weekly limit")
	low := claudeIs(limits(`{"id":"seven_day","kind":"weekly","label":"Weekly","usedPercent":92,"resetsAt":"2999-01-01T00:00:00Z"}`))
	h.config(low)
	h.shows("Claude has used 92% of its weekly limit", "Resets ", "Change model")
	h.snapshot("limit-banner")
	h.click("Dismiss")
	h.hides("weekly limit")
	h.config(low)
	h.hides("weekly limit")
	// Running out is news again.
	h.config(claudeIs(limits(`{"id":"seven_day","kind":"weekly","label":"Weekly","usedPercent":100,"resetsAt":"2999-01-01T00:00:00Z"}`)))
	h.shows("Claude has used up its weekly limit")
}
