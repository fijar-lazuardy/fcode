package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/fcode/desktop/internal/state"
)

func workItemJSON(id, typ, status string, ordinal int, fields map[string]any) map[string]any {
	m := map[string]any{"id": id, "type": typ, "threadId": "t1", "status": status, "ordinal": ordinal,
		"title": nil, "updatedAt": fmt.Sprintf("2026-12-22T01:00:%02dZ", ordinal)}
	for k, v := range fields {
		m[k] = v
	}
	return m
}

func workHarness(t *testing.T, items ...any) *harness {
	h := newHarness(t, true, nil)
	h.shell([]state.Project{project}, []state.ThreadSummary{{ID: "t1", ProjectID: "p1", Title: "Fix the bug"}}, 1)
	h.click("Fix the bug")
	h.thread("t1", threadSnap{items: items})
	return h
}

// serveItems answers getTurnItem as the server does, with the whole item.
func (h *harness) serveItems(items map[string]map[string]any) {
	h.b.reply["orchestration.getTurnItem"] = func(p map[string]any) (any, error) {
		if p["threadId"] != "t1" {
			return nil, fmt.Errorf("wrong thread %v", p["threadId"])
		}
		return map[string]any{"item": items[p["itemId"].(string)]}, nil
	}
}

func (h *harness) update(seq int, item map[string]any) {
	h.b.push(h.t, state.SubscribeThreadRPC, map[string]any{
		"kind": "event", "sequence": seq,
		"event": map[string]any{"type": "turn-item.updated", "threadId": "t1", "payload": item},
	})
	h.settle()
}

func (h *harness) itemFetches() (n int) {
	for _, s := range h.b.sent {
		if s.tag == "orchestration.getTurnItem" {
			n++
		}
	}
	return n
}

// copy clicks a button that copies. The toast is an event, not state, so a view
// made anew does not show it.
func (h *harness) copy(label string) {
	h.t.Helper()
	h.stale = true
	h.click(label)
	h.tt.Advance(10 * time.Second)
	h.stale = false
	h.settle()
}

// The stream carries no command output, so a row must say what failed on its
// own line and get the output only when the user asks for it.
func TestFailedCommandOpensToItsOutputAndExitCode(t *testing.T) {
	wire := workItemJSON("c1", "command_execution", "failed", 1, map[string]any{
		"input": "go test ./...\ngo vet ./...", "outputOmitted": true, "exitCode": 2})
	full := workItemJSON("c1", "command_execution", "failed", 1, map[string]any{
		"input": "go test ./...\ngo vet ./...", "output": "\x1b[31mFAIL\x1b[0m thread_test.go:12\r\n", "exitCode": 2})
	h := workHarness(t, wire)
	h.serveItems(map[string]map[string]any{"c1": full})

	if !h.tt.HasText("exit code 2") {
		t.Fatalf("the closed row hides the failure: %q", h.tt.Texts())
	}
	if h.tt.HasText("go vet") || h.itemFetches() != 0 {
		t.Fatalf("a closed row loaded its details: %q", h.tt.Texts())
	}
	h.click("Ran: go test ./...")
	for _, want := range []string{"go vet ./...", "FAIL thread_test.go:12", "Exit code 2"} {
		if !h.tt.HasText(want) {
			t.Errorf("missing %q in %q", want, h.tt.Texts())
		}
	}
	h.copy("Copy output")
	if got := h.tt.Clipboard(); got != "FAIL thread_test.go:12" {
		t.Errorf("copied %q", got)
	}
	h.click("Ran: go test ./...")
	if h.tt.HasText("FAIL thread_test.go:12") || h.tt.HasText("Exit code 2") {
		t.Fatalf("the row did not close: %q", h.tt.Texts())
	}
}

// Updates replace the item while it streams. The row the user opened stays
// open, and asks again only once the command has ended.
func TestOpenRowSurvivesStreamingUpdates(t *testing.T) {
	running := func(ordinal int) map[string]any {
		return workItemJSON("c1", "command_execution", "running", ordinal, map[string]any{"input": "make", "outputOmitted": true})
	}
	h := workHarness(t, running(1))
	h.serveItems(map[string]map[string]any{"c1": workItemJSON("c1", "command_execution", "running", 1, map[string]any{"input": "make", "output": "step 1"})})
	h.click("Ran: make")
	h.update(2, running(1))
	h.update(3, running(1))
	if !h.tt.HasText("step 1") || !h.tt.HasText("Still running") {
		t.Fatalf("the update closed the row: %q", h.tt.Texts())
	}
	if n := h.itemFetches(); n != 1 {
		t.Fatalf("%d fetches while running, want 1", n)
	}
	h.tt.Advance(time.Second) // the list glides to its end
	h.snapshot("worklog-running")

	h.serveItems(map[string]map[string]any{"c1": workItemJSON("c1", "command_execution", "completed", 1, map[string]any{"input": "make", "output": "step 1\nstep 2", "exitCode": 0})})
	h.update(4, workItemJSON("c1", "command_execution", "completed", 1, map[string]any{"input": "make", "outputOmitted": true, "exitCode": 0}))
	h.settle() // the reply to the fetch that frame started
	if !h.tt.HasText("step 2") || !h.tt.HasText("Exit code 0") || h.itemFetches() != 2 {
		t.Fatalf("the finished output is not shown after %d fetches: %q", h.itemFetches(), h.tt.Texts())
	}
}

// Rows are virtualized: one scrolled out of view is not built, and must come
// back as the user left it.
func TestOpenRowSurvivesScrolling(t *testing.T) {
	items := []any{workItemJSON("r1", "reasoning", "completed", 0, map[string]any{"text": "First thought\n\nand its conclusion"})}
	for i := 1; i < 80; i++ {
		items = append(items, map[string]any{"id": fmt.Sprintf("m%d", i), "type": "assistant_message", "threadId": "t1", "ordinal": i, "text": "Filler"})
	}
	h := workHarness(t, items...)
	h.stale = true // a view made anew shows the end
	list := h.a.refs.timeline
	list.ScrollTo(0, style.Start)
	h.settle()
	h.click("Thinking: First thought")
	if !h.tt.HasText("and its conclusion") {
		t.Fatalf("the thought did not open: %q", h.tt.Texts())
	}
	if err := h.tt.Focus("Thread actions"); err != nil { // the list keeps a row that has the focus
		t.Fatal(err)
	}
	list.ScrollToEnd()
	h.settle()
	if h.tt.HasText("First thought") {
		t.Fatal("the row is still built; the test proves nothing")
	}
	list.ScrollTo(0, style.Start)
	h.settle()
	if !h.tt.HasText("and its conclusion") {
		t.Fatalf("scrolling closed the row: %q", h.tt.Texts())
	}
}

// The newest row sits at the bottom edge. Its details would open below the
// fold, where a click seems to do nothing.
func TestOpeningTheLastRowShowsItsDetails(t *testing.T) {
	var items []any
	for i := range 40 {
		items = append(items, map[string]any{"id": fmt.Sprintf("m%d", i), "type": "assistant_message", "threadId": "t1", "ordinal": i, "text": "Filler"})
	}
	h := workHarness(t, append(items, workItemJSON("c1", "command_execution", "completed", 50, map[string]any{"input": "make", "outputOmitted": true, "exitCode": 0}))...)
	h.serveItems(map[string]map[string]any{"c1": workItemJSON("c1", "command_execution", "completed", 50, map[string]any{"input": "make", "output": strings.Repeat("step\n", 60), "exitCode": 0})})
	h.stale = true // a view made anew shows the end
	h.click("Ran: make")
	h.tt.Advance(50 * time.Millisecond) // it scrolls once a frame laid the details out
	row, _ := h.tt.Find("Ran: make")
	end, _ := h.tt.Find("Exit code 0")
	view := h.a.refs.timeline.Bounds()
	if row.H == 0 || end.H == 0 || row.Y < view.Y || end.Y+end.H > view.Y+view.H {
		t.Fatalf("out of view: row %+v, exit code %+v in %+v", row, end, view)
	}
}

// Laying out a megabyte of output freezes the window. The end stays visible,
// where errors are, and copying still gives everything.
func TestHugeOutputIsCapped(t *testing.T) {
	var b strings.Builder
	for i := range 20_000 {
		fmt.Fprintf(&b, "line %d\n", i)
	}
	b.WriteString("the error" + transportCut)
	h := workHarness(t, workItemJSON("c1", "command_execution", "completed", 1, map[string]any{"input": "make", "outputOmitted": true}))
	h.serveItems(map[string]map[string]any{"c1": workItemJSON("c1", "command_execution", "completed", 1, map[string]any{"input": "make", "output": b.String()})})
	start := time.Now()
	h.click("Ran: make")
	t.Logf("opening took %v", time.Since(start))
	shown := 0
	for _, s := range h.tt.Texts() {
		shown += len(s)
	}
	if shown > 2*maxShownBytes {
		t.Fatalf("%d bytes laid out", shown)
	}
	for _, want := range []string{"line 0\n", "the error", "lines not shown", "The server cut this short"} {
		if !h.tt.HasText(want) {
			t.Errorf("missing %q", want)
		}
	}
	if h.tt.HasText("output truncated for transport") {
		t.Error("the server's marker is shown as if the command printed it")
	}
	h.copy("Copy output")
	if got := h.tt.Clipboard(); !strings.Contains(got, "line 10000\n") || !strings.HasSuffix(got, "the error") {
		t.Errorf("copying lost output: %d bytes", len(got))
	}
}

func TestElideKeepsBothEnds(t *testing.T) {
	for name, s := range map[string]string{
		"one long line": strings.Repeat("é", maxShownBytes),
		"many lines":    strings.Repeat("a\n", 5000) + "end",
		"long lines":    strings.Repeat(strings.Repeat("x", 9000)+"\n", 20),
	} {
		head, tail, hidden := elide(s)
		if hidden == "" || !strings.HasPrefix(s, head) || !strings.HasSuffix(s, tail) || head == "" || tail == "" {
			t.Errorf("%s: head %d, tail %d, hidden %q", name, len(head), len(tail), hidden)
		}
		if len(head)+len(tail) > maxShownBytes+4 || strings.Count(head+tail, "\n") > maxShownLines {
			t.Errorf("%s: over the cap: %d bytes", name, len(head)+len(tail))
		}
		if strings.ContainsRune(head+tail, '\uFFFD') || !json.Valid([]byte(`"`+strings.ReplaceAll(head[:10], "\n", " ")+`"`)) {
			t.Errorf("%s: cut inside a character", name)
		}
	}
	if head, tail, hidden := elide("short\ntext"); head != "short\ntext" || tail != "" || hidden != "" {
		t.Errorf("short text changed: %q %q %q", head, tail, hidden)
	}
}

// A row that opens to nothing new teaches people not to click.
func TestRowsWithoutMoreDetailAreNotButtons(t *testing.T) {
	h := workHarness(t,
		workItemJSON("n1", "system_notice", "completed", 1, map[string]any{"message": "Reconnected"}),
		workItemJSON("c1", "command_execution", "completed", 2, map[string]any{"input": "true", "exitCode": 0}),
		workItemJSON("s1", "file_search", "completed", 3, map[string]any{"pattern": "*.go"}),
		workItemJSON("h1", "handoff", "completed", 4, nil),
		workItemJSON("w1", "web_search", "completed", 6, map[string]any{"patterns": []string{"go generics"}, "results": []any{map[string]any{"title": "Docs"}}}),
	)
	for _, label := range []string{"Notice: Reconnected", "Ran: true", "Searched files: *.go", "handoff"} {
		if !h.tt.HasText(label) {
			t.Errorf("missing row %q in %q", label, h.tt.Texts())
		}
		if _, ok := h.tt.AccessByRole(ui.RoleButton, label); ok {
			t.Errorf("%q looks expandable but has nothing to show", label)
		}
	}
	if _, ok := h.tt.AccessByRole(ui.RoleButton, "Searched the web: go generics"); !ok {
		t.Error("the search with results is not expandable")
	}
}

func TestFailedFetchCanBeRetried(t *testing.T) {
	h := workHarness(t, workItemJSON("c1", "command_execution", "completed", 1, map[string]any{"input": "ls", "outputOmitted": true}))
	h.b.reply["orchestration.getTurnItem"] = func(map[string]any) (any, error) { return nil, errors.New("connection lost") }
	h.click("Ran: ls")
	if !h.tt.HasText("connection lost") || h.itemFetches() != 1 {
		t.Fatalf("%d fetches, texts %q", h.itemFetches(), h.tt.Texts())
	}
	h.serveItems(map[string]map[string]any{"c1": workItemJSON("c1", "command_execution", "completed", 1, map[string]any{"input": "ls", "output": "main.go"})})
	h.click("Retry")
	if !h.tt.HasText("main.go") || h.tt.HasText("connection lost") {
		t.Fatalf("retry did not load: %q", h.tt.Texts())
	}
}

func TestToolValuesReadAsText(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{`"plain"`, "plain"},
		{`[{"type":"text","text":"a"},{"type":"image","mimeType":"image/png"}]`, "a\n[image]"},
		{`{"content":[{"type":"text","text":"{\"id\":12345678901234567890}"}],"isError":false}`, "{\n  \"id\": 12345678901234567890\n}"},
		{`{"t3McpApp":{},"result":{"content":[{"type":"text","text":"hi"}]}}`, "hi"},
		{`{"z":1,"a":[2]}`, "{\n  \"z\": 1,\n  \"a\": [\n    2\n  ]\n}"},
		{`{"content":[],"structuredContent":{"n":1}}`, "{\n  \"content\": [],\n  \"structuredContent\": {\n    \"n\": 1\n  }\n}"},
		{`null`, ""}, {`{}`, ""},
	} {
		if got := toolText(json.RawMessage(tc.in)); got != tc.want {
			t.Errorf("toolText(%s) = %q, want %q", tc.in, got, tc.want)
		}
	}
	if got := toolInputText(json.RawMessage(`{"path":"a.go","limit":5,"q":""}`)); got != "path: a.go\nlimit: 5\nq: \"\"" {
		t.Errorf("input %q", got)
	}
	if got := answerText(json.RawMessage(`{"answers":["Yes","Later"]}`)); got != "Yes, Later" {
		t.Errorf("answer %q", got)
	}
}

func TestWorkLogLayout(t *testing.T) {
	long := strings.Repeat("averyveryverylongtokenwithoutspaces/", 12)
	cmd := map[string]any{"input": "go test ./internal/app/... -run 'TestWorkLog' -count=1 && go vet ./... && go build ./...", "outputOmitted": true, "exitCode": 1}
	out := map[string]any{"input": cmd["input"], "exitCode": 1,
		"output": "ok  \tinternal/state\t0.02s\n--- FAIL: TestWorkLog (0.00s)\n\tworklog_test.go:42: want open\n" + long + "\nFAIL"}
	h := workHarness(t,
		map[string]any{"id": "u1", "type": "user_message", "threadId": "t1", "text": "Why does it fail?"},
		workItemJSON("r1", "reasoning", "completed", 1, map[string]any{"text": "The test fails first.\n\nThen I should look at **state**, since `Raw` is replaced."}),
		workItemJSON("c0", "command_execution", "completed", 2, map[string]any{"input": "git status --short", "outputOmitted": true, "exitCode": 0}),
		workItemJSON("c1", "command_execution", "failed", 3, cmd),
		workItemJSON("f1", "file_search", "completed", 4, map[string]any{"pattern": "HoldPlace", "results": []any{
			map[string]any{"fileName": "ui/list.go", "line": 432, "column": 21, "preview": "func (s *ListState) HoldPlace()"},
			map[string]any{"fileName": "ui/list.go", "line": 60, "preview": "// leaving FollowEnd on."}, map[string]any{"fileName": "README.md", "line": 2, "preview": "hold"}}}),
		workItemJSON("d1", "dynamic_tool", "completed", 5, map[string]any{"toolName": "read_issue", "input": map[string]any{"number": 12}, "outputOmitted": true}),
		workItemJSON("n1", "system_notice", "completed", 6, map[string]any{"message": "Reconnected to the MCP server"}),
		workItemJSON("c2", "command_execution", "running", 7, map[string]any{"input": "npm run build"}),
	)
	h.serveItems(map[string]map[string]any{
		"c1": workItemJSON("c1", "command_execution", "failed", 3, out),
		"d1": workItemJSON("d1", "dynamic_tool", "completed", 5, map[string]any{"toolName": "read_issue", "input": map[string]any{"number": 12}, "output": map[string]any{"title": "Crash", "open": true}}),
	})
	h.snapshot("worklog-closed")
	h.click("Thinking: The test fails first.")
	h.stale = true // the row opened stays where it was; a list made anew starts at its end
	h.click("Ran: " + cmd["input"].(string))
	h.snapshot("worklog-command")
	h.resize(480, 760)
	// A long line wraps inside its box instead of widening the timeline.
	for _, name := range []string{"Copy output", "Ran: " + cmd["input"].(string)} {
		b, ok := h.tt.AccessByRole(ui.RoleButton, name)
		if !ok || b.Bounds.X+b.Bounds.W > 460 {
			t.Errorf("%q reaches %v of a 480 wide window", name, b.Bounds.X+b.Bounds.W)
		}
	}
	h.snapshot("worklog-command-narrow")
	h.resize(1100, 760)
	h.settle()
	h.click("Ran: " + cmd["input"].(string))
	h.click("Searched files: HoldPlace")
	h.click("Tool: read_issue")
	h.snapshot("worklog-tools")
	h.resize(480, 760)
	h.snapshot("worklog-tools-narrow")
}

func (h *harness) cmdSubs() []*fakeSub {
	var out []*fakeSub
	for _, s := range h.b.subs {
		if s.tag == state.SubscribeCommandOutputRPC {
			out = append(out, s)
		}
	}
	return out
}

func TestLiveCommandOutputStreamsAndCloses(t *testing.T) {
	// Single-line running command without outputOmitted must still expand.
	cmd := workItemJSON("c1", "command_execution", "running", 1, map[string]any{"input": "npm test"})
	h := workHarness(t, cmd)

	if len(h.cmdSubs()) != 0 {
		t.Fatalf("subscribed before opening row: %d", len(h.cmdSubs()))
	}
	h.click("Ran: npm test")
	subs := h.cmdSubs()
	if len(subs) != 1 || subs[0].closed {
		t.Fatalf("expected one open command output sub, got %d", len(subs))
	}
	if p := asMap(subs[0].payload()); p["threadId"] != "t1" || p["itemId"] != "c1" {
		t.Fatalf("unexpected subscribe payload: %v", p)
	}

	h.b.push(t, state.SubscribeCommandOutputRPC, map[string]any{
		"kind": "replace", "text": "progress 10%", "truncated": false, "running": true,
	})
	h.settle()
	if !h.tt.HasText("progress 10%") {
		t.Fatalf("missing initial live output: %q", h.tt.Texts())
	}
	if h.tt.HasText("Still running. The rest shows when it finishes.") {
		t.Fatalf("stale waiting note shown during live stream: %q", h.tt.Texts())
	}

	h.b.push(t, state.SubscribeCommandOutputRPC, map[string]any{
		"kind": "append", "text": "\rprogress 90%", "truncated": false, "running": true,
	})
	h.settle()
	if !h.tt.HasText("progress 90%") || h.tt.HasText("progress 10%") {
		t.Fatalf("carriage return overwrite did not update output: %q", h.tt.Texts())
	}

	// Closing the row closes the subscription.
	h.click("Ran: npm test")
	if !subs[0].closed {
		t.Fatal("closing row did not close command output subscription")
	}

	// Reopening subscribes again; running: false closes it automatically.
	h.click("Ran: npm test")
	subs = h.cmdSubs()
	if len(subs) != 2 || subs[1].closed {
		t.Fatalf("expected second open sub after reopen, got %d", len(subs))
	}
	h.b.push(t, state.SubscribeCommandOutputRPC, map[string]any{
		"kind": "append", "text": "\ndone", "truncated": false, "running": false,
	})
	h.settle()
	if !subs[1].closed {
		t.Fatal("running: false did not close command output subscription")
	}
	if !h.tt.HasText("done") {
		t.Fatalf("missing final live output: %q", h.tt.Texts())
	}

	// Navigating away closes an active subscription.
	h.click("Ran: npm test") // close
	h.click("Ran: npm test") // reopen & resubscribe
	subs = h.cmdSubs()
	if len(subs) != 3 || subs[2].closed {
		t.Fatalf("expected third open sub, got %d", len(subs))
	}
	h.shell([]state.Project{project}, []state.ThreadSummary{
		{ID: "t1", ProjectID: "p1", Title: "Fix the bug"},
		{ID: "t2", ProjectID: "p1", Title: "Other thread"},
	}, 2)
	h.click("Other thread")
	if !subs[2].closed {
		t.Fatal("navigating away did not close command output subscription")
	}
}

func TestDynamicToolRendersInlineImagesAndOpensViewer(t *testing.T) {
	h := workHarness(t, workItemJSON("d1", "dynamic_tool", "completed", 1, map[string]any{
		"toolName": "screenshot",
		"input":    map[string]any{},
		"output": map[string]any{
			"content": []any{
				map[string]any{"type": "text", "text": "Captured view"},
				map[string]any{"type": "image", "mimeType": "image/png"},
			},
		},
	}))
	h.a.opts.HTTP = &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: 200,
			Body:       bytesBody(pngBytes(t)),
			Header:     http.Header{"Content-Type": {"image/png"}},
		}, nil
	})}
	h.b.reply["assets.createUrl"] = func(map[string]any) (any, error) {
		return map[string]any{"relativeUrl": "/api/assets/tok.sig/tool.png", "expiresAt": 1}, nil
	}

	h.click("Tool: screenshot")
	h.settle()
	if !h.tt.HasText("Captured view") {
		t.Fatalf("missing tool text: %q", h.tt.Texts())
	}
	if h.tt.HasText("[image]") {
		t.Fatalf("redundant [image] placeholder shown: %q", h.tt.Texts())
	}
	res := asMap(h.b.last("assets.createUrl")["resource"])
	if res["_tag"] != "tool-output-image" || res["threadId"] != "t1" || res["itemId"] != "d1" || res["index"] != float64(0) {
		t.Fatalf("unexpected asset resource: %v", res)
	}
	h.click("Open Tool image 1")
	h.settle()
	h.stale = true
	if got := h.a.viewing.Peek(); got.toolItem != "d1" || got.toolIndex != 0 {
		t.Fatalf("viewer did not open tool image: %+v", got)
	}
}

func TestDynamicToolImageOnlyOutputAndSVGRules(t *testing.T) {
	// Image-only completed tool is expandable and has no redundant Result text.
	r := newWorkRow(mustTurnItem(t, workItemJSON("d1", "dynamic_tool", "completed", 1, map[string]any{
		"toolName": "shot",
		"input":    map[string]any{},
		"output":   []any{map[string]any{"type": "image", "source": map[string]any{"type": "base64", "media_type": "image/webp"}}},
	})))
	if !r.expandable() || len(r.images) != 1 || len(r.sections) != 0 {
		t.Fatalf("unexpected image-only row: expandable=%v images=%d sections=%+v", r.expandable(), len(r.images), r.sections)
	}
	// SVG is not previewed inline and keeps its [image] marker.
	svgRow := newWorkRow(mustTurnItem(t, workItemJSON("d2", "dynamic_tool", "completed", 2, map[string]any{
		"toolName": "icon",
		"input":    map[string]any{},
		"output":   []any{map[string]any{"type": "image", "mimeType": "image/svg+xml"}},
	})))
	if len(svgRow.images) != 0 || len(svgRow.sections) != 1 || svgRow.sections[0].text != "[image]" {
		t.Fatalf("unexpected svg row: images=%d sections=%+v", len(svgRow.images), svgRow.sections)
	}
}

func mustTurnItem(t *testing.T, m map[string]any) state.TurnItem {
	t.Helper()
	raw, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	var it state.TurnItem
	if err := json.Unmarshal(raw, &it); err != nil {
		t.Fatal(err)
	}
	return it
}

func TestLinkedWorkItemsNavigateToExistingThreads(t *testing.T) {
	h := newHarness(t, true, nil)
	h.shell([]state.Project{project}, []state.ThreadSummary{
		{ID: "t1", ProjectID: "p1", Title: "Main"},
		{ID: "t-child", ProjectID: "p1", Title: "Child worker"},
		{ID: "t-created", ProjectID: "p1", Title: "Spawned"},
		{ID: "t-fork", ProjectID: "p1", Title: "Forked branch"},
	}, 1)
	h.click("Main")
	h.thread("t1", threadSnap{items: []any{
		workItemJSON("n1", "notification", "completed", 1, map[string]any{
			"source":  map[string]any{"kind": "subagent", "childThreadId": "t-child"},
			"outcome": "completed", "summary": "Worker done", "detail": "All checks passed",
		}),
		workItemJSON("n2", "notification", "completed", 2, map[string]any{
			"source":  map[string]any{"kind": "subagent", "childThreadId": "t-missing"},
			"outcome": "completed", "summary": "Gone worker",
		}),
		workItemJSON("tc1", "thread_created", "completed", 3, map[string]any{
			"targetThreadId": "t-created", "targetModel": "claude-sonnet-4-5",
		}),
		workItemJSON("f1", "fork", "completed", 4, map[string]any{
			"targetThreadId": "t-fork",
			"source":         map[string]any{"type": "run", "threadId": "t1"},
		}),
	}})

	if !h.tt.HasText("Notification: Worker done") || !h.tt.HasText("Created thread: claude-sonnet-4-5") || !h.tt.HasText("Forked thread") {
		t.Fatalf("missing friendly linked labels: %q", h.tt.Texts())
	}
	// Exactly 3 Open buttons (t-missing has none).
	var openBtns int
	for _, el := range h.tt.AccessAll() {
		if el.Role == ui.RoleButton && el.Name == "Open thread" {
			openBtns++
		}
	}
	if openBtns != 3 {
		t.Fatalf("got %d Open thread buttons, want 3", openBtns)
	}

	// Notification detail expands cleanly.
	h.click("Notification: Worker done")
	if !h.tt.HasText("All checks passed") {
		t.Fatalf("notification detail did not expand: %q", h.tt.Texts())
	}

	// Clicking Open navigates to the target thread.
	h.click("Open thread")
	if h.a.threadID != "t-child" {
		t.Fatalf("navigated to %q, want %q", h.a.threadID, "t-child")
	}
}
