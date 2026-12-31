package state

import (
	"encoding/json"
	"testing"
)

func TestContextUsageIsOfTheRunningConversation(t *testing.T) {
	active := "p2"
	turn := func(thread string, used int, at string) ProviderTurn {
		return ProviderTurn{ProviderThreadID: thread, TokenUsage: &TokenUsage{UsedTokens: used, MaxTokens: 200_000, UpdatedAt: at}}
	}
	th := Thread{Info: ThreadInfo{ActiveProviderThreadID: &active}, ProviderTurns: []ProviderTurn{
		turn("p2", 50_000, "2026-12-24T10:00:00Z"), turn("p2", 90_000, "2026-12-24T11:00:00Z"),
		turn("p1", 199_000, "2026-12-24T12:00:00Z"), {ProviderThreadID: "p2"}, // another provider's, and one yet to report
	}}
	if u, ok := th.ContextUsage(); !ok || u.UsedTokens != 90_000 || u.Percent() != 45 {
		t.Fatalf("%+v %v", u, ok)
	}
	compact := func(raw string) {
		var it TurnItem
		if err := json.Unmarshal([]byte(raw), &it); err != nil {
			t.Fatal(err)
		}
		th.TurnItems = []TurnItem{it}
	}
	compact(`{"type":"compaction","status":"completed","completedAt":"2026-12-24T11:30:00Z","afterTokenCount":12000,"providerThreadId":"p2"}`)
	if u, _ := th.ContextUsage(); u.UsedTokens != 12_000 || u.MaxTokens != 200_000 {
		t.Fatalf("after compacting: %+v", u)
	}
	compact(`{"type":"compaction","status":"completed","completedAt":"2026-12-24T10:30:00Z","afterTokenCount":12000}`)
	if u, _ := th.ContextUsage(); u.UsedTokens != 90_000 {
		t.Fatalf("an older compaction counts: %+v", u)
	}
	compact(`{"type":"compaction","status":"completed","completedAt":"2026-12-24T11:30:00Z"}`)
	if _, ok := th.ContextUsage(); ok {
		t.Fatal("claims to know what a compaction left")
	}
	if _, ok := (&Thread{}).ContextUsage(); ok {
		t.Fatal("usage out of nothing")
	}
}

func TestShortTokens(t *testing.T) {
	for n, want := range map[int]string{999: "999", 1000: "1k", 1250: "1.2k", 45_600: "46k", 999_600: "1m", 1_250_000: "1.2m"} {
		if got := ShortTokens(n); got != want {
			t.Errorf("%d: %q, want %q", n, got, want)
		}
	}
}
