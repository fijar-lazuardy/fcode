package app

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/lokal/desktop/internal/auth"
	"github.com/fijar-lazuardy/lokal/desktop/internal/session"
	"github.com/fijar-lazuardy/lokal/desktop/internal/state"
)

func threadRow(provider, thread, project string, cost float64, tokens, records, unpriced int) map[string]any {
	row := map[string]any{
		"provider": provider, "sourcePath": "/" + provider, "totalTokens": tokens, "costUsd": cost,
		"records": records, "unpricedRecords": unpriced, "sessions": 1, "costSource": "modelPriced",
	}
	if thread != "" {
		row["threadId"], row["projectId"] = thread, project
	}
	return row
}

// threadsReply is a week of usage whose buckets are the sum of its thread rows.
func threadsReply(rows ...map[string]any) func(map[string]any) (any, error) {
	return func(p map[string]any) (any, error) {
		until, _ := time.Parse(time.DateOnly, p["untilDay"].(string))
		if p["resolution"] == "hour" {
			until, _ = time.Parse(time.RFC3339, p["sinceTime"].(string))
			until = until.Add(10 * time.Hour)
		}
		buckets := []any{}
		for _, r := range rows {
			b := spendBucket(until, r["provider"].(string), "model-"+r["provider"].(string), r["costUsd"].(float64), r["totalTokens"].(int), 0, 0, 0)
			b["records"], b["unpricedRecords"] = r["records"], r["unpricedRecords"]
			buckets = append(buckets, b)
		}
		return map[string]any{
			"contractVersion": 6, "readAt": "2026-12-22T01:00:00Z", "buckets": buckets, "threads": rows,
			"sources": []any{spendSource("claude", 3), spendSource("codex", 2)},
		}, nil
	}
}

var spendProjects = []state.Project{
	{ID: "p1", Title: "Orchard", WorkspaceRoot: "/srv/orchard"},
	{ID: "p2", Title: "Lighthouse", WorkspaceRoot: "/srv/lighthouse"},
}

func mixedRows() []map[string]any {
	deleted := threadRow("claude", "gone", "p1", 2.4, 900_000, 5, 0)
	deleted["deleted"] = true
	return []map[string]any{
		threadRow("claude", "t1", "p1", 18.2, 9_200_000, 40, 0),
		threadRow("codex", "t1", "p1", 4.1, 2_000_000, 8, 0),
		threadRow("claude", "arch", "p2", 12.68, 6_400_000, 30, 4),
		threadRow("codex", "old", "removed", 3.3, 1_500_000, 6, 0),
		threadRow("claude", "free", "p2", 0, 700_000, 9, 9),
		deleted,
		threadRow("claude", "", "", 7.5, 3_100_000, 20, 0),
	}
}

func spendThreadsPage(t *testing.T, rows []map[string]any) *harness {
	h := newHarness(t, true, nil)
	h.shell(spendProjects, []state.ThreadSummary{
		{ID: "t1", ProjectID: "p1", Title: "Rework the harvest planner so it survives a restart and a very long title"},
		{ID: "free", ProjectID: "p2", Title: "Try the local model"},
	}, 1)
	h.b.reply["server.getUsageSummary"] = threadsReply(rows...)
	h.b.reply["orchestration.getThreadTitles"] = func(map[string]any) (any, error) {
		return map[string]string{"arch": "Migrate the beacon schedule"}, nil
	}
	h.b.reply["orchestration.getArchivedShellSnapshot"] = func(map[string]any) (any, error) {
		return map[string]any{"threads": []state.ThreadSummary{{ID: "arch", ProjectID: "p2", Title: "Migrate the beacon schedule", ArchivedAt: ptr("2026-12-01T00:00:00Z")}}}, nil
	}
	h.resize(1100, 1500) // the breakdown is below the fold
	h.click("Usage")
	h.click("Cost")
	return h
}

func (h *harness) sentTags(tag string) (out []map[string]any) {
	for _, s := range h.b.sent {
		if s.tag == tag {
			out = append(out, s.payload)
		}
	}
	return out
}

func TestUsageByThreadAndProject(t *testing.T) {
	h := spendThreadsPage(t, mixedRows())
	for _, p := range h.spendingCalls() {
		if p["threadBreakdown"] != true {
			t.Errorf("asked without a breakdown: %v", p)
		}
	}
	h.click("Thread")
	h.wantTexts("Rework the harvest planner so it survives a restart and a very long title", "$22.30", "Orchard",
		"Migrate the beacon schedule", "≥$12.68", "Lighthouse", "Untitled thread", "Removed project",
		"Try the local model", "No price", "—", "Deleted thread", "Outside Lokal")
	if h.tt.HasText("is not split") || h.tt.HasText("Not split") {
		t.Error("a split summary was called unsplit")
	}
	asked := h.sentTags("orchestration.getThreadTitles")
	if len(asked) != 1 || fmt.Sprint(asked[0]["threadIds"]) != "[arch old]" {
		t.Errorf("titles asked %v", asked)
	}
	for _, label := range []string{"Open thread Deleted thread", "Open thread Outside Lokal"} {
		if _, ok := h.tt.Find(label); ok {
			t.Errorf("%q can be opened", label)
		}
	}
	h.snapshot("usage-threads")
	h.click("Tokens")
	h.wantTexts("11.2M", "700K")
	h.snapshot("usage-threads-tokens")
	h.click("Cost")

	h.click("Project")
	h.wantTexts("Orchard", "$24.70", "Lighthouse", "≥$12.68", "Removed project", "$3.30", "Outside Lokal", "$7.50")
	h.snapshot("usage-projects")
	h.resize(480, 1500)
	h.snapshot("usage-projects-narrow")
	// Too narrow for the joined buttons, so a dropdown.
	h.resize(240, 1500)
	h.choose("Breakdown by: Project", "Thread")
	h.withinWindow(480)
	for _, text := range h.tt.Texts() {
		if r, ok := h.tt.Find(text); ok && r.X+r.W > 480 {
			t.Errorf("%q ends at %v in a window 480 wide", text, r.X+r.W)
		}
	}
	h.snapshot("usage-threads-narrow")
	h.resize(1100, 1500)

	h.click("Open thread Rework the harvest planner so it survives a restart and a very long title")
	if h.a.page != pageThread || h.a.threadID != "t1" {
		t.Fatalf("page %d, thread %q", h.a.page, h.a.threadID)
	}
}

// The list leaves archived threads out until they are asked for.
func TestUsageOpensAnArchivedThread(t *testing.T) {
	h := spendThreadsPage(t, mixedRows())
	h.click("Thread")
	h.click("Open thread Migrate the beacon schedule")
	if h.a.page != pageThread || h.a.threadID != "arch" || h.a.toast != "" {
		t.Fatalf("page %d, thread %q, toast %q", h.a.page, h.a.threadID, h.a.toast)
	}
}

func TestUsageSaysAThreadIsGone(t *testing.T) {
	h := spendThreadsPage(t, mixedRows())
	h.click("Thread")
	h.stale = true // a fresh view has no toast
	h.click("Open thread Untitled thread")
	if h.a.page != pageUsage || !h.tt.HasText("That thread is no longer available.") {
		t.Fatalf("page %d, toast %q", h.a.page, h.a.toast)
	}
}

func TestUsageShowsTheTopThreadsFirst(t *testing.T) {
	var rows []map[string]any
	for i := range 14 {
		rows = append(rows, threadRow("claude", fmt.Sprintf("n%02d", i), "p1", float64(20-i), 1000*(i+1), 1, 0))
	}
	h := spendThreadsPage(t, rows)
	h.click("Thread")
	// $20 down to $11 show; the other four are $10+$9+$8+$7.
	h.wantTexts("4 more threads", "$34.00", "$189.00", "Show all 14 threads")
	if h.tt.HasText("$10.00") {
		t.Error("an eleventh row shows")
	}
	h.snapshot("usage-threads-top")
	h.resize(1100, 2000)
	h.click("Show all 14 threads")
	h.wantTexts("$10.00", "$7.00", "Show fewer")
	h.click("Show fewer")
	h.wantTexts("4 more threads")
	// By tokens the order, and so what is hidden, is the other way around.
	h.click("Tokens")
	h.wantTexts("4 more threads", "10K")
}

func TestUsageWithoutAPriceNeverReadsZero(t *testing.T) {
	h := spendThreadsPage(t, []map[string]any{threadRow("claude", "free", "p2", 0, 700_000, 9, 9)})
	noZero := func(view string) {
		t.Helper()
		for _, text := range h.tt.Texts() {
			if strings.Contains(text, "$0.00") || strings.Contains(text, "API estimate") {
				t.Errorf("%s: %q", view, text)
			}
		}
		for _, info := range h.tt.AccessAll() {
			if strings.Contains(info.Name+info.Value, "$0.00") {
				t.Errorf("%s: accessible %q %q", view, info.Name, info.Value)
			}
		}
	}
	for _, by := range []string{"Model", "Project", "Thread", "Hour"} {
		h.click(by)
		h.wantTexts("No price", "—")
		noZero(by)
	}
	h.wantTexts("No price is known for this usage, so there is no cost to chart. Tokens shows it.")
	h.snapshot("usage-unpriced")
	h.click("Tokens")
	noZero("tokens")
	h.wantTexts("700K", "100.0%")
}

// An older server's usage still counts, and the page says it is not split.
func TestUsageFromAServerWithoutThreads(t *testing.T) {
	h := newHarness(t, true, nil)
	h.b.reply["server.getUsageSummary"] = spendingReply
	h.resize(1100, 1500)
	h.click("Usage")
	h.click("Cost")
	for _, by := range []string{"Project", "Thread"} {
		h.click(by)
		h.wantTexts("Usage from box is not split by thread.", "Not split", "≥$29.78", "100.0%")
	}
	h.snapshot("usage-not-split")
}

// Two servers that read one history count it once, and rows say which server.
func TestUsageThreadsAcrossServers(t *testing.T) {
	h := newHarness(t, true, nil)
	h.shell(spendProjects, []state.ThreadSummary{{ID: "t1", ProjectID: "p1", Title: "Plan the harvest"}}, 1)
	h.a.addEnv(auth.Credential{EnvironmentID: "env-2", Label: "laptop", HTTPBase: "http://laptop:3773"})
	h.b.opts.OnState(session.State{Kind: session.Ready})
	h.b.reply["server.getUsageSummary"] = threadsReply(threadRow("claude", "t1", "p1", 5, 1000, 1, 0))
	h.resize(1100, 1500)
	h.click("Usage")
	h.click("Cost")
	h.click("Thread")
	r := h.a.spendReport(allProviders)
	if len(r.Threads) != 1 || r.Cost != 5 {
		t.Fatalf("shared history counted twice: %+v", r.Threads)
	}
	if !slices.ContainsFunc(h.tt.Texts(), func(s string) bool { return strings.HasSuffix(s, "· box") || strings.HasSuffix(s, "laptop") }) {
		t.Errorf("the row does not say its server: %q", h.tt.Texts())
	}
	h.snapshot("usage-threads-two-servers")
}

func TestUsageLimitsWarnWhenNearlyUsedUp(t *testing.T) {
	h := newHarness(t, true, nil)
	past := usageWindow("old", "weekly", "Sonnet weekly", 100, 0, 0)
	past["resetsAt"], past["windowDurationMins"] = time.Now().Add(-time.Hour).UTC().Format(time.RFC3339), 10080
	h.b.opts.OnConfig(usageConfig(limitsProvider("claude", "claudeAgent", "Claude", "a@b.c", map[string]any{
		"checkedAt": "2026-12-22T01:00:00Z", "windows": []any{
			usageWindow("five_hour", "session", "Session", 90, 100*time.Minute, 300),
			usageWindow("seven_day", "weekly", "Weekly", 89, 768*time.Minute, 10080),
			usageWindow("seven_day_opus", "weekly", "Weekly · Opus", 100, 768*time.Minute, 10080),
			past,
		},
	})))
	h.click("Usage")
	count := func(text string) (n int) {
		for _, s := range h.tt.Texts() {
			if s == text {
				n++
			}
		}
		return n
	}
	if near, out := count("Nearly used up"), count("Used up"); near != 1 || out != 1 {
		t.Fatalf("nearly %d, used up %d: %q", near, out, h.tt.Texts())
	}
	h.snapshot("usage-limits-warning")
	h.resize(480, 760)
	h.snapshot("usage-limits-warning-narrow")
}

func TestUsageOpensFromSettingsAndReturns(t *testing.T) {
	h := newHarness(t, true, nil)
	h.shell(spendProjects, []state.ThreadSummary{{ID: "t1", ProjectID: "p1", Title: "Plan the harvest"}}, 1)
	h.click("Plan the harvest")
	h.click("Settings")
	h.a.showSettingsPage("Keyboard shortcuts")
	h.settle()
	h.snapshot("usage-settings-entry")
	h.click("Usage")
	if h.a.page != pageUsage {
		t.Fatalf("page %d", h.a.page)
	}
	h.click("Close usage")
	if h.a.page != pageSettings || h.a.settings.page != "Keyboard shortcuts" {
		t.Fatalf("page %d, settings %q", h.a.page, h.a.settings.page)
	}
	h.click("Back")
	if h.a.page != pageThread || h.a.threadID != "t1" {
		t.Fatalf("page %d, thread %q", h.a.page, h.a.threadID)
	}
	// History keeps where Settings came from too.
	h.click("Settings")
	h.click("Usage")
	h.a.goHistory(-1)
	h.settle()
	if h.a.page != pageSettings || h.a.settings.returnTo == "" {
		t.Fatalf("page %d, returning to %q", h.a.page, h.a.settings.returnTo)
	}
	h.click("Back")
	// From the sidebar it leaves with Escape, as there is no close button.
	h.click("Usage")
	h.keys(0, ui.KeyEscape)
	if h.a.page != pageThread || h.a.threadID != "t1" {
		t.Fatalf("page %d, thread %q", h.a.page, h.a.threadID)
	}
}
