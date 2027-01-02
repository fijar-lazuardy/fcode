package app

import (
	"fmt"
	"testing"

	"github.com/egoist/mygo/ui"
)

func ranCommand(id string, ordinal int, input, status string, exit int) map[string]any {
	f := map[string]any{"input": input}
	if status != "running" {
		f["exitCode"] = exit
	}
	return workItemJSON(id, "command_execution", status, ordinal, f)
}

func foldingThread(t *testing.T, items ...any) *harness {
	h := workHarness(t)
	h.a.prefs.FoldWork = true
	h.thread("t1", threadSnap{items: items})
	return h
}

func TestFoldedWorkOpensToItsStepsAndClosesAgain(t *testing.T) {
	h := foldingThread(t,
		map[string]any{"id": "u1", "type": "user_message", "text": "Why does it fail?"},
		workItemJSON("w1", "reasoning", "completed", 1, map[string]any{"text": "Let me look."}),
		ranCommand("w2", 2, "go test ./...", "completed", 1),
		ranCommand("w3", 3, "git log", "completed", 0),
		reply("m1", 4, "A lock is **missing**.", false),
		ranCommand("w4", 5, "gofmt -l .", "completed", 0),
		reply("m2", 6, "Fixed.", false),
	)
	if h.tt.HasText("Ran: go test") || !h.tt.HasText("3 steps") || !h.tt.HasText("1 Failed") {
		t.Fatalf("not folded, or the failure is hidden: %q", h.tt.Texts())
	}
	if !h.tt.HasText("Ran: gofmt -l .") {
		t.Errorf("a single step needs no fold: %q", h.tt.Texts())
	}
	h.snapshot("folded-work")
	h.click("3 steps")
	for _, want := range []string{"Thinking: Let me look.", "Ran: go test ./...", "Ran: git log"} {
		if !h.tt.HasText(want) {
			t.Errorf("open, it lacks %q: %q", want, h.tt.Texts())
		}
	}
	h.snapshot("folded-work-open")
	h.click("3 steps")
	if h.tt.HasText("Ran: git log") {
		t.Errorf("it did not close: %q", h.tt.Texts())
	}
}

// While the agent works, the line has to say what it is doing.
func TestFoldedWorkFollowsTheRunningTurn(t *testing.T) {
	h := foldingThread(t, ranCommand("w1", 1, "go build", "completed", 0), ranCommand("w2", 2, "go test ./...", "running", 0))
	if !h.tt.HasText("2 steps · Ran: go test ./...") {
		t.Fatalf("texts %q", h.tt.Texts())
	}
	h.update(2, ranCommand("w2", 2, "go test ./...", "completed", 1))
	if !h.tt.HasText("1 Failed") || h.tt.HasText("go test") {
		t.Fatalf("after it ended: %q", h.tt.Texts())
	}
	h.update(3, ranCommand("w3", 3, "go vet", "running", 0))
	if !h.tt.HasText("3 steps · Ran: go vet") {
		t.Fatalf("after another began: %q", h.tt.Texts())
	}
}

func TestFoldedWorkDetectsEarlierParallelRunningStep(t *testing.T) {
	h := foldingThread(t,
		ranCommand("w1", 1, "go test ./...", "running", 0),
		ranCommand("w2", 2, "go vet ./...", "completed", 0),
	)
	if !h.tt.HasText("Working") || !h.tt.HasText("2 steps · Ran: go test ./...") {
		t.Fatalf("expected Working with earlier running step, got %q", h.tt.Texts())
	}
}

// What an agent shows or asks is for the user, not a step to fold away.
func TestFoldingKeepsWhatIsForTheUser(t *testing.T) {
	h := foldingThread(t,
		ranCommand("w1", 1, "make", "completed", 0), ranCommand("w2", 2, "make plot", "completed", 0),
		workItemJSON("d1", "dynamic_tool", "completed", 3, map[string]any{"toolName": "mcp__t3-code__send_to_user", "output": map[string]any{"sentMessage": "Here is the plan"}}),
		workItemJSON("e1", "error", "failed", 4, map[string]any{"failure": map[string]any{"message": "Out of memory"}}),
	)
	if !h.tt.HasText("Here is the plan") || !h.tt.HasText("Out of memory") || !h.tt.HasText("2 steps") {
		t.Fatalf("texts %q", h.tt.Texts())
	}
}

// Folding makes the list shorter than the thread, which must not send find to
// another row.
func TestFindGoesToAMessageBelowFoldedWork(t *testing.T) {
	var items []any
	for i := range 40 {
		items = append(items, ranCommand(fmt.Sprint("a", i), 3*i, "ls", "completed", 0), ranCommand(fmt.Sprint("b", i), 3*i+1, "pwd", "completed", 0),
			reply(fmt.Sprint("m", i), 3*i+2, fmt.Sprintf("Reply number%d.", i), false))
	}
	h := foldingThread(t, items...)
	h.stale = true // it scrolls
	for _, i := range []int{3, 31} {
		h.find(fmt.Sprintf("number%d.", i))
		h.tt.Key(0, ui.KeyEnter)
		h.settle()
		if box, ok := h.tt.Find(fmt.Sprintf("Reply number%d.", i)); !ok || box.H == 0 || box.Y < 48 || box.Y > 700 {
			t.Errorf("reply %d is at %+v, out of sight", i, box)
		}
	}
}
