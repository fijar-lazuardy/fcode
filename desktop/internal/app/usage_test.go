package app

import (
	"encoding/json"
	"errors"
	"image/color"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/lokal/desktop/internal/auth"
	"github.com/fijar-lazuardy/lokal/desktop/internal/session"
	"github.com/fijar-lazuardy/lokal/desktop/internal/state"
)

func usageWindow(id, kind, label string, used float64, resets time.Duration, mins int) map[string]any {
	w := map[string]any{"id": id, "kind": kind, "label": label, "usedPercent": used}
	if resets > 0 {
		// Half a minute over, so the countdown does not tick down mid-test.
		w["resetsAt"] = time.Now().Add(resets + 30*time.Second).UTC().Format(time.RFC3339)
		w["windowDurationMins"] = mins
	}
	return w
}

func limitsProvider(id, driver, name, email string, limits map[string]any) map[string]any {
	return map[string]any{
		"instanceId": id, "driver": driver, "displayName": name, "enabled": true, "installed": true,
		"status": "ready", "auth": map[string]any{"email": email}, "models": []any{}, "usageLimits": limits,
	}
}

func usageConfig(providers ...any) json.RawMessage {
	raw, _ := json.Marshal(map[string]any{"type": "snapshot", "config": map[string]any{"providers": providers}})
	return raw
}

func claudeLimits(checkedAt string, used float64) map[string]any {
	return map[string]any{"checkedAt": checkedAt, "resetCredits": map[string]any{"availableCount": 1}, "windows": []any{
		usageWindow("five_hour", "session", "Session", used, 188*time.Minute, 300),
		usageWindow("seven_day", "weekly", "Weekly", 42, 768*time.Minute, 10080),
	}}
}

func TestUsagePageShowsLimitsAndRefreshes(t *testing.T) {
	h := newHarness(t, true, nil)
	h.shell([]state.Project{project}, []state.ThreadSummary{{ID: "t1", ProjectID: "p1", Title: "Fix the bug"}}, 1)
	h.b.opts.OnConfig(usageConfig(
		limitsProvider("claude", "claudeAgent", "Claude", "a@b.c", claudeLimits("2026-12-22T01:00:00Z", 4)),
		limitsProvider("agy", "antigravity", "Antigravity", "", map[string]any{"checkedAt": "2026-12-22T01:00:00Z", "windows": []any{
			usageWindow("3p-weekly", "weekly", "Claude & GPT (shared) · Weekly", 0, 0, 0),
			usageWindow("gemini-weekly", "weekly", "Gemini · Weekly", 14, 132*time.Hour, 10080),
			usageWindow("gemini-5h", "session", "Gemini · 5-hour", 4, 185*time.Minute, 300),
		}}),
		limitsProvider("codex", "codex", "Codex", "", map[string]any{
			"checkedAt": "2026-12-22T01:00:00Z", "windows": []any{}, "unavailable": map[string]any{"reason": "probeFailed"},
		}),
		limitsProvider("api", "opencode", "OpenCode", "", map[string]any{
			"checkedAt": "2026-12-22T01:00:00Z", "windows": []any{}, "unavailable": map[string]any{"reason": "unsupported"},
		}),
	))
	h.click("Fix the bug")
	h.click("Usage")
	if h.b.last("server.refreshProviders") == nil {
		t.Fatal("opening the page did not ask for current limits")
	}
	for _, want := range []string{"Session", "4%", "used", "3h 8m", "42%", "12h 48m", "Gemini · 5-hour", "14%", "5d 12h", "0%", "Could not read limits."} {
		if !h.tt.HasText(want) {
			t.Errorf("missing %q in %q", want, h.tt.Texts())
		}
	}
	if h.tt.HasText("OpenCode") {
		t.Error("a provider without subscription limits is listed")
	}
	h.snapshot("usage-limits")
	h.resize(480, 760)
	h.snapshot("usage-limits-narrow")
	h.resize(1100, 760)
	h.settle()

	h.a.usage.server.Set("gone")
	h.settle()
	if h.a.usage.server.Peek() != allServers {
		t.Fatal("a filter for a server that is gone was kept")
	}

	// A new reading arrives on the config stream while the page is open.
	raw, _ := json.Marshal(map[string]any{"type": "providerStatusDeltas", "payload": map[string]any{"providers": []any{
		limitsProvider("claude", "claudeAgent", "Claude", "a@b.c", claudeLimits("2026-12-22T02:00:00Z", 70)),
	}}})
	h.b.opts.OnConfig(raw)
	h.settle()
	if !h.tt.HasText("70%") {
		t.Fatalf("the new reading is not shown: %q", h.tt.Texts())
	}

	// Reopening soon after does not probe every provider again; the button does.
	calls := func() (n int) {
		for _, s := range h.b.sent {
			if s.tag == "server.refreshProviders" {
				n++
			}
		}
		return n
	}
	h.keys(0, ui.KeyEscape)
	if h.a.page != pageThread || h.a.threadID != "t1" {
		t.Fatalf("Escape went to page %d, thread %q", h.a.page, h.a.threadID)
	}
	h.click("Usage")
	if n := calls(); n != 1 {
		t.Fatalf("%d refreshes after reopening, want 1", n)
	}
	h.b.reply["server.refreshProviders"] = func(map[string]any) (any, error) { return nil, errors.New("probe broke") }
	h.click("Refresh usage")
	if n := calls(); n != 2 || !h.tt.HasText("probe broke") {
		t.Fatalf("%d refreshes, texts %q", n, h.tt.Texts())
	}
}

// Two servers signed in to one subscription share its quota, so it shows once,
// with the newest good reading.
func TestUsageMergesOneAccountAcrossServers(t *testing.T) {
	h := newHarness(t, true, nil)
	h.b.opts.OnConfig(usageConfig(limitsProvider("claude", "claudeAgent", "Claude", "A@b.c", claudeLimits("2026-12-22T02:00:00Z", 30))))
	h.a.addEnv(auth.Credential{EnvironmentID: "env-2", Label: "laptop", HTTPBase: "http://laptop:3773"})
	h.b.opts.OnState(session.State{Kind: session.Ready})
	h.b.opts.OnConfig(usageConfig(
		limitsProvider("claude", "claudeAgent", "Claude", "a@b.c", claudeLimits("2026-12-22T01:00:00Z", 4)),
		limitsProvider("work", "claudeAgent", "Claude", "work@b.c", claudeLimits("2026-12-22T01:00:00Z", 80)),
	))
	h.a.usage.server.Set(allServers)
	got := h.a.usageAccounts()
	if len(got) != 2 || len(got[0].servers) != 2 || got[0].provider.UsageLimits.Windows[0].UsedPercent != 30 {
		t.Fatalf("accounts %+v", got)
	}
	// A failed probe never replaces a good reading, however new.
	h.b.opts.OnConfig(usageConfig(limitsProvider("claude", "claudeAgent", "Claude", "a@b.c", map[string]any{
		"checkedAt": "2026-12-22T09:00:00Z", "windows": []any{}, "unavailable": map[string]any{"reason": "probeFailed"},
	})))
	if got = h.a.usageAccounts(); len(got) != 1 || got[0].provider.UsageLimits.Notice() != "" {
		t.Fatalf("accounts %+v", got)
	}
	h.click("Usage")
	if !h.tt.HasText("box, laptop") {
		t.Fatalf("servers not named: %q", h.tt.Texts())
	}
	h.snapshot("usage-two-servers")
}

// Both meters fill with what is used, not with what is left.
func TestMetersFillWithWhatIsUsed(t *testing.T) {
	h := newHarness(t, true, nil)
	h.shell([]state.Project{project}, []state.ThreadSummary{{ID: "t1", ProjectID: "p1", Title: "Fix the bug"}}, 1)
	h.config(claudeIs(limits(`{"id":"five_hour","kind":"session","label":"Session","usedPercent":25}`)))
	h.click("Fix the bug")
	h.thread("t1", threadSnap{model: onClaude})

	// fill tells where along the meter's box, at height y, its color changes.
	fill := func(name string, y func(ui.Rect) float32) {
		t.Helper()
		r, ok := h.tt.Find(name)
		if !ok {
			t.Fatalf("no meter %q in %q", name, h.tt.Texts())
		}
		img := h.tt.Image()
		scale := float32(img.Bounds().Dx()) / h.width
		at := func(share float32) color.Color {
			return img.At(int((r.X+r.W*share)*scale), int(y(r)*scale))
		}
		if at(0.1) != at(0.2) || at(0.4) != at(0.9) || at(0.2) == at(0.4) {
			t.Errorf("%q does not fill a quarter: %v %v %v %v", name, at(0.1), at(0.2), at(0.4), at(0.9))
		}
	}

	h.click("Context window: not reported yet")
	h.shows("25% used")
	fill("Session: 25% used", func(r ui.Rect) float32 { return r.Y + r.H - 2 })
	h.click("All usage")
	h.shows("25%", "used")
	fill("Session: 25% used", func(r ui.Rect) float32 { return r.Y + 2 })
}

// The figure, the meter and the warning go by one percentage: rounded, and
// nothing once the window has reset.
func TestAUsageReadingHasOnePercentage(t *testing.T) {
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	w := state.UsageWindow{Label: "Session", UsedPercent: 79.6, ResetsAt: "2026-12-01T13:00:00Z"}
	if r := readUsage(w, "codex", 0, now); r.percent != 80 || r.warningColor() != meterColor(80) {
		t.Errorf("before the reset: %d%%, %v", r.percent, r.warningColor())
	}
	w.UsedPercent = 97
	if r := readUsage(w, "codex", 0, now.Add(2*time.Hour)); r.percent != 0 || r.warningColor() != meterColor(0) || r.warning() != "" {
		t.Errorf("after the reset: %d%%, %v, %q", r.percent, r.warningColor(), r.warning())
	}
}
