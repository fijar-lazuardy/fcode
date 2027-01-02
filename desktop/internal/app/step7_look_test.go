package app

import (
	"encoding/json"
	"math"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/lokal/desktop/internal/state"
)

// TestToolRowIsOneLine verifies the composer's tool row stays on one horizontal
// line without wrapping or overlap across window widths, text scales, and with
// the right panel open.
func TestToolRowIsOneLine(t *testing.T) {
	cases := []struct {
		name      string
		width     float32
		panelOpen bool
		textStep  int // 1 = 1x, len(textSizes)-1 = 1.35x
	}{
		{"480-1x", 480, false, 1},
		{"480-1.35x", 480, false, len(textSizes) - 1},
		{"600-1x", 600, false, 1},
		{"600-1.35x", 600, false, len(textSizes) - 1},
		{"800-panel-1x", 800, true, 1},
		{"800-panel-1.35x", 800, true, len(textSizes) - 1},
		{"1100-1x", 1100, false, 1},
		{"1100-1.35x", 1100, false, len(textSizes) - 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := repoThread(t)
			h.thread("t1", threadSnap{
				model: &state.ModelSelection{InstanceID: "claude", Model: "opus"},
				extra: map[string]any{"thread": map[string]any{
					"id": "t1", "title": "Fix the bug", "runtimeMode": state.FullAccess,
					"interactionMode": state.BuildMode,
					"modelSelection":  map[string]any{"instanceId": "claude", "model": "opus"},
				}},
			})
			h.a.setTextSize(tc.textStep)
			if tc.panelOpen {
				h.click("Show changes panel")
			}
			h.resize(tc.width, 760)
			h.settle()
			h.withinWindow(tc.width)

			labels := []string{"Add", "Permissions: Full access", "Model", "Send"}
			var rects []ui.Rect
			for _, label := range labels {
				r := h.control(label).Bounds
				if r.W <= 0 || r.H <= 0 {
					t.Fatalf("%q has empty bounds %+v", label, r)
				}
				rects = append(rects, r)
			}
			baseCY := rects[0].Y + rects[0].H/2
			for i, r := range rects {
				cy := r.Y + r.H/2
				if math.Abs(float64(cy-baseCY)) > 2.5 {
					t.Errorf("%q centerY=%v differs from %q centerY=%v (bounds=%+v)", labels[i], cy, labels[0], baseCY, r)
				}
				if i > 0 && rects[i-1].X+rects[i-1].W > r.X+0.5 {
					t.Errorf("%q (%+v) overlaps %q (%+v)", labels[i-1], rects[i-1], labels[i], r)
				}
			}
		})
	}
}

// TestErrorCardTryAgain checks that Try again refills the message box without
// sending, and hides itself when the last user message had attachments or quotes.
func TestErrorCardTryAgain(t *testing.T) {
	runFailed := func(h *harness, msg map[string]any, items []any) {
		h.shell([]state.Project{project}, []state.ThreadSummary{{
			ID: "t1", ProjectID: "p1", Title: "Fix the bug", Status: "failed",
			LatestRunID: "r1", LastError: "Provider is busy.", LastErrorCode: "529",
		}}, 2)
		h.thread("t1", threadSnap{
			runs: []state.Run{{ID: "r1", Ordinal: 1, Status: "failed", UserMessageID: "u1"}},
			items: append(items, map[string]any{
				"id": "e1", "type": "error", "runId": "r1",
				"failure": map[string]any{"message": "Provider is busy."},
			}),
			extra: map[string]any{"messages": []any{msg}},
		})
	}

	t.Run("refills without sending", func(t *testing.T) {
		h := openThread(t, threadSnap{})
		runFailed(h, map[string]any{"id": "u1", "role": "user", "text": "Fix the flaky test"}, []any{
			map[string]any{"id": "u1", "type": "user_message", "text": "Fix the flaky test"},
		})
		dispatchesBefore := len(h.b.sent)
		h.click("Try again")
		if got := h.a.draftText(draftKeyT1); got != "Fix the flaky test" {
			t.Fatalf("draft = %q, want %q", got, "Fix the flaky test")
		}
		for _, s := range h.b.sent[dispatchesBefore:] {
			if s.tag == "dispatch" && s.payload["type"] == "message.dispatch" {
				t.Fatalf("Try again must not auto-send, got %v", s.payload)
			}
		}
	})

	t.Run("hidden with attachments", func(t *testing.T) {
		h := openThread(t, threadSnap{})
		runFailed(h, map[string]any{
			"id": "u1", "role": "user", "text": "Check this",
			"attachments": []any{map[string]any{"type": "image", "id": "img1"}},
		}, nil)
		if h.tt.HasText("Try again") {
			t.Fatal("Try again should be hidden when last user message has attachments")
		}
	})

	t.Run("hidden with quotes", func(t *testing.T) {
		h := openThread(t, threadSnap{})
		runFailed(h, map[string]any{
			"id": "u1", "role": "user", "text": "About this\n\n[quote](t3-citation://v1/c1)",
		}, nil)
		if h.tt.HasText("Try again") {
			t.Fatal("Try again should be hidden when last user message has quotes")
		}
	})
}

// TestStep7LookSnapshots renders the Step 7 boards into testdata/out for visual
// comparison against Penpot.
func TestStep7LookSnapshots(t *testing.T) {
	base := func(t *testing.T) *harness {
		t.Helper()
		h := openThread(t, threadSnap{
			model: &state.ModelSelection{InstanceID: "claude", Model: "sonnet"},
			extra: map[string]any{"thread": map[string]any{
				"id": "t1", "title": "UI look rewrite", "runtimeMode": state.FullAccess,
				"interactionMode": state.BuildMode,
				"modelSelection":  map[string]any{"instanceId": "claude", "model": "sonnet"},
			}},
		})
		h.config(json.RawMessage(twoModels))
		return h
	}

	t.Run("message-boxes", func(t *testing.T) {
		h := base(t)
		h.resize(900, 500)
		h.look("step7-box-empty")

		h.a.draft(draftKeyT1).Set("Make the thread rows easier to read")
		h.settle()
		h.look("step7-box-words")

		h.a.draft(draftKeyT1).Set("")
		h.thread("t1", threadSnap{
			runs:  []state.Run{{ID: "r1", Ordinal: 1, Status: "running"}},
			model: &state.ModelSelection{InstanceID: "claude", Model: "sonnet"},
			extra: map[string]any{"thread": map[string]any{
				"id": "t1", "title": "UI look rewrite", "runtimeMode": state.FullAccess,
				"interactionMode": state.BuildMode,
				"modelSelection":  map[string]any{"instanceId": "claude", "model": "sonnet"},
			}},
		})
		h.look("step7-box-running")

		h.a.draft(draftKeyT1).Set("Use this picture")
		h.a.attachments[draftKeyT1] = []attachment{{id: 1, name: "sidebar.png", size: 42000}}
		h.thread("t1", queueSnap(append([]state.Run{queuedRun("qa", 1, false)}, activeRun)...))
		h.look("step7-box-file-queue")

		h.a.attachments = map[string][]attachment{}
		h.a.draft(draftKeyT1).Set("")
		h.config(json.RawMessage(longModel))
		h.thread("t1", threadSnap{
			model: &state.ModelSelection{InstanceID: "claude", Model: "opus"},
			extra: map[string]any{"thread": map[string]any{
				"id": "t1", "title": "UI look rewrite", "runtimeMode": state.FullAccess,
				"interactionMode": state.BuildMode,
				"modelSelection":  map[string]any{"instanceId": "claude", "model": "opus"},
			}},
		})
		h.resize(480, 500)
		h.look("step7-box-480-long-model")
	})

	t.Run("cards", func(t *testing.T) {
		h := base(t)
		h.resize(900, 600)
		h.thread("t1", threadSnap{
			runs:     running,
			requests: []map[string]any{{"id": "q1", "kind": "command", "status": "pending"}},
			items: []any{map[string]any{
				"id": "a1", "type": "approval_request", "requestId": "q1",
				"prompt": "rm -rf build",
			}},
		})
		h.look("step7-cards-approval")

		h.thread("t1", asks())
		h.click("Postgres")
		h.look("step7-cards-question")

		h.shell([]state.Project{project}, []state.ThreadSummary{{
			ID: "t1", ProjectID: "p1", Title: "UI look rewrite", Status: "failed",
			LatestRunID: "r1", LastError: "Error 529. Nothing was lost.", LastErrorCode: "529",
		}}, 2)
		h.thread("t1", threadSnap{
			runs: []state.Run{{ID: "r1", Ordinal: 1, Status: "failed", UserMessageID: "u1"}},
			items: []any{
				map[string]any{"id": "u1", "type": "user_message", "text": "Fix the test"},
				map[string]any{"id": "e1", "type": "error", "runId": "r1", "failure": map[string]any{"message": "Error 529. Nothing was lost."}},
			},
			extra: map[string]any{"messages": []any{map[string]any{"id": "u1", "role": "user", "text": "Fix the test"}}},
		})
		h.look("step7-cards-error")

		start := time.Now().Add(-130 * time.Second).UTC().Format(time.RFC3339)
		end := time.Now().UTC().Format(time.RFC3339)
		h.shell([]state.Project{project}, []state.ThreadSummary{{
			ID: "t1", ProjectID: "p1", Title: "UI look rewrite",
		}}, 3)
		h.a.prefs.FoldWork = true
		h.thread("t1", threadSnap{
			items: []any{
				map[string]any{"id": "w1", "type": "reasoning", "status": "completed", "text": "Checking theme.go", "startedAt": start, "completedAt": end},
				map[string]any{"id": "w2", "type": "command_execution", "status": "completed", "input": "go test ./...", "exitCode": 0, "startedAt": start, "completedAt": end},
				reply("m1", 2, "Done:\n\n```go\nsize := threadSize.Get()\n```", false),
			},
		})
		h.look("step7-cards-folded")
	})

	t.Run("screens", func(t *testing.T) {
		h := newHarness(t, true, nil)
		h.config(json.RawMessage(twoModels))
		h.b.reply["vcs.refreshStatus"] = func(map[string]any) (any, error) {
			return json.RawMessage(`{"isRepo":true,"refName":"chore/redesign-desktop","hasWorkingTreeChanges":true,"pr":{"number":80,"title":"Redesign desktop app","url":"https://github.com/org/lokal/pull/80","state":"open"}}`), nil
		}
		h.b.reply["vcs.listRefs"] = func(map[string]any) (any, error) {
			return json.RawMessage(`{"isRepo":true,"refs":[{"name":"main","isDefault":true},{"name":"chore/redesign-desktop","current":true}],"nextCursor":null}`), nil
		}
		h.shell([]state.Project{project}, nil, 1)
		h.click("New thread")
		h.resize(1240, 800)
		h.look("step7-new-thread")

		h = withChildren(t,
			childOf("t1", "c1", "Run migration", "waiting", approve),
			childOf("t1", "c2", "Write tests", "running", nil),
			childOf("t1", "c3", "Find the cause", "failed", nil),
			childOf("t1", "c4", "Update the docs", "completed", nil),
		)
		h.childStream("c1", approval("pending"))
		h.resize(1240, 800)
		h.look("step7-child-threads")

		h = base(t)
		h.resize(1240, 800)
		h.click("Model")
		h.look("step7-model-picker")
		h.click("Model")

		h.click("Permissions: Full access")
		h.look("step7-permission-picker")
		h.keys(0, ui.KeyEscape)

		h.thread("t1", threadSnap{items: []any{
			map[string]any{"id": "u1", "type": "user_message", "text": "Why does the settlement fail?"},
			map[string]any{"id": "m1", "type": "assistant_message", "text": "The settlement job reads the ledger first.\n\nA settlement runs at night."},
		}})
		h.find("settlement")
		h.tt.Key(0, ui.KeyEnter)
		h.settle()
		h.look("step7-find-in-thread")
		h.keys(0, ui.KeyEscape)

		h = imageHarness(t, plotPNG(1600, 900))
		h.thread("t1", threadSnap{items: replyItems("![The plot](/w/out/my%20plot.png)")})
		h.settle()
		h.click("Open The plot")
		h.settle()
		h.stale = true
		h.resize(1240, 800)
		h.look("step7-image-viewer")
	})
}
