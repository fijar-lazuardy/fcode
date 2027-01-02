package app

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/lokal/desktop/internal/state"
)

// An error row is often all the user has to go on, so it shows the whole reason
// the server gave, and lets them copy it.
func TestErrorRowShowsWhyItFailed(t *testing.T) {
	const resetAt = "2026-11-28T10:00:00.000Z"
	at, _ := time.Parse(time.RFC3339, resetAt)
	for _, tc := range []struct {
		name    string
		failure map[string]any
		want    []string
	}{
		{"message", map[string]any{"class": "provider_error", "message": "API Error: 529 overloaded.\nTry again in a few minutes, or pick another model for the rest of this thread. Request req_" + strings.Repeat("0123456789", 12), "code": nil, "retryable": true},
			[]string{"API Error: 529 overloaded.", "pick another model", strings.Repeat("0123456789", 12)}},
		{"limit", map[string]any{"class": "usage_limit", "message": "Usage limit reached.", "code": nil, "retryable": false, "resetAt": resetAt},
			[]string{"Usage limit reached.", "Retry after " + at.Local().Format("Jan 2, 15:04")}},
		{"none", nil, []string{"Error"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := openThread(t, threadSnap{items: []any{map[string]any{"id": "e1", "type": "error", "status": "failed", "failure": tc.failure}}})
			h.snapshot("error-" + tc.name)
			all := strings.Join(h.tt.Texts(), "\n")
			for _, want := range tc.want {
				if !strings.Contains(all, want) {
					t.Errorf("%q is not shown; texts %q", want, h.tt.Texts())
				}
			}
			if tc.name != "message" {
				return
			}
			row, _ := h.tt.Find(tc.failure["message"].(string))
			if row.H < 50 {
				t.Errorf("the reason is %v high, so it does not wrap", row.H)
			}
			h.tt.Drag(ui.Point{X: row.X + 2, Y: row.Y + 5}, ui.Point{X: row.X + row.W - 2, Y: row.Y + row.H - 5})
			h.tt.Key(ui.Cmd, ui.KeyC)
			if got := h.tt.Clipboard(); !strings.Contains(got, "pick another model") {
				t.Errorf("copied %q", got)
			}
			h.resize(480, 760)
			h.snapshot("error-" + tc.name + "-narrow")
			h.withinWindow(480)
		})
	}
}

// An empty error matches no row: an old one with no message would stand for
// the failure and hide it.
func TestAFailureWithoutAMessageHasNoRow(t *testing.T) {
	th := &state.Thread{Visible: []state.Row{{Item: state.TurnItem{ID: "old", Type: "error", Raw: json.RawMessage(`{"failure":{}}`)}}}}
	if id := failureRowID(th, state.ThreadSummary{LatestRunID: "r2"}); id != "" {
		t.Fatalf("the failure is said by %q", id)
	}
}
