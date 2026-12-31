package app

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/fcode/desktop/internal/state"
)

func TestSendButtonSendsAndStopReplacesIt(t *testing.T) {
	h := openThread(t, threadSnap{})
	h.click("Message")
	h.tt.Type("hello")
	h.click("Send")
	if cmd := h.b.last("dispatch"); cmd == nil || cmd["type"] != "message.dispatch" || cmd["text"] != "hello" {
		t.Fatalf("sent %v", cmd)
	}
	if h.a.draftText(envID+"/t1") != "" {
		t.Fatalf("draft kept %q", h.a.draftText(envID+"/t1"))
	}
	h.thread("t1", threadSnap{runs: running})
	if h.tt.HasText("Send") || !h.tt.HasText("Stop") {
		t.Fatalf("while running: %q", h.tt.Texts())
	}
}

// Someone types while the agent works: the text area must stay the same one,
// or they lose the focus and their place in the text.
func TestTypingGoesOnWhileTheThreadChanges(t *testing.T) {
	h := openThread(t, threadSnap{})
	h.click("Message")
	h.tt.Type("helo")
	h.tt.Key(0, ui.KeyLeft)
	h.thread("t1", threadSnap{runs: []state.Run{{ID: "r1", Ordinal: 1, Status: "running"}}})
	h.tt.Type("l")
	h.settle()
	h.thread("t1", threadSnap{})
	h.tt.Type("!")
	h.settle()
	if got := h.a.draftText(envID + "/t1"); got != "hell!o" || !h.tt.Focused("Message") {
		t.Fatalf("draft %q, focused %v", got, h.tt.Focused("Message"))
	}
}
