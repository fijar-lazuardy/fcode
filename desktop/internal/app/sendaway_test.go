package app

import (
	"encoding/json"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/fcode/desktop/internal/rpc"
	"github.com/fijar-lazuardy/fcode/desktop/internal/state"
)

func TestSendAndStartANewThread(t *testing.T) {
	h := openThread(t, threadSnap{})
	h.tt.Type("hello")
	h.tt.Key(ui.Cmd|ui.Alt, ui.KeyEnter)
	h.settle()
	if cmd := h.b.lastOfType("message.dispatch"); cmd["text"] != "hello" || cmd["threadId"] != "t1" {
		t.Fatalf("sent %v", cmd)
	}
	if h.a.page != pageNewThread || h.a.projectID != "p1" {
		t.Fatalf("page %d, project %q", h.a.page, h.a.projectID)
	}
}

func TestFailedSendAwayStaysWithTheMessage(t *testing.T) {
	h := openThread(t, threadSnap{})
	h.b.reply["dispatch"] = func(map[string]any) (any, error) { return nil, &rpc.FailError{Message: "nope"} }
	h.tt.Type("hello")
	h.tt.Key(ui.Cmd|ui.Alt, ui.KeyEnter)
	h.settle()
	if h.a.page != pageThread || h.a.draftText(envID+"/t1") != "hello" || !h.tt.HasText("Not sent: nope") {
		t.Fatalf("page %d, texts %q", h.a.page, h.tt.Texts())
	}
}

func TestStartInBackground(t *testing.T) {
	h := newHarness(t, true, nil)
	h.b.opts.OnConfig(json.RawMessage(twoModels))
	h.shell([]state.Project{project}, nil, 1)
	h.b.reply["orchestration.launchThread"] = func(map[string]any) (any, error) { return map[string]any{"threadId": "t9"}, nil }
	h.click("New thread")
	h.tt.Type("Add a login page")
	h.stale = true // a new view does not have the toast
	h.tt.Key(ui.Cmd, ui.KeyEnter)
	h.settle()
	if h.b.last("orchestration.launchThread") == nil {
		t.Fatal("nothing launched")
	}
	if h.a.page != pageNewThread || h.a.draftText(envID+"/new/p1") != "" {
		t.Fatalf("page %d, draft %q", h.a.page, h.a.draftText(envID+"/new/p1"))
	}
	h.tt.Type("Next")
	h.settle()
	if got := h.a.draftText(envID + "/new/p1"); got != "Next" {
		t.Fatalf("writing on gives %q", got)
	}
}

func TestSendMenuStartsInBackground(t *testing.T) {
	h := openThread(t, threadSnap{})
	h.tt.Type("hello")
	h.settle()
	h.menu("Send", "Send and Start New Thread")
	if h.b.lastOfType("message.dispatch")["text"] != "hello" || h.a.page != pageNewThread {
		t.Fatalf("page %d", h.a.page)
	}
}
