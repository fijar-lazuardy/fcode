package state

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
)

func item(id, typ string, ordinal int, runID string, extra string) string {
	run := "null"
	if runID != "" {
		run = fmt.Sprintf("%q", runID)
	}
	if extra != "" {
		extra = "," + extra
	}
	return fmt.Sprintf(`{"id":%q,"type":%q,"threadId":"t1","runId":%s,"nodeId":null,"ordinal":%d,"status":"completed"%s}`, id, typ, run, ordinal, extra)
}

func row(position int, itemJSON string) string {
	var it struct{ ID string }
	_ = json.Unmarshal([]byte(itemJSON), &it)
	return fmt.Sprintf(`{"position":%d,"visibility":"local","sourceThreadId":"t1","sourceItemId":%q,"item":%s}`, position, it.ID, itemJSON)
}

func snapshot(seq int, runs string, items []string) string {
	rows := make([]string, len(items))
	for i, it := range items {
		rows[i] = row(i, it)
	}
	return fmt.Sprintf(`{"kind":"snapshot","snapshotSequence":%d,"projection":{"thread":{"id":"t1","projectId":"p1","title":"Fix bug"},"runs":[%s],"attempts":[],"runtimeRequests":[],"turnItems":[%s],"visibleTurnItems":[%s]}}`,
		seq, runs, strings.Join(items, ","), strings.Join(rows, ","))
}

func event(seq int, typ, payload string) string {
	return fmt.Sprintf(`{"kind":"event","sequence":%d,"event":{"id":"e%d","type":%q,"threadId":"t1","occurredAt":"2026-11-28T00:00:00.000Z","payload":%s}}`, seq, seq, typ, payload)
}

func apply(t *testing.T, th *Thread, frames ...string) {
	t.Helper()
	for _, f := range frames {
		if err := th.Apply(json.RawMessage(f)); err != nil {
			t.Fatalf("apply %.80s: %v", f, err)
		}
	}
}

// timeline renders the visible rows as "id:text" in order, checking positions.
func timeline(t *testing.T, th *Thread) string {
	t.Helper()
	parts := make([]string, len(th.Visible))
	for i, r := range th.Visible {
		if r.Position != i {
			t.Fatalf("row %d has position %d", i, r.Position)
		}
		parts[i] = r.Item.ID + ":" + r.Item.Text
	}
	return strings.Join(parts, " ")
}

func TestStreamingTextReplacesItsRowInPlace(t *testing.T) {
	th := NewThread("t1")
	apply(t, th,
		snapshot(10, `{"id":"r1","ordinal":1,"status":"running","startedAt":"x"}`, []string{
			item("u1", "user_message", 1, "r1", `"text":"hi","inputIntent":"new_turn"`),
		}),
		event(11, "turn-item.updated", item("a1", "assistant_message", 2, "r1", `"text":"Hel","streaming":true`)),
		event(12, "turn-item.updated", item("a1", "assistant_message", 2, "r1", `"text":"Hello","streaming":true`)),
		event(13, "turn-item.updated", item("c1", "command_execution", 3, "r1", `"title":"ls"`)),
	)
	if got := timeline(t, th); got != "u1:hi a1:Hello c1:" {
		t.Fatalf("timeline = %q", got)
	}
	if th.Sequence != 13 || th.ActiveRun() == nil || th.ActiveRun().ID != "r1" {
		t.Fatalf("sequence %d, active run %+v", th.Sequence, th.ActiveRun())
	}
	// Late inserts land by ordinal, not arrival.
	apply(t, th, event(14, "turn-item.updated", item("r0", "reasoning", 2, "r1", `"text":"thinking"`)))
	if got := timeline(t, th); got != "u1:hi a1:Hello r0:thinking c1:" {
		t.Fatalf("timeline after ordinal insert = %q", got)
	}
}

// Reconnecting resubscribes from the cursor and the server may replay events
// we already hold; they must not apply twice.
func TestReplayedEventsAreNotAppliedTwice(t *testing.T) {
	th := NewThread("t1")
	apply(t, th,
		snapshot(10, ``, nil),
		event(11, "turn-item.updated", item("u1", "user_message", 1, "", `"text":"one"`)),
		event(12, "turn-item.updated", item("u2", "user_message", 2, "", `"text":"two"`)),
	)
	if p, _ := json.Marshal(th.SubscribePayload()); string(p) != `{"afterSequence":12,"threadId":"t1"}` {
		t.Fatalf("resume payload = %s", p)
	}
	apply(t, th,
		event(11, "turn-item.updated", item("u1b", "user_message", 1, "", `"text":"dup"`)),
		event(12, "turn-item.updated", item("u2b", "user_message", 2, "", `"text":"dup"`)),
		event(13, "turn-item.updated", item("u3", "user_message", 3, "", `"text":"three"`)),
	)
	if got := timeline(t, th); got != "u1:one u2:two u3:three" {
		t.Fatalf("timeline = %q", got)
	}
}

func TestQueuedMessageAppearsWhenItsRunStarts(t *testing.T) {
	th := NewThread("t1")
	apply(t, th,
		snapshot(1, `{"id":"r1","ordinal":1,"status":"running","startedAt":"x"},{"id":"r2","ordinal":2,"status":"queued","startedAt":null}`, []string{
			item("u1", "user_message", 1, "r1", `"text":"first","inputIntent":"new_turn"`),
		}),
		event(2, "turn-item.updated", item("u2", "user_message", 5, "r2", `"text":"later","inputIntent":"queued_turn"`)),
	)
	if got := timeline(t, th); got != "u1:first" {
		t.Fatalf("queued message shown early: %q", got)
	}
	apply(t, th, event(3, "run.updated", `{"id":"r2","ordinal":2,"status":"starting","startedAt":"y"}`))
	if got := timeline(t, th); got != "u1:first u2:later" {
		t.Fatalf("timeline after run start = %q", got)
	}
}

func TestRolledBackRunDisappears(t *testing.T) {
	th := NewThread("t1")
	apply(t, th,
		snapshot(1, `{"id":"r1","ordinal":1,"status":"completed","startedAt":"x"}`, []string{
			item("u0", "user_message", 0, "", `"text":"keep"`),
			item("a1", "assistant_message", 1, "r1", `"text":"undo me"`),
		}),
		event(2, "run.updated", `{"id":"r1","ordinal":1,"status":"rolled_back","startedAt":"x"}`),
	)
	if got := timeline(t, th); got != "u0:keep" {
		t.Fatalf("timeline = %q", got)
	}
}

func TestUnknownEventsAdvanceTheCursorOnly(t *testing.T) {
	th := NewThread("t1")
	apply(t, th,
		snapshot(1, ``, []string{item("u1", "user_message", 1, "", `"text":"hi"`)}),
		event(2, "thread.some-future-event", `{"x":1}`),
		event(3, "turn-item.updated", item("z1", "hologram", 2, "", `"text":"?"`)),
		event(4, "checkpoint.captured", `{"id":"c1"}`),
	)
	if th.Sequence != 4 || timeline(t, th) != "u1:hi" {
		t.Fatalf("sequence %d, timeline %q", th.Sequence, timeline(t, th))
	}
}

func TestUndecodableRelevantEventAsksForSnapshot(t *testing.T) {
	th := NewThread("t1")
	apply(t, th, snapshot(1, ``, nil))
	err := th.Apply(json.RawMessage(event(2, "turn-item.updated", `{"id":"u1","type":"user_message","ordinal":"first"}`)))
	if !errors.Is(err, ErrResnapshot) {
		t.Fatalf("err = %v, want ErrResnapshot", err)
	}
	if th.Sequence != 1 {
		t.Fatalf("cursor advanced past an event that was not applied: %d", th.Sequence)
	}
	th.Reset()
	if p, _ := json.Marshal(th.SubscribePayload()); string(p) != `{"threadId":"t1"}` {
		t.Fatalf("payload after reset = %s", p)
	}
}

func TestShell(t *testing.T) {
	var s Shell
	if p, _ := json.Marshal(s.SubscribePayload()); string(p) != `{}` {
		t.Fatalf("first payload = %s", p)
	}
	frames := []string{
		`{"kind":"snapshot","snapshot":{"schemaVersion":1,"snapshotSequence":5,"projects":[{"id":"p1","title":"fcode","workspaceRoot":"/srv/fcode"}],"threads":[{"id":"t1","projectId":"p1","title":"A","status":"idle"}],"archivedThreads":[]}}`,
		`{"kind":"thread.updated","sequence":6,"location":"active","thread":{"id":"t2","projectId":"p1","title":"B","status":"running"}}`,
		`{"kind":"thread.updated","sequence":7,"location":"active","thread":{"id":"t1","projectId":"p1","title":"A renamed","status":"idle"}}`,
		`{"kind":"thread.updated","sequence":5,"location":"active","thread":{"id":"t3","projectId":"p1","title":"stale","status":"idle"}}`,
		`{"kind":"thread.updated","sequence":8,"location":"archive","thread":{"id":"t2","projectId":"p1","title":"B","status":"idle"}}`,
		`{"kind":"project.updated","sequence":9,"project":{"id":"p2","title":"site","workspaceRoot":"/srv/site"}}`,
		`{"kind":"synchronized"}`,
	}
	for _, f := range frames {
		if err := s.Apply(json.RawMessage(f)); err != nil {
			t.Fatal(err)
		}
	}
	if len(s.Threads) != 1 || s.Threads[0].Title != "A renamed" || len(s.Projects) != 2 || s.Sequence != 9 || !s.Synchronized {
		t.Fatalf("shell = %+v", s)
	}
	if p, _ := json.Marshal(s.SubscribePayload()); string(p) != `{"afterSequence":9}` {
		t.Fatalf("resume payload = %s", p)
	}
}
