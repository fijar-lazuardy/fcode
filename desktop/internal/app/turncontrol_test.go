package app

import (
	"encoding/json"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/lokal/desktop/internal/rpc"
	"github.com/fijar-lazuardy/lokal/desktop/internal/state"
)

const twoModels = `{"type":"snapshot","config":{"providers":[{"instanceId":"claude","driver":"claudeAgent","displayName":"Claude","enabled":true,"status":"ready",
	"models":[{"slug":"haiku","name":"Claude Haiku","isDefault":true},{"slug":"sonnet","name":"Claude Sonnet","capabilities":{"optionDescriptors":[
		{"id":"effort","label":"Reasoning","type":"select","options":[{"id":"low","label":"Low"},{"id":"high","label":"High","isDefault":true}]},
		{"id":"fastMode","label":"Fast","type":"boolean"}]}}]},
	{"instanceId":"codex","driver":"codex","displayName":"Codex","enabled":true,"status":"ready","models":[{"slug":"gpt","name":"GPT-6"}]}],"settings":{}}}`

func openThread(t *testing.T, snap threadSnap) *harness {
	h := newHarness(t, true, nil)
	h.b.opts.OnConfig(json.RawMessage(twoModels))
	h.shell([]state.Project{project}, []state.ThreadSummary{{ID: "t1", ProjectID: "p1", Title: "Fix the bug"}}, 1)
	h.click("Fix the bug")
	h.thread("t1", snap)
	return h
}

var running = []state.Run{{ID: "r1", Ordinal: 1, Status: "running"}}

func TestStopInterruptsTheActiveRun(t *testing.T) {
	h := openThread(t, threadSnap{})
	if h.tt.HasText("Stop") {
		t.Fatal("Stop shown with no run")
	}
	h.thread("t1", threadSnap{runs: running})
	h.click("Stop")
	cmd := h.b.last("dispatch")
	if cmd["type"] != "run.interrupt" || cmd["threadId"] != "t1" || cmd["runId"] != "r1" || cmd["holdQueue"] != true || cmd["commandId"] == "" {
		t.Fatalf("interrupt %v", cmd)
	}
	n := len(h.b.sent)
	_ = h.tt.Click("Stop")
	h.settle()
	if len(h.b.sent) != n {
		t.Fatal("a second Stop was sent while the first was pending")
	}
}

func approval(status string, options ...map[string]any) threadSnap {
	item := map[string]any{"id": "i3", "type": "approval_request", "requestId": "q1", "requestKind": "command", "prompt": "rm -rf build"}
	if len(options) > 0 {
		item["options"] = options
	}
	return threadSnap{
		runs:     running,
		items:    []any{item},
		requests: []map[string]any{{"id": "q1", "kind": "command", "status": status}},
	}
}

func TestApprovalIsAnsweredAndClearsWhenTheServerSaysSo(t *testing.T) {
	h := openThread(t, approval("pending"))
	if !h.tt.HasText("Run this command?") || !h.tt.HasText("rm -rf build") {
		t.Fatalf("no card: %q", h.tt.Texts())
	}
	h.snapshot("approval")
	h.click("Allow for this session")
	cmd := h.b.last("dispatch")
	if cmd["type"] != "runtime-request.respond" || cmd["requestId"] != "q1" || cmd["decision"] != "acceptForSession" || cmd["threadId"] != "t1" {
		t.Fatalf("respond %v", cmd)
	}
	if !h.tt.HasText("Run this command?") {
		t.Fatal("card went before the server resolved the request")
	}
	h.thread("t1", approval("resolved"))
	if h.tt.HasText("Run this command?") {
		t.Fatal("card stayed after the request resolved")
	}
}

func TestApprovalUsesTheProvidersOptions(t *testing.T) {
	h := openThread(t, approval("pending",
		map[string]any{"decision": "accept", "label": "Yes, run it"},
		map[string]any{"decision": "acceptAlways", "label": "Always", "warning": "Runs without asking again."},
	))
	if h.tt.HasText("Allow once") || !h.tt.HasText("Always: Runs without asking again.") {
		t.Fatalf("texts %q", h.tt.Texts())
	}
	h.click("Always")
	if d := h.b.last("dispatch")["decision"]; d != "acceptAlways" {
		t.Fatalf("decision %v", d)
	}
}

func TestFailedAnswerCanBeRetried(t *testing.T) {
	h := openThread(t, approval("pending"))
	h.b.reply["dispatch"] = func(map[string]any) (any, error) {
		return nil, &rpc.FailError{Tag: "OrchestrationError", Message: "request expired"}
	}
	h.click("Decline")
	if !h.tt.HasText("Not answered: request expired") || h.a.responding["q1"] {
		t.Fatalf("texts %q, responding %v", h.tt.Texts(), h.a.responding)
	}
}

func TestQuestionCanBeDismissed(t *testing.T) {
	h := openThread(t, threadSnap{runs: running, requests: []map[string]any{{"id": "q2", "kind": "user_input", "status": "pending"}}})
	h.click("Dismiss")
	cmd := h.b.last("dispatch")
	if cmd["type"] != "thread.user-input.dismiss" || cmd["requestId"] != "q2" {
		t.Fatalf("dismiss %v", cmd)
	}
}

func TestOtherRequestsGetNoCard(t *testing.T) {
	h := openThread(t, threadSnap{runs: running, requests: []map[string]any{{"id": "q3", "kind": "dynamic_tool_call", "status": "pending"}}})
	if h.tt.HasText("Dismiss") || h.tt.HasText("Decline") {
		t.Fatalf("texts %q", h.tt.Texts())
	}
}

func (h *harness) pickModel(label string) {
	h.t.Helper()
	h.click("Model")
	h.click(label)
}

func TestModelPickerSetsTheThreadModel(t *testing.T) {
	haiku := &state.ModelSelection{InstanceID: "claude", Model: "haiku"}
	h := openThread(t, threadSnap{model: haiku})
	if !h.tt.HasText("Haiku") {
		t.Fatalf("texts %q", h.tt.Texts())
	}
	h.pickModel("Claude Sonnet")
	if !h.a.picker.open.Peek() {
		t.Fatal("picker closed after model selection; it should stay open")
	}
	cmd := h.b.last("dispatch")
	sel, _ := cmd["modelSelection"].(map[string]any)
	if cmd["type"] != "thread.model-selection.set" || cmd["threadId"] != "t1" || sel["instanceId"] != "claude" || sel["model"] != "sonnet" {
		t.Fatalf("set %v", cmd)
	}
	// Close the picker before continuing.
	h.click("Model")
	// Until the server echoes it, the pick shows, not the old model.
	h.thread("t1", threadSnap{model: haiku, runs: running})
	if !h.tt.HasText("Sonnet") || !h.tt.HasText("High") {
		t.Fatalf("pick lost: %q", h.tt.Texts())
	}
	h.thread("t1", threadSnap{model: &state.ModelSelection{InstanceID: "claude", Model: "sonnet"}})
	if _, held := h.a.models[envID+"/t1"]; held {
		t.Fatal("pick kept after the server caught up")
	}
}

// Another client can change the model right after this one did. Both changes
// can arrive before a frame is drawn, and the last one is what the thread runs.
func TestModelPickGivesWayToANewerChange(t *testing.T) {
	haiku := &state.ModelSelection{InstanceID: "claude", Model: "haiku"}
	h := openThread(t, threadSnap{model: haiku})
	seq := 6
	h.b.reply["dispatch"] = func(map[string]any) (any, error) { seq++; return map[string]any{"sequence": seq}, nil }
	event := func(seq int, model string) {
		h.event(seq, "thread.model-selection-updated", map[string]any{"id": "t1", "projectId": "p1",
			"modelSelection": map[string]any{"instanceId": "claude", "model": model}})
	}
	h.pickModel("Claude Sonnet") // sequence 7
	h.click("Model")
	event(6, "haiku") // older than the pick
	if !h.tt.HasText("Sonnet") {
		t.Fatalf("pick lost to an older event: %q", h.tt.Texts())
	}
	event(8, "haiku") // the pick's own event was never drawn
	if !h.tt.HasText("Haiku") || h.tt.HasText("Sonnet") {
		t.Fatalf("still shows the replaced pick: %q", h.tt.Texts())
	}
}

func TestNewThreadRunsThePickedModel(t *testing.T) {
	h := newHarness(t, true, nil)
	h.b.opts.OnConfig(json.RawMessage(twoModels))
	h.shell([]state.Project{project}, nil, 1)
	h.b.reply["orchestration.launchThread"] = func(map[string]any) (any, error) {
		return map[string]any{"threadId": "t9"}, nil
	}
	h.click("New thread")
	if !h.tt.HasText("Haiku") {
		t.Fatalf("default not shown: %q", h.tt.Texts())
	}
	h.pickModel("Claude Sonnet")
	if h.b.last("dispatch") != nil {
		t.Fatal("a new thread has nothing to update on the server yet")
	}
	// Close the picker before clicking Message.
	h.click("Model")
	h.click("Message")
	h.tt.Type("hi")
	h.tt.Key(0, ui.KeyEnter)
	h.settle()
	p := h.b.last("orchestration.launchThread")
	if p == nil {
		t.Fatalf("not launched; texts %q", h.tt.Texts())
	}
	if m := p["modelSelection"].(map[string]any); m["model"] != "sonnet" {
		t.Fatalf("launched with %v", m)
	}
}

func TestPickerSetsReasoningAndSpeed(t *testing.T) {
	h := openThread(t, threadSnap{model: &state.ModelSelection{InstanceID: "claude", Model: "sonnet"}})
	h.click("Model")
	h.snapshot("model-picker")
	if !h.tt.HasText("Thinking") || !h.tt.HasText("Standard") || !h.tt.HasText("Ctrl+2") {
		t.Fatalf("texts %q", h.tt.Texts())
	}
	h.openMenu("Thinking: High")
	if err := h.chooseItem("Low"); err != nil {
		t.Fatal(err)
	}
	if !h.a.picker.open.Peek() {
		t.Fatal("a reasoning pick closes the picker")
	}
	opts := func() []any {
		sel, _ := h.b.last("dispatch")["modelSelection"].(map[string]any)
		o, _ := sel["options"].([]any)
		return o
	}
	if o := opts(); len(o) != 1 || o[0].(map[string]any)["value"] != "low" {
		t.Fatalf("effort sent %v", o)
	}
	h.click("Fast")
	if o := opts(); len(o) != 2 || o[1].(map[string]any)["id"] != "fastMode" || o[1].(map[string]any)["value"] != true {
		t.Fatalf("speed sent %v", o)
	}
}

func TestPickerSearchAndShortcuts(t *testing.T) {
	h := openThread(t, threadSnap{model: &state.ModelSelection{InstanceID: "claude", Model: "haiku"}})
	h.click("Model")
	if !h.tt.HasText("Claude Sonnet") || !h.tt.HasText("GPT-6") {
		t.Fatalf("single-column list should show all providers: %q", h.tt.Texts())
	}
	h.click("Search models")
	h.tt.Type("gpt")
	h.settle()
	if !h.tt.HasText("GPT-6") || h.tt.HasText("Claude Sonnet") {
		t.Fatalf("search: %q", h.tt.Texts())
	}
	h.tt.Key(ui.Cmd, ui.Key1)
	h.settle()
	sel, _ := h.b.last("dispatch")["modelSelection"].(map[string]any)
	if sel["instanceId"] != "codex" || sel["model"] != "gpt" {
		t.Fatalf("Cmd+1 picked %v", sel)
	}
	if !h.a.picker.open.Peek() {
		t.Fatal("picker closed after shortcut; it should stay open")
	}
}
