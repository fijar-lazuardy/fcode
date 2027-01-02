package app

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/lokal/desktop/internal/state"
)

func reply(id string, ordinal int, text string, streaming bool) map[string]any {
	return map[string]any{"id": id, "type": "assistant_message", "threadId": "t1", "ordinal": ordinal, "text": text, "streaming": streaming}
}

func replies(n int) []any {
	var items []any
	for i := range n {
		items = append(items, reply(fmt.Sprintf("m%d", i), i, fmt.Sprintf("Reply %d.", i), false))
	}
	return items
}

// longThread opens a thread of 80 replies beside a second, short one. The
// tests scroll, and a view made anew takes the scroll state, so none is compared.
func longThread(t *testing.T) *harness {
	h := newHarness(t, true, nil)
	h.stale = true
	h.shell([]state.Project{project}, []state.ThreadSummary{{ID: "t1", ProjectID: "p1", Title: "Long one"}, {ID: "t2", ProjectID: "p1", Title: "Other"}}, 1)
	h.click("Long one")
	h.thread("t1", threadSnap{items: replies(80)})
	return h
}

// Looking something up in another thread must not lose the place in this one.
func TestThreadKeepsItsScrollPosition(t *testing.T) {
	h := longThread(t)
	h.a.refs.timeline.ScrollTo(30, style.Start)
	h.a.refs.timeline.ScrollBy(7)
	h.settle()
	before, ok := h.tt.Find("Reply 32.")
	if !ok || before.H == 0 {
		t.Fatalf("not scrolled: %+v", before)
	}
	h.click("Other")
	h.click("Long one")
	h.thread("t1", threadSnap{items: replies(82)}) // two came while away
	h.tt.Advance(time.Second)
	if after, _ := h.tt.Find("Reply 32."); after != before || !h.tt.HasText("Jump to latest") {
		t.Fatalf("came back to %+v, left at %+v", after, before)
	}
}

// Left at its end, a thread follows its end again, whatever came meanwhile.
func TestThreadLeftAtItsEndShowsWhatCameSince(t *testing.T) {
	h := longThread(t)
	h.a.refs.timeline.ScrollTo(30, style.Start)
	h.settle()
	h.click("Jump to latest")
	h.click("Other")
	h.click("Long one")
	h.thread("t1", threadSnap{items: replies(90)})
	h.tt.Advance(time.Second)
	if r, _ := h.tt.Find("Reply 89."); r.H == 0 || h.tt.HasText("Jump to latest") {
		t.Fatalf("the newest reply is not in view: %+v", r)
	}
}

// Every token redoing the rows in view would make long threads slow, and lose
// what the user selected or focused in them.
func TestStreamedTokenTouchesOnlyItsRow(t *testing.T) {
	var items []any
	for i := range 12 {
		items = append(items, workItemJSON(fmt.Sprintf("r%d", i), "reasoning", "completed", i, map[string]any{"text": fmt.Sprintf("Thought %d\n\nand **more** of it", i)}))
	}
	h := workHarness(t, append(items, reply("m1", 50, "Hello", true))...)
	h.resize(1100, 900) // twelve rows of 32 and an open thought
	h.stale = true      // streamed text comes in over time
	h.click("Thinking: Thought 3")
	h.tt.Advance(time.Second)
	text := "Hello"
	for i := range 5 {
		text += " word"
		h.update(2+i, reply("m1", 50, text, true))
		h.tt.Advance(time.Second)
	}
	if !h.tt.HasText(text) || !h.tt.HasText("more") || !h.tt.Focused("Thinking: Thought 3") {
		t.Fatalf("texts %q", h.tt.Texts())
	}
	before := h.tt.Stats()
	h.update(10, reply("m1", 50, text+" word", true))
	after := h.tt.Stats()
	if made := after.Made - before.Made; made > 20 {
		t.Errorf("a token made %d elements", made)
	}
}

// An open thought still being written keeps its scroll box, not a new one per token.
func TestOpenThoughtKeepsItsPlaceWhileItGrows(t *testing.T) {
	thought := func(n int) map[string]any {
		return workItemJSON("r1", "reasoning", "running", 1, map[string]any{"text": "Start" + strings.Repeat("\n\nline", n)})
	}
	h := workHarness(t, thought(40))
	h.stale = true // scrolled inside the row
	h.click("Thinking: Start")
	h.tt.Advance(time.Second)
	box, ok := h.tt.Find("Copy thinking")
	if !ok {
		t.Fatalf("not open: %q", h.tt.Texts())
	}
	first := func() float32 {
		for _, info := range h.tt.AccessAll() {
			if info.Name == "Start" {
				return info.Bounds.Y
			}
		}
		t.Fatal("the thought is gone")
		return 0
	}
	at := first()
	h.tt.Scroll(ui.Point{X: box.X - 40, Y: box.Y + 100}, 0, 60)
	h.settle()
	scrolled := first()
	if scrolled >= at {
		t.Fatalf("not scrolled: %v, then %v", at, scrolled)
	}
	h.update(2, thought(41))
	h.tt.Advance(time.Second)
	if got := first(); got != scrolled {
		t.Errorf("the box went from %v to %v", scrolled, got)
	}
}

func question2(multi bool) map[string]any {
	opt := func(label string) map[string]any {
		return map[string]any{"label": label, "description": "About " + label}
	}
	return map[string]any{"id": "i1", "type": "user_input_request", "requestId": "q1", "threadId": "t1", "ordinal": 1, "status": "waiting", "questions": []any{
		map[string]any{"id": "a", "header": "Database", "question": "Which one?", "options": []any{opt("Postgres"), opt("SQLite")}},
		map[string]any{"id": "b", "header": "Extras", "question": "What else?", "multiSelect": multi, "options": []any{opt("Redis"), opt("Kafka")}},
	}}
}

func asks() threadSnap {
	return threadSnap{runs: running, items: []any{question2(true)}, requests: []map[string]any{{"id": "q1", "kind": "user_input", "status": "pending"}}}
}

func TestQuestionsAreAnswered(t *testing.T) {
	h := openThread(t, asks())
	h.snapshot("question")
	if h.offered("Submit") {
		t.Fatal("Submit offered with nothing answered")
	}
	h.click("SQLite")
	h.click("Postgres") // one choice only
	h.click("Redis")
	h.click("Kafka")
	h.snapshot("question-answered")
	h.click("Submit")
	got := h.b.last("dispatch")
	if got["type"] != "runtime-request.respond" || got["requestId"] != "q1" || fmt.Sprint(got["answers"]) != "map[a:Postgres b:[Redis Kafka]]" {
		t.Fatalf("answered %v", got)
	}
}

// The agent may go on streaming, and the user may look at another thread,
// while an answer is half typed.
func TestTypedAnswerSurvives(t *testing.T) {
	h := openThread(t, asks())
	h.shell([]state.Project{project}, []state.ThreadSummary{{ID: "t1", ProjectID: "p1", Title: "Fix the bug"}, {ID: "t2", ProjectID: "p1", Title: "Other"}}, 2)
	h.click("Postgres")
	h.click("Redis")
	h.click("Type a custom answer…") // the first question's
	h.tt.Type("My")
	h.update(2, reply("m1", 2, "Meanwhile", false))
	h.tt.Type("SQL") // the field kept the focus
	h.settle()
	if h.offered("Submit") != true {
		t.Fatalf("not ready: %q", h.tt.Texts())
	}
	h.click("Other")
	h.click("Fix the bug")
	h.thread("t1", asks())
	h.click("Submit")
	if got := h.b.last("dispatch")["answers"]; fmt.Sprint(got) != "map[a:MySQL b:[Redis]]" {
		t.Fatalf("answered %v", got)
	}
}

// What comes in while the user reads the last row does not push it away.
func TestOpenLastRowStaysAsMoreComes(t *testing.T) {
	var items []any
	for i := range 40 {
		items = append(items, map[string]any{"id": fmt.Sprintf("m%d", i), "type": "assistant_message", "threadId": "t1", "ordinal": i, "text": "Filler"})
	}
	h := workHarness(t, append(items, workItemJSON("c1", "command_execution", "completed", 50, map[string]any{"input": "make", "output": strings.Repeat("step\n", 9), "exitCode": 0}))...)
	h.stale = true // a view made anew shows the end
	h.click("Ran: make")
	h.tt.Advance(time.Second)
	before, _ := h.tt.Find("Ran: make")
	h.update(100, map[string]any{"id": "m99", "type": "assistant_message", "threadId": "t1", "ordinal": 99, "text": strings.Repeat("More\n\n", 9)})
	h.tt.Advance(time.Second)
	if after, _ := h.tt.Find("Ran: make"); after != before {
		t.Fatalf("the open row moved from %+v to %+v", before, after)
	}
}

// Details that arrive in a list at its end show at once: a glide would leave
// the last rows out of view meanwhile.
func TestFetchedDetailsDoNotGlide(t *testing.T) {
	h := workHarness(t, workItemJSON("c1", "command_execution", "completed", 1, map[string]any{"input": "make", "outputOmitted": true, "exitCode": 0}))
	h.serveItems(map[string]map[string]any{"c1": workItemJSON("c1", "command_execution", "completed", 1, map[string]any{"input": "make", "output": strings.Repeat("step\n", 12), "exitCode": 0})})
	h.click("Ran: make")
	shown, _ := h.tt.Find("Exit code 0")
	h.tt.Advance(time.Second)
	if rest, _ := h.tt.Find("Exit code 0"); shown != rest {
		t.Fatalf("the details moved from %+v to %+v", shown, rest)
	}
}

// In a narrow window the changes panel takes the timeline's place; closing it
// brings the timeline back as it was.
func TestNarrowPanelLeavesTheTimelineWhereItWas(t *testing.T) {
	h := longThread(t)
	h.resize(480, 760)
	h.a.refs.timeline.ScrollTo(30, style.Start)
	h.settle()
	before, ok := h.tt.Find("Reply 32.")
	if !ok || before.H == 0 {
		t.Fatalf("not scrolled: %+v", before)
	}
	h.click("Show changes panel")
	h.click("Hide changes panel")
	h.tt.Advance(time.Second)
	if after, _ := h.tt.Find("Reply 32."); after != before {
		t.Fatalf("came back to %+v, left at %+v", after, before)
	}
}
