package state

import (
	"encoding/json"
	"testing"
	"time"
)

func spendReply(t *testing.T, readAt, volume, status string, version int, cost float64) *SpendSummary {
	t.Helper()
	raw, _ := json.Marshal(map[string]any{
		"contractVersion": version, "readAt": readAt,
		"buckets": []any{map[string]any{
			"day": "2026-12-22", "provider": "claude", "model": "opus", "sourcePath": "/home/u/.claude",
			"totals":  map[string]any{"uncachedInputTokens": 100, "cachedInputTokens": 800, "cacheCreationTokens": 50, "outputTokens": 50, "reasoningTokens": 40},
			"costUsd": cost, "cacheSavingsUsd": 1, "records": 2, "unpricedRecords": 0,
			"categoryCostUsd": map[string]any{"input": cost / 2, "cacheRead": 0, "cacheWrite": 0, "output": cost / 4},
		}},
		"sources": []any{map[string]any{
			"fingerprint": map[string]any{"hostId": "h", "provider": "claude", "resolvedHomePath": "/home/u/.claude", "volumeId": volume},
			"status":      status, "distinctSessions": 3, "message": nil,
		}},
	})
	out := &SpendSummary{}
	if err := json.Unmarshal(raw, out); err != nil {
		t.Fatal(err)
	}
	return out
}

func all(string) bool { return true }

// Two servers on one machine read the same history; adding both would double the bill.
func TestSharedHistoryCountsOnce(t *testing.T) {
	w := NewSpendWindow(7, usageNow)
	reads := []SpendRead{
		{"old", w, spendReply(t, "2026-12-22T10:00:00Z", "v1", "ok", 6, 4)},
		{"new", w, spendReply(t, "2026-12-22T11:00:00Z", "v1", "ok", 6, 6)},
		{"broken", w, spendReply(t, "2026-12-22T11:30:00Z", "v1", "failed", 6, 1)},
	}
	got := MergeSpending(w, reads, all)
	if got.Cost != 6 || got.Sessions != 3 {
		t.Fatalf("cost %v, sessions %d; want the newest good scan alone", got.Cost, got.Sessions)
	}
	// Reasoning is part of the output, so it is not added again.
	if got.Tokens != 1000 {
		t.Errorf("tokens %d, want 1000", got.Tokens)
	}
	if got.CostSplit.Other != 1.5 {
		t.Errorf("cost without a type = %v, want 1.5", got.CostSplit.Other)
	}
	if last := got.Points[6]; last.Cost != 6 || last.By["claude"].Tokens != 1000 {
		t.Errorf("today = %+v", last)
	}

	reads[1] = SpendRead{"laptop", w, spendReply(t, "2026-12-22T11:00:00Z", "v2", "ok", 6, 6)}
	if got = MergeSpending(w, reads, all); got.Cost != 10 || got.Sessions != 6 {
		t.Errorf("two machines: cost %v, sessions %d", got.Cost, got.Sessions)
	}
	if got = MergeSpending(w, reads, func(string) bool { return false }); got.Cost != 0 || len(got.Providers) != 0 {
		t.Errorf("a provider filtered out still counts: %+v", got)
	}
}

func TestSpendingFromAnUnknownVersionIsLeftOutLoudly(t *testing.T) {
	w := NewSpendWindow(7, usageNow)
	got := MergeSpending(w, []SpendRead{
		{"past", w, spendReply(t, "", "v1", "ok", 3, 4)}, {"future", w, spendReply(t, "", "v2", "ok", 7, 4)},
	}, all)
	if got.Cost != 0 || len(got.Notes) != 2 {
		t.Fatalf("cost %v, notes %q", got.Cost, got.Notes)
	}
}

// The server rejects an hourly window over 24 hours, and "7 days" includes today.
func TestSpendWindowPayload(t *testing.T) {
	now := time.Date(2026, 12, 22, 1, 30, 40, 0, time.FixedZone("", 7*3600))
	day := NewSpendWindow(1, now).Payload("Asia/Jakarta", json.RawMessage("null"))
	if day["resolution"] != "hour" || day["sinceTime"] != "2026-12-20T18:30:00Z" || day["untilTime"] != "2026-12-21T18:30:00Z" ||
		day["sinceDay"] != "2026-12-21" || day["untilDay"] != "2026-12-22" {
		t.Errorf("24h: %v", day)
	}
	if _, sent := day["modelFilter"]; sent {
		t.Error("sent a filter the server does not have")
	}
	week := NewSpendWindow(7, now).Payload("Asia/Jakarta", json.RawMessage(`{"exclude":[]}`))
	if week["resolution"] != "day" || week["sinceDay"] != "2026-12-16" || week["untilDay"] != "2026-12-22" || week["modelFilter"] == nil {
		t.Errorf("7 days: %v", week)
	}
}

func TestSpendingFormats(t *testing.T) {
	for v, want := range map[float64]string{0: "$0.00", 12.678: "$12.68", 1234.5: "$1,234.50", 1234567: "$1,234,567.00", -146.91: "-$146.91", -0.001: "$0.00"} {
		if got := FormatUSD(v); got != want {
			t.Errorf("FormatUSD(%v) = %q, want %q", v, got, want)
		}
	}
	for v, want := range map[float64]string{0: "0", 999: "999", 470_000: "470K", 999_999: "1M", 2_100_000: "2.10M", 46_900_000: "46.9M", 105_706_984: "106M", 3e9: "3B"} {
		if got := FormatTokens(v); got != want {
			t.Errorf("FormatTokens(%v) = %q, want %q", v, got, want)
		}
	}
	if a, b, c := FormatShare(1, 0), FormatShare(1, 1e6), FormatShare(426, 1000); a != "0.0%" || b != "<0.1%" || c != "42.6%" {
		t.Errorf("shares %q %q %q", a, b, c)
	}
}
