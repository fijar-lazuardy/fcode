package app

import (
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/lokal/desktop/internal/rpc"
	"github.com/fijar-lazuardy/lokal/desktop/internal/state"
)

func queuedRun(id string, position int, held bool) state.Run {
	return state.Run{ID: id, Ordinal: position + 1, Status: "queued", UserMessageID: "m-" + id, QueuePosition: &position, QueueHeld: held}
}

var activeRun = state.Run{ID: "r1", Ordinal: 1, Status: "running", UserMessageID: "m-r1", ActiveAttemptID: ptr("at1"), ProviderThreadID: ptr("pt1")}

// queueSnap is a thread whose provider can steer, with three known messages.
func queueSnap(runs ...state.Run) threadSnap {
	return threadSnap{runs: runs, extra: map[string]any{
		"messages": []any{
			map[string]any{"id": "m-qa", "role": "user", "text": "Then run the tests\nand report"},
			map[string]any{"id": "m-qb", "role": "user", "text": "Update the changelog with everything that changed since the last release, by area",
				"attachments": []any{map[string]any{"type": "image", "id": "img"}}},
			map[string]any{"id": "m-qc", "role": "user", "text": "Open a pull request"},
		},
		"providerThreads":  []any{map[string]any{"id": "pt1", "appThreadId": "t1", "providerSessionId": "s1"}},
		"providerTurns":    []any{map[string]any{"id": "turn1", "runAttemptId": "at1", "status": "running"}},
		"providerSessions": []any{map[string]any{"id": "s1", "status": "running", "capabilities": map[string]any{"turns": map[string]any{"supportsActiveSteering": true}}}},
	}}
}

func threeQueued(held bool) []state.Run {
	return []state.Run{queuedRun("qc", 3, held), queuedRun("qa", 1, held), queuedRun("qb", 2, held)}
}

// wantCommand checks the newest command's whole payload: the server rejects or
// misreads a queue command with a wrong run id, and an edit that carried
// attachments would replace the message's.
func (h *harness) wantCommand(want map[string]any) {
	h.t.Helper()
	got := maps.Clone(h.b.last("dispatch"))
	if got["commandId"] == "" || got["commandId"] == nil {
		h.t.Fatalf("no command id in %v", got)
	}
	delete(got, "commandId")
	want["threadId"] = "t1"
	if !maps.Equal(got, want) {
		h.t.Fatalf("sent %v\nwant %v", got, want)
	}
}

func TestQueueShowsDeliveryOrderAndSendsCommands(t *testing.T) {
	h := openThread(t, queueSnap(append(threeQueued(false), activeRun)...))
	order := []string{"Then run the tests", "Update the changelog with everything that changed since the last release, by area", "Open a pull request"}
	last := float32(-1)
	for _, text := range order {
		r, ok := h.tt.Find(text)
		if !ok || r.Y <= last {
			t.Fatalf("%q missing or out of delivery order in %q", text, h.tt.Texts())
		}
		last = r.Y
	}
	if h.tt.HasText("Resume") {
		t.Fatal("Resume shown for a queue that is not held")
	}
	h.snapshot("queue")
	h.resize(480, 760)
	h.snapshot("queue-narrow")
	h.resize(1100, 760)
	h.settle()

	h.queueMenu(3, "Move up")
	h.wantCommand(map[string]any{"type": "queued-run.reorder", "runId": "qc", "beforeRunId": "qb"})
	h.queueMenu(1, "Move down")
	h.wantCommand(map[string]any{"type": "queued-run.reorder", "runId": "qa", "beforeRunId": "qc"})
	h.queueMenu(2, "Move down") // past the last one: no run to go before
	h.wantCommand(map[string]any{"type": "queued-run.reorder", "runId": "qb", "beforeRunId": nil})
	h.click("Remove message 2")
	h.wantCommand(map[string]any{"type": "queued-run.cancel", "runId": "qb"})
	h.queueMenu(2, "Send into running turn")
	h.wantCommand(map[string]any{"type": "queued-message.promote-to-steer", "queuedRunId": "qb", "targetRunId": "r1"})

	h.openMenu("Actions for queued message 1")
	if entry, ok := h.menuEntry("Move up", false); !ok || !entry.Disabled {
		t.Fatalf("Move up on first message: %+v ok=%v", entry, ok)
	}
	h.closeMenu()
	h.openMenu("Actions for queued message 3")
	if entry, ok := h.menuEntry("Move down", false); !ok || !entry.Disabled {
		t.Fatalf("Move down on last message: %+v ok=%v", entry, ok)
	}
	h.closeMenu()
}

func TestSendNowHiddenWhereTheProviderCannotSteer(t *testing.T) {
	snap := queueSnap(activeRun, queuedRun("qa", 1, false))
	snap.extra["providerSessions"] = []any{map[string]any{"id": "s1", "status": "running", "capabilities": map[string]any{"turns": map[string]any{"supportsInterrupt": true}}}}
	h := openThread(t, snap)
	if !h.tt.HasText("Then run the tests") {
		t.Fatalf("texts %q", h.tt.Texts())
	}
	h.openMenu("Actions for queued message 1")
	if _, ok := h.menuEntry("Send into running turn", false); ok {
		t.Fatal("offered to steer a provider that cannot")
	}
	h.closeMenu()
}

// Stop holds the queue. Without a way out here, the user's messages would
// wait for good.
func TestStoppedQueueIsHeldThenResumed(t *testing.T) {
	h := openThread(t, queueSnap(append(threeQueued(false), activeRun)...))
	h.click("Stop")
	h.wantCommand(map[string]any{"type": "run.interrupt", "runId": "r1", "holdQueue": true})
	h.openMenu("Actions for queued message 1")
	if _, ok := h.menuEntry("Send into running turn", false); ok {
		t.Fatal("offered to steer a turn that is stopping")
	}
	h.closeMenu()

	stopped := activeRun
	stopped.Status = "interrupted"
	h.thread("t1", queueSnap(append(threeQueued(true), stopped)...))
	if !h.tt.HasText("Queue paused") {
		t.Fatalf("hold not shown: %q", h.tt.Texts())
	}
	if h.tt.HasText("Add a message for after this") {
		t.Fatal("the composer still acts as if a turn runs")
	}
	h.snapshot("queue-held")
	h.resize(480, 760)
	h.snapshot("queue-held-narrow")
	h.resize(1100, 760)
	h.settle()

	h.queueMenu(2, "Send now")
	h.wantCommand(map[string]any{"type": "queued-run.start", "runId": "qb"})

	h.b.reply["dispatch"] = func(map[string]any) (any, error) {
		return nil, &rpc.FailError{Tag: "OrchestrationError", Message: "Continue the limited thread before resuming its queue."}
	}
	h.click("Resume")
	h.wantCommand(map[string]any{"type": "queue.resume"})
	if !h.tt.HasText("Not resumed: Continue the limited thread") {
		t.Fatalf("refusal not shown: %q", h.tt.Texts())
	}
	delete(h.b.reply, "dispatch")
	h.click("Resume")
	h.thread("t1", queueSnap(append(threeQueued(false), stopped)...))
	if h.tt.HasText("Queue paused") || h.tt.HasText("Not resumed") || !h.tt.HasText("Then run the tests") {
		t.Fatalf("still paused: %q", h.tt.Texts())
	}
}

// A message queued after the hold runs on; the older ones still wait, and the
// header must not claim either state for all of them.
func TestPartlyHeldQueueTellsWhichWait(t *testing.T) {
	h := openThread(t, queueSnap(activeRun, queuedRun("qa", 1, true), queuedRun("qb", 2, false)))
	if !h.tt.HasText("2 queued, 1 paused") || !h.tt.HasText("Paused") || !h.tt.HasText("Resume") {
		t.Fatalf("texts %q", h.tt.Texts())
	}
}

func (h *harness) startEdit(add string) {
	h.t.Helper()
	h.queueMenu(1, "Edit")
	h.tt.Key(ui.Cmd, ui.KeyA)
	h.tt.Type(add)
	h.settle()
}

func TestEditKeepsAttachmentsByLeavingThemOut(t *testing.T) {
	h := openThread(t, queueSnap(activeRun, queuedRun("qb", 1, false)))
	h.startEdit("Shorter changelog")
	h.snapshot("queue-edit")
	h.resize(480, 760)
	h.snapshot("queue-edit-narrow")
	h.resize(1100, 760)
	h.settle()
	h.tt.Key(0, ui.KeyEnter)
	h.settle()
	h.wantCommand(map[string]any{"type": "queued-run.edit", "runId": "qb", "text": "Shorter changelog"})
	if h.a.queueEdits[envID+"/t1"] != nil {
		t.Fatal("editor still open after the save")
	}
	h.tt.Type("next") // the keyboard goes back to the composer
	h.settle()
	if got := h.a.draftText(envID + "/t1"); got != "next" {
		t.Fatalf("draft %q after the save", got)
	}
}

// The server takes such an edit, and the turn then fails.
func TestTooLongEditIsNotSaved(t *testing.T) {
	h := openThread(t, queueSnap(activeRun, queuedRun("qb", 1, false)))
	h.stale = true // a view made anew is not scrolled
	h.startEdit("x")
	h.a.queueEdits[draftKeyT1].text.Set(strings.Repeat("abcd ", maxMessageChars/5) + "e")
	h.settle()
	h.tt.Key(0, ui.KeyEnter)
	h.settle()
	h.shows("This message is 1 character over the limit")
	if h.b.last("dispatch") != nil || h.a.queueEdits[draftKeyT1] == nil {
		t.Fatal("the edit was saved")
	}
}

func TestEscapeLeavesTheMessageAlone(t *testing.T) {
	h := openThread(t, queueSnap(activeRun, queuedRun("qa", 1, false)))
	h.startEdit("Never mind")
	h.tt.Key(0, ui.KeyEscape)
	h.settle()
	if cmd := h.b.last("dispatch"); cmd != nil || h.a.queueEdits[envID+"/t1"] != nil {
		t.Fatalf("sent %v, edit %v", cmd, h.a.queueEdits)
	}
}

// The turn can end while the user types, and the queued message then goes out
// as it was. What they typed must survive, next to any draft they had.
func TestRunStartingDuringAnEditMovesTheTextToTheComposer(t *testing.T) {
	started := queuedRun("qa", 1, false)
	started.Status, started.QueuePosition = "running", nil

	h := openThread(t, queueSnap(activeRun, queuedRun("qa", 1, false)))
	h.tt.Type("my draft")
	h.settle()
	h.startEdit("Run only the unit tests")
	h.thread("t1", queueSnap(started))
	if got := h.a.draftText(envID + "/t1"); got != "my draft\n\nRun only the unit tests" {
		t.Fatalf("draft %q", got)
	}
	if !h.tt.HasText("left the queue before your edit was saved") {
		t.Fatalf("not told: %q", h.tt.Texts())
	}
	h.snapshot("queue-edit-rescued")
	h.tt.Type("!")
	h.settle()
	if got := h.a.draftText(envID + "/t1"); got != "my draft\n\nRun only the unit tests!" {
		t.Fatalf("writing on gives %q", got)
	}

	// Opening the editor without typing leaves nothing to keep.
	h = openThread(t, queueSnap(activeRun, queuedRun("qa", 1, false)))
	h.queueMenu(1, "Edit")
	h.thread("t1", queueSnap(started))
	if got := h.a.draftText(envID + "/t1"); got != "" || h.tt.HasText("left the queue") {
		t.Fatalf("draft %q, texts %q", got, h.tt.Texts())
	}
}

// The save itself can lose the race: the server refuses it, whether or not the
// client has heard yet that the run started.
func TestRefusedEditIsNotLost(t *testing.T) {
	h := openThread(t, queueSnap(activeRun, queuedRun("qa", 1, false)))
	started := queuedRun("qa", 1, false)
	started.Status = "running"
	h.startEdit("Run only the unit tests")
	h.b.reply["dispatch"] = func(map[string]any) (any, error) {
		return nil, &rpc.FailError{Tag: "OrchestrationError", Message: "Run qa is not queued."}
	}
	h.click("Save")
	if !h.tt.HasText("Not saved: Run qa is not queued.") || h.a.queueEdits[envID+"/t1"].text.Peek() != "Run only the unit tests" {
		t.Fatalf("texts %q", h.tt.Texts())
	}
	h.thread("t1", queueSnap(started))
	if got := h.a.draftText(envID + "/t1"); got != "Run only the unit tests" {
		t.Fatalf("draft %q", got)
	}
}

// While a save is on its way the run may start, but the reply decides: taking
// the text back early would send it twice.
func TestSaveInFlightDecidesTheRace(t *testing.T) {
	h := openThread(t, queueSnap(activeRun, queuedRun("qa", 1, false)))
	started := queuedRun("qa", 1, false)
	started.Status = "running"
	h.startEdit("Run only the unit tests")
	h.tt.Key(0, ui.KeyEnter) // the reply waits in the window's queue until settle
	h.w.mu.Lock()
	reply := slices.Clone(h.w.pending)
	h.w.pending = nil
	h.w.mu.Unlock()
	if len(reply) == 0 {
		t.Fatal("no reply pending")
	}
	h.thread("t1", queueSnap(started))
	if got := h.a.draftText(envID + "/t1"); got != "" {
		t.Fatalf("took the text back before the reply: %q", got)
	}
	for _, fn := range reply {
		fn()
	}
	h.settle()
	if got := h.a.draftText(envID + "/t1"); got != "" || h.a.queueEdits[envID+"/t1"] != nil {
		t.Fatalf("draft %q after a save that worked", got)
	}
}
