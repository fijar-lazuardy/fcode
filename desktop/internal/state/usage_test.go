package state

import (
	"encoding/json"
	"testing"
	"time"
)

var usageNow = time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)

func in(d time.Duration) string { return usageNow.Add(d).Format(time.RFC3339) }

// The tick and the pace word must agree: quota left is compared with time left.
func TestUsageWindowPaceFollowsTheClock(t *testing.T) {
	for _, tc := range []struct {
		used float64
		want string
	}{{10, "under"}, {48, "on"}, {60, "ahead"}} {
		w := UsageWindow{UsedPercent: tc.used, WindowDurationMins: 300, ResetsAt: in(150 * time.Minute)}
		if left, ok := w.TimeLeft(usageNow); !ok || left != 50 {
			t.Fatalf("time left = %v, %v; want 50", left, ok)
		}
		if got := w.Pace(usageNow); got != tc.want {
			t.Errorf("%v%% used halfway: pace %q, want %q", tc.used, got, tc.want)
		}
	}
	if got := (UsageWindow{UsedPercent: 60}).Pace(usageNow); got != "" {
		t.Errorf("a window without a clock has pace %q", got)
	}
}

func TestUsageWindowResetsIn(t *testing.T) {
	for d, want := range map[time.Duration]string{
		132 * time.Hour:   "5d 12h",
		188 * time.Minute: "3h 8m",
		9 * time.Minute:   "9m",
		20 * time.Second:  "now",
		-time.Hour:        "now",
	} {
		if got := (UsageWindow{ResetsAt: in(d)}).ResetsIn(usageNow); got != want {
			t.Errorf("%v: %q, want %q", d, got, want)
		}
	}
	if got := (UsageWindow{}).ResetsIn(usageNow); got != "" {
		t.Errorf("unknown reset shows %q", got)
	}
}

// A spent week blocks Claude's session, so showing its unused quota would mislead.
func TestSpentWeekClosesTheSession(t *testing.T) {
	limits := UsageLimits{Windows: []UsageWindow{
		{ID: "seven_day", Kind: "weekly", UsedPercent: 100, ResetsAt: in(48 * time.Hour)},
		{ID: "five_hour", Kind: "session", UsedPercent: 4, ResetsAt: in(3 * time.Hour), WindowDurationMins: 300},
	}}
	got := limits.DisplayWindows("claudeAgent", usageNow)
	if got[0].ID != "five_hour" || got[0].Used() != 100 || got[0].ResetsIn(usageNow) != "2d 0h" {
		t.Fatalf("blocked session = %+v", got[0])
	}
	if limits.Windows[1].UsedPercent != 4 {
		t.Fatal("changed the reported window")
	}
	// A spent model-only week leaves the session usable.
	limits.Windows[0].ID = "seven_day_fable"
	if got := limits.DisplayWindows("claudeAgent", usageNow); got[0].Used() != 4 {
		t.Fatalf("session = %+v", got[0])
	}
	// Nor does a spent week that has reset since the server looked.
	limits.Windows[0].ID, limits.Windows[0].ResetsAt = "seven_day", in(-time.Hour)
	if got := limits.DisplayWindows("claudeAgent", usageNow); got[0].Used() != 4 {
		t.Fatalf("session after the week reset = %+v", got[0])
	}
}

func TestAntigravityWindowsGroupByModelFamily(t *testing.T) {
	limits := UsageLimits{Windows: []UsageWindow{
		{ID: "3p-weekly", Kind: "weekly"}, {ID: "gemini-weekly", Kind: "weekly"},
		{ID: "3p-5h", Kind: "session"}, {ID: "gemini-5h", Kind: "session"},
	}}
	var ids []string
	for _, w := range limits.DisplayWindows("antigravity", usageNow) {
		ids = append(ids, w.ID)
	}
	raw, _ := json.Marshal(ids)
	if string(raw) != `["gemini-5h","gemini-weekly","3p-5h","3p-weekly"]` {
		t.Fatalf("order %s", raw)
	}
}

func TestTightestWindowCountsOnlyWhatStopsTheModel(t *testing.T) {
	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	w := func(id string, used float64) UsageWindow {
		return UsageWindow{ID: id, UsedPercent: used, ResetsAt: "2026-12-25T00:00:00Z"}
	}
	refilled := w("five_hour", 100)
	refilled.ResetsAt = "2026-12-24T11:00:00Z"
	only := w("extra", 99)
	only.ModelIDs = []string{"big"}
	for _, tc := range []struct {
		name, driver, model string
		windows             []UsageWindow
		want                string
	}{
		{"the fullest", "claudeAgent", "claude-haiku", []UsageWindow{w("five_hour", 40), w("seven_day", 95)}, "seven_day"},
		{"another model's week", "claudeAgent", "claude-haiku", []UsageWindow{w("five_hour", 40), w("seven_day_opus", 100)}, "five_hour"},
		{"its own week", "claudeAgent", "claude-opus-5-6", []UsageWindow{w("five_hour", 40), w("seven_day_opus", 100)}, "seven_day_opus"},
		{"refilled since", "claudeAgent", "claude-haiku", []UsageWindow{refilled}, ""},
		{"named models", "pi", "small", []UsageWindow{only, w("all", 10)}, "all"},
		{"a plan's credit cap", "codex", "gpt", []UsageWindow{w("primary", 20), w("individual", 100)}, "primary"},
		{"credits alone", "codex", "gpt", []UsageWindow{w("individual", 100)}, "individual"},
		{"either pool", "cursor", "auto", []UsageWindow{w("apiPercentUsed", 100), w("autoPercentUsed", 5)}, "autoPercentUsed"},
		{"the paid pool", "cursor", "gpt-6", []UsageWindow{w("apiPercentUsed", 100), w("autoPercentUsed", 5)}, "apiPercentUsed"},
	} {
		got, ok := Provider{Driver: tc.driver, UsageLimits: &UsageLimits{Windows: tc.windows}}.TightestWindow(tc.model, now)
		if got.ID != tc.want || ok != (tc.want != "") {
			t.Errorf("%s: got %q, want %q", tc.name, got.ID, tc.want)
		}
	}
}

func TestUsageWindowUsed(t *testing.T) {
	for percent, want := range map[float64]int{-5: 0, 0: 0, 41.5: 42, 99.4: 99, 100: 100, 130: 100} {
		if got := (UsageWindow{UsedPercent: percent}).Used(); got != want {
			t.Errorf("Used() of %v%% = %d, want %d", percent, got, want)
		}
	}
}
