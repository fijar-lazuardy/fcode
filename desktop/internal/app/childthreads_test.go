package app

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/lokal/desktop/internal/rpc"
	"github.com/fijar-lazuardy/lokal/desktop/internal/state"
)

func childOf(parent, id, title, status string, req *state.PendingRequest) state.ThreadSummary {
	t := state.ThreadSummary{ID: id, ProjectID: "p1", Title: title, Status: status, CreationSource: "mcp", PendingRuntimeRequest: req,
		Lineage: state.Lineage{ParentThreadID: parent, RelationshipToParent: "subagent"}}
	if req != nil {
		t.ActivityRunStatus = ptr("waiting")
	}
	return t
}

var parentThread = state.ThreadSummary{ID: "t1", ProjectID: "p1", Title: "Fix the bug", Status: "completed"}

// withChildren opens the parent of some child threads.
func withChildren(t *testing.T, children ...state.ThreadSummary) *harness {
	h := newHarness(t, true, nil)
	h.b.opts.OnConfig(json.RawMessage(twoModels))
	h.children(1, children...)
	h.click("Fix the bug")
	h.thread("t1", threadSnap{items: []any{
		state.TurnItem{ID: "i1", Type: "user_message", Text: "Fix the crash and write tests."},
		state.TurnItem{ID: "i2", Type: "assistant_message", Text: "I split this up."},
	}})
	return h
}

func (h *harness) children(seq int, children ...state.ThreadSummary) {
	h.shell([]state.Project{project}, append([]state.ThreadSummary{parentThread}, children...), seq)
}

// stream is the open subscription to a thread, or nil.
func (h *harness) stream(id string) *fakeSub {
	for _, s := range h.b.subs {
		if s.tag == state.SubscribeThreadRPC && !s.closed && asMap(s.payload())["threadId"] == id {
			return s
		}
	}
	return nil
}

func (h *harness) childStream(id string, snap threadSnap) {
	h.t.Helper()
	s := h.stream(id)
	if s == nil {
		h.t.Fatalf("no stream of %s", id)
	}
	raw, _ := json.Marshal(map[string]any{"kind": "snapshot", "snapshotSequence": 1, "projection": map[string]any{
		"thread": map[string]any{"id": id}, "runs": snap.runs, "runtimeRequests": snap.requests, "turnItems": snap.items}})
	if err := s.onValue(raw); err != nil {
		h.t.Fatal(err)
	}
	h.settle()
}

var approve = &state.PendingRequest{ID: "q1", Kind: "command"}

// Subagents are their parent's business: as rows of their own they would bury
// the threads the user started.
func TestChildThreadsStayOutOfThreadLists(t *testing.T) {
	side := state.ThreadSummary{ID: "c2", ProjectID: "p1", Title: "Aside", Lineage: state.Lineage{ParentThreadID: "t1", RelationshipToParent: "fork", SideChat: true}}
	fork := state.ThreadSummary{ID: "f1", ProjectID: "p1", Title: "Other try", Lineage: state.Lineage{ParentThreadID: "t1", RelationshipToParent: "fork"}}
	gone := childOf("t1", "c3", "Old helper", "completed", nil)
	gone.ArchivedAt = ptr("2026-11-28T10:00:00Z")
	h := newHarness(t, true, nil)
	h.children(1, childOf("t1", "c1", "Write tests", "running", nil), side, fork, gone)
	if h.tt.HasText("Write tests") || h.tt.HasText("Aside") || h.tt.HasText("Show archived") {
		t.Fatalf("child threads listed: %q", h.tt.Texts())
	}
	if want := []string{"thread|env-1|t1", "thread|env-1|f1"}; !slices.Equal(h.a.threadOrder(), want) {
		t.Fatalf("Ctrl+Tab goes through %q, want %q", h.a.threadOrder(), want)
	}
	if threads, _ := h.a.paletteThreads(); len(threads) != 2 {
		t.Fatalf("palette lists %v", threads)
	}
}

// The parent stalls until the child is answered, and only the parent has a
// row, so its row, the badge and the notification have to say so.
func TestAWaitingChildReachesTheUserThroughItsParent(t *testing.T) {
	h := newHarness(t, true, nil)
	mid := childOf("t1", "c1", "Refactor", "running", nil)
	h.children(1, mid, childOf("c1", "c2", "Write tests", "running", nil))
	if h.tt.HasText("Needs you") {
		t.Fatal("flagged before anything waits")
	}
	h.children(2, mid, childOf("c1", "c2", "Write tests", "waiting", approve))
	if !h.tt.HasText("Needs you") || !slices.Equal(h.badges, []int{1}) {
		t.Fatalf("badges %v, texts %q", h.badges, h.tt.Texts())
	}
	if want := []string{"Fix the bug: “Write tests” needs your approval"}; !slices.Equal(h.notes, want) {
		t.Fatalf("notes %q, want %q", h.notes, want)
	}
	h.clicks[0]()
	h.settle()
	if h.a.threadID != "t1" {
		t.Fatalf("the notification opened %q, not the thread that shows the request", h.a.threadID)
	}
	if threads, _ := h.a.paletteThreads(); len(threads) != 1 || threads[0].Title != "Write tests" {
		t.Fatalf("the palette cannot reach what waits: %v", threads)
	}
	h.children(3, mid, childOf("c1", "c2", "Write tests", "completed", nil))
	if h.badges[len(h.badges)-1] != 0 || len(h.notes) != 1 {
		t.Fatalf("badges %v, notes %q: a child that ends reports to its parent, not the user", h.badges, h.notes)
	}
}

// The agent that started a subagent answers its questions, so a notification
// would call the user for nothing. Secrets and side chats are theirs alone.
func TestOnlyQuestionsForTheUserNotify(t *testing.T) {
	question := &state.PendingRequest{ID: "q1", Kind: "user_input"}
	side := childOf("t1", "c1", "Aside", "waiting", question)
	side.Lineage.RelationshipToParent, side.Lineage.SideChat = "fork", true
	for name, tc := range map[string]struct {
		child state.ThreadSummary
		want  int
	}{
		"question":   {childOf("t1", "c1", "Helper", "waiting", question), 0},
		"secret":     {childOf("t1", "c1", "Helper", "waiting", &state.PendingRequest{ID: "q1", Kind: "user_input", UserOnly: true}), 1},
		"side chat":  {side, 1},
		"refresh":    {childOf("t1", "c1", "Helper", "waiting", &state.PendingRequest{ID: "q1", Kind: "auth_refresh"}), 0},
		"lost child": {childOf("gone", "c1", "Helper", "waiting", approve), 1},
	} {
		h := newHarness(t, true, nil)
		h.children(1)
		h.children(2, tc.child)
		if len(h.notes) != tc.want || h.a.badge != tc.want {
			t.Errorf("%s: notes %q, badge %d, want %d", name, h.notes, h.a.badge, tc.want)
		}
	}
}

func TestChildListOpensAChildAndTheWayBack(t *testing.T) {
	h := withChildren(t, childOf("t1", "c1", "Subagent: Write tests", "running", nil), childOf("t1", "c2", "/root/find_cause", "failed", nil),
		childOf("t1", "c3", "Update docs", "completed", nil), childOf("t1", "c4", "Run migration", "waiting", approve))
	if !h.tt.HasText("4 child threads · 1 needs you, 1 running, 1 failed, 1 done") {
		t.Fatalf("no summary: %q", h.tt.Texts())
	}
	h.childStream("c4", approval("pending"))
	h.snapshot("children")
	h.click("Find Cause, Failed")
	if h.a.threadID != "c2" || h.a.openRow != "thread|env-1|t1" {
		t.Fatalf("thread %q, lit row %q", h.a.threadID, h.a.openRow)
	}
	h.childStream("c2", threadSnap{})
	h.snapshot("child-thread")
	if _, ok := h.tt.Find("Message"); !ok {
		t.Fatal("a delegated child takes messages, but has no composer")
	}
	h.click("Back to Fix the bug")
	if h.a.threadID != "t1" {
		t.Fatalf("back led to %q", h.a.threadID)
	}
}

// Finished children stay within reach without taking the page's room.
func TestChildListIsQuietOnceAllAreDone(t *testing.T) {
	h := withChildren(t, childOf("t1", "c1", "Write tests", "running", nil))
	if !h.tt.HasText("Running") {
		t.Fatalf("a working child is not named: %q", h.tt.Texts())
	}
	h.children(2, childOf("t1", "c1", "Write tests", "completed", nil))
	if h.tt.HasText("Write tests") {
		t.Fatal("still open with nothing live")
	}
	h.snapshot("children-done")
	h.click("1 child thread · 1 done")
	if !h.tt.HasText("Write tests") {
		t.Fatal("a finished child cannot be reached")
	}
}

func TestManyChildrenLeaveRoomForTheThread(t *testing.T) {
	var children []state.ThreadSummary
	for i := range 40 {
		children = append(children, childOf("t1", fmt.Sprintf("c%d", i), fmt.Sprintf("Helper %d %s", i, longName), "waiting", &state.PendingRequest{ID: fmt.Sprintf("q%d", i), Kind: "command"}))
	}
	h := withChildren(t, children...)
	for i := range children {
		h.childStream(fmt.Sprintf("c%d", i), approval("pending"))
	}
	if h.stream("t1") == nil {
		t.Fatal("the children's streams pushed out the open thread's")
	}
	for name, w := range map[string]float32{"children-many": 1100, "children-many-narrow": 480} {
		h.resize(w, 760)
		h.snapshot(name)
		box, ok := h.tt.Find("Message")
		if !ok || box.Y+box.H > 760 {
			t.Errorf("at %v the message box is at %+v, outside the window", w, box)
		}
		if no, ok := h.tt.Find("Decline"); !ok || no.X+no.W > w {
			t.Errorf("at %v Decline is at %+v, outside the window", w, no)
		}
	}
	h.click(childSummary(h.a.childRows(h.a.env(envID))))
	if _, ok := h.tt.AccessNamed(childTitle(children[0]) + ", Needs you"); ok {
		t.Fatal("the list does not collapse")
	}
}

// Sent to the open thread, an answer would be refused and the child would hang.
func TestAChildsApprovalIsAnsweredFromTheParent(t *testing.T) {
	h := withChildren(t, childOf("t1", "c1", "Write tests", "waiting", approve))
	h.childStream("c1", approval("pending"))
	if !h.tt.HasText("Asked by the child thread Write tests") || !h.tt.HasText("rm -rf build") {
		t.Fatalf("does not say what is asked by whom: %q", h.tt.Texts())
	}
	fail := true
	h.b.reply["dispatch"] = func(map[string]any) (any, error) {
		if fail {
			return nil, &rpc.FailError{Message: "request expired"}
		}
		return map[string]any{}, nil
	}
	h.click("Allow once")
	if !h.tt.HasText("Not answered: request expired") {
		t.Fatalf("the failure is not shown: %q", h.tt.Texts())
	}
	fail = false
	h.click("Allow once")
	cmd := h.b.last("dispatch")
	if cmd["type"] != "runtime-request.respond" || cmd["threadId"] != "c1" || cmd["requestId"] != "q1" || cmd["decision"] != "accept" {
		t.Fatalf("respond %v", cmd)
	}
}

func TestAChildsQuestionIsAnsweredFromTheParent(t *testing.T) {
	h := withChildren(t, childOf("t1", "c1", "Write tests", "waiting", &state.PendingRequest{ID: "q2", Kind: "user_input"}))
	h.childStream("c1", threadSnap{runs: running, requests: []map[string]any{{"id": "q2", "kind": "user_input", "status": "pending"}},
		items: []any{map[string]any{"id": "i9", "type": "user_input_request", "requestId": "q2", "questions": []any{
			map[string]any{"id": "db", "header": "Database", "question": "Which one?", "options": []any{map[string]any{"label": "Postgres"}, map[string]any{"label": "SQLite"}}}}}}})
	h.snapshot("child-question")
	h.click("SQLite")
	h.click("Answer")
	cmd := h.b.last("dispatch")
	if cmd["threadId"] != "c1" || cmd["requestId"] != "q2" || cmd["answers"].(map[string]any)["db"] != "SQLite" {
		t.Fatalf("respond %v", cmd)
	}
}

// A stream carries every token of a child's work, so one is held only while it
// tells the user something.
func TestAChildIsStreamedOnlyWhileItsRequestShows(t *testing.T) {
	waiting, busy := childOf("t1", "c1", "Write tests", "waiting", approve), childOf("t1", "c1", "Write tests", "running", nil)
	h := withChildren(t, busy)
	if h.stream("c1") != nil {
		t.Fatal("streams a child that asks nothing")
	}
	h.children(2, waiting)
	if h.stream("c1") == nil {
		t.Fatal("the request's details are not asked for")
	}
	h.children(3, busy)
	if h.stream("c1") != nil {
		t.Fatal("still streams after the answer")
	}
	h.children(4, waiting)
	h.click("Settings")
	if h.stream("c1") != nil {
		t.Fatal("still streams after leaving the parent")
	}
}

// The server refuses messages to a provider's own subagents.
func TestAProvidersOwnSubagentTakesNoMessages(t *testing.T) {
	native := childOf("t1", "c1", "Explore", "idle", nil)
	native.CreationSource = "provider"
	h := withChildren(t, native)
	h.thread("t1", threadSnap{runs: running, items: []any{map[string]any{"id": "i1", "type": "subagent", "title": "Explore", "status": "running", "childThreadId": "c1", "prompt": "Look around"}}})
	if !h.tt.HasText("1 running") {
		t.Fatalf("its shell has no run, so the parent's item has to speak for it: %q", h.tt.Texts())
	}
	h.snapshot("subagent-row")
	h.click("Open subagent")
	if h.a.threadID != "c1" {
		t.Fatalf("opened %q", h.a.threadID)
	}
	h.childStream("c1", threadSnap{})
	if !h.tt.HasText("cannot take messages") || h.tt.HasText("Send") {
		t.Fatalf("offers to write: %q", h.tt.Texts())
	}
	h.tt.Key(ui.Cmd, ui.KeyL) // no composer to focus
	h.settle()
	h.stale = true // a toast is only in the window it was shown in
	h.a.prefillComposer(h.a.env(envID), "main.go")
	h.settle()
	if d := h.a.draftText(envID + "/c1"); d != "" {
		t.Fatalf("a comment went to a composer that is not there: %q", d)
	}
	h.resize(480, 760)
	h.snapshot("child-native-narrow")
}

// The banners tell the user to change the model or write again, and a
// provider's own subagent has nowhere to do either.
func TestAProvidersOwnSubagentHasNoBanners(t *testing.T) {
	for _, tc := range []struct {
		source string
		banner bool
	}{{"provider", false}, {"mcp", true}} {
		child := childOf("t1", "c1", "Explore", "failed", nil)
		child.CreationSource, child.LatestRunID, child.LastError = tc.source, "r1", "Overloaded."
		h := withChildren(t, child)
		h.config(claudeIs(signedOut))
		h.a.choose(itemID("thread", envID, "c1"))
		h.settle()
		h.childStream("c1", threadSnap{model: onClaude})
		if got := h.tt.HasText("The last run failed"); got != tc.banner {
			t.Errorf("%s: banner %v: %q", tc.source, got, h.tt.Texts())
		}
	}
}

// Pinning, settling or archiving a thread without a row could not be seen or undone.
func TestAChildsMenuLeavesOutTheSidebar(t *testing.T) {
	h := withChildren(t, childOf("t1", "c1", "Write tests", "completed", nil))
	h.click("1 child thread · 1 done")
	h.click("Write tests, Done")
	h.click("Thread actions")
	if menu := strings.Join(h.drawnMenu(), "|"); strings.Contains(menu, "Pin") || strings.Contains(menu, "Archive") || strings.Contains(menu, "Rename") || !strings.Contains(menu, "Delete") {
		t.Fatalf("menu %q", menu)
	}
	h.keys(0, ui.KeyEscape)
	h.settle()
	n := len(h.b.sent)
	h.stale = true // a toast is only in the window it was shown in
	h.a.run(CmdArchiveThread)
	h.settle()
	if len(h.b.sent) != n {
		t.Fatal("the menu bar archives a child")
	}
}

// Its place in the column has to be none, or the timeline goes on below what
// follows it.
func TestJumpToLatestLeavesTheTimelineAboveTheChildThreads(t *testing.T) {
	h := withChildren(t, childOf("t1", "c1", "Helper", "completed", nil))
	var items []any
	for i := range 40 {
		items = append(items, state.TurnItem{ID: fmt.Sprint("m", i), Type: "assistant_message", Text: fmt.Sprintf("Reply %d.", i)})
	}
	h.stale = true // a new view is scrolled elsewhere
	h.thread("t1", threadSnap{items: items})
	h.tt.Advance(3e9)
	h.tt.Scroll(ui.Point{X: 600, Y: 300}, 0, -500)
	h.tt.Advance(3e9)
	h.settle()
	h.shows("Jump to latest", "1 child thread")
	h.snapshot("timeline-above-children")
	list := h.a.refs.timeline.Bounds()
	if strip, ok := h.tt.Find("1 child thread · 1 done"); !ok || list.Y+list.H > strip.Y {
		t.Fatalf("timeline to %v, child threads from %v", list.Y+list.H, strip.Y)
	}
	h.click("Jump to latest")
}

func TestAppOwnedSubagentStopDispatchesParentAndChildStop(t *testing.T) {
	child := childOf("t1", "c1", "Write tests", "running", nil)
	child.ActiveRunID = ptr("cr1")
	h := withChildren(t, child)
	h.thread("t1", threadSnap{
		runs: running,
		extra: map[string]any{
			"subagents": []any{map[string]any{
				"id": "s1", "threadId": "t1", "runId": "r1", "origin": "app_owned",
				"driver": "codex", "status": "running", "childThreadId": "c1",
			}},
		},
	})
	h.click("Stop Write tests")
	var dispatches []map[string]any
	for _, s := range h.b.sent {
		if s.tag == "dispatch" && s.payload["type"] != "thread.visit" {
			dispatches = append(dispatches, s.payload)
		}
	}
	if len(dispatches) != 2 {
		t.Fatalf("dispatches = %v, want subagent.stop then run.interrupt", dispatches)
	}
	if dispatches[0]["type"] != "subagent.stop" || dispatches[0]["threadId"] != "t1" || dispatches[0]["runId"] != "r1" || dispatches[0]["subagentId"] != "s1" {
		t.Fatalf("first dispatch = %v", dispatches[0])
	}
	if dispatches[1]["type"] != "run.interrupt" || dispatches[1]["threadId"] != "c1" || dispatches[1]["runId"] != "cr1" || dispatches[1]["holdQueue"] != true {
		t.Fatalf("second dispatch = %v", dispatches[1])
	}
}

func TestAppOwnedSubagentStopFallsBackToThreadStop(t *testing.T) {
	child := childOf("t1", "c1", "Write tests", "running", nil)
	h := withChildren(t, child)
	h.config(json.RawMessage(strings.Replace(twoModels, `"settings":{}`, `"settings":{},"environment":{"capabilities":{"threadStop":true}}`, 1)))
	h.click("Stop Write tests")
	cmd := h.b.last("dispatch")
	if cmd["type"] != "thread.stop" || cmd["threadId"] != "c1" || cmd["commandId"] == "" {
		t.Fatalf("dispatch = %v, want thread.stop on c1", cmd)
	}
}

func TestAppOwnedSubagentStopIgnoresParentErrorAndReportsChildError(t *testing.T) {
	child := childOf("t1", "c1", "Write tests", "running", nil)
	child.ActiveRunID = ptr("cr1")
	h := withChildren(t, child)
	h.thread("t1", threadSnap{
		runs: running,
		extra: map[string]any{
			"subagents": []any{map[string]any{
				"id": "s1", "threadId": "t1", "runId": "r1", "origin": "app_owned",
				"driver": "codex", "status": "running", "childThreadId": "c1",
			}},
		},
	})
	h.b.reply["dispatch"] = func(p map[string]any) (any, error) {
		if p["type"] == "subagent.stop" {
			return nil, &rpc.FailError{Message: "old server"}
		}
		return map[string]any{}, nil
	}
	h.click("Stop Write tests")
	if h.a.sendErr != "" || len(h.a.stopping) != 0 {
		t.Fatalf("sendErr=%q stopping=%v, want cleared after best-effort parent stop", h.a.sendErr, h.a.stopping)
	}
	cmd := h.b.last("dispatch")
	if cmd["type"] != "run.interrupt" || cmd["threadId"] != "c1" || cmd["runId"] != "cr1" {
		t.Fatalf("child stop = %v", cmd)
	}

	h.b.reply["dispatch"] = func(p map[string]any) (any, error) {
		if p["type"] == "run.interrupt" {
			return nil, &rpc.FailError{Message: "run gone"}
		}
		return map[string]any{}, nil
	}
	h.click("Stop Write tests")
	if !h.tt.HasText("Not stopped: run gone") || len(h.a.stopping) != 0 {
		t.Fatalf("sendErr=%q stopping=%v texts=%q", h.a.sendErr, h.a.stopping, h.tt.Texts())
	}
}

func TestClaudeNativeSubagentStopInBarAndHeader(t *testing.T) {
	native := childOf("t1", "c1", "Explore", "idle", nil)
	native.CreationSource = "provider"
	h := withChildren(t, native)
	h.thread("t1", threadSnap{
		runs: running,
		items: []any{map[string]any{
			"id": "i1", "type": "subagent", "title": "Explore", "status": "running", "childThreadId": "c1", "prompt": "Look around",
		}},
		extra: map[string]any{
			"subagents": []any{map[string]any{
				"id": "s1", "threadId": "t1", "runId": "r1", "origin": "provider_native",
				"driver": "claudeAgent", "status": "running", "childThreadId": "c1",
				"nativeTaskRef": map[string]any{"strength": "strong", "nativeId": "nat-1"},
			}},
		},
	})
	h.click("Stop Explore")
	cmd := h.b.last("dispatch")
	if cmd["type"] != "subagent.stop" || cmd["threadId"] != "t1" || cmd["runId"] != "r1" || cmd["subagentId"] != "s1" {
		t.Fatalf("bar stop = %v", cmd)
	}
	if len(h.a.stopping) != 0 {
		t.Fatalf("stopping not cleared after response: %v", h.a.stopping)
	}

	h.click("Open subagent")
	h.childStream("c1", threadSnap{})
	h.click("Stop Explore")
	cmd = h.b.last("dispatch")
	if cmd["type"] != "subagent.stop" || cmd["threadId"] != "t1" || cmd["runId"] != "r1" || cmd["subagentId"] != "s1" {
		t.Fatalf("header stop = %v", cmd)
	}
}

func TestUnstoppableNativeSubagentsHideStop(t *testing.T) {
	cases := map[string]map[string]any{
		"weak nativeTaskRef": {
			"id": "s1", "threadId": "t1", "runId": "r1", "origin": "provider_native",
			"driver": "claudeAgent", "status": "running", "childThreadId": "c1",
			"nativeTaskRef": map[string]any{"strength": "weak", "nativeId": "nat-1"},
		},
		"non-claude driver": {
			"id": "s1", "threadId": "t1", "runId": "r1", "origin": "provider_native",
			"driver": "codex", "status": "running", "childThreadId": "c1",
			"nativeTaskRef": map[string]any{"strength": "strong", "nativeId": "nat-1"},
		},
		"settled subagent": {
			"id": "s1", "threadId": "t1", "runId": "r1", "origin": "provider_native",
			"driver": "claudeAgent", "status": "completed", "childThreadId": "c1",
			"nativeTaskRef": map[string]any{"strength": "strong", "nativeId": "nat-1"},
		},
	}
	for name, sub := range cases {
		native := childOf("t1", "c1", "Explore", "idle", nil)
		native.CreationSource = "provider"
		h := withChildren(t, native)
		h.thread("t1", threadSnap{
			runs: running,
			items: []any{map[string]any{
				"id": "i1", "type": "subagent", "title": "Explore", "status": "running", "childThreadId": "c1",
			}},
			extra: map[string]any{"subagents": []any{sub}},
		})
		if _, ok := h.tt.AccessNamed("Stop Explore"); ok {
			t.Errorf("%s: Stop button shown in child bar", name)
		}
		h.click("Open subagent")
		h.childStream("c1", threadSnap{})
		if _, ok := h.tt.AccessNamed("Stop Explore"); ok {
			t.Errorf("%s: Stop button shown in child header", name)
		}
	}
}

func TestWorkflowClaudeSubagentCallsStopWorkflow(t *testing.T) {
	native := childOf("t1", "c1", "Deploy", "idle", nil)
	native.CreationSource = "provider"
	h := withChildren(t, native)
	h.thread("t1", threadSnap{
		runs: running,
		items: []any{map[string]any{
			"id": "i1", "type": "subagent", "title": "Deploy", "status": "running", "childThreadId": "c1",
		}},
		extra: map[string]any{
			"subagents": []any{map[string]any{
				"id": "wf1", "threadId": "t1", "runId": "r1", "origin": "provider_native",
				"driver": "claudeAgent", "status": "running", "childThreadId": "c1",
				"nativeTaskRef": map[string]any{"strength": "weak", "nativeId": "nat-wf"},
				"workflow":      map[string]any{"name": "deploy"},
			}},
		},
	})
	h.click("Stop Deploy")
	call := h.b.last("orchestration.stopWorkflow")
	if call == nil || call["threadId"] != "t1" || call["subagentId"] != "wf1" {
		t.Fatalf("stopWorkflow call = %v", call)
	}
}

func TestLongQuestionsKeepTheirButtonsInReach(t *testing.T) {
	var kids []state.ThreadSummary
	for i := range 7 {
		kids = append(kids, childOf("t1", fmt.Sprintf("c%d", i), fmt.Sprintf("Job %d", i), "completed", nil))
	}
	h := withChildren(t, kids...)
	long := strings.Repeat("- One more thing to know before you answer\n", 60)
	h.thread("t1", threadSnap{runs: running, requests: []map[string]any{{"id": "q1", "kind": "user_input", "status": "pending"}},
		items: []any{map[string]any{"id": "i9", "type": "user_input_request", "requestId": "q1", "questions": []any{
			map[string]any{"id": "a", "header": "Plan", "question": long, "options": []any{map[string]any{"label": "Go ahead"}, map[string]any{"label": "Wait"}}}}}}})
	inReach := func(what string) {
		t.Helper()
		for _, label := range []string{"Answer", "Skip", "Add"} {
			if r := h.control(label).Bounds; r.Y < 48 || r.Y+r.H > h.height || r.X+r.W > h.width {
				t.Errorf("%s: %q at %+v", what, label, r)
			}
		}
	}
	inReach("list folded")
	h.resize(480, 600)
	inReach("small window")
	h.resize(1100, 760)
	h.click("7 child threads · 7 done")
	inReach("list open")
	h.snapshot("question-long")

	r := h.control("Answer").Bounds
	h.tt.Wheel(ui.Point{X: r.X - 300, Y: r.Y - 40}, 0, 5000, true, 0) // the buttons are at the right of the card
	h.settle()
	h.snapshot("question-long-end")
	h.click("Go ahead")
	h.click("Answer")
	if got := h.b.last("dispatch"); fmt.Sprint(got["answers"]) != "map[a:Go ahead]" {
		t.Fatalf("answered %v", got)
	}
}

func TestChildListToggleStaysUnderCursor(t *testing.T) {
	var kids []state.ThreadSummary
	for i := range 6 {
		kids = append(kids, childOf("t1", fmt.Sprintf("c%d", i), fmt.Sprintf("Job %d", i), "completed", nil))
	}
	h := withChildren(t, kids...)
	const toggleLabel = "6 child threads · 6 done"
	before := h.control(toggleLabel).Bounds
	pt := ui.Point{X: before.X + before.W/2, Y: before.Y + before.H/2}
	h.tt.ClickAt(pt)
	h.settle()
	if !h.tt.HasText("Job 0") {
		t.Fatalf("child list did not open: %q", h.tt.Texts())
	}
	after := h.control(toggleLabel).Bounds
	if after.Y != before.Y || after.H != before.H {
		t.Fatalf("toggle moved on open: before=%+v after=%+v", before, after)
	}
	h.tt.ClickAt(pt)
	h.settle()
	if h.tt.HasText("Job 0") {
		t.Fatalf("second click at the same point did not close the list: %q", h.tt.Texts())
	}
}
