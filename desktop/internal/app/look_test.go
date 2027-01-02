package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/lokal/desktop/internal/state"
)

// richThread is a sidebar with every state a row has, its first thread open.
func richThread(t *testing.T) *harness {
	h := newHarness(t, true, nil)
	h.b.opts.OnConfig(modeConfig("", ""))
	ago := func(d time.Duration) string { return time.Now().Add(-d).UTC().Format(time.RFC3339) }
	recent, older, run, branch := ago(2*time.Hour), ago(50*time.Hour), "r1", "feat/new-look"
	row := func(id, title, provider string) state.ThreadSummary {
		return state.ThreadSummary{ID: id, ProjectID: "p1", Title: title, Status: "idle", ProviderInstanceID: provider, UpdatedAt: recent}
	}
	threads := []state.ThreadSummary{
		row("t1", "UI look rewrite", "claude"), row("t2", "Phone notifications when a long turn finishes", "muse"),
		row("t3", "Agent team steps", "claude"), row("t4", "Fix the flaky reconnect", "muse"),
		row("t5", "Clean up shell config", "claude"), row("t6", "Release notes", ""),
	}
	threads[0].ActiveRunID, threads[0].Status, threads[0].Branch = &run, "running", &branch
	threads[1].PendingRuntimeRequest = &state.PendingRequest{ID: "q1", Kind: "user_input"}
	threads[2].LatestRunCompletedAt, threads[2].LastVisitedAt = &recent, &older
	threads[3].PinnedAt = &recent
	threads[4].SettledAt = &older
	h.shell([]state.Project{project}, threads, 1)
	h.click("UI look rewrite")
	h.thread("t1", threadSnap{extra: map[string]any{"thread": map[string]any{"id": "t1", "title": "UI look rewrite"}}, items: []any{
		state.TurnItem{ID: "i1", Type: "user_message", Text: "Can you make the threads easier to read in a full-screen window?"},
		reply("m1", 2, "Yes. The row size now comes from one setting:\n\n```go\nsize := threadSize.Get()\n```\n\nChange it in **Settings**, under [Appearance](https://example.com).", false),
	}})
	return h
}

// look puts the pointer out of the way and writes the frame.
func (h *harness) look(name string) {
	h.t.Helper()
	h.tt.MoveTo(ui.Point{X: h.width - 2, Y: h.height - 2})
	h.tt.Advance(time.Second)
	h.snapshot(name)
}

// The pictures are for looking at.
func TestLookSnapshots(t *testing.T) {
	h := richThread(t)
	for _, window := range []struct {
		name string
		w, h float32
	}{{"full", 1920, 1080}, {"default", 1240, 800}, {"narrow", 600, 760}} {
		h.resize(window.w, window.h)
		h.look("look-" + window.name)
	}
	h.resize(1100, 760)
	h.a.draft(h.a.draftKey(h.a.env(envID))).Set("Ship it")
	h.settle()
	h.look("look-send")
	h.thread("t1", threadSnap{runs: []state.Run{{ID: "r1", Ordinal: 1, Status: "running"}}})
	h.look("look-stop")
	h.click("Show changes panel")
	h.look("look-changes")
	h.click("Hide changes panel")
	clickWith(h, ui.Cmd, "Agent team steps")
	h.settle()
	h.look("look-picked")
	h.keys(0, ui.KeyEscape)
	h.a.setThreadSize(0)
	h.settle()
	h.look("look-compact")
	h.a.setThreadSize(len(threadSizes) - 1)
	h.a.setTextSize(len(textSizes) - 1)
	h.settle()
	h.look("look-largest")
	h.openSettings()
	h.look("look-settings-largest")
	h.a.setTextSize(1)
	h.a.setThreadSize(1)
	h.settle()
	h.look("look-settings")
	h.resize(600, 760)
	h.look("look-settings-narrow")
}
