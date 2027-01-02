package app

import (
	"errors"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/lokal/desktop/internal/session"
)

func spendBucket(at time.Time, provider, model string, cost float64, input, read, write, output int) map[string]any {
	return map[string]any{
		"day": at.Format(time.DateOnly), "hourStart": at.UTC().Format(time.RFC3339), "provider": provider, "model": model, "sourcePath": "/" + provider,
		"totals":  map[string]any{"uncachedInputTokens": input, "cachedInputTokens": read, "cacheCreationTokens": write, "outputTokens": output, "reasoningTokens": 0},
		"costUsd": cost, "cacheSavingsUsd": cost * 5, "records": 4, "unpricedRecords": 0, "sessions": 1, "costSource": "modelPriced",
		"categoryCostUsd": map[string]any{"input": cost * 0.2, "cacheRead": cost * 0.3, "cacheWrite": cost * 0.25, "output": cost * 0.25},
	}
}

func spendSource(provider string, sessions int) map[string]any {
	return map[string]any{
		"fingerprint": map[string]any{"hostId": "h", "provider": provider, "resolvedHomePath": "/" + provider, "volumeId": "1"},
		"status":      "ok", "distinctSessions": sessions, "message": nil,
	}
}

// spendingReply answers as the server does: buckets at hours counted from the window's start.
func spendingReply(p map[string]any) (any, error) {
	var buckets []any
	if p["resolution"] == "hour" {
		since, _ := time.Parse(time.RFC3339, p["sinceTime"].(string))
		free := spendBucket(since.Add(10*time.Hour), "opencode", "qwen4", 0, 9_000, 1_000, 0, 500)
		free["unpricedRecords"] = 4
		buckets = []any{
			spendBucket(since.Add(9*time.Hour), "claude", "claude-opus-5-6", 8.5, 400_000, 12_000_000, 300_000, 100_000),
			spendBucket(since.Add(12*time.Hour), "claude", "claude-opus-5-6", 4.18, 100_000, 1_900_000, 50_000, 50_000),
			spendBucket(since.Add(12*time.Hour), "antigravity", "gemini-4-neon", 3.1, 300_000, 8_000_000, 0, 60_000),
			spendBucket(since.Add(23*time.Hour), "antigravity", "gemini-4-neon", 14, 1_300_000, 25_000_000, 690_000, 260_000),
			free,
		}
	} else {
		until, _ := time.Parse(time.DateOnly, p["untilDay"].(string))
		buckets = []any{
			spendBucket(until, "claude", "claude-opus-5-6", 40, 400_000, 12_000_000, 300_000, 100_000),
			spendBucket(until.AddDate(0, 0, -3), "claude", "claude-opus-5-6", 60, 400_000, 12_000_000, 300_000, 100_000),
		}
	}
	return map[string]any{
		"contractVersion": 6, "readAt": "2026-12-22T01:00:00Z", "buckets": buckets,
		"sources": []any{spendSource("claude", 3), spendSource("antigravity", 9), spendSource("opencode", 1)},
	}, nil
}

func (h *harness) spendingCalls() (out []map[string]any) {
	for _, s := range h.b.sent {
		if s.tag == "server.getUsageSummary" {
			out = append(out, s.payload)
		}
	}
	return out
}

func (h *harness) wantTexts(want ...string) {
	h.t.Helper()
	for _, w := range want {
		if !h.tt.HasText(w) {
			h.t.Errorf("missing %q in %q", w, h.tt.Texts())
		}
	}
}

func TestUsageShowsCostAndTokens(t *testing.T) {
	h := newHarness(t, true, nil)
	h.b.reply["server.getUsageSummary"] = spendingReply
	h.click("Usage")
	if n := len(h.spendingCalls()); n != 0 {
		t.Fatalf("the limits view asked for spending %d times", n)
	}
	h.click("Cost")
	h.wantTexts("≥$29.78", "13 sessions · API estimate", "42.6% of cost · 14.9M tokens", "Hourly cost", "Cost by type",
		"≥$148.90", "gemini-4-neon", "$17.10", "57.4%", "35.6M", "No price")
	h.snapshot("usage-cost")
	for _, info := range h.tt.AccessAll() {
		if b := info.Bounds; info.Name == "Hourly cost" && b.H > 100 {
			h.tt.MoveTo(ui.Point{X: b.X + b.W*12/23, Y: b.Y + b.H/2})
		}
	}
	h.tt.Frame()
	h.wantTexts("$7.28", "$4.18", "$3.10") // the hour under the pointer, and its providers
	h.snapshot("usage-cost-hover")
	h.tt.MoveTo(ui.Point{X: 5, Y: 5})
	h.click("Tokens")
	h.wantTexts("50.5M", "Hourly processed tokens", "Tokens by type", "46.9M", "29.5% of tokens · $12.68")
	if h.tt.HasText("$29.78") {
		t.Error("the tokens view still shows the cost's headline")
	}
	h.snapshot("usage-tokens")
	if n := len(h.spendingCalls()); n != 1 {
		t.Errorf("%d reads for one window, want 1", n)
	}

	h.resize(1100, 1400)
	h.click("Cost")
	h.click("7 days")
	h.wantTexts("$100.00", "Daily cost")
	if p := h.b.last("server.getUsageSummary"); p["resolution"] != "day" {
		t.Errorf("asked %v", p)
	}
	h.click("Day")
	h.wantTexts("$60.00", "$40.00")
	h.snapshot("usage-cost-days")
	h.click("30 days")
	h.wantTexts("$100.00")

	h.click("24 hours")
	h.a.usage.provider.Set("Antigravity")
	h.settle()
	h.wantTexts("$17.10", "9 sessions · API estimate")
	if h.tt.HasText("claude-opus-5-6") {
		t.Error("the filter let another provider through")
	}
	h.a.usage.provider.Set(allProviders)
	// Tall, so that every part is laid out: what is below the fold has not
	// measured itself yet.
	h.resize(480, 1500)
	h.withinWindow(480)
	for _, text := range h.tt.Texts() { // plain text is not among withinWindow's elements
		if r, ok := h.tt.Find(text); ok && r.X+r.W > 480 {
			t.Errorf("%q ends at %v in a window 480 wide", text, r.X+r.W)
		}
	}
	h.snapshot("usage-cost-narrow")
}

func TestUsageNoPriceProviderHasNoBarOrSquare(t *testing.T) {
	h := newHarness(t, true, nil)
	h.b.reply["server.getUsageSummary"] = spendingReply
	h.click("Usage")
	h.click("Cost")
	v := spendView{a: h.a, r: h.a.spendReport(allProviders), metric: usageCost}
	order, colors := v.series()
	if len(order) != 2 || order[0] != "antigravity" || order[1] != "claude" {
		t.Fatalf("series order = %v, want [antigravity claude]", order)
	}
	if _, has := colors["opencode"]; has {
		t.Fatalf("unpriced opencode provider should have no bar or square: %v", colors)
	}
}

func TestUsageBucketsStayInTheirHour(t *testing.T) {
	h := newHarness(t, true, nil)
	h.b.reply["server.getUsageSummary"] = spendingReply
	h.click("Usage")
	h.click("Cost")
	r := h.a.spendReport(allProviders)
	if len(r.Points) != 24 || r.Points[9].Cost != 8.5 || r.Points[23].Cost != 14 {
		t.Fatalf("points %+v", r.Points)
	}
}

// The server answers at once from its last scan; the page shows that and asks for the new one.
func TestUsageReplacesAnOldScan(t *testing.T) {
	h := newHarness(t, true, nil)
	var options []string
	h.b.reply["server.getUsageSummary"] = func(p map[string]any) (any, error) {
		v, _ := spendingReply(p)
		option := ""
		for _, o := range []string{"provisional", "awaitRefresh"} {
			if p[o] == true {
				option = o
			}
		}
		options = append(options, option)
		if option != "awaitRefresh" {
			src := v.(map[string]any)["sources"].([]any)
			src[0].(map[string]any)["refreshing"] = true
		}
		return v, nil
	}
	h.click("Usage")
	h.click("Cost")
	if len(options) != 3 || options[0] != "provisional" || options[1] != "" || options[2] != "awaitRefresh" {
		t.Fatalf("asked %q", options)
	}

	// A failed refresh says so and keeps the numbers.
	h.b.reply["server.getUsageSummary"] = func(map[string]any) (any, error) { return nil, errors.New("scan broke") }
	h.click("Refresh usage")
	if h.b.last("server.refreshUsageRates") == nil {
		t.Error("refreshing did not ask for current prices")
	}
	h.wantTexts("≥$29.78", "Could not read usage from box: scan broke")
}

func TestUsageLoadsOnceTheServerConnects(t *testing.T) {
	h := newHarness(t, true, nil)
	h.b.reply["server.getUsageSummary"] = spendingReply
	h.b.opts.OnState(session.State{Kind: session.Connecting})
	h.click("Usage")
	h.click("Cost")
	h.wantTexts("box is not connected.")
	h.b.opts.OnState(session.State{Kind: session.Ready})
	h.settle()
	h.wantTexts("≥$29.78")
}
