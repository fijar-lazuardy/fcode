package state

import (
	"strings"
	"testing"
)

func queueSnapshot(runs, extra string) string {
	s := snapshot(10, runs, nil)
	return strings.Replace(s, `"attempts":[]`, `"attempts":[],`+extra, 1)
}

const steerable = `"providerThreads":[{"id":"pt1","appThreadId":"t1","providerSessionId":"s1","status":"active"}],
	"providerTurns":[{"id":"turn1","runAttemptId":"at1","status":"running"}],
	"providerSessions":[{"id":"s1","status":"running","capabilities":{"turns":{"supportsActiveSteering":true}}}]`

const runningRun = `{"id":"r1","ordinal":1,"status":"running","userMessageId":"m1","activeAttemptId":"at1","providerThreadId":"pt1","startedAt":"x"}`

func ids(q []QueuedMessage) string {
	var out []string
	for _, m := range q {
		out = append(out, m.Run.ID+":"+m.Text())
	}
	return strings.Join(out, " ")
}

// The list must show what the server will really run next, and must follow a
// reorder or an edit made on another device.
func TestQueuedMessagesFollowDeliveryOrder(t *testing.T) {
	th := NewThread("t1")
	apply(t, th, queueSnapshot(runningRun+`,
		{"id":"q2","ordinal":2,"status":"queued","userMessageId":"m2","queuePosition":3},
		{"id":"q3","ordinal":3,"status":"queued","userMessageId":"m3","queuePosition":1},
		{"id":"q4","ordinal":4,"status":"queued","userMessageId":"m4"},
		{"id":"q5","ordinal":5,"status":"queued","userMessageId":"m5","queuePosition":2},
		{"id":"q6","ordinal":6,"status":"queued","userMessageId":"m6","queuePosition":1}`,
		`"messages":[{"id":"m2","role":"user","text":"two"},{"id":"m3","role":"user","text":"three"},{"id":"m4","role":"user","text":"four"},
		{"id":"m5","role":"user","text":"wake","delegatedCompletion":{"parentRunId":"r1"}},
		{"id":"m6","role":"user","text":"Ann says six","context":{"guest":{"name":"Ann","text":"six"}}},
		{"id":"a1","role":"assistant","text":"long answer"}]`))
	if got := ids(th.QueuedMessages()); got != "q3:three q6:six q2:two q4:four" {
		t.Fatalf("queue = %q", got)
	}
	if len(th.Messages) != 5 {
		t.Fatalf("%d messages kept; assistant text is already in the turn items", len(th.Messages))
	}
	apply(t, th,
		event(11, "run.updated", `{"id":"q2","ordinal":2,"status":"queued","userMessageId":"m2","queuePosition":0}`),
		event(12, "message.updated", `{"id":"m2","role":"user","text":"two, edited"}`),
		event(13, "run.updated", `{"id":"q3","ordinal":3,"status":"starting","userMessageId":"m3","queuePosition":null}`))
	if got := ids(th.QueuedMessages()); got != "q2:two, edited q6:six q4:four" {
		t.Fatalf("queue = %q", got)
	}
}

// A queued run has the highest ordinal, but Stop and Steer must name the run
// under way: the server refuses to interrupt a queued one.
func TestActiveRunIsNeverAQueuedRun(t *testing.T) {
	th := NewThread("t1")
	apply(t, th, queueSnapshot(runningRun+`,{"id":"q2","ordinal":2,"status":"queued","userMessageId":"m2","queueHeld":true}`, `"messages":[]`))
	if r := th.ActiveRun(); r == nil || r.ID != "r1" {
		t.Fatalf("active run %+v", r)
	}
	apply(t, th, event(11, "run.updated", `{"id":"r1","ordinal":1,"status":"interrupted","userMessageId":"m1"}`))
	if r := th.ActiveRun(); r != nil {
		t.Fatalf("a held queue counts as a turn under way: %+v", r)
	}
	if !th.QueueHeld() {
		t.Fatal("hold not reported")
	}
}

func TestCanSteer(t *testing.T) {
	queuedRun := `,{"id":"q2","ordinal":2,"status":"queued","userMessageId":"m2"`
	text := func(s string) string { return `"messages":[{"id":"m2","role":"user","text":"` + s + `"}],` }
	starting := strings.Replace(runningRun, "running", "starting", 1)
	noSteer := strings.Replace(steerable, "supportsActiveSteering", "supportsInterrupt", 1)
	for _, tc := range []struct {
		name, runs, extra string
		want              bool
	}{
		{"steering provider", runningRun + queuedRun + `}`, text("go") + steerable, true},
		{"provider cannot steer", runningRun + queuedRun + `}`, text("go") + noSteer, false},
		{"provider restarts to steer", runningRun + queuedRun + `}`,
			text("go") + strings.Replace(noSteer, `"supportsInterrupt":true`, `"supportsInterrupt":true,"supportsSteeringByInterruptRestart":true`, 1), true},
		{"turn already over", runningRun + queuedRun + `}`, text("go") + strings.Replace(steerable, `"runAttemptId":"at1","status":"running"`, `"runAttemptId":"at1","status":"completed"`, 1), false},
		{"starting, no session yet", starting + queuedRun + `}`, text("go") + `"providerSessions":[]`, true},
		{"nothing running", strings.TrimPrefix(queuedRun, ",") + `}`, text("go") + steerable, false},
		{"already parked to steer", runningRun + queuedRun + `,"steerWhenReadyRunId":"r1"}`, text("go") + steerable, false},
		{"fresh session", runningRun + queuedRun + `,"freshContext":true}`, text("go") + steerable, false},
		{"asks for a result", runningRun + queuedRun + `,"outputSchema":{"type":"object"}}`, text("go") + steerable, false},
		{"slash command", runningRun + queuedRun + `}`, text("/review all") + steerable, false},
		{"path, not a command", runningRun + queuedRun + `}`, text("/src/a.ts is wrong") + steerable, true},
		{"skips a compaction", runningRun + queuedRun + `}`, `"messages":[{"id":"m1","role":"user","text":"/compact"},{"id":"m2","role":"user","text":"go"}],` + noSteer, true},
	} {
		th := NewThread("t1")
		apply(t, th, queueSnapshot(tc.runs, tc.extra))
		if got := th.CanSteer(th.QueuedMessages()[0]); got != tc.want {
			t.Errorf("%s: CanSteer = %v", tc.name, got)
		}
	}

	// Capabilities that arrive or go while the thread is open count too.
	th := NewThread("t1")
	apply(t, th, queueSnapshot(runningRun+queuedRun+`}`, text("go")+`"providerSessions":[]`),
		event(11, "provider-thread.updated", `{"id":"pt1","appThreadId":"t1","providerSessionId":"s1","status":"active","firstRunOrdinal":1}`),
		event(12, "provider-session.attached", `{"id":"s1","status":"running","capabilities":{"turns":{"supportsActiveSteering":true}}}`),
		event(13, "provider-turn.updated", `{"id":"turn1","runAttemptId":"at1","status":"running"}`))
	if !th.CanSteer(th.QueuedMessages()[0]) {
		t.Error("cannot steer after the session attached")
	}
	apply(t, th, event(14, "provider-session.detached", `{"providerSessionId":"s1"}`))
	if th.CanSteer(th.QueuedMessages()[0]) {
		t.Error("can steer with no session")
	}
}
